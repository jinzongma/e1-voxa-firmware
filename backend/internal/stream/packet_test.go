package stream

import (
	"bytes"
	"encoding/hex"
	"errors"
	"testing"
)

func testKey() []byte {
	k := make([]byte, 32)
	for i := range k {
		k[i] = byte(i)
	}
	return k
}

// 金鑰 00..1f、counter 1、index 480、內容是 TestS24RoundTripAndGolden 那 4 個取樣。
// Voxa 計畫的 Swift 測試用同一組值解密，證明兩邊的檔頭、nonce、附加資料一致。
const goldenPacket = "02001c000100000000000000e001000000000000" + "83d8ef0c7a545822eee6628ccca5edd80ba66590b120f6cbdd5f38ee"

func TestSealGolden(t *testing.T) {
	s, err := NewSealer(testKey())
	if err != nil {
		t.Fatal(err)
	}
	pl, _ := hex.DecodeString("010000ffffffffff7f000080")
	if got := hex.EncodeToString(s.Seal(TypeAudio, 480, pl)); got != goldenPacket {
		t.Fatalf("\n得到 %s\n要   %s", got, goldenPacket)
	}
}

func TestOpenChecksCounterAndTamper(t *testing.T) {
	s, _ := NewSealer(testKey())
	o, _ := NewOpener(testKey())
	p1 := s.Seal(TypeStart, 0, StartPayload(96000))
	p2 := s.Seal(TypePing, 7, nil)
	h, pl, err := o.Open(p1)
	if err != nil || h.Type != TypeStart || h.Counter != 1 {
		t.Fatalf("%+v %v", h, err)
	}
	if rate, bits, ch, err := ParseStart(pl); rate != 96000 || bits != 24 || ch != 1 || err != nil {
		t.Fatalf("start：%d %d %d %v", rate, bits, ch, err)
	}
	if _, _, err := o.Open(p1); !errors.Is(err, ErrReplay) {
		t.Fatalf("重放要拒絕：%v", err)
	}
	bad := bytes.Clone(p2)
	bad[12] ^= 1 // 改 index：檔頭是附加資料，解密要失敗
	if _, _, err := o.Open(bad); err == nil {
		t.Fatal("改過檔頭要解密失敗")
	}
	if h, pl, err := o.Open(p2); err != nil || h.Type != TypePing || h.Index != 7 || len(pl) != 0 || h.Len != 16 {
		t.Fatalf("ping：%+v %v %v", h, pl, err)
	}
	if _, _, err := o.Open(p2[:30]); !errors.Is(err, ErrBadPacket) {
		t.Fatalf("長度不對：%v", err)
	}
}

func TestSealCountersNeverRepeat(t *testing.T) {
	s, _ := NewSealer(testKey())
	seen := map[uint64]bool{}
	for i := 0; i < 1000; i++ {
		h, err := ParseHeader(s.Seal(TypeAudio, uint64(i), []byte{1, 2, 3}))
		if err != nil || seen[h.Counter] || h.Counter != uint64(i+1) {
			t.Fatalf("第 %d 包 counter %d %v", i, h.Counter, err)
		}
		seen[h.Counter] = true
	}
}

func TestAuthGolden(t *testing.T) {
	nonce := make([]byte, ChallengeSize)
	for i := range nonce {
		nonce[i] = byte(0xa0 + i)
	}
	mac := AuthMAC(testKey(), nonce)
	if hex.EncodeToString(mac) != "0aa6c165e0f78f876565f339c021fc12f7e9b47d8d5eade3acd161cfd770ed3f" {
		t.Fatalf("%x", mac)
	}
	if !VerifyAuth(testKey(), nonce, mac) || VerifyAuth(testKey(), nonce, mac[:31]) || VerifyAuth(make([]byte, 32), nonce, mac) {
		t.Fatal("VerifyAuth")
	}
}
