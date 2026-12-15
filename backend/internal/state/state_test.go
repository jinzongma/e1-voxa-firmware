package state

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func base() State {
	return State{V: 100, Mode: "external", Mic: Mic{State: "off"}, Rec: Rec{State: "idle"},
		Conn: Conn{BT: "none", App: "none"}, Volume: 0.6, Keys: Keys{Left: "右键", Right: "听写"}}
}

func TestUpdateBumpsOnlyOnRealChange(t *testing.T) {
	st := New(base())
	if st.Update(func(s *State) { s.Volume = 0.6 }) {
		t.Fatal("值沒變卻回報有改變")
	}
	if v := st.Snapshot().V; v != 100 {
		t.Fatalf("沒改變卻加了版本號：%d", v)
	}
	if !st.Update(func(s *State) { s.Volume = 0.3 }) {
		t.Fatal("值變了卻回報沒改變")
	}
	if v := st.Snapshot().V; v != 101 {
		t.Fatalf("v = %d，應該是 101", v)
	}
}

func TestSnapshotIsDeepCopy(t *testing.T) {
	st := New(base())
	st.Update(func(s *State) { s.Player = &Player{File: "a.wav", Marks: []float64{1}} })
	snap := st.Snapshot()
	snap.Player.Marks[0] = 99
	snap.Player.File = "x"
	if p := st.Snapshot().Player; p.Marks[0] != 1 || p.File != "a.wav" {
		t.Fatal("改快照影響到了內部狀態")
	}
}

func TestPlayerMarksSerializeAsEmptyArray(t *testing.T) {
	st := New(base())
	st.Update(func(s *State) { s.Player = &Player{File: "a.wav", State: "paused"} })
	b, _ := json.Marshal(st.Snapshot())
	if !strings.Contains(string(b), `"marks":[]`) {
		t.Fatalf("marks 應該是 []：%s", b)
	}
	if !strings.Contains(string(b), `"toast":null`) || !strings.Contains(string(b), `"toastUrgent":false`) {
		t.Fatalf("toast 欄位不對：%s", b)
	}
}

func TestWaitReturnsAtOnceWhenSinceDiffers(t *testing.T) {
	st := New(base())
	t0 := time.Now()
	s := st.Wait(context.Background(), 99, time.Second)
	if time.Since(t0) > 50*time.Millisecond || s.V != 100 {
		t.Fatalf("since 不同時應該立刻回傳，花了 %v", time.Since(t0))
	}
}

func TestWaitWakesOnChange(t *testing.T) {
	st := New(base())
	time.AfterFunc(50*time.Millisecond, func() { st.Update(func(s *State) { s.Mode = "recorder" }) })
	t0 := time.Now()
	s := st.Wait(context.Background(), 100, time.Second)
	if d := time.Since(t0); d < 40*time.Millisecond || d > 500*time.Millisecond {
		t.Fatalf("等了 %v", d)
	}
	if s.V != 101 || s.Mode != "recorder" {
		t.Fatalf("%+v", s)
	}
}

func TestWaitTimesOut(t *testing.T) {
	st := New(base())
	t0 := time.Now()
	s := st.Wait(context.Background(), 100, 100*time.Millisecond)
	if d := time.Since(t0); d < 90*time.Millisecond {
		t.Fatalf("太早回傳：%v", d)
	}
	if s.V != 100 {
		t.Fatalf("v = %d", s.V)
	}
}

func TestToastExpires(t *testing.T) {
	st := New(base())
	st.Toast("电量低", true, 30*time.Millisecond)
	s := st.Snapshot()
	if s.Toast == nil || *s.Toast != "电量低" || !s.ToastUrgent || s.V != 101 {
		t.Fatalf("%+v", s)
	}
	time.Sleep(80 * time.Millisecond)
	s = st.Snapshot()
	if s.Toast != nil || s.ToastUrgent || s.V != 102 {
		t.Fatalf("提示沒有到期清掉：%+v", s)
	}
}

func TestOldToastTimerDoesNotClearNewToast(t *testing.T) {
	st := New(base())
	st.Toast("A", false, 40*time.Millisecond)
	time.Sleep(20 * time.Millisecond)
	st.Toast("B", false, 200*time.Millisecond)
	time.Sleep(60 * time.Millisecond)
	if s := st.Snapshot(); s.Toast == nil || *s.Toast != "B" {
		t.Fatalf("舊的計時器清掉了新的提示：%v", s.Toast)
	}
}
