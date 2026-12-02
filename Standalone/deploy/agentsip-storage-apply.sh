#!/bin/bash
# Agent-SIP 存储策略应用（仅 root）：由面板通过 sudo 调用
#   --rec 0|1 --dir /path --quota 5 --logmax 50 --logkeep 5
#   --clean     立即执行录音清理
#   --rotate    立即轮转服务日志
set -u

DEFAULTS=/etc/default/agentsip-rec
LOGROTATE=/etc/logrotate.d/agentsip

rec=""
dir=""
quota=""
logmax=""
logkeep=""
do_clean=0
do_rotate=0

while [ $# -gt 0 ]; do
    case "$1" in
        --rec) rec="$2"; shift 2 ;;
        --dir) dir="$2"; shift 2 ;;
        --quota) quota="$2"; shift 2 ;;
        --logmax) logmax="$2"; shift 2 ;;
        --logkeep) logkeep="$2"; shift 2 ;;
        --clean) do_clean=1; shift ;;
        --rotate) do_rotate=1; shift ;;
        *) echo "unknown arg: $1" >&2; exit 2 ;;
    esac
done

# 读取现有值做默认
[ -r "$DEFAULTS" ] && . "$DEFAULTS"
DIR=${dir:-${DIR:-/var/lib/agentsip/recordings}}
LIMIT_GB=${quota:-${LIMIT_GB:-5}}
LOG_MAX_MB=${logmax:-50}
LOG_KEEP=${logkeep:-5}
REC=${rec:-${REC:-1}}

# 录音目录归 agentsip 所有（不再有 asterisk 用户）
mkdir -p "$DIR" 2>/dev/null || true
chown -R agentsip:agentsip "$DIR" 2>/dev/null || true
chmod 750 "$DIR" 2>/dev/null || true

cat > "$DEFAULTS" <<EOF
# Agent-SIP 录音保留策略（由面板生成）
DIR=$DIR
LIMIT_GB=$LIMIT_GB
TARGET_PERCENT=90
REC=$REC
EOF

# 服务日志走 journald，这里只兜底轮转可能存在的文件日志
cat > "$LOGROTATE" <<EOF
# Agent-SIP：服务日志按大小轮转（由面板生成）
/var/lib/agentsip/*.log
{
    daily
    size ${LOG_MAX_MB}M
    rotate ${LOG_KEEP}
    compress
    delaycompress
    missingok
    notifempty
    copytruncate
    su agentsip agentsip
    create 0640 agentsip agentsip
}
EOF
chmod 644 "$LOGROTATE"

[ "$do_clean" -eq 1 ] && /usr/local/sbin/agentsip-rec-cleanup.sh
[ "$do_rotate" -eq 1 ] && /usr/sbin/logrotate -f /etc/logrotate.d/agentsip >/dev/null 2>&1

echo "ok rec=$REC dir=$DIR quota=${LIMIT_GB}G log=${LOG_MAX_GB:-$LOG_MAX_MB}M*${LOG_KEEP}"
