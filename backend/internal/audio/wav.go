// Package audio：WAV 讀寫、錄音、回放（設計文件第 7 章）。
package audio

import (
	"encoding/binary"
	"errors"
	"io"
	"os"
)

// Format 是 PCM 16 位元的取樣率和聲道數。
type Format struct {
	Rate     int
	Channels int
}

func (f Format) BytesPerFrame() int { return f.Channels * 2 }
func (f Format) BytesPerSec() int   { return f.Rate * f.BytesPerFrame() }

const HeaderSize = 44

var ErrUnsupported = errors.New("unsupported")

// Header 產生標準 44 位元組的 PCM 16 位元 WAV 檔頭。
func Header(f Format, dataBytes int64) []byte {
	if dataBytes > 0xFFFFFFFF-36 { // 超過 4GB（48kHz 單聲道約 12 小時）就封頂；時長一律用檔案大小算
		dataBytes = 0xFFFFFFFF - 36
	}
	le := binary.LittleEndian
	h := make([]byte, HeaderSize)
	copy(h[0:], "RIFF")
	le.PutUint32(h[4:], uint32(36+dataBytes))
	copy(h[8:], "WAVE")
	copy(h[12:], "fmt ")
	le.PutUint32(h[16:], 16)
	le.PutUint16(h[20:], 1)
	le.PutUint16(h[22:], uint16(f.Channels))
	le.PutUint32(h[24:], uint32(f.Rate))
	le.PutUint32(h[28:], uint32(f.BytesPerSec()))
	le.PutUint16(h[32:], uint16(f.BytesPerFrame()))
	le.PutUint16(h[34:], 16)
	copy(h[36:], "data")
	le.PutUint32(h[40:], uint32(dataBytes))
	return h
}

// ParseHeader 只接受我們自己寫的那種標準 44 位元組檔頭（PCM、16 位元、單或雙聲道）。
func ParseHeader(h []byte) (Format, error) {
	le := binary.LittleEndian
	if len(h) < HeaderSize || string(h[0:4]) != "RIFF" || string(h[8:12]) != "WAVE" ||
		string(h[12:16]) != "fmt " || string(h[36:40]) != "data" ||
		le.Uint16(h[20:]) != 1 || le.Uint16(h[34:]) != 16 {
		return Format{}, ErrUnsupported
	}
	f := Format{Rate: int(le.Uint32(h[24:])), Channels: int(le.Uint16(h[22:]))}
	if f.Rate <= 0 || (f.Channels != 1 && f.Channels != 2) {
		return Format{}, ErrUnsupported
	}
	return f, nil
}

// ReadFormat 讀檔頭和檔案大小。檔案不存在時，錯誤滿足 errors.Is(err, os.ErrNotExist)。
func ReadFormat(path string) (Format, int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return Format{}, 0, err
	}
	defer f.Close()
	h := make([]byte, HeaderSize)
	if _, err := io.ReadFull(f, h); err != nil {
		return Format{}, 0, ErrUnsupported
	}
	fm, err := ParseHeader(h)
	if err != nil {
		return Format{}, 0, err
	}
	st, err := f.Stat()
	if err != nil {
		return Format{}, 0, err
	}
	return fm, st.Size(), nil
}

// DurationOf 用檔案大小算時長，所以檔頭還沒更新的最後幾秒也算得到（設計文件 §7.2）。
func DurationOf(size int64, f Format) float64 {
	if size <= HeaderSize {
		return 0
	}
	frames := (size - HeaderSize) / int64(f.BytesPerFrame())
	return float64(frames) / float64(f.Rate)
}

// Writer 邊錄邊寫 WAV；Flush 把目前長度寫回檔頭並 fsync。
type Writer struct {
	f    *os.File
	path string
	fm   Format
	data int64
}

func Create(path string, f Format) (*Writer, error) {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return nil, err
	}
	if _, err := file.Write(Header(f, 0)); err != nil {
		file.Close()
		os.Remove(path)
		return nil, err
	}
	return &Writer{f: file, path: path, fm: f}, nil
}

func (w *Writer) Path() string  { return w.path }
func (w *Writer) Frames() int64 { return w.data / int64(w.fm.BytesPerFrame()) }

func (w *Writer) Write(pcm []byte) error {
	n, err := w.f.Write(pcm)
	w.data += int64(n)
	return err
}

func (w *Writer) Flush() error {
	if _, err := w.f.WriteAt(Header(w.fm, w.data), 0); err != nil {
		return err
	}
	return w.f.Sync()
}

func (w *Writer) Close() error {
	err := w.Flush()
	if cerr := w.f.Close(); err == nil {
		err = cerr
	}
	return err
}
