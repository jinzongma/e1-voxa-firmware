package wifi

import (
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

type fakeNet struct {
	ssid     []byte
	prio     int
	disabled bool
}

// fakeWPA 模擬 wpa_supplicant 和 wpa_cli；status 每被查一次就當成過了一段時間，用來模擬加入網路的過程。
type fakeWPA struct {
	mu      sync.Mutex
	cmds    []string
	running bool
	nets    map[int]*fakeNet
	order   []int
	nextID  int
	current int
	ip      string
	joining int
	plan    string // 加入新網路的結果：ok、auth、none、slow
	polls   int
	scan    string
	saves   int
	hung    bool // wpa_supplicant 行程還在但 ctrl 沒回應
	noStart bool // 啟動不起來
}

func newFakeWPA() *fakeWPA {
	f := &fakeWPA{nets: map[int]*fakeNet{}, joining: -1, plan: "ok", running: true}
	f.add([]byte("Office"), 1)
	f.current = f.add([]byte("Xiaomi"), 2)
	f.ip = "192.168.5.123"
	f.scan = "bssid / frequency / signal level / flags / ssid\n" +
		"aa:aa:aa:aa:aa:01\t2412\t-40\t[WPA2-PSK-CCMP][ESS]\tXiaomi\n" +
		"aa:aa:aa:aa:aa:02\t2437\t-70\t[WPA2-PSK-CCMP][ESS]\t\\xe6\\x89\\x8b\\xe6\\x9c\\xba\n"
	return f
}

func (f *fakeWPA) add(ssid []byte, prio int) int {
	id := f.nextID
	f.nextID++
	f.nets[id] = &fakeNet{ssid: ssid, prio: prio}
	f.order = append(f.order, id)
	return id
}

func encodeSSID(b []byte) string {
	var s strings.Builder
	for _, c := range b {
		switch {
		case c == '"' || c == '\\':
			s.WriteByte('\\')
			s.WriteByte(c)
		case c < 32 || c >= 127:
			fmt.Fprintf(&s, "\\x%02x", c)
		default:
			s.WriteByte(c)
		}
	}
	return s.String()
}

func (f *fakeWPA) run(name string, args ...string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.cmds = append(f.cmds, name+" "+strings.Join(args, " "))
	switch name {
	case "sh":
		if strings.Contains(args[1], "pidof wpa_supplicant") {
			if f.running || f.hung {
				return "", nil
			}
			return "", errors.New("exit status 1")
		}
		if strings.Contains(args[1], "wpa_supplicant -B") && !f.noStart {
			f.running = true
		}
		return "", nil
	case "ip":
		if strings.Join(args, " ") == "addr flush dev wlan0" {
			f.ip = "" // 介面上的位址清掉了，新租約到之前 status 沒有 ip_address
		}
		return "", nil
	case "wpa_cli":
		if !f.running || f.hung {
			return "Failed to connect to non-global ctrl_ifname: wlan0  error: No such file or directory\n", errors.New("exit status 255")
		}
		return f.cli(args[2:]), nil
	}
	return "", fmt.Errorf("不認得的指令 %s", name)
}

func (f *fakeWPA) cli(a []string) string {
	id := func(i int) int { n, _ := strconv.Atoi(a[i]); return n }
	switch a[0] {
	case "ping":
		return "PONG\n"
	case "status":
		return f.status()
	case "signal_poll":
		return "RSSI=-52\nLINKSPEED=72\n"
	case "scan":
		return "OK\n"
	case "scan_results":
		return f.scan
	case "list_networks":
		var b strings.Builder
		b.WriteString("network id / ssid / bssid / flags\n")
		for _, i := range f.order {
			flags := ""
			if i == f.current {
				flags = "[CURRENT]"
			}
			if f.nets[i].disabled {
				flags += "[TEMP-DISABLED]"
			}
			fmt.Fprintf(&b, "%d\t%s\tany\t%s\n", i, encodeSSID(f.nets[i].ssid), flags)
		}
		return b.String()
	case "add_network":
		return fmt.Sprintf("%d\n", f.add(nil, 0))
	case "set_network":
		n := f.nets[id(1)]
		switch a[2] {
		case "ssid":
			n.ssid, _ = hex.DecodeString(a[3])
		case "priority":
			n.prio, _ = strconv.Atoi(a[3])
		}
		return "OK\n"
	case "get_network":
		return fmt.Sprintf("%d\n", f.nets[id(1)].prio)
	case "enable_network":
		f.joining, f.polls = id(1), 0
		return "OK\n"
	case "reassociate":
		return "OK\n"
	case "remove_network":
		i := id(1)
		delete(f.nets, i)
		f.order = slices.DeleteFunc(f.order, func(x int) bool { return x == i })
		if f.joining == i {
			f.joining = -1
		}
		if f.current == i {
			f.current, f.ip = -1, ""
		}
		return "OK\n"
	case "save_config":
		f.saves++
		return "OK\n"
	}
	return "UNKNOWN COMMAND\n"
}

func (f *fakeWPA) status() string {
	state, cur := "COMPLETED", f.current
	if f.joining >= 0 {
		f.polls++
		switch {
		case f.plan == "ok" && f.polls >= 3:
			f.current, f.ip, f.joining = f.joining, "192.168.43.20", -1
			cur = f.current
		case f.plan == "auth" && f.polls == 2:
			state, cur = "4WAY_HANDSHAKE", f.joining
		case f.plan == "auth" && f.polls > 2:
			f.nets[f.joining].disabled = true
			state, cur = "DISCONNECTED", -1
		case f.plan == "noip": // 連上了 AP 但 DHCP 沒給 IP
			if f.polls >= 2 {
				state, cur = "COMPLETED", f.joining
			} else {
				state, cur = "4WAY_HANDSHAKE", f.joining
			}
		case f.plan == "stale":
			if f.polls >= 2 {
				f.nets[f.joining].disabled = true
			}
		case f.plan == "none":
			state, cur = "SCANNING", -1
		default:
			state, cur = "ASSOCIATING", f.joining
		}
	}
	if cur < 0 {
		return "wpa_state=" + state + "\n"
	}
	s := "bssid=aa:aa:aa:aa:aa:01\nid=" + strconv.Itoa(cur) + "\nssid=" + encodeSSID(f.nets[cur].ssid) + "\nwpa_state=" + state + "\n"
	if state == "COMPLETED" && f.ip != "" && f.plan != "noip" {
		s += "ip_address=" + f.ip + "\n"
	}
	return s
}

func (f *fakeWPA) has(prefix string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.ContainsFunc(f.cmds, func(c string) bool { return strings.HasPrefix(c, prefix) })
}

type mrig struct {
	m    *Manager
	f    *fakeWPA
	now  time.Time
	logs []string
}

func newMRig() *mrig {
	r := &mrig{f: newFakeWPA(), now: time.Unix(1700000000, 0)}
	r.m = NewManager(r.f.run, func(format string, args ...any) { r.logs = append(r.logs, fmt.Sprintf(format, args...)) })
	r.m.now = func() time.Time { return r.now }
	r.m.sleep = func(d time.Duration) { r.now = r.now.Add(d) }
	return r
}

var psk = strings.Repeat("0123456789abcdef", 4)

func TestEnsureStartsSupplicantOnce(t *testing.T) {
	r := newMRig()
	r.f.running = false
	if err := r.m.Ensure(); err != nil {
		t.Fatal(err)
	}
	if !r.f.has("sh -c wpa_supplicant -B -i wlan0 -D nl80211,wext -c /data/cfg/wpa_supplicant.conf") || !r.f.has("sh -c [ -f /tmp/udhcpc.pid ]") {
		t.Fatalf("要啟動 wpa_supplicant 和 udhcpc：%v", r.f.cmds)
	}
	n := len(r.f.cmds)
	r.m.Ensure()
	if len(r.f.cmds) != n+1 {
		t.Fatalf("已經在跑就只 ping：%v", r.f.cmds[n:])
	}
}

func TestPoll(t *testing.T) {
	r := newMRig()
	st := r.m.Poll()
	if st.State != "connected" || string(st.SSID) != "Xiaomi" || st.IP != "192.168.5.123" || st.RSSI != -52 {
		t.Fatalf("%+v", st)
	}
	saved := r.m.Saved()
	if len(saved) != 2 || !saved[1].Current || string(saved[1].SSID) != "Xiaomi" {
		t.Fatalf("%+v", saved)
	}
	r.f.running = false
	if st := r.m.Poll(); st.State != "connected" || st.IP == "" {
		t.Fatalf("只失敗一次要沿用上次的狀態：%+v", st)
	}
	if st := r.m.Poll(); st.State != "off" || st.IP != "" {
		t.Fatalf("連續兩次失敗才是 off：%+v", st)
	}
	r.f.running = true
	if st := r.m.Poll(); st.State != "connected" {
		t.Fatalf("恢復後立刻回報：%+v", st)
	}
	r.f.running = false
	if st := r.m.Poll(); st.State != "connected" {
		t.Fatalf("失敗次數要在成功後歸零：%+v", st)
	}
}

// 加入時連上了 AP 但 DHCP 沒給 IP：回 timeout，不是 auth（M1）。
func TestJoinAssociatedButNoIPIsTimeout(t *testing.T) {
	r := newMRig()
	r.f.plan = "noip"
	err := r.m.Join([]byte("手机"), psk, false)
	if !errors.Is(err, ErrTimeout) || Code(err) != "timeout" {
		t.Fatalf("要 timeout：%v", err)
	}
	if len(r.f.nets) != 2 || r.f.saves != 0 {
		t.Fatal("失敗要刪掉新加的網路、不存檔")
	}
}

// 行程還在只是 ctrl 沒回應：不起第二個 wpa_supplicant（M4）。
func TestEnsureDoesNotStartSecondSupplicant(t *testing.T) {
	r := newMRig()
	r.f.hung = true
	if err := r.m.Ensure(); err == nil {
		t.Fatal("行程還在但沒回應要回報錯誤")
	}
	if r.f.has("sh -c wpa_supplicant -B") {
		t.Fatalf("不能起第二個：%v", r.f.cmds)
	}
}

// 連續 3 次起不來就退避 30 秒、60 秒…最多 5 分鐘（M4）。
func TestEnsureBacksOffAfterRepeatedFailures(t *testing.T) {
	r := newMRig()
	r.f.running, r.f.noStart = false, true
	starts := func() int {
		n := 0
		for _, c := range r.f.cmds {
			if strings.HasPrefix(c, "sh -c wpa_supplicant -B") {
				n++
			}
		}
		return n
	}
	for i := 0; i < 3; i++ {
		r.m.Ensure()
		r.now = r.now.Add(5 * time.Second)
	}
	if starts() != 3 {
		t.Fatalf("前 3 次照常嘗試：%d", starts())
	}
	r.m.Ensure() // 第 3 次失敗後 30 秒內不再試
	r.now = r.now.Add(20 * time.Second)
	r.m.Ensure()
	if starts() != 3 {
		t.Fatalf("退避中不該啟動：%d", starts())
	}
	r.now = r.now.Add(10 * time.Second) // 距離第 3 次失敗滿 30 秒
	r.m.Ensure()
	if starts() != 4 {
		t.Fatalf("30 秒後再試一次：%d", starts())
	}
	r.now = r.now.Add(45 * time.Second) // 這次要退避 60 秒
	r.m.Ensure()
	if starts() != 4 {
		t.Fatalf("第二次退避 60 秒：%d", starts())
	}
	for i := 0; i < 10; i++ { // 一路退避到上限
		r.now = r.now.Add(6 * time.Minute)
		r.m.Ensure()
	}
	if d := r.m.ensureNext.Sub(r.now); d > 5*time.Minute || d <= 0 {
		t.Fatalf("上限 5 分鐘：%v", d)
	}
	r.f.noStart = false // 恢復後歸零
	r.now = r.now.Add(6 * time.Minute)
	r.m.Ensure()
	r.m.Ensure()
	if r.m.ensureFails != 0 {
		t.Fatalf("成功後要歸零：%d", r.m.ensureFails)
	}
}

func TestScan(t *testing.T) {
	r := newMRig()
	if err := r.m.Scan(); err != nil {
		t.Fatal(err)
	}
	if aps := r.m.LastScan(); len(aps) != 2 || string(aps[1].SSID) != "手机" {
		t.Fatalf("%+v", aps)
	}
}

func TestJoinSuccess(t *testing.T) {
	r := newMRig()
	if err := r.m.Join([]byte("手机"), psk, false); err != nil {
		t.Fatal(err)
	}
	if r.f.saves != 1 || len(r.f.nets) != 3 || r.f.nets[2].prio != 3 {
		t.Fatalf("要存檔、優先順序比原本的都高：saves %d nets %d", r.f.saves, len(r.f.nets))
	}
	if !r.f.has("wpa_cli -i wlan0 set_network 2 psk "+psk) || !r.f.has("wpa_cli -i wlan0 set_network 2 ssid e6898be69cba") {
		t.Fatalf("%v", r.f.cmds)
	}
	if !r.f.has("sh -c [ -f /tmp/udhcpc.pid ]") {
		t.Fatal("換了網路要重開 udhcpc")
	}
	for _, l := range r.logs {
		if strings.Contains(l, psk) {
			t.Fatalf("日誌不能有 psk：%s", l)
		}
	}
}

func TestJoinReplacesSavedDuplicate(t *testing.T) {
	r := newMRig()
	r.f.scan += "aa:aa:aa:aa:aa:03\t2437\t-60\t[WPA2-PSK-CCMP][ESS]\tOffice\n"
	if err := r.m.Join([]byte("Office"), psk, false); err != nil {
		t.Fatal(err)
	}
	if _, ok := r.f.nets[0]; ok || len(r.f.nets) != 2 {
		t.Fatal("成功後刪掉舊的同名網路")
	}
}

func TestJoinAuthFailureRollsBack(t *testing.T) {
	r := newMRig()
	r.f.plan = "auth"
	if err := r.m.Join([]byte("手机"), psk, false); !errors.Is(err, ErrAuth) {
		t.Fatalf("%v", err)
	}
	if len(r.f.nets) != 2 || r.f.saves != 0 {
		t.Fatal("失敗要刪掉新加的網路、不存檔")
	}
	if Code(ErrAuth) != "auth" {
		t.Fatal("Code")
	}
}

func TestJoinNotFoundAndTimeout(t *testing.T) {
	r := newMRig()
	r.f.plan = "none"
	if err := r.m.Join([]byte("nope"), psk, false); !errors.Is(err, ErrNotFound) {
		t.Fatalf("掃不到：%v", err)
	}
	r2 := newMRig()
	r2.f.plan = "slow"
	start := r2.now
	if err := r2.m.Join([]byte("手机"), "", false); !errors.Is(err, ErrTimeout) {
		t.Fatalf("逾時：%v", err)
	}
	if d := r2.now.Sub(start); d < 20*time.Second || d > 21*time.Second {
		t.Fatalf("等了 %v", d)
	}
	if !r2.f.has("wpa_cli -i wlan0 set_network 2 key_mgmt NONE") {
		t.Fatal("沒有 psk 的是開放網路")
	}
}

func TestJoinBusy(t *testing.T) {
	r := newMRig()
	r.m.busy = true
	if err := r.m.Join([]byte("x"), psk, false); !errors.Is(err, ErrBusy) || Code(err) != "busy" {
		t.Fatal(err)
	}
}

func TestForget(t *testing.T) {
	r := newMRig()
	if err := r.m.Forget([]byte("Office")); err != nil || r.f.saves != 1 || len(r.f.nets) != 1 {
		t.Fatalf("%v %d", err, r.f.saves)
	}
	if err := r.m.Forget([]byte("nope")); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
}

func TestForgetLastNetworkClearsSaved(t *testing.T) {
	r := newMRig()
	r.m.Poll()
	r.m.Forget([]byte("Office"))
	if err := r.m.Forget([]byte("Xiaomi")); err != nil {
		t.Fatal(err)
	}
	if s := r.m.Saved(); len(s) != 0 {
		t.Fatalf("刪光之後 Saved 要是空的：%+v", s)
	}
}

func TestRejoinConnectedSSIDWithWrongPSK(t *testing.T) {
	r := newMRig()
	r.f.plan = "stale"
	if err := r.m.Join([]byte("Xiaomi"), psk, false); !errors.Is(err, ErrAuth) {
		t.Fatalf("要 ErrAuth：%v", err)
	}
	if _, ok := r.f.nets[1]; !ok || len(r.f.nets) != 2 || r.f.saves != 0 {
		t.Fatalf("舊的網路要留著、不存檔：%d %d", len(r.f.nets), r.f.saves)
	}
	if s := r.m.Saved(); len(s) != 2 {
		t.Fatalf("%+v", s)
	}
}

func TestScanBusy(t *testing.T) {
	r := newMRig()
	r.m.busy = true
	if err := r.m.Scan(); !errors.Is(err, ErrBusy) {
		t.Fatal(err)
	}
}

func TestPSKRedactedInErrors(t *testing.T) {
	r := newMRig()
	run := r.m.run
	r.m.run = func(name string, args ...string) (string, error) {
		if len(args) > 3 && args[2] == "set_network" && args[4] == "psk" {
			return "FAIL\n", errors.New("exit status 1")
		}
		return run(name, args...)
	}
	err := r.m.Join([]byte("手机"), psk, false)
	if err == nil || !strings.Contains(err.Error(), "***") || strings.Contains(err.Error(), psk) {
		t.Fatalf("錯誤訊息要遮住 psk：%v", err)
	}
}

// 失敗次數很多時退避仍是 5 分鐘，不會因為位移溢位又變回 5 秒重試（N2）。
func TestEnsureBackoffNoOverflow(t *testing.T) {
	r := newMRig()
	r.f.running, r.f.noStart = false, true
	r.m.ensureFails = 100
	r.m.Ensure()
	if d := r.m.ensureNext.Sub(r.now); d != 5*time.Minute {
		t.Fatalf("要退避 5 分鐘：%v", d)
	}
}

// count：以 prefix 開頭的指令跑了幾次。
func (f *fakeWPA) count(prefix string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, c := range f.cmds {
		if strings.HasPrefix(c, prefix) {
			n++
		}
	}
	return n
}

const (
	flushCmd   = "ip addr flush dev wlan0"
	udhcpcCmd  = "sh -c [ -f /tmp/udhcpc.pid ]"
	staleIP    = "192.168.5.108"
	renewedIP  = "192.168.0.50"
	officeNetID = 0
)

// 真機遇過：rfkill 解除後 wpa_supplicant 自己選了另一個已存網路（Office），介面卻留著舊網路（Xiaomi）的 IP，
// wpa_cli status 也回報這個 IP。換到另一個網路時要清掉位址、重開 udhcpc，這次回報的 IP 是空的。
func TestPollRenewsIPWhenNetworkChanges(t *testing.T) {
	r := newMRig()
	r.f.ip = staleIP
	if st := r.m.Poll(); st.IP != staleIP || st.ID != 1 {
		t.Fatalf("%+v", st)
	}
	if r.f.has(flushCmd) {
		t.Fatal("第一次不能重拿")
	}
	r.f.current = officeNetID // 換到 Office，IP 還是舊的
	udhcpc := r.f.count(udhcpcCmd)
	st := r.m.Poll()
	if string(st.SSID) != "Office" || st.IP != "" || st.State != "connecting" || r.m.Status().IP != "" {
		t.Fatalf("換了網路，這次回報的 IP 要是空的：%+v", st)
	}
	r.f.mu.Lock()
	flush, last := slices.Index(r.f.cmds, flushCmd), -1 // last：最後一次重開 udhcpc
	for i, c := range r.f.cmds {
		if strings.HasPrefix(c, udhcpcCmd) {
			last = i
		}
	}
	r.f.mu.Unlock()
	if flush < 0 || r.f.count(udhcpcCmd) != udhcpc+1 || last < flush {
		t.Fatalf("要先清掉 wlan0 的位址再重開 udhcpc：%v", r.f.cmds)
	}
	if !slices.ContainsFunc(r.logs, func(l string) bool { return strings.Contains(l, "換到另一個網路") }) {
		t.Fatalf("要記日誌：%v", r.logs)
	}
	if slices.ContainsFunc(r.f.cmds, func(c string) bool { return strings.Contains(c, "dhcpcd") }) {
		t.Fatalf("不能動系統的 dhcpcd：%v", r.f.cmds)
	}
	r.f.ip = renewedIP // 新租約到了
	if st := r.m.Poll(); st.IP != renewedIP || st.State != "connected" {
		t.Fatalf("新租約要照常回報：%+v", st)
	}
	if r.f.count(flushCmd) != 1 || r.f.count(udhcpcCmd) != udhcpc+1 {
		t.Fatalf("同一個網路再 Poll 不能重拿：%v", r.f.cmds)
	}
}

// 同一個網路（換 AP 也是同一個 id）不重拿。
func TestPollSameNetworkDoesNotRenew(t *testing.T) {
	r := newMRig()
	r.m.Poll()
	r.m.Poll()
	r.m.Poll()
	if r.f.has(flushCmd) || r.f.has(udhcpcCmd) {
		t.Fatalf("同一個網路不重拿：%v", r.f.cmds)
	}
}

// Join／Forget／Scan 進行中（busy）換了網路：Poll 不重拿，照實回報。Scan、Forget 自己不重開 udhcpc，
// 結束後還是另一個網路就要補拿。
func TestPollDoesNotRenewWhileBusy(t *testing.T) {
	r := newMRig()
	r.m.Poll()
	r.m.busy = true
	r.f.current = officeNetID
	if st := r.m.Poll(); st.IP == "" || string(st.SSID) != "Office" {
		t.Fatalf("busy 時照實回報：%+v", st)
	}
	if r.f.has(flushCmd) || r.f.has(udhcpcCmd) {
		t.Fatalf("busy 時不重拿：%v", r.f.cmds)
	}
	r.m.busy = false
	if st := r.m.Poll(); st.IP != "" || r.f.count(flushCmd) != 1 || r.f.count(udhcpcCmd) != 1 {
		t.Fatalf("結束後還是另一個網路：要補拿：%+v %v", st, r.f.cmds)
	}
}

// Join 成功換到新網路：Join 自己已經重開過 udhcpc、拿到新的 IP，之後的 Poll 不能再清掉重拿。
func TestPollAfterJoinDoesNotRenew(t *testing.T) {
	r := newMRig()
	r.m.Poll()
	if err := r.m.Join([]byte("手机"), psk, false); err != nil {
		t.Fatal(err)
	}
	udhcpc := r.f.count(udhcpcCmd)
	if st := r.m.Poll(); st.IP != "192.168.43.20" || string(st.SSID) != "手机" {
		t.Fatalf("%+v", st)
	}
	if r.f.has(flushCmd) || r.f.count(udhcpcCmd) != udhcpc {
		t.Fatalf("Join 之後不能再重拿：%v", r.f.cmds)
	}
}

// 第一次 COMPLETED（開機、或之前一直沒連上）不重拿。
func TestFirstPollDoesNotRenew(t *testing.T) {
	r := newMRig()
	r.f.current = officeNetID
	r.m.Poll()
	q := newMRig()
	q.f.running = false
	q.m.Poll()
	q.m.Poll() // 連續兩次失敗：off
	q.f.running = true
	q.m.Poll()
	if r.f.has(flushCmd) || q.f.has(flushCmd) {
		t.Fatalf("第一次 COMPLETED 不能重拿：%v %v", r.f.cmds, q.f.cmds)
	}
}
