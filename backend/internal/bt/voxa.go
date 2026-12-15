package bt

import (
	"encoding/json"
	"errors"
	"fmt"
	"sync"
)

// VoxaUUID 是「E1 Voxa」服務和特徵的 UUID（E1 接入 Voxa 設計 §5.1）：1 服務、2 events、3 info、4 config、5 wifi、6 cmd。
func VoxaUUID(x uint16) string { return fmt.Sprintf("6e1a%04x-7a5e-4c6b-9f0e-5d1e1a0e1d00", x) }

// VoxaHandlers 是「E1 Voxa」服務的回呼；Info、Config、Wifi 回傳 JSON，Cmd 回錯誤時這次寫入失敗。
type VoxaHandlers struct {
	Info, Config, Wifi func() []byte
	Cmd                func(b []byte) error
	Subscribed         func(on bool)
}

// voxaMax 和 voxa.MaxValue 一樣（每則 JSON 最多 512 位元組）。
const voxaMax = 512

var (
	errOffset  = errors.New("分段寫入的 offset 接不上")
	errTooLong = errors.New("指令超過 512 位元組")
)

// assembler 把分段寫入（prepare write：每段帶 offset）接回一則完整的 JSON。
// 還不是完整的 JSON 就先存著；語法壞掉的 JSON 和前半段分不出來，下一則 offset 0 的寫入會把它清掉。
type assembler struct {
	mu  sync.Mutex
	buf []byte
}

func (a *assembler) add(b []byte, off int) ([]byte, bool, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if off == 0 {
		a.buf = a.buf[:0]
	}
	if off != len(a.buf) {
		a.buf = a.buf[:0]
		return nil, false, errOffset
	}
	a.buf = append(a.buf, b...)
	if len(a.buf) > voxaMax {
		a.buf = a.buf[:0]
		return nil, false, errTooLong
	}
	if !json.Valid(a.buf) {
		return nil, false, nil
	}
	msg := append([]byte(nil), a.buf...)
	a.buf = a.buf[:0]
	return msg, true, nil
}

func orEmpty(f func() []byte) func() []byte {
	if f == nil {
		return konst([]byte("{}"))
	}
	return f
}

// addVoxa 在 GATT 應用最後加上「E1 Voxa」服務（設計 §5.1）。
func (a *gattApp) addVoxa(svc func(int, string) string, chr func(string, int, string, []string, func() []byte, bool) *object, v VoxaHandlers) {
	x := svc(3, VoxaUUID(1))
	a.voxaEvents = chr(x, 0, VoxaUUID(2), []string{"encrypt-read", "notify"}, konst([]byte("{}")), true)
	a.voxaEvents.onNotify = v.Subscribed
	chr(x, 1, VoxaUUID(3), []string{"encrypt-read"}, orEmpty(v.Info), false)
	chr(x, 2, VoxaUUID(4), []string{"encrypt-read"}, orEmpty(v.Config), false)
	chr(x, 3, VoxaUUID(5), []string{"encrypt-read"}, orEmpty(v.Wifi), false)
	cmd := chr(x, 4, VoxaUUID(6), []string{"encrypt-write"}, nil, false)
	asm := &assembler{}
	cmd.write = func(b []byte, off int) error {
		msg, ok, err := asm.add(b, off)
		if err != nil || !ok || v.Cmd == nil {
			return err
		}
		return v.Cmd(msg)
	}
}

// NotifyVoxa 送一則事件給 Voxa（設計 §5.3）。
func (s *Service) NotifyVoxa(b []byte) error {
	if len(b) > voxaMax {
		return errTooLong
	}
	s.mu.Lock()
	conn, app, ready := s.conn, s.gatt, s.ready
	s.mu.Unlock()
	if !ready || app == nil || app.voxaEvents == nil {
		return ErrNotReady
	}
	return emitValue(conn, app.voxaEvents, b)
}
