package voxa

import "time"

// Session 是一次 Voxa 會話（設計 §5.5）：hello 開始；bye、超過 3 秒沒 ping、取消訂閱、藍牙斷線結束。
type Session struct {
	Active bool
	Key    []byte
	Host   string
	Debug  bool // debug.voxaSession 建的：不檢查心跳
	last   time.Time
}

func (s *Session) Start(host string, key []byte, now time.Time, debug bool) {
	*s = Session{Active: true, Key: key, Host: host, Debug: debug, last: now}
}

func (s *Session) Ping(now time.Time) { s.last = now }

func (s *Session) Expired(now time.Time) bool {
	return s.Active && !s.Debug && now.Sub(s.last) > PingTimeout
}

func (s *Session) End() { *s = Session{} }
