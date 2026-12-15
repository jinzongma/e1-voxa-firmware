package stream

import (
	"slices"
	"testing"
)

func TestRingWrapAndIndexes(t *testing.T) {
	r := NewRing(4)
	r.Write([]int32{1, 2, 3})
	if r.Oldest() != 0 || r.Next() != 3 {
		t.Fatalf("oldest %d next %d", r.Oldest(), r.Next())
	}
	r.Write([]int32{4, 5, 6})
	if r.Oldest() != 2 || r.Next() != 6 {
		t.Fatalf("繞回之後 oldest %d next %d", r.Oldest(), r.Next())
	}
	dst := make([]int32, 8)
	if n := r.Read(2, dst); n != 4 || !slices.Equal(dst[:n], []int32{3, 4, 5, 6}) {
		t.Fatalf("讀到 %v", dst[:n])
	}
	if n := r.Read(4, dst[:1]); n != 1 || dst[0] != 5 {
		t.Fatalf("dst 只放得下 1 個時讀 1 個：%d %v", n, dst[:1])
	}
	if r.Read(1, dst) != 0 || r.Read(6, dst) != 0 {
		t.Fatal("被蓋掉的、還沒寫的都不能讀")
	}
	if !r.Has(2) || !r.Has(6) || r.Has(1) || r.Has(7) {
		t.Fatal("Has：緩衝裡的和「下一個」算有")
	}
}

func TestRingResetKeepsIndex(t *testing.T) {
	r := NewRing(4)
	r.Write([]int32{1, 2, 3})
	r.Reset(8)
	if r.Next() != 3 || r.Oldest() != 3 || r.Has(2) {
		t.Fatalf("清空後編號接著算：next %d oldest %d", r.Next(), r.Oldest())
	}
	r.Write([]int32{9})
	dst := make([]int32, 2)
	if n := r.Read(3, dst); n != 1 || dst[0] != 9 {
		t.Fatalf("%d %v", n, dst)
	}
}
