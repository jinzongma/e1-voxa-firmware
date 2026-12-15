package hid

import (
	"bytes"
	"fmt"
	"testing"
)

// reportBits 走一遍描述元，算出每個 Report ID 的輸入位元數。
func reportBits(d []byte) map[byte]int {
	bits := map[byte]int{}
	var id byte
	size, count := 0, 0
	for i := 0; i < len(d); {
		prefix := d[i]
		n := int(prefix & 3)
		if n == 3 {
			n = 4
		}
		var val uint32
		for k := 0; k < n; k++ {
			val |= uint32(d[i+1+k]) << (8 * k)
		}
		switch prefix & 0xFC {
		case 0x84:
			id = byte(val)
		case 0x74:
			size = int(val)
		case 0x94:
			count = int(val)
		case 0x80:
			bits[id] += size * count
		}
		i += 1 + n
	}
	return bits
}

func TestReportMapSizesMatchEncoders(t *testing.T) {
	got := reportBits(ReportMap)
	want := map[byte]int{
		ReportMouse:    len(MouseReport(0, 0, 0, 0, 0)) * 8,
		ReportKeyboard: len(KeyboardReport(0, nil)) * 8,
		ReportFn:       len(FnReport(0)) * 8,
	}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("描述元算出 %v，編碼器是 %v", got, want)
	}
	if bytes.Count(ReportMap, []byte{0xA1}) < bytes.Count(ReportMap, []byte{0xC0}) {
		t.Fatal("集合沒有成對")
	}
	for _, seq := range [][]byte{{0x06, 0xFF, 0x00, 0x09, 0x03}, {0x0A, 0x9D, 0x02}, {0x0A, 0x38, 0x02}} {
		if !bytes.Contains(ReportMap, seq) {
			t.Errorf("描述元裡找不到 % X", seq)
		}
	}
}

func TestEncoders(t *testing.T) {
	if got := MouseReport(1, -2, 300, -1, 5); !bytes.Equal(got, []byte{1, 0xFE, 0xFF, 0x2C, 0x01, 0xFF, 5}) {
		t.Fatalf("% X", got)
	}
	if got := KeyboardReport(0x08, []uint8{0x6D}); !bytes.Equal(got, []byte{0x08, 0, 0x6D, 0, 0, 0, 0, 0}) {
		t.Fatalf("% X", got)
	}
}

func TestParseKey(t *testing.T) {
	cases := map[string]Key{
		"f18": {Usage: 0x6D}, "f1": {Usage: 0x3A}, "f12": {Usage: 0x45}, "f13": {Usage: 0x68}, "f24": {Usage: 0x73},
		"a": {Usage: 0x04}, "z": {Usage: 0x1D}, "1": {Usage: 0x1E}, "0": {Usage: 0x27},
		"space": {Usage: 0x2C}, "enter": {Usage: 0x28}, "esc": {Usage: 0x29}, "tab": {Usage: 0x2B},
		"fn": {FnBit: 1}, "globe": {FnBit: 2},
	}
	for u, want := range cases {
		if got, err := ParseKey(u, nil); err != nil || got != want {
			t.Errorf("%s → %+v %v", u, got, err)
		}
	}
	if k, err := ParseKey("f18", []string{"cmd", "shift", "ralt"}); err != nil || k.Mods != 0x4A {
		t.Errorf("%+v %v", k, err)
	}
	for _, bad := range []string{"nope", "f25", "f0", ""} {
		if _, err := ParseKey(bad, nil); err != ErrBadUsage {
			t.Errorf("%q 應該是 ErrBadUsage", bad)
		}
	}
	if _, err := ParseKey("a", []string{"hyper"}); err != ErrBadUsage {
		t.Error("不認得的修飾鍵應該是 ErrBadUsage")
	}
}

type sent struct {
	id   int
	data []byte
}

type fakeSender struct{ got []sent }

func (f *fakeSender) Send(id int, data []byte) error {
	f.got = append(f.got, sent{id, append([]byte(nil), data...)})
	return nil
}

func TestOutAccumulatesAndCarries(t *testing.T) {
	f := &fakeSender{}
	o := NewOut(f)
	o.Flush()
	if len(f.got) != 0 {
		t.Fatal("沒有移動時不該送")
	}
	o.Move(3, 4)
	o.Move(2, -1)
	o.Scroll(200, -1)
	o.Flush()
	if len(f.got) != 1 || !bytes.Equal(f.got[0].data, MouseReport(0, 5, 3, 127, -1)) {
		t.Fatalf("%v", f.got)
	}
	o.Flush() // 送出滾輪剩下的 73
	o.Move(40000, 0)
	o.Flush()
	o.Flush()
	if len(f.got) != 4 || !bytes.Equal(f.got[1].data, MouseReport(0, 0, 0, 73, 0)) ||
		!bytes.Equal(f.got[2].data, MouseReport(0, 32767, 0, 0, 0)) ||
		!bytes.Equal(f.got[3].data, MouseReport(0, 7233, 0, 0, 0)) {
		t.Fatalf("超出範圍的部分沒有留到下一次：%v", f.got)
	}
}

func TestButtonFlushesMotionFirst(t *testing.T) {
	f := &fakeSender{}
	o := NewOut(f)
	o.Move(5, 0)
	o.Button(BtnLeft, true)
	o.Button(BtnLeft, true) // 狀態沒變不送
	o.Button(BtnLeft, false)
	want := [][]byte{MouseReport(0, 5, 0, 0, 0), MouseReport(1, 0, 0, 0, 0), MouseReport(0, 0, 0, 0, 0)}
	if len(f.got) != 3 {
		t.Fatalf("%v", f.got)
	}
	for i, w := range want {
		if f.got[i].id != ReportMouse || !bytes.Equal(f.got[i].data, w) {
			t.Fatalf("第 %d 個：%v", i, f.got[i])
		}
	}
}

func TestKeysAndFn(t *testing.T) {
	f := &fakeSender{}
	o := NewOut(f)
	o.Key(Key{FnBit: 1}, true)
	o.Key(Key{FnBit: 1}, false)
	o.Key(Key{Usage: 0x6D, Mods: 0x08}, true)
	o.Key(Key{Usage: 0x6D, Mods: 0x08}, false)
	want := []sent{
		{ReportFn, []byte{1}}, {ReportFn, []byte{0}},
		{ReportKeyboard, KeyboardReport(0x08, []uint8{0x6D})}, {ReportKeyboard, KeyboardReport(0, nil)},
	}
	if fmt.Sprint(f.got) != fmt.Sprint(want) {
		t.Fatalf("%v", f.got)
	}
}

func TestReleaseAllOnlySendsWhatIsHeld(t *testing.T) {
	f := &fakeSender{}
	o := NewOut(f)
	o.ReleaseAll()
	if len(f.got) != 0 {
		t.Fatal("什麼都沒按時不該送")
	}
	o.Button(BtnLeft, true)
	o.Key(Key{FnBit: 1}, true)
	o.Move(9, 9)
	f.got = nil
	o.ReleaseAll()
	want := []sent{{ReportMouse, MouseReport(0, 0, 0, 0, 0)}, {ReportFn, []byte{0}}}
	if fmt.Sprint(f.got) != fmt.Sprint(want) {
		t.Fatalf("%v", f.got)
	}
	o.Flush()
	if len(f.got) != 2 {
		t.Fatal("ReleaseAll 應該丟掉累積中的移動")
	}
}
