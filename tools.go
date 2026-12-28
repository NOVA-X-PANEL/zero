package main

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"
)

type Metrics struct {
	Hostname string  `json:"hostname"`
	Version  string  `json:"version"`
	UptimeSec int64  `json:"uptime_sec"`
	CPU      float64 `json:"cpu_pct"`
	MemPct   float64 `json:"mem_pct"`
	MemUsedMB int64  `json:"mem_used_mb"`
	MemTotalMB int64 `json:"mem_total_mb"`
	DiskPct  float64 `json:"disk_pct"`
	DiskFreeGB float64 `json:"disk_free_gb"`
	Load1    float64 `json:"load1"`
	Goroutines int   `json:"goroutines"`
}

var startTime = time.Now()
var lastCPU [2]uint64

func readCPU() (idle, total uint64) {
	b, err := os.ReadFile("/proc/stat")
	if err != nil { return }
	f := strings.Fields(strings.Split(string(b), "\n")[0])
	for i, s := range f[1:] {
		v, _ := strconv.ParseUint(s, 10, 64)
		total += v
		if i == 3 || i == 4 { idle += v }
	}
	return
}

func getMetrics() Metrics {
	m := Metrics{Version: Version, UptimeSec: int64(time.Since(startTime).Seconds()), Goroutines: runtime.NumGoroutine()}
	m.Hostname, _ = os.Hostname()
	idle, total := readCPU()
	if lastCPU[1] > 0 && total > lastCPU[1] {
		dt := float64(total - lastCPU[1])
		di := float64(idle - lastCPU[0])
		m.CPU = 100 * (1 - di/dt)
	}
	lastCPU = [2]uint64{idle, total}
	if b, err := os.ReadFile("/proc/meminfo"); err == nil {
		var totalKB, availKB int64
		for _, line := range strings.Split(string(b), "\n") {
			f := strings.Fields(line)
			if len(f) >= 2 {
				v, _ := strconv.ParseInt(f[1], 10, 64)
				if f[0] == "MemTotal:" { totalKB = v }
				if f[0] == "MemAvailable:" { availKB = v }
			}
		}
		if totalKB > 0 {
			m.MemTotalMB = totalKB / 1024
			m.MemUsedMB = (totalKB - availKB) / 1024
			m.MemPct = 100 * float64(totalKB-availKB) / float64(totalKB)
		}
	}
	var st syscall.Statfs_t
	if syscall.Statfs("/", &st) == nil {
		total := float64(st.Blocks) * float64(st.Bsize)
		free := float64(st.Bavail) * float64(st.Bsize)
		m.DiskPct = 100 * (1 - free/total)
		m.DiskFreeGB = free / 1e9
	}
	if b, err := os.ReadFile("/proc/loadavg"); err == nil {
		f := strings.Fields(string(b))
		if len(f) > 0 { m.Load1, _ = strconv.ParseFloat(f[0], 64) }
	}
	return m
}

type PathResult struct {
	Target string  `json:"target"`
	OK     bool    `json:"ok"`
	MS     float64 `json:"ms"`
	Error  string  `json:"error,omitempty"`
}

// PathTest measures TCP connect latency to each host:port (3 tries, best).
func PathTest(targets []string) []PathResult {
	out := make([]PathResult, 0, len(targets))
	for _, tg := range targets {
		tg = strings.TrimSpace(tg)
		if tg == "" { continue }
		if !strings.Contains(tg, ":") { tg += ":443" }
		r := PathResult{Target: tg, MS: -1}
		for i := 0; i < 3; i++ {
			t0 := time.Now()
			c, err := net.DialTimeout("tcp", tg, 5*time.Second)
			if err != nil { r.Error = err.Error(); continue }
			c.Close()
			ms := float64(time.Since(t0).Microseconds()) / 1000
			if r.MS < 0 || ms < r.MS { r.MS = ms }
			r.OK = true; r.Error = ""
		}
		out = append(out, r)
	}
	return out
}

func Diagnostics(host string) map[string]any {
	res := map[string]any{"host": host, "time": time.Now().Format(time.RFC3339)}
	if ips, err := net.LookupHost(host); err == nil {
		res["dns"] = ips
	} else {
		res["dns_error"] = err.Error()
	}
	if out, err := exec.Command("ping", "-c", "3", "-W", "2", host).CombinedOutput(); err == nil {
		res["ping"] = strings.TrimSpace(string(out))
	} else {
		res["ping_error"] = strings.TrimSpace(string(out))
	}
	if out, err := exec.Command("traceroute", "-m", "12", "-w", "2", host).CombinedOutput(); err == nil {
		res["traceroute"] = strings.TrimSpace(string(out))
	}
	res["metrics"] = getMetrics()
	return res
}

// Benchmark: download N MB from a URL and report Mbps.
func Benchmark(url string, maxMB int) map[string]any {
	if url == "" { url = "https://speed.cloudflare.com/__down?bytes=10000000" }
	if maxMB <= 0 { maxMB = 10 }
	client := &http.Client{Timeout: 60 * time.Second}
	t0 := time.Now()
	resp, err := client.Get(url)
	if err != nil { return map[string]any{"ok": false, "error": err.Error()} }
	defer resp.Body.Close()
	n, _ := io.Copy(io.Discard, io.LimitReader(resp.Body, int64(maxMB)*1024*1024))
	sec := time.Since(t0).Seconds()
	return map[string]any{"ok": true, "bytes": n, "seconds": sec, "mbps": float64(n) * 8 / sec / 1e6, "url": url}
}

// Encrypted backup (AES-256-GCM, PBKDF2 key).
func encryptBackup(plain []byte, password string) (string, error) {
	salt := make([]byte, 16); rand.Read(salt)
	key := pbkdf2([]byte(password), salt, 120000, 32)
	block, err := aes.NewCipher(key)
	if err != nil { return "", err }
	gcm, err := cipher.NewGCM(block)
	if err != nil { return "", err }
	nonce := make([]byte, gcm.NonceSize()); rand.Read(nonce)
	ct := gcm.Seal(nil, nonce, plain, nil)
	blob := append(append(salt, nonce...), ct...)
	return base64.StdEncoding.EncodeToString(blob), nil
}

func decryptBackup(enc, password string) ([]byte, error) {
	blob, err := base64.StdEncoding.DecodeString(enc)
	if err != nil || len(blob) < 28 { return nil, fmt.Errorf("bad backup") }
	salt, nonce, ct := blob[:16], blob[16:28], blob[28:]
	key := pbkdf2([]byte(password), salt, 120000, 32)
	block, _ := aes.NewCipher(key)
	gcm, _ := cipher.NewGCM(block)
	return gcm.Open(nil, nonce, ct, nil)
}

func notify(cfg *Config, msg string) {
	if cfg.WebhookURL != "" {
		body, _ := json.Marshal(map[string]string{"text": msg})
		go http.Post(cfg.WebhookURL, "application/json", bytes.NewReader(body))
	}
	if cfg.TelegramBot != "" && cfg.TelegramChat != "" {
		go telegramSend(cfg.TelegramBot, cfg.TelegramChat, msg)
	}
}

func telegramSend(token, chat, msg string) {
	body, _ := json.Marshal(map[string]string{"chat_id": chat, "text": msg})
	http.Post("https://api.telegram.org/bot"+token+"/sendMessage", "application/json", bytes.NewReader(body))
}

// Telegram bot long-polling: /status /tunnels /metrics (only configured chat).
func RunTelegramBot(cfg *Config, store *Store, mgr *Manager) {
	if cfg.TelegramBot == "" { return }
	offset := 0
	client := &http.Client{Timeout: 40 * time.Second}
	for {
		url := fmt.Sprintf("https://api.telegram.org/bot%s/getUpdates?timeout=30&offset=%d", cfg.TelegramBot, offset)
		resp, err := client.Get(url)
		if err != nil { time.Sleep(10 * time.Second); continue }
		var upd struct {
			Result []struct {
				UpdateID int `json:"update_id"`
				Message  struct {
					Text string `json:"text"`
					Chat struct{ ID int64 `json:"id"` } `json:"chat"`
				} `json:"message"`
			} `json:"result"`
		}
		json.NewDecoder(resp.Body).Decode(&upd)
		resp.Body.Close()
		for _, u := range upd.Result {
			offset = u.UpdateID + 1
			chatID := strconv.FormatInt(u.Message.Chat.ID, 10)
			if cfg.TelegramChat != "" && chatID != cfg.TelegramChat { continue }
			switch strings.Fields(u.Message.Text + " ")[0] {
			case "/status", "/metrics":
				m := getMetrics()
				telegramSend(cfg.TelegramBot, chatID, fmt.Sprintf("zero %s | cpu %.0f%% mem %.0f%% disk %.0f%% load %.2f", m.Version, m.CPU, m.MemPct, m.DiskPct, m.Load1))
			case "/tunnels":
				store.mu.Lock()
				var lines []string
				for _, t := range store.state.Tunnels {
					lines = append(lines, fmt.Sprintf("%s [%s] :%d %s", t.Name, t.Engine, t.ListenPort, t.Status))
				}
				store.mu.Unlock()
				if len(lines) == 0 { lines = []string{"no tunnels"} }
				telegramSend(cfg.TelegramBot, chatID, strings.Join(lines, "\n"))
			}
		}
	}
}
