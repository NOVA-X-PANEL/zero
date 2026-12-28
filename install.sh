#!/usr/bin/env bash
# zero installer — run as root, binary next to this script or ./zero
set -euo pipefail
BIN="${1:-./zero}"
install -m 0755 "$BIN" /usr/local/bin/zero
mkdir -p /etc/zero /var/lib/zero
if [ ! -f /etc/zero/config.json ]; then
  /usr/local/bin/zero init --listen 0.0.0.0:7788 --control 7789 | tee /etc/zero/admin.txt
  chmod 600 /etc/zero/admin.txt
fi
cat > /etc/systemd/system/zero.service <<'EOF'
[Unit]
Description=zero tunnel manager panel
After=network.target
[Service]
ExecStart=/usr/local/bin/zero serve --config /etc/zero/config.json
Restart=always
RestartSec=3
[Install]
WantedBy=multi-user.target
EOF
systemctl daemon-reload
systemctl enable --now zero
sleep 1
curl -s http://127.0.0.1:7788/api/health; echo
echo "zero panel: http://$(hostname -I | awk '{print $1}'):7788  (credentials: /etc/zero/admin.txt)"
