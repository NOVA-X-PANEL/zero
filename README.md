# zero

Own tunnel-manager panel, built from scratch (clean-room, original code).
All features open — no license system, no feature gating.

## Features
- Web panel (single Go binary, embedded Persian RTL UI) + REST API + CLI
- Engines: TCP forward, UDP forward, reverse agent tunnel (foreign server dials out),
  cluster failover/balance with health probing (autopilot), GRE + forward,
  FRP, Backhaul, Xray VLESS+Reality, SSH pool member, WireGuard
  (external engines generate config and supervise the binary when present)
- Multi-node registry with heartbeat metrics
- Customers/plans: expiry + volume limits enforced by watchdog
- Per-tunnel rate limit, max connections, traffic counters
- Path test, diagnostics (DNS/ping/traceroute/metrics), download benchmark
- Encrypted backup/restore (AES-256-GCM), audit log
- Telegram bot (/status /tunnels) + webhook alerts, self-update with SHA-256

## Quick start
```bash
go build -o zero .
sudo ./install.sh ./zero        # panel :7788, agent control :7789
# foreign server reverse agent:
./zero agent --hub HUB_IP:7789 --tunnel TUNNEL_ID --token TOKEN --target 127.0.0.1:8080
```
