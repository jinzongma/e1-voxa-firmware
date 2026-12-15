package audio

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// writeWav 寫一個 secs 秒的單聲道檔；headerData 是檔頭裡寫的資料長度（用來模擬斷電時檔頭還沒更新）。
func writeWav(t *testing.T, path string, rate int, secs float64, headerData int64) {
	t.Helper()
	n := int(float64(rate) * secs)
	b := append(Header(Format{Rate: rate, Channels: 1}, headerData), make([]byte, n*2)...)
	if err := os.WriteFile(path, b, 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestListNewestFirstWithDurAndMarks(t *testing.T) {
	dir := t.TempDir()
	writeWav(t, filepath.Join(dir, "20261113-100000.wav"), 8000, 2, 0) // 檔頭寫 0，實際 2 秒
	writeWav(t, filepath.Join(dir, "20261114-090000.wav"), 8000, 3.4, 54400)
	WriteMarks(filepath.Join(dir, "20261114-090000.wav"), []float64{1, 2})
	os.WriteFile(filepath.Join(dir, "junk.wav"), []byte("not a wav"), 0o644)
	got := Library{Dir: dir}.List()
	want := []Item{{"20261114-090000.wav", 3, 2}, {"20261113-100000.wav", 2, 0}}
	if len(got) != 2 || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("%+v", got)
	}
}

func TestListEmptyDirGivesEmptySlice(t *testing.T) {
	got := Library{Dir: t.TempDir()}.List()
	if got == nil || len(got) != 0 {
		t.Fatalf("%#v", got)
	}
}

func TestOpenErrorsAndSuccess(t *testing.T) {
	dir := t.TempDir()
	l := Library{Dir: dir}
	os.WriteFile(filepath.Join(dir, "bad.wav"), []byte("RIFF....WAVEjunk"), 0o644)
	for file, want := range map[string]error{
		"none.wav": ErrNoSuchFile, "../x.wav": ErrNoSuchFile, "a.mp3": ErrNoSuchFile, "bad.wav": ErrUnsupported,
	} {
		if _, err := l.Open(file); !errors.Is(err, want) {
			t.Errorf("%s：%v，應該是 %v", file, err, want)
		}
	}
	writeWav(t, filepath.Join(dir, "ok.wav"), 8000, 1.5, 0)
	WriteMarks(filepath.Join(dir, "ok.wav"), []float64{0.5})
	tr, err := l.Open("ok.wav")
	if err != nil || tr.Dur != 1.5 || tr.Format.Rate != 8000 || len(tr.Marks) != 1 || tr.Path != filepath.Join(dir, "ok.wav") {
		t.Fatalf("%+v %v", tr, err)
	}
}

func TestNewPathAddsSuffixWithinSameSecond(t *testing.T) {
	l := Library{Dir: filepath.Join(t.TempDir(), "E1")} // 資料夾不存在時要自己建
	ts := time.Date(2026, 11, 14, 20, 15, 0, 0, time.Local)
	p1, err := l.NewPath(ts)
	if err != nil || filepath.Base(p1) != "20261114-201500.wav" {
		t.Fatalf("%s %v", p1, err)
	}
	os.WriteFile(p1, nil, 0o644)
	p2, _ := l.NewPath(ts)
	if filepath.Base(p2) != "20261114-201500-2.wav" {
		t.Fatalf("%s", p2)
	}
}

func TestMarksRoundTrip(t *testing.T) {
	wav := filepath.Join(t.TempDir(), "a.wav")
	if m := ReadMarks(wav); m == nil || len(m) != 0 {
		t.Fatalf("沒有標記檔時應該是空的：%#v", m)
	}
	WriteMarks(wav, []float64{12.54, 300.06})
	b, _ := os.ReadFile(MarksPath(wav))
	if string(b) != `{"marks":[12.5,300.1]}` {
		t.Fatalf("%s", b)
	}
}

func TestFreeHours(t *testing.T) {
	if FreeHours(96000*3600*186+5, 48000) != 186 {
		t.Fatal("FreeHours")
	}
	if _, err := (Library{Dir: t.TempDir()}).Free(); err != nil {
		t.Fatal(err)
	}
}
