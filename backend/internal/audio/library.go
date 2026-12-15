package audio

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"

	"e1d/internal/fsx"
)

// Item 是 list 回覆裡的一筆（UI 規格 §7.4）。
type Item struct {
	File  string `json:"file"`
	Dur   int    `json:"dur"`
	Marks int    `json:"marks"`
}

// Track 是打開來準備播放的錄音。
type Track struct {
	Path   string
	File   string
	Format Format
	Dur    float64
	Marks  []float64
}

var ErrNoSuchFile = errors.New("no such file")

// Library 是錄音資料夾（正式是 /mnt/sdcard/E1）。
type Library struct{ Dir string }

// List：依檔名由新到舊；時長用檔案大小算；不是 PCM 16 位元 WAV 的跳過（設計文件 §7.2）。
func (l Library) List() []Item {
	paths, _ := filepath.Glob(filepath.Join(l.Dir, "*.wav"))
	sort.Sort(sort.Reverse(sort.StringSlice(paths)))
	items := []Item{}
	for _, p := range paths {
		f, size, err := ReadFormat(p)
		if err != nil {
			continue
		}
		items = append(items, Item{File: filepath.Base(p), Dur: int(math.Round(DurationOf(size, f))), Marks: len(ReadMarks(p))})
	}
	return items
}

func (l Library) Open(file string) (Track, error) {
	if file == "" || file != filepath.Base(file) || !strings.HasSuffix(file, ".wav") {
		return Track{}, ErrNoSuchFile
	}
	p := filepath.Join(l.Dir, file)
	f, size, err := ReadFormat(p)
	if errors.Is(err, os.ErrNotExist) {
		return Track{}, ErrNoSuchFile
	}
	if err != nil {
		return Track{}, ErrUnsupported
	}
	return Track{Path: p, File: file, Format: f, Dur: DurationOf(size, f), Marks: ReadMarks(p)}, nil
}

// NewPath 回傳新錄音的路徑：YYYYMMDD-HHMMSS.wav；同一秒已有檔案就加 -2、-3（設計文件 §7.1）。
func (l Library) NewPath(t time.Time) (string, error) {
	if err := os.MkdirAll(l.Dir, 0o755); err != nil {
		return "", err
	}
	base := t.Format("20060102-150405")
	p := filepath.Join(l.Dir, base+".wav")
	for i := 2; exists(p); i++ {
		p = filepath.Join(l.Dir, fmt.Sprintf("%s-%d.wav", base, i))
	}
	return p, nil
}

// Free 回傳錄音資料夾所在分區的剩餘空間（位元組）。
func (l Library) Free() (uint64, error) {
	if err := os.MkdirAll(l.Dir, 0o755); err != nil {
		return 0, err
	}
	var st syscall.Statfs_t
	if err := syscall.Statfs(l.Dir, &st); err != nil {
		return 0, err
	}
	return uint64(st.Bavail) * uint64(st.Bsize), nil
}

// FreeHours：剩餘空間還能錄幾小時（單聲道 16 位元），取整數。
func FreeHours(free uint64, rate int) int { return int(free / uint64(rate*2*3600)) }

func exists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

func MarksPath(wav string) string { return strings.TrimSuffix(wav, ".wav") + ".json" }

// ReadMarks 讀標記檔；不存在或壞掉時回傳空切片。
func ReadMarks(wav string) []float64 {
	var m struct {
		Marks []float64 `json:"marks"`
	}
	b, err := os.ReadFile(MarksPath(wav))
	if err != nil || json.Unmarshal(b, &m) != nil || m.Marks == nil {
		return []float64{}
	}
	return m.Marks
}

// WriteMarks 用「寫暫存檔再改名」的方式整個重寫標記檔，數值保留 1 位小數。
func WriteMarks(wav string, marks []float64) error {
	r := make([]float64, len(marks))
	for i, m := range marks {
		r[i] = math.Round(m*10) / 10
	}
	b, _ := json.Marshal(map[string][]float64{"marks": r})
	return fsx.WriteFileAtomic(MarksPath(wav), b)
}
