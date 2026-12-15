// Package bt：藍牙啟動、BlueZ D-Bus（adapter、配對代理、設備追蹤、GATT、廣播）（設計文件第 5 章）。
// 只有 Run 會碰到真的藍牙；算連線狀態、組 GATT 物件樹這些純邏輯在 Mac 上也能測。
package bt

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"sync"
	"time"

	"github.com/godbus/dbus/v5"
)

const (
	busName     = "org.bluez"
	adapterPath = dbus.ObjectPath("/org/bluez/hci0")
	ifAdapter   = "org.bluez.Adapter1"
	ifDevice    = "org.bluez.Device1"
	ifProps     = "org.freedesktop.DBus.Properties"
	ifObjMgr    = "org.freedesktop.DBus.ObjectManager"
	retryDelay  = 5 * time.Second
	pairTimeout = 30 * time.Second
)

var ErrNotReady = errors.New("bluetooth not ready")

// PairRequest 是一個等待使用者確認的配對請求（設計文件 §5.4）。
type PairRequest struct {
	Host, Code string
	reply      chan bool
	once       sync.Once
}

func newPairRequest(host, code string) *PairRequest {
	return &PairRequest{Host: host, Code: code, reply: make(chan bool, 1)}
}

func (r *PairRequest) Accept() { r.once.Do(func() { r.reply <- true }) }
func (r *PairRequest) Reject() { r.once.Do(func() { r.reply <- false }) }

type Events struct {
	Conn   func(state, host string)
	Pair   func(req *PairRequest) // nil 表示配對請求結束
	Paired func(host string)
}

type Options struct {
	Name   string
	Events Events
	Logf   func(format string, args ...any)
	Voxa   VoxaHandlers // 「E1 Voxa」服務的回呼（E1 接入 Voxa 設計 §5）
}

type Service struct {
	opt Options

	mu          sync.Mutex
	conn        *dbus.Conn
	ready       bool
	children    []*exec.Cmd
	died        chan error
	pending     *PairRequest
	known       map[dbus.ObjectPath]bool // 已知配對過的設備，用來判斷「剛配對成功」
	lastState   string
	lastHost    string
	battery     byte     // 電池特徵的值
	gatt        *gattApp // 已註冊的 GATT 應用；nil 表示還沒就緒
	advertising bool
}

func New(opt Options) *Service {
	if opt.Logf == nil {
		opt.Logf = func(string, ...any) {}
	}
	return &Service{opt: opt, battery: 100}
}

func (s *Service) logf(format string, args ...any) { s.opt.Logf("bt: "+format, args...) }

func (s *Service) Ready() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.ready
}

// Run 一直跑到 ctx 結束：啟動藍牙 → 監看 → 出錯就收掉，5 秒後從頭來（設計文件 §5.1）。
func (s *Service) Run(ctx context.Context) {
	go s.keepLowLatency(ctx)
	for ctx.Err() == nil {
		if err := s.up(); err != nil {
			s.logf("啟動失敗：%v", err)
		} else {
			s.logf("bt ready")
			s.logf("停止監看：%v", s.watch(ctx))
		}
		s.down(false)
		select {
		case <-ctx.Done():
			return
		case <-time.After(retryDelay):
		}
	}
}

func (s *Service) up() error {
	conn, err := dbus.ConnectSystemBus()
	if err != nil {
		return fmt.Errorf("連不上 system bus：%w", err)
	}
	s.mu.Lock()
	s.conn, s.died = conn, make(chan error, 4)
	s.mu.Unlock()
	if hasOwner(conn, busName) && hciUp() {
		s.logf("沿用已在執行的 bluetoothd")
	} else if err := s.startStack(conn); err != nil {
		return err
	}
	if err := s.configureAdapter(conn); err != nil {
		return err
	}
	if b, err := os.ReadFile(l2capDebugfs); err == nil && !hasLESMP(string(b)) {
		s.logf("警告：核心沒有 LE 配對頻道（SMP），電腦配對會逾時；可能是藍牙被別的程式用 hciconfig 開了電")
	}
	if err := s.registerAgent(conn); err != nil {
		return err
	}
	if err := s.registerGATT(conn); err != nil {
		return err
	}
	s.mu.Lock()
	s.ready, s.known = true, nil
	s.mu.Unlock()
	return s.refresh()
}

// watch 監聽 BlueZ 的訊號，有變化就重新列舉設備；子程序結束或 bluetoothd 不見了就回傳錯誤。
func (s *Service) watch(ctx context.Context) error {
	s.mu.Lock()
	conn, died := s.conn, s.died
	s.mu.Unlock()
	if err := conn.AddMatchSignal(dbus.WithMatchSender(busName)); err != nil {
		return err
	}
	sig := make(chan *dbus.Signal, 64)
	conn.Signal(sig)
	defer conn.RemoveSignal(sig)
	check := time.NewTicker(5 * time.Second)
	defer check.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case err := <-died:
			return err
		case _, ok := <-sig:
			if !ok {
				return errors.New("D-Bus 連線關閉")
			}
			if err := s.refresh(); err != nil {
				return err
			}
		case <-check.C:
			if !hasOwner(conn, busName) {
				return errors.New("bluetoothd 不見了")
			}
		}
	}
}

// down 收掉這一輪：關 D-Bus 連線、結束自己啟動的子程序；stopDaemons 時連沿用的 bluetoothd 也結束。
func (s *Service) down(stopDaemons bool) {
	s.mu.Lock()
	conn, kids, pending, was := s.conn, s.children, s.pending, s.lastState
	s.conn, s.children, s.ready, s.pending = nil, nil, false, nil
	s.gatt, s.advertising = nil, false
	s.lastState, s.lastHost = "", ""
	s.mu.Unlock()
	if pending != nil {
		pending.Reject()
	}
	if conn != nil {
		conn.Close()
	}
	for _, c := range kids {
		if c.Process != nil {
			c.Process.Kill()
		}
	}
	if stopDaemons {
		exec.Command("killall", "bluetoothd", "rtk_hciattach").Run()
	}
	if was != "" && was != "none" {
		s.emitConn("none", "")
	}
}

// Stop 在 e1d 結束時呼叫：連同 bluetoothd、rtk_hciattach 一起結束（設計文件 §5.1）。
func (s *Service) Stop() { s.down(true) }

func (s *Service) emitConn(state, host string) {
	if s.opt.Events.Conn != nil {
		s.opt.Events.Conn(state, host)
	}
}
