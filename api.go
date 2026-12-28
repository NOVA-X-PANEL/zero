package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"time"
)

type Server struct {
	cfg     *Config
	cfgPath string
}

func (s *Server) sessionToken() string {
	mac := hmac.New(sha256.New, []byte(s.cfg.Secret))
	mac.Write([]byte(s.cfg.AdminUser))
	return hex.EncodeToString(mac.Sum(nil))
}

func (s *Server) authed(r *http.Request) bool {
	if c, err := r.Cookie("zero_session"); err == nil && hmac.Equal([]byte(c.Value), []byte(s.sessionToken())) {
		return true
	}
	return hmac.Equal([]byte(r.Header.Get("X-Zero-Token")), []byte(s.sessionToken()))
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}

// Handler exposes only login + the direct-download link builder.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		io.WriteString(w, indexHTML)
	})
	mux.HandleFunc("/api/health", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]any{"ok": true, "version": Version, "service": "zero"})
	})
	mux.HandleFunc("/api/login", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ User, Pass string }
		json.NewDecoder(r.Body).Decode(&in)
		if in.User == s.cfg.AdminUser && checkPassword(in.Pass, s.cfg.PassSalt, s.cfg.PassHash) {
			http.SetCookie(w, &http.Cookie{Name: "zero_session", Value: s.sessionToken(), Path: "/", HttpOnly: true, MaxAge: 7 * 24 * 3600})
			writeJSON(w, 200, map[string]any{"ok": true})
			return
		}
		writeJSON(w, 401, map[string]any{"ok": false, "error": "bad credentials"})
	})
	mux.HandleFunc("/api/logout", func(w http.ResponseWriter, r *http.Request) {
		http.SetCookie(w, &http.Cookie{Name: "zero_session", Value: "", Path: "/", MaxAge: -1})
		writeJSON(w, 200, map[string]any{"ok": true})
	})
	auth := func(h http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if !s.authed(r) {
				writeJSON(w, 401, map[string]any{"ok": false, "error": "login required"})
				return
			}
			h(w, r)
		}
	}
	mux.HandleFunc("/api/tools/direct-download", auth(s.directDownload))
	return mux
}

func serve(cfgPath string) {
	cfg, err := loadConfig(cfgPath)
	if err != nil {
		println("config:", err.Error(), "— run: zero init")
		return
	}
	srv := &Server{cfg: cfg, cfgPath: cfgPath}
	println("zero", Version, "panel on", cfg.Listen)
	server := &http.Server{Addr: cfg.Listen, Handler: srv.Handler(), ReadHeaderTimeout: 10 * time.Second}
	if err := server.ListenAndServe(); err != nil {
		println(err.Error())
	}
}
