#!/usr/bin/env bash
# ============================================================
# Agent-SIP 卸载
#
# 用法：
#   sudo ./uninstall.sh           # 停止并移除服务，保留配置与数据
#   sudo ./uninstall.sh --purge   # 连同 /etc/agentsip、/opt/agentsip 与录音数据一起删除
#

# ============================================================
set -euo pipefail

APP=/opt/agentsip
ETC=/etc/agentsip
LIB=/var/lib/agentsip
PURGE=0
[ "${1:-}" = "--purge" ] && PURGE=1

log() { printf '\033[1;34m[agentsip]\033[0m %s\n' "$*"; }

[ "$(id -u)" -eq 0 ] || { echo "请用 sudo 运行" >&2; exit 1; }

# 1. 先停服务
systemctl stop agentsip 2>/dev/null || true
systemctl disable agentsip 2>/dev/null || true

# 2. 录音清理定时器：不先停掉的话，它还会按计划去跑已删除的脚本
if [ -f /etc/systemd/system/agentsip-rec-cleanup.timer ]; then
    systemctl disable --now agentsip-rec-cleanup.timer 2>/dev/null || true
fi

# 3. 移除服务单元与提权配置
rm -f /etc/systemd/system/agentsip.service
rm -f /etc/systemd/system/agentsip-rec-cleanup.service
rm -f /etc/systemd/system/agentsip-rec-cleanup.timer
rm -f /etc/systemd/system/multi-user.target.wants/agentsip.service
rm -f /etc/systemd/system/timers.target.wants/agentsip-rec-cleanup.timer
systemctl daemon-reload
log "已停止并移除 agentsip 服务"

if [ "$PURGE" -eq 1 ]; then
    # 面板调用的存储脚本、录音策略与日志轮转
    rm -f /usr/local/sbin/agentsip-rec-cleanup.sh
    rm -f /usr/local/sbin/agentsip-storage-apply.sh
    rm -f /etc/default/agentsip-rec


    rm -rf "$ETC" "$APP" "$LIB"
    id agentsip >/dev/null 2>&1 && userdel agentsip 2>/dev/null || true
    log "已删除 $ETC、$APP、$LIB 与 agentsip 用户"
else
    log "配置与二进制已保留：$ETC、$APP（加 --purge 可一并删除）"
fi
