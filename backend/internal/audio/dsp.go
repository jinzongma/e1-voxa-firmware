package audio

import (
	"encoding/binary"
	"math"
)

// Biquad 是二階 IIR 濾波器。
type Biquad struct {
	b0, b1, b2, a1, a2 float64
	x1, x2, y1, y2     float64
}

// NewHighpass：RBJ Audio EQ Cookbook 的二階 Butterworth 高通（Q = 1/√2），截止頻率處 −3dB。
// cut <= 0 時回傳不改變訊號的濾波器。
func NewHighpass(cut, rate float64) *Biquad {
	if cut <= 0 {
		return &Biquad{b0: 1}
	}
	w0 := 2 * math.Pi * cut / rate
	cosw := math.Cos(w0)
	alpha := math.Sin(w0) / math.Sqrt2 // sin(w0) / (2Q)，Q = 1/√2
	a0 := 1 + alpha
	return &Biquad{
		b0: (1 + cosw) / 2 / a0,
		b1: -(1 + cosw) / a0,
		b2: (1 + cosw) / 2 / a0,
		a1: -2 * cosw / a0,
		a2: (1 - alpha) / a0,
	}
}

func (q *Biquad) Process(x float64) float64 {
	y := q.b0*x + q.b1*q.x1 + q.b2*q.x2 - q.a1*q.y1 - q.a2*q.y2
	q.x2, q.x1 = q.x1, x
	q.y2, q.y1 = q.y1, y
	return y
}

// Clamp16 四捨五入並壓在 int16 範圍內，超出的值不會繞回去變成爆音。
func Clamp16(x float64) int16 {
	x = math.Round(x)
	if x > 32767 {
		return 32767
	}
	if x < -32768 {
		return -32768
	}
	return int16(x)
}

// VolumeGain：音量 0–1 對應 −40dB 到 0dB，0 是靜音（設計文件 §7.3）。
func VolumeGain(v float64) float64 {
	if v <= 0 {
		return 0
	}
	if v > 1 {
		v = 1
	}
	return math.Pow(10, -40*(1-v)/20)
}

// ScaleS16 把 S16_LE 資料原地乘以 g。
func ScaleS16(pcm []byte, g float64) {
	if g == 1 {
		return
	}
	for i := 0; i+1 < len(pcm); i += 2 {
		s := int16(binary.LittleEndian.Uint16(pcm[i:]))
		binary.LittleEndian.PutUint16(pcm[i:], uint16(Clamp16(float64(s)*g)))
	}
}

// MonoToStereo 把單聲道 S16_LE 複製成左右兩聲道。
func MonoToStereo(mono []byte) []byte {
	out := make([]byte, len(mono)/2*4)
	for i, o := 0, 0; i+1 < len(mono); i, o = i+2, o+4 {
		out[o], out[o+1], out[o+2], out[o+3] = mono[i], mono[i+1], mono[i], mono[i+1]
	}
	return out
}

// Conditioner 把麥克風的多聲道 S32_LE 原始資料變成要存檔的單聲道 S16_LE：
// 取一個聲道 → 乘以增益 → 高通 → 轉 16 位元並壓在範圍內（設計文件 §7.1）。
type Conditioner struct {
	ch, n int
	gain  float64
	hp    *Biquad
}

func NewConditioner(channel, channels int, gain, highpassHz float64, rate int) *Conditioner {
	return &Conditioner{ch: channel, n: channels, gain: gain, hp: NewHighpass(highpassHz, float64(rate))}
}

// Convert 只處理完整的幀；不完整的尾巴由呼叫者留到下一次。
func (c *Conditioner) Convert(raw []byte) []byte {
	frame := c.n * 4
	out := make([]byte, len(raw)/frame*2)
	for i, o := 0, 0; i+frame <= len(raw); i, o = i+frame, o+2 {
		s := int32(binary.LittleEndian.Uint32(raw[i+c.ch*4:]))
		x := float64(s) / 2147483648.0 * c.gain
		binary.LittleEndian.PutUint16(out[o:], uint16(Clamp16(c.hp.Process(x)*32767)))
	}
	return out
}
