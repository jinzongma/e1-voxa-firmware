package voxa

import (
	"errors"
	"fmt"
	"strings"
	"testing"
)

func TestParseCmd(t *testing.T) {
	c, err := ParseCmd([]byte(`{"id":4,"do":"mic","state":"on","from":17}`))
	if err != nil || c.ID != 4 || c.State != "on" || c.From == nil || *c.From != 17 || c.TailMs != nil {
		t.Fatalf("%+v %v", c, err)
	}
	c, err = ParseCmd([]byte(`{"id":5,"do":"config","config":{"streamRate":96000}}`))
	if err != nil || c.Config == nil || *c.Config.StreamRate != 96000 {
		t.Fatalf("%+v %v", c, err)
	}
	c, err = ParseCmd([]byte(`{"id":6,"do":"wifi.join","ssid":"e6898be69cba","psk":"` + strings.Repeat("ab", 32) + `","hidden":true}`))
	if err != nil || string(c.SSIDBytes()) != "手机" || !c.Hidden {
		t.Fatalf("%+v %v", c, err)
	}
	for _, bad := range []string{
		`{"id":1,`, `{"id":1,"do":"nope"}`, `{"id":1,"do":"mic","state":"loud"}`, `{"id":1,"do":"config"}`,
		`{"id":1,"do":"wifi.join","ssid":"zz"}`, `{"id":1,"do":"wifi.join","ssid":""}`,
		`{"id":1,"do":"wifi.join","ssid":"41","psk":"short"}`, `{"id":1,"do":"wifi.forget"}`,
		`{"id":1,"do":"ping","pad":"` + strings.Repeat("x", 600) + `"}`,
	} {
		if _, err := ParseCmd([]byte(bad)); !errors.Is(err, ErrBadCmd) {
			t.Errorf("%s 應該是 ErrBadCmd：%v", bad, err)
		}
	}
}

func TestEvents(t *testing.T) {
	if got := string(KeyEvent("right", true, 17)); got != `{"t":"key","k":"right","d":true,"s":17}` {
		t.Fatal(got)
	}
	if got := string(Simple("info")); got != `{"t":"info"}` {
		t.Fatal(got)
	}
	if got := string(Ack(5, "", "")); got != `{"t":"ack","id":5,"ok":true}` {
		t.Fatal(got)
	}
	if got := string(Ack(6, "invalid", "labels.left")); got != `{"t":"ack","id":6,"ok":false,"error":"invalid","field":"labels.left"}` {
		t.Fatal(got)
	}
}

func TestInfoMarshal(t *testing.T) {
	got := string(Info{Proto: 1, FW: "60accac", Mode: "external", IP: "192.168.5.123", AudioPort: 7710,
		Key: "a2V5", Rate: 48000, Wifi: WifiInfo{State: "connected", SSID: "Xiaomi", RSSI: -52}}.Marshal())
	want := `{"proto":1,"fw":"60accac","mode":"external","ip":"192.168.5.123","audioPort":7710,"key":"a2V5","rate":48000,` +
		`"wifi":{"state":"connected","ssid":"Xiaomi","rssi":-52}}`
	if got != want {
		t.Fatalf("\n得到 %s\n要   %s", got, want)
	}
}

func TestWifiListFitsLimit(t *testing.T) {
	l := WifiList{Saved: []SavedNet{{SSID: "41", Current: false}, {SSID: "42", Current: true}}}
	for i := 0; i < 40; i++ {
		l.Scan = append(l.Scan, ScanNet{SSID: fmt.Sprintf("%064x", i), RSSI: -30 - i, Sec: "wpa2"})
	}
	b := l.Marshal(MaxValue)
	if len(b) > MaxValue {
		t.Fatalf("%d 位元組", len(b))
	}
	s := string(b)
	if !strings.HasPrefix(s, `{"saved":[{"ssid":"42","current":true},{"ssid":"41","current":false}],"scan":[{"ssid":"`+fmt.Sprintf("%064x", 0)) {
		t.Fatalf("目前的網路排第一、掃描結果從最強的開始留：%s", s)
	}
	if got := string(WifiList{}.Marshal(MaxValue)); got != `{"saved":[],"scan":[]}` {
		t.Fatal(got)
	}
}
