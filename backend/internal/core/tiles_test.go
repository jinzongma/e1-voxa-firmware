package core

import (
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"e1d/internal/config"
	"e1d/internal/state"
	"e1d/internal/tiles"
)

func page6(names ...string) []string {
	p := make([]string, tiles.PerPage)
	copy(p, names)
	return p
}

const tilesCmd = `{"id":7,"do":"tiles","left":["微信","浏览器","","锁屏","截图",""],"right":["","","","","","静音"]}`

var tilesWant = tiles.Tiles{Left: page6("微信", "浏览器", "", "锁屏", "截图"), Right: page6("", "", "", "", "", "静音")}

func TestTilesCmdSavesAndShows(t *testing.T) {
	r := newRig(t)
	r.hello(t)
	r.link.reset()
	if err := r.cmd(tilesCmd); err != nil {
		t.Fatal(err)
	}
	if len(r.savedTiles) != 1 || !reflect.DeepEqual(r.savedTiles[0], tilesWant) {
		t.Fatalf("存檔：%+v", r.savedTiles)
	}
	if got := r.st.Snapshot().Tiles; !reflect.DeepEqual(got, tilesWant) {
		t.Fatalf("狀態：%+v", got)
	}
	if got := r.link.all(); !slices.Equal(got, []string{`{"t":"ack","id":7,"ok":true}`}) {
		t.Fatalf("%v", got)
	}
}

// Voxa 每次會話開始都推一次：名字沒變就不重寫快閃記憶體，照樣回 ok。
func TestTilesCmdSameNamesSavesOnce(t *testing.T) {
	r := newRig(t)
	r.hello(t)
	r.link.reset()
	for i := 0; i < 2; i++ {
		if err := r.cmd(tilesCmd); err != nil {
			t.Fatal(err)
		}
	}
	if len(r.savedTiles) != 1 {
		t.Fatalf("名字沒變不能再存檔：存了 %d 次", len(r.savedTiles))
	}
	ack := `{"t":"ack","id":7,"ok":true}`
	if got := r.link.all(); !slices.Equal(got, []string{ack, ack}) {
		t.Fatalf("%v", got)
	}
	if got := r.st.Snapshot().Tiles; !reflect.DeepEqual(got, tilesWant) {
		t.Fatalf("狀態：%+v", got)
	}
}

func TestTilesCmdInvalidKeepsOldNames(t *testing.T) {
	r := newRig(t)
	r.hello(t)
	r.cmd(tilesCmd)
	r.link.reset()
	cases := []struct{ cmd, ack string }{
		{`{"id":8,"do":"tiles","left":["a"],"right":["","","","","",""]}`,
			`{"t":"ack","id":8,"ok":false,"error":"invalid","field":"left"}`},
		{`{"id":9,"do":"tiles","left":["","","","","",""],"right":["一二三四五","","","","",""]}`,
			`{"t":"ack","id":9,"ok":false,"error":"invalid","field":"right"}`},
		{`{"id":10,"do":"tiles","left":["a\nb","","","","",""],"right":["","","","","",""]}`,
			`{"t":"ack","id":10,"ok":false,"error":"invalid","field":"left"}`},
		{`{"id":11,"do":"tiles"}`,
			`{"t":"ack","id":11,"ok":false,"error":"invalid","field":"left"}`},
	}
	var want []string
	for _, c := range cases {
		if err := r.cmd(c.cmd); err != nil {
			t.Fatalf("驗證不過要回 ack，不是寫入失敗：%v", err)
		}
		want = append(want, c.ack)
	}
	if got := r.link.all(); !slices.Equal(got, want) {
		t.Fatalf("%v", got)
	}
	if len(r.savedTiles) != 1 {
		t.Fatal("驗證不過不能存檔")
	}
	if got := r.st.Snapshot().Tiles; !reflect.DeepEqual(got, tilesWant) {
		t.Fatalf("要保留舊名字：%+v", got)
	}
}

func TestTilesCmdNeedsSession(t *testing.T) {
	r := newRig(t)
	if err := r.cmd(tilesCmd); err == nil {
		t.Fatal("沒有會話時要失敗")
	}
	if len(r.savedTiles) != 0 {
		t.Fatal("不能存檔")
	}
}

func TestTilesCmdSaveFailure(t *testing.T) {
	r := newRig(t)
	r.hello(t)
	r.saveTilesErr = errors.New("disk full")
	r.link.reset()
	r.cmd(tilesCmd)
	if got := r.link.all(); !slices.Equal(got, []string{`{"t":"ack","id":7,"ok":false,"error":"failed"}`}) {
		t.Fatalf("%v", got)
	}
	if got := r.st.Snapshot().Tiles; !reflect.DeepEqual(got, tiles.Empty()) {
		t.Fatalf("存檔失敗不能改狀態：%+v", got)
	}
	// 沒存成就不算「名字沒變」：再送一樣的要重存
	r.saveTilesErr = nil
	r.link.reset()
	r.cmd(tilesCmd)
	if len(r.savedTiles) != 2 {
		t.Fatalf("存檔失敗後要重存：存了 %d 次", len(r.savedTiles))
	}
	if got := r.link.all(); !slices.Equal(got, []string{`{"t":"ack","id":7,"ok":true}`}) {
		t.Fatalf("%v", got)
	}
}

func TestTileRun(t *testing.T) {
	r := newRig(t) // 預設是外接模式
	r.hello(t)
	r.cmd(tilesCmd)
	r.link.reset()
	mustOK(t, r.do("tile.run", "page", "left", "index", 1))
	if got := r.link.all(); !slices.Equal(got, []string{`{"t":"tile","p":"left","i":1}`}) {
		t.Fatalf("%v", got)
	}
	r.link.reset()
	for _, c := range []struct {
		page  string
		index any
		err   string
	}{
		{"left", 2, "empty"}, {"right", 6, "invalid"}, {"up", 0, "invalid"}, {"left", 1.5, "invalid"},
	} {
		if rep := r.do("tile.run", "page", c.page, "index", c.index); rep["ok"] != false || rep["error"] != c.err {
			t.Errorf("%v → %v", c, rep)
		}
	}
	if rep := r.do("tile.run", "page", "left"); rep["error"] != "invalid" {
		t.Errorf("沒帶 index：%v", rep)
	}
	mustOK(t, r.do("setMode", "mode", "recorder"))
	if rep := r.do("tile.run", "page", "left", "index", 1); rep["error"] != "mode" {
		t.Errorf("錄音筆模式：%v", rep)
	}
	mustOK(t, r.do("setMode", "mode", "external"))
	r.cmd(`{"id":20,"do":"bye"}`)
	if rep := r.do("tile.run", "page", "left", "index", 1); rep["error"] != "session" {
		t.Errorf("沒有會話：%v", rep)
	}
	for _, s := range r.link.all() {
		if strings.Contains(s, `"t":"tile"`) {
			t.Fatalf("失敗時不能送事件：%v", r.link.all())
		}
	}
}

// New 把 Deps.Tiles 放進狀態；沒給（零值）或不合規則時是 12 格空的。
func TestTilesStartFromDeps(t *testing.T) {
	r := newRig(t)
	if got := r.st.Snapshot().Tiles; !reflect.DeepEqual(got, tiles.Empty()) {
		t.Fatalf("%+v", got)
	}
	st := state.New(InitialState(config.Default(), config.DefaultSettings(), time.Unix(1700000000, 0)))
	New(Deps{Store: st, Cfg: config.Default(), Player: &fakePlayer{}, Tiles: tilesWant}, config.DefaultSettings())
	if got := st.Snapshot().Tiles; !reflect.DeepEqual(got, tilesWant) {
		t.Fatalf("%+v", got)
	}
}
