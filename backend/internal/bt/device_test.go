package bt

import (
	"context"
	"os"
	"testing"
	"time"

	"e1d/internal/hid"

	"github.com/godbus/dbus/v5"
)

// 這個檔案的測試只在 E1 上跑：
//   GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go test -c -o out/bt.test ./internal/bt
//   adb push out/bt.test /tmp/ && adb shell 'E1_DEVICE=1 /tmp/bt.test -test.run Device -test.v'

func startOnDevice(t *testing.T, ev Events) (*Service, *dbus.Conn) {
	t.Helper()
	if os.Getenv("E1_DEVICE") == "" {
		t.Skip("只在 E1 上跑：設定 E1_DEVICE=1")
	}
	s := New(Options{Name: "E1 触控板", Events: ev, Logf: t.Logf})
	ctx, cancel := context.WithCancel(context.Background())
	go s.Run(ctx)
	t.Cleanup(func() { cancel(); s.Stop() })
	if !waitFor(40*time.Second, s.Ready) {
		t.Fatal("40 秒內藍牙沒有就緒")
	}
	conn, err := dbus.ConnectSystemBus()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	return s, conn
}

func TestDeviceBringUp(t *testing.T) {
	_, conn := startOnDevice(t, Events{})
	a := conn.Object(busName, adapterPath)
	if v, err := a.GetProperty(ifAdapter + ".Alias"); err != nil || v.Value() != "E1 触控板" {
		t.Fatalf("Alias = %v %v", v, err)
	}
	if v, err := a.GetProperty(ifAdapter + ".Powered"); err != nil || v.Value() != true {
		t.Fatalf("Powered = %v %v", v, err)
	}
}

// 核心要有 LE 的 SMP 通道，Mac 送來的配對請求才有人回；沒有的話 Mac 等 30 秒逾時就斷線。
// 要從頭啟動才測得到：先跑 /oem/e1d/e1d-run.sh stop，讓 startStack 自己把藍牙拉起來。
func TestDeviceSMPChannel(t *testing.T) {
	startOnDevice(t, Events{})
	b, err := os.ReadFile(l2capDebugfs)
	if err != nil {
		t.Fatal(err)
	}
	if !hasLESMP(string(b)) {
		t.Fatalf("核心沒有 LE SMP 通道（scid 0x0006），Mac 會配對逾時：\n%s", b)
	}
}

func TestDeviceAdvertising(t *testing.T) {
	_, conn := startOnDevice(t, Events{})
	v, err := conn.Object(busName, adapterPath).GetProperty("org.bluez.LEAdvertisingManager1.ActiveInstances")
	if err != nil || v.Value().(byte) < 1 {
		t.Fatalf("ActiveInstances = %v %v（沒有設備連著時應該在廣播）", v, err)
	}
}

// TestDeviceMouseSquare 是手動測試：執行後在 Mac 的「系統設定 → 藍牙」連接「E1 触控板」，
// 90 秒內連上後，指針會畫 4 個正方形。配對碼會自動接受並印在日誌裡。
func TestDeviceMouseSquare(t *testing.T) {
	if os.Getenv("E1_MOUSE") == "" {
		t.Skip("手動測試：E1_DEVICE=1 E1_MOUSE=1")
	}
	connected := make(chan struct{}, 1)
	s, _ := startOnDevice(t, Events{
		Conn: func(st, host string) {
			t.Logf("連線狀態 %s %s", st, host)
			if st == "connected" {
				select {
				case connected <- struct{}{}:
				default:
				}
			}
		},
		Pair: func(r *PairRequest) {
			if r != nil {
				t.Logf("配對碼 %s（%s），自動接受", r.Code, r.Host)
				r.Accept()
			}
		},
	})
	select {
	case <-connected:
	case <-time.After(90 * time.Second):
		t.Fatal("90 秒內沒有連上")
	}
	time.Sleep(2 * time.Second)
	for i := 0; i < 4; i++ {
		for _, d := range [][2]int16{{8, 0}, {0, 8}, {-8, 0}, {0, -8}} {
			for k := 0; k < 25; k++ {
				if err := s.Send(hid.ReportMouse, hid.MouseReport(0, d[0], d[1], 0, 0)); err != nil {
					t.Fatal(err)
				}
				time.Sleep(15 * time.Millisecond)
			}
		}
	}
}
