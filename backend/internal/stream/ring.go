// Package stream 是 E1 麥克風的 Wi-Fi 推流（E1 接入 Voxa 設計 §8.1）：
// 擷取 → 24 位元單聲道 → 2 秒預錄緩衝 → AES-GCM 封包 → TCP。
package stream

// Ring 保存最近的取樣；每個取樣有從開始擷取起算的編號，換取樣率清空時編號也接著算。
// 不是並行安全的，由 Streamer 加鎖。
type Ring struct {
	buf  []int32
	base uint64 // 上次清空時的編號：比它舊的取樣都不在了
	next uint64 // 下一個要寫入的取樣編號
}

func NewRing(n int) *Ring { return &Ring{buf: make([]int32, n)} }

func (r *Ring) Next() uint64 { return r.next }

// Oldest 是還在緩衝裡最舊的取樣編號。
func (r *Ring) Oldest() uint64 {
	if n := uint64(len(r.buf)); r.next-r.base > n {
		return r.next - n
	}
	return r.base
}

// Has：編號 i 的取樣還在緩衝裡，或 i 正好是下一個要寫的。
func (r *Ring) Has(i uint64) bool { return i >= r.Oldest() && i <= r.next }

func (r *Ring) Write(s []int32) {
	n := uint64(len(r.buf))
	for _, v := range s {
		r.buf[r.next%n] = v
		r.next++
	}
}

// Read 從編號 from 起讀最多 len(dst) 個取樣，回傳讀了幾個；from 不在緩衝裡時回傳 0。
func (r *Ring) Read(from uint64, dst []int32) int {
	if from < r.Oldest() || from >= r.next {
		return 0
	}
	k := min(uint64(len(dst)), r.next-from)
	n := uint64(len(r.buf))
	for i := uint64(0); i < k; i++ {
		dst[i] = r.buf[(from+i)%n]
	}
	return int(k)
}

// Reset 清空內容、改成能放 n 個取樣，編號接著算：換取樣率後續傳不會讀到另一個取樣率的取樣。
func (r *Ring) Reset(n int) {
	r.buf = make([]int32, n)
	r.base = r.next
}
