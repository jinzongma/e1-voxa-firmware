package keys

import (
	"testing"

	"e1d/internal/config"
	"e1d/internal/evdev"
	"e1d/internal/hid"
)

func key(code uint16, v int32) evdev.Event {
	return evdev.Event{Type: evdev.EvKey, Code: code, Value: v}
}

func TestParse(t *testing.T) {
	if e, ok := Parse(key(CodeLeft, 1)); !ok || e != (Edge{Left, true}) {
		t.Fatal("左鍵按下")
	}
	if e, ok := Parse(key(CodeRight, 0)); !ok || e != (Edge{Right, false}) {
		t.Fatal("右鍵放開")
	}
	if e, ok := Parse(key(CodeVolUp, 1)); !ok || e != (Edge{VolUp, true}) {
		t.Fatal("音量加按下")
	}
	if e, ok := Parse(key(CodeVolDown, 0)); !ok || e != (Edge{VolDown, false}) {
		t.Fatal("音量減放開")
	}
	if _, ok := Parse(key(CodeVolUp, 2)); ok {
		t.Fatal("音量鍵自動重複要忽略")
	}
	for _, ev := range []evdev.Event{key(CodeRight, 2), key(CodeMiddle, 1), {Type: evdev.EvAbs, Code: CodeLeft, Value: 1}} {
		if _, ok := Parse(ev); ok {
			t.Errorf("%+v 應該被忽略", ev)
		}
	}
}

func TestResolve(t *testing.T) {
	if a, err := Resolve(config.KeyAction{Type: "mouse", Button: "right"}); err != nil || a.Mouse != hid.BtnRight {
		t.Fatalf("%+v %v", a, err)
	}
	if a, err := Resolve(config.KeyAction{Type: "key", Usage: "f18", Mods: []string{"cmd"}}); err != nil ||
		a.Mouse != 0 || a.Key != (hid.Key{Usage: 0x6D, Mods: 0x08}) {
		t.Fatalf("%+v %v", a, err)
	}
	for _, bad := range []config.KeyAction{{Type: "mouse", Button: "x"}, {Type: "key", Usage: "nope"}, {Type: "x"}} {
		if _, err := Resolve(bad); err == nil {
			t.Errorf("%+v 應該回傳錯誤", bad)
		}
	}
}

func TestResolveAllFallsBackPerKey(t *testing.T) {
	k := config.Default().Keys
	k.Right.Usage = "nope"
	left, right, errs := ResolveAll(k)
	if len(errs) != 1 || left.Mouse != hid.BtnRight || right.Key != (hid.Key{FnBit: 2}) {
		t.Fatalf("%+v %+v %v", left, right, errs)
	}
}
