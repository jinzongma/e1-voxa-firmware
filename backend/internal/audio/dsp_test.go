package audio

import (
	"encoding/binary"
	"math"
	"testing"
)

func rmsThrough(q *Biquad, freq, rate float64) float64 {
	n := int(rate) // 1 秒
	var sum float64
	for i := 0; i < n; i++ {
		y := q.Process(math.Sin(2 * math.Pi * freq * float64(i) / rate))
		if i >= n/2 { // 只量後半秒，跳過暫態
			sum += y * y
		}
	}
	return math.Sqrt(sum / float64(n-n/2))
}

func TestHighpassResponse(t *testing.T) {
	in := 1 / math.Sqrt2 // 振幅 1 的正弦波的 RMS
	cases := []struct{ f, want, tol float64 }{
		{100, 0.707, 0.03}, {1000, 1.0, 0.02}, {20, 0.04, 0.02},
	}
	for _, c := range cases {
		got := rmsThrough(NewHighpass(100, 48000), c.f, 48000) / in
		if math.Abs(got-c.want) > c.tol {
			t.Errorf("%vHz：增益 %.3f，應該約 %.3f", c.f, got, c.want)
		}
	}
	if g := rmsThrough(NewHighpass(0, 48000), 20, 48000) / in; math.Abs(g-1) > 0.01 {
		t.Errorf("截止頻率 0 應該不濾波：%.3f", g)
	}
}

func TestVolumeGain(t *testing.T) {
	if VolumeGain(0) != 0 || VolumeGain(1) != 1 || VolumeGain(-1) != 0 || VolumeGain(2) != 1 {
		t.Fatal("端點不對")
	}
	if g := 20 * math.Log10(VolumeGain(0.5)); math.Abs(g+20) > 1e-9 {
		t.Fatalf("0.5 應該是 −20dB，得到 %v", g)
	}
}

func TestClampAndScale(t *testing.T) {
	if Clamp16(40000) != 32767 || Clamp16(-40000) != -32768 || Clamp16(1.5) != 2 {
		t.Fatal("Clamp16")
	}
	pcm := make([]byte, 4)
	binary.LittleEndian.PutUint16(pcm[0:], uint16(int16(1000)))
	neg := int16(-30000) // 負的常數不能直接轉成無號型別，先放進變數
	binary.LittleEndian.PutUint16(pcm[2:], uint16(neg))
	ScaleS16(pcm, 2)
	if int16(binary.LittleEndian.Uint16(pcm[0:])) != 2000 || int16(binary.LittleEndian.Uint16(pcm[2:])) != -32768 {
		t.Fatal("ScaleS16")
	}
}

func TestMonoToStereo(t *testing.T) {
	got := MonoToStereo([]byte{1, 2, 3, 4})
	if string(got) != string([]byte{1, 2, 1, 2, 3, 4, 3, 4}) {
		t.Fatalf("%v", got)
	}
}

func s32frame(vals ...int32) []byte {
	b := make([]byte, 4*len(vals))
	for i, v := range vals {
		binary.LittleEndian.PutUint32(b[i*4:], uint32(v))
	}
	return b
}

func TestConditionerPicksChannelAndClips(t *testing.T) {
	half := int32(1 << 30) // 0.5
	raw := append(s32frame(0, 0, half, 0), s32frame(0, 0, -half, 0)...)
	out := NewConditioner(2, 4, 1, 0, 48000).Convert(raw)
	if len(out) != 4 {
		t.Fatalf("長度 %d", len(out))
	}
	if a, b := int16(binary.LittleEndian.Uint16(out)), int16(binary.LittleEndian.Uint16(out[2:])); a != 16384 || b != -16384 {
		t.Fatalf("%d %d", a, b)
	}
	out = NewConditioner(2, 4, 4, 0, 48000).Convert(raw)
	if a := int16(binary.LittleEndian.Uint16(out)); a != 32767 {
		t.Fatalf("放大 4 倍後應該壓在 32767，得到 %d", a)
	}
}
