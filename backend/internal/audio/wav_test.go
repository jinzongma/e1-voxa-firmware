package audio

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
)

func TestWriterFlushUpdatesHeader(t *testing.T) {
	p := filepath.Join(t.TempDir(), "a.wav")
	w, err := Create(p, Format{Rate: 16000, Channels: 1})
	if err != nil {
		t.Fatal(err)
	}
	w.Write(make([]byte, 3200))
	if w.Frames() != 1600 {
		t.Fatalf("Frames = %d", w.Frames())
	}
	if err := w.Flush(); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(p)
	if binary.LittleEndian.Uint32(b[40:]) != 3200 || binary.LittleEndian.Uint32(b[4:]) != 3236 {
		t.Fatal("Flush 沒有更新檔頭長度")
	}
	w.Write(make([]byte, 2))
	w.Close()
	f, size, err := ReadFormat(p)
	if err != nil || f != (Format{Rate: 16000, Channels: 1}) || size != 44+3202 {
		t.Fatalf("%+v %d %v", f, size, err)
	}
	if _, err := Create(p, Format{Rate: 16000, Channels: 1}); err == nil {
		t.Fatal("已存在的檔案不該被覆蓋")
	}
}

func TestParseHeaderRejectsOtherFormats(t *testing.T) {
	good := Header(Format{Rate: 48000, Channels: 1}, 0)
	if _, err := ParseHeader(good); err != nil {
		t.Fatal(err)
	}
	bits8 := append([]byte(nil), good...)
	binary.LittleEndian.PutUint16(bits8[34:], 8)
	ch3 := append([]byte(nil), good...)
	binary.LittleEndian.PutUint16(ch3[22:], 3)
	for name, h := range map[string][]byte{"8 位元": bits8, "3 聲道": ch3, "太短": good[:20]} {
		if _, err := ParseHeader(h); err != ErrUnsupported {
			t.Errorf("%s 應該不支援", name)
		}
	}
}

func TestDurationFromSize(t *testing.T) {
	f := Format{Rate: 8000, Channels: 1}
	if DurationOf(44, f) != 0 || DurationOf(44+16000, f) != 1 {
		t.Fatal("DurationOf")
	}
}
