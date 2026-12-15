package touch

import (
	"fmt"
	"testing"

	"e1d/internal/evdev"
	"e1d/internal/gesture"
)

func abs(code uint16, v int32) evdev.Event {
	return evdev.Event{Type: evdev.EvAbs, Code: code, Value: v}
}

var syn = evdev.Event{Type: evdev.EvSyn, Code: evdev.SynReport}

func feed(p *Parser, evs ...evdev.Event) []string {
	var out []string
	for _, e := range evs {
		if f, ok := p.Feed(e); ok {
			out = append(out, fmt.Sprint(f.Points))
		}
	}
	return out
}

func TestOneFingerDownMoveUp(t *testing.T) {
	var p Parser
	got := feed(&p,
		abs(absMtSlot, 0), abs(absMtTrackingID, 7), abs(absMtX, 100), abs(absMtY, 200), syn,
		abs(absMtX, 110), syn,
		abs(absMtTrackingID, -1), syn)
	want := []string{
		fmt.Sprint([]gesture.Point{{ID: 7, X: 100, Y: 200}}),
		fmt.Sprint([]gesture.Point{{ID: 7, X: 110, Y: 200}}),
		fmt.Sprint([]gesture.Point(nil)),
	}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("%v", got)
	}
}

func TestTwoSlots(t *testing.T) {
	var p Parser
	got := feed(&p,
		abs(absMtSlot, 0), abs(absMtTrackingID, 1), abs(absMtX, 10), abs(absMtY, 20),
		abs(absMtSlot, 1), abs(absMtTrackingID, 2), abs(absMtX, 30), abs(absMtY, 40), syn,
		abs(absMtTrackingID, -1), syn)
	want := []string{
		fmt.Sprint([]gesture.Point{{ID: 1, X: 10, Y: 20}, {ID: 2, X: 30, Y: 40}}),
		fmt.Sprint([]gesture.Point{{ID: 1, X: 10, Y: 20}}),
	}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("%v", got)
	}
}

func TestIgnoresOutOfRangeSlotAndKeyEvents(t *testing.T) {
	var p Parser
	got := feed(&p, abs(absMtSlot, 12), evdev.Event{Type: evdev.EvKey, Code: 330, Value: 1},
		abs(absMtTrackingID, 3), abs(absMtX, 5), abs(absMtY, 6), syn)
	if fmt.Sprint(got) != fmt.Sprint([]string{fmt.Sprint([]gesture.Point{{ID: 3, X: 5, Y: 6}})}) {
		t.Fatalf("%v", got)
	}
}
