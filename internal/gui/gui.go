// Package gui はブラウザから event パッケージを操作する薄い HTTP サーバー。
package gui

import (
	_ "embed"
	"encoding/json"
	"io"
	"net/http"

	"github.com/You-saku/payjp-event-mock-server/internal/event"
)

//go:embed index.html
var indexHTML []byte

// Handler は GUI のページと API を返す。
func Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write(indexHTML)
	})
	mux.HandleFunc("GET /api/templates", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, event.Templates)
	})
	mux.HandleFunc("GET /api/render", func(w http.ResponseWriter, r *http.Request) {
		t, ok := event.Find(r.URL.Query().Get("type"))
		if !ok {
			http.Error(w, "unknown event type", http.StatusNotFound)
			return
		}
		io.WriteString(w, t.Render())
	})
	mux.HandleFunc("POST /api/fill", func(w http.ResponseWriter, r *http.Request) {
		b, err := io.ReadAll(r.Body)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		io.WriteString(w, event.Fill(string(b)))
	})
	mux.HandleFunc("POST /api/send", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ URL, Token, Body string }
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		type result struct {
			Status int    `json:"status,omitempty"`
			Body   string `json:"body"`
			Error  string `json:"error,omitempty"`
		}
		if err := event.Validate(in.Body); err != nil {
			writeJSON(w, result{Error: err.Error()})
			return
		}
		status, body, err := event.Send(r.Context(), in.URL, in.Token, in.Body)
		if err != nil {
			writeJSON(w, result{Error: err.Error()})
			return
		}
		writeJSON(w, result{Status: status, Body: body})
	})
	// /api/send は任意の URL に POST できるので、他サイトのページから叩かれないようにする
	return http.NewCrossOriginProtection().Handler(mux)
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(v)
}
