package bt

import (
	"bytes"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/godbus/dbus/v5"

	"e1d/internal/hid"
)

func findChar(a *gattApp, uuid string) *object {
	for _, o := range a.objs {
		if o.iface == ifChar && o.props["UUID"].Value() == uuid {
			return o
		}
	}
	return nil
}

func findDesc(a *gattApp, char dbus.ObjectPath) *object {
	for _, o := range a.objs {
		if o.iface == ifDesc && o.props["Characteristic"].Value() == char {
			return o
		}
	}
	return nil
}

func read(t *testing.T, o *object) []byte {
	t.Helper()
	if o == nil {
		t.Fatal("找不到物件")
	}
	var v []byte
	var err *dbus.Error
	if o.iface == ifDesc {
		v, err = (descIface{o: o}).ReadValue(nil)
	} else {
		v, err = (charIface{o: o}).ReadValue(nil)
	}
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestBuildAppStructure(t *testing.T) {
	a := buildApp(func() byte { return 42 }, VoxaHandlers{})
	seen := map[dbus.ObjectPath]bool{}
	count := map[string]int{}
	for _, o := range a.objs {
		if seen[o.path] {
			t.Fatalf("路徑重複：%s", o.path)
		}
		seen[o.path] = true
		count[o.iface]++
	}
	if count[ifSvc] != 4 || count[ifChar] != 15 || count[ifDesc] != 3 {
		t.Fatalf("%v", count)
	}
	if objs, _ := a.GetManagedObjects(); len(objs) != len(a.objs) {
		t.Fatal("GetManagedObjects 少了物件")
	}
	for id, size := range map[int]int{hid.ReportMouse: 7, hid.ReportKeyboard: 8, hid.ReportFn: 1} {
		c := a.reports[id]
		if flags := c.props["Flags"].Value().([]string); strings.Join(flags, ",") != "encrypt-read,notify" {
			t.Errorf("報告 %d 的 flags %v", id, flags)
		}
		if got := len(read(t, c)); got != size {
			t.Errorf("報告 %d 長度 %d", id, got)
		}
		if got := read(t, findDesc(a, c.path)); !bytes.Equal(got, []byte{byte(id), 1}) {
			t.Errorf("報告 %d 的 Report Reference = % X", id, got)
		}
	}
	if got := read(t, a.battery); !bytes.Equal(got, []byte{42}) {
		t.Errorf("電量 % X", got)
	}
	rm := findChar(a, uuid16(0x2A4B))
	if !bytes.Equal(read(t, rm), hid.ReportMap) || rm.props["Flags"].Value().([]string)[0] != "encrypt-read" {
		t.Error("Report Map 的內容或旗標不對")
	}
	if got := read(t, findChar(a, uuid16(0x2A50))); !bytes.Equal(got, []byte{0x02, 0x6B, 0x1D, 0x10, 0x0E, 0x00, 0x01}) {
		t.Errorf("PnP ID % X", got)
	}
	if got := read(t, findChar(a, uuid16(0x2A4A))); !bytes.Equal(got, []byte{0x11, 0x01, 0x00, 0x02}) {
		t.Errorf("HID Information % X", got)
	}
}

func TestReadValueOffset(t *testing.T) {
	o := &object{iface: ifChar, read: konst([]byte{1, 2, 3, 4, 5})}
	got, _ := (charIface{o: o}).ReadValue(map[string]dbus.Variant{"offset": dbus.MakeVariant(uint16(3))})
	if !bytes.Equal(got, []byte{4, 5}) {
		t.Fatalf("% X", got)
	}
	got, _ = (charIface{o: o}).ReadValue(map[string]dbus.Variant{"offset": dbus.MakeVariant(uint16(9))})
	if len(got) != 0 {
		t.Fatalf("超出長度應該回傳空的：% X", got)
	}
}

func TestAdvProps(t *testing.T) {
	p := advProps("E1 触控板")
	if p["Type"].Value() != "peripheral" || p["Appearance"].Value() != uint16(0x03C2) ||
		p["LocalName"].Value() != "E1 触控板" || len("E1 触控板") != 12 {
		t.Fatalf("%v", p)
	}
	if u := p["ServiceUUIDs"].Value().([]string); len(u) != 1 || u[0] != uuid16(0x1812) {
		t.Fatalf("%v", u)
	}
}

func TestPropsIfaceIsReadOnly(t *testing.T) {
	o := &object{iface: ifAdv, props: advProps("x")}
	p := propsIface{o: o}
	if v, err := p.Get(ifAdv, "Type"); err != nil || v.Value() != "peripheral" {
		t.Fatalf("%v %v", v, err)
	}
	if _, err := p.Get(ifAdv, "Nope"); err == nil {
		t.Fatal("沒有的屬性應該回傳錯誤")
	}
	if err := p.Set(ifAdv, "Type", dbus.MakeVariant("x")); err == nil {
		t.Fatal("屬性是唯讀的")
	}
	if all, _ := p.GetAll("other.iface"); len(all) != 0 {
		t.Fatal("別的介面應該是空的")
	}
}

// 第一期的三個服務一個字都不能改（E1 接入 Voxa 設計 §5.1）：順序、UUID、旗標都一樣，handle 才不會變。
func TestFirstThreeServicesUnchanged(t *testing.T) {
	type row struct{ path, iface, uuid, flags string }
	want := []row{
		{"/e1/app/service0", ifSvc, uuid16(0x1812), ""},
		{"/e1/app/service0/char0", ifChar, uuid16(0x2A4E), "read,write-without-response"},
		{"/e1/app/service0/char1", ifChar, uuid16(0x2A4A), "read"},
		{"/e1/app/service0/char2", ifChar, uuid16(0x2A4C), "write-without-response"},
		{"/e1/app/service0/char3", ifChar, uuid16(0x2A4B), "encrypt-read"},
		{"/e1/app/service0/char4", ifChar, uuid16(0x2A4D), "encrypt-read,notify"},
		{"/e1/app/service0/char4/desc0", ifDesc, uuid16(0x2908), "read"},
		{"/e1/app/service0/char5", ifChar, uuid16(0x2A4D), "encrypt-read,notify"},
		{"/e1/app/service0/char5/desc0", ifDesc, uuid16(0x2908), "read"},
		{"/e1/app/service0/char6", ifChar, uuid16(0x2A4D), "encrypt-read,notify"},
		{"/e1/app/service0/char6/desc0", ifDesc, uuid16(0x2908), "read"},
		{"/e1/app/service1", ifSvc, uuid16(0x180F), ""},
		{"/e1/app/service1/char0", ifChar, uuid16(0x2A19), "read,notify"},
		{"/e1/app/service2", ifSvc, uuid16(0x180A), ""},
		{"/e1/app/service2/char0", ifChar, uuid16(0x2A29), "read"},
		{"/e1/app/service2/char1", ifChar, uuid16(0x2A50), "read"},
	}
	a := buildApp(func() byte { return 42 }, VoxaHandlers{})
	if len(a.objs) < len(want) {
		t.Fatalf("只有 %d 個物件", len(a.objs))
	}
	for i, w := range want {
		o := a.objs[i]
		flags := ""
		if f, ok := o.props["Flags"]; ok {
			flags = strings.Join(f.Value().([]string), ",")
		}
		if got := (row{string(o.path), o.iface, o.props["UUID"].Value().(string), flags}); got != w {
			t.Errorf("第 %d 個物件 %+v，要 %+v", i, got, w)
		}
	}
	for _, o := range a.objs[len(want):] {
		if !strings.HasPrefix(string(o.path), "/e1/app/service3") {
			t.Errorf("新的物件都要在第四個服務裡：%s", o.path)
		}
	}
}

func TestVoxaService(t *testing.T) {
	var cmds []string
	var subs []bool
	a := buildApp(func() byte { return 1 }, VoxaHandlers{
		Info:   func() []byte { return []byte(`{"proto":1}`) },
		Config: func() []byte { return []byte(`{"c":1}`) },
		Wifi:   func() []byte { return []byte(`{"w":1}`) },
		Cmd: func(b []byte) error {
			cmds = append(cmds, string(b))
			if strings.Contains(string(b), `"bad"`) {
				return errors.New("bad")
			}
			return nil
		},
		Subscribed: func(on bool) { subs = append(subs, on) },
	})
	svc := a.objs[16]
	if svc.iface != ifSvc || svc.props["UUID"].Value() != "6e1a0001-7a5e-4c6b-9f0e-5d1e1a0e1d00" {
		t.Fatalf("第四個服務：%v", svc.props)
	}
	ev := findChar(a, VoxaUUID(2))
	if ev == nil || ev != a.voxaEvents || strings.Join(ev.props["Flags"].Value().([]string), ",") != "encrypt-read,notify" {
		t.Fatal("events 特徵")
	}
	for x, want := range map[uint16]string{3: `{"proto":1}`, 4: `{"c":1}`, 5: `{"w":1}`} {
		c := findChar(a, VoxaUUID(x))
		if string(read(t, c)) != want || strings.Join(c.props["Flags"].Value().([]string), ",") != "encrypt-read" {
			t.Errorf("特徵 %x", x)
		}
	}
	co := findChar(a, VoxaUUID(6))
	if f := co.props["Flags"].Value().([]string); len(f) != 1 || f[0] != "encrypt-write" {
		t.Fatalf("cmd 旗標 %v", f)
	}
	cmd := charIface{o: co}
	if err := cmd.WriteValue([]byte(`{"id":1,"do":"ping"}`), nil); err != nil {
		t.Fatal(err)
	}
	msg := `{"id":2,"do":"config","config":{"labels":{"left":"回车","right":"麦克风"}}}`
	for off := 0; off < len(msg); off += 20 { // BlueZ 對 prepare write 每段呼叫一次 WriteValue
		end := min(off+20, len(msg))
		if err := cmd.WriteValue([]byte(msg[off:end]), map[string]dbus.Variant{"offset": dbus.MakeVariant(uint16(off))}); err != nil {
			t.Fatal(err)
		}
	}
	if err := cmd.WriteValue([]byte(`{"id":3,"do":"bad"}`), nil); err == nil {
		t.Fatal("Cmd 回錯誤時寫入要失敗")
	}
	if err := cmd.WriteValue([]byte(`xx`), map[string]dbus.Variant{"offset": dbus.MakeVariant(uint16(99))}); err == nil {
		t.Fatal("offset 接不上要失敗")
	}
	if len(cmds) != 3 || cmds[1] != msg {
		t.Fatalf("%q", cmds)
	}
	ci := charIface{o: ev}
	ci.StartNotify()
	ci.StopNotify()
	if !slices.Equal(subs, []bool{true, false}) {
		t.Fatalf("訂閱、取消訂閱要通知：%v", subs)
	}
}

func TestAssemblerRejectsTooLong(t *testing.T) {
	var a assembler
	if _, _, err := a.add([]byte(`{"x":"`+strings.Repeat("y", 520)), 0); err == nil {
		t.Fatal("超過 512 位元組要失敗")
	}
}

// 前三個服務的每個屬性、讀回的位元組、有沒有讀寫處理函式都釘住（E1 接入 Voxa 設計 §5.1）。
func TestFirstThreeServicesFullProps(t *testing.T) {
	a := buildApp(func() byte { return 42 }, VoxaHandlers{})
	svcPath := func(n int) dbus.ObjectPath { return dbus.ObjectPath(fmt.Sprintf("/e1/app/service%d", n)) }
	zeros := func(n int) []byte { return make([]byte, n) }
	type exp struct {
		keys    string // 排序後的屬性名稱
		service dbus.ObjectPath
		char    dbus.ObjectPath
		primary bool
		notify  bool // 有 Notifying=false、Value=[]
		read    []byte
		hasRead bool
		hasWr   bool
	}
	pnp := []byte{0x02, 0x6B, 0x1D, 0x10, 0x0E, 0x00, 0x01}
	want := []exp{
		{keys: "Primary,UUID", primary: true},
		{keys: "Flags,Service,UUID", service: svcPath(0), read: []byte{0x01}, hasRead: true, hasWr: true},
		{keys: "Flags,Service,UUID", service: svcPath(0), read: []byte{0x11, 0x01, 0x00, 0x02}, hasRead: true},
		{keys: "Flags,Service,UUID", service: svcPath(0), hasWr: true},
		{keys: "Flags,Service,UUID", service: svcPath(0), read: hid.ReportMap, hasRead: true},
		{keys: "Flags,Notifying,Service,UUID,Value", service: svcPath(0), notify: true, read: zeros(7), hasRead: true},
		{keys: "Characteristic,Flags,UUID", char: "/e1/app/service0/char4", read: []byte{byte(hid.ReportMouse), 0x01}, hasRead: true},
		{keys: "Flags,Notifying,Service,UUID,Value", service: svcPath(0), notify: true, read: zeros(8), hasRead: true},
		{keys: "Characteristic,Flags,UUID", char: "/e1/app/service0/char5", read: []byte{byte(hid.ReportKeyboard), 0x01}, hasRead: true},
		{keys: "Flags,Notifying,Service,UUID,Value", service: svcPath(0), notify: true, read: zeros(1), hasRead: true},
		{keys: "Characteristic,Flags,UUID", char: "/e1/app/service0/char6", read: []byte{byte(hid.ReportFn), 0x01}, hasRead: true},
		{keys: "Primary,UUID", primary: true},
		{keys: "Flags,Notifying,Service,UUID,Value", service: svcPath(1), notify: true, read: []byte{42}, hasRead: true},
		{keys: "Primary,UUID", primary: true},
		{keys: "Flags,Service,UUID", service: svcPath(2), read: []byte("E1"), hasRead: true},
		{keys: "Flags,Service,UUID", service: svcPath(2), read: pnp, hasRead: true},
	}
	for i, w := range want {
		o := a.objs[i]
		keys := make([]string, 0, len(o.props))
		for k := range o.props {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		if got := strings.Join(keys, ","); got != w.keys {
			t.Errorf("物件 %d (%s) 屬性 %s，要 %s", i, o.path, got, w.keys)
		}
		if v, ok := o.props["Service"]; ok && v.Value() != w.service {
			t.Errorf("物件 %d Service %v", i, v.Value())
		}
		if v, ok := o.props["Characteristic"]; ok && v.Value() != w.char {
			t.Errorf("物件 %d Characteristic %v", i, v.Value())
		}
		if v, ok := o.props["Primary"]; ok && v.Value() != w.primary {
			t.Errorf("物件 %d Primary %v", i, v.Value())
		}
		if w.notify {
			if o.props["Notifying"].Value() != false || !bytes.Equal(o.props["Value"].Value().([]byte), []byte{}) {
				t.Errorf("物件 %d Notifying/Value 初始值", i)
			}
		}
		if (o.read != nil) != w.hasRead || (o.write != nil) != w.hasWr {
			t.Errorf("物件 %d read/write 處理函式 %v/%v", i, o.read != nil, o.write != nil)
		}
		if w.hasRead && !bytes.Equal(o.read(), w.read) {
			t.Errorf("物件 %d 讀回 %x，要 %x", i, o.read(), w.read)
		}
	}
	// HID 的兩個 write 特徵：offset 0 和非 0 都收下、回 nil。
	for _, i := range []int{1, 3} {
		for _, off := range []int{0, 5} {
			if err := a.objs[i].write([]byte{1, 2}, off); err != nil {
				t.Errorf("物件 %d offset %d 寫入應回 nil：%v", i, off, err)
			}
		}
	}
}

func TestAssemblerTable(t *testing.T) {
	type step struct {
		in   string
		off  int
		msg  string // 非空表示要收到這則完整訊息
		fail bool
	}
	big := strings.Repeat("y", 200)
	cases := []struct {
		name  string
		steps []step
	}{
		{"壞掉的 JSON 靜默丟掉", []step{{in: `{"a":}`}, {in: `{"a":1}`, off: 0, msg: `{"a":1}`}}},
		{"中途 offset 0 丟掉前半", []step{{in: `{"a":"x`}, {in: `{"b":2}`, msg: `{"b":2}`}}},
		{"中途有缺口要失敗並重置", []step{{in: `{"a":"x`}, {in: `y"}`, off: 50, fail: true}, {in: `y"}`, off: 7, fail: true}}},
		{"多段累積超過 512 要失敗並重置", []step{
			{in: `{"x":"` + big}, {in: big, off: 206}, {in: big, off: 406, fail: true},
			{in: `{"ok":1}`, msg: `{"ok":1}`}}},
		{"送完一則後非 0 offset 要失敗", []step{{in: `{"a":1}`, msg: `{"a":1}`}, {in: `{"b":2}`, off: 7, fail: true}}},
	}
	for _, c := range cases {
		var a assembler
		for i, s := range c.steps {
			msg, ok, err := a.add([]byte(s.in), s.off)
			switch {
			case s.fail && err == nil:
				t.Errorf("%s 第 %d 步應失敗", c.name, i)
			case !s.fail && err != nil:
				t.Errorf("%s 第 %d 步不該失敗：%v", c.name, i, err)
			case s.msg != "" && (!ok || string(msg) != s.msg):
				t.Errorf("%s 第 %d 步要收到 %q，得到 %q %v", c.name, i, s.msg, msg, ok)
			case s.msg == "" && ok:
				t.Errorf("%s 第 %d 步不該收到訊息 %q", c.name, i, msg)
			}
		}
	}
}

func TestAssemblerParallel(t *testing.T) {
	var a assembler
	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 200; i++ {
				a.add([]byte(`{"a":1}`), 0)
				a.add([]byte(`x`), 99)
			}
		}()
	}
	wg.Wait()
}

func TestNotifyVoxaTooLong(t *testing.T) {
	s := &Service{}
	if err := s.NotifyVoxa(make([]byte, voxaMax+1)); err == nil || errors.Is(err, ErrNotReady) {
		t.Fatalf("超過 512 位元組要回長度錯誤：%v", err)
	}
}

// 回呼 panic 不能讓 e1d 掛掉：D-Bus 方法回 org.bluez.Error.Failed（M6）。
func TestCharIfacePanicBecomesFailed(t *testing.T) {
	o := &object{
		props:    map[string]dbus.Variant{},
		read:     func() []byte { panic("讀壞了") },
		write:    func([]byte, int) error { panic("寫壞了") },
		onNotify: func(bool) { panic("訂閱壞了") },
	}
	c := charIface{o: o}
	if _, err := c.ReadValue(nil); err == nil || err.Name != "org.bluez.Error.Failed" {
		t.Fatalf("ReadValue：%v", err)
	}
	if err := c.WriteValue([]byte("x"), nil); err == nil || err.Name != "org.bluez.Error.Failed" {
		t.Fatalf("WriteValue：%v", err)
	}
	if err := c.StartNotify(); err == nil || err.Name != "org.bluez.Error.Failed" {
		t.Fatalf("StartNotify：%v", err)
	}
	if err := c.StopNotify(); err == nil || err.Name != "org.bluez.Error.Failed" {
		t.Fatalf("StopNotify：%v", err)
	}
	if _, err := (descIface{o: o}).ReadValue(nil); err == nil || err.Name != "org.bluez.Error.Failed" {
		t.Fatalf("descriptor ReadValue：%v", err)
	}
	// 沒 panic 的照常
	ok := charIface{o: &object{props: map[string]dbus.Variant{}, read: func() []byte { return []byte("ok") }}}
	if b, err := ok.ReadValue(nil); err != nil || string(b) != "ok" {
		t.Fatalf("%q %v", b, err)
	}
}
