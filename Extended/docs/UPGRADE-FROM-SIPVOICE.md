# 从 SIPVoice 迁移到 Agent-SIP PBX

Extended 版从这一版起统一使用 `agentsip-pbx` 作为标识。
如果你已经在跑 SIPVoice，本文给出完整迁移步骤。

## 改了什么

| 项目 | 旧（SIPVoice） | 新（Agent-SIP PBX） |
|---|---|---|
| 服务名 | `sipvoice` | `agentsip-pbx` |
| 配置目录 | `/etc/sipvoice` | `/etc/agentsip-pbx` |
| 安装目录 | `/opt/sipvoice` | `/opt/agentsip-pbx` |
| 数据目录 | `/var/lib/sipvoice` | `/var/lib/agentsip-pbx` |
| 日志目录 | `/var/log/sipvoice` | `/var/log/agentsip-pbx` |
| 系统用户 | `sipvoice` | `agentsip-pbx` |
| deb 包名 | `sipvoice_x.y.z_amd64.deb` | `agentsip-pbx_x.y.z_amd64.deb` |
| 配置包格式 | `sipvoice.config-bundle` | `agentsip-pbx.config-bundle` |
| 环境变量 | `SIPVOICE_*` | `AGENTSIP_PBX_*` |
| 备份工具 | `/usr/local/bin/sipvoice-backup` | `/usr/local/bin/agentsip-pbx-backup` |
| 录音清理定时器 | `sipvoice-rec-cleanup.timer` | `agentsip-pbx-rec-cleanup.timer` |
| 默认密码 | `SipVoice1001` / `SipVoice1002` | **保持不变** |

默认分机密码没改，这样从旧版迁移过来的话机不用重新配置。

## 迁移前

先完整备份。旧版本自带的备份工具在迁移后会被删掉，所以现在就用它：

```bash
sudo sipvoice-backup config     # 配置级，几十 MB，够用
# 或者
sudo sipvoice-backup full       # 全盘，约 2 GB
```

备份产物在 `/data/backups/`，把最新的 `.tar.gz` 拷到别处。

**确认备份可读**：

```bash
sudo ls -lh /data/backups/
tar -tzf /data/backups/config-<时间>.tar.gz | head
```

## 迁移步骤

### 1. 停服务

```bash
sudo systemctl stop sipvoice
sudo systemctl disable sipvoice
sudo systemctl stop agentsip-pbx 2>/dev/null || true
```

### 2. 搬配置文件

```bash
sudo cp -a /etc/sipvoice /etc/agentsip-pbx
sudo chown -R root:agentsip-pbx /etc/agentsip-pbx 2>/dev/null || \
     sudo chown -R root:sipvoice /etc/agentsip-pbx
sudo chmod 2770 /etc/agentsip-pbx
```

### 3. 搬数据

```bash
sudo cp -a /var/lib/sipvoice /var/lib/agentsip-pbx
sudo chown -R agentsip-pbx:agentsip-pbx /var/lib/agentsip-pbx 2>/dev/null || \
     sudo chown -R sipvoice:sipvoice /var/lib/agentsip-pbx
```

### 4. 装上新版

```bash
sudo apt install ./agentsip-pbx_2.2.0_amd64.deb
```

安装脚本会：
- 创建 `agentsip-pbx` 用户与组（如果创建失败，复用现有的 `sipvoice` 用户）
- 部署二进制到 `/opt/agentsip-pbx/voicebridge`
- 注册 `agentsip-pbx.service`
- 安装 systemd 覆盖写 `/etc/agentsip-pbx`

### 5. 处理 Asterisk 的引用

Asterisk 的配置里有几处指向旧数据目录，需要改：

```bash
# 拨号方案里的 callmap 目录、提示音路径
sudo grep -rn "/var/lib/sipvoice" /etc/asterisk/
sudo sed -i 's#/var/lib/sipvoice#/var/lib/agentsip-pbx#g' \
     /etc/asterisk/extensions.conf /etc/asterisk/extensions_sipfax.conf
sudo asterisk -rx "dialplan reload"
```

AstDB 里的键名没变（还是 `sipvoice/rec` 等），不用动。

### 6. 启动

```bash
sudo systemctl daemon-reload
sudo systemctl start agentsip-pbx
sudo systemctl status agentsip-pbx
```

看日志确认启动正常：

```bash
sudo journalctl -u agentsip-pbx -n 30 --no-pager
```

应该看到：

```
[webui] 面板监听 https://0.0.0.0:8080
agentsip-pbx 2.2.0 agent 监听 127.0.0.1:9092，AI=...
```

### 7. 清理旧版

确认新服务跑通、打一通电话测试后，再删旧的：

```bash
sudo rm -rf /etc/sipvoice /opt/sipvoice /var/lib/sipvoice
sudo rm -f /etc/systemd/system/sipvoice.service
sudo rm -f /etc/systemd/system/sipvoice-rec-cleanup.{service,timer}
sudo rm -f /usr/local/bin/sipvoice-backup /usr/local/sbin/sipvoice-*
sudo rm -f /etc/logrotate.d/sipvoice /etc/sudoers.d/sipvoice*
sudo userdel sipvoice 2>/dev/null || true
sudo systemctl daemon-reload
```

## 配置包的兼容性

`agentsip-pbx.config-bundle` **不兼容** `sipvoice.config-bundle`。

如果你有旧的配置包需要导入，改两个字段即可：

```json
{
  "format": "agentsip-pbx.config-bundle",
  "format_version": 1
}
```

其余区段（config / secrets / mail / users / fax / phones）格式完全一致，
不用改。用编辑器或 `jq` 改一下：

```bash
jq '.format = "agentsip-pbx.config-bundle"' old-bundle.json > new-bundle.json
```

或者直接在面板里重新导出/导入一遍配置。

## 回滚

如果新版本有问题，旧服务和旧配置都还在（只要你没执行第 7 步）：

```bash
sudo systemctl stop agentsip-pbx
sudo systemctl enable --now sipvoice
```

## 常见问题

**服务起不来，报「地址已被占用」**

旧服务没停干净：

```bash
sudo systemctl status sipvoice
sudo pkill -f /opt/sipvoice/voicebridge
```

**面板打不开**

```bash
sudo ss -lntp | grep 8080
sudo journalctl -u agentsip-pbx -n 50 --no-pager | grep -i error
```

**电话打进来没反应**

检查 Asterisk 拨号方案里的 AudioSocket 端口还是不是 `127.0.0.1:9092`：

```bash
sudo grep -n "AudioSocket" /etc/asterisk/extensions.conf
```

**录音不生成**

确认目录权限：

```bash
sudo ls -ld /var/lib/agentsip-pbx /data/recordings
sudo -u agentsip-pbx ls /data/recordings
```
