package stream

import (
	"encoding/binary"
	"math"

	"e1d/internal/audio"
)

const (
	Max24 = 1<<23 - 1
	Min24 = -1 << 23
)

// Clamp24 四捨五入並壓在 24 位元範圍內，超出的值不會繞回去變成爆音。
func Clamp24(x float64) int32 {
	x = math.Round(x)
	if x > Max24 {
		return Max24
	}
	if x < Min24 {
		return Min24
	}
	return int32(x)
}

// Conditioner 把麥克風的多聲道 S32_LE 變成 24 位元單聲道：取一個聲道 → 乘增益 → 高通 → 壓在 24 位元（設計 §8.1）。
// 和錄音用的 audio.Conditioner 同一套處理，只是保留 24 位元。
type Conditioner struct {
	ch, n int
	gain  float64
	hp    *audio.Biquad
}

func NewConditioner(channel, channels int, gain, highpassHz float64, rate int) *Conditioner {
	return &Conditioner{ch: channel, n: channels, gain: gain, hp: audio.NewHighpass(highpassHz, float64(rate))}
}

// Convert 把 raw 裡完整的幀接到 dst 後面；不完整的尾巴由呼叫者留到下一次。
func (c *Conditioner) Convert(raw []byte, dst []int32) []int32 {
	frame := c.n * 4
	for i := 0; i+frame <= len(raw); i += frame {
		s := int32(binary.LittleEndian.Uint32(raw[i+c.ch*4:]))
		x := float64(s) / 2147483648.0 * c.gain
		dst = append(dst, Clamp24(c.hp.Process(x)*Max24))
	}
	return dst
}

// PutS24LE 把取樣寫成 S24LE（每個 3 位元組），回傳寫了幾個位元組；dst 至少要 3×len(s)。
func PutS24LE(dst []byte, s []int32) int {
	for i, v := range s {
		u := uint32(v)
		dst[3*i], dst[3*i+1], dst[3*i+2] = byte(u), byte(u>>8), byte(u>>16)
	}
	return 3 * len(s)
}

// S24LE 把 S24LE 資料讀回取樣（接收端和測試用）。
func S24LE(b []byte) []int32 {
	out := make([]int32, len(b)/3)
	for i := range out {
		u := uint32(b[3*i]) | uint32(b[3*i+1])<<8 | uint32(b[3*i+2])<<16
		out[i] = int32(u<<8) >> 8
	}
	return out
}

// Peak 是 s 的峰值，0–1（E1 螢幕的音量條，設計 §6.4）。
func Peak(s []int32) float64 {
	var m int64
	for _, v := range s {
		a := int64(v)
		if a < 0 {
			a = -a
		}
		m = max(m, a)
	}
	return math.Min(1, float64(m)/Max24)
}
