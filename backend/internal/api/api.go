// Package api 是 UI 規格 §7 的 HTTP 介面：GET /state 長輪詢、POST /action（設計文件 §8.3）。
package api

import (
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"time"

	"e1d/internal/state"
)

// LongPoll 是 /state?since= 在版本號相同時最多等待的時間。
const LongPoll = time.Second

// Args 是 /action 的請求體；"do" 也在裡面。
type Args map[string]json.RawMessage

func (a Args) String(k string) (string, bool) {
	var s string
	r, ok := a[k]
	if !ok || json.Unmarshal(r, &s) != nil {
		return "", false
	}
	return s, true
}

func (a Args) Float(k string) (float64, bool) {
	var f float64
	r, ok := a[k]
	if !ok || json.Unmarshal(r, &f) != nil {
		return 0, false
	}
	return f, true
}

func (a Args) Bool(k string) (bool, bool) {
	var b bool
	r, ok := a[k]
	if !ok || json.Unmarshal(r, &b) != nil {
		return false, false
	}
	return b, true
}

// Reply 是 /action 的回應，一定有 "ok"，失敗時有 "error"。
type Reply map[string]any

func OK() Reply             { return Reply{"ok": true} }
func Fail(err string) Reply { return Reply{"ok": false, "error": err} }

type Doer interface {
	Do(name string, a Args) Reply
}

func Handler(st *state.Store, d Doer) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/state", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			writeJSON(w, http.StatusMethodNotAllowed, Fail("method not allowed"))
			return
		}
		var s state.State
		if v, err := strconv.ParseInt(r.URL.Query().Get("since"), 10, 64); err == nil {
			s = st.Wait(r.Context(), v, LongPoll)
		} else {
			s = st.Snapshot()
		}
		writeJSON(w, http.StatusOK, s)
	})
	mux.HandleFunc("/action", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeJSON(w, http.StatusMethodNotAllowed, Fail("method not allowed"))
			return
		}
		b, err := io.ReadAll(io.LimitReader(r.Body, 64<<10))
		var a Args
		if err != nil || json.Unmarshal(b, &a) != nil || a == nil {
			writeJSON(w, http.StatusBadRequest, Fail("bad request"))
			return
		}
		name, ok := a.String("do")
		if !ok {
			writeJSON(w, http.StatusBadRequest, Fail("bad request"))
			return
		}
		writeJSON(w, http.StatusOK, d.Do(name, a))
	})
	return mux
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	b, _ := json.Marshal(v)
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Content-Length", strconv.Itoa(len(b)))
	w.WriteHeader(code)
	w.Write(b)
}
