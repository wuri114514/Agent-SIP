#!/usr/bin/env bash
# ============================================================
# Agent-SIP PBX 卸载
#
# 用法：
#   sudo ./uninstall.sh           # 停止并移除服务，保留配置与数据
#   sudo ./uninstall.sh --purge   # 连同 /etc/agentsip-pbx、/opt/agentsip-pbx 与录音/传真数据一起删除
#
# 注意：不会自动删除 Asterisk 包与 /etc/asterisk 配置（可能被别的服务共用），
#       如需清理由你自行 apt remove asterisk。
# ============================================================
set -euo pipefail

APP=/opt/agentsip-pbx
ETC=/etc/agentsip-pbx
LIB=/var/lib/agentsip-pbx
PURGE=0
[ "${1:-}" = "--purge" ] && PURGE=1

log() { printf '\033[1;34m[agentsip-pbx]\033[0m %s\n' "$*"; }

[ "$(id -u)" -eq 0 ] || { echo "请用 sudo 运行" >&2; exit 1; }

# 1. 先停服务
systemctl stop agentsip-pbx 2>/dev/null || true
systemctl disable agentsip-pbx 2>/dev/null || true

# 2. 录音清理定时器：不先停掉的话，它还会按计划去跑已删除的脚本
if [ -f /etc/systemd/system/agentsip-pbx-rec-cleanup.timer ]; then
    systemctl disable --now agentsip-pbx-rec-cleanup.timer 2>/dev/null || true
fi

# 3. 移除服务单元与提权配置
rm -f /etc/systemd/system/agentsip-pbx.service
rm -f /etc/systemd/system/agentsip-pbx-rec-cleanup.service
rm -f /etc/systemd/system/agentsip-pbx-rec-cleanup.timer
rm -f /etc/systemd/system/multi-user.target.wants/agentsip-pbx.service
rm -f /etc/systemd/system/timers.target.wants/agentsip-pbx-rec-cleanup.timer
rm -f /etc/sudoers.d/agentsip-pbx-asterisk
systemctl daemon-reload
log "已停止并移除 agentsip-pbx 服务"

if [ "$PURGE" -eq 1 ]; then
    # 面板调用的存储脚本、录音策略与日志轮转
    rm -f /usr/local/sbin/agentsip-pbx-rec-cleanup.sh
    rm -f /usr/local/sbin/agentsip-pbx-storage-apply.sh
    rm -f /etc/default/agentsip-pbx-rec
    # logrotate：只在确认为 Agent-SIP PBX 生成的那份时才删，避免误删发行版自带的
    if [ -f /etc/logrotate.d/asterisk ] && grep -q 'Agent-SIP PBX' /etc/logrotate.d/asterisk 2>/dev/null; then
        rm -f /etc/logrotate.d/asterisk
    fi

    # ---------- 先拆 bind 挂载，再删源目录 ----------
    #
    # install.sh 把 /var/spool/asterisk/monitor 和 /var/spool/asterisk/fax
    # 绑到 $LIB 下面的目录，并在 fstab 里留了记录。如果直接 rm -rf $LIB，
    # 挂载还指着已经被删掉的 inode，重装后就变成 "//deleted"：
    #   findmnt 会看到 /dev/vda1[/var/lib/agentsip-pbx/fax//deleted]
    #   往里写文件报 "No such file or directory"（连 root 都写不进去）
    # 表现就是重装后邮件转传真和传真接收全部静默失败。
    #
    # 所以这里必须先把挂载拆掉、把 fstab 里的记录清掉，再删目录。
    for src in /var/spool/asterisk/monitor /var/spool/asterisk/fax; do
        if mountpoint -q "$src" 2>/dev/null; then
            umount "$src" 2>/dev/null && log "已解除绑定挂载 $src" \
                || warn "无法解除 $src 的绑定挂载，重装前请手动 umount"
        fi
        # fstab 里指向 $LIB 的记录一并清掉，否则重装时 mount -a 会再挂到旧路径。
        # 匹配规则：行首是 $LIB（后面跟空格或行尾），且同一行出现了 $src。
        # 用 awk 比 sed 好写，也不怕路径里的斜杠。
        if [ -f /etc/fstab ] && awk -v lib="$LIB" -v src="$src" '
                $1 == lib || index($1, lib "/") == 1 { for (i = 2; i <= NF; i++) if ($i == src) found = 1 }
                END { exit found ? 0 : 1 }
            ' /etc/fstab; then
            cp -a /etc/fstab "/etc/fstab.bak.$(date +%Y%m%d-%H%M%S)"
            awk -v lib="$LIB" -v src="$src" '
                {
                    drop = 0
                    if ($1 == lib || index($1, lib "/") == 1) {
                        for (i = 2; i <= NF; i++) if ($i == src) drop = 1
                    }
                    if (!drop) print
                }
            ' /etc/fstab > /etc/fstab.new && mv /etc/fstab.new /etc/fstab
            log "已从 /etc/fstab 移除 $src 的绑定记录"
        fi
    done
    systemctl daemon-reload 2>/dev/null || true

    rm -rf "$ETC" "$APP" "$LIB"
    # 删用户之后把同名组也删掉。
    # 只删用户不删组的话，下次 install.sh 的 useradd 会报
    # "group agentsip-pbx exists"，配合 set -e 让安装直接中止。
    if id agentsip-pbx >/dev/null 2>&1; then
        userdel agentsip-pbx 2>/dev/null || true
    fi
    if getent group agentsip-pbx >/dev/null 2>&1; then
        # 组里可能还挂着别的账号（比如手工加进去的 asterisk），先把它们摘出来
        for u in $(getent group agentsip-pbx | awk -F: '{print $4}' | tr ',' ' '); do
            [ -n "$u" ] && gpasswd -d "$u" agentsip-pbx >/dev/null 2>&1 || true
        done
        groupdel agentsip-pbx 2>/dev/null || true
    fi
    log "已删除 $ETC、$APP、$LIB 与 agentsip-pbx 用户和组"
else
    log "配置与二进制已保留：$ETC、$APP（加 --purge 可一并删除）"
fi
