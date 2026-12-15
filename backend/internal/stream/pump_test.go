package stream

import (
	"fmt"
	"strings"
	"testing"
)

// feed 寫 n 個取樣，值等於「編號 + 1」，方便檢查送出去的是哪幾個。
func feed(p *Pump, n int) {
	s := make([]int32, n)
	base := p.NextIndex()
	for i := range s {
		s[i] = int32(base) + int32(i) + 1
	}
	p.Captured(s)
}

// check 檢查 frames：第一個是 start（如果 wantStart），audio 的編號連續、內容是「編號 + 1」，回傳下一個編號。
func check(t *testing.T, frames []Frame, from uint64, wantStart bool) uint64 {
	t.Helper()
	i := 0
	if wantStart {
		if len(frames) == 0 || frames[0].Type != TypeStart || frames[0].Index != from {
			t.Fatalf("第一包要是 start、編號 %d：%+v", from, frames)
		}
		i = 1
	}
	next := from
	for ; i < len(frames) && frames[i].Type == TypeAudio; i++ {
		f := frames[i]
		if f.Index != next {
			t.Fatalf("audio 編號 %d，要 %d", f.Index, next)
		}
		for k, v := range S24LE(f.Payload) {
			if v != int32(next)+int32(k)+1 {
				t.Fatalf("編號 %d 的取樣是 %d", next+uint64(k), v)
			}
		}
		next += uint64(len(f.Payload) / 3)
	}
	return next
}

func TestMicOnStartsFiftyMsBeforeNow(t *testing.T) {
	p := NewPump(48000)
	feed(p, 10000)
	p.MicOn(0, false)
	fr := p.Next(100)
	if next := check(t, fr, 10000-2400, true); next != 10000 || len(fr) != 11 {
		t.Fatalf("要 1 個 start 加 10 個 5ms 的 audio：%d 個，到 %d", len(fr), next)
	}
	if !p.Active() {
		t.Fatal("開麥後 Active")
	}
}

func TestMicOnFromKeyMark(t *testing.T) {
	p := NewPump(48000)
	feed(p, 5000)
	p.MarkKey(7)
	feed(p, 5000)
	p.MicOn(7, true)
	check(t, p.Next(1000), 5000-2400, true)

	q := NewPump(48000)
	feed(q, 5000)
	q.MarkKey(7)
	feed(q, 5000)
	q.MicOn(8, true) // 找不到這個流水號：從目前位置往前 50ms
	check(t, q.Next(1000), 10000-2400, true)
}

func TestMicOnClampsToOldest(t *testing.T) {
	p := NewPump(48000)
	p.MarkKey(1) // 編號 0
	feed(p, 200000)
	p.MicOn(1, true)
	if fr := p.Next(1); fr[0].Index != 200000-96000 {
		t.Fatalf("按鍵那一刻已經不在 2 秒緩衝裡：從最舊的開始，%d", fr[0].Index)
	}
}

func TestWaitsForFullFrame(t *testing.T) {
	p := NewPump(48000)
	feed(p, 2400)
	p.MicOn(0, false)
	next := check(t, p.Next(100), 0, true)
	feed(p, 100)
	if fr := p.Next(100); len(fr) != 0 {
		t.Fatalf("不滿 5ms 不送：%+v", fr)
	}
	feed(p, 140)
	if got := check(t, p.Next(100), next, false); got != next+240 {
		t.Fatal(got)
	}
}

func TestMicOffSendsTailThenEnd(t *testing.T) {
	p := NewPump(48000)
	feed(p, 2400)
	p.MicOn(0, false)
	first := p.Next(100)
	all := append([]Frame(nil), first...)
	next := check(t, first, 0, true)
	p.MicOff(151) // 7248 個取樣：30 包滿的加 1 包 48 個
	feed(p, 7000)
	fr := p.Next(100)
	all = append(all, fr...)
	next = check(t, fr, next, false)
	if fr[len(fr)-1].Type == TypeEnd {
		t.Fatal("句尾還沒送完不能送 end")
	}
	feed(p, 1000)
	fr = p.Next(100)
	next = check(t, fr, next, false)
	all = append(all, fr...)
	validateWire(t, all)
	last := fr[len(fr)-1]
	if last.Type != TypeEnd || last.Index != 2400+7248 || next != 2400+7248 {
		t.Fatalf("end 的編號要是最後一個取樣的下一個：%+v next %d", last, next)
	}
	if got := len(fr[len(fr)-2].Payload) / 3; got != 48 {
		t.Fatalf("最後一包 audio 可以不滿：%d", got)
	}
	if p.Active() || p.Next(100) != nil {
		t.Fatal("送完 end 就不再送")
	}
}

func TestMicOnDuringTailContinues(t *testing.T) {
	p := NewPump(48000)
	feed(p, 2400)
	p.MicOn(0, false)
	next := check(t, p.Next(100), 0, true)
	p.MicOff(150)
	p.MicOn(9, false) // 句尾還沒送完又開麥：接著送，不重送 start
	feed(p, 48000)
	fr := p.Next(1000)
	if check(t, fr, next, false) != next+48000 || fr[len(fr)-1].Type == TypeEnd {
		t.Fatal("取消關麥後要一直送、不送 end")
	}
}

func TestReconnectedResumes(t *testing.T) {
	p := NewPump(48000)
	feed(p, 4800)
	p.MicOn(0, false)
	check(t, p.Next(100), 2400, true)
	p.Reconnected(3000) // Voxa 只收到 3000 之前的
	feed(p, 240)
	check(t, p.Next(100), 3000, true)

	feed(p, 96000)   // 編號 1 和 Pump 目前的位置都被蓋掉了
	p.Reconnected(1) // 不在緩衝裡：從 Pump 目前的位置接著送，被蓋掉了就從最舊的
	fr := p.Next(1)
	if fr[0].Type != TypeStart || fr[0].Index != p.Oldest() {
		t.Fatalf("目前的位置被蓋掉了，要從最舊的開始：%+v oldest %d", fr[0], p.Oldest())
	}
}

func TestReconnectedWhileIdleDoesNothing(t *testing.T) {
	p := NewPump(48000)
	feed(p, 4800)
	p.Reconnected(100)
	if p.Next(100) != nil {
		t.Fatal("沒開麥時重連不送東西")
	}
}

func TestOverrunSkipsAhead(t *testing.T) {
	p := NewPump(48000)
	feed(p, 2400)
	p.MicOn(0, false)
	first := p.Next(1) // 只拿了 start 和一包
	feed(p, 200000)
	fr := p.Next(1)
	validateWire(t, append(first, fr...))
	if fr[0].Index != p.Oldest() {
		t.Fatalf("送得太慢被蓋掉了：跳到最舊的，%d", fr[0].Index)
	}
}

func TestSetRateAndElapsed(t *testing.T) {
	p := NewPump(48000)
	feed(p, 1000)
	p.SetRate(96000)
	if p.Rate() != 96000 || p.Oldest() != 1000 || p.NextIndex() != 1000 {
		t.Fatal("換取樣率要清空、編號接著算")
	}
	feed(p, 9600)
	p.MicOn(0, false)
	feed(p, 96000)
	if e := p.Elapsed(); e < 1.04 || e > 1.06 {
		t.Fatalf("從開麥的位置算：%v", e) // 往前 50ms 加上 1 秒
	}
	p.Stop()
	if p.Active() || p.Elapsed() != 0 {
		t.Fatal("Stop")
	}
}

func TestMicOnAfterUnsentEndFinishesOldUtterance(t *testing.T) {
	p := NewPump(48000)
	feed(p, 10000)
	p.MicOn(0, false) // 沒連線：都沒呼叫 Next
	feed(p, 2400)
	p.MicOff(0)
	oldEnd := p.NextIndex()
	feed(p, 4800)
	p.MicOn(0, false)
	fr := p.Next(1000)
	validateWire(t, fr)
	var ends, starts []uint64
	for _, f := range fr {
		switch f.Type {
		case TypeEnd:
			ends = append(ends, f.Index)
		case TypeStart:
			starts = append(starts, f.Index)
		}
	}
	newStart := oldEnd + 4800 - 2400
	if len(ends) != 1 || ends[0] != oldEnd || len(starts) != 2 || starts[0] != 10000-2400 || starts[1] != newStart || !p.Active() {
		t.Fatalf("先送完上一句（end %d），再開新的一句（start %d）：end %v start %v", oldEnd, newStart, ends, starts)
	}
}

// validateWire 檢查一串封包對 Voxa 來說格式正確（resume-contract.md v2）：
// audio 之前一定有 start；一句裡編號不能往回（可以往前跳）；開著的時候來的 start 只能是接續
// （編號不早於上一個 audio 的下一個）；end 的編號不早於最後一個 audio 的下一個；空的 start/end 編號相同。
func validateWire(t *testing.T, frames []Frame) {
	t.Helper()
	open, hadAudio := false, false
	var expect uint64
	for i, f := range frames {
		switch f.Type {
		case TypeStart:
			if open && f.Index < expect {
				t.Fatalf("第 %d 包：開著的時候 start 往回了（%d < %d）：%s", i, f.Index, expect, wire(frames))
			}
			if !open {
				hadAudio = false
			}
			open, expect = true, f.Index
		case TypeAudio:
			if !open || f.Index < expect {
				t.Fatalf("第 %d 包：audio 前沒有 start 或編號往回了（要 >= %d）：%s", i, expect, wire(frames))
			}
			hadAudio = true
			expect = f.Index + uint64(len(f.Payload)/3)
		case TypeEnd:
			if !open || f.Index < expect || (!hadAudio && f.Index != expect) {
				t.Fatalf("第 %d 包：end 沒有對應的 start 或編號不對（要 >= %d）：%s", i, expect, wire(frames))
			}
			open = false
		}
	}
}

// wire 把封包濃縮成「S100 A100-340 E340」這種字串，連續的 audio 併成一段。
func wire(frames []Frame) string {
	var parts []string
	for _, f := range frames {
		switch f.Type {
		case TypeStart:
			parts = append(parts, fmt.Sprintf("S%d", f.Index))
		case TypeEnd:
			parts = append(parts, fmt.Sprintf("E%d", f.Index))
		case TypeAudio:
			to := f.Index + uint64(len(f.Payload)/3)
			if n := len(parts); n > 0 && strings.HasPrefix(parts[n-1], "A") && strings.HasSuffix(parts[n-1], fmt.Sprintf("-%d", f.Index)) {
				parts[n-1] = parts[n-1][:strings.LastIndex(parts[n-1], "-")] + fmt.Sprintf("-%d", to)
			} else {
				parts = append(parts, fmt.Sprintf("A%d-%d", f.Index, to))
			}
		}
	}
	return strings.Join(parts, " ")
}

func expectWire(t *testing.T, frames []Frame, want string) {
	t.Helper()
	validateWire(t, frames)
	if got := wire(frames); got != want {
		t.Fatalf("封包不對：\n得到 %s\n要   %s", got, want)
	}
}

// twoUtterances 做出兩句話，第一句的封包全部「寫進斷掉的 socket」（Next 取走但沒人收到）：
// u1 從 2400 開始，錄到 7200 時關麥（句尾 tail 個取樣），u2 在第一句 end 之後開始。
// 回傳 u1 的 end、u2 的開頭和目前錄到哪裡。
func twoUtterances(p *Pump, tail int) (end, u2, next uint64) {
	feed(p, 4800)
	p.MicOn(0, false)
	p.Next(5) // start 和 5 包送進斷掉的 socket
	feed(p, 2400)
	p.MicOff(tail * 1000 / 48000)
	feed(p, tail)
	p.Next(1 << 20) // 句尾和 end 也送進斷掉的 socket
	end = 7200 + uint64(tail)
	feed(p, 4800)
	p.MicOn(0, false)
	next = p.NextIndex()
	return end, max(next-2400, end), next
}

func TestWireResumeInsideUtterance(t *testing.T) {
	p := NewPump(48000)
	feed(p, 4800)
	p.MicOn(0, false)
	p.Next(5) // 送進斷掉的 socket
	feed(p, 2400)
	p.Reconnected(3120) // Voxa 只收到 3120 之前的
	expectWire(t, p.Next(1000), "S3120 A3120-7200")
}

func TestWireLostTailAndEnd(t *testing.T) {
	for _, tail := range []int{0, 7200} {
		p := NewPump(48000)
		end, u2, next := twoUtterances(p, tail)
		p.Reconnected(3600)
		want := fmt.Sprintf("S3600 A3600-%d E%d S%d A%d-%d", end, end, u2, u2, next)
		expectWire(t, p.Next(1000), want)
	}
}

func TestWireGotAllAudioButNotEnd(t *testing.T) {
	for _, tail := range []int{0, 7200} {
		p := NewPump(48000)
		end, u2, next := twoUtterances(p, tail)
		p.Reconnected(end) // Voxa 收完 u1 的聲音，沒收到 end
		want := fmt.Sprintf("S%d E%d S%d A%d-%d", end, end, u2, u2, next)
		expectWire(t, p.Next(1000), want)
	}
}

func TestWireGotEnd(t *testing.T) {
	for _, tail := range []int{0, 7200} {
		p := NewPump(48000)
		end, u2, next := twoUtterances(p, tail)
		p.Next(1000) // 這次 u2 的封包有送到
		p.Reconnected(end)
		// 和沒收到 end 一樣：Voxa 看到空的 start/end 會忽略
		want := fmt.Sprintf("S%d E%d S%d A%d-%d", end, end, u2, u2, next)
		expectWire(t, p.Next(1000), want)
	}
}

func TestWireResumeFromOlderThanRing(t *testing.T) {
	p := NewPump(48000)
	feed(p, 4800)
	p.MicOn(0, false)
	feed(p, 200000) // 開著麥一直錄，2 秒緩衝早就蓋過去了
	p.Reconnected(1000)
	fr := p.Next(10)
	validateWire(t, fr)
	if fr[0].Type != TypeStart || fr[0].Index != p.Oldest() || fr[1].Index != p.Oldest() {
		t.Fatalf("要從最舊的取樣重新 start：%s oldest %d", wire(fr), p.Oldest())
	}

	q := NewPump(48000) // 已經關麥的一句，end 還在緩衝裡
	feed(q, 4800)
	q.MicOn(0, false)
	feed(q, 2400)
	q.MicOff(0)
	feed(q, 92800) // Next = 100000，最舊的是 4000
	q.Reconnected(1000)
	expectWire(t, q.Next(1000), "S4000 A4000-7200 E7200")
}

func TestWireNewUtteranceNeverOverlapsPrevious(t *testing.T) {
	p := NewPump(48000)
	feed(p, 4800)
	p.MicOn(0, false)
	feed(p, 2400)
	p.MicOff(1000) // end = 7200+48000
	feed(p, 48000)
	feed(p, 100) // 關麥句尾已錄完
	p.MicOn(0, false)
	feed(p, 480)
	fr := p.Next(1000)
	validateWire(t, fr)
	for _, f := range fr {
		if f.Type == TypeStart && f.Index != 2400 && f.Index < 7200+48000 {
			t.Fatalf("下一句不能早於上一句的 end：%s", wire(fr))
		}
	}
}

// 送得太慢：這一句（部分或全部）掉出緩衝，封包往前跳，還是要送 end，再 start 下一句。
func TestWireSlowLinkJumpsForwardAndStillEnds(t *testing.T) {
	p := NewPump(48000)
	feed(p, 4800)
	p.MicOn(0, false) // u1 從 2400 開始，一直沒送
	feed(p, 200000)
	p.MicOff(0)
	end := p.NextIndex()
	feed(p, 4800)
	p.MicOn(0, false)
	next := p.NextIndex()
	u2 := max(next-2400, end)
	expectWire(t, p.Next(1<<20), fmt.Sprintf("S%d A%d-%d E%d S%d A%d-%d", p.Oldest(), p.Oldest(), end, end, u2, u2, next))

	q := NewPump(48000) // u1 整句都掉出緩衝
	feed(q, 4800)
	q.MicOn(0, false)
	feed(q, 2400)
	q.MicOff(0)
	feed(q, 200000)
	q.MicOn(0, false)
	feed(q, 480)
	next = q.NextIndex()
	expectWire(t, q.Next(1<<20), fmt.Sprintf("S7200 E7200 S%d A%d-%d", next-480-2400, next-480-2400, next))
}

func TestWireManyQueuedUtterancesBehindLaggingCursor(t *testing.T) {
	p := NewPump(48000)
	for i := 0; i < 40; i++ {
		feed(p, 480)
		p.MicOn(0, false)
		feed(p, 480)
		p.MicOff(0)
		feed(p, 480)
	}
	if len(p.utts) != 40 {
		t.Fatalf("游標還在最前面，後面的句子一句都不能丟：%d", len(p.utts))
	}
	fr := p.Next(1 << 20)
	validateWire(t, fr)
	starts, ends := 0, 0
	for _, f := range fr {
		switch f.Type {
		case TypeStart:
			starts++
		case TypeEnd:
			ends++
		}
	}
	if starts != 40 || ends != 40 {
		t.Fatalf("40 句都要送：start %d end %d", starts, ends)
	}
	feed(p, 480)
	p.MicOn(0, false)
	if len(p.utts) > maxUtts {
		t.Fatalf("送完之後要把舊的丟到上限：%d", len(p.utts))
	}
	validateWire(t, p.Next(1<<20))
}

func TestWireReconnectFromZeroReplaysFromStart(t *testing.T) {
	p := NewPump(48000)
	feed(p, 4800)
	p.MicOn(0, false)
	p.Next(5) // 第一條連線只收到一部分
	feed(p, 2400)
	p.Reconnected(0)
	expectWire(t, p.Next(1000), "S2400 A2400-7200")

	feed(p, 200000)
	p.Reconnected(0)
	fr := p.Next(1000)
	validateWire(t, fr)
	if fr[0].Type != TypeStart || fr[0].Index != p.Oldest() {
		t.Fatalf("要從最舊的取樣重放：%s", wire(fr))
	}
}

func TestWireSetRateKeepsUnfinishedUtterance(t *testing.T) {
	p := NewPump(48000)
	feed(p, 4800)
	p.MicOn(0, false)
	feed(p, 2400)
	p.MicOff(0) // end = 7200，還沒送
	p.SetRate(96000)
	feed(p, 9600)
	p.MicOn(0, false)
	feed(p, 9600)
	fr := p.Next(1000)
	validateWire(t, fr)
	if len(fr) < 4 || wire(fr[:2]) != "S7200 E7200" || fr[2].Type != TypeStart || fr[2].Index != 7200+9600-4800 {
		t.Fatalf("舊的一句要先送 start(end) end(end)：%s", wire(fr))
	}
	if r, _, _, _ := ParseStart(fr[2].Payload); r != 96000 {
		t.Fatalf("新的一句用新的取樣率：%d", r)
	}
}

// voxaSeg 是模擬 Voxa 收到的一段聲音（resume-contract.md 的接收規則）。
type voxaSeg struct {
	from, to uint64
	ended    bool
}

// voxaSim 照 Voxa 的規則收封包：start 在沒有開著的段時先掛著，第一個 audio 才開段；
// 開著的時候來的 start 一律是接續；end 關掉開著的段。
func voxaSim(frames []Frame) []voxaSeg {
	var segs []voxaSeg
	open, pending := false, false
	for _, f := range frames {
		switch f.Type {
		case TypeStart:
			if !open {
				pending = true
			}
		case TypeAudio:
			to := f.Index + uint64(len(f.Payload)/3)
			switch {
			case open:
				segs[len(segs)-1].to = to
			case pending:
				segs, open, pending = append(segs, voxaSeg{from: f.Index, to: to}), true, false
			}
		case TypeEnd:
			if open {
				segs[len(segs)-1].to, segs[len(segs)-1].ended = f.Index, true
				open = false
			}
			pending = false
		}
	}
	return segs
}

// Wi-Fi 掉了：SetCapture(false) 對應 Interrupt，u1 的 end 在斷掉的 socket 裡丟了，恢復後 u2 開麥、重連。
func TestWireInterruptKeepsEndForLaterReconnect(t *testing.T) {
	p := NewPump(48000)
	feed(p, 4800)
	p.MicOn(0, false)
	got := p.Next(5) // Voxa 收到 start 和 5 包，到 3600
	feed(p, 2400)
	p.Interrupt()     // 沒有 IP 了，u1 在 7200 結束
	p.Next(1 << 20)   // 剩下的和 end 寫進斷掉的 socket
	feed(p, 4800)     // 擷取恢復
	p.MicOn(0, false) // u2 從 12000-2400 = 9600 開始
	feed(p, 2400)
	p.Reconnected(3600)
	fr := p.Next(1 << 20)
	expectWire(t, fr, "S3600 A3600-7200 E7200 S9600 A9600-14400")
	segs := voxaSim(append(got, fr...))
	if len(segs) != 2 || segs[0] != (voxaSeg{2400, 7200, true}) || segs[1].from != 9600 || segs[1].ended {
		t.Fatalf("u1 和 u2 要分成兩段：%+v", segs)
	}
}

// 斷線超過 2 秒：u1 的取樣早就掉出緩衝，還是要送出空的 start(end) end(end)，不能被丟掉。
func TestWireLongOutageEmptyPairNotDropped(t *testing.T) {
	p := NewPump(48000)
	end, _, _ := twoUtterances(p, 0)
	feed(p, 200000) // u2 還開著，斷線期間一直錄
	p.Reconnected(3600)
	fr := p.Next(1 << 20)
	validateWire(t, fr)
	o := p.Oldest()
	want := fmt.Sprintf("S%d E%d S%d A%d-%d", end, end, o, o, p.NextIndex())
	if got := wire(fr); got != want {
		t.Fatalf("u1 要補一個空的 start/end：\n得到 %s\n要   %s", got, want)
	}
}

func TestWireReconnectFromZeroWhenCursorPastFirst(t *testing.T) {
	p := NewPump(48000)
	feed(p, 4800)
	p.MicOn(0, false)
	feed(p, 2400)
	p.MicOff(0)
	feed(p, 2400)
	p.MicOn(0, false)
	feed(p, 2400)
	p.MicOff(0)
	p.Next(1 << 20) // 兩句都送完，游標在最後
	if p.Active() {
		t.Fatal("都送完了")
	}
	p.Reconnected(0)
	expectWire(t, p.Next(1<<20), "S2400 A2400-7200 E7200 S7200 A7200-12000 E12000")
}

func TestStopClearsUtterances(t *testing.T) {
	p := NewPump(48000)
	feed(p, 4800)
	p.MicOn(0, false)
	feed(p, 2400)
	p.MicOff(0)
	p.Stop()
	p.Reconnected(3000)
	p.Reconnected(0)
	if len(p.utts) != 0 || p.Active() || p.Next(100) != nil {
		t.Fatal("Stop（換會話）要清掉所有句子")
	}
}

// 停了又開的擷取：環裡還留著上一次的舊聲音，編號接著算。新的一句的起點（往前 50ms 的預錄）
// 不能早於這次擷取開始的編號。
func TestMicOnNotBeforeCaptureStart(t *testing.T) {
	p := NewPump(48000)
	feed(p, 4800) // 上一次擷取留下的
	p.MarkCaptureStart()
	feed(p, 480)
	p.MicOn(0, false)
	expectWire(t, p.Next(1000), "S4800 A4800-5280")
}

// 按下錄音鍵才開擷取：MarkKey 就在擷取開始的那一刻，往前 50ms 的預錄也不能伸到上一次擷取的舊聲音。
func TestMarkKeyPreRollNotBeforeCaptureStart(t *testing.T) {
	p := NewPump(48000)
	feed(p, 4800)
	p.MarkCaptureStart()
	p.MarkKey(1)
	feed(p, 4800)
	p.MicOn(1, true)
	expectWire(t, p.Next(1000), "S4800 A4800-9600")

	q := NewPump(48000) // 擷取已經開了一陣子：預錄照常往前 50ms
	q.MarkCaptureStart()
	feed(q, 4800)
	q.MarkKey(1)
	feed(q, 480)
	q.MicOn(1, true)
	expectWire(t, q.Next(1000), "S2400 A2400-5280")
}

// Reconnected(0) 重送最舊的一句：句子本來就在當時的擷取裡，不受之後的擷取起點影響。
func TestReconnectFromZeroIgnoresLaterCaptureStart(t *testing.T) {
	p := NewPump(48000)
	feed(p, 4800)
	p.MicOn(0, false)
	feed(p, 2400)
	p.MicOff(0)
	p.MarkCaptureStart() // 擷取停了又開
	feed(p, 480)
	p.Reconnected(0)
	expectWire(t, p.Next(1000), "S2400 A2400-7200 E7200")
}

// Recording：最後一句還開著、或關麥後句尾還沒錄到 end 時要繼續擷取。
func TestRecording(t *testing.T) {
	p := NewPump(48000)
	if p.Recording() {
		t.Fatal("沒有句子不必錄")
	}
	feed(p, 2400)
	p.MicOn(0, false)
	if !p.Recording() {
		t.Fatal("開著麥要錄")
	}
	p.MicOff(10) // 句尾 480 個
	feed(p, 240)
	if !p.Recording() {
		t.Fatal("句尾還沒錄完要繼續錄")
	}
	feed(p, 240)
	if p.Recording() {
		t.Fatal("句尾錄完就不必錄")
	}
	p.MicOn(0, false)
	p.MicOff(0)
	if p.Recording() {
		t.Fatal("tail 0：關麥就不必錄")
	}
	p.MicOn(0, false)
	p.Interrupt()
	if p.Recording() {
		t.Fatal("中斷之後不必錄")
	}
}
