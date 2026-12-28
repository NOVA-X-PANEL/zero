package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"net"
	"strings"
	"sync"
	"time"
)

// Reverse engine: an agent on the foreign server dials out to the hub control
// port, authenticates with the tunnel token, and waits. When a user connects
// to the tunnel's public port on the hub, the hub asks the agent (over the
// control connection) to open a fresh data connection; the agent dials its
// local target and the hub splices user <-> data connection.

type agentConn struct {
	conn net.Conn
	wmu  sync.Mutex
	pending map[string]chan net.Conn
	pmu  sync.Mutex
}

func (m *Manager) ServeControl(port int) error {
	ln, err := net.Listen("tcp", fmt.Sprintf(":%d", port))
	if err != nil { return err }
	for {
		c, err := ln.Accept()
		if err != nil { return err }
		go m.handleControl(c)
	}
}

type helloMsg struct {
	Type     string `json:"type"` // agent | data
	TunnelID string `json:"tunnel_id"`
	Token    string `json:"token"`
	StreamID string `json:"stream_id,omitempty"`
	Name     string `json:"name,omitempty"`
}

func (m *Manager) handleControl(c net.Conn) {
	c.SetDeadline(time.Now().Add(15 * time.Second))
	br := bufio.NewReader(c)
	line, err := br.ReadString('\n')
	if err != nil { c.Close(); return }
	var h helloMsg
	if json.Unmarshal([]byte(line), &h) != nil { c.Close(); return }
	m.store.mu.Lock()
	t := m.store.findTunnel(h.TunnelID)
	m.store.mu.Unlock()
	if t == nil || t.Engine != "reverse" || t.Token == "" || h.Token != t.Token {
		c.Write([]byte(`{"ok":false,"error":"bad token"}` + "\n"))
		c.Close(); return
	}
	c.SetDeadline(time.Time{})
	if h.Type == "data" {
		m.agentMu.Lock()
		ag := m.agents[h.TunnelID]
		m.agentMu.Unlock()
		if ag == nil { c.Close(); return }
		ag.pmu.Lock()
		ch := ag.pending[h.StreamID]
		delete(ag.pending, h.StreamID)
		ag.pmu.Unlock()
		if ch == nil { c.Close(); return }
		ch <- &bufferedConn{Conn: c, r: br}
		return
	}
	// agent control connection
	ag := &agentConn{conn: c, pending: map[string]chan net.Conn{}}
	m.agentMu.Lock()
	if old := m.agents[h.TunnelID]; old != nil { old.conn.Close() }
	m.agents[h.TunnelID] = ag
	m.agentMu.Unlock()
	c.Write([]byte(`{"ok":true}` + "\n"))
	t.LastErr = ""
	// read pings until disconnect
	for {
		c.SetReadDeadline(time.Now().Add(90 * time.Second))
		if _, err := br.ReadString('\n'); err != nil { break }
	}
	m.agentMu.Lock()
	if m.agents[h.TunnelID] == ag { delete(m.agents, h.TunnelID) }
	m.agentMu.Unlock()
	c.Close()
}

type bufferedConn struct {
	net.Conn
	r *bufio.Reader
}
func (b *bufferedConn) Read(p []byte) (int, error) { return b.r.Read(p) }

func (m *Manager) dialViaAgent(t *Tunnel) (net.Conn, error) {
	m.agentMu.Lock()
	ag := m.agents[t.ID]
	m.agentMu.Unlock()
	if ag == nil { return nil, fmt.Errorf("agent not connected") }
	sid := randHex(8)
	ch := make(chan net.Conn, 1)
	ag.pmu.Lock(); ag.pending[sid] = ch; ag.pmu.Unlock()
	ag.wmu.Lock()
	_, err := fmt.Fprintf(ag.conn, `{"type":"dial","stream_id":%q}`+"\n", sid)
	ag.wmu.Unlock()
	if err != nil { return nil, err }
	select {
	case c := <-ch:
		return c, nil
	case <-time.After(15 * time.Second):
		ag.pmu.Lock(); delete(ag.pending, sid); ag.pmu.Unlock()
		return nil, fmt.Errorf("agent dial timeout")
	}
}

func (m *Manager) AgentOnline(id string) bool {
	m.agentMu.Lock(); defer m.agentMu.Unlock()
	return m.agents[id] != nil
}

// ---- agent side (runs on foreign server): zero agent --hub host:port --tunnel ID --token T --target host:port
func RunAgent(hub, tunnelID, token, target string) error {
	for {
		err := agentSession(hub, tunnelID, token, target)
		fmt.Printf("zero agent: %v — reconnecting in 5s\n", err)
		time.Sleep(5 * time.Second)
	}
}

func agentSession(hub, tunnelID, token, target string) error {
	c, err := net.DialTimeout("tcp", hub, 15*time.Second)
	if err != nil { return err }
	defer c.Close()
	hello, _ := json.Marshal(helloMsg{Type: "agent", TunnelID: tunnelID, Token: token})
	fmt.Fprintf(c, "%s\n", hello)
	br := bufio.NewReader(c)
	c.SetReadDeadline(time.Now().Add(15 * time.Second))
	line, err := br.ReadString('\n')
	if err != nil { return err }
	if !strings.Contains(line, `"ok":true`) { return fmt.Errorf("hub rejected: %s", strings.TrimSpace(line)) }
	fmt.Printf("zero agent: connected to %s, forwarding to %s\n", hub, target)
	// ping loop
	go func() {
		for {
			time.Sleep(30 * time.Second)
			if _, err := fmt.Fprintf(c, `{"type":"ping"}`+"\n"); err != nil { return }
		}
	}()
	for {
		c.SetReadDeadline(time.Now().Add(120 * time.Second))
		line, err := br.ReadString('\n')
		if err != nil { return err }
		var msg struct {
			Type     string `json:"type"`
			StreamID string `json:"stream_id"`
		}
		if json.Unmarshal([]byte(line), &msg) != nil || msg.Type != "dial" { continue }
		go func(sid string) {
			data, err := net.DialTimeout("tcp", hub, 15*time.Second)
			if err != nil { return }
			h, _ := json.Marshal(helloMsg{Type: "data", TunnelID: tunnelID, Token: token, StreamID: sid})
			fmt.Fprintf(data, "%s\n", h)
			local, err := net.DialTimeout("tcp", target, 10*time.Second)
			if err != nil { data.Close(); return }
			done := make(chan struct{}, 2)
			go func() { copyCount(local, data, new(int64), 0); done <- struct{}{} }()
			go func() { copyCount(data, local, new(int64), 0); done <- struct{}{} }()
			<-done
			data.Close(); local.Close()
		}(msg.StreamID)
	}
}
