package bt

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/godbus/dbus/v5"
)

// startStack 照原廠 SogouInitBT.sh 的順序把藍牙拉起來（設計文件 §5.1 第 2–4 步）。
func (s *Service) startStack(conn *dbus.Conn) error {
	exec.Command("killall", "bluetoothd", "rtk_hciattach").Run() // 清掉上次只起了一半的殘留
	time.Sleep(500 * time.Millisecond)
	for _, v := range []string{"0", "1"} {
		if err := os.WriteFile("/sys/class/rfkill/rfkill0/state", []byte(v), 0o644); err != nil {
			return fmt.Errorf("rfkill：%w", err)
		}
		time.Sleep(time.Second)
	}
	if !moduleLoaded("hci_uart") {
		if out, err := exec.Command("insmod", "/usr/lib/modules/hci_uart.ko").CombinedOutput(); err != nil {
			return fmt.Errorf("insmod hci_uart：%v %s", err, out)
		}
	}
	if err := s.startChild("rtk_hciattach", "-n", "-s", "115200", "/dev/ttyS4", "rtk_h5"); err != nil {
		return err
	}
	if !waitFor(15*time.Second, func() bool { return exists("/sys/class/bluetooth/hci0") }) {
		return errors.New("15 秒內沒有出現 hci0")
	}
	// 不要像原廠腳本那樣先 hciconfig hci0 up：4.4 核心只有經管理介面（bluetoothd）開電時才註冊 LE 的 SMP 頻道，
	// 先用 ioctl 開了電，之後 bluetoothd 看到已經開著就不會再開，Mac 的配對請求就沒人回（E1 上實測）。
	// 開電交給 configureAdapter 設 Powered。
	if err := s.startChild("/usr/libexec/bluetooth/bluetoothd", "-n", "-P", "input,hog,network"); err != nil {
		return err
	}
	if !waitFor(10*time.Second, func() bool { return hasOwner(conn, busName) && adapterExists(conn) }) {
		return errors.New("bluetoothd 10 秒內沒有就緒")
	}
	return nil
}

// startChild 啟動子程序；它結束時往 died 送一個錯誤，讓 watch 知道要整個重來。
func (s *Service) startChild(name string, args ...string) error {
	cmd := exec.Command(name, args...)
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("%s：%w", name, err)
	}
	s.mu.Lock()
	s.children = append(s.children, cmd)
	died := s.died
	s.mu.Unlock()
	go func() {
		err := cmd.Wait()
		select {
		case died <- fmt.Errorf("%s 結束了：%v", name, err):
		default:
		}
	}()
	return nil
}

// configureAdapter：名稱、開電、允許配對、關掉傳統藍牙的可被搜尋（設計文件 §5.1 第 5 步）。
func (s *Service) configureAdapter(conn *dbus.Conn) error {
	a := conn.Object(busName, adapterPath)
	for _, p := range []struct {
		k string
		v any
	}{
		{"Alias", s.opt.Name}, {"Powered", true}, {"Pairable", true}, {"PairableTimeout", uint32(0)}, {"Discoverable", false},
	} {
		if err := a.Call(ifProps+".Set", 0, ifAdapter, p.k, dbus.MakeVariant(p.v)).Err; err != nil {
			return fmt.Errorf("設定 adapter %s：%w", p.k, err)
		}
	}
	return nil
}

func waitFor(d time.Duration, ok func() bool) bool {
	deadline := time.Now().Add(d)
	for {
		if ok() {
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(200 * time.Millisecond)
	}
}

func exists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

func hasOwner(conn *dbus.Conn, name string) bool {
	var ok bool
	return conn.BusObject().Call("org.freedesktop.DBus.NameHasOwner", 0, name).Store(&ok) == nil && ok
}

func hciUp() bool {
	out, err := exec.Command("hciconfig", "hci0").Output()
	return err == nil && strings.Contains(string(out), "UP RUNNING")
}

func adapterExists(conn *dbus.Conn) bool {
	_, err := conn.Object(busName, adapterPath).GetProperty(ifAdapter + ".Address")
	return err == nil
}

func moduleLoaded(name string) bool {
	b, _ := os.ReadFile("/proc/modules")
	return strings.Contains(string(b), name+" ")
}

// l2capDebugfs 列出核心所有 L2CAP 頻道，每行：來源位址 (類型) 目的位址 (類型) 狀態 PSM scid dcid …
const l2capDebugfs = "/sys/kernel/debug/bluetooth/l2cap"

// hasLESMP：有沒有 LE 配對用的 SMP 固定頻道（scid 0x0006）。
func hasLESMP(l2cap string) bool {
	for _, line := range strings.Split(l2cap, "\n") {
		if f := strings.Fields(line); len(f) > 6 && f[6] == "0x0006" {
			return true
		}
	}
	return false
}
