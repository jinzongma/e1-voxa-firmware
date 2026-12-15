package tiles

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func six(names ...string) []string {
	p := make([]string, PerPage)
	copy(p, names)
	return p
}

func TestValidate(t *testing.T) {
	ok := Tiles{Left: six("微信", "浏览器", "访达", "锁屏", "截图"), Right: six("WWWW")}
	if f := ok.Validate(); f != "" {
		t.Fatalf("合法的被拒絕：%s", f)
	}
	for _, c := range []struct {
		name string
		t    Tiles
		want string
	}{
		{"左頁少一格", Tiles{Left: make([]string, 5), Right: six()}, "left"},
		{"右頁多一格", Tiles{Left: six(), Right: make([]string, 7)}, "right"},
		{"沒有左頁", Tiles{Right: six()}, "left"},
		{"五個字", Tiles{Left: six(), Right: six("一二三四五")}, "right"},
		{"換行", Tiles{Left: six("a\nb"), Right: six()}, "left"},
		{"壞掉的 UTF-8", Tiles{Left: six("\xff"), Right: six()}, "left"},
	} {
		if got := c.t.Validate(); got != c.want {
			t.Errorf("%s：得到 %q，應該是 %q", c.name, got, c.want)
		}
	}
}

func TestName(t *testing.T) {
	tl := Tiles{Left: six("微信"), Right: six("", "", "", "截图")}
	for _, c := range []struct {
		page string
		i    int
		name string
		ok   bool
	}{
		{"left", 0, "微信", true}, {"right", 3, "截图", true}, {"right", 0, "", true},
		{"left", 6, "", false}, {"left", -1, "", false}, {"up", 0, "", false},
	} {
		if name, ok := tl.Name(c.page, c.i); name != c.name || ok != c.ok {
			t.Errorf("Name(%q, %d) = %q, %v", c.page, c.i, name, ok)
		}
	}
}

func TestSaveLoadRoundTrip(t *testing.T) {
	p := filepath.Join(t.TempDir(), "tiles.json")
	want := Tiles{Left: six("微信", "浏览器"), Right: six("", "截图")}
	if err := Save(p, want); err != nil {
		t.Fatal(err)
	}
	got, err := Load(p)
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("%+v %v", got, err)
	}
}

func TestLoadMissingIsEmptyWithoutError(t *testing.T) {
	got, err := Load(filepath.Join(t.TempDir(), "nope.json"))
	if err != nil || !reflect.DeepEqual(got, Empty()) {
		t.Fatalf("%+v %v", got, err)
	}
}

func TestLoadBrokenIsEmptyWithError(t *testing.T) {
	dir := t.TempDir()
	for name, body := range map[string]string{
		"bad.json":   "{",
		"short.json": `{"left":["a"],"right":["","","","","",""]}`,
	} {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		if got, err := Load(p); err == nil || !reflect.DeepEqual(got, Empty()) {
			t.Errorf("%s：%+v %v", name, got, err)
		}
	}
}

func TestCloneIsIndependent(t *testing.T) {
	a := Tiles{Left: six("微信"), Right: six()}
	b := a.Clone()
	b.Left[0] = "改了"
	if a.Left[0] != "微信" {
		t.Fatal("Clone 要複製 slice")
	}
}
