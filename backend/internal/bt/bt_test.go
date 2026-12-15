package bt

import (
	"testing"
	"time"

	"github.com/godbus/dbus/v5"
)

func TestConnState(t *testing.T) {
	cases := []struct {
		name        string
		devs        []devInfo
		state, host string
	}{
		{"沒有設備", nil, "none", ""},
		{"只連線、還沒配對", []devInfo{{Path: "/a", Alias: "Mac", Connected: true}}, "none", ""},
		{"配對過、沒連線", []devInfo{{Path: "/a", Alias: "MacBook Pro", Paired: true}}, "paired", "MacBook Pro"},
		{"配對且連線", []devInfo{{Path: "/a", Alias: "Old", Paired: true}, {Path: "/b", Alias: "MacBook Pro", Paired: true, Connected: true}}, "connected", "MacBook Pro"},
		{"沒有名字", []devInfo{{Path: "/a", Alias: "6C-4A-85-11-22-33", Address: "6C:4A:85:11:22:33", Paired: true, Connected: true}}, "connected", "电脑"},
	}
	for _, c := range cases {
		if st, h := connState(c.devs); st != c.state || h != c.host {
			t.Errorf("%s：%s %q，應該是 %s %q", c.name, st, h, c.state, c.host)
		}
	}
}

func TestFormatPasskey(t *testing.T) {
	for p, want := range map[uint32]string{1234: "001234", 999999: "999999", 0: "000000"} {
		if got := FormatPasskey(p); got != want {
			t.Errorf("%d → %s", p, got)
		}
	}
}

func TestParseDevices(t *testing.T) {
	objs := map[dbus.ObjectPath]map[string]map[string]dbus.Variant{
		"/org/bluez/hci0": {ifAdapter: {"Alias": dbus.MakeVariant("E1")}},
		"/org/bluez/hci0/dev_B": {ifDevice: {"Alias": dbus.MakeVariant("Mac"), "Address": dbus.MakeVariant("B"),
			"Paired": dbus.MakeVariant(true), "Connected": dbus.MakeVariant(true)}},
		"/org/bluez/hci0/dev_A": {ifDevice: {"Alias": dbus.MakeVariant("Phone")}},
	}
	got := parseDevices(objs)
	if len(got) != 2 || got[0].Path != "/org/bluez/hci0/dev_A" || got[0].Paired ||
		got[1].Alias != "Mac" || !got[1].Paired || !got[1].Connected {
		t.Fatalf("%+v", got)
	}
	if !anyConnected(got) || anyConnected(got[:1]) {
		t.Fatal("anyConnected")
	}
}

func TestAskAcceptTimeoutCancel(t *testing.T) {
	var events []*PairRequest
	s := New(Options{Events: Events{Pair: func(r *PairRequest) { events = append(events, r) }}})
	req := newPairRequest("Mac", "012345")
	time.AfterFunc(20*time.Millisecond, req.Accept)
	if !s.ask(req, time.Second) {
		t.Fatal("接受後應該回傳 true")
	}
	if len(events) != 2 || events[0] != req || events[1] != nil {
		t.Fatalf("事件 %v（應該先送請求、結束時送 nil）", events)
	}
	if s.ask(newPairRequest("Mac", "1"), 30*time.Millisecond) {
		t.Fatal("逾時應該拒絕")
	}
	r2 := newPairRequest("Mac", "2")
	time.AfterFunc(20*time.Millisecond, s.cancelAsk)
	if s.ask(r2, time.Second) {
		t.Fatal("Cancel 應該拒絕")
	}
	r2.Accept() // 已經回覆過，再呼叫不會卡住
}

// 兩段都是 E1 上 /sys/kernel/debug/bluetooth/l2cap 的實際內容：
// 先 hciconfig up 再起 bluetoothd 時只有 ATT（0x0004）；經 bluetoothd 開電後才多出 SMP（0x0006）。
func TestHasLESMP(t *testing.T) {
	without := `c4:f1:d1:4b:ac:11 (0) 00:00:00:00:00:00 (0) 4 27 0x0000 0x0000 672 0 2 3
c4:f1:d1:4b:ac:11 (1) 00:00:00:00:00:00 (0) 4 0 0x0004 0x0000 672 672 1 0
00:00:00:00:00:00 (0) 00:00:00:00:00:00 (0) 4 1 0x0000 0x0000 672 0 0 0
`
	with := "c4:f1:d1:4b:ac:11 (1) 00:00:00:00:00:00 (0) 4 0 0x0006 0x0000 672 672 1 0\n" + without
	if hasLESMP(without) {
		t.Fatal("只有 ATT 時不應該當成有 SMP")
	}
	if !hasLESMP(with) {
		t.Fatal("有 scid 0x0006 時應該當成有 SMP")
	}
	if hasLESMP("") {
		t.Fatal("空的不應該當成有 SMP")
	}
}
