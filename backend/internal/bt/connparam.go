package bt

import (
	"context"
	"encoding/binary"
	"sort"
	"time"
)

// 為什麼要管連線參數（E1 上實測，詳見驗收紀錄）：
//
// macOS 把 BLE 滑鼠設成 7.5ms、peripheral latency 44（其他 HID 是 15ms、latency 22），讓周邊閒著時
// 可以連續跳過幾十個連線事件。E1 的 Realtek 晶片有資料要送也照樣跳過，每 337ms 才收發一輪、每輪 3 包，
// 觸控報告積壓到延遲超過 1 秒。Mac 接受周邊請求 7.5ms／latency 0，而且之後不會再改回去。
//
// 但請求送不出去：晶片拒絕周邊下 HCI LE Connection Update（Command Disallowed）；這版 4.4 核心
// 也拿掉了「周邊連線時自動請求參數」那段程式（反組譯 l2cap_connect_cfm 確認）。只能從原始 HCI socket
// 自己送 L2CAP 請求，而核心不知道這些封包：
//   - 晶片回報送完時，核心把這條連線的「傳送中」計數（無號整數）減成負的，排程器只挑計數小於最大值的連線，
//     負 1 就是最大值，這條連線從此送不出任何資料。所以第一次請求後再補送 8 包 Mac 會丟掉的封包
//     （送到沒人用的 CID 0x0040），讓累計達到 minRaw 包：計數負得比緩衝格數多，排程器就照常運作。
//   - 斷線時核心把這個計數加回 LE 緩衝計數，緩衝計數就錯了。所以斷線後送 HCI「LE Read Buffer Size」：
//     核心處理它的回覆時會把緩衝計數重設成晶片的格數。
//   - 核心也不知道晶片裡多了我們的封包，所以每包都等這條連線沒有任何封包在晶片裡才送，不讓晶片緩衝超量。

type connParams struct{ min, max, latency, timeout uint16 } // 間隔以 1.25ms 為單位，逾時以 10ms 為單位

var lowLatency = connParams{min: 6, max: 6, latency: 0, timeout: 200} // 7.5ms、latency 0、逾時 2 秒

// resetLEBuffers 是 HCI 指令 LE Read Buffer Size（開頭的 0x01 是封包類型）。
var resetLEBuffers = []byte{0x01, 0x02, 0x20, 0x00}

const (
	fixDelay   = time.Second     // 等 Mac 自己的參數調整做完再請求，避免兩個更新程序撞在一起
	maxFixes   = 5               // 同一條連線最多請求幾次，Mac 一直改回去就放棄，免得無止境拉鋸
	minRaw     = 9               // 晶片的 LE 緩衝有 8 格（LE Read Buffer Size 實測），原始封包至少要比它多 1 包
	staleAfter = 2 * time.Second // 這麼久沒有封包動靜，就當作漏看了完成回報、晶片已經清空
)

// connParamReq 組一個原始 HCI ACL 封包，內容是 L2CAP 信令頻道（CID 5）的連線參數更新請求。
func connParamReq(handle uint16, ident byte, p connParams) []byte {
	b := aclHeader(handle, 12, 5)
	b = append(b, 0x12, ident)
	b = binary.LittleEndian.AppendUint16(b, 8)
	for _, v := range []uint16{p.min, p.max, p.latency, p.timeout} {
		b = binary.LittleEndian.AppendUint16(b, v)
	}
	return b
}

// padPacket 是補償用的封包：1 位元組送到沒有配置的動態 CID 0x0040，對方依規格直接丟掉。
func padPacket(handle uint16) []byte { return append(aclHeader(handle, 1, 0x40), 0) }

func aclHeader(handle, l2len, cid uint16) []byte {
	b := []byte{0x02}
	b = binary.LittleEndian.AppendUint16(b, handle&0x0fff) // PB=00：LE 的第一個片段
	b = binary.LittleEndian.AppendUint16(b, l2len+4)
	b = binary.LittleEndian.AppendUint16(b, l2len)
	return binary.LittleEndian.AppendUint16(b, cid)
}

type evKind int

const (
	evConnected evKind = iota + 1
	evUpdated
	evDisconnected
	evCompleted // Number of Completed Packets（只取第一個 handle；paramFixer 自己逐一處理）
	evParamRsp
	evACL
)

type hciEvent struct {
	kind              evKind
	handle            uint16
	slave             bool // evConnected
	interval, latency uint16
	count             uint16 // evCompleted
	accepted          bool   // evParamRsp
	acl               bool   // 是 ACL 資料（evParamRsp、evACL）
}

func parseHCI(b []byte) (hciEvent, bool) {
	le16 := func(i int) uint16 { return binary.LittleEndian.Uint16(b[i:]) }
	switch {
	case len(b) >= 21 && b[0] == 0x04 && b[1] == 0x3e && b[3] == 0x01 && b[4] == 0: // LE Connection Complete
		return hciEvent{kind: evConnected, handle: le16(5) & 0x0fff, slave: b[7] == 1, interval: le16(15), latency: le16(17)}, true
	case len(b) >= 13 && b[0] == 0x04 && b[1] == 0x3e && b[3] == 0x03 && b[4] == 0: // LE Connection Update Complete
		return hciEvent{kind: evUpdated, handle: le16(5) & 0x0fff, interval: le16(7), latency: le16(9)}, true
	case len(b) >= 7 && b[0] == 0x04 && b[1] == 0x05 && b[3] == 0: // Disconnection Complete
		return hciEvent{kind: evDisconnected, handle: le16(4) & 0x0fff}, true
	case len(b) >= 8 && b[0] == 0x04 && b[1] == 0x13 && b[3] >= 1: // Number of Completed Packets
		return hciEvent{kind: evCompleted, handle: le16(4) & 0x0fff, count: le16(6)}, true
	case len(b) >= 15 && b[0] == 0x02 && le16(7) == 5 && b[9] == 0x13: // L2CAP 連線參數更新回覆
		return hciEvent{kind: evParamRsp, handle: le16(1) & 0x0fff, accepted: le16(13) == 0, acl: true}, true
	case len(b) >= 5 && b[0] == 0x02:
		return hciEvent{kind: evACL, handle: le16(1) & 0x0fff, acl: true}, true
	}
	return hciEvent{}, false
}

type connTrack struct {
	slave    bool
	known    bool // 看過連線完成，所以知道這條連線送過幾包原始封包
	inflight int  // 在晶片裡還沒回報完成的封包（核心的加上我們的）
	raw      int  // 這條連線送過的原始封包
	fixes    int
	at       time.Time // 排定送請求的時間；零值表示沒有
	queue    [][]byte
	last     time.Time // 最後一次封包動靜
}

// paramFixer 決定什麼時候送什麼原始封包（純邏輯，方便測試）。
type paramFixer struct {
	conns map[uint16]*connTrack
	ident byte
}

func newParamFixer() *paramFixer { return &paramFixer{conns: map[uint16]*connTrack{}, ident: 0xc8} }

// track 取得連線的紀錄；沒看過連線完成（e1d 中途重啟）就當成 E1 是周邊、送過幾包不明。
func (f *paramFixer) track(h uint16) *connTrack {
	c := f.conns[h]
	if c == nil {
		c = &connTrack{slave: true}
		f.conns[h] = c
	}
	return c
}

// observe 看一個從原始 socket 讀到的封包；回傳 true 表示該送 resetLEBuffers 重設核心的緩衝計數。
func (f *paramFixer) observe(pkt []byte, incoming bool, now time.Time) bool {
	ev, ok := parseHCI(pkt)
	if !ok {
		return false
	}
	switch ev.kind {
	case evConnected:
		f.conns[ev.handle] = &connTrack{slave: ev.slave, known: true, last: now}
		f.schedule(ev, now)
	case evUpdated:
		f.track(ev.handle)
		f.schedule(ev, now)
	case evDisconnected:
		c := f.conns[ev.handle]
		delete(f.conns, ev.handle)
		return (c == nil || !c.known || c.raw > 0) && len(f.conns) == 0
	case evCompleted:
		for i := 0; i < int(pkt[3]) && 8+4*i <= len(pkt); i++ {
			h := binary.LittleEndian.Uint16(pkt[4+4*i:]) & 0x0fff
			n := int(binary.LittleEndian.Uint16(pkt[6+4*i:]))
			if c := f.conns[h]; c != nil {
				c.inflight = max(0, c.inflight-n)
				c.last = now
			}
		}
	case evParamRsp, evACL:
		if !incoming { // 核心送出的（我們自己送的原始封包不會回到自己的 socket）
			c := f.track(ev.handle)
			c.inflight++
			c.last = now
		}
	}
	return false
}

func (f *paramFixer) schedule(ev hciEvent, now time.Time) {
	c := f.conns[ev.handle]
	if !c.slave || ev.latency == 0 || c.fixes >= maxFixes {
		c.at = time.Time{}
		return
	}
	c.at = now.Add(fixDelay)
}

// next 回傳現在可以送的下一個原始封包；送出後呼叫 sent。
func (f *paramFixer) next(now time.Time) (uint16, []byte, bool) {
	hs := make([]int, 0, len(f.conns))
	for h := range f.conns {
		hs = append(hs, int(h))
	}
	sort.Ints(hs)
	for _, hi := range hs {
		h := uint16(hi)
		c := f.conns[h]
		if !c.at.IsZero() && !now.Before(c.at) {
			c.at = time.Time{}
			c.fixes++
			if f.ident++; f.ident == 0 {
				f.ident = 0xc9 // 核心自己用 1–128，避開
			}
			c.queue = append(c.queue, connParamReq(h, f.ident, lowLatency))
			for i := c.raw + 1; i < minRaw; i++ {
				c.queue = append(c.queue, padPacket(h))
			}
		}
		if c.inflight > 0 && now.Sub(c.last) >= staleAfter {
			c.inflight = 0
		}
		if len(c.queue) > 0 && c.inflight == 0 {
			p := c.queue[0]
			c.queue = c.queue[1:]
			return h, p, true
		}
	}
	return 0, nil, false
}

func (f *paramFixer) sent(h uint16, now time.Time) {
	if c := f.conns[h]; c != nil {
		c.inflight++
		c.raw++
		c.last = now
	}
}

// keepLowLatency 一直跑到 ctx 結束：監看 hci0，Mac 給了 latency > 0 就請它改成 0（做法見檔案開頭）。
func (s *Service) keepLowLatency(ctx context.Context) {
	for ctx.Err() == nil {
		if err := s.keepLowLatencyOnce(ctx); err != nil && ctx.Err() == nil {
			s.logf("連線參數：%v", err)
		}
		select {
		case <-ctx.Done():
		case <-time.After(retryDelay):
		}
	}
}

func (s *Service) keepLowLatencyOnce(ctx context.Context) error {
	sock, err := openHCI(0)
	if err != nil {
		return err
	}
	defer sock.close()
	f := newParamFixer()
	buf := make([]byte, 1100)
	for ctx.Err() == nil {
		n, incoming, err := sock.read(buf)
		if err != nil {
			return err
		}
		now := time.Now()
		if n > 0 {
			s.logParams(buf[:n])
			if f.observe(buf[:n], incoming, now) {
				if err := sock.write(resetLEBuffers); err != nil {
					return err
				}
				s.logf("連線參數：重設核心的 LE 緩衝計數")
			}
		}
		for {
			h, p, ok := f.next(now)
			if !ok {
				break
			}
			if err := sock.write(p); err != nil {
				return err
			}
			f.sent(h, now)
			if len(p) == len(connParamReq(0, 0, lowLatency)) {
				s.logf("連線參數：請求 7.50ms latency 0")
			}
		}
	}
	return nil
}

func (s *Service) logParams(pkt []byte) {
	ev, ok := parseHCI(pkt)
	switch {
	case !ok:
	case ev.kind == evParamRsp:
		s.logf("連線參數：Mac %s請求", map[bool]string{true: "接受", false: "拒絕"}[ev.accepted])
	case ev.kind == evConnected || ev.kind == evUpdated:
		if ev.latency > 0 {
			s.logf("連線參數：間隔 %.2fms latency %d", float64(ev.interval)*1.25, ev.latency)
		} else {
			s.logf("連線參數：間隔 %.2fms latency 0", float64(ev.interval)*1.25)
		}
	}
}
