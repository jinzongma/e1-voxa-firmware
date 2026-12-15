package bt

import (
	"errors"
	"fmt"

	"github.com/godbus/dbus/v5"
)

const (
	advPath = dbus.ObjectPath("/e1/adv0")
	ifAdv   = "org.bluez.LEAdvertisement1"
)

// advProps 是廣播內容（設計文件 §5.2）。
func advProps(name string) map[string]dbus.Variant {
	return map[string]dbus.Variant{
		"Type":         dbus.MakeVariant("peripheral"),
		"LocalName":    dbus.MakeVariant(name),
		"Appearance":   dbus.MakeVariant(uint16(0x03C2)),
		"ServiceUUIDs": dbus.MakeVariant([]string{uuid16(0x1812)}),
	}
}

type advIface struct{}

func (advIface) Release() *dbus.Error { return nil }

func exportAdvert(conn *dbus.Conn, name string) error {
	o := &object{path: advPath, iface: ifAdv, props: advProps(name)}
	if err := conn.Export(propsIface{o: o}, advPath, ifProps); err != nil {
		return err
	}
	return conn.Export(advIface{}, advPath, ifAdv)
}

// updateAdvertising：沒有設備連著時廣播，有設備連上就停（一次只連一台 Mac）。
func (s *Service) updateAdvertising(conn *dbus.Conn, connected bool) error {
	want := !connected
	s.mu.Lock()
	have := s.advertising
	s.mu.Unlock()
	if want == have {
		return nil
	}
	mgr := conn.Object(busName, adapterPath)
	var err error
	if want {
		err = mgr.Call("org.bluez.LEAdvertisingManager1.RegisterAdvertisement", 0, advPath, map[string]dbus.Variant{}).Err
	} else {
		err = mgr.Call("org.bluez.LEAdvertisingManager1.UnregisterAdvertisement", 0, advPath).Err
	}
	var de dbus.Error
	if errors.As(err, &de) && (de.Name == "org.bluez.Error.AlreadyExists" || de.Name == "org.bluez.Error.DoesNotExist") {
		err = nil // BlueZ 那邊已經是我們要的狀態
	}
	if err != nil {
		return fmt.Errorf("廣播：%w", err)
	}
	s.mu.Lock()
	s.advertising = want
	s.mu.Unlock()
	s.logf("廣播：%v", want)
	return nil
}
