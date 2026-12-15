package wifi

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Runner 執行一個外部指令，回傳標準輸出加標準錯誤。
type Runner func(name string, args ...string) (string, error)

// Exec 是真的執行器。
func Exec(name string, args ...string) (string, error) {
	out, err := exec.Command(name, args...).CombinedOutput()
	return string(out), err
}

var (
	ErrAuth     = errors.New("auth")     // 四向交握失敗（密碼錯）
	ErrNotFound = errors.New("notfound") // 掃不到
	ErrTimeout  = errors.New("timeout")
	ErrBusy     = errors.New("busy") // 已經有一個加入或刪除在進行
)

// Code 是 ack 裡的錯誤代碼（設計 §7.3）。
func Code(err error) string {
	for _, e := range []error{ErrAuth, ErrNotFound, ErrTimeout, ErrBusy} {
		if errors.Is(err, e) {
			return e.Error()
		}
	}
	return "failed"
}

const (
	Iface       = "wlan0"
	ConfPath    = "/data/cfg/wpa_supplicant.conf"
	joinPoll    = 500 * time.Millisecond
	scanWait    = 3 * time.Second
	noIPRestart = 15 * time.Second
)

// Manager 管 wpa_supplicant 和 udhcpc（設計 §7.3）。方法可以從不同 goroutine 呼叫。
type Manager struct {
	run         Runner
	logf        func(string, ...any)
	now         func() time.Time
	sleep       func(time.Duration)
	JoinTimeout time.Duration

	mu        sync.Mutex
	st        Status
	saved     []Saved
	scan      []AP
	busy      bool
	noIPSince time.Time
	lastNet   int // 上一次（不在 busy 中）看到 COMPLETED 的網路編號（Status.ID），Join 成功也會更新；-1 表示還沒有過

	statusFails int       // 連續幾次 wpa_cli status 失敗
	ensureFails int       // 連續幾次 Ensure 沒有找到能用的 wpa_supplicant
	ensureNext  time.Time // 退避中：這之前 Ensure 不再嘗試
}

func NewManager(run Runner, logf func(string, ...any)) *Manager {
	if logf == nil {
		logf = func(string, ...any) {}
	}
	return &Manager{run: run, logf: logf, now: time.Now, sleep: time.Sleep, JoinTimeout: 20 * time.Second, st: Status{State: "off"},
		lastNet: -1}
}

// redact 把參數裡 psk 後面那個值換成 ***（設計 §7.3：日誌不記 psk）。
func redact(args []string) string {
	a := append([]string(nil), args...)
	for i := 0; i+1 < len(a); i++ {
		if a[i] == "psk" {
			a[i+1] = "***"
		}
	}
	return strings.Join(a, " ")
}

func (m *Manager) cli(args ...string) (string, error) {
	out, err := m.run("wpa_cli", append([]string{"-i", Iface}, args...)...)
	if err != nil {
		return out, fmt.Errorf("wpa_cli %s：%v", redact(args), err)
	}
	return out, nil
}

func (m *Manager) ok(args ...string) error {
	out, err := m.cli(args...)
	if err != nil {
		return err
	}
	if !strings.Contains(out, "OK") {
		return fmt.Errorf("wpa_cli %s：%s", redact(args), strings.TrimSpace(out))
	}
	return nil
}

// Ensure：wpa_supplicant 沒在跑就啟動它和 udhcpc（設計 §7.3）。
//
// 已經有 wpa_supplicant 行程（只是 ctrl 沒回應）就不再起第二個；連續 3 次沒找到能用的就退避：
// 30 秒、60 秒……最多 5 分鐘，不再每 5 秒重試一次。
func (m *Manager) Ensure() error {
	if out, err := m.cli("ping"); err == nil && strings.Contains(out, "PONG") {
		m.mu.Lock()
		m.ensureFails, m.ensureNext = 0, time.Time{}
		m.mu.Unlock()
		return nil
	}
	m.mu.Lock()
	wait := m.ensureNext.Sub(m.now())
	m.mu.Unlock()
	if wait > 0 {
		return nil // 退避中
	}
	err := m.startSupplicant()
	m.mu.Lock()
	m.ensureFails++
	if m.ensureFails >= 3 {
		delay := min(30*time.Second<<min(m.ensureFails-3, 4), 5*time.Minute) // 位移要設上限，次數多了會溢位
		m.ensureNext = m.now().Add(delay)
	}
	m.mu.Unlock()
	return err
}

func (m *Manager) startSupplicant() error {
	// 行程還在（pid 檔或 pidof）就不要再起一個：兩個 wpa_supplicant 會搶同一個介面
	if _, err := m.run("sh", "-c", "pidof wpa_supplicant >/dev/null 2>&1 || "+
		"{ [ -f /tmp/wpa_supplicant.pid ] && kill -0 $(cat /tmp/wpa_supplicant.pid) 2>/dev/null; }"); err == nil {
		return fmt.Errorf("wpa_supplicant 在跑但 wpa_cli 沒有回應")
	}
	m.logf("wifi: 啟動 wpa_supplicant")
	if _, err := m.run("sh", "-c", "wpa_supplicant -B -i "+Iface+" -D nl80211,wext -c "+ConfPath+
		" -P /tmp/wpa_supplicant.pid </dev/null >/dev/null 2>&1"); err != nil {
		return fmt.Errorf("wpa_supplicant：%w", err)
	}
	m.restartDHCP()
	return nil
}

// restartDHCP 重開 udhcpc：換了網路時舊的租約不會自己換。在背景跑，不擋住呼叫者；
// 用 setsid 脫離啟動它的 shell 的 session（實機上從 adb 啟動 e1d 時，session 結束會連帶殺掉背景的 udhcpc）。
func (m *Manager) restartDHCP() {
	m.run("sh", "-c", "[ -f /tmp/udhcpc.pid ] && kill $(cat /tmp/udhcpc.pid) 2>/dev/null; "+
		"setsid udhcpc -i "+Iface+" -b -R -p /tmp/udhcpc.pid </dev/null >/dev/null 2>&1 &")
}

// savedNow 讀已存的網路；ok 表示 wpa_cli 指令成功（沒有任何網路時回傳空的 slice 而不是失敗）。
func (m *Manager) savedNow() ([]Saved, bool) {
	out, err := m.cli("list_networks")
	if err != nil {
		return nil, false
	}
	s := ParseListNetworks(out)
	if s == nil {
		s = []Saved{}
	}
	return s, true
}

func (m *Manager) refreshSaved() {
	if s, ok := m.savedNow(); ok {
		m.mu.Lock()
		m.saved = s
		m.mu.Unlock()
	}
}

// Poll 讀一次狀態、訊號、已存的網路。連上了卻一直沒有 IP（udhcpc 不在了）就重開 udhcpc。
//
// 換到另一個網路（COMPLETED 的網路編號和上一次 COMPLETED 的不同，不是第一次，也不在 Join／Forget／Scan 中）時
// 清掉 wlan0 的位址再重開 udhcpc：真機遇過 rfkill 解除後 wpa_supplicant 自己選了另一個已存網路，
// 介面卻留著舊網路的 IP，wpa_cli status 也回報它，Voxa 照著連就連不上推流。這次回報的 IP 清成空的，
// 新租約到了下一次 Poll 自然回報。同一個網路換 AP（編號一樣）不重拿；系統另外的 dhcpcd 不去動。
// busy 時不記也不重拿：Join 成功時自己記下新網路（它已經重開過 udhcpc）；Scan、Forget 期間換的網路，
// 結束後的 Poll 會補拿。
func (m *Manager) Poll() Status {
	st := Status{State: "off"}
	out, err := m.cli("status")
	if err == nil {
		st = ParseStatus(out)
		if st.State == "connected" {
			if out, err := m.cli("signal_poll"); err == nil {
				st.RSSI = ParseRSSI(out)
			}
		}
	}
	m.refreshSaved()
	m.mu.Lock()
	if err == nil {
		m.statusFails = 0
	} else if m.statusFails++; m.statusFails < 2 {
		st = m.st // 只失敗一次：沿用上次的狀態，免得一次偶發的失敗就回報「沒有 IP」而中斷聲音擷取
	}
	renew := false
	if st.wpa == "COMPLETED" && st.ID >= 0 && !m.busy {
		renew = m.lastNet >= 0 && st.ID != m.lastNet
		m.lastNet = st.ID
	}
	if renew {
		st.IP, st.State = "", stateOf(st.wpa, "") // flush 之後本來也拿不到，免得把舊網路的 IP 告訴 Voxa
	}
	m.st = st
	restart := false
	if st.wpa == "COMPLETED" && st.IP == "" && !m.busy {
		if m.noIPSince.IsZero() {
			m.noIPSince = m.now()
		} else if m.now().Sub(m.noIPSince) > noIPRestart {
			restart, m.noIPSince = true, time.Time{}
		}
	} else {
		m.noIPSince = time.Time{}
	}
	if renew {
		restart, m.noIPSince = false, m.now() // 剛重開 udhcpc：「一直沒有 IP」從現在算
	}
	m.mu.Unlock()
	switch {
	case renew:
		m.logf("wifi: 換到另一個網路 %q（網路 %d），清掉舊的 IP、重新拿 IP", st.SSID, st.ID)
		if out, err := m.run("ip", "addr", "flush", "dev", Iface); err != nil {
			m.logf("wifi: ip addr flush dev %s：%v %s", Iface, err, strings.TrimSpace(out))
		}
		m.restartDHCP()
	case restart:
		m.logf("wifi: 連上了但一直沒有 IP，重開 udhcpc")
		m.restartDHCP()
	}
	return st
}

// Run 每 every 檢查一次：wpa_supplicant 沒在跑（包括意外結束）就啟動；狀態、網路或 IP 變了就呼叫 onChange。
func (m *Manager) Run(ctx context.Context, every time.Duration, onChange func(Status)) {
	var last Status
	first := true
	for {
		if err := m.Ensure(); err != nil {
			m.logf("wifi: %v，%v 後重試", err, every)
		}
		st := m.Poll()
		if first || !st.Same(last) {
			first, last = false, st
			m.logf("wifi: %s %q %s", st.State, st.SSID, st.IP)
			onChange(st)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(every):
		}
	}
}

func (m *Manager) Status() Status {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.st
}

func (m *Manager) Saved() []Saved {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]Saved(nil), m.saved...)
}

func (m *Manager) LastScan() []AP {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]AP(nil), m.scan...)
}

// Scan 掃描並等 3 秒讀結果。
func (m *Manager) Scan() error {
	if !m.begin() {
		return ErrBusy
	}
	defer m.end()
	if err := m.ok("scan"); err != nil && !strings.Contains(err.Error(), "FAIL-BUSY") {
		return err
	}
	m.sleep(scanWait)
	out, err := m.cli("scan_results")
	if err != nil {
		return err
	}
	aps := ParseScanResults(out)
	m.mu.Lock()
	m.scan = aps
	m.mu.Unlock()
	return nil
}

func (m *Manager) begin() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.busy {
		return false
	}
	m.busy = true
	return true
}

func (m *Manager) end() {
	m.mu.Lock()
	m.busy = false
	m.mu.Unlock()
}

func (m *Manager) tempDisabled(id string) bool {
	saved, _ := m.savedNow()
	for _, s := range saved {
		if strconv.Itoa(s.ID) == id && s.tempDisabled {
			return true
		}
	}
	return false
}

func (m *Manager) inScan(ssid []byte) bool {
	out, err := m.cli("scan_results")
	if err != nil {
		return false
	}
	for _, ap := range ParseScanResults(out) {
		if bytes.Equal(ap.SSID, ssid) {
			return true
		}
	}
	return false
}

func (m *Manager) rollback(id string) {
	m.ok("remove_network", id)
	m.ok("reassociate")
	m.restartDHCP()
	m.refreshSaved()
}

// Join 加入網路（設計 §7.3）：新增並設成最優先，最多等 20 秒到 COMPLETED 而且拿到 IP；
// 成功就存檔（並刪掉舊的同名網路），失敗就刪掉新加的、回到原本的網路。psk 是 64 個十六進位字元，空字串表示開放網路。
func (m *Manager) Join(ssid []byte, psk string, hidden bool) error {
	if !m.begin() {
		return ErrBusy
	}
	defer m.end()
	before, _ := m.savedNow()
	prio := 0
	for _, s := range before {
		if out, err := m.cli("get_network", strconv.Itoa(s.ID), "priority"); err == nil {
			if p, err := strconv.Atoi(strings.TrimSpace(out)); err == nil {
				prio = max(prio, p)
			}
		}
	}
	out, err := m.cli("add_network")
	if err != nil {
		return err
	}
	lines := strings.Fields(out)
	if len(lines) == 0 {
		return fmt.Errorf("add_network 沒有回傳編號")
	}
	id := lines[len(lines)-1]
	if _, err := strconv.Atoi(id); err != nil {
		return fmt.Errorf("add_network：%q", out)
	}
	m.logf("wifi: 加入 %q（網路 %s）", ssid, id)
	set := [][2]string{{"ssid", hex.EncodeToString(ssid)}}
	if psk != "" {
		set = append(set, [2]string{"psk", psk})
	} else {
		set = append(set, [2]string{"key_mgmt", "NONE"})
	}
	if hidden {
		set = append(set, [2]string{"scan_ssid", "1"})
	}
	set = append(set, [2]string{"priority", strconv.Itoa(prio + 1)})
	for _, kv := range set {
		if err := m.ok("set_network", id, kv[0], kv[1]); err != nil {
			m.rollback(id)
			return err
		}
	}
	m.ok("enable_network", id)
	m.ok("reassociate")
	deadline := m.now().Add(m.JoinTimeout)
	handshake, dhcp, completed := false, false, false
	for m.now().Before(deadline) {
		m.sleep(joinPoll)
		out, err := m.cli("status")
		if err != nil {
			continue
		}
		st := ParseStatus(out)
		// 還要確認 status 的 id 是剛加的網路，免得把原本連著的同名網路當成成功
		mine := bytes.Equal(st.SSID, ssid) && strconv.Itoa(st.ID) == id
		if mine && (st.wpa == "4WAY_HANDSHAKE" || st.wpa == "GROUP_HANDSHAKE") {
			handshake = true
		}
		if mine && st.wpa == "COMPLETED" {
			completed = true
			if !dhcp {
				m.restartDHCP()
				dhcp = true
			}
			if st.IP != "" {
				m.mu.Lock()
				m.lastNet = st.ID // 已經重開過 udhcpc、拿到新的 IP：之後的 Poll 不能當成換了網路再清掉重拿（存檔失敗也一樣連著）
				m.mu.Unlock()
				for _, s := range before {
					if bytes.Equal(s.SSID, ssid) {
						m.ok("remove_network", strconv.Itoa(s.ID))
					}
				}
				if err := m.ok("save_config"); err != nil {
					return err
				}
				m.refreshSaved()
				m.logf("wifi: 已連上 %q，IP %s", ssid, st.IP)
				return nil
			}
		}
		if m.tempDisabled(id) {
			handshake = true
			break
		}
	}
	m.rollback(id)
	switch {
	case completed: // 已經連上 AP（密碼對）但 DHCP 一直沒給 IP：不是密碼問題
		m.logf("wifi: 加入 %q 失敗：連上了但 %v 內沒有拿到 IP", ssid, m.JoinTimeout)
		return ErrTimeout
	case handshake:
		m.logf("wifi: 加入 %q 失敗：密碼不對", ssid)
		return ErrAuth
	case !hidden && !m.inScan(ssid):
		m.logf("wifi: 加入 %q 失敗：掃不到", ssid)
		return ErrNotFound
	}
	m.logf("wifi: 加入 %q 逾時", ssid)
	return ErrTimeout
}

// Forget 刪掉已存的網路並存檔（設計 §7.3）。
func (m *Manager) Forget(ssid []byte) error {
	if !m.begin() {
		return ErrBusy
	}
	defer m.end()
	found := false
	saved, _ := m.savedNow()
	for _, s := range saved {
		if bytes.Equal(s.SSID, ssid) {
			found = true
			if err := m.ok("remove_network", strconv.Itoa(s.ID)); err != nil {
				return err
			}
		}
	}
	if !found {
		return ErrNotFound
	}
	if err := m.ok("save_config"); err != nil {
		return err
	}
	m.refreshSaved()
	m.logf("wifi: 已刪除 %q", ssid)
	return nil
}
