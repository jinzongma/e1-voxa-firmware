package evdev

import (
	"encoding/binary"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func encode(e Event) []byte {
	b := make([]byte, Size)
	binary.LittleEndian.PutUint64(b[0:], uint64(e.Sec))
	binary.LittleEndian.PutUint64(b[8:], uint64(e.Usec))
	binary.LittleEndian.PutUint16(b[16:], e.Type)
	binary.LittleEndian.PutUint16(b[18:], e.Code)
	binary.LittleEndian.PutUint32(b[20:], uint32(e.Value))
	return b
}

func TestDecodeRoundTrip(t *testing.T) {
	e := Event{Sec: 5, Usec: 7, Type: EvAbs, Code: 0x35, Value: -1}
	if got := Decode(encode(e)); got != e {
		t.Fatalf("%+v", got)
	}
}

func TestReadDeliversEventsThenError(t *testing.T) {
	p := filepath.Join(t.TempDir(), "ev")
	a, b := Event{Type: EvKey, Code: 4, Value: 1}, Event{Type: EvSyn, Code: SynReport}
	os.WriteFile(p, append(encode(a), encode(b)...), 0o644)
	var got []Event
	err := Read(p, func(e Event) { got = append(got, e) })
	if err != io.EOF || len(got) != 2 || got[0] != a || got[1] != b {
		t.Fatalf("%v %+v", err, got)
	}
}
