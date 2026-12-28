package main

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

const Version = "0.1.0"

type Config struct {
	Listen      string `json:"listen"`       // panel listen, e.g. 0.0.0.0:7788
	ControlPort int    `json:"control_port"` // reverse-agent control port
	DataDir     string `json:"data_dir"`
	AdminUser   string `json:"admin_user"`
	PassSalt    string `json:"pass_salt"`
	PassHash    string `json:"pass_hash"`
	Secret      string `json:"secret"` // session signing
	TelegramBot string `json:"telegram_bot_token,omitempty"`
	TelegramChat string `json:"telegram_chat_id,omitempty"`
	UpdateURL   string `json:"update_url,omitempty"`
	WebhookURL  string `json:"webhook_url,omitempty"`
}

type Tunnel struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Engine      string   `json:"engine"` // tcp, udp, reverse, cluster, gre, frp, backhaul, xray, ssh, wireguard
	Enabled     bool     `json:"enabled"`
	ListenPort  int      `json:"listen_port"`
	TargetHost  string   `json:"target_host,omitempty"`
	TargetPort  int      `json:"target_port,omitempty"`
	Backends    []string `json:"backends,omitempty"` // cluster: host:port list
	Mode        string   `json:"mode,omitempty"`     // cluster: failover|balance ; frp: server|client ; etc
	RemoteHost  string   `json:"remote_host,omitempty"`
	Token       string   `json:"token,omitempty"` // reverse agent / frp / backhaul token
	RateLimitKB int      `json:"rate_limit_kb,omitempty"`
	MaxConns    int      `json:"max_conns,omitempty"`
	CustomerID  string   `json:"customer_id,omitempty"`
	Extra       map[string]string `json:"extra,omitempty"`
	CreatedAt   string   `json:"created_at"`

	// runtime (not persisted meaningfully)
	Status  string `json:"status"`
	LastErr string `json:"last_err,omitempty"`
	BytesIn  int64 `json:"bytes_in"`
	BytesOut int64 `json:"bytes_out"`
	Conns    int64 `json:"conns"`
	ActiveBackend string `json:"active_backend,omitempty"`
}

type Node struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Token    string `json:"token"`
	LastSeen string `json:"last_seen,omitempty"`
	IP       string `json:"ip,omitempty"`
	Version  string `json:"version,omitempty"`
	CPU      float64 `json:"cpu,omitempty"`
	MemPct   float64 `json:"mem_pct,omitempty"`
	DiskPct  float64 `json:"disk_pct,omitempty"`
}

type Customer struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Plan      string `json:"plan,omitempty"`
	ExpiresAt string `json:"expires_at,omitempty"` // RFC3339
	VolumeGB  float64 `json:"volume_gb,omitempty"`
	Enabled   bool   `json:"enabled"`
	Note      string `json:"note,omitempty"`
}

type AuditEntry struct {
	Time string `json:"time"`
	What string `json:"what"`
}

type State struct {
	Tunnels   []*Tunnel    `json:"tunnels"`
	Nodes     []*Node      `json:"nodes"`
	Customers []*Customer  `json:"customers"`
	Audit     []AuditEntry `json:"audit"`
}

type Store struct {
	mu    sync.Mutex
	cfg   *Config
	cfgPath string
	state *State
}

func randHex(n int) string {
	b := make([]byte, n)
	rand.Read(b)
	return hex.EncodeToString(b)
}

func pbkdf2(password, salt []byte, iter, keyLen int) []byte {
	hLen := 32
	numBlocks := (keyLen + hLen - 1) / hLen
	var dk []byte
	for block := 1; block <= numBlocks; block++ {
		mac := hmac.New(sha256.New, password)
		mac.Write(salt)
		mac.Write([]byte{byte(block >> 24), byte(block >> 16), byte(block >> 8), byte(block)})
		u := mac.Sum(nil)
		t := make([]byte, len(u))
		copy(t, u)
		for i := 1; i < iter; i++ {
			mac = hmac.New(sha256.New, password)
			mac.Write(u)
			u = mac.Sum(nil)
			for j := range t { t[j] ^= u[j] }
		}
		dk = append(dk, t...)
	}
	return dk[:keyLen]
}

func hashPassword(pw string) (salt, hash string) {
	s := make([]byte, 16)
	rand.Read(s)
	h := pbkdf2([]byte(pw), s, 120000, 32)
	return hex.EncodeToString(s), hex.EncodeToString(h)
}

func checkPassword(pw, saltHex, hashHex string) bool {
	s, err1 := hex.DecodeString(saltHex)
	want, err2 := hex.DecodeString(hashHex)
	if err1 != nil || err2 != nil { return false }
	got := pbkdf2([]byte(pw), s, 120000, 32)
	return hmac.Equal(got, want)
}

func loadConfig(path string) (*Config, error) {
	b, err := os.ReadFile(path)
	if err != nil { return nil, err }
	var c Config
	if err := json.Unmarshal(b, &c); err != nil { return nil, err }
	if c.Listen == "" { c.Listen = "0.0.0.0:7788" }
	if c.ControlPort == 0 { c.ControlPort = 7789 }
	if c.DataDir == "" { c.DataDir = "/var/lib/zero" }
	if c.AdminUser == "" { c.AdminUser = "admin" }
	return &c, nil
}

func saveConfig(path string, c *Config) error {
	b, _ := json.MarshalIndent(c, "", "  ")
	os.MkdirAll(filepath.Dir(path), 0700)
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0600); err != nil { return err }
	return os.Rename(tmp, path)
}

func (s *Store) statePath() string { return filepath.Join(s.cfg.DataDir, "state.json") }

func (s *Store) loadState() {
	s.state = &State{}
	b, err := os.ReadFile(s.statePath())
	if err == nil { json.Unmarshal(b, s.state) }
	if s.state.Tunnels == nil { s.state.Tunnels = []*Tunnel{} }
	if s.state.Nodes == nil { s.state.Nodes = []*Node{} }
	if s.state.Customers == nil { s.state.Customers = []*Customer{} }
}

func (s *Store) save() {
	os.MkdirAll(s.cfg.DataDir, 0700)
	b, _ := json.MarshalIndent(s.state, "", "  ")
	tmp := s.statePath() + ".tmp"
	os.WriteFile(tmp, b, 0600)
	os.Rename(tmp, s.statePath())
}

func (s *Store) audit(format string, args ...any) {
	s.state.Audit = append([]AuditEntry{{Time: time.Now().Format(time.RFC3339), What: fmt.Sprintf(format, args...)}}, s.state.Audit...)
	if len(s.state.Audit) > 300 { s.state.Audit = s.state.Audit[:300] }
}

func (s *Store) findTunnel(id string) *Tunnel {
	for _, t := range s.state.Tunnels { if t.ID == id { return t } }
	return nil
}
func (s *Store) findCustomer(id string) *Customer {
	for _, c := range s.state.Customers { if c.ID == id { return c } }
	return nil
}
