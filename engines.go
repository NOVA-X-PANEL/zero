package main

import (
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Manager runs/stops tunnel engines. Built-in engines: tcp, udp, reverse, cluster.
// External-binary engines (frp, backhaul, xray, wireguard, ssh, gre) generate
// config and supervise the process / interface when the binary exists.
type Manager struct {
	store *Store
	mu    sync.Mutex
	running map[string]*runner
	agents  map[string]*agentConn // reverse tunnel id -> agent
	agentMu sync.Mutex
}

type runner struct {
	closers []io.Closer
	procs   []*exec.Cmd
	sem     chan struct{}
	stop    chan struct{}
}

func NewManager(s *Store) *Manager {
	return &Manager{store: s, running: map[string]*runner{}, agents: map[string]*agentConn{}}
}

func (m *Manager) SyncAll() {
	m.store.mu.Lock()
	ts := make([]*Tunnel, len(m.store.state.Tunnels))
	copy(ts, m.store.state.Tunnels)
	m.store.mu.Unlock()
	for _, t := range ts { m.Sync(t) }
}

func (m *Manager) Sync(t *Tunnel) {
	m.mu.Lock()
	_, isRunning := m.running[t.ID]
	m.mu.Unlock()
	want := t.Enabled && m.customerOK(t)
	if want && !isRunning {
		if err := m.Start(t); err != nil {
			t.Status = "error"; t.LastErr = err.Error()
		} else {
			t.Status = "running"; t.LastErr = ""
		}
	} else if !want && isRunning {
		m.Stop(t.ID)
		t.Status = "stopped"
	} else if want && isRunning {
		t.Status = "running"
	} else {
		t.Status = "stopped"
	}
	m.store.mu.Lock(); m.store.save(); m.store.mu.Unlock()
}

func (m *Manager) customerOK(t *Tunnel) bool {
	if t.CustomerID == "" { return true }
	c := m.store.findCustomer(t.CustomerID)
	if c == nil { return true }
	if !c.Enabled { return false }
	if c.ExpiresAt != "" {
		if exp, err := time.Parse(time.RFC3339, c.ExpiresAt); err == nil && time.Now().After(exp) {
			return false
		}
	}
	if c.VolumeGB > 0 {
		var used int64
		for _, tt := range m.store.state.Tunnels {
			if tt.CustomerID == c.ID { used += tt.BytesIn + tt.BytesOut }
		}
		if float64(used) > c.VolumeGB*1024*1024*1024 { return false }
	}
	return true
}

func (m *Manager) Start(t *Tunnel) error {
	r := &runner{stop: make(chan struct{})}
	if t.MaxConns > 0 { r.sem = make(chan struct{}, t.MaxConns) }
	var err error
	switch t.Engine {
	case "tcp":
		err = m.startTCP(t, r, func() (string, error) {
			return net.JoinHostPort(t.TargetHost, strconv.Itoa(t.TargetPort)), nil
		})
	case "cluster":
		err = m.startCluster(t, r)
	case "udp":
		err = m.startUDP(t, r)
	case "reverse":
		// listener accepts users; traffic goes to connected agent
		err = m.startTCP(t, r, nil) // nil target => reverse dispatch
	case "gre":
		err = m.startGRE(t, r)
	case "frp", "backhaul", "xray", "wireguard", "ssh":
		err = m.startExternal(t, r)
	default:
		err = fmt.Errorf("unknown engine %q", t.Engine)
	}
	if err != nil {
		for _, c := range r.closers { c.Close() }
		return err
	}
	m.mu.Lock(); m.running[t.ID] = r; m.mu.Unlock()
	return nil
}

func (m *Manager) Stop(id string) {
	m.mu.Lock()
	r := m.running[id]
	delete(m.running, id)
	m.mu.Unlock()
	if r == nil { return }
	close(r.stop)
	for _, c := range r.closers { c.Close() }
	for _, p := range r.procs {
		if p.Process != nil { p.Process.Kill() }
	}
	// GRE cleanup
	m.store.mu.Lock()
	t := m.store.findTunnel(id)
	m.store.mu.Unlock()
	if t != nil && t.Engine == "gre" {
		exec.Command("ip", "link", "del", greName(t)).Run()
	}
}

func greName(t *Tunnel) string {
	n := "zero" + t.ID
	if len(n) > 15 { n = n[:15] }
	return n
}

// rate-limited copy with counters
func copyCount(dst io.Writer, src io.Reader, counter *int64, rateKB int) {
	buf := make([]byte, 32*1024)
	var windowStart time.Time
	var windowBytes int
	for {
		n, err := src.Read(buf)
		if n > 0 {
			if rateKB > 0 {
				now := time.Now()
				if now.Sub(windowStart) >= time.Second { windowStart = now; windowBytes = 0 }
				windowBytes += n
				if windowBytes > rateKB*1024 {
					time.Sleep(time.Until(windowStart.Add(time.Second)))
					windowStart = time.Now(); windowBytes = 0
				}
			}
			if _, werr := dst.Write(buf[:n]); werr != nil { return }
			atomic.AddInt64(counter, int64(n))
		}
		if err != nil { return }
	}
}

func (m *Manager) startTCP(t *Tunnel, r *runner, targetFn func() (string, error)) error {
	ln, err := net.Listen("tcp", fmt.Sprintf(":%d", t.ListenPort))
	if err != nil { return err }
	r.closers = append(r.closers, ln)
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil { return }
			go m.handleTCP(t, r, c, targetFn)
		}
	}()
	return nil
}

func (m *Manager) handleTCP(t *Tunnel, r *runner, c net.Conn, targetFn func() (string, error)) {
	defer c.Close()
	if r.sem != nil {
		select {
		case r.sem <- struct{}{}:
			defer func() { <-r.sem }()
		default:
			return
		}
	}
	atomic.AddInt64(&t.Conns, 1)
	var upstream net.Conn
	var err error
	if targetFn == nil { // reverse: ask agent to dial its local target
		upstream, err = m.dialViaAgent(t)
	} else {
		var addr string
		addr, err = targetFn()
		if err == nil {
			upstream, err = net.DialTimeout("tcp", addr, 10*time.Second)
		}
	}
	if err != nil { t.LastErr = err.Error(); return }
	defer upstream.Close()
	done := make(chan struct{}, 2)
	go func() { copyCount(upstream, c, &t.BytesIn, t.RateLimitKB); done <- struct{}{} }()
	go func() { copyCount(c, upstream, &t.BytesOut, t.RateLimitKB); done <- struct{}{} }()
	<-done
}

func (m *Manager) startCluster(t *Tunnel, r *runner) error {
	if len(t.Backends) == 0 { return fmt.Errorf("cluster needs backends") }
	var idx int64
	healthy := make([]bool, len(t.Backends))
	probe := func() {
		for i, b := range t.Backends {
			conn, err := net.DialTimeout("tcp", b, 3*time.Second)
			healthy[i] = err == nil
			if conn != nil { conn.Close() }
		}
		for i, b := range t.Backends {
			if healthy[i] { t.ActiveBackend = b; break }
		}
	}
	probe() // initial health before accepting traffic
	// health prober (autopilot/failover)
	go func() {
		for {
			select {
			case <-r.stop: return
			case <-time.After(5 * time.Second):
			}
			probe()
		}
	}()
	return m.startTCP(t, r, func() (string, error) {
		if t.Mode == "balance" {
			for tries := 0; tries < len(t.Backends); tries++ {
				i := int(atomic.AddInt64(&idx, 1)) % len(t.Backends)
				if healthy[i] { t.ActiveBackend = t.Backends[i]; return t.Backends[i], nil }
			}
		}
		for i, b := range t.Backends {
			if healthy[i] { t.ActiveBackend = b; return b, nil }
		}
		return "", fmt.Errorf("no healthy backend")
	})
}

func (m *Manager) startUDP(t *Tunnel, r *runner) error {
	pc, err := net.ListenPacket("udp", fmt.Sprintf(":%d", t.ListenPort))
	if err != nil { return err }
	r.closers = append(r.closers, pc)
	target := net.JoinHostPort(t.TargetHost, strconv.Itoa(t.TargetPort))
	type sess struct{ up net.Conn; last time.Time }
	var mu sync.Mutex
	sessions := map[string]*sess{}
	go func() {
		buf := make([]byte, 65535)
		for {
			n, addr, err := pc.ReadFrom(buf)
			if err != nil { return }
			mu.Lock()
			s := sessions[addr.String()]
			if s == nil {
				up, derr := net.Dial("udp", target)
				if derr != nil { mu.Unlock(); continue }
				s = &sess{up: up}
				sessions[addr.String()] = s
				atomic.AddInt64(&t.Conns, 1)
				go func(a net.Addr, up net.Conn) {
					b := make([]byte, 65535)
					for {
						up.SetReadDeadline(time.Now().Add(2 * time.Minute))
						m2, err := up.Read(b)
						if err != nil { return }
						pc.WriteTo(b[:m2], a)
						atomic.AddInt64(&t.BytesOut, int64(m2))
					}
				}(addr, up)
			}
			s.last = time.Now()
			mu.Unlock()
			s.up.Write(buf[:n])
			atomic.AddInt64(&t.BytesIn, int64(n))
		}
	}()
	return nil
}

func (m *Manager) startGRE(t *Tunnel, r *runner) error {
	if _, err := exec.LookPath("ip"); err != nil { return fmt.Errorf("iproute2 (ip) not found") }
	name := greName(t)
	local := t.Extra["local_ip"]
	inner := t.Extra["inner_ip"] // e.g. 10.77.0.1/30
	if t.RemoteHost == "" || inner == "" {
		return fmt.Errorf("gre needs remote_host and extra.inner_ip (e.g. 10.77.0.1/30)")
	}
	exec.Command("ip", "link", "del", name).Run()
	args := []string{"tunnel", "add", name, "mode", "gre", "remote", t.RemoteHost, "ttl", "255"}
	if local != "" { args = append(args, "local", local) }
	if out, err := exec.Command("ip", args...).CombinedOutput(); err != nil {
		return fmt.Errorf("ip tunnel add: %s", strings.TrimSpace(string(out)))
	}
	if out, err := exec.Command("ip", "addr", "add", inner, "dev", name).CombinedOutput(); err != nil {
		exec.Command("ip", "link", "del", name).Run()
		return fmt.Errorf("ip addr add: %s", strings.TrimSpace(string(out)))
	}
	if out, err := exec.Command("ip", "link", "set", name, "up").CombinedOutput(); err != nil {
		exec.Command("ip", "link", "del", name).Run()
		return fmt.Errorf("ip link up: %s", strings.TrimSpace(string(out)))
	}
	// optional port forwards over the GRE inner peer
	if t.ListenPort > 0 && t.TargetPort > 0 && t.TargetHost != "" {
		return m.startTCP(t, r, func() (string, error) {
			return net.JoinHostPort(t.TargetHost, strconv.Itoa(t.TargetPort)), nil
		})
	}
	return nil
}

// External engines: generate config, supervise binary if present.
func (m *Manager) startExternal(t *Tunnel, r *runner) error {
	dir := filepath.Join(m.store.cfg.DataDir, "engines", t.ID)
	os.MkdirAll(dir, 0700)
	var bin string
	var args []string
	var cfgName, cfgBody string
	switch t.Engine {
	case "frp":
		if t.Mode == "client" {
			bin = "frpc"; cfgName = "frpc.toml"
			cfgBody = fmt.Sprintf("serverAddr = %q\nserverPort = %d\nauth.token = %q\n\n[[proxies]]\nname = %q\ntype = \"tcp\"\nlocalIP = %q\nlocalPort = %d\nremotePort = %d\n",
				t.RemoteHost, atoiOr(t.Extra["server_port"], 7000), t.Token, t.Name, orDef(t.TargetHost, "127.0.0.1"), t.TargetPort, t.ListenPort)
		} else {
			bin = "frps"; cfgName = "frps.toml"
			cfgBody = fmt.Sprintf("bindPort = %d\nauth.token = %q\n", atoiOr(t.Extra["server_port"], 7000), t.Token)
		}
	case "backhaul":
		bin = "backhaul"; cfgName = "backhaul.toml"
		if t.Mode == "client" {
			cfgBody = fmt.Sprintf("[client]\nremote_addr = %q\ntransport = %q\ntoken = %q\nconnection_pool = 8\n", net.JoinHostPort(t.RemoteHost, strconv.Itoa(atoiOr(t.Extra["server_port"], 3080))), orDef(t.Extra["transport"], "tcpmux"), t.Token)
		} else {
			cfgBody = fmt.Sprintf("[server]\nbind_addr = \"0.0.0.0:%d\"\ntransport = %q\ntoken = %q\nports = [%q]\n", atoiOr(t.Extra["server_port"], 3080), orDef(t.Extra["transport"], "tcpmux"), t.Token, fmt.Sprintf("%d=%s:%d", t.ListenPort, orDef(t.TargetHost, "127.0.0.1"), t.TargetPort))
		}
	case "xray":
		bin = "xray"; cfgName = "xray.json"
		cfgBody = xrayConfig(t)
		args = []string{"run", "-c", filepath.Join(dir, cfgName)}
	case "wireguard":
		bin = "wg-quick"; cfgName = "wg0.conf"
		cfgBody = fmt.Sprintf("[Interface]\nPrivateKey = %s\nAddress = %s\nListenPort = %d\n\n[Peer]\nPublicKey = %s\nEndpoint = %s\nAllowedIPs = %s\nPersistentKeepalive = 25\n",
			t.Extra["private_key"], orDef(t.Extra["address"], "10.78.0.1/24"), t.ListenPort, t.Extra["peer_public_key"], t.RemoteHost, orDef(t.Extra["allowed_ips"], "10.78.0.0/24"))
		args = []string{"up", filepath.Join(dir, cfgName)}
	case "ssh":
		bin = "ssh"
		// ssh pool member: remote forward ListenPort -> target, via RemoteHost (user@host)
		args = []string{"-N", "-o", "StrictHostKeyChecking=accept-new", "-o", "ServerAliveInterval=15",
			"-R", fmt.Sprintf("0.0.0.0:%d:%s:%d", t.ListenPort, orDef(t.TargetHost, "127.0.0.1"), t.TargetPort), t.RemoteHost}
	}
	if cfgName != "" {
		os.WriteFile(filepath.Join(dir, cfgName), []byte(cfgBody), 0600)
		if t.Engine == "frp" || t.Engine == "backhaul" {
			args = []string{"-c", filepath.Join(dir, cfgName)}
		}
	}
	path, err := exec.LookPath(bin)
	if err != nil {
		if p := filepath.Join(m.store.cfg.DataDir, "bin", bin); fileExists(p) {
			path = p
		} else {
			return fmt.Errorf("%s binary not found (config generated at %s)", bin, filepath.Join(dir, cfgName))
		}
	}
	cmd := exec.Command(path, args...)
	logf, _ := os.OpenFile(filepath.Join(dir, "engine.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if logf != nil { cmd.Stdout = logf; cmd.Stderr = logf; r.closers = append(r.closers, logf) }
	if err := cmd.Start(); err != nil { return err }
	r.procs = append(r.procs, cmd)
	go cmd.Wait()
	return nil
}

func xrayConfig(t *Tunnel) string {
	uuid := orDef(t.Extra["uuid"], "00000000-0000-4000-8000-000000000001")
	if t.Mode == "client" {
		return fmt.Sprintf(`{"log":{"loglevel":"warning"},"inbounds":[{"port":%d,"protocol":"dokodemo-door","settings":{"address":%q,"port":%d,"network":"tcp"}}],"outbounds":[{"protocol":"vless","settings":{"vnext":[{"address":%q,"port":%d,"users":[{"id":%q,"encryption":"none","flow":"xtls-rprx-vision"}]}]},"streamSettings":{"network":"tcp","security":"reality","realitySettings":{"serverName":%q,"fingerprint":"chrome","publicKey":%q,"shortId":%q}}}]}]}`,
			t.ListenPort, orDef(t.TargetHost, "127.0.0.1"), t.TargetPort, t.RemoteHost, atoiOr(t.Extra["server_port"], 443), uuid, orDef(t.Extra["sni"], "www.microsoft.com"), t.Extra["public_key"], t.Extra["short_id"])
	}
	return fmt.Sprintf(`{"log":{"loglevel":"warning"},"inbounds":[{"port":%d,"protocol":"vless","settings":{"clients":[{"id":%q,"flow":"xtls-rprx-vision"}],"decryption":"none"},"streamSettings":{"network":"tcp","security":"reality","realitySettings":{"dest":%q,"serverNames":[%q],"privateKey":%q,"shortIds":[%q]}}}],"outbounds":[{"protocol":"freedom"}]}`,
		atoiOr(t.Extra["server_port"], 443), uuid, orDef(t.Extra["dest"], "www.microsoft.com:443"), orDef(t.Extra["sni"], "www.microsoft.com"), t.Extra["private_key"], t.Extra["short_id"])
}

func atoiOr(s string, def int) int { n, err := strconv.Atoi(s); if err != nil || n == 0 { return def }; return n }
func orDef(s, def string) string { if s == "" { return def }; return s }
func fileExists(p string) bool { _, err := os.Stat(p); return err == nil }

// Watchdog: every 15s re-sync tunnels (restart dead listeners, enforce customer expiry/volume).
func (m *Manager) Watchdog(notify func(string)) {
	for {
		time.Sleep(15 * time.Second)
		m.store.mu.Lock()
		ts := make([]*Tunnel, len(m.store.state.Tunnels))
		copy(ts, m.store.state.Tunnels)
		m.store.mu.Unlock()
		for _, t := range ts {
			before := t.Status
			m.Sync(t)
			if notify != nil && before == "running" && t.Status != "running" && t.Enabled {
				notify(fmt.Sprintf("zero: tunnel %s (%s) -> %s %s", t.Name, t.Engine, t.Status, t.LastErr))
			}
		}
	}
}
