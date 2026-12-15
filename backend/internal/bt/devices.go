package bt

import (
	"fmt"
	"sort"
	"strings"

	"github.com/godbus/dbus/v5"
)

type devInfo struct {
	Path                       dbus.ObjectPath
	Alias, Address             string
	Paired, Connected, Trusted bool
}

func parseDevices(objs map[dbus.ObjectPath]map[string]map[string]dbus.Variant) []devInfo {
	var out []devInfo
	for p, ifs := range objs {
		props, ok := ifs[ifDevice]
		if !ok {
			continue
		}
		d := devInfo{Path: p}
		d.Alias, _ = props["Alias"].Value().(string)
		d.Address, _ = props["Address"].Value().(string)
		d.Paired, _ = props["Paired"].Value().(bool)
		d.Connected, _ = props["Connected"].Value().(bool)
		d.Trusted, _ = props["Trusted"].Value().(bool)
		out = append(out, d)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out
}

// connState：有已配對的設備連線中 → connected；有配對過的設備 → paired；否則 none（設計文件 §5.6）。
func connState(devs []devInfo) (string, string) {
	pairedHost := ""
	for _, d := range devs {
		if d.Paired && d.Connected {
			return "connected", hostName(d.Alias, d.Address)
		}
		if d.Paired && pairedHost == "" {
			pairedHost = hostName(d.Alias, d.Address)
		}
	}
	if pairedHost != "" {
		return "paired", pairedHost
	}
	return "none", ""
}

func anyConnected(devs []devInfo) bool {
	for _, d := range devs {
		if d.Connected {
			return true
		}
	}
	return false
}

// hostName：Alias 是空的、或只是位址（BlueZ 對沒有名字的設備用 XX-XX-XX-XX-XX-XX）時用「电脑」。
func hostName(alias, addr string) string {
	if alias == "" || alias == strings.ReplaceAll(addr, ":", "-") {
		return "电脑"
	}
	return alias
}

func FormatPasskey(p uint32) string { return fmt.Sprintf("%06d", p%1000000) }

// refresh 重新列舉 BlueZ 裡的設備：更新連線狀態，把剛配對好的設備設成信任並通知（設計文件 §5.4、§5.6）。
func (s *Service) refresh() error {
	s.mu.Lock()
	conn := s.conn
	s.mu.Unlock()
	if conn == nil {
		return ErrNotReady
	}
	var objs map[dbus.ObjectPath]map[string]map[string]dbus.Variant
	if err := conn.Object(busName, "/").Call(ifObjMgr+".GetManagedObjects", 0).Store(&objs); err != nil {
		return err
	}
	devs := parseDevices(objs)
	state, host := connState(devs)

	s.mu.Lock()
	first := s.known == nil
	if first {
		s.known = map[dbus.ObjectPath]bool{}
	}
	var newly []devInfo
	for _, d := range devs {
		if d.Paired && !s.known[d.Path] {
			if !first {
				newly = append(newly, d)
			}
			s.known[d.Path] = true
		}
		if !d.Paired {
			delete(s.known, d.Path)
		}
	}
	changed := state != s.lastState || host != s.lastHost
	s.lastState, s.lastHost = state, host
	s.mu.Unlock()

	for _, d := range newly {
		name := hostName(d.Alias, d.Address)
		conn.Object(busName, d.Path).Call(ifProps+".Set", 0, ifDevice, "Trusted", dbus.MakeVariant(true))
		s.logf("已配對：%s", name)
		if s.opt.Events.Paired != nil {
			s.opt.Events.Paired(name)
		}
	}
	if changed {
		s.logf("連線狀態：%s %s", state, host)
		s.emitConn(state, host)
	}
	if err := s.updateAdvertising(conn, anyConnected(devs)); err != nil {
		s.logf("%v", err) // 廣播出錯不值得整個藍牙重來，記下來就好
	}
	return nil
}
