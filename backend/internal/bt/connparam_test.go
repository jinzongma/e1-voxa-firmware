package bt

import (
	"bytes"
	"encoding/binary"
	"testing"
	"time"
)

// E1 上實際送出、Mac 回覆接受（result 0）的那一包：handle 16、7.5ms、latency 0、逾時 2 秒。
func TestConnParamReqBytes(t *testing.T) {
	want := []byte{0x02, 0x10, 0x00, 0x10, 0x00, 0x0c, 0x00, 0x05, 0x00, 0x12, 0x77, 0x08, 0x00,
		0x06, 0x00, 0x06, 0x00, 0x00, 0x00, 0xc8, 0x00}
	if got := connParamReq(16, 0x77, lowLatency); !bytes.Equal(got, want) {
		t.Fatalf("\n得到 % x\n應為 % x", got, want)
	}
	if got, want := padPacket(16), []byte{0x02, 0x10, 0x00, 0x05, 0x00, 0x01, 0x00, 0x40, 0x00, 0x00}; !bytes.Equal(got, want) {
		t.Fatalf("補償封包 % x，應為 % x", got, want)
	}
	if !bytes.Equal(resetLEBuffers, []byte{0x01, 0x02, 0x20, 0x00}) {
		t.Fatalf("LE Read Buffer Size 指令是 % x", resetLEBuffers)
	}
}

func TestParseHCI(t *testing.T) {
	cases := []struct {
		name string
		pkt  []byte
		want hciEvent
		ok   bool
	}{
		{"連線完成（周邊）", connComplete(16, true, 24, 0), hciEvent{kind: evConnected, handle: 16, slave: true, interval: 24}, true},
		{"參數更新完成", connUpdate(16, 6, 44), hciEvent{kind: evUpdated, handle: 16, interval: 6, latency: 44}, true},
		{"更新失敗不算", []byte{0x04, 0x3e, 0x0a, 0x03, 0x3b, 0x10, 0x00, 0x06, 0x00, 0x2c, 0x00, 0xc8, 0x00}, hciEvent{}, false},
		{"斷線", disconnected(16), hciEvent{kind: evDisconnected, handle: 16}, true},
		{"晶片完成回報", nocp(16, 3), hciEvent{kind: evCompleted, handle: 16, count: 3}, true},
		{"Mac 回覆接受", []byte{0x02, 0x10, 0x20, 0x0a, 0x00, 0x06, 0x00, 0x05, 0x00, 0x13, 0x02, 0x02, 0x00, 0x00, 0x00},
			hciEvent{kind: evParamRsp, handle: 16, accepted: true, acl: true}, true},
		{"Mac 回覆拒絕", []byte{0x02, 0x10, 0x20, 0x0a, 0x00, 0x06, 0x00, 0x05, 0x00, 0x13, 0x02, 0x02, 0x00, 0x01, 0x00},
			hciEvent{kind: evParamRsp, handle: 16, accepted: false, acl: true}, true},
		{"其他 ACL 資料", aclData(16), hciEvent{kind: evACL, handle: 16, acl: true}, true},
		{"太短", []byte{0x04, 0x3e}, hciEvent{}, false},
	}
	for _, c := range cases {
		got, ok := parseHCI(c.pkt)
		if ok != c.ok || (ok && got != c.want) {
			t.Errorf("%s：%+v %v，應為 %+v %v", c.name, got, ok, c.want, c.ok)
		}
	}
}

// 依序取出要送的原始封包：每取一包就當成已送出（晶片裡多一包），直到沒有可送的。
func drain(f *paramFixer, now time.Time) [][]byte {
	var out [][]byte
	for {
		h, p, ok := f.next(now)
		if !ok {
			return out
		}
		f.sent(h, now)
		out = append(out, p)
	}
}

func TestParamFixerFirstRequestWithPadding(t *testing.T) {
	f := newParamFixer()
	t0 := time.Unix(1000, 0)
	f.observe(connComplete(16, true, 24, 0), true, t0)
	f.observe(connUpdate(16, 6, 44), true, t0)
	if p := drain(f, t0.Add(fixDelay-time.Millisecond)); len(p) != 0 {
		t.Fatal("要等 Mac 自己的調整做完才請求")
	}
	t1 := t0.Add(fixDelay)
	p := drain(f, t1)
	if len(p) != 1 || p[0][9] != 0x12 {
		t.Fatalf("第一包應該是參數請求，得到 %d 包", len(p))
	}
	// 每包都等晶片回報完成才送下一包，補到這條連線總共 minRaw 包
	pads := 0
	for i := 0; i < 20; i++ {
		f.observe(nocp(16, 1), true, t1)
		n := drain(f, t1)
		if len(n) > 1 {
			t.Fatal("晶片裡還有封包時不能再送")
		}
		for _, q := range n {
			if binary.LittleEndian.Uint16(q[7:]) != 0x40 {
				t.Fatalf("補償封包應該送到 CID 0x0040：% x", q)
			}
			pads++
		}
	}
	if pads != minRaw-1 {
		t.Fatalf("補償了 %d 包，應為 %d", pads, minRaw-1)
	}
	// Mac 改回 latency 44：再請求一次，但不用再補償
	f.observe(connUpdate(16, 6, 44), true, t1)
	t2 := t1.Add(fixDelay)
	if p := drain(f, t2); len(p) != 1 || p[0][9] != 0x12 {
		t.Fatalf("第二次只送請求，得到 %d 包", len(p))
	}
	f.observe(nocp(16, 1), true, t2)
	if p := drain(f, t2); len(p) != 0 {
		t.Fatalf("第二次不該再補償，卻送了 %d 包", len(p))
	}
}

func TestParamFixerWaitsForKernelPackets(t *testing.T) {
	f := newParamFixer()
	t0 := time.Unix(1000, 0)
	f.observe(connComplete(16, true, 24, 0), true, t0)
	f.observe(connUpdate(16, 6, 44), true, t0)
	f.observe(aclData(16), false, t0) // 核心送出一包，晶片還沒回報
	f.observe(aclData(16), true, t0)  // 收到的資料不算
	t1 := t0.Add(fixDelay)
	if p := drain(f, t1); len(p) != 0 {
		t.Fatal("核心的封包還在晶片裡，不能送")
	}
	f.observe(nocp(16, 1), true, t1)
	if p := drain(f, t1); len(p) != 1 {
		t.Fatal("核心的封包送完了就該送請求")
	}
	// 漏看了完成回報也不會永遠卡住：2 秒沒有任何動靜就當作晶片清空了
	f.observe(aclData(16), false, t1)
	f.observe(nocp(16, 1), true, t1) // 請求那包的回報
	if p := drain(f, t1.Add(time.Second)); len(p) != 0 {
		t.Fatal("還在等核心那包")
	}
	if p := drain(f, t1.Add(staleAfter)); len(p) != 1 {
		t.Fatal("2 秒沒動靜應該繼續送")
	}
}

func TestParamFixerLimitsAndDisconnects(t *testing.T) {
	f := newParamFixer()
	t0 := time.Unix(1000, 0)
	f.observe(connComplete(16, true, 24, 0), true, t0)
	reqs := 0
	for i := 0; i < 10; i++ {
		f.observe(connUpdate(16, 6, 44), true, t0)
		for _, p := range drain(f, t0.Add(fixDelay)) {
			if p[9] == 0x12 {
				reqs++
			}
		}
		for k := 0; k < minRaw; k++ {
			f.observe(nocp(16, 1), true, t0)
			drain(f, t0.Add(fixDelay))
		}
	}
	if reqs != maxFixes {
		t.Fatalf("同一條連線請求了 %d 次，上限應為 %d", reqs, maxFixes)
	}
	if !f.observe(disconnected(16), true, t0) {
		t.Fatal("用過原始封包的連線斷線後要重設核心的 LE 緩衝計數")
	}

	f.observe(connComplete(17, true, 24, 0), true, t0)
	if f.observe(disconnected(17), true, t0) {
		t.Fatal("沒送過原始封包就不用重設")
	}

	f.observe(connUpdate(18, 6, 44), true, t0) // e1d 中途重啟：沒看到連線完成
	if !f.observe(disconnected(18), true, t0) {
		t.Fatal("不知道之前送過什麼的連線，斷線後也要重設")
	}

	f.observe(connComplete(19, true, 24, 0), true, t0)
	f.observe(connUpdate(19, 6, 44), true, t0)
	f.observe(disconnected(19), true, t0)
	if p := drain(f, t0.Add(time.Minute)); len(p) != 0 {
		t.Fatal("已經斷線就不要再送")
	}

	f.observe(connComplete(20, false, 24, 44), true, t0)
	if p := drain(f, t0.Add(time.Minute)); len(p) != 0 {
		t.Fatal("E1 當中央端的連線不歸我們管")
	}
}

func connComplete(h uint16, slave bool, interval, latency uint16) []byte {
	role := byte(0)
	if slave {
		role = 1
	}
	b := []byte{0x04, 0x3e, 0x13, 0x01, 0x00, byte(h), byte(h >> 8), role, 0x00, 0xd0, 0xf5, 0x5b, 0x5f, 0x3e, 0x60}
	b = binary.LittleEndian.AppendUint16(b, interval)
	b = binary.LittleEndian.AppendUint16(b, latency)
	return append(b, 0x48, 0x00, 0x01)
}

func connUpdate(h, interval, latency uint16) []byte {
	b := []byte{0x04, 0x3e, 0x0a, 0x03, 0x00, byte(h), byte(h >> 8)}
	b = binary.LittleEndian.AppendUint16(b, interval)
	b = binary.LittleEndian.AppendUint16(b, latency)
	return append(b, 0xc8, 0x00)
}

func disconnected(h uint16) []byte {
	return []byte{0x04, 0x05, 0x04, 0x00, byte(h), byte(h >> 8), 0x13}
}

func nocp(h, n uint16) []byte {
	return []byte{0x04, 0x13, 0x05, 0x01, byte(h), byte(h >> 8), byte(n), byte(n >> 8)}
}

func aclData(h uint16) []byte {
	return []byte{0x02, byte(h), byte(h>>8) | 0x20, 0x07, 0x00, 0x03, 0x00, 0x04, 0x00, 0x0a, 0x2a, 0x00}
}
