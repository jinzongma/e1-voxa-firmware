package stream

import (
	"encoding/binary"
	"encoding/hex"
	"math"
	"slices"
	"testing"
)

func TestClamp24(t *testing.T) {
	for in, want := range map[float64]int32{0.4: 0, -0.6: -1, 9e6: Max24, -9e6: Min24, 8388606.6: Max24} {
		if got := Clamp24(in); got != want {
			t.Errorf("Clamp24(%v) = %d，要 %d", in, got, want)
		}
	}
}

func TestS24RoundTripAndGolden(t *testing.T) {
	s := []int32{1, -1, Max24, Min24}
	b := make([]byte, 12)
	if n := PutS24LE(b, s); n != 12 {
		t.Fatal(n)
	}
	// 這組位元組 Voxa 計畫的 Swift 測試也用（兩邊格式一致的證據）
	if got := hex.EncodeToString(b); got != "010000ffffffffff7f000080" {
		t.Fatalf("S24LE = %s", got)
	}
	if got := S24LE(b); !slices.Equal(got, s) {
		t.Fatalf("讀回 %v", got)
	}
}

func TestConditionerPicksChannelAndKeeps24Bits(t *testing.T) {
	raw := make([]byte, 2*8)
	binary.LittleEndian.PutUint32(raw[0:], uint32(int32(math.MaxInt32))) // 第 0 幀第 0 聲道：正滿刻度
	binary.LittleEndian.PutUint32(raw[4:], uint32(int32(123<<8)))        // 第 0 幀第 1 聲道
	neg := int32(-1000 << 8)
	binary.LittleEndian.PutUint32(raw[8:], uint32(neg)) // 第 1 幀第 0 聲道
	c := NewConditioner(0, 2, 1, 0, 48000)
	got := c.Convert(append(raw, 1, 2, 3), nil) // 尾巴不完整的 3 個位元組不算
	if !slices.Equal(got, []int32{Max24, -1000}) {
		t.Fatalf("第 0 聲道：%v", got)
	}
	c1 := NewConditioner(1, 2, 2, 0, 48000)
	if got := c1.Convert(raw, nil); got[0] != 246 {
		t.Fatalf("第 1 聲道乘 2 倍：%v", got)
	}
}

func TestPeak(t *testing.T) {
	if Peak(nil) != 0 || Peak([]int32{Min24}) != 1 || math.Abs(Peak([]int32{100, -Max24 / 2})-0.5) > 1e-6 {
		t.Fatal("峰值算錯")
	}
}
