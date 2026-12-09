# 变更记录

本项目从"电话能打通"一路做到"可发布"，版本号按 **主.次.修订 b构建** 递增。

## v2.2.14 — 传真收发与日志轮转的四个静默故障

这版修的都是「装完看起来一切正常，实际功能不可用、日志里也只有一行
看不懂的报错」的问题。全部在 Ubuntu 22.04 + Asterisk 18.10 上实机验证过。

### 1. 收传真 100% 失败：asterisk 写不进传真目录

对端传真机显示 COMM.ERROR，本机一个 TIFF 都收不到。

```
WARNING res_fax_spandsp.c:
WARNING T.30 Cannot open target TIFF file
'/var/spool/asterisk/fax/20261209-024905.tiff'
```

传真目录要被两个不同用户写：`res_fax_spandsp` 以 `asterisk` 身份创建 TIFF，
邮件转传真以 `agentsip-pbx` 身份生成 TIFF。install.sh 原来只设成
`asterisk:asterisk 750`（邮件转传真 Permission denied），后来改成
`agentsip-pbx:agentsip-pbx 755`（收传真挂），**两个用户从没在任何一边
同时可写**。

修法：目录归 `agentsip-pbx` 组给组写权限，把 `asterisk` 拉进这个组，
并在 bind mount 之后重新落实一次权限。

### 2. 重装后传真目录变成 //deleted

`uninstall.sh --purge` 之后再装，传真与邮件转传真全部静默失败，
连 root 都写不进目录：

```
findmnt /var/spool/asterisk/fax
/dev/vda1[/var/lib/agentsip-pbx/fax//deleted]
```

根因：`--purge` 直接 `rm -rf` 了 bind mount 的源目录，挂载还指着已被
删除的 inode，fstab 里的记录也没清。

修法：删除目录**之前**先 umount，并把 fstab 里对应的 bind 记录一并移除。
用 awk 精确匹配，不会误删其它挂载。

### 3. 日志涨到 4.3 GB：logrotate 文件名写错

```
logrotate 配置写: /var/log/asterisk/messages.log
实际文件叫:       /var/log/asterisk/messages
```

logger.conf 的输出目标是 `messages`，落地文件没有 `.log` 后缀。
logrotate 找不到文件就静默跳过，日志一路涨到 4.3 GB。

同一个错误出现在三处：`deploy/logrotate-asterisk`、
`agentsip-pbx-storage-apply.sh` 生成的配置、以及 Go 侧读日志的路径
（`fax.ReadLastResult` 与面板「日志占用」统计都因读不到文件而恒为空）。

### 4. 重装时 install.sh 静默中止

```
useradd: group agentsip-pbx exists
```

`userdel` 删了用户却留着同名组，下次 `useradd` 撞上已存在的组，配合
`set -e` 让安装在这一步中止。

修法：install.sh 组已存在时用 `useradd -g` 挂上去；
uninstall.sh 删用户时把同名组一并删掉。

### 附带：邮件转传真不再收 PDF

Ubuntu 22.04 起 ImageMagick 默认策略禁用 PDF 解码，收进来也转不成 TIFF，
只会变成一条 convert 报错。现在解析阶段就明确拒绝并提示
「PDF 不能直接发传真，请附 JPG/PNG 图片」。

### 实机验证

Ubuntu 22.04 + Asterisk 18.10 完整 --purge 重装流程：

- `uninstall --purge` → 正确解除两个 bind mount、清空 fstab、删组
- `install.sh` → 复用残留组建用户、asterisk 入组、目录 775
- 收传真 → 2 次接收全部成功，落地 2 页 1728px 宽标准 G3 TIFF
- logrotate → 强制测试通过，4.1G 日志截断后正常轮转

---
## v2.2.12 — 三个面板被误标 vision-only，问候语设置看不见

### 问题

这三个面板写了 `data-mode="vision-only"`：

- 异步会话（同一号码保留上下文）
- 开场问候与抢话
- 回拨开场白

而 `applyMode()` 的判定是：

```js
if (m === 'vision-only') show = !realtime && vision;
const vision = !!(cfg.ai && cfg.ai.vision_enabled);
```

AI 视觉功能没开（默认就是关的）时，这三个面板整体隐藏。
但它们跟视觉能力毫无关系 —— 问候语、会话记忆、回拨开场白都是纯语音功能。

### 症状

面板里找不到「开场白」输入框，也无法调整：

- `greeting`（开场白）
- `pre_roll_after_play_ms`（问候后继续收音）
- `beep_prompt` / `beep_mute_ms`（滴声对齐与屏蔽期）
- `play_buffer_ms`（播放预灌缓冲）
- 会话记忆的全部参数
- `callback_greeting`（回拨开场白）

只能通过 API 或直接改 `config.json` 来调。之前排查首字被吞的问题时，
这些参数一直是绕过面板改的，现在才知道是面板被藏了。

### 为什么一直没发现

从 SIPVoice 时代就是这样。开发时视觉功能是开的，面板正常显示，
所以没人注意到这个标记写错了。

### 修法

去掉这三处的 `data-mode`，面板始终显示。两条路线一起改。
`vision-only` 分支仍留在 `applyMode()` 里，将来真有视觉专属面板可直接用。

---
## v2.2.11 — extensions.conf 缺 #include，传真与回拨静默失效

### 问题

全新部署后 `fax-send` / `fax-callback` 两个上下文根本不存在，
但 install.sh 的自检却声称「已生成 extensions_sipfax.conf」——
文件确实生成了，只是没有任何人 include 它。

完整链条：

```
extensions_sipfax.conf 生成但无人 include
  → [fax-send] / [fax-callback] 上下文不存在
  → 传真发不出去、AI 主动回拨拨不通
  → Asterisk 对缺失的 include 只记一行警告
  → install.sh 的「传真拨号方案已加载」自检报 missing
```

用户看到的是一条 `[警告]`，其余全绿，功能却不可用。

### 修法

1. 模板 `extensions.conf` 补上 `#include extensions_sipfax.conf`（新部署直接正确）
2. install.sh 加自愈逻辑：部署后检查一遍，缺 include 就追加（修复已部署的老机器）

自愈放在「生成 extensions_sipfax.conf」之前，保证顺序正确。

### 教训

**注释里描述的行为不等于代码实现了该行为。** install.sh 的注释从第一版就写着
「extensions.conf 里有 #include」，但模板里从来没有这一行，也没有任何代码去补。
写注释时若是描述别处的行为，应该同时有校验把它钉住。

### 验证

Ubuntu 22.04 + Asterisk 18.10 全新部署实测：
- 修复前：dialplan 里没有 fax-send / fax-callback
- 修复后：两个上下文正常加载，fax-send 的 reply/4/i 三个 extension 都在

---
## v2.2.10 — install.sh 改错文件组导致 PJSIP 端点消失

### 问题

上一版为修「面板写配置报 Permission denied」，对 `/etc/asterisk/pjsip.d`
执行了 `chgrp -R agentsip-pbx`。这会把 `transport.conf` 的组从 `asterisk`
改成 `agentsip-pbx`，而它是 `640`——改完 Asterisk 就读不到了。

完整链条：

```
transport.conf 组变 agentsip-pbx
  → asterisk 用户读不到（不在该组）
  → pjsip.conf 的 "#include pjsip.d/transport.conf" 失败
  → 整个 pjsip.conf 解析中断
  → "pjsip show endpoints" 返回 No objects found
  → 话机注册找不到 endpoint，全部失败
  → 但 "pjsip reload" 仍报 Module reloaded successfully
```

用户看到的是「话机突然注册不上」，日志里却没有任何错误。
这个故障在重启后才暴露：改完配置当前进程仍持有旧配置，一旦重启就全没了。

### 修法

`pjsip.d` 只给**目录**组写（面板需要能在里面新建文件），不动目录内的文件；
另外加一条兜底，把 `transport.conf` 纠正回 `root:asterisk 640`。

### 教训

**递归改权限前要看清目录里有什么。** `pjsip.d` 是「面板要写」和
「Asterisk 要读」的交汇点，两者的用户不同，不能用同一条 `-R` 处理。

### 验证

VPS 实测：模拟旧行为后 `transport.conf` 组变 `agentsip-pbx`，
执行新逻辑后恢复 `root:asterisk 640`，asterisk 用户可读，
重启后 11 个端点正常。

---
## v2.2.9 — 首字不再被吞 + 开口提示音

与 Standalone 2.1.0 同一批修复，详见那边的说明。本版在 Extended 上
先行验证（Asterisk + AudioSocket 路径），随后同步到 Standalone。

### 三个吞首字的根因

1. **VAD 判定期音频被丢弃** — 滚动 ring 缓存 1 秒，确认发言时整段并入
2. **预灌 300ms 打成一个大包** — 改成按 20ms 分帧
3. **fillSilence 插帧到语音中间** — `Conn` 加 `playing` 标志，播放时让路

### 新增

- 开口提示音 `speech_tone`（独立配置，面板可调）
- 打断回声屏蔽窗口（复用 `beep_mute_ms`）

### 实测

VPS 上拨号验证通过。调试期间发现客户侧语音网关的音频抑制窗口较长，
最终用 `speech_tone.duration_ms = 300` 配合 `energy_threshold = 1000`
解决问题；这两个值属于部署环境相关，不写死默认值。

---
## v2.1.13 — 接入 DeepSeek 语音工具 API（对话 + ASR + TTS 一套密钥）

### 为什么

之前语音只接了两条路：硅基流动的云端 SenseVoice / CosyVoice2，和
本地 whisper.cpp + edge-tts。前者要单独充值、余额容易见底，后者识别率有限。

DeepSeek 除了对话，还提供语音工具 API，而且**和对话共用同一把密钥**，
这对一台只想挂一个 API 账单的网关很有意义。

### 接口形态（与 OpenAI 兼容协议不同）

```
POST {base}/tools/asr   multipart，字段名 file（16bit PCM WAV）
                        → {"request_id": "...", "text": "...", "duration_ms": 3200}
POST {base}/tools/tts   JSON {text, voice_id, format}
                        → 音频字节（format=wav 返回 audio/wav）
```

- ASR 没有语种参数，自动识别；支持 8k/16k/22.05k/24k/32k/44.1k/48k 采样率
- ASR 单文件上限 8 MiB / 120 秒
- TTS 音色只有两个：`stella`（女声，默认）、`tide`（男声）
- TTS 不支持调节语速

### 改动

- 新增 `internal/adapters/deepseek.go`
  - `DeepSeekASR`：multipart 上传 WAV，解析 `text`
  - `DeepSeekTTS`：请求 `format=wav`，校验 RIFF 头后返回
- `aibuild.BuildASR` / `BuildTTS` 各加 `deepseek` 分支
  - 默认基址 `https://api.deepseek.com/v1`
  - 密钥取 `asr_api_key` / `tts_api_key`，回落到 `api_key`，
    也支持 `DEEPSEEK_API_KEY` 环境变量
- 面板语音页：ASR / TTS 后端下拉各加 DeepSeek 选项（置顶），
  音色字段提示 stella / tide

### 怎么切

面板「语音」页 → ASR 后端选「DeepSeek 语音识别」→ TTS 后端选
「DeepSeek 语音合成」→ 两个 Key 字段都填 DeepSeek 的 `sk-` 密钥 → 保存。

也可以用配置导入导出的 `config` 段直接下发：
`asr_backend=deepseek`、`tts_backend=deepseek`、`tts_voice=stella`。

### 实测

VPS 上真实调用：

```
TTS → 149,804 字节 WAV（stella）
ASR 把这段音频灌回去 → "你好，我是SIP Voice语音助手。"（与原文一致）
```

### 保留的路径

硅基流动、edge-tts、本地 whisper.cpp 三条现有路径**全部保留**，
配置文件里写什么就用什么，不会因为新增后端改变原有行为。旧配置包
（`format_version: 1`）导入后 `asr_backend` / `tts_backend` 仍是原值。

### 关于百炼

也试过阿里云百炼，结论是接不了：

```
GET /compatible-mode/v1/audio/speech          → 404
GET /compatible-mode/v1/audio/transcriptions  → 404
原生 qwen-tts / cosyvoice-v2 的 REST 接口      → 404 / 400 url error
```

百炼的 TTS 只提供 WebSocket 流式协议，要接入需要另写一套长连接客户端，
本次不做。

---
## v2.1.12 — 配置导入导出（跨版本兼容）+ 系统级备份

### 配置包

原来换机或做实验性改动前，只能手工复制 `/etc/agentsip-pbx/*.json`。
问题是：不同版本字段不一样，旧文件进新程序会缺字段或多字段；
新版本多出来的配置被旧程序读到会丢；密钥跟 machine-id 绑定，复制过去解不开。

现在整机配置打成一个 JSON 包，`format` 为 `agentsip-pbx.config-bundle`，
`format_version` 与程序版本解耦。三条规则：

- **版本无关**：读取端只要求 `format_version <= 本实现版本`，老包永远能进新程序。
- **向后兼容**：区段可选，缺区段跳过、缺字段用默认值补。
- **向前兼容**：不认识的区段不报错也不丢弃，原样存进
  `config-bundle.extra.json` 旁挂，下次导出自动并回，往返无损。

于是以后加新功能只要往 `sections` 加一个 key，旧程序照样能搬运配置。
约定写在 `docs/CONFIG-BUNDLE.md`。

安全行为：导出默认不含密钥；导入前自动备份到 `backups/pre-import-*`；
单区段失败不影响其它区段；已有账号不覆盖；密钥导入后按本机重新加密。

面板：「系统」→「配置导入 / 导出」，可导出、先校验、导入并应用，
报告按区段列出 applied/skipped/failed。

### 系统级备份工具

`deploy/agentsip-pbx-backup.sh` 装到 `/usr/local/bin/agentsip-pbx-backup`：

```
agentsip-pbx-backup config        配置级（约 13MB / 5 秒）
agentsip-pbx-backup full          全盘（约 2GB，含 /usr /etc /opt /root /data）
agentsip-pbx-backup list|verify|prune [N]
```

产物落 `/data/backups/`，附 `.sha256` 与 `.manifest`（版本、手动安装包列表、
磁盘占用）。全盘备份排除虚拟文件系统、缓存、snapd、journal、ASR 模型与备份自身。

### 顺带

- `fax` 包新增 `LoadFrom` / `SaveTo`，传真配置可写到任意目录。
- `phones.Store` 新增 `Replace`：整体替换台账（导入语义）。

## v2.1.1 — 修复「邮局设置保存后不生效」

现象：在「邮局设置」里填好 SMTP / IMAP，点保存或点测试，刷新后配置没了。

三个原因叠在一起：

1. **测试按钮不落盘**：`test-receive` / `test` 只在**成功**时才保存，失败直接 return。
   用户填完点「测试收信」，IMAP 连不上（域名写错、授权码不对），刚填的服务器、
   账号、授权码全部丢失，看起来就是"保存不了"。
2. **缺块被当成清空**：`POST /api/mail` 是整份覆盖。升级前打开的旧页面提交的
   配置里没有 `receive` 块，服务端解码成零值写回，把已存的收信配置抹掉。
3. **面板 HTML 没有缓存指令**：面板是编译进二进制的，升级后浏览器可能继续用
   旧页面（旧 JS 没有新字段、新按钮），点保存自然"没反应"。

修复：

- 保存按钮与两个测试按钮一律**先落盘、再执行**，测试失败也不丢用户输入；
- 请求里缺少 `primary` / `backup` / `receive` 整块时保留原值，不再清零；
- 面板 HTML 加 `Cache-Control: no-store`，升级后强制取新页面；
- 保存 / 测试成功后回读服务器刷新界面（避免"看着像没保存"）；
- 服务端每次保存记一行不含密码的摘要日志（`[webui] 邮件设置已保存（发信 …，收信 …）`），
  以后排查直接看 journald；
- 保存失败也写日志（此前静默）。

回归测试：保存落盘、缺块保留原值、测试失败仍保存。

## v2.1.0 — Email to Fax：邮件转传真

新增一条入口：把图片用邮件发进来，自动变成传真打给指定分机。

**触发规则**（三条同时满足）：

- 邮件在配置的收信箱里是**未读**状态；
- 主题里带 **`[FAX]`**（大小写不敏感）；
- 发件人命中白名单（精确地址，或 `*@corp.com` 这种域通配）。

**目标号码**写在正文的方括号里，例如「请发到 [2002] 谢谢」。多份附件按顺序合成多页传真。

**图片处理**（ImageMagick，参数已固定，不依赖用户调）：

自动定向 → 白底去透明 → 灰度 → 缩放并居中到 A4@204dpi（1728×2292）→
对比度拉伸 2% → 轻锐化 → 55% 阈值二值化 → G4 压缩。
手机拍的合同、彩色截图、灰底扫描件走一遍就是干净的黑白传真页；PDF 会按页栅格化。

**发送**：复用已有 worker 传真队列，天然串行、失败重试与失败归档都沿用，不会和
AI 主动发传真抢 Asterisk 通道。处理完的邮件标记为已读，失败入队的保持未读、下轮重试。

**实现要点**：

- 零第三方依赖：`internal/mail/imap.go` 是自写的最小 IMAP4rev1 客户端
  （LOGIN / SELECT / UID SEARCH UNSEEN / UID FETCH BODY.PEEK[] / UID STORE \Seen），
  并兼容网易 163/126 要求的 `ID` 命令（不发会被判 Unsafe Login）；
- 解析用标准库 `net/mail` + `mime/multipart`，支持 base64 / quoted-printable、
  嵌套 multipart、HTML-only 正文（去标签后取号码）；
- 控制台「邮局设置」新增收信区：IMAP 服务器/端口/账号/授权码/信箱/轮询间隔/
  白名单/标题关键字/附件上限，另有「测试收信」按钮做登录校验。

**顺带修复**：`mail.json` 可能是安装时由 root 建的 0640 文件，服务以 agentsip-pbx 身份
直接覆盖会 permission denied（面板保存邮件设置一直会失败）。`mail.Store.Save` 改为
「目录内临时文件 + rename」的原子写，既绕过权限问题，也避免面板保存与后台轮询
同时写导致 JSON 被截断。

已知限制：信箱名只支持 ASCII（`INBOX` 够用）；非 UTF-8（如 GBK）主题里的中文会显示乱码，
但不影响 `[FAX]` 判定；不做 IDLE 推送，按设定的间隔轮询（最小 15 秒）。

## v2.0.4 — 保存话机不再打断 AI 回拨与会话记忆

现场现象：分机打 9000 说话正常，但之后 AI 不回拨；用户再打回来问「刚才那张图/那页传真」，
AI 完全不记得。

根因：控制台「话机」页保存时，`phones.Store.RenderExtensions()` 会**整份重写**
`/etc/asterisk/extensions.conf`，而模板里缺了两样：

- `[internal] 9000` 进 `AudioSocket` 之前没有写 `callmap/<uuid>` 主叫号码映射。
  Go 侧 `c.Caller` 恒为空 → `agent.Handle` 不绑定会话（`session.enabled` 形同虚设），
  `faxwatch` 也认不出传真是谁发的 → 既不写会话，也不排回拨任务，且全程无日志。
- 文件末尾没有 `#include extensions_sipfax.conf`，`[fax-send]` / `[fax-callback]`
  整体从运行中的拨号方案里消失，`worker` 的 `originate … reply@fax-callback` 必然失败。

修复：

- 话机模板固定写入 uuid → 主叫号码映射（`AUUID` / `ACALLER` / `System(...callmap...)`），
  并始终 `#include extensions_sipfax.conf`；
- `fax.ApplyDialplan` 现在同时生成 `[fax-send]` 与 `[fax-callback]`。此前回拨上下文
  只存在于手工补丁里，保存一次传真页就会被删掉；
- 保存话机后按当前传真配置重建一遍 `extensions_sipfax.conf`，两份文件的 include
  关系不会再脱节；
- `audiosock` 启动时自建 `/var/lib/agentsip-pbx/callmap` 并起清理循环（10 分钟未消费即删），
  不再依赖安装脚本或 cron 预置；
- 安装自带的 `deploy/asterisk/extensions.conf` 同样补上主叫号码映射；
- `upgrade.sh` 的面板健康检查按 `ExecStart` 里的实际 `-web` 端口探测。
  之前写死 `8080`，用 drop-in 改过端口的机器升级后会误判
  「未就绪」并自动回滚。

回归测试：`internal/phones` 锁住「保存话机不能丢掉 callmap 与 include」，
`internal/fax` 锁住「扩展文件必须同时含发送与回拨上下文、且 callmap 写在 AudioSocket 之前」。

说明：本次不改传真收发协议。T.38 由对端能力协商，终端不支持时 Asterisk 自动回落
G.711；`T.30 Non-ECM carrier not found` 属于链路/终端问题，与本次改动无关。

## v2.0.3 — 部署可靠性修复（干净机器实测驱动）

在全新安装的 Ubuntu 26.04.1（1 核 / 1.6 GB / 无独立数据盘）上从零部署时发现并修复：

- **无数据盘时服务起不来**：`agentsip-pbx.service` 的 `ReadWritePaths` 硬编码 `/data`，
  该目录不存在时 systemd 以 `226/NAMESPACE` 拒绝启动，面板完全打不开。
  改为只列通用路径，并由 `install.sh` 按实际录音目录追加。
- **控制台读传真/录音报 permission denied**：Debian/Ubuntu 的
  `/var/spool/asterisk` 属组为 root，`agentsip-pbx` 即使加入 asterisk 组也缺 `x` 位
  进不去子目录。`install.sh` 与 deb `postinst` 现会修正属组并补 `g+rx`。
- **存储页显示 `/data/recordings` 与 `0 B / 0 B`**：`config.example.json` 无
  `storage` 块时回落到写死默认值，且对不存在目录 `Statfs` 失败。
  现在安装时按实际目录写入 `storage`，后端也做兜底。

打包链路修复：
- `scripts/package.sh` 补齐 `agentsip-pbx.service`、`logrotate-asterisk`、存储脚本、
  `systemd/` 单元与 `asterisk/deploy.sh`（此前缺失会导致 `install.sh` 中断），
  并给脚本正确的执行位
- `deploy/deb/postinst` 补齐 `usermod -aG asterisk`、目录权限、`storage` 初始化、
  存储脚本与清理定时器部署、`storage-apply` 的 sudoers 条目
- `scripts/build-deb.sh` 打包上述新文件；`control.in` 补 `ghostscript` 依赖
- README 中英双版新增 `.deb` 安装章节，推荐 `apt install ./x.deb` 由 apt 解依赖

实测：干净 Ubuntu 上 `tar -xzf` + `sudo bash install.sh` 70 秒完成，服务 active、
控制台可登录、文件与磁盘显示正确；`apt install ./agentsip-pbx_2.0.3_amd64.deb`
安装后同样验证通过（版本、权限、storage、定时器、日志轮转全部正常）。

## v2.0.2 — 面板保存不再覆盖其它区块

- **修复**：在任意一页点「保存」会把其它页设置重置为默认值。
  根因是 `payload()` 只拼装 `audio/ai/agent/realtime/notify` 五块后整份提交，
  而服务端 `POST /api/config` 是覆盖语义，`session`、`storage`、`ai.vision_enabled`
  以及开场问候相关的 agent 字段都不在提交体里，于是被解码成零值。
  现在 `payload()` 以「已保存的完整配置」为底、只覆盖当前控件负责的字段。
- **修复**：`agent.greeting` 在端到端模式下控件不可见时会被写成空串，改为沿用已保存值。
- **修复**：不再硬编码 `notify.on_call_end=false`，改为保留原值。
- 版本号 2.0.2。

## v2.0.1 — 前后端一致性修复

- **新增保存按钮**：语音页 ASR / TTS 区块、「通话 → 处理提示音 & 按键」、「服务商预设」
  此前没有独立保存入口，改完就读不到；现在各自就地保存。
- **温度生效**：对话链路改为读取配置里的 `temperature`（此前写死 0.7，面板调了无效）。
  视觉分析仍固定 0.3，属预期行为。
- **回拨开场白可用**：「生成回拨开场白」「试听」按钮此前未绑定事件，现已接上后端接口。
- **主动回拨先询问**：`callback_policy=ask` 此前与「直接拨」等价，现改为先征询、拨不通再发通知。
- **摘机直通生效**：`hotline` 此前只影响下载的模板文本，现真正生成摘机直拨。
- **默认收件人清空**：`mail.DefaultNotifyTo` 不再预填作者个人邮箱，改为空值强制用户自填。
- 版本号 2.0.1。

## v2.0.0 — 传真、异步会话与工作模式

这是项目的一次大版本更新：新增 4 个子系统、近 2000 行核心代码，
面板重构，并引入了若干**不向后兼容的变更**。

### ⚠️ 不兼容变更（从 1.x 升级务必阅读）

- **密钥改为独立加密存储**
  各服务商 API Key 从 `config.json` 移到 `secrets.json`（AES-256-GCM，
  用 `/etc/machine-id` 派生密钥，换机器无法解密）。
  `config.json` 里不再有明文密钥。
  **升级后请到面板「AI 服务」页确认各 Key 是否还在**——首次保存配置时会自动迁移，
  若曾用旧版本手工改过配置文件，建议重新填一次。

- **新增系统依赖**
  `paps`、`ghostscript`、`fonts-noto-cjk`、`libsox-fmt-mp3`、`python3-venv`。
  `install.sh` 与 `upgrade.sh` 会自动安装；手动部署需自行补齐，
  否则「文本转传真」与 edge-tts 不可用。

- **目录权限调整**
  `/etc/agentsip-pbx` 需要 `2770 root:agentsip-pbx`（组可写）。
  服务以 `agentsip-pbx` 身份保存配置，权限过紧会导致保存失败。

- **传真文件名规则变化**
  接收的传真现在带上主叫号码：`20261125-112812-1003.tiff`。
  旧脚本若按固定格式解析文件名需要调整。

### 📠 传真（新增）

- T.38 / G.711 收发传真，落 TIFF，控制台可预览、下载、转 PDF
- 发送前语音提示，提示词可编辑，TTS 预生成一次反复使用
- DTMF 控制：按 4 拒收、按其他键重试
- 发送失败自动归档到 `fax-failed/`，并可选把传真作为附件邮件通知
- 面板支持把存档传真原样重发

### 🧠 异步会话（新增）

- 按主叫号码保留对话上下文，挂断后仍可续聊
- 保留时长可调（默认 10 分钟），历史条数上限可调（默认 20）
- 历史用标准 `messages` 数组注入，多轮对话效果更好
- 主叫号码通过拨号方案写入 `callmap` 目录，Go 侧按 UUID 查出（读完即删）
- 面板可查看活跃会话、清空单个或全部

### 🤖 AI 主动执行（新增）

- AI 在回复里用标记表达意图，系统识别后转成后台任务：
  - `[FAX:号码:文件名]` —— 把存档里的传真原样发出
  - `[FAXTEXT:号码:文本]` —— 文本渲染成 PDF 再转传真（支持中文）
  - `[CALLBACK:要说的话]` —— 主动回拨
- 后台 worker 每 3 秒轮询，传真发送串行排队
- 发传真失败自动归档 + 邮件通知，最多重试 2 次
- 回拨支持三种策略：ask（直接拨）/ notify（只发通知）/ never
- 回拨流程：开场白 → 传真摘要 → 「请在滴声之后继续通话」→ 滴 → 接进 AI 对话
- 回拨延迟可调（默认 10 秒），给用户走到电话旁的时间

### 👁️ 视觉能力（新增）

- 新传真到达后自动交给视觉模型分析，结果存为同名 `.txt` 并写入会话历史
- 面板「AI 服务」页新增「图片测试」，可对上传区的图片做识别
- 面板传真列表新增「AI 摘要」列，可手动补跑分析
- 「模型支持视觉功能」开关：关闭时传真联动与回拨相关入口一并禁用

### 🎙️ 语音体验

- 新增「滴声对齐」：问候语后播「请在滴声之后说话」+ 滴一声，
  给用户和 VAD 一个明确起点，免提场景明显改善
- 新增「滴声后屏蔽期」滑条（0~2000ms），吃掉扬声器余响避免自激
- 新增「播放预灌缓冲」滑条（0~800ms），解决软电话抖动缓冲欠载导致的
  断流吞字（听感像「嗓子里卡了东西」）
- 问候语后继续收音时长可调，避免用户抢话开头几个字被 ASR 丢掉
- **TTS 默认改用 edge-tts**（本地命令行，免费，音质明显好于云端采样）

### 📮 邮件与通知

- 新增「发信邮局」：支持任意 SMTP，SSL 465 / STARTTLS 587 自动回退
- 通知推送支持双通道并存（ServerChan + 邮局），一个失败另一个兜底
- 通知主题与正文模板可编辑，支持 `{title} {body} {time} {host}` 变量
- 回拨开场白可在面板编辑并一键生成音频

### 🎛️ 控制台

- 重构为 9 个标签页：概览 / 本地语音模型 / AI 服务 / 通话 / 语音 /
  话机 / 传真 / 存储 / 系统
- 新增「工作模式」切换：三步走 ↔ 端到端语音，相关面板自动显隐
- 端到端语音配置在「AI 服务」与「语音」两处均可编辑
- 模型选择改为「搜索框 + 下拉列表」，不再因模型过多被截断
- 各服务商 API Key 独立保存，切换服务商不再串用
- 每个服务商预设旁增加「查看可用模型」链接

### 🔐 安全

- 登录防护：单 IP 连续 5 次失败锁 10 分钟，面板可查看与解封
- 所有 API Key 在接口返回时一律掩码

### 📦 部署

- 新增 `.deb` 安装包与 Docker 镜像
- 存储自动化：数据盘挂载、录音滚动清理、日志轮转
- SFTP 文件管理入口，中文目录别名（传真接收 / 录音文件 / 上传区…）
- `install.sh` 与 `upgrade.sh` 自动补齐新依赖并修正目录权限

## v1.5.1 — 传真链路修复

- **修复 AI 主动发传真失败**：channel originate 的目标写反了。
  正确写法是 Local/reply@fax-send（进入发送逻辑，由 SendFAX 自己拨号），
  而不是先拨目标号码再执行发送。实测 SUCCESS|页=2|速率=14400
- 传真文件名带上主叫号码：20261125-112301-1003.tiff
- 传真分析结果找不到号码时，用「最近来电号码」兜底
- 发送超时从 60 秒改回 180 秒（提示音 + 等待 + 传输需要时间）
- 支持从失败归档目录取出传真重发
- 传真机忙碌时任务排队而不是判失败
- 发传真与回拨拆分提示音：发传真直接传，回拨才播提示
- 新增 ax-callback 拨号上下文供 AI 回拨使用
- 面板「通话」页新增：传真分析后自动回拨开关、回拨延迟（默认 10 秒）
- README 增加路线图章节，记录绘图模型的多模型协作规划
## v1.5.0 — 异步会话与 AI 联动

### 会话记忆
- 按主叫号码保留对话上下文，挂断后仍可续聊（默认 10 分钟，面板可调 1~1440）
- 历史用标准 messages 数组注入，多轮对话效果更好；条数上限可配（默认 20）
- 主叫号码通过拨号方案写入 callmap 目录，AudioSocket 侧按 UUID 查出（读完即删）
- 面板「通话」页可查看活跃会话、清空单个或全部

### AI 主动执行
- AI 在回复里用 \[FAX:号码:文件]\ / \[CALLBACK:要说的话]\ 表达意图，系统识别后转成后台任务
- 后台 worker 每 3 秒轮询，执行发传真与回拨
- 发传真失败自动归档 + 邮件通知，最多重试 1 次（重试复用归档路径）
- 回拨支持三种策略：ask（直接拨）/ notify（只发通知）/ never

### 传真视觉分析
- 新传真到达后自动交给视觉模型分析（每页转 PNG 后逐页识别）
- 结果存为同目录同名 \.txt\，并写入对应号码的会话历史
- 面板传真列表新增「AI 摘要」列，可手动点「分析」补跑

### 其他
- 面板重构：模型 / AI 服务 / 通话 / 语音 四大分区，邮局设置移到「系统」
- 模型下拉框改为「搜索 + select」，191 个模型不再被截断
- 各服务商 API Key 独立保存（provider_keys），切换不再串用
- 服务商预设增加「查看可用模型」静态链接
## v1.4.0 — 传真功能

### 接收
- 新增「传真」页：传真设置、收件列表、预览（每页渲染成图片）、下载
- 600 收传真支持 T.38（UDPTL 4000-4999）与 G.711 回退
- ECM 默认关闭：公网 T.38 丢包会让握手失败（实测 Required）

### 发送
- 面板选一份存档传真 + 目标分机，服务端主动呼叫并发送
- 发送前播放**预生成的提示语音**（只合成一次，避免反复计费）：
  「感谢接听，这是 AI 下发的传真服务。请按传真机上的开始键接收。如果无法接收，请按 4 结束。」
- 播完后等待用户按键，时长面板可调（默认 30 秒）
- 等待期间监听 DTMF：按 4 立即结束，标记为「用户无法接收」
- 结果通过 AstDB 回传（状态/页数/速率/错误），面板实时显示

### 失败处理
- 用户拒绝、呼叫失败、握手失败都会把传真移到失败目录（带目标号码与时间）
- 自动发邮件通知，**TIFF 转 PDF 作附件**
- 每台分机可单独设置收件邮箱，留空用全局默认

### 邮局
- 新增纯 Go SMTP 发信（仅标准库，无第三方依赖、不需 msmtp）
- 支持 SSL 465 与 STARTTLS 587，失败自动回退
- 主邮局 + 备用邮局，主邮局失败自动切换
- 面板「邮局设置」：服务器/端口/加密/账号/授权码/发件人名 + 发送测试邮件
- 授权码 0600 存储，接口回传脱敏
## v1.3.5 — 登录防爆破

公网面板上线 48 小时就被扫了 181 次（多数是境外云主机），据此补上防护：

- 同一 IP 10 分钟内失败 5 次即封禁 10 分钟，封禁期间直接返回 429
- 所有登录成功/失败写日志（IP、用户名、原因、第几次），journalctl 可查
- 登录成功后清零该 IP 计数；记录带过期清理，不会无限增长
- 面板「系统」页新增「登录防护」：查看被封禁 IP 与剩余时间，可手动解封
- 新增 /api/security 接口
## v1.3.4 — 修复控制台保存话机后配置回退

控制台保存话机会重新生成 pjsip.conf / extensions.conf，而模板还是旧版，
导致：
- 传输层被重写成没有 external_media_address 的内联块 → 公网通话单向/无声音
- 拨号方案退回 ${UUID()}（Ubuntu 24.04 的 Asterisk 无 func_uuid）→ AudioSocket 直接失败

修复：
- transport 独立到 /etc/asterisk/pjsip.d/transport.conf，pjsip.conf 只保留 #include，
  控制台保存不再覆盖 NAT 配置
- 控制台生成的拨号方案改用 uuidgen、带 + 前缀兼容、录音走 AstDB（与手工模板一致）
- install.sh 自动生成 transport.conf（探测公网 IP 与本地网段），并把老配置的内联
  transport 迁移出去

## v1.3.3 — 存储与日志保留

- 数据盘：自动识别 /data 挂载点，把录音、传真目录绑定过去（无数据盘时落在 /var/lib/agentsip-pbx）
- 通话录音：9000 加 MixMonitor，录音写入 monitor 目录
- 滚动覆盖：systemd timer 每 5 分钟检查，录音目录超过 5G 删除最旧文件到 90%
  额度可在 /etc/default/agentsip-pbx-rec 调整
- 日志轮转：/etc/logrotate.d/asterisk 改为按大小（50M）切分、压缩、保留 5 份，
  解决 messages.log 无限增长
- **面板新增「存储」页**：录音开关、录音目录、5G 额度、日志上限/份数都可直接在面板修改，
  带当前占用展示与「立即清理 / 立即轮转」按钮
- 面板通过 AstDB（agentsip-pbx/rec、agentsip-pbx/rec_dir）控制拨号方案是否录音
- 安装脚本自动完成以上配置
## v1.3.2 — 稳定性修复（云主机实测）

- 修复 AudioSocket 写帧拆包：头和负载合并为一次 write，
  解决 Asterisk 20.x 上"接通 0.6 秒就断、没有声音"的问题
- 新增静音填充，保证连接上每 20ms 至少一帧
- 打断增加 200ms 宽限，避免模型生成期间被环境音整轮取消
- 拨号方案改用 uuidgen（Ubuntu 24.04 的 Asterisk 不带 func_uuid）
- 拨号方案兼容客户端自动添加的 + 前缀
- 600 传真去掉 faxdetect（明确收传真时反而会报 no fax extension）
- 依赖增加 uuid-runtime

## v1.3.1 — 打包与分发

- 新增 `.deb` 安装包（amd64 / arm64）：`scripts/build-deb.sh`，dpkg 管理依赖与卸载，postinst 负责建用户、部署 Asterisk 配置、启动服务
- 新增 Docker 镜像（Asterisk + voicebridge 一体）：`Dockerfile` + `docker/entrypoint.sh`，实测容器内完整通话链路可用
- 发布流程改为 tag 触发，自动附带 tar.gz 与 deb
- `.deb` 的 purge 会清理 /etc/agentsip-pbx 与用户；remove 保留配置

## v1.3.0 — 部署收尾

- 新增发布包与一键部署：`install.sh`（幂等）、`upgrade.sh`（失败自动回滚）、`uninstall.sh`
- `install.sh` 首次安装约 43 秒，重复执行 3~4 秒
- 从零验证中发现并修复：
  - `/etc/asterisk` 被删后 dpkg 不补 conffiles → 自动 `--reinstall asterisk-config`
  - Asterisk 22 启动后 PJSIP 端点偶发为空 → systemd drop-in 自动 `pjsip reload`
- 支持 linux/amd64 与 linux/arm64 交叉编译

## v1.2.0 — 端到端语音与告警

- 接入阿里云百炼 **Qwen-Omni-Realtime**（WebSocket，Manual 模式配合自研 VAD/打断）
  - 实测建会话 ~230ms，首包 520~790ms，18 秒回复在 3.9 秒内流完
- 自研 WebSocket 客户端（`internal/ws`）与 IPv4 优先拨号（`internal/netutil`），保持零第三方依赖
- ServerChan 告警推送（启动 / 云端失败 / 磁盘 >90%，同类 5 分钟去重）

## v1.1.0 — 服务商适配与在线测试

- 11 家服务商预设；对话 / ASR / TTS 可各选各的服务商
- 在线拉取模型列表（OpenAI 兼容 `/models`、Ollama `/api/tags`），模型框可输入可下拉
- 在线测试：TTS 合成试听、ASR 上传或录音识别（ffmpeg 转 16k）
- 修复云端首包慢：共享连接池 + 每 60 秒保活，面板 ASR 20s → 0.9s

## v1.0.1 — 控制台修复

- 修复前端脚本被 shell 转义破坏导致的"面板像是断连"
- 话机列表只显示 IP，不再显示整串 SIP URI

## v1.0.0 — 电话体验补齐

- 处理中提示音（频率/间隔/时长/音量可调）
- DTMF 控制：`0` 打断、`9` 挂断，按键可配
- 话机台账：增删改、注册状态、配置模板下载、互播策略、摘机直通，一键生成 Asterisk 配置并 reload
- 长回复默认不截断

## v0.9.0 — 云端语音

- ASR 接入硅基流动 SenseVoice，TTS 接入 CosyVoice2（OpenAI 兼容）
- 用真人录音做 CER 实测：SenseVoice 1.6~7.4%（0.7~1.2s）

## v0.8.0 — 安全与账号

- 控制台 HTTPS（自签 ECDSA，可在面板导入自有证书）
- 账号管理：新增/删除/改名/改密，PBKDF2 存储

## v0.7.0 — 鉴权

- 控制台口令认证与会话 Cookie，首次部署强制创建管理员
- 面板改为监听 `0.0.0.0:8080`，局域网可直接访问

## v0.6.0 — 控制台成型

- 五个标签页：概览 / 模型 / AI / 语音 / 系统
- 服务器探针、本地 whisper 模型管理（下载/上传/启用/删除）

## v0.5.0 — 并发与稳定性

- 并发验证与容量边界；修复 SIGTERM 杀不掉的问题

## v0.4.x — 真实链路

- 接入 DeepSeek，本地 whisper.cpp，edge-tts；简体中文提示词
- 修复 systemd `ProtectSystem` 导致配置写不进去

## v0.3.0 — 语音链路成型

- AudioSocket 媒体桥、VAD 断句、打断、ASR→LLM→TTS 回合
- 内嵌 WebUI、systemd 服务与一键安装

## v0.2.0 — Asterisk 接入

- Asterisk 22 安装与 PJSIP 配置（1001/1002、9000 AI、600 传真）
- AudioSocket 协议与自研 calltest

## v0.1.0 — 信令闭环

- SIP/OPTIONS/REGISTER/INVITE 与 RTP、G.711 编解码
- OpenAI 兼容的 ASR/TTS/Chat 适配器骨架
