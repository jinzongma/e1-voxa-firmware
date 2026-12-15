package voxa

import (
	"testing"
	"time"
)

func TestSession(t *testing.T) {
	t0 := time.Unix(1700000000, 0)
	var s Session
	if s.Expired(t0) {
		t.Fatal("沒有會話不算逾時")
	}
	s.Start("MacBook Pro", []byte{1}, t0, false)
	if !s.Active || s.Host != "MacBook Pro" || s.Expired(t0.Add(3*time.Second)) || !s.Expired(t0.Add(3001*time.Millisecond)) {
		t.Fatal("超過 3 秒沒 ping 才逾時")
	}
	s.Ping(t0.Add(2 * time.Second))
	if s.Expired(t0.Add(4 * time.Second)) {
		t.Fatal("ping 之後重新算")
	}
	s.End()
	if s.Active || s.Key != nil {
		t.Fatal("End")
	}
	s.Start("debug", []byte{2}, t0, true)
	if s.Expired(t0.Add(time.Hour)) {
		t.Fatal("除錯會話不檢查心跳")
	}
}
