package audio

import (
	"bytes"
	"encoding/binary"
	"errors"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

type fakeSink struct {
	mu      sync.Mutex
	buf     bytes.Buffer
	killed  bool
	drained bool
	rate    int
}

func (s *fakeSink) Write(b []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.buf.Write(b)
}
func (s *fakeSink) Drain() error { s.mu.Lock(); s.drained = true; s.mu.Unlock(); return nil }
func (s *fakeSink) Kill()        { s.mu.Lock(); s.killed = true; s.mu.Unlock() }
func (s *fakeSink) bytes() []byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]byte(nil), s.buf.Bytes()...)
}

type sinks struct {
	mu   sync.Mutex
	all  []*fakeSink
	fail bool
}

func (k *sinks) open(rate int) (Sink, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.fail {
		return nil, errors.New("aplay 開不起來")
	}
	s := &fakeSink{rate: rate}
	k.all = append(k.all, s)
	return s, nil
}

func (k *sinks) last() *fakeSink {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.all[len(k.all)-1]
}

// rampTrack 寫一個 8kHz 單聲道檔，第 i 個取樣的值是 i%30000。
func rampTrack(t *testing.T, secs float64) Track {
	t.Helper()
	p := filepath.Join(t.TempDir(), "r.wav")
	n := int(8000 * secs)
	pcm := make([]byte, n*2)
	for i := 0; i < n; i++ {
		binary.LittleEndian.PutUint16(pcm[i*2:], uint16(int16(i%30000)))
	}
	w, err := Create(p, Format{Rate: 8000, Channels: 1})
	if err != nil {
		t.Fatal(err)
	}
	w.Write(pcm)
	w.Close()
	return Track{Path: p, File: "r.wav", Format: Format{Rate: 8000, Channels: 1}, Dur: float64(n) / 8000, Marks: []float64{}}
}

func waitState(t *testing.T, p *Player, want string) PlayerStatus {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for {
		if st := p.Status(); st.State == want {
			return st
		}
		if time.Now().After(deadline) {
			t.Fatalf("2 秒內沒有變成 %s：%+v", want, p.Status())
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestPlaysToEndThenPausesAtDur(t *testing.T) {
	k := &sinks{}
	changed := make(chan struct{}, 4)
	p := NewPlayer(k.open, func() { changed <- struct{}{} })
	p.SetVolume(1)
	tr := rampTrack(t, 0.3)
	if err := p.Open(tr); err != nil {
		t.Fatal(err)
	}
	if st := p.Status(); st.State != "playing" || st.File != "r.wav" {
		t.Fatalf("%+v", st)
	}
	select {
	case <-changed:
	case <-time.After(2 * time.Second):
		t.Fatal("播完沒有通知")
	}
	if st := p.Status(); st.State != "paused" || st.Pos != tr.Dur {
		t.Fatalf("%+v", st)
	}
	s := k.last()
	if !s.drained || s.killed || s.rate != 8000 {
		t.Fatalf("drained=%v killed=%v rate=%d", s.drained, s.killed, s.rate)
	}
	out := s.bytes()
	if len(out) != 2400*4 {
		t.Fatalf("送出 %d 位元組", len(out))
	}
	for i := 0; i < 2400; i++ {
		l := int16(binary.LittleEndian.Uint16(out[i*4:]))
		r := int16(binary.LittleEndian.Uint16(out[i*4+2:]))
		if l != int16(i%30000) || r != l {
			t.Fatalf("第 %d 幀 %d/%d", i, l, r)
		}
	}
}

func TestPauseKillsSinkAndKeepsPosition(t *testing.T) {
	k := &sinks{}
	p := NewPlayer(k.open, nil)
	p.Open(rampTrack(t, 2))
	time.Sleep(150 * time.Millisecond)
	p.Pause()
	st := p.Status()
	if st.State != "paused" || st.Pos < 0.08 || st.Pos > 0.3 {
		t.Fatalf("%+v", st)
	}
	if !k.last().killed {
		t.Fatal("暫停時要結束 aplay")
	}
	time.Sleep(50 * time.Millisecond)
	if p.Status().Pos != st.Pos {
		t.Fatal("暫停後位置還在走")
	}
}

func TestSeekWhilePausedThenPlayStartsThere(t *testing.T) {
	k := &sinks{}
	p := NewPlayer(k.open, nil)
	p.SetVolume(1)
	p.Open(rampTrack(t, 2))
	p.Pause()
	p.Seek(1.5)
	if p.Status().Pos != 1.5 {
		t.Fatal("Seek")
	}
	p.Play()
	time.Sleep(60 * time.Millisecond)
	p.Pause()
	out := k.last().bytes()
	if len(out) < 4 {
		t.Fatal("沒有送出資料")
	}
	if got := int16(binary.LittleEndian.Uint16(out)); got != 12000 {
		t.Fatalf("從取樣值 %d 開始播，應該是 12000", got)
	}
}

func TestSeekClampsToDuration(t *testing.T) {
	p := NewPlayer((&sinks{}).open, nil)
	tr := rampTrack(t, 1)
	p.Open(tr)
	p.Pause()
	p.Seek(1e9)
	if p.Status().Pos != tr.Dur {
		t.Fatal("超過結尾要停在結尾")
	}
	p.Seek(-3)
	if p.Status().Pos != 0 {
		t.Fatal("負數要變 0")
	}
}

func TestVolumeZeroIsSilent(t *testing.T) {
	k := &sinks{}
	p := NewPlayer(k.open, nil)
	p.SetVolume(0)
	p.Open(rampTrack(t, 0.1))
	waitState(t, p, "paused")
	for _, b := range k.last().bytes() {
		if b != 0 {
			t.Fatal("音量 0 應該全部是 0")
		}
	}
}

func TestSinkOpenFailureLeavesPaused(t *testing.T) {
	p := NewPlayer((&sinks{fail: true}).open, nil)
	if err := p.Open(rampTrack(t, 1)); err == nil {
		t.Fatal("應該回傳錯誤")
	}
	if st := p.Status(); st.State != "paused" || st.File != "r.wav" {
		t.Fatalf("%+v", st)
	}
}

func TestPrevMarkPos(t *testing.T) {
	cases := []struct {
		pos   float64
		marks []float64
		want  float64
	}{
		{25, nil, 15},
		{5, nil, 0},
		{25, []float64{12.5, 24.5}, 12.5},
		{300.5, []float64{12.5, 300.1}, 12.5},
		{301.2, []float64{12.5, 300.1}, 300.1},
	}
	for _, c := range cases {
		if got := PrevMarkPos(c.pos, c.marks); got != c.want {
			t.Errorf("PrevMarkPos(%v, %v) = %v，應該是 %v", c.pos, c.marks, got, c.want)
		}
	}
}
