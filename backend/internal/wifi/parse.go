// Package wifi 用 wpa_cli 管 E1 的 Wi-Fi（E1 接入 Voxa 設計 §7.3）：啟動 wpa_supplicant、udhcpc，讀狀態，掃描，加入和刪除網路。
package wifi

import (
	"bytes"
	"sort"
	"strconv"
	"strings"
)

// Status 是 Wi-Fi 的狀態（設計 §5.4 的 wifi.state）。
type Status struct {
	State string // off、scanning、connecting、connected、disconnected
	SSID  []byte
	IP    string
	RSSI  int
	ID    int    // status 的 id=（目前網路的編號），沒有就是 -1；Same 不比較
	wpa   string // wpa_state 原文
}

// Same：狀態、網路、IP 都一樣（訊號強弱的變化不算，免得每 5 秒通知一次 Voxa）。
func (s Status) Same(o Status) bool {
	return s.State == o.State && bytes.Equal(s.SSID, o.SSID) && s.IP == o.IP
}

type AP struct {
	SSID []byte
	RSSI int
	Sec  string // wpa2、open、wpa3、other
}

type Saved struct {
	ID           int
	SSID         []byte
	Current      bool
	tempDisabled bool // 密碼錯了幾次被 wpa_supplicant 暫停
}

// DecodeSSID 把 wpa_cli 印出的 SSID 還原成原始位元組：wpa_supplicant 把不可列印的位元組寫成 \xNN，
// 反斜線、引號、\n、\r、\t、\e 前面加反斜線（printf_encode）。看不懂的跳脫照原樣留著。
func DecodeSSID(s string) []byte {
	var out []byte
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c != '\\' || i+1 >= len(s) {
			out = append(out, c)
			continue
		}
		switch s[i+1] {
		case 'x':
			if i+3 < len(s) {
				if v, err := strconv.ParseUint(s[i+2:i+4], 16, 8); err == nil {
					out = append(out, byte(v))
					i += 3
					continue
				}
			}
			out = append(out, c)
			continue
		case '\\', '"':
			out = append(out, s[i+1])
		case 'n':
			out = append(out, '\n')
		case 'r':
			out = append(out, '\r')
		case 't':
			out = append(out, '\t')
		case 'e':
			out = append(out, 0x1b)
		default:
			out = append(out, c, s[i+1])
		}
		i++
	}
	return out
}

func keyValues(out string) map[string]string {
	kv := map[string]string{}
	for _, line := range strings.Split(out, "\n") {
		if k, v, ok := strings.Cut(strings.TrimRight(line, "\r"), "="); ok {
			kv[k] = v
		}
	}
	return kv
}

func stateOf(wpa, ip string) string {
	switch wpa {
	case "COMPLETED":
		if ip != "" {
			return "connected"
		}
		return "connecting"
	case "SCANNING":
		return "scanning"
	case "AUTHENTICATING", "ASSOCIATING", "ASSOCIATED", "4WAY_HANDSHAKE", "GROUP_HANDSHAKE":
		return "connecting"
	}
	return "disconnected"
}

// ParseStatus 解析 wpa_cli status。
func ParseStatus(out string) Status {
	kv := keyValues(out)
	st := Status{wpa: kv["wpa_state"], IP: kv["ip_address"], ID: -1}
	if v, err := strconv.Atoi(kv["id"]); err == nil {
		st.ID = v
	}
	if s, ok := kv["ssid"]; ok {
		st.SSID = DecodeSSID(s)
	}
	st.State = stateOf(st.wpa, st.IP)
	return st
}

// ParseRSSI 解析 wpa_cli signal_poll 的 RSSI=。
func ParseRSSI(out string) int {
	v, _ := strconv.Atoi(keyValues(out)["RSSI"])
	return v
}

func security(flags string) string {
	switch {
	case strings.Contains(flags, "PSK"):
		return "wpa2" // WPA-PSK、WPA2-PSK、WPA2/WPA3 混合都能用我們算的 PSK
	case strings.Contains(flags, "SAE"):
		return "wpa3"
	case strings.Contains(flags, "EAP"), strings.Contains(flags, "WEP"):
		return "other"
	}
	return "open"
}

// ParseScanResults 解析 wpa_cli scan_results：同名的只留訊號最強的，隱藏網路（SSID 空的）不列，依訊號由強到弱排序。
func ParseScanResults(out string) []AP {
	best := map[string]AP{}
	for _, line := range strings.Split(out, "\n") {
		f := strings.Split(strings.TrimRight(line, "\r"), "\t")
		if len(f) < 5 || f[4] == "" {
			continue
		}
		rssi, err := strconv.Atoi(f[2])
		if err != nil {
			continue
		}
		ap := AP{SSID: DecodeSSID(f[4]), RSSI: rssi, Sec: security(f[3])}
		if old, ok := best[string(ap.SSID)]; !ok || ap.RSSI > old.RSSI {
			best[string(ap.SSID)] = ap
		}
	}
	aps := make([]AP, 0, len(best))
	for _, ap := range best {
		aps = append(aps, ap)
	}
	sort.Slice(aps, func(i, j int) bool {
		if aps[i].RSSI != aps[j].RSSI {
			return aps[i].RSSI > aps[j].RSSI
		}
		return string(aps[i].SSID) < string(aps[j].SSID)
	})
	return aps
}

// ParseListNetworks 解析 wpa_cli list_networks。
func ParseListNetworks(out string) []Saved {
	var saved []Saved
	for _, line := range strings.Split(out, "\n") {
		f := strings.Split(strings.TrimRight(line, "\r"), "\t")
		if len(f) < 4 {
			continue
		}
		id, err := strconv.Atoi(f[0])
		if err != nil {
			continue
		}
		saved = append(saved, Saved{ID: id, SSID: DecodeSSID(f[1]),
			Current: strings.Contains(f[3], "[CURRENT]"), tempDisabled: strings.Contains(f[3], "[TEMP-DISABLED]")})
	}
	return saved
}
