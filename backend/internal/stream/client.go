package stream

import (
	"bufio"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"time"
)

// Client 是推流的接收端：Mac 上的 e1voxa-client 和單元測試用（Voxa 有自己的 Swift 版本）。
type Client struct {
	conn net.Conn
	r    *bufio.Reader
	open *Opener
}

var ErrRejected = errors.New("stream: E1 拒絕了驗證")

func Dial(addr string, key []byte, resumeFrom uint64, timeout time.Duration) (*Client, error) {
	return DialWith(addr, key, resumeFrom, timeout, nil)
}

// DialWith 和 Dial 一樣，但用呼叫端給的 Opener（nil 就新建一個）。同一個會話跨重連用同一個 Opener，
// 計數器在重連後被重設（E1 重送舊的計數）才抓得到，會被當成重放拒絕。
func DialWith(addr string, key []byte, resumeFrom uint64, timeout time.Duration, o *Opener) (*Client, error) {
	c, err := net.DialTimeout("tcp", addr, timeout)
	if err != nil {
		return nil, err
	}
	c.SetDeadline(time.Now().Add(timeout))
	nonce := make([]byte, ChallengeSize)
	if _, err := io.ReadFull(c, nonce); err != nil {
		c.Close()
		return nil, ErrRejected
	}
	resp := append(AuthMAC(key, nonce), make([]byte, 8)...)
	binary.LittleEndian.PutUint64(resp[32:], resumeFrom)
	if _, err := c.Write(resp); err != nil {
		c.Close()
		return nil, err
	}
	ok := make([]byte, 1)
	if _, err := io.ReadFull(c, ok); err != nil || ok[0] != 1 {
		c.Close()
		return nil, ErrRejected
	}
	c.SetDeadline(time.Time{})
	if o == nil {
		var err error
		if o, err = NewOpener(key); err != nil {
			c.Close()
			return nil, err
		}
	}
	return &Client{conn: c, r: bufio.NewReader(c), open: o}, nil
}

// Next 讀一個封包並解密。
func (c *Client) Next(timeout time.Duration) (Header, []byte, error) {
	c.conn.SetReadDeadline(time.Now().Add(timeout))
	hdr := make([]byte, HeaderSize)
	if _, err := io.ReadFull(c.r, hdr); err != nil {
		return Header{}, nil, err
	}
	h, err := ParseHeader(hdr)
	if err != nil {
		return h, nil, err
	}
	pkt := make([]byte, HeaderSize+int(h.Len))
	copy(pkt, hdr)
	if _, err := io.ReadFull(c.r, pkt[HeaderSize:]); err != nil {
		return h, nil, err
	}
	return c.open.Open(pkt)
}

func (c *Client) Close() error { return c.conn.Close() }
