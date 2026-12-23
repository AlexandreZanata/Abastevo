#!/bin/bash
# link.sh PEER : private link to the other Abastevo server, TLS 1.3 with a pre-shared key over TCP. Runs as root.
# Reads the services from /etc/abastevo-link/services: "offer NAME PORT TARGET" and "use NAME PORT LISTEN".
# The key /etc/abastevo-link/key must be equal on both servers. Ports are open to PEER only.
set -euo pipefail
PEER=$1; D=/etc/abastevo-link; [ -s $D/key ] && [ -s $D/services ]
command -v stunnel4 >/dev/null || NEEDRESTART_SUSPEND=1 DEBIAN_FRONTEND=noninteractive apt-get -qq -y install stunnel4 >/dev/null 2>&1
umask 077; new=$(mktemp $D/stunnel.XXXXXX)
{ cat <<C
; written by link.sh
foreground = yes
pid =
syslog = no
debug = 4
setuid = stunnel4
setgid = stunnel4
sslVersionMin = TLSv1.3
ciphersuites = TLS_AES_128_GCM_SHA256
PSKsecrets = $D/key
socket = l:TCP_NODELAY=1
socket = r:TCP_NODELAY=1
socket = l:SO_KEEPALIVE=1
socket = r:SO_KEEPALIVE=1
socket = l:TCP_KEEPIDLE=15
socket = r:TCP_KEEPIDLE=15
socket = l:TCP_KEEPINTVL=5
socket = r:TCP_KEEPINTVL=5
socket = l:TCP_KEEPCNT=3
socket = r:TCP_KEEPCNT=3
TIMEOUTconnect = 3
TIMEOUTidle = 86400
C
while read -r kind name port addr; do case "$kind" in
  offer) printf '\n[%s]\naccept = %s\nconnect = %s\nciphers = PSK\n' "$name" "$port" "$addr";;
  use) printf '\n[%s]\nclient = yes\naccept = %s\nconnect = %s:%s\nciphers = PSK\n' "$name" "$addr" "$PEER" "$port";;
esac; done < $D/services; } > "$new"
chmod 600 "$new"; mv "$new" $D/stunnel.conf
cat > /etc/systemd/system/abastevo-link.service <<U
[Unit]
Description=Abastevo link to the other server
After=network-online.target k3s.service
Wants=network-online.target
StartLimitIntervalSec=0
[Service]
ExecStart=/usr/bin/stunnel4 $D/stunnel.conf
Restart=always
RestartSec=2
PrivateTmp=yes
ProtectHome=yes
ProtectSystem=strict
NoNewPrivileges=no
LimitNOFILE=65536
[Install]
WantedBy=multi-user.target
U
{ ufw status numbered | grep 'abastevo link' || true; } | sed -E 's/^\[ *([0-9]+)\].*/\1/' | sort -rn | while read -r n; do ufw --force delete "$n" >/dev/null; done
while read -r kind name port _; do [ "$kind" = offer ] && ufw allow proto tcp from "$PEER" to any port "$port" comment "abastevo link $name" >/dev/null; done < $D/services || true
systemctl daemon-reload; systemctl enable -q abastevo-link; systemctl restart abastevo-link; sleep 1; systemctl is-active abastevo-link
