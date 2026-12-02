#!/usr/bin/env bash
# ============================================================
# Agent-SIP 一键部署（幂等，可重复执行）
#
# 用法：
#   sudo ./install.sh                 # 用当前目录下的 voicebridge
#   sudo ./install.sh /path/to/bin    # 指定二进制
#
# 做的事：装最小依赖 → 建用户/目录 → 装二进制 → 写默认配置
#         → systemd → 健康检查
#
# Agent-SIP 是独立的 SIP 客户端，不需要 Asterisk。
# 重复执行不会覆盖已有配置。
# ============================================================
set -euo pipefail

APP=/opt/agentsip
ETC=/etc/agentsip
DATA=/var/lib/agentsip
MODELS=$APP/models
SRC="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
BIN=""

usage() {
    sed -n '2,14p' "$0" | sed 's/^# \{0,1\}//'
    exit 0
}

while [ $# -gt 0 ]; do
    case "$1" in
        -h|--help) usage ;;
        -*) echo "未知参数: $1" >&2; exit 2 ;;
        *) BIN="$1" ;;
    esac
    shift
done
BIN="${BIN:-$SRC/voicebridge}"

log()  { printf '\033[1;34m[agentsip]\033[0m %s\n' "$*"; }
warn() { printf '\033[1;33m[警告]\033[0m %s\n' "$*"; }
die()  { printf '\033[1;31m[错误]\033[0m %s\n' "$*" >&2; exit 1; }

# ---------- 0. 前置检查 ----------
[ "$(id -u)" -eq 0 ] || die "请用 sudo 运行：sudo $0"
[ -f "$BIN" ] || die "找不到二进制：$BIN（把 voicebridge 放在脚本同目录，或用参数指定）"

ARCH="$(uname -m)"
case "$ARCH" in
    x86_64|aarch64) ;;
    *) die "不支持的架构：$ARCH" ;;
esac

if [ -f /etc/os-release ]; then
    . /etc/os-release
    case "${ID:-}" in
        ubuntu|debian) log "系统 ${PRETTY_NAME:-$ID}" ;;
        *) warn "系统 ${ID:-未知} 未经验证，继续尝试" ;;
    esac
fi

FREE_MB=$(df -Pm / | awk 'NR==2{print $4}')
[ "${FREE_MB:-0}" -ge 512 ] || warn "根分区剩余不足 512MB（${FREE_MB}MB），可能不够"

# ---------- 1. 依赖 ----------
NEED=""
command -v curl >/dev/null 2>&1      || NEED="$NEED curl"
[ -d /etc/ssl/certs ]                || NEED="$NEED ca-certificates"
# 音频转码：TTS 输出多为 mp3，播放前需转 8k 单声道 WAV
command -v ffmpeg >/dev/null 2>&1    || NEED="$NEED ffmpeg"
# edge-tts（可选本地 TTS）靠 sox 读 mp3
if [ -n "$NEED" ]; then
    log "安装依赖：$NEED"
    export DEBIAN_FRONTEND=noninteractive
    apt-get update -qq || die "apt-get update 失败（检查网络或源）"
    # shellcheck disable=SC2086
    apt-get install -y -qq $NEED || die "依赖安装失败"
else
    log "依赖已就绪"
fi

# ---------- 2. 用户与目录 ----------
if ! id agentsip >/dev/null 2>&1; then
    useradd --system --no-create-home --shell /usr/sbin/nologin agentsip
    log "已创建系统用户 agentsip"
fi
install -d -m 755 "$APP"
install -d -m 755 "$MODELS"
install -d -m 770 -o root -g agentsip "$ETC"
install -d -m 770 -o root -g agentsip "$ETC/backups"
install -d -m 770 -o root -g agentsip "$ETC/tls"
install -d -m 770 -o agentsip -g agentsip "$DATA"
chown -R agentsip:agentsip "$MODELS"

# ---------- 3. 二进制 ----------
if systemctl is-active --quiet agentsip 2>/dev/null; then
    systemctl stop agentsip
fi
install -m 755 -o root -g root "$BIN" "$APP/voicebridge"
log "已安装二进制 $APP/voicebridge"

# ---------- 4. 配置 ----------
if [ ! -f "$ETC/config.json" ]; then
    if [ -f "$SRC/config.example.json" ]; then
        install -m 660 -o root -g agentsip "$SRC/config.example.json" "$ETC/config.json"
    else
        printf '{}\n' > "$ETC/config.json"
        chown root:agentsip "$ETC/config.json"
        chmod 660 "$ETC/config.json"
    fi
    log "已写入默认配置 $ETC/config.json（AI Key 可在面板里填）"
else
    chown root:agentsip "$ETC/config.json" 2>/dev/null || true
    chmod 660 "$ETC/config.json" 2>/dev/null || true
    log "保留已有配置 $ETC/config.json"
fi

# ---------- 5. systemd ----------
UNIT_SRC="$SRC/agentsip.service"
if [ -f "$UNIT_SRC" ]; then
    install -m 644 "$UNIT_SRC" /etc/systemd/system/agentsip.service
else
    die "找不到 $UNIT_SRC"
fi
systemctl daemon-reload
systemctl enable agentsip >/dev/null 2>&1 || true
systemctl restart agentsip

# ---------- 6. 健康检查 ----------
log "等待服务就绪…"
ok=0
for _ in $(seq 1 20); do
    sleep 1
    if systemctl is-active --quiet agentsip; then ok=1; break; fi
done
if [ "$ok" -ne 1 ]; then
    systemctl status agentsip --no-pager -n 20 || true
    die "服务未启动，见上面的日志"
fi

IP=$(curl -4 -s --max-time 5 https://api.ipify.org 2>/dev/null || hostname -I | awk '{print $1}')
VER=$("$APP/voicebridge" -version 2>/dev/null | head -n1 || echo "?")

cat <<EOF

  部署完成（$VER）

  控制台   https://${IP}:8080
           首次打开需要创建管理员账号（自签证书，浏览器需信任一次）
  服务     systemctl status agentsip
  日志     journalctl -u agentsip -f
  升级     sudo ./upgrade.sh <新二进制>
  卸载     sudo ./uninstall.sh [--purge]

  下一步：打开控制台，在「AI 服务」里填 API Base 与 Key，
          在「SIP」里填注册账号（服务器地址/账号/密码），保存后即可接听通话。

EOF
