package core

import (
	"math"
	"slices"

	"e1d/internal/api"
	"e1d/internal/state"
	"e1d/internal/tiles"
	"e1d/internal/voxa"
)

// applyTiles 處理 tiles 指令（螢幕捷徑頁設計 §5.1）：驗證、存檔、更新狀態，結果用 ack 回報。
// 存檔會等磁碟，在 Core.mu 外面做（和 applyConfig 一樣）。
func (c *Core) applyTiles(cmd voxa.Cmd) error {
	c.mu.Lock()
	active := c.sess.Active
	c.mu.Unlock()
	if !active {
		return errNoSession
	}
	c.d.Logf("voxa: tiles id=%d", cmd.ID)
	t := tiles.Tiles{Left: cmd.Left, Right: cmd.Right}
	code, field := "", t.Validate()
	changed := false
	if field != "" {
		code = "invalid"
	} else {
		// Voxa 每次會話開始都推一次：名字和現在的一樣就不重寫快閃記憶體，照樣回 ok。
		c.mu.Lock()
		changed = !sameTiles(c.tiles, t)
		c.mu.Unlock()
	}
	if changed {
		c.saveMu.Lock()
		err := c.d.SaveTiles(t)
		c.saveMu.Unlock()
		if err != nil {
			c.d.Logf("tiles: 寫入失敗：%v", err)
			code = "failed"
		}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if changed && code == "" {
		c.tiles = t.Clone()
		c.d.Store.Update(func(s *state.State) { s.Tiles = t.Clone() })
	}
	if c.sess.Active {
		c.notifyLocked(voxa.Ack(cmd.ID, code, field))
	}
	return nil
}

// sameTiles：兩頁的名字逐格相同。
func sameTiles(a, b tiles.Tiles) bool {
	return slices.Equal(a.Left, b.Left) && slices.Equal(a.Right, b.Right)
}

// tileRunLocked：介面點了捷徑頁的一格（螢幕捷徑頁設計 §6.3）。外接模式、有會話、那格有名字才送事件給 Voxa。
func (c *Core) tileRunLocked(a api.Args) api.Reply {
	page, _ := a.String("page")
	idx, ok := a.Float("index")
	if !ok || idx != math.Trunc(idx) {
		return api.Fail("invalid")
	}
	name, valid := c.tiles.Name(page, int(idx))
	switch {
	case !valid:
		return api.Fail("invalid")
	case c.mode != "external":
		return api.Fail("mode")
	case !c.sess.Active:
		return api.Fail("session")
	case name == "":
		return api.Fail("empty")
	}
	c.notifyLocked(voxa.TileEvent(page, int(idx)))
	return api.OK()
}
