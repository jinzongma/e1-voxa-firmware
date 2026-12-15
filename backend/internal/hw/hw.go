// Package hw：背光、馬達、電量、Wi-Fi 名稱、硬體時鐘（設計文件 §9）。
package hw

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const (
	pathBacklight = "/sys/class/backlight/backlight/brightness"
	pathMotorTime = "/proc/motor_time"
	pathMotorVibr = "/proc/motor_vibr"
	pathBatCap    = "/sys/class/power_supply/battery/capacity"
	pathBatStatus = "/sys/class/power_supply/battery/status"
)

// HW 的所有 sysfs／proc 路徑都接在 Root 後面，測試時指向假目錄。
type HW struct {
	Root string
	Run  func(name string, args ...string) ([]byte, error)
}

func New(root string) *HW {
	return &HW{Root: root, Run: func(name string, args ...string) ([]byte, error) {
		return exec.Command(name, args...).Output()
	}}
}

func (h *HW) p(rel string) string { return filepath.Join(h.Root, rel) }

func (h *HW) write(rel, v string) error { return os.WriteFile(h.p(rel), []byte(v), 0o644) }

func clamp(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func (h *HW) SetBrightness(v int) error {
	return h.write(pathBacklight, strconv.Itoa(clamp(v, 0, 255)))
}

// Vibrate：先寫震動毫秒數，再觸發（設計文件 §3 實測）。
func (h *HW) Vibrate(ms int) error {
	if err := h.write(pathMotorTime, strconv.Itoa(ms)); err != nil {
		return err
	}
	return h.write(pathMotorVibr, "1")
}

func (h *HW) Battery() (int, bool, error) {
	b, err := os.ReadFile(h.p(pathBatCap))
	if err != nil {
		return 0, false, err
	}
	pct, err := strconv.Atoi(strings.TrimSpace(string(b)))
	if err != nil {
		return 0, false, err
	}
	st, _ := os.ReadFile(h.p(pathBatStatus))
	s := strings.TrimSpace(string(st))
	return clamp(pct, 0, 100), s == "Charging" || s == "Full", nil
}

func (h *HW) WifiSSID() string {
	out, err := h.Run("wpa_cli", "-i", "wlan0", "status")
	if err != nil {
		return ""
	}
	return ParseSSID(string(out))
}

// ParseSSID 從 wpa_cli status 的輸出取出 ssid=（不會誤抓 bssid=）。
func ParseSSID(s string) string {
	for _, line := range strings.Split(s, "\n") {
		if strings.HasPrefix(line, "ssid=") {
			return strings.TrimSpace(line[len("ssid="):])
		}
	}
	return ""
}

// SyncRTC：系統時間有效（年份 ≥ 2026）時寫回硬體時鐘，讓沒網路開機時時間仍大致正確。
// 用 UTC 寫：核心開機時（rk808-rtc）把硬體時鐘當 UTC 讀；busybox hwclock 沒有 adjtime 檔時預設當本地時間寫，
// 時區是 Asia/Shanghai，每開一次機系統時間就快 8 小時（E1 上實測）。
func (h *HW) SyncRTC(now time.Time) bool {
	if now.Year() < 2026 {
		return false
	}
	_, err := h.Run("hwclock", "-w", "-u")
	return err == nil
}
