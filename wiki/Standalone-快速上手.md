# Standalone 快速上手

> Standalone 是 Agent-SIP 的**主线版本**：一个二进制文件，自己实现 SIP 与 RTP，
> 不需要 Asterisk，不需要装任何中间件。
>
> 这一页讲怎么把它跑起来并打通第一通电话。

## 它跟 PBX 版的区别

| | Standalone | PBX |
|---|---|---|
| 装什么 | 一个可执行文件 | Asterisk + 服务 + 部署脚本 |
| 部署时间 | 1 分钟 | 10~30 分钟 |
| 传真 | 无 | 有 |
| 多分机管理 | 无 | 有 |
| Windows | 能跑 | 不能 |

如果你只是想让一个号码打进来跟 AI 对话，用这个。

## 第一步：拿到三个东西

### 1. 一个 SIP 号码

需要一个能注册的 SIP 账号，三选一：

- **你自己的 PBX / 运营商**：给一个类似 `sip:1002@your-pbx.com:5060` 的账号和密码；
- **公网 SIP 服务商**：多数 VPS 或话务平台提供；
- **本地自建**：如果只是测试，可以先不注册，用直拨 IP 的方式（见文末）。

### 2. 一个 AI 密钥

推荐 **DeepSeek**——它一把密钥能同时供对话、语音识别、语音合成三样用：

```
https://platform.deepseek.com  →  API Keys  →  复制 sk- 开头的字符串
```

不想都用一个服务商也行：对话用 DeepSeek、ASR 用硅基流动、TTS 用 edge-tts，
面板里可以分别设。

### 3. 一台机器

Linux（amd64 / arm64）或 Windows 都行，**1 核 1G 就够**。

## 第二步：下载并运行

### Linux

```bash
# 下载对应架构的二进制
wget https://github.com/wuri114514/agentsip/releases/latest/download/agentsip-standalone-2.0.0-linux-amd64
chmod +x agentsip-standalone-2.0.0-linux-amd64
mv agentsip-standalone-2.0.0-linux-amd64 agentsip

# 跑起来
./agentsip -mode agent -config ./config.json -web 0.0.0.0:8080
```

### Windows

```
下载 agentsip-standalone-2.0.0-windows-amd64.exe
双击运行，或者命令行：
  agentsip-standalone-2.0.0-windows-amd64.exe -mode agent -config config.json -web 0.0.0.0:8080
```

Windows 下第一次运行防火墙会弹窗，选「允许」。

### 先建一个空配置

```bash
echo '{}' > config.json
```

程序会用默认值补齐所有字段，跑起来之后在面板里改。

## 第三步：打开面板

浏览器访问：

```
https://<你的机器IP>:8080
```

第一次打开会让你创建管理员账号，自己设一个。

> 证书是自签名的，浏览器会警告「不安全」。点「高级」→「继续前往」即可。
> 这是本机自己生成的证书，只在局域网内用，不影响安全。

## 第四步：填 SIP 账号

左侧点 **「SIP」** 标签页。

| 字段 | 填什么 | 例子 |
|---|---|---|
| 启用内置 SIP | 选「开启」 | — |
| 监听地址 | 保持默认，除非 5060 被占用 | `0.0.0.0:5060` |
| 号码 / 账号 | 运营商给的账号 | `1002` |
| 密码 | 运营商给的密码 | `xxxxxxxx` |
| 注册服务器 | 运营商给的地址，**要带 `sip:` 前缀** | `sip:pbx.example.com:5060` |
| Realm | 一般留空 | — |
| RTP 端口起 / 止 | 保持默认，除非与其他程序冲突 | `40000` / `40100` |

点 **「保存并应用」**。

几秒后看下方状态：

```
内置 SIP：已启用
  监听       0.0.0.0:5060
  号码       1002
  注册服务器 sip:pbx.example.com:5060
  注册状态   已注册 ✅
```

看到 **已注册** 就说明通了。

### 没注册成功怎么办

| 错误信息 | 通常是 |
|---|---|
| `401 Unauthorized` | 密码错，或者账号不是这个号码 |
| `403 Forbidden` | 运营商没开外呼权限 / IP 白名单 |
| `lookup ... no such host` | 注册服务器地址写错，或这台机器 DNS 不通 |
| `请求超时` | 防火墙挡了 UDP 5060，或者运营商地址错了 |

## 第五步：配 AI

左侧点 **「AI 服务」** 标签页。

### 全部用 DeepSeek（推荐）

| 字段 | 填什么 |
|---|---|
| 服务商预设 | 选 `deepseek` |
| Base URL | `https://api.deepseek.com/v1` |
| 对话模型 | `deepseek-chat` |
| API Key | 你的 `sk-` 密钥 |

然后到 **「语音」** 标签页：

| 字段 | 填什么 |
|---|---|
| ASR 后端 | `DeepSeek 语音识别` |
| TTS 后端 | `DeepSeek 语音合成` |
| 音色 | `stella`（女声）或 `tide`（男声） |
| 两个 Key 字段 | 同上，填同一个 DeepSeek 密钥 |

点保存。

## 第六步：测试 TTS

在「语音」页找到「在线测试」区域，输入一句话，点「试听」。

能听到声音就说明 TTS 通了。听不到就看下方的报错信息。

## 第七步：打第一通电话

用另一台话机或手机 SIP 软件，拨打你注册的号码（比如 `1002`）。

**应该听到**：

```
「你好，我是 AI 语音助手，请在滴声之后说话。」
（滴一声）
```

然后说一句话，比如「今天天气怎么样」，等它回答。

## 怎么看日志

### Linux

```bash
# 前台跑的话，日志直接打在终端
# 后台跑的话：
tail -f /var/log/agentsip/run.log
```

关键日志长这样：

```
[sipproto] 已注册到 sip:pbx.example.com:5060（账号 1002，有效期 300s）
[sipphone] 来电：1001 → 1002
[sipphone] 已接通：RTP 40000 ⇄ 203.0.113.5:10040（PCMU）
[session] 通话绑定会话 1001
[voice] 回合 识别="今天天气怎么样" 回复="今天多云转晴…" ASR=0.8s LLM=0.9s TTS=2.3s
[sipphone] 收到 BYE（主叫 1001）
```

### Windows

日志直接打在命令行窗口里。

## 不注册也能测

如果暂时没有 SIP 账号，可以「直拨 IP」测试：

1. SIP 设置里「注册服务器」留空，只填号码 `1002`；
2. 保存后终端会在 5060 端口监听但不注册；
3. 用另一台设备上的 SIP 软件，直接拨 `sip:1002@<这台机器的IP>:5060`。

局域网内这样最快能验证链路通不通。

## 防火墙

Standalone 需要两个方向的网络：

| 端口 | 协议 | 用途 |
|---|---|---|
| 5060 | UDP | SIP 信令 |
| 40000~40100 | UDP | 媒体（RTP） |

### UFW

```bash
sudo ufw allow 5060/udp
sudo ufw allow 40000:40100/udp
```

### Windows 防火墙

面板弹窗时选「允许」，或者手动放行 UDP 5060 与 40000-40100。

## 开机自启

### Linux（systemd）

新建 `/etc/systemd/system/agentsip.service`：

```ini
[Unit]
Description=Agent-SIP Standalone
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
ExecStart=/opt/agentsip/agentsip -mode agent -config /etc/agentsip/config.json -web 0.0.0.0:8080
Restart=always
RestartSec=5

[Install]
WantedBy=multi-user.target
```

```bash
sudo systemctl daemon-reload
sudo systemctl enable --now agentsip
```

### Windows

把 `.exe` 放进启动文件夹（`Win+R` 输入 `shell:startup`），或者用「任务计划程序」设为开机启动。

## 常见问题

**打进来没反应，日志也没有来电记录**

- 号码被别的设备抢注册了。到 PBX / 运营商侧检查这个号码当前的注册地址。
- 防火墙挡了 5060。

**接通了但听不到 AI 说话**

- TTS 没配好，看日志里的 `tts` 报错。
- 媒体端口没放行，日志里「已接通」会显示一个 RTP 端口，确认它在防火墙白名单里。

**能听到 AI 说话，但 AI 听不懂我说什么**

- ASR 没配好。看日志里有没有 `ASR 失败`。
- 麦克风太远 / 网络丢包。

**AI 回答完好久才挂断**

- 这是正常的：默认静音判停 1.2 秒，加上 AI 思考时间。

## 下一步

- 想让 AI 调整说话节奏、听多久才停 → [通话体验调优指南](通话体验调优指南)
- 想接入传真 → 换用 [PBX 版](安装与首次使用)
- 想看代码怎么写的 → `Standalone/internal/sipproto`（SIP 协议）、`Standalone/internal/rtpmedia`（媒体）
