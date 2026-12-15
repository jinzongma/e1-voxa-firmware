package api

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"e1d/internal/state"
)

type fakeDoer struct {
	name string
	args Args
}

func (f *fakeDoer) Do(name string, a Args) Reply {
	f.name, f.args = name, a
	return Reply{"ok": true, "echo": name}
}

func setup(t *testing.T) (*httptest.Server, *state.Store, *fakeDoer) {
	st := state.New(state.State{V: 10, Mode: "external"})
	d := &fakeDoer{}
	srv := httptest.NewServer(Handler(st, d))
	t.Cleanup(srv.Close)
	return srv, st, d
}

func getState(t *testing.T, url string) state.State {
	t.Helper()
	r, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Body.Close()
	var s state.State
	if err := json.NewDecoder(r.Body).Decode(&s); err != nil {
		t.Fatal(err)
	}
	return s
}

func post(t *testing.T, url, body string) (int, map[string]any) {
	t.Helper()
	r, err := http.Post(url+"/action", "application/json", bytes.NewBufferString(body))
	if err != nil {
		t.Fatal(err)
	}
	defer r.Body.Close()
	b, _ := io.ReadAll(r.Body)
	var m map[string]any
	json.Unmarshal(b, &m)
	return r.StatusCode, m
}

func TestStateWithoutSinceIsImmediate(t *testing.T) {
	srv, _, _ := setup(t)
	t0 := time.Now()
	s := getState(t, srv.URL+"/state")
	if time.Since(t0) > 200*time.Millisecond || s.V != 10 || s.Mode != "external" {
		t.Fatalf("%+v，花了 %v", s, time.Since(t0))
	}
}

func TestStateLongPollHoldsAboutOneSecond(t *testing.T) {
	srv, _, _ := setup(t)
	t0 := time.Now()
	getState(t, srv.URL+"/state?since=10")
	if d := time.Since(t0); d < 900*time.Millisecond || d > 1500*time.Millisecond {
		t.Fatalf("長輪詢等了 %v", d)
	}
}

func TestStateLongPollWakesOnChange(t *testing.T) {
	srv, st, _ := setup(t)
	time.AfterFunc(50*time.Millisecond, func() { st.Update(func(s *state.State) { s.Mode = "recorder" }) })
	s := getState(t, srv.URL+"/state?since=10")
	if s.V != 11 || s.Mode != "recorder" {
		t.Fatalf("%+v", s)
	}
}

func TestActionDispatchesWithArgs(t *testing.T) {
	srv, _, d := setup(t)
	code, m := post(t, srv.URL, `{"do":"setVolume","value":0.3}`)
	if code != 200 || m["ok"] != true || m["echo"] != "setVolume" {
		t.Fatalf("%d %v", code, m)
	}
	if v, ok := d.args.Float("value"); !ok || v != 0.3 {
		t.Fatalf("參數沒傳到：%v", d.args)
	}
}

func TestActionBadRequests(t *testing.T) {
	srv, _, _ := setup(t)
	for _, body := range []string{`{"do":`, `{"value":1}`, `[]`, `{"do":5}`, `null`} {
		code, m := post(t, srv.URL, body)
		if code != 400 || m["ok"] != false || m["error"] != "bad request" {
			t.Errorf("%s → %d %v", body, code, m)
		}
	}
}

func TestWrongMethods(t *testing.T) {
	srv, _, _ := setup(t)
	r, err := http.Get(srv.URL + "/action")
	if err != nil || r.StatusCode != 405 {
		t.Fatalf("GET /action = %v %v", r, err)
	}
	r.Body.Close()
	r, err = http.Post(srv.URL+"/state", "application/json", nil)
	if err != nil || r.StatusCode != 405 {
		t.Fatalf("POST /state = %v %v", r, err)
	}
	r.Body.Close()
}

func TestArgsHelpers(t *testing.T) {
	var a Args
	json.Unmarshal([]byte(`{"s":"x","f":1.5,"b":true,"n":"1"}`), &a)
	if s, ok := a.String("s"); !ok || s != "x" {
		t.Error("String")
	}
	if f, ok := a.Float("f"); !ok || f != 1.5 {
		t.Error("Float")
	}
	if b, ok := a.Bool("b"); !ok || !b {
		t.Error("Bool")
	}
	if _, ok := a.Float("n"); ok {
		t.Error("字串不應該被當成數字")
	}
	if _, ok := a.String("missing"); ok {
		t.Error("缺少的參數應該回傳 false")
	}
}
