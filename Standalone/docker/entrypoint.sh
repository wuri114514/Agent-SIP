#!/bin/bash
# 容器入口：准备数据目录 → 启动 voicebridge
set -euo pipefail

ETC=/etc/agentsip
APP=/opt/agentsip
WEB=${AGENTSIP_WEB:-0.0.0.0:8080}

log() { printf '\033[1;34m[agentsip]\033[0m %s\n' "$*"; }

# ---------- 数据目录 ----------
mkdir -p "$ETC/tls" "$ETC/backups" "$APP/models" /var/lib/agentsip
chown -R agentsip:agentsip "$ETC" "$APP/models" /var/lib/agentsip

if [ ! -f "$ETC/config.json" ]; then
    cp /usr/share/agentsip/config.example.json "$ETC/config.json"
    chown agentsip:agentsip "$ETC/config.json"
    log "首次启动：已生成默认配置 $ETC/config.json（请在控制台填服务商 Key）"
fi

# ---------- voicebridge ----------
log "启动 voicebridge（控制台 $WEB）"
setpriv --reuid=agentsip --regid=agentsip --init-groups \
    "$APP/voicebridge" -mode agent -config "$ETC/config.json" -web "$WEB" &
VB_PID=$!

shutdown() {
    log "收到停止信号，正在退出"
    kill -TERM "$VB_PID" 2>/dev/null || true
    sleep 1
    kill -KILL "$VB_PID" 2>/dev/null || true
    exit 0
}
trap shutdown TERM INT

wait "$VB_PID"
