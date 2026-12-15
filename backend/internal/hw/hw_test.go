package hw

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func fakeRoot(t *testing.T) (*HW, string) {
	t.Helper()
	root := t.TempDir()
	for _, p := range []string{pathBacklight, pathMotorTime, pathMotorVibr, pathBatCap, pathBatStatus} {
		full := filepath.Join(root, p)
		os.MkdirAll(filepath.Dir(full), 0o755)
		os.WriteFile(full, []byte("0\n"), 0o644)
	}
	return New(root), root
}

func read(t *testing.T, root, p string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(root, p))
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(b))
}

func TestBrightnessClamped(t *testing.T) {
	h, root := fakeRoot(t)
	h.SetBrightness(300)
	if got := read(t, root, pathBacklight); got != "255" {
		t.Fatalf("%s", got)
	}
	h.SetBrightness(-5)
	if got := read(t, root, pathBacklight); got != "0" {
		t.Fatalf("%s", got)
	}
}

func TestVibrateWritesTimeThenTrigger(t *testing.T) {
	h, root := fakeRoot(t)
	if err := h.Vibrate(40); err != nil {
		t.Fatal(err)
	}
	if read(t, root, pathMotorTime) != "40" || read(t, root, pathMotorVibr) != "1" {
		t.Fatal("馬達檔案沒寫對")
	}
}

func TestBattery(t *testing.T) {
	h, root := fakeRoot(t)
	os.WriteFile(filepath.Join(root, pathBatCap), []byte("51\n"), 0o644)
	os.WriteFile(filepath.Join(root, pathBatStatus), []byte("Discharging\n"), 0o644)
	if pct, ch, err := h.Battery(); err != nil || pct != 51 || ch {
		t.Fatalf("%d %v %v", pct, ch, err)
	}
	for _, s := range []string{"Charging", "Full"} {
		os.WriteFile(filepath.Join(root, pathBatStatus), []byte(s+"\n"), 0o644)
		if _, ch, _ := h.Battery(); !ch {
			t.Fatalf("%s 應該算充電中", s)
		}
	}
}

func TestParseSSIDIgnoresBSSID(t *testing.T) {
	out := "bssid=aa:bb:cc:dd:ee:ff\nfreq=2437\nssid=Xiaomi\nid=0\nwpa_state=COMPLETED\n"
	if got := ParseSSID(out); got != "Xiaomi" {
		t.Fatalf("%q", got)
	}
	if got := ParseSSID("wpa_state=DISCONNECTED\n"); got != "" {
		t.Fatalf("%q", got)
	}
}

func TestWifiSSIDUsesWpaCli(t *testing.T) {
	h, _ := fakeRoot(t)
	var called []string
	h.Run = func(name string, args ...string) ([]byte, error) {
		called = append([]string{name}, args...)
		return []byte("ssid=Home\n"), nil
	}
	if got := h.WifiSSID(); got != "Home" {
		t.Fatalf("%q", got)
	}
	if strings.Join(called, " ") != "wpa_cli -i wlan0 status" {
		t.Fatalf("%v", called)
	}
}

func TestSyncRTCOnlyWhenClockValid(t *testing.T) {
	h, _ := fakeRoot(t)
	var called []string
	h.Run = func(name string, args ...string) ([]byte, error) {
		called = append(called, strings.Join(append([]string{name}, args...), " "))
		return nil, nil
	}
	if h.SyncRTC(time.Date(2019, 10, 4, 0, 0, 0, 0, time.UTC)) || len(called) != 0 {
		t.Fatal("時間無效時不該寫硬體時鐘")
	}
	// 核心開機時把硬體時鐘當 UTC 讀（rk808-rtc「setting system clock to … UTC」），一定要用 UTC 寫回；
	// busybox hwclock 沒有 adjtime 時預設當本地時間寫，E1 每開一次機就快 8 小時。
	if !h.SyncRTC(time.Date(2026, 11, 14, 0, 0, 0, 0, time.UTC)) || len(called) != 1 || called[0] != "hwclock -w -u" {
		t.Fatalf("時間有效時應該執行 hwclock -w -u：%v", called)
	}
}
