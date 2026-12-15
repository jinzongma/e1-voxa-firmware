package bt

import (
	"fmt"
	"log"
	"sync"

	"github.com/godbus/dbus/v5"

	"e1d/internal/hid"
)

const (
	appPath = dbus.ObjectPath("/e1/app")
	ifSvc   = "org.bluez.GattService1"
	ifChar  = "org.bluez.GattCharacteristic1"
	ifDesc  = "org.bluez.GattDescriptor1"
)

func uuid16(u uint16) string { return fmt.Sprintf("0000%04x-0000-1000-8000-00805f9b34fb", u) }

// object 是我們匯出到 D-Bus 的一個物件（服務、特徵、描述元或廣播），帶一份屬性表。
type object struct {
	path     dbus.ObjectPath
	iface    string
	mu       sync.Mutex
	props    map[string]dbus.Variant
	read     func() []byte
	write    func(v []byte, offset int) error
	onNotify func(on bool)
}

func (o *object) get(name string) (dbus.Variant, bool) {
	o.mu.Lock()
	defer o.mu.Unlock()
	v, ok := o.props[name]
	return v, ok
}

func (o *object) all() map[string]dbus.Variant {
	o.mu.Lock()
	defer o.mu.Unlock()
	m := make(map[string]dbus.Variant, len(o.props))
	for k, v := range o.props {
		m[k] = v
	}
	return m
}

func (o *object) set(name string, v any) {
	o.mu.Lock()
	o.props[name] = dbus.MakeVariant(v)
	o.mu.Unlock()
}

// propsIface 實作唯讀的 org.freedesktop.DBus.Properties。
type propsIface struct{ o *object }

func (p propsIface) Get(iface, name string) (dbus.Variant, *dbus.Error) {
	if iface != p.o.iface {
		return dbus.Variant{}, dbus.NewError("org.freedesktop.DBus.Error.UnknownInterface", []any{iface})
	}
	v, ok := p.o.get(name)
	if !ok {
		return dbus.Variant{}, dbus.NewError("org.freedesktop.DBus.Error.InvalidArgs", []any{"no property " + name})
	}
	return v, nil
}

func (p propsIface) GetAll(iface string) (map[string]dbus.Variant, *dbus.Error) {
	if iface != p.o.iface {
		return map[string]dbus.Variant{}, nil
	}
	return p.o.all(), nil
}

func (p propsIface) Set(iface, name string, v dbus.Variant) *dbus.Error {
	return dbus.NewError("org.freedesktop.DBus.Error.PropertyReadOnly", []any{name})
}

type gattApp struct {
	objs    []*object
	reports map[int]*object
	battery *object

	voxaEvents *object
}

func (a *gattApp) add(o *object) *object {
	a.objs = append(a.objs, o)
	return o
}

func konst(b []byte) func() []byte { return func() []byte { return b } }

// buildApp 組出 HID、電池、設備資訊三個服務（設計文件 §5.3），最後加上「E1 Voxa」（E1 接入 Voxa 設計 §5.1）。
func buildApp(battery func() byte, v VoxaHandlers) *gattApp {
	a := &gattApp{reports: map[int]*object{}}
	svc := func(n int, uuid string) string {
		p := fmt.Sprintf("%s/service%d", appPath, n)
		a.add(&object{path: dbus.ObjectPath(p), iface: ifSvc, props: map[string]dbus.Variant{
			"UUID": dbus.MakeVariant(uuid), "Primary": dbus.MakeVariant(true)}})
		return p
	}
	chr := func(s string, n int, uuid string, flags []string, read func() []byte, notify bool) *object {
		props := map[string]dbus.Variant{
			"UUID": dbus.MakeVariant(uuid), "Service": dbus.MakeVariant(dbus.ObjectPath(s)), "Flags": dbus.MakeVariant(flags)}
		if notify {
			props["Notifying"] = dbus.MakeVariant(false)
			props["Value"] = dbus.MakeVariant([]byte{})
		}
		return a.add(&object{path: dbus.ObjectPath(fmt.Sprintf("%s/char%d", s, n)), iface: ifChar, props: props, read: read})
	}
	desc := func(c *object, uuid uint16, value []byte) {
		a.add(&object{path: dbus.ObjectPath(fmt.Sprintf("%s/desc0", c.path)), iface: ifDesc, props: map[string]dbus.Variant{
			"UUID": dbus.MakeVariant(uuid16(uuid)), "Characteristic": dbus.MakeVariant(c.path),
			"Flags": dbus.MakeVariant([]string{"read"})}, read: konst(value)})
	}
	ignore := func([]byte, int) error { return nil }

	h := svc(0, uuid16(0x1812))
	chr(h, 0, uuid16(0x2A4E), []string{"read", "write-without-response"}, konst([]byte{0x01}), false).write = ignore
	chr(h, 1, uuid16(0x2A4A), []string{"read"}, konst([]byte{0x11, 0x01, 0x00, 0x02}), false)
	chr(h, 2, uuid16(0x2A4C), []string{"write-without-response"}, nil, false).write = ignore
	chr(h, 3, uuid16(0x2A4B), []string{"encrypt-read"}, konst(hid.ReportMap), false)
	sizes := map[int]int{hid.ReportMouse: 7, hid.ReportKeyboard: 8, hid.ReportFn: 1}
	for i, id := range []int{hid.ReportMouse, hid.ReportKeyboard, hid.ReportFn} {
		c := chr(h, 4+i, uuid16(0x2A4D), []string{"encrypt-read", "notify"}, konst(make([]byte, sizes[id])), true)
		desc(c, 0x2908, []byte{byte(id), 0x01})
		a.reports[id] = c
	}
	b := svc(1, uuid16(0x180F))
	a.battery = chr(b, 0, uuid16(0x2A19), []string{"read", "notify"}, func() []byte { return []byte{battery()} }, true)
	d := svc(2, uuid16(0x180A))
	chr(d, 0, uuid16(0x2A29), []string{"read"}, konst([]byte("E1")), false)
	chr(d, 1, uuid16(0x2A50), []string{"read"}, konst([]byte{0x02, 0x6B, 0x1D, 0x10, 0x0E, 0x00, 0x01}), false)
	a.addVoxa(svc, chr, v)
	return a
}

type charIface struct{ o *object }

// guard 把 D-Bus 方法裡的 panic 轉成 org.bluez.Error.Failed：godbus 在自己的 goroutine 裡呼叫方法，
// 沒接住的 panic 會讓整個 e1d 掛掉。
func guard(what string, derr **dbus.Error) {
	if r := recover(); r != nil {
		log.Printf("bt: %s panic：%v", what, r)
		*derr = dbus.NewError("org.bluez.Error.Failed", []any{"internal error"})
	}
}

func (c charIface) ReadValue(opts map[string]dbus.Variant) (val []byte, derr *dbus.Error) {
	defer guard("ReadValue", &derr)
	if c.o.read == nil {
		return nil, dbus.NewError("org.bluez.Error.NotPermitted", nil)
	}
	return withOffset(c.o.read(), opts), nil
}

func (c charIface) WriteValue(v []byte, opts map[string]dbus.Variant) (derr *dbus.Error) {
	defer guard("WriteValue", &derr)
	if c.o.write == nil {
		return dbus.NewError("org.bluez.Error.NotPermitted", nil)
	}
	if err := c.o.write(v, offsetOf(opts)); err != nil {
		return dbus.NewError("org.bluez.Error.Failed", []any{err.Error()})
	}
	return nil
}

func (c charIface) StartNotify() (derr *dbus.Error) {
	defer guard("StartNotify", &derr)
	c.o.set("Notifying", true)
	if c.o.onNotify != nil {
		c.o.onNotify(true)
	}
	return nil
}

func (c charIface) StopNotify() (derr *dbus.Error) {
	defer guard("StopNotify", &derr)
	c.o.set("Notifying", false)
	if c.o.onNotify != nil {
		c.o.onNotify(false)
	}
	return nil
}

type descIface struct{ o *object }

func (d descIface) ReadValue(opts map[string]dbus.Variant) (val []byte, derr *dbus.Error) {
	defer guard("descriptor ReadValue", &derr)
	return withOffset(d.o.read(), opts), nil
}

func offsetOf(opts map[string]dbus.Variant) int {
	if v, ok := opts["offset"]; ok {
		if off, ok := v.Value().(uint16); ok {
			return int(off)
		}
	}
	return 0
}

// withOffset：長的特徵（例如 Report Map）BlueZ 會分段讀，用 offset 指出從哪裡開始。
func withOffset(b []byte, opts map[string]dbus.Variant) []byte {
	off := offsetOf(opts)
	if off >= len(b) {
		if off == 0 {
			return b
		}
		return []byte{}
	}
	return b[off:]
}

func (a *gattApp) GetManagedObjects() (map[dbus.ObjectPath]map[string]map[string]dbus.Variant, *dbus.Error) {
	out := map[dbus.ObjectPath]map[string]map[string]dbus.Variant{}
	for _, o := range a.objs {
		out[o.path] = map[string]map[string]dbus.Variant{o.iface: o.all()}
	}
	return out, nil
}

func (a *gattApp) export(conn *dbus.Conn) error {
	for _, o := range a.objs {
		if err := conn.Export(propsIface{o: o}, o.path, ifProps); err != nil {
			return err
		}
		var err error
		switch o.iface {
		case ifChar:
			err = conn.Export(charIface{o: o}, o.path, ifChar)
		case ifDesc:
			err = conn.Export(descIface{o: o}, o.path, ifDesc)
		}
		if err != nil {
			return err
		}
	}
	return conn.Export(a, appPath, ifObjMgr)
}

// emitValue 更新特徵的值並發出 PropertiesChanged；BlueZ 會把它當成通知轉給有訂閱的 Mac（設計文件 §5.3）。
func emitValue(conn *dbus.Conn, o *object, data []byte) error {
	o.set("Value", data)
	return conn.Emit(o.path, ifProps+".PropertiesChanged", ifChar,
		map[string]dbus.Variant{"Value": dbus.MakeVariant(data)}, []string{})
}

// registerGATT 匯出物件樹並向 BlueZ 註冊 GATT 應用和廣播物件。
func (s *Service) registerGATT(conn *dbus.Conn) error {
	app := buildApp(func() byte {
		s.mu.Lock()
		defer s.mu.Unlock()
		return s.battery
	}, s.opt.Voxa)
	if err := app.export(conn); err != nil {
		return err
	}
	if err := conn.Object(busName, adapterPath).Call("org.bluez.GattManager1.RegisterApplication", 0,
		appPath, map[string]dbus.Variant{}).Err; err != nil {
		return fmt.Errorf("RegisterApplication：%w", err)
	}
	if err := exportAdvert(conn, s.opt.Name); err != nil {
		return err
	}
	s.mu.Lock()
	s.gatt = app
	s.mu.Unlock()
	return nil
}

// Send 送出一個 HID 報告（實作 hid.Sender）。送之前不檢查 Notifying（設計文件 §5.3）。
func (s *Service) Send(report int, data []byte) error {
	s.mu.Lock()
	conn, app, ready := s.conn, s.gatt, s.ready
	s.mu.Unlock()
	if !ready || app == nil {
		return ErrNotReady
	}
	o, ok := app.reports[report]
	if !ok {
		return fmt.Errorf("沒有報告 %d", report)
	}
	return emitValue(conn, o, data)
}

// SetBattery 更新電池特徵（Mac 的藍牙選單會顯示）。
func (s *Service) SetBattery(pct int) {
	if pct < 0 {
		pct = 0
	}
	if pct > 100 {
		pct = 100
	}
	s.mu.Lock()
	s.battery = byte(pct)
	conn, app, ready := s.conn, s.gatt, s.ready
	s.mu.Unlock()
	if ready && app != nil {
		emitValue(conn, app.battery, []byte{byte(pct)})
	}
}
