package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

type Server struct {
	store *Store
	mgr   *Manager
}

func (s *Server) sessionToken() string {
	mac := hmac.New(sha256.New, []byte(s.store.cfg.Secret))
	mac.Write([]byte(s.store.cfg.AdminUser))
	return hex.EncodeToString(mac.Sum(nil))
}

func (s *Server) authed(r *http.Request) bool {
	if c, err := r.Cookie("zero_session"); err == nil && hmac.Equal([]byte(c.Value), []byte(s.sessionToken())) {
		return true
	}
	// API token = session token via header (for CLI/automation)
	return hmac.Equal([]byte(r.Header.Get("X-Zero-Token")), []byte(s.sessionToken()))
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" { http.NotFound(w, r); return }
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		io.WriteString(w, indexHTML)
	})
	mux.HandleFunc("/api/health", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]any{"ok": true, "version": Version, "service": "zero"})
	})
	mux.HandleFunc("/api/login", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ User, Pass string }
		json.NewDecoder(r.Body).Decode(&in)
		if in.User == s.store.cfg.AdminUser && checkPassword(in.Pass, s.store.cfg.PassSalt, s.store.cfg.PassHash) {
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
	// speed-test endpoints (benchmark between nodes)
	mux.HandleFunc("/api/speed/down", func(w http.ResponseWriter, r *http.Request) {
		n, _ := strconv.Atoi(r.URL.Query().Get("bytes"))
		if n <= 0 || n > 100*1024*1024 { n = 10 * 1024 * 1024 }
		w.Header().Set("Content-Type", "application/octet-stream")
		buf := make([]byte, 64*1024)
		for sent := 0; sent < n; sent += len(buf) { w.Write(buf) }
	})
	// node heartbeat (token auth per node)
	mux.HandleFunc("/api/node/heartbeat", s.nodeHeartbeat)

	auth := func(h http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if !s.authed(r) { writeJSON(w, 401, map[string]any{"ok": false, "error": "login required"}); return }
			h(w, r)
		}
	}
	mux.HandleFunc("/api/overview", auth(func(w http.ResponseWriter, r *http.Request) {
		s.store.mu.Lock(); defer s.store.mu.Unlock()
		writeJSON(w, 200, map[string]any{
			"metrics": getMetrics(), "tunnels": s.store.state.Tunnels,
			"nodes": s.store.state.Nodes, "customers": s.store.state.Customers,
			"audit": s.store.state.Audit, "control_port": s.store.cfg.ControlPort,
		})
	}))
	mux.HandleFunc("/api/tunnels", auth(s.tunnels))
	mux.HandleFunc("/api/tunnels/", auth(s.tunnelByID))
	mux.HandleFunc("/api/nodes", auth(s.nodes))
	mux.HandleFunc("/api/nodes/", auth(s.nodeByID))
	mux.HandleFunc("/api/customers", auth(s.customers))
	mux.HandleFunc("/api/customers/", auth(s.customerByID))
	mux.HandleFunc("/api/tools/pathtest", auth(func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Targets []string }
		json.NewDecoder(r.Body).Decode(&in)
		writeJSON(w, 200, map[string]any{"results": PathTest(in.Targets)})
	}))
	mux.HandleFunc("/api/tools/diagnostics", auth(func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Host string }
		json.NewDecoder(r.Body).Decode(&in)
		if in.Host == "" { in.Host = "1.1.1.1" }
		writeJSON(w, 200, Diagnostics(in.Host))
	}))
	mux.HandleFunc("/api/tools/benchmark", auth(func(w http.ResponseWriter, r *http.Request) {
		var in struct{ URL string; MB int }
		json.NewDecoder(r.Body).Decode(&in)
		writeJSON(w, 200, Benchmark(in.URL, in.MB))
	}))
	mux.HandleFunc("/api/tools/direct-download", auth(s.directDownload))
	mux.HandleFunc("/api/backup", auth(s.backup))
	mux.HandleFunc("/api/settings", auth(s.settings))
	return mux
}

func (s *Server) tunnels(w http.ResponseWriter, r *http.Request) {
	if r.Method == "GET" {
		s.store.mu.Lock(); defer s.store.mu.Unlock()
		writeJSON(w, 200, s.store.state.Tunnels); return
	}
	var t Tunnel
	if json.NewDecoder(r.Body).Decode(&t) != nil || t.Name == "" || t.Engine == "" {
		writeJSON(w, 400, map[string]any{"error": "name and engine required"}); return
	}
	t.ID = randHex(4)
	t.CreatedAt = time.Now().Format(time.RFC3339)
	if t.Engine == "reverse" && t.Token == "" { t.Token = randHex(16) }
	if t.Extra == nil { t.Extra = map[string]string{} }
	s.store.mu.Lock()
	s.store.state.Tunnels = append(s.store.state.Tunnels, &t)
	s.store.audit("tunnel created %s (%s :%d)", t.Name, t.Engine, t.ListenPort)
	s.store.save()
	s.store.mu.Unlock()
	s.mgr.Sync(&t)
	writeJSON(w, 201, t)
}

func (s *Server) tunnelByID(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimPrefix(r.URL.Path, "/api/tunnels/")
	s.store.mu.Lock()
	t := s.store.findTunnel(id)
	s.store.mu.Unlock()
	if t == nil { writeJSON(w, 404, map[string]any{"error": "not found"}); return }
	switch r.Method {
	case "DELETE":
		s.mgr.Stop(id)
		s.store.mu.Lock()
		var keep []*Tunnel
		for _, x := range s.store.state.Tunnels { if x.ID != id { keep = append(keep, x) } }
		s.store.state.Tunnels = keep
		s.store.audit("tunnel deleted %s", t.Name)
		s.store.save(); s.store.mu.Unlock()
		writeJSON(w, 200, map[string]any{"ok": true})
	case "PUT", "POST":
		var in Tunnel
		json.NewDecoder(r.Body).Decode(&in)
		s.mgr.Stop(id)
		in.ID = id; in.CreatedAt = t.CreatedAt
		in.BytesIn, in.BytesOut, in.Conns = t.BytesIn, t.BytesOut, t.Conns
		if in.Extra == nil { in.Extra = map[string]string{} }
		s.store.mu.Lock()
		for i, x := range s.store.state.Tunnels { if x.ID == id { s.store.state.Tunnels[i] = &in } }
		s.store.audit("tunnel updated %s enabled=%v", in.Name, in.Enabled)
		s.store.save(); s.store.mu.Unlock()
		s.mgr.Sync(&in)
		writeJSON(w, 200, in)
	default:
		out := *t
		if t.Engine == "reverse" { out.ActiveBackend = fmt.Sprintf("agent_online=%v", s.mgr.AgentOnline(id)) }
		writeJSON(w, 200, out)
	}
}

func (s *Server) nodes(w http.ResponseWriter, r *http.Request) {
	if r.Method == "GET" {
		s.store.mu.Lock(); defer s.store.mu.Unlock()
		writeJSON(w, 200, s.store.state.Nodes); return
	}
	var n Node
	json.NewDecoder(r.Body).Decode(&n)
	if n.Name == "" { writeJSON(w, 400, map[string]any{"error": "name required"}); return }
	n.ID = randHex(4); n.Token = randHex(16)
	s.store.mu.Lock()
	s.store.state.Nodes = append(s.store.state.Nodes, &n)
	s.store.audit("node added %s", n.Name); s.store.save(); s.store.mu.Unlock()
	writeJSON(w, 201, n)
}

func (s *Server) nodeByID(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimPrefix(r.URL.Path, "/api/nodes/")
	if r.Method != "DELETE" { writeJSON(w, 405, map[string]any{"error": "method"}); return }
	s.store.mu.Lock(); defer s.store.mu.Unlock()
	var keep []*Node
	for _, x := range s.store.state.Nodes { if x.ID != id { keep = append(keep, x) } }
	s.store.state.Nodes = keep; s.store.save()
	writeJSON(w, 200, map[string]any{"ok": true})
}

func (s *Server) nodeHeartbeat(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Token string `json:"token"`; Version string `json:"version"`
		CPU, MemPct, DiskPct float64
	}
	json.NewDecoder(r.Body).Decode(&in)
	s.store.mu.Lock(); defer s.store.mu.Unlock()
	for _, n := range s.store.state.Nodes {
		if n.Token == in.Token && in.Token != "" {
			n.LastSeen = time.Now().Format(time.RFC3339)
			n.IP = strings.Split(r.RemoteAddr, ":")[0]
			n.Version, n.CPU, n.MemPct, n.DiskPct = in.Version, in.CPU, in.MemPct, in.DiskPct
			s.store.save()
			writeJSON(w, 200, map[string]any{"ok": true}); return
		}
	}
	writeJSON(w, 401, map[string]any{"error": "bad node token"})
}

func (s *Server) customers(w http.ResponseWriter, r *http.Request) {
	if r.Method == "GET" {
		s.store.mu.Lock(); defer s.store.mu.Unlock()
		writeJSON(w, 200, s.store.state.Customers); return
	}
	var c Customer
	json.NewDecoder(r.Body).Decode(&c)
	if c.Name == "" { writeJSON(w, 400, map[string]any{"error": "name required"}); return }
	c.ID = randHex(4)
	s.store.mu.Lock()
	s.store.state.Customers = append(s.store.state.Customers, &c)
	s.store.audit("customer added %s", c.Name); s.store.save(); s.store.mu.Unlock()
	writeJSON(w, 201, c)
}

func (s *Server) customerByID(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimPrefix(r.URL.Path, "/api/customers/")
	s.store.mu.Lock()
	c := s.store.findCustomer(id)
	if c == nil { s.store.mu.Unlock(); writeJSON(w, 404, map[string]any{"error": "not found"}); return }
	if r.Method == "DELETE" {
		var keep []*Customer
		for _, x := range s.store.state.Customers { if x.ID != id { keep = append(keep, x) } }
		s.store.state.Customers = keep; s.store.save(); s.store.mu.Unlock()
		s.mgr.SyncAll()
		writeJSON(w, 200, map[string]any{"ok": true}); return
	}
	var in Customer
	json.NewDecoder(r.Body).Decode(&in)
	in.ID = id
	for i, x := range s.store.state.Customers { if x.ID == id { s.store.state.Customers[i] = &in } }
	s.store.save(); s.store.mu.Unlock()
	s.mgr.SyncAll()
	writeJSON(w, 200, in)
}

func (s *Server) backup(w http.ResponseWriter, r *http.Request) {
	var in struct{ Action, Password, Data string }
	json.NewDecoder(r.Body).Decode(&in)
	if in.Password == "" { writeJSON(w, 400, map[string]any{"error": "password required"}); return }
	if in.Action == "export" {
		s.store.mu.Lock()
		b, _ := json.Marshal(s.store.state)
		s.store.mu.Unlock()
		enc, err := encryptBackup(b, in.Password)
		if err != nil { writeJSON(w, 500, map[string]any{"error": err.Error()}); return }
		writeJSON(w, 200, map[string]any{"backup": enc}); return
	}
	plain, err := decryptBackup(in.Data, in.Password)
	if err != nil { writeJSON(w, 400, map[string]any{"error": "decrypt failed"}); return }
	var st State
	if json.Unmarshal(plain, &st) != nil { writeJSON(w, 400, map[string]any{"error": "bad state"}); return }
	s.store.mu.Lock(); s.store.state = &st; s.store.audit("backup restored"); s.store.save(); s.store.mu.Unlock()
	s.mgr.SyncAll()
	writeJSON(w, 200, map[string]any{"ok": true})
}

func (s *Server) settings(w http.ResponseWriter, r *http.Request) {
	if r.Method == "GET" {
		c := *s.store.cfg
		c.PassHash, c.PassSalt, c.Secret = "", "", ""
		writeJSON(w, 200, c); return
	}
	var in struct {
		NewPassword string `json:"new_password"`
		TelegramBot string `json:"telegram_bot_token"`
		TelegramChat string `json:"telegram_chat_id"`
		WebhookURL  string `json:"webhook_url"`
		UpdateURL   string `json:"update_url"`
	}
	json.NewDecoder(r.Body).Decode(&in)
	if in.NewPassword != "" {
		s.store.cfg.PassSalt, s.store.cfg.PassHash = hashPassword(in.NewPassword)
	}
	s.store.cfg.TelegramBot = in.TelegramBot
	s.store.cfg.TelegramChat = in.TelegramChat
	s.store.cfg.WebhookURL = in.WebhookURL
	s.store.cfg.UpdateURL = in.UpdateURL
	saveConfig(s.store.cfgPath, s.store.cfg)
	s.store.mu.Lock(); s.store.audit("settings updated"); s.store.save(); s.store.mu.Unlock()
	writeJSON(w, 200, map[string]any{"ok": true, "note": "telegram bot applies after restart"})
}
