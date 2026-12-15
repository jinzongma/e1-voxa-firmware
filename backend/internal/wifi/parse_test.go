package wifi

import (
	"bytes"
	"testing"
)

func TestDecodeSSID(t *testing.T) {
	for in, want := range map[string]string{
		`\xe5\xb0\x8f\xe7\xb1\xb3`: "小米",
		`a\\b\"c`:                  `a\b"c`,
		`tab\there`:                "tab\there",
		`plain`:                    "plain",
		`bad\x4`:                   `bad\x4`,
	} {
		if got := DecodeSSID(in); !bytes.Equal(got, []byte(want)) {
			t.Errorf("DecodeSSID(%q) = %q，要 %q", in, got, want)
		}
	}
}

func TestParseStatus(t *testing.T) {
	st := ParseStatus("bssid=aa:bb:cc:dd:ee:ff\nfreq=2412\nssid=\\xe5\\xb0\\x8f\\xe7\\xb1\\xb3\nid=1\nwpa_state=COMPLETED\nip_address=192.168.5.123\n")
	if st.State != "connected" || string(st.SSID) != "小米" || st.IP != "192.168.5.123" {
		t.Fatalf("%+v", st)
	}
	if st := ParseStatus("bssid=x\nssid=Xiaomi\nwpa_state=COMPLETED\n"); st.State != "connecting" || st.IP != "" {
		t.Fatalf("還沒拿到 IP 算 connecting：%+v", st)
	}
	for wpa, want := range map[string]string{"SCANNING": "scanning", "4WAY_HANDSHAKE": "connecting", "ASSOCIATING": "connecting",
		"DISCONNECTED": "disconnected", "INACTIVE": "disconnected"} {
		if st := ParseStatus("wpa_state=" + wpa + "\n"); st.State != want {
			t.Errorf("%s → %s，要 %s", wpa, st.State, want)
		}
	}
	if ParseRSSI("RSSI=-52\nLINKSPEED=72\n") != -52 {
		t.Fatal("RSSI")
	}
}

func TestParseScanResults(t *testing.T) {
	out := "bssid / frequency / signal level / flags / ssid\n" +
		"aa:aa:aa:aa:aa:01\t2412\t-70\t[WPA2-PSK-CCMP][ESS]\tXiaomi\n" +
		"aa:aa:aa:aa:aa:02\t5180\t-45\t[WPA2-PSK-CCMP][ESS]\tXiaomi\n" +
		"aa:aa:aa:aa:aa:03\t2437\t-60\t[ESS]\tcafe\n" +
		"aa:aa:aa:aa:aa:04\t2462\t-50\t[WPA2-SAE-CCMP][ESS]\tnew\n" +
		"aa:aa:aa:aa:aa:05\t2462\t-55\t[WPA2-PSK+SAE-CCMP][ESS]\tmixed\n" +
		"aa:aa:aa:aa:aa:06\t2462\t-58\t[WPA2-EAP-CCMP][ESS]\tcorp\n" +
		"aa:aa:aa:aa:aa:07\t2462\t-40\t[WPA2-PSK-CCMP][ESS]\t\n"
	got := ParseScanResults(out)
	want := []AP{{[]byte("Xiaomi"), -45, "wpa2"}, {[]byte("new"), -50, "wpa3"}, {[]byte("mixed"), -55, "wpa2"},
		{[]byte("corp"), -58, "other"}, {[]byte("cafe"), -60, "open"}}
	if len(got) != len(want) {
		t.Fatalf("同名留最強的、隱藏的不列、依訊號排序：%+v", got)
	}
	for i := range want {
		if !bytes.Equal(got[i].SSID, want[i].SSID) || got[i].RSSI != want[i].RSSI || got[i].Sec != want[i].Sec {
			t.Errorf("第 %d 個 %+v，要 %+v", i, got[i], want[i])
		}
	}
}

func TestParseListNetworks(t *testing.T) {
	got := ParseListNetworks("network id / ssid / bssid / flags\n0\tOffice\tany\t\n1\tXiaomi\tany\t[CURRENT]\n2\t\\xe6\\x89\\x8b\\xe6\\x9c\\xba\tany\t[TEMP-DISABLED]\n")
	if len(got) != 3 || got[1].ID != 1 || !got[1].Current || got[0].Current || string(got[2].SSID) != "手机" || !got[2].tempDisabled {
		t.Fatalf("%+v", got)
	}
}
