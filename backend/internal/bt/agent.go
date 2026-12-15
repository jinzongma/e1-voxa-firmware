package bt

import (
	"fmt"
	"time"

	"github.com/godbus/dbus/v5"
)

const agentPath = dbus.ObjectPath("/e1/agent")

// agent 實作 org.bluez.Agent1，能力宣告為 DisplayYesNo（設計文件 §5.4）。
type agent struct{ s *Service }

func rejected() *dbus.Error { return dbus.NewError("org.bluez.Error.Rejected", nil) }

func (a *agent) Release() *dbus.Error                                     { return nil }
func (a *agent) RequestPinCode(dev dbus.ObjectPath) (string, *dbus.Error) { return "", rejected() }
func (a *agent) DisplayPinCode(dev dbus.ObjectPath, pin string) *dbus.Error {
	return nil
}
func (a *agent) RequestPasskey(dev dbus.ObjectPath) (uint32, *dbus.Error) { return 0, rejected() }
func (a *agent) DisplayPasskey(dev dbus.ObjectPath, passkey uint32, entered uint16) *dbus.Error {
	return nil
}

// RequestConfirmation：把 6 位數字交給介面顯示，等使用者按右鍵接受、中鍵或左鍵拒絕；30 秒沒操作就拒絕。
func (a *agent) RequestConfirmation(dev dbus.ObjectPath, passkey uint32) *dbus.Error {
	if !a.s.ask(newPairRequest(a.s.deviceHost(dev), FormatPasskey(passkey)), pairTimeout) {
		return rejected()
	}
	return nil
}

// Mac 選了不比對數字的配對方式時會走這兩個：直接同意，不顯示配對頁。
func (a *agent) RequestAuthorization(dev dbus.ObjectPath) *dbus.Error          { return nil }
func (a *agent) AuthorizeService(dev dbus.ObjectPath, uuid string) *dbus.Error { return nil }

func (a *agent) Cancel() *dbus.Error {
	a.s.cancelAsk()
	return nil
}

func (s *Service) registerAgent(conn *dbus.Conn) error {
	if err := conn.Export(&agent{s: s}, agentPath, "org.bluez.Agent1"); err != nil {
		return err
	}
	m := conn.Object(busName, "/org/bluez")
	if err := m.Call("org.bluez.AgentManager1.RegisterAgent", 0, agentPath, "DisplayYesNo").Err; err != nil {
		return fmt.Errorf("RegisterAgent：%w", err)
	}
	if err := m.Call("org.bluez.AgentManager1.RequestDefaultAgent", 0, agentPath).Err; err != nil {
		return fmt.Errorf("RequestDefaultAgent：%w", err)
	}
	return nil
}

// ask 通知介面有配對請求，等使用者回覆或逾時；結束時一定再通知一次 nil。
func (s *Service) ask(req *PairRequest, timeout time.Duration) bool {
	s.mu.Lock()
	s.pending = req
	s.mu.Unlock()
	s.emitPair(req)
	var ok bool
	select {
	case ok = <-req.reply:
	case <-time.After(timeout):
	}
	s.mu.Lock()
	if s.pending == req {
		s.pending = nil
	}
	s.mu.Unlock()
	s.emitPair(nil)
	return ok
}

func (s *Service) cancelAsk() {
	s.mu.Lock()
	r := s.pending
	s.mu.Unlock()
	if r != nil {
		r.Reject()
	}
}

func (s *Service) emitPair(req *PairRequest) {
	if s.opt.Events.Pair != nil {
		s.opt.Events.Pair(req)
	}
}

func (s *Service) deviceHost(dev dbus.ObjectPath) string {
	s.mu.Lock()
	conn := s.conn
	s.mu.Unlock()
	if conn == nil {
		return "电脑"
	}
	var alias, addr string
	o := conn.Object(busName, dev)
	if v, err := o.GetProperty(ifDevice + ".Alias"); err == nil {
		alias, _ = v.Value().(string)
	}
	if v, err := o.GetProperty(ifDevice + ".Address"); err == nil {
		addr, _ = v.Value().(string)
	}
	return hostName(alias, addr)
}
