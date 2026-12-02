# Agent-SIP

让一通电话接上 AI。项目分两条实现路线，共用同一套 AI 大脑，按场景选一条。

```
Agent-SIP/
├── Standalone/   主线 · 自研 SIP 协议栈 · 零外部依赖 · 单二进制
└── Extended/     扩展 · Asterisk 架构 · 传真 / 话机管理 / 注册中心
```
# 改名说明

Extended 版在代码与部署层面统一使用 `agentsip-pbx` 作为标识：

| 项目 | 标识 |
|---|---|
| 服务名 | `agentsip-pbx` |
| 配置目录 | `/etc/agentsip-pbx` |
| 安装目录 | `/opt/agentsip-pbx` |
| 配置包格式 | `agentsip-pbx.config-bundle` |
| 环境变量前缀 | `AGENTSIP_PBX_*` |

从旧版 Agent-SIP PBX（原 SIPVoice）迁移的步骤见 Extended 的 docs/UPGRADE-FROM-SIPVOICE.md。

## 怎么选

| 你要做的事 | 选哪个 | 为什么 |
|---|---|---|
| 一个号码打进来，AI 接听对话 | **Standalone** | 一个二进制，装完就注册，没有 PBX |
| 要收发传真 | **Extended** | T.38 与 Spandsp 生态成熟，没必要重造 |
| 多部分机内部互拨 | **Extended** | dialplan 已经写好 |
| 公网运营商对接 | **Standalone** | 少一层，TLS/SRTP 路线更直接 |
| 挂到已有企业 PBX 后面 | 都可以 | Extended 用 AudioSocket，Standalone 直接当 SIP 终端 |
| Windows 上想跑 | **Standalone** | `.exe` 双击就能开面板 |

一句话：**不需要传真和分机管理，就用 Standalone。**

## 两条路线的差别

| | Standalone | Extended |
|---|---|---|
| SIP 信令 | 自研（`internal/sipproto`） | Asterisk |
| RTP 媒体 | 自研（`internal/rtpmedia`） | Asterisk AudioSocket |
| 外部依赖 | **无** | Asterisk 20+ |
| 部署产物 | 单文件 7.7 MB | deb / 安装脚本 + Asterisk |
| 跨平台 | Linux / Windows | 仅 Linux |
| 传真 | 无 | 支持 |
| 话机管理 | 无 | 支持 |
| 内置注册服务器 | 规划中 | Asterisk 承担 |
| 并发通话 | 受单进程资源限制 | Asterisk 承担 |
| 版本线 | v1.x | v2.x |

## 共用的部分

两条路线共用同一套 AI 与业务逻辑：

```
internal/adapters/    ASR / TTS / 对话 适配器
internal/config/      配置结构 + 密钥加密（AES-256-GCM）
internal/session/     按主叫号码保留上下文
internal/pipeline/    ASR → LLM → TTS 回合编排
internal/webui/       面板
```

改 AI 相关功能时两边都要同步，用 `tools/sync-shared.sh` 检查差异。

## 支持的 AI 后端

| 环节 | 可选 |
|---|---|
| 对话 | DeepSeek / 通义千问 / OpenAI 兼容 |
| ASR | **DeepSeek 语音识别** / 硅基流动 SenseVoice / 本地 whisper.cpp |
| TTS | **DeepSeek 语音合成**（stella / tide）/ 硅基流动 CosyVoice2 / edge-tts |
| 端到端语音 | Qwen-Omni 系列 |

DeepSeek 的 ASR/TTS 是语音工具 API，**和对话共用同一把密钥**，只想挂一个账单时最省事。

## 快速开始

### Standalone

```bash
# 编译（需 Go 1.24+，无第三方依赖）
cd Standalone
go build -o agentsip ./cmd/voicebridge

# 运行
./agentsip -mode agent -config config.json -web 0.0.0.0:8080
```

打开 `https://<主机>:8080`，在「SIP」页填号码、密码、注册服务器，保存即生效。

### Extended

```bash
cd Extended
sudo ./deploy/install.sh
```

详见 `Extended/README.md`。

## 版本

采用四段式 `x.y.z.*`，两条路线统一到 2.x：

| 路线 | 当前版本 | 状态 |
|---|---|---|
| Standalone | **2.0.0** | 自研栈跑通真实通话：注册、接听、双向音频、多轮对话、DTMF、挂断 |
| Extended | **2.2.0** | 稳定运行中，服务名 `agentsip-pbx`，支持传真、话机管理、配置导入导出、系统备份 |

| 段 | 含义 |
|---|---|
| `x` | 大版本（重大功能或架构重做），两条路线**共享进度** |
| `y` | 功能更新，各自推进 |
| `z` | bug 修复，不强制对齐 |
| `*` | 能力边界标识，`.sa<n>` / `.ext<n>` |

完整规则与示例见 [VERSIONING.md](./VERSIONING.md)。

### Standalone 已验证

在真实网络环境下用语音网关拨号验证：

```
注册      1002 → sip.wuriweb.cn         ✅
接听      INVITE → 180 → 200 → ACK       ✅
媒体      双向 G.711 RTP                 上行 2285 帧 / 下行 1878 帧
对话      多轮问答，语义连贯              ASR 0.8s + LLM 0.9s + TTS 2.3s
DTMF      RFC 4733 事件识别               ✅
挂断      BYE 正常释放                    ✅
```

### Standalone 还没做

- 外呼（AI 主动回拨）：代码已写，未做真实环境验证
- SIP over TLS / SRTP：公网部署前需要
- TCP 传输：部分运营商强制要求
- 真实 NAT 穿越：对称 RTP 已实现，缺公网实测

## 目录约定

```
Agent-SIP/                 本仓库（单一 git 仓库）
├── Standalone/            主线 · 自研 SIP 栈
├── Extended/              扩展 · Asterisk 架构
├── tools/sync-shared.sh   共享模块差异检查
├── VERSIONING.md          版本迭代规则
├── HISTORY.md             合并前的旧提交号与历史摘要
└── .github/workflows/     CI：按路径触发，互不干扰
```

两个子目录**各自可独立 `go build`**，不含 submodule。
共享代码用复制 + CI 一致性检查维护，改 AI 层时两边都要同步。

## 构建与发布

CI 配置在两处，语言不同但做同一件事——把两条路线都构建出来：

| 平台 | 配置文件 | 触发方式 | 产物 |
|---|---|---|---|
| GitHub Actions | `.github/workflows/build.yml` | 按路径；tag 全量 | 自动挂到 Release |
| Gitee Go | `.workflow/agentsip-build.yml` | 全量 | 流水线制品库 |

```bash
# 本地验证
cd Standalone && go vet ./... && go test ./...
cd ../Extended  && go vet ./... && go test ./...
cd .. && ./tools/sync-shared.sh     # 检查两边 AI 层差异
```

发版流程、Gitee 流水线启用步骤、常见问题见 [docs/RELEASING.md](./docs/RELEASING.md)。

## 许可


MIT。第三方组件的许可见各仓库内的 `THIRD_PARTY_NOTICES.md`。
