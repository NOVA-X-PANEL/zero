package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func main() {
	if len(os.Args) < 2 { usage(); return }
	switch os.Args[1] {
	case "serve":
		fs := flag.NewFlagSet("serve", flag.ExitOnError)
		cfgPath := fs.String("config", "/etc/zero/config.json", "config path")
		fs.Parse(os.Args[2:])
		serve(*cfgPath)
	case "init":
		fs := flag.NewFlagSet("init", flag.ExitOnError)
		cfgPath := fs.String("config", "/etc/zero/config.json", "config path")
		listen := fs.String("listen", "0.0.0.0:7788", "panel listen")
		control := fs.Int("control", 7789, "agent control port")
		dataDir := fs.String("data", "/var/lib/zero", "data dir")
		pass := fs.String("password", "", "admin password (generated if empty)")
		fs.Parse(os.Args[2:])
		initConfig(*cfgPath, *listen, *control, *dataDir, *pass)
	case "agent":
		fs := flag.NewFlagSet("agent", flag.ExitOnError)
		hub := fs.String("hub", "", "hub host:controlport")
		tun := fs.String("tunnel", "", "tunnel id")
		token := fs.String("token", "", "tunnel token")
		target := fs.String("target", "127.0.0.1:8080", "local target host:port")
		fs.Parse(os.Args[2:])
		if *hub == "" || *tun == "" || *token == "" { fmt.Println("agent needs --hub --tunnel --token"); os.Exit(2) }
		if err := RunAgent(*hub, *tun, *token, *target); err != nil { fmt.Println(err); os.Exit(1) }
	case "node":
		fs := flag.NewFlagSet("node", flag.ExitOnError)
		panel := fs.String("panel", "", "panel base URL http://host:7788")
		token := fs.String("token", "", "node token")
		fs.Parse(os.Args[2:])
		nodeLoop(*panel, *token)
	case "status", "doctor":
		m := getMetrics()
		fmt.Printf("zero %s host=%s cpu=%.0f%% mem=%.0f%% (%d/%dMB) disk=%.0f%% free=%.1fGB load=%.2f uptime=%ds\n",
			m.Version, m.Hostname, m.CPU, m.MemPct, m.MemUsedMB, m.MemTotalMB, m.DiskPct, m.DiskFreeGB, m.Load1, m.UptimeSec)
		for _, bin := range []string{"ip", "frps", "frpc", "backhaul", "xray", "wg-quick", "ssh", "ping"} {
			p := "missing"
			if _, err := lookPath(bin); err == nil { p = "ok" }
			fmt.Printf("  %-10s %s\n", bin, p)
		}
	case "passwd":
		fs := flag.NewFlagSet("passwd", flag.ExitOnError)
		cfgPath := fs.String("config", "/etc/zero/config.json", "config path")
		fs.Parse(os.Args[2:])
		cfg, err := loadConfig(*cfgPath)
		if err != nil { fmt.Println(err); os.Exit(1) }
		pw := randHex(9)
		if fs.NArg() > 0 { pw = fs.Arg(0) }
		cfg.PassSalt, cfg.PassHash = hashPassword(pw)
		cfg.Secret = randHex(32)
		saveConfig(*cfgPath, cfg)
		fmt.Printf("new admin password: %s\n(restart zero to apply)\n", pw)
	case "update":
		fs := flag.NewFlagSet("update", flag.ExitOnError)
		url := fs.String("url", "", "new binary URL")
		sha := fs.String("sha256", "", "expected sha256")
		fs.Parse(os.Args[2:])
		if err := selfUpdate(*url, *sha); err != nil { fmt.Println("update failed:", err); os.Exit(1) }
		fmt.Println("updated; restart the service")
	case "version":
		fmt.Println("zero", Version)
	default:
		usage()
	}
}

func usage() {
	fmt.Println(`zero — own tunnel manager (all features open, no license)
usage:
  zero serve  [--config /etc/zero/config.json]
  zero init   [--listen 0.0.0.0:7788] [--control 7789] [--password PW]
  zero agent  --hub HOST:7789 --tunnel ID --token TOKEN --target 127.0.0.1:8080
  zero node   --panel http://HOST:7788 --token TOKEN
  zero status | doctor | passwd [PW] | update --url URL --sha256 HEX | version`)
}

func lookPath(bin string) (string, error) {
	for _, d := range strings.Split(os.Getenv("PATH"), ":") {
		p := filepath.Join(d, bin)
		if st, err := os.Stat(p); err == nil && !st.IsDir() { return p, nil }
	}
	return "", fmt.Errorf("not found")
}

func initConfig(cfgPath, listen string, control int, dataDir, pass string) {
	if _, err := os.Stat(cfgPath); err == nil {
		fmt.Println("config already exists:", cfgPath)
		return
	}
	generated := false
	if pass == "" { pass = randHex(9); generated = true }
	salt, hash := hashPassword(pass)
	cfg := &Config{Listen: listen, ControlPort: control, DataDir: dataDir, AdminUser: "admin",
		PassSalt: salt, PassHash: hash, Secret: randHex(32)}
	if err := saveConfig(cfgPath, cfg); err != nil { fmt.Println(err); os.Exit(1) }
	os.MkdirAll(dataDir, 0700)
	fmt.Printf("zero initialized\n  panel:   http://<server-ip>%s\n  control: %d\n  user:    admin\n", listen[strings.LastIndex(listen, ":"):], control)
	if generated { fmt.Printf("  password: %s\n", pass) }
}

func serve(cfgPath string) {
	cfg, err := loadConfig(cfgPath)
	if err != nil { fmt.Println("config:", err, "— run: zero init"); os.Exit(1) }
	store := &Store{cfg: cfg, cfgPath: cfgPath}
	store.loadState()
	mgr := NewManager(store)
	srv := &Server{store: store, mgr: mgr}
	go func() {
		if err := mgr.ServeControl(cfg.ControlPort); err != nil {
			fmt.Println("control port:", err)
		}
	}()
	mgr.SyncAll()
	go mgr.Watchdog(func(msg string) { notify(cfg, msg) })
	go RunTelegramBot(cfg, store, mgr)
	fmt.Printf("zero %s panel on %s (control %d)\n", Version, cfg.Listen, cfg.ControlPort)
	server := &http.Server{Addr: cfg.Listen, Handler: srv.Handler(), ReadHeaderTimeout: 10 * time.Second}
	if err := server.ListenAndServe(); err != nil { fmt.Println(err); os.Exit(1) }
}

func nodeLoop(panel, token string) {
	if panel == "" || token == "" { fmt.Println("node needs --panel --token"); os.Exit(2) }
	for {
		m := getMetrics()
		body, _ := json.Marshal(map[string]any{"token": token, "version": Version,
			"CPU": m.CPU, "MemPct": m.MemPct, "DiskPct": m.DiskPct})
		resp, err := http.Post(strings.TrimSuffix(panel, "/")+"/api/node/heartbeat", "application/json", bytes.NewReader(body))
		if err != nil {
			fmt.Println("heartbeat:", err)
		} else {
			resp.Body.Close()
			fmt.Println("heartbeat", resp.Status)
		}
		time.Sleep(30 * time.Second)
	}
}

func selfUpdate(url, wantSHA string) error {
	if url == "" { return fmt.Errorf("--url required") }
	resp, err := http.Get(url)
	if err != nil { return err }
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil { return err }
	sum := sha256.Sum256(data)
	got := hex.EncodeToString(sum[:])
	if wantSHA != "" && got != wantSHA { return fmt.Errorf("sha256 mismatch: %s", got) }
	self, err := os.Executable()
	if err != nil { return err }
	tmp := self + ".new"
	if err := os.WriteFile(tmp, data, 0755); err != nil { return err }
	os.Rename(self, self+".bak")
	return os.Rename(tmp, self)
}
