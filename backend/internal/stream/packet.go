package stream

import (
	"crypto/aes"
	"crypto/cipher"
	"encoding/binary"
	"errors"
)

// Type 是封包種類（設計 §8.1）。
type Type byte

const (
	TypeStart Type = 1
	TypeAudio Type = 2
	TypeEnd   Type = 3
	TypePing  Type = 4
)

// HeaderSize 是檔頭長度。檔頭整個當 AES-GCM 的附加資料；多位元組欄位都是小端序。
const HeaderSize = 20

const tagSize = 16

var (
	ErrBadPacket = errors.New("stream: 封包格式錯誤")
	ErrReplay    = errors.New("stream: 封包計數沒有遞增")
)

type Header struct {
	Type    Type
	Flags   byte
	Len     uint16 // 加密後內容的長度（含 16 位元組標籤）
	Counter uint64
	Index   uint64 // 這包第一個取樣的編號
}

func (h Header) put(b []byte) {
	b[0], b[1] = byte(h.Type), h.Flags
	binary.LittleEndian.PutUint16(b[2:], h.Len)
	binary.LittleEndian.PutUint64(b[4:], h.Counter)
	binary.LittleEndian.PutUint64(b[12:], h.Index)
}

func ParseHeader(b []byte) (Header, error) {
	if len(b) < HeaderSize {
		return Header{}, ErrBadPacket
	}
	h := Header{Type: Type(b[0]), Flags: b[1], Len: binary.LittleEndian.Uint16(b[2:]),
		Counter: binary.LittleEndian.Uint64(b[4:]), Index: binary.LittleEndian.Uint64(b[12:])}
	if h.Type < TypeStart || h.Type > TypePing || int(h.Len) < tagSize {
		return Header{}, ErrBadPacket
	}
	return h, nil
}

// gcmNonce = "E1MC" ‖ counter（小端序 8 位元組），共 12 位元組。
func gcmNonce(counter uint64) []byte {
	n := make([]byte, 12)
	copy(n, "E1MC")
	binary.LittleEndian.PutUint64(n[4:], counter)
	return n
}

func newGCM(key []byte) (cipher.AEAD, error) {
	b, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(b)
}

// Sealer 加密要送出的封包。計數從 1 開始，整個會話一直往上加（跨 TCP 重連），同一把金鑰不會重複用 nonce。
// 不是並行安全的，由 Streamer 加鎖。
type Sealer struct {
	aead    cipher.AEAD
	counter uint64
}

func NewSealer(key []byte) (*Sealer, error) {
	a, err := newGCM(key)
	if err != nil {
		return nil, err
	}
	return &Sealer{aead: a}, nil
}

// Seal 回傳檔頭加密文的完整封包。
func (s *Sealer) Seal(t Type, index uint64, payload []byte) []byte {
	s.counter++
	var hdr [HeaderSize]byte
	Header{Type: t, Len: uint16(len(payload) + tagSize), Counter: s.counter, Index: index}.put(hdr[:])
	out := make([]byte, 0, HeaderSize+len(payload)+tagSize)
	out = append(out, hdr[:]...)
	return s.aead.Seal(out, gcmNonce(s.counter), payload, hdr[:])
}

// Opener 解開收到的封包（接收端和測試用）：計數一定要遞增，否則當重放拒絕。
type Opener struct {
	aead cipher.AEAD
	last uint64
}

func NewOpener(key []byte) (*Opener, error) {
	a, err := newGCM(key)
	if err != nil {
		return nil, err
	}
	return &Opener{aead: a}, nil
}

// Open 解開一個完整的封包（檔頭 + Len 位元組）。
func (o *Opener) Open(pkt []byte) (Header, []byte, error) {
	h, err := ParseHeader(pkt)
	if err != nil {
		return h, nil, err
	}
	if len(pkt) != HeaderSize+int(h.Len) {
		return h, nil, ErrBadPacket
	}
	if h.Counter <= o.last {
		return h, nil, ErrReplay
	}
	pt, err := o.aead.Open(nil, gcmNonce(h.Counter), pkt[HeaderSize:], pkt[:HeaderSize])
	if err != nil {
		return h, nil, err
	}
	o.last = h.Counter
	return h, pt, nil
}

// StartPayload 是 start 封包的內容：取樣率（uint32）、位元數（24）、聲道數（1）。
func StartPayload(rate int) []byte {
	b := make([]byte, 6)
	binary.LittleEndian.PutUint32(b, uint32(rate))
	b[4], b[5] = 24, 1
	return b
}

func ParseStart(b []byte) (rate, bits, channels int, err error) {
	if len(b) < 6 {
		return 0, 0, 0, ErrBadPacket
	}
	return int(binary.LittleEndian.Uint32(b)), int(b[4]), int(b[5]), nil
}
