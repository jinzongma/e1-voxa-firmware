package voxa

import (
	"strings"
	"testing"
)

func TestParseTilesCmd(t *testing.T) {
	c, err := ParseCmd([]byte(`{"id":12,"do":"tiles","left":["微信","","","","",""],"right":["","","","","","截图"]}`))
	if err != nil || c.Do != "tiles" || c.ID != 12 || len(c.Left) != 6 || c.Left[0] != "微信" || c.Right[5] != "截图" {
		t.Fatalf("%+v %v", c, err)
	}
	if _, err := ParseCmd([]byte(`{"id":13,"do":"tiles","left":[1,2,3,4,5,6]}`)); err == nil {
		t.Fatal("名字不是字串：整則解不開，寫入失敗")
	}
}

func TestTileEvent(t *testing.T) {
	if got := string(TileEvent("left", 3)); got != `{"t":"tile","p":"left","i":3}` {
		t.Fatal(got)
	}
}

// 最長的 tiles 指令（12 格都是 4 個三位元組的字）也在 512 位元組內（設計 §5.1）。
func TestLongestTilesCmdFits(t *testing.T) {
	name := "浏览器器"
	page := `["` + strings.Join([]string{name, name, name, name, name, name}, `","`) + `"]`
	b := []byte(`{"id":99999,"do":"tiles","left":` + page + `,"right":` + page + `}`)
	if len(b) > MaxValue {
		t.Fatalf("%d 位元組", len(b))
	}
	if _, err := ParseCmd(b); err != nil {
		t.Fatal(err)
	}
}
