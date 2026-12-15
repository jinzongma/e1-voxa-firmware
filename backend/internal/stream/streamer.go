package stream

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/binary"
	"io"
	"net"
	"sync"
	"time"

	"e1d/internal/audio"
	"e1d/internal/logx"
)

// StreamChannels：推流擷取兩個聲道（設計 §8.1，arecord -c 2），用第 Config.Channel 個。
const StreamChannels = 2

// Config 是推流的聲音設定：設定檔的 streamRate 加上麥克風處理參數。
type Config struct {
	Rate       int
	Channel    int
	Gain       float64
	HighpassHz float64
}

const (
	handshakeTimeout = 2 * time.Second
	writeTimeout     = time.Second
	pingEvery        = time.Second
	levelEvery       = 66 * time.Millisecond // 音量條每秒約 15 次（設計 §6.4）
	maxFramesPerLoop = 64
	// warmupMs：arecord 剛啟動的滿刻度瞬變，每次擷取開始後這麼久的取樣歸零。真機量過（照
	// ArecordCaptureLowLatency 的參數、喇叭放 1 kHz、5 次）：瞬變只有前 10–15ms，之後立刻有聲音，
	// 取 25ms 留一點餘裕。按下錄音鍵才開擷取，歸零多久開頭就少多久，不能再用 200ms。
	warmupMs = 25
	// armLinger：放開錄音鍵後 arecord 再開著多久。Voxa 判斷單擊／雙擊有 0.2 秒視窗，之後才送 mic on。
	armLinger = time.Second
)

// Streamer 把麥克風的聲音經 Wi-Fi 送給 Voxa（設計 §8.1）。方法可以從不同 goroutine 呼叫。
//
// 按下錄音鍵才開 arecord（2026-11-18）：會話有效、允許擷取之外，還要「需要麥克風」才擷取——
// 錄音鍵按著、放開後 armLinger 內、麥開著、或還有一句沒錄完（見 needMicLocked）。
// 都不成立就關掉 arecord；句尾 tail 錄完的那一刻在 captured() 裡檢查。
type Streamer struct {
	capture audio.CaptureFunc
	logf    func(format string, args ...any)
	// OnLevel 在麥克風開著時約每 66ms 呼叫一次：峰值（0–1）和開麥到現在的秒數。在鎖外呼叫。
	OnLevel func(peak, elapsed float64)
	// warmupMs 每次擷取開始後要歸零的毫秒數（測試可以關掉）。
	warmupMs int
	// armLinger 放開錄音鍵後的寬限（測試可以縮短）。
	armLinger time.Duration

	mu        sync.Mutex
	cfg       Config
	pending   *Config // 開著麥時改的設定，送完 end 才套用
	pump      *Pump
	key       []byte
	sealer    *Sealer
	want      bool // core 允許佔用麥克風
	micOn     bool // Voxa 要的麥克風開著（MicOn 到 MicOff 之間）；擷取被中斷時用來決定回來後要不要接著開
	resumeMic bool // 開著麥時擷取被中斷（SetCapture(false)）：擷取回來要開新的一句
	src       io.ReadCloser
	conn      net.Conn
	wake      chan struct{}
	peak      float64
	lastLevel time.Time
	retry     *time.Timer // 擷取開不起來時等著重試的計時器，最多一個
	retryGen  int         // 計時器的世代：過期的計時器回呼（取消、換新之後才拿到鎖）不能動到新的
	keyDown   bool        // 錄音鍵按著（core 只在真的送給 Voxa 的右鍵呼叫 KeyDown／KeyUp）
	arm       *time.Timer // 放開錄音鍵後的寬限計時器；不是 nil 表示還在寬限內
	armGen    int         // 寬限計時器的世代，同 retryGen
}

func New(capture audio.CaptureFunc, cfg Config, logf func(string, ...any)) *Streamer {
	if logf == nil {
		logf = func(string, ...any) {}
	}
	return &Streamer{capture: capture, logf: logf, cfg: cfg, pump: NewPump(cfg.Rate), warmupMs: warmupMs, armLinger: armLinger,
		wake: make(chan struct{}, 1)}
}

// SetSession 換上新會話的金鑰；nil 表示會話結束：關掉連線、停止送聲音和擷取。
func (s *Streamer) SetSession(key []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closeConnLocked()
	s.pump.Stop()
	s.micOn, s.resumeMic = false, false
	s.keyDown = false // 換會話：錄音鍵不算按著，寬限也取消
	s.stopArmLocked()
	s.key, s.sealer = nil, nil
	if key != nil {
		sl, err := NewSealer(key)
		if err != nil {
			s.logf("stream: 金鑰不能用：%v", err)
		} else {
			s.key, s.sealer = bytes.Clone(key), sl
		}
	}
	s.applyPendingLocked()
	s.syncCaptureLocked()
}

// SetCapture：能不能佔用麥克風（外接模式、會話有效、Wi-Fi 有 IP，由 core 判斷）。
// 關掉時開著的那一句在目前錄到的地方結束（句子和游標留著，重連才送得出 end）；
// 若關掉時麥還開著，擷取回來就接著開新的一句，不然 core 還以為麥開著、後面的聽寫全丟了。
func (s *Streamer) SetCapture(on bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.want == on {
		return
	}
	s.want = on
	if !on {
		s.pump.Interrupt() // 不是 Stop：留著句子，重連才送得出 end（只有換會話才 Stop）
		s.resumeMic = s.micOn
		s.kick()
		s.applyPendingLocked() // 沒在送了，等著的設定可以套用
	} else if s.resumeMic {
		s.resumeMic = false
		if s.micOn && s.key != nil {
			s.pump.MicOn(0, false) // 從目前錄到的地方開新的一句（開頭不早於上一句的結尾）
			s.peak, s.lastLevel = 0, time.Now()
			defer s.kick()
		}
	}
	s.syncCaptureLocked()
}

// SetConfig 換聲音設定；正在送聲音時等這次的 end 送完才換（設計 §7.1）。
func (s *Streamer) SetConfig(c Config) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pending = &c
	if !s.pump.Active() {
		s.applyPendingLocked()
	}
}

func (s *Streamer) applyPendingLocked() {
	if s.pending == nil {
		return
	}
	c := *s.pending
	s.pending = nil
	if c == s.cfg {
		return
	}
	s.cfg = c
	if s.pump.Rate() != c.Rate {
		s.pump.SetRate(c.Rate)
	}
	if s.src != nil { // 用新的設定重開擷取（還需要麥克風的話）
		s.stopCaptureLocked()
	}
	s.syncCaptureLocked()
}

// KeyDown：錄音鍵按下（只算真的送給 Voxa 的那一下）。該擷取就立刻開 arecord，不等 Voxa 的 mic on。
// core 先呼叫 KeyDown 再 MarkKey，按鍵的取樣編號才會落在這次擷取裡。
func (s *Streamer) KeyDown() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.keyDown = true
	s.stopArmLocked()
	s.syncCaptureLocked()
}

// KeyUp：錄音鍵放開，arecord 再開著 armLinger；寬限到了、又沒有麥或沒錄完的句子就關。
// 沒按著時（例如換過會話）什麼都不做。
func (s *Streamer) KeyUp() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.keyDown {
		return
	}
	s.keyDown = false
	s.stopArmLocked()
	s.armGen++
	gen := s.armGen
	s.arm = time.AfterFunc(s.armLinger, func() { logx.Go("stream.arm", func() { s.armExpired(gen) }) })
}

func (s *Streamer) stopArmLocked() {
	if s.arm != nil {
		s.arm.Stop()
		s.arm = nil
		s.armGen++
	}
}

func (s *Streamer) armExpired(gen int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if gen != s.armGen || s.arm == nil {
		return // 這個計時器已經被取消或換掉了
	}
	s.arm = nil
	s.syncCaptureLocked()
}

func (s *Streamer) MarkKey(seq uint32) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pump.MarkKey(seq)
}

func (s *Streamer) MicOn(seq uint32, hasSeq bool) {
	s.micOnLocked(seq, hasSeq)
	s.kick()
}

func (s *Streamer) micOnLocked(seq uint32, hasSeq bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.micOn, s.resumeMic = true, false
	s.syncCaptureLocked() // 沒按鍵、Voxa 自己開麥：先開擷取（起點不會早於這次擷取開始的編號）
	s.pump.MicOn(seq, hasSeq)
	s.peak, s.lastLevel = 0, time.Now()
}

func (s *Streamer) MicOff(tailMs int) {
	s.micOffLocked(tailMs)
	s.kick()
}

func (s *Streamer) micOffLocked(tailMs int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.micOn, s.resumeMic = false, false
	s.pump.MicOff(tailMs)
	s.syncCaptureLocked() // tail 0、沒按鍵：句子已經錄完，可以關；有 tail 就等 captured() 錄到 end
}

func (s *Streamer) kick() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

// needMicLocked：需要麥克風的聲音——錄音鍵按著、放開後的寬限內、麥開著，
// 或還有一句沒錄完（最後一句還開著，或關麥後句尾還沒錄到 end）。
func (s *Streamer) needMicLocked() bool {
	return s.keyDown || s.arm != nil || s.micOn || s.pump.Recording()
}

// syncCaptureLocked：該擷取就開 arecord，不該就關。開不起來 1 秒後重試。
// 該擷取 = core 允許（want）、會話有效、而且需要麥克風。
func (s *Streamer) syncCaptureLocked() {
	run := s.want && s.key != nil && s.needMicLocked()
	switch {
	case run && s.src == nil:
		if s.retry != nil { // 已經在等重試了
			return
		}
		src, err := s.capture(s.cfg.Rate, StreamChannels)
		if err != nil {
			s.logf("stream: 開始擷取失敗：%v，1 秒後重試", err)
			s.scheduleRetryLocked()
			return
		}
		s.src = src
		s.pump.MarkCaptureStart()
		cfg, warm := s.cfg, s.warmupMs // 在鎖裡複製：迴圈不能不拿鎖讀 s 的欄位
		logx.Go("stream.capture", func() { s.captureLoop(src, cfg, warm) })
	case !run && s.src != nil:
		s.stopCaptureLocked()
	}
	if !run && s.retry != nil {
		s.retry.Stop()
		s.retry = nil
		s.retryGen++
	}
}

// stopCaptureLocked 關掉 arecord。停著的時候編號不動，下一次擷取從這裡開始：
// 先記下來，停著時收到的 MicOn 也不會從環裡上一次的舊聲音開始。
func (s *Streamer) stopCaptureLocked() {
	s.src.Close()
	s.src = nil
	s.pump.MarkCaptureStart()
}

// scheduleRetryLocked 1 秒後重試擷取；同時最多一個計時器。
func (s *Streamer) scheduleRetryLocked() {
	if s.retry == nil {
		s.retryGen++
		gen := s.retryGen
		s.retry = time.AfterFunc(time.Second, func() { logx.Go("stream.retry", func() { s.retryCapture(gen) }) })
	}
}

func (s *Streamer) retryCapture(gen int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if gen != s.retryGen || s.retry == nil {
		return // 這個計時器已經被取消或換掉了
	}
	s.retry = nil
	s.syncCaptureLocked()
}

func (s *Streamer) captureLoop(src io.ReadCloser, cfg Config, warm int) {
	ch := cfg.Channel
	if ch < 0 || ch >= StreamChannels {
		s.logf("stream: micChannel %d 超出推流的 %d 個聲道，改用第 0 聲道", ch, StreamChannels)
		ch = 0
	}
	cond := NewConditioner(ch, StreamChannels, cfg.Gain, cfg.HighpassHz, cfg.Rate)
	frame := StreamChannels * 4
	buf := make([]byte, frame*cfg.Rate*frameMs/1000)
	var rest []byte
	var pcm []int32
	seen := 0 // 這次擷取已經收了幾個取樣
	for {
		n, err := src.Read(buf)
		if n > 0 {
			data := append(rest, buf[:n]...)
			full := len(data) / frame * frame
			pcm = cond.Convert(data[:full], pcm[:0])
			rest = append([]byte(nil), data[full:]...)
			// arecord 剛啟動那一下會有滿刻度的瞬變：前 warmupMs 的取樣換成 0（編號照算）
			if skip := cfg.Rate * warm / 1000; seen < skip {
				z := min(skip-seen, len(pcm))
				clear(pcm[:z])
			}
			seen += len(pcm)
			mine, level := s.captured(src, pcm)
			if !mine {
				return
			}
			if s.activeNow() {
				s.kick()
			}
			if level != nil {
				level()
			}
		}
		if err != nil {
			mine := s.captureFailed(src)
			if mine {
				src.Close()
				s.logf("stream: 擷取中斷：%v，1 秒後重試", err)
			}
			return
		}
	}
}

// captured 把這批取樣放進緩衝；src 已經不是現在的擷取就回傳 false。
func (s *Streamer) captured(src io.ReadCloser, pcm []int32) (mine bool, level func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.src != src {
		return false, nil
	}
	s.pump.Captured(pcm)
	level = s.levelLocked(pcm)
	s.syncCaptureLocked() // 句尾錄完了、又沒按鍵也沒開麥：關掉 arecord（迴圈下一次讀會失敗，src 已不是現在的，安靜結束）
	return true, level
}

// captureFailed：擷取讀不下去了；src 還是現在的擷取就排重試，回傳 true。
func (s *Streamer) captureFailed(src io.ReadCloser) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.src != src {
		return false
	}
	s.src = nil
	s.pump.MarkCaptureStart()
	s.scheduleRetryLocked()
	return true
}

// activeNow：有在送聲音才需要叫醒寫入迴圈；沒開麥時每 5ms 一批取樣不必吵醒它。
func (s *Streamer) activeNow() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.pump.Active()
}

// levelLocked 累積峰值；該更新音量條時回傳要在鎖外呼叫的函式。
func (s *Streamer) levelLocked(pcm []int32) func() {
	if !s.pump.Active() || s.OnLevel == nil {
		return nil
	}
	s.peak = max(s.peak, Peak(pcm))
	now := time.Now()
	if now.Sub(s.lastLevel) < levelEvery {
		return nil
	}
	peak, el, cb := s.peak, s.pump.Elapsed(), s.OnLevel
	s.peak, s.lastLevel = 0, now
	return func() { cb(peak, el) }
}

// Serve 接受 Voxa 的 TCP 連線直到 ctx 結束。一次只有一條驗證過的連線，新的取代舊的（設計 §8.1）。
func (s *Streamer) Serve(ctx context.Context, ln net.Listener) {
	logx.Go("stream.serve.ctx", func() {
		<-ctx.Done()
		ln.Close()
		s.mu.Lock()
		defer s.mu.Unlock()
		s.closeConnLocked()
	})
	for {
		c, err := ln.Accept()
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			s.logf("stream: accept：%v", err)
			time.Sleep(100 * time.Millisecond)
			continue
		}
		logx.Go("stream.conn", func() { s.serveConn(ctx, c) })
	}
}

func (s *Streamer) serveConn(ctx context.Context, c net.Conn) {
	resume, key, ok := s.handshake(ctx, c)
	if !ok {
		c.Close()
		return
	}
	if tc, ok := c.(*net.TCPConn); ok {
		tc.SetNoDelay(true)
	}
	if !s.attach(ctx, c, key, resume) {
		c.Close()
		return
	}
	s.logf("stream: %s 已連上（resumeFrom %d）", c.RemoteAddr(), resume)
	s.kick()
	s.writeLoop(c)
}

// attach 把驗證過的連線換成現在的連線；握手途中結束了、或換了會話就回傳 false。
func (s *Streamer) attach(ctx context.Context, c net.Conn, key []byte, resume uint64) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if ctx.Err() != nil || s.key == nil || !bytes.Equal(s.key, key) {
		return false
	}
	s.closeConnLocked()
	s.conn = c
	s.pump.Reconnected(resume)
	return true
}

// handshake：E1 送 16 位元組隨機數，Voxa 回 HMAC 和 resumeFrom，對了回 0x01（設計 §8.1）。
func (s *Streamer) handshake(ctx context.Context, c net.Conn) (resume uint64, key []byte, ok bool) {
	key = s.currentKey()
	if key == nil {
		return 0, nil, false
	}
	c.SetDeadline(time.Now().Add(handshakeTimeout))
	defer c.SetDeadline(time.Time{})
	nonce := make([]byte, ChallengeSize)
	if _, err := rand.Read(nonce); err != nil {
		return 0, nil, false
	}
	if _, err := c.Write(nonce); err != nil {
		return 0, nil, false
	}
	resp := make([]byte, AuthSize)
	if _, err := io.ReadFull(c, resp); err != nil {
		return 0, nil, false
	}
	if !VerifyAuth(key, nonce, resp[:32]) {
		s.logf("stream: %s 驗證失敗", c.RemoteAddr())
		return 0, nil, false
	}
	if ctx.Err() != nil || !bytes.Equal(s.currentKey(), key) { // 驗證途中結束了、或換了會話：不回 0x01
		return 0, nil, false
	}
	if _, err := c.Write([]byte{1}); err != nil {
		return 0, nil, false
	}
	return binary.LittleEndian.Uint64(resp[32:]), key, true
}

func (s *Streamer) currentKey() []byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.key
}

func (s *Streamer) closeConnLocked() {
	if s.conn != nil {
		s.conn.Close()
		s.conn = nil
	}
}

// writeLoop：有新的取樣、開關麥或滿 1 秒就看一次要送什麼；寫入失敗就關掉連線，等 Voxa 帶 resumeFrom 重連。
func (s *Streamer) writeLoop(c net.Conn) {
	tick := time.NewTicker(pingEvery)
	defer tick.Stop()
	last := time.Now()
	for {
		out, ok := s.nextOut(c, last)
		if !ok {
			c.Close()
			return
		}
		if len(out) > 0 {
			c.SetWriteDeadline(time.Now().Add(writeTimeout))
			if _, err := c.Write(out); err != nil {
				s.logf("stream: 寫入失敗：%v", err)
				s.dropConn(c)
				return
			}
			last = time.Now()
		}
		select {
		case <-s.wake:
		case <-tick.C:
		}
	}
}

// nextOut 取出這一輪要寫的已加密封包；c 已經不是現在的連線就回傳 false。
func (s *Streamer) nextOut(c net.Conn, last time.Time) (out []byte, ok bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.conn != c {
		return nil, false
	}
	sent := 0 // 這一輪的 audio 包數
	for _, f := range s.pump.Next(maxFramesPerLoop) {
		out = append(out, s.sealer.Seal(f.Type, f.Index, f.Payload)...)
		if f.Type == TypeAudio {
			sent++
		}
	}
	if sent == maxFramesPerLoop {
		s.kick() // 還有積著的：馬上再來一輪。擷取停了就沒有新取樣來叫醒寫入迴圈，不能等每秒一次的 ping
	}
	if len(out) == 0 && time.Since(last) >= pingEvery {
		out = s.sealer.Seal(TypePing, s.pump.NextIndex(), nil)
	}
	if !s.pump.Active() {
		s.applyPendingLocked()
	}
	return out, true
}

// dropConn 寫入失敗：c 還是現在的連線才關。
func (s *Streamer) dropConn(c net.Conn) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.conn == c {
		s.closeConnLocked()
	}
}
