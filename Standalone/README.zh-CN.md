# Agent-SIP

轻量级 SIP 客户端套件：把电话接进 AI Agent。

Agent-SIP 只做一件事——**让人打电话和 AI 说话**。没有 PBX，没有传真，没有话机台账。
装一个二进制、填两个配置，电话那头就是你的 Agent。

## 它和 SIPVoice 的关系

Agent-SIP 由 [SIPVoice](https://github.com/wuri114514/sipvoice) 派生，是同一次重构的分支：

| | SIPVoice | Agent-SIP |
|---|---|---|
| 定位 | 完整的电话语音平台 | 轻量 SIP ⇄ AI 套件 |
| Asterisk | 必需（信令 + 媒体 + 传真） | 不需要 |
| 传真接收 / 发送 | 有（T.38 / G.711） | **无** |
| 话机台账 / 分机管理 | 有（生成 pjsip/extensions） | **无** |
| AI 对话 / 会话记忆 / 通知 | 有 | 有 |
| 控制台 | 9 个标签页 | 7 个标签页（去传真、话机） |

砍掉的不是"暂时隐藏"，是**代码层面的移除**：`internal/fax`、`internal/phones`、
传真与话机相关的 handler、worker 任务、面板与 JS 全部删除。

## 当前状态（v1.0.0）

已完成：

- 从 SIPVoice 2.1.12 派生并完成裁剪，编译与测试通过
- AI 语音链路：VAD 断句、打断、ASR → LLM → TTS、滴声对齐、播放预灌缓冲
- 会话系统：按主叫号码保留上下文，可配 TTL 与条数
- 三种 AI 接入：三步走（ASR/LLM/TTS）、端到端语音模型、视觉分析
- 通知通道：ServerChan + 邮件
- 控制台：概览 / 本地语音模型 / AI 服务 / 通话 / 语音 / 存储 / 系统
- 配置导入导出（跨版本兼容的 package 格式）
- 音频接入：AudioSocket（协议与 Asterisk 兼容）

下一步（规划中）：

- **独立 SIP 栈**：内置 UAS/UAC + RTP 媒体循环，不再依赖 Asterisk 的 AudioSocket。
  仓库里已有 `internal/sip`（信令内核）、`internal/calltest`（UAC + RTP 收发）、
  `internal/media`（µ-law / 重采样 / RTP 头）作为起点。

> v1.0.0 的电话接入仍走 AudioSocket：需要你在前面放一个 SIP 服务器（Asterisk / FreeSWITCH
> 等）做信令与 RTP，Agent-SIP 通过 AudioSocket 拿音频。独立 SIP 落地后这一段会被替换。

## 环境要求

- Linux（amd64 / arm64），systemd
- `ffmpeg`（音频转码）、`curl`、CA 证书
- 一个 OpenAI 兼容的 AI 服务：对话 / ASR / TTS（可分别选不同服务商）
- 可选：本地 whisper.cpp 模型、本地 edge-tts

## 快速开始

```bash
# 1. 装（需要 root）
sudo ./install.sh ./voicebridge

# 2. 打开控制台
#    https://<你的IP>:8080
#    首次访问创建管理员账号（自签证书，浏览器需信任一次）

# 3. 在「AI 服务」页填：
#    API Base   https://api.deepseek.com/v1
#    API Key    sk-...
#    对话模型   deepseek-chat
#    ASR / TTS 各自选服务商与模型，可点「测试」当场验证

# 4. 让对方拨到你的 AudioSocket 端口（默认 127.0.0.1:9092）即可对话
```

## 配置

配置文件在 `/etc/agentsip/config.json`，密钥单独加密存 `secrets.json`
（AES-256-GCM，绑定 `/etc/machine-id`）。面板保存时自动迁移，`config.json` 里看不到明文。

常用环境变量：

| 变量 | 说明 |
|---|---|
| `AGENTSIP_WEB` | 控制台监听地址（默认 `0.0.0.0:8080`） |
| `AGENTSIP_MODELS_DIR` | 本地 ASR 模型目录（默认 `/opt/agentsip/models`） |
| `AGENTSIP_USERS` | 账号文件（默认 `/etc/agentsip/users.json`） |
| `AGENTSIP_TLS_DIR` | 证书目录（默认 `/etc/agentsip/tls`） |
| `AGENTSIP_API_KEY` | AI Key（面板未填时的兜底） |

## 配置导入 / 导出

「系统」→「配置导入 / 导出」把整机配置打成一个 JSON 包，也能导回来。

包格式与程序版本**无关**：老包新程序能直接读；新版本多出来的区段在旧程序上
会被原样保留，升级后再导入不会丢。以后加新功能只需往包里加一个区段。

细节与「新增功能时该怎么做」见 [docs/CONFIG-BUNDLE.md](docs/CONFIG-BUNDLE.md)。

## 架构

```
电话终端 ──SIP──> [ SIP 服务器 ] ──AudioSocket──> Agent-SIP ──HTTP/WSS──> ASR / LLM / TTS
                                                      │
                                                      └── 控制台（8080）
```

规划中的独立形态：

```
电话终端 ──SIP/RTP──> Agent-SIP（内置 UAS/UAC） ──HTTP/WSS──> ASR / LLM / TTS
```

模块划分（`internal/`）：

| 包 | 职责 |
|---|---|
| `audiosock` | AudioSocket 协议服务端（当前音频入口） |
| `sip` | SIP 信令内核：报文解析/构造、INVITE/REGISTER/OPTIONS |
| `calltest` | 极简 SIP UAC + 双向 RTP，用于自检 |
| `media` | µ-law 编解码、重采样、WAV、RTP 头 |
| `voice` | 对话编排：VAD、打断、回合、滴声对齐 |
| `pipeline` | ASR / Chat / TTS 接口定义 |
| `adapters` | OpenAI 兼容的 HTTP 实现 |
| `omni` / `ws` | 端到端语音模型的 WebSocket 客户端 |
| `session` | 按主叫号码的会话与任务 |
| `config` / `configbundle` | 配置、密钥加密、导入导出 |
| `webui` | 控制台与 REST API |

## 从 SIPVoice 迁移

配置包格式不同（区段从 6 个减到 4 个），**不能直接互导**。
需要的话按 `docs/CONFIG-BUNDLE.md` 的规则手工调整，或在新面板里重填——字段不多。

## 许可

MIT，见 [LICENSE](LICENSE)。
