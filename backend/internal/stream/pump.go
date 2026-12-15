package stream

// Frame 是一個還沒加密的封包。
type Frame struct {
	Type    Type
	Index   uint64
	Payload []byte
}

const (
	ringSeconds = 2  // 預錄緩衝（設計 §8.1）
	frameMs     = 5  // 每包 5ms
	preRollMs   = 50 // 開麥從按鍵那一刻往前 50ms
	markSlots   = 32 // 記住最近幾次按鍵的取樣編號
	maxUtts     = 32 // 記住最近幾句的邊界（只是幾個數字；取樣掉出緩衝後還要靠它補上 end）
)

type mark struct {
	seq   uint32
	index uint64
	ok    bool
}

// utt 是一句話：start 是第一個要送的取樣，end 是最後一個的下一個。hasEnd 表示已經關麥（end 有值）；
// 擷取還沒到 end 時（句尾還在錄）MicOn 可以取消關麥。
type utt struct {
	start, end uint64
	hasEnd     bool
}

// Pump 決定從預錄緩衝送哪些取樣（設計 §8.1）：開麥從按鍵那一刻往前 50ms 開始送、
// 關麥多送 tailMs 再送 end、斷線重連時照 Voxa 的 resumeFrom 續傳（見 resume-contract.md）。
// 「寫出去」不等於「對方收到」：寫進已經斷掉的 socket 的封包會不見，所以最近幾句都留著，
// 重連後只信 resumeFrom。不是並行安全的，由 Streamer 加鎖。
type Pump struct {
	ring     *Ring
	rate     int
	frameLen int
	marks    [markSlots]mark

	utts      []utt  // 最近幾句，舊的在前
	cur       int    // 送到哪一句；等於 len(utts) 表示沒有東西要送
	pos       uint64 // cur 這一句下一個要送的取樣
	needStart bool   // 下一包要先送 start
	floor     uint64 // 這次擷取開始的編號：新的一句（含往前 50ms 的預錄）不能早於它
}

func NewPump(rate int) *Pump {
	p := &Pump{ring: NewRing(rate * ringSeconds)}
	p.setRate(rate)
	return p
}

func (p *Pump) setRate(rate int) { p.rate, p.frameLen = rate, rate*frameMs/1000 }

// SetRate 換取樣率：清空預錄緩衝（編號接著算）。只在沒開麥時呼叫。記住的句子不清：
// 還沒送完的舊句子之後只會產生空的 start(end) end(end)，Voxa 會處理；清掉反而會漏掉 end。
func (p *Pump) SetRate(rate int) {
	p.ring.Reset(rate * ringSeconds)
	p.setRate(rate)
}

func (p *Pump) Rate() int          { return p.rate }
func (p *Pump) Oldest() uint64     { return p.ring.Oldest() }
func (p *Pump) NextIndex() uint64  { return p.ring.Next() }
func (p *Pump) Captured(s []int32) { p.ring.Write(s) }

// Active：還有東西要送（有一句開著，或關了麥但 end 還沒送出去）。
func (p *Pump) Active() bool { return p.cur < len(p.utts) }

// Recording：最後一句還要錄（還開著，或關了麥但句尾還沒錄到 end）。這時不能停擷取。
func (p *Pump) Recording() bool {
	n := len(p.utts)
	return n > 0 && (!p.utts[n-1].hasEnd || p.ring.Next() < p.utts[n-1].end)
}

// MarkCaptureStart 記下這次擷取從哪個編號開始（= 目前的 ring.Next()）。按下錄音鍵才開擷取，
// 停了又開時編號接著算，環裡還留著上一次（可能是幾分鐘前）的聲音；新的一句的起點和預錄都不能早於這裡。
// 擷取停下時也呼叫：停著的時候編號不動，下一次擷取一定從這裡開始。
func (p *Pump) MarkCaptureStart() { p.floor = p.ring.Next() }

// MarkKey 記下按鍵事件 seq 發生時的取樣編號，之後 MicOn(seq) 從這裡往前 50ms 開始送。
func (p *Pump) MarkKey(seq uint32) {
	p.marks[seq%markSlots] = mark{seq: seq, index: p.ring.Next(), ok: true}
}

// prune 句子超過上限時丟最舊的：只丟已經關麥、而且在 cur 後面（已經送過）的；cur 和之後的一句都不丟。
// 取樣掉出緩衝的句子不丟：邊界只是數字，Next 靠它補上 end。
func (p *Pump) prune() {
	for len(p.utts) > maxUtts && p.cur > 0 && p.utts[0].hasEnd {
		p.utts = append(p.utts[:0], p.utts[1:]...)
		p.cur--
	}
}

// MicOn 開麥。上一句還開著或句尾還沒錄完就取消關麥、接著送，不重來；否則開新的一句。
func (p *Pump) MicOn(seq uint32, hasSeq bool) {
	p.prune()
	if n := len(p.utts); n > 0 {
		if u := &p.utts[n-1]; !u.hasEnd || p.ring.Next() < u.end {
			u.hasEnd = false
			return
		}
	}
	at := p.ring.Next()
	if m := p.marks[seq%markSlots]; hasSeq && m.ok && m.seq == seq {
		at = m.index
	}
	back := uint64(p.rate * preRollMs / 1000)
	at = max(at, back) - back
	at = max(at, p.ring.Oldest(), p.floor) // 不送上一次擷取留在環裡的舊聲音
	if n := len(p.utts); n > 0 {
		at = max(at, p.utts[n-1].end) // 句子不重疊
	}
	if p.cur >= len(p.utts) {
		p.cur, p.pos, p.needStart = len(p.utts), at, true
	}
	p.utts = append(p.utts, utt{start: at})
	p.prune()
}

// MicOff 關麥：再送 tailMs 的聲音，然後送 end。
func (p *Pump) MicOff(tailMs int) {
	n := len(p.utts)
	if n == 0 || p.utts[n-1].hasEnd {
		return
	}
	u := &p.utts[n-1]
	u.hasEnd, u.end = true, p.ring.Next()+uint64(p.rate*tailMs/1000)
}

// Interrupt：不能再擷取了（例如 Wi-Fi 沒有 IP），但會話還在。把開著（或句尾還沒錄完）的一句在目前錄到的地方結束，
// 句子和游標都留著，之後重連才送得出這句的 end，下一句不會被 Voxa 當成接續。
func (p *Pump) Interrupt() {
	n := len(p.utts)
	if n == 0 {
		return
	}
	u := &p.utts[n-1]
	if !u.hasEnd {
		u.hasEnd, u.end = true, p.ring.Next()
	} else {
		u.end = min(u.end, p.ring.Next())
	}
}

// Stop：會話結束，不送 end，也不記得任何一句（只讓出麥克風用 Interrupt，不是 Stop）。
func (p *Pump) Stop() { p.utts, p.cur, p.needStart = nil, 0, false }

// Reconnected：新的 TCP 連線驗證通過，resumeFrom 是 Voxa 還需要的下一個取樣編號。
// 之前寫出去的不一定到了，所以重連後只信 resumeFrom：
//   - 0：這個會話 Voxa 什麼都沒收到，從記得的最舊一句的開頭重送（只會是這個會話緩衝裡的聲音）。
//   - 其他：從第一個「還開著、或 end 不早於 resumeFrom」的句子，在 resumeFrom（不早於這句的開頭）重送 start 和後面的聲音。
func (p *Pump) Reconnected(resumeFrom uint64) {
	p.prune()
	if len(p.utts) == 0 {
		return
	}
	if resumeFrom == 0 {
		p.cur, p.pos, p.needStart = 0, p.utts[0].start, true
		return
	}
	for i, u := range p.utts {
		if u.hasEnd && u.end < resumeFrom {
			continue
		}
		p.cur, p.pos, p.needStart = i, max(resumeFrom, u.start), true
		return
	}
	p.cur = len(p.utts)
}

// Elapsed 是最近這一句（從往前 50ms 那裡算）到現在的秒數；沒有東西要送時是 0。
func (p *Pump) Elapsed() float64 {
	n := len(p.utts)
	if n == 0 || !p.Active() {
		return 0
	}
	return float64(p.ring.Next()-p.utts[n-1].start) / float64(p.rate)
}

// Next 回傳現在可以送的封包，最多 maxAudio 個 audio。沒有東西要送時回傳 nil。
// 一句話一定是 start、audio…、end；被取代或重連造成的缺口由 start 的編號表示。
func (p *Pump) Next(maxAudio int) []Frame {
	p.prune()
	var out []Frame
	buf := make([]int32, p.frameLen)
	n := 0
	for p.cur < len(p.utts) {
		u := p.utts[p.cur]
		p.pos = max(p.pos, u.start, p.ring.Oldest()) // 送得太慢被蓋掉了：往前跳，Voxa 看到編號跳號會補空白（不會往回）
		if u.hasEnd {
			p.pos = min(p.pos, u.end)
		}
		if p.needStart {
			out = append(out, Frame{Type: TypeStart, Index: p.pos, Payload: StartPayload(p.rate)})
			p.needStart = false
		}
		for ; n < maxAudio; n++ {
			limit := p.ring.Next()
			if u.hasEnd {
				limit = min(limit, u.end)
			}
			if limit <= p.pos {
				break
			}
			avail := limit - p.pos
			if avail < uint64(p.frameLen) && !(u.hasEnd && limit == u.end) {
				break // 湊滿 5ms 再送；句尾最後一包可以不滿
			}
			k := p.ring.Read(p.pos, buf[:min(avail, uint64(p.frameLen))])
			if k == 0 {
				break
			}
			pl := make([]byte, 3*k)
			PutS24LE(pl, buf[:k])
			out = append(out, Frame{Type: TypeAudio, Index: p.pos, Payload: pl})
			p.pos += uint64(k)
		}
		if !u.hasEnd || p.pos < u.end {
			break
		}
		out = append(out, Frame{Type: TypeEnd, Index: u.end})
		p.cur++
		if p.cur < len(p.utts) {
			p.pos, p.needStart = p.utts[p.cur].start, true
		}
	}
	return out
}
