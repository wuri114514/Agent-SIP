# 变更记录

Agent-SIP 从 [SIPVoice](https://github.com/wuri114514/sipvoice) 2.1.12 派生，
版本号从 1.0.0 重新起算。

## v2.1.0 — 首字不再被吞 + 开口提示音

### 三个吞首字的根因

一通电话的「第一个字听不到」实际是三个独立问题叠加，逐个定位后修掉：

**1. ASR 侧：VAD 判定期的音频被丢弃**

`vadLoop` 要等 `speech` 累积到 `min_speech_ms`（默认 200ms）才确认
「用户在说话」，原来只把「确认那一刻的当前帧」拼进句子，判定期那 200ms
全部丢掉。中文一个字约 150~300ms，正好落在被丢弃的区间，所以每句话的
首字都没了，而且与「播放结束后等了多久」无关——切点永远在起音处。

修法：加一个滚动 ring 缓存最近 1 秒（含静音），确认发言时整段并入。

**2. TTS 侧：预灌 300ms 打成了一个包**

`play()` 预灌时把 300ms 的 PCM 打成一个包发给 AudioSocket。
`app_audiosocket` 交给 `chan_pjsip` 时按单帧（20ms）处理，大包只取第一帧。
而各家 TTS 开头普遍有 100~300ms 静音，被丢掉的正好是首字起音。

修法：预灌改成按 20ms 分帧循环发送。RTP 路径本来就会自动切分，
但统一行为可以避免两条路径不一致。

**3. 播放侧：静音帧插进了语音中间**

`fillSilence` 每 20ms 检查 `LastWrite`，超过 20ms 就补一帧静音。
播放也按 20ms 节拍写，两个 ticker 相位不同，静音会插进播放的帧之间，
对端收到「语音帧|静音帧|语音帧」，听感同样是吞字。
`LastWrite` 只能表达「刚写过」，表达不了「正在写」。

修法：`Call` 接口加 `SetPlaying/Playing`，播放时置位，`fillSilence` 见到跳过。

### 开口提示音（speech_tone）

TTS 前面加一声「滴」，既是「AI 要说话了」的提示，又能把真正的语音往后推，
不依赖 TTS 是否留静音——换一家不留静音的 TTS 也不会弄巧成拙。

- 独立于 `processing_tone`，有自己的频率/时长/音量/开关
- `speech_tone_gap_ms` 控制滴声与语音的静音间隔
- 面板「通话」页新增 5 个字段，可实时调节

### 打断回声屏蔽窗口

`play()` / `playStream()` 开始后的 `beep_mute_ms` 内不判打断。
对端喇叭放出的声音会经话筒回灌，首字一到就开始播，300ms 后回声正好返回，
`rms` 超过阈值被误判成「用户打断」，AI 只吐一个字就被截断。
加了开口提示音时滴声把首字推后，恰好躲过回声窗口，所以关掉提示音才暴露。

### 接口变化

`voice.Call` 新增两个方法，所有实现都要跟进：

```
SetPlaying(bool)
Playing() bool
```

`sipphone.Call` 与 `audioCall`（AudioSocket 兼容入口）均已实现。

---
## v1.0.0 — 首次分叉：轻量 SIP ⇄ AI 套件

### 定位

Agent-SIP 只做「让人打电话和 AI 说话」。为此把 SIPVoice 里与 PBX 相关的
复杂度整体移除，而不是配置层面关掉。

### 移除

- **传真**：`internal/fax` 整个包（T.30/T.38 编排、TIFF 生成、失败归档、
  邮件通知）、`handlers_fax.go`、`handlers_fax_ai.go`、`faxwatch.go`、
  `mailfax.go`（Email to Fax）、`worker` 里的发传真任务、面板「传真」页。
- **话机管理**：`internal/phones` 整个包（pjsip.conf / extensions.conf 生成、
  台账、模板下载）、`handlers_phones.go`、面板「话机」页。
- **Asterisk 依赖**：`deploy/asterisk/`、日志轮转、sudoers 提权、
  systemd 单元里的 `After=asterisk.service` 与相关 ReadWritePaths。
- 配置项 `session.auto_callback_on_fax`、配置包里 `fax` / `phones` 两个区段。
- 依赖里的 `libtiff-tools`、`imagemagick`、`paps`、`ghostscript`、`fonts-noto-cjk`。

### 保留并调整

- AI 语音链路完整保留：VAD 断句、打断、ASR → LLM → TTS、滴声对齐、播放预灌缓冲。
- 会话系统：按主叫号码保留上下文，TTL 与条数可配。
- 三种接入形态：三步走、端到端语音模型、视觉分析。
- 通知：ServerChan + 邮件。
- 配置导入导出：包格式改为 `agentsip.config-bundle`，区段从 6 个减到 4 个
  （`config` / `secrets` / `mail` / `users`），三条跨版本兼容规则不变。
- 运行时路径统一改为 `/etc/agentsip`、`/var/lib/agentsip`、`/opt/agentsip`，
  与 SIPVoice 可并存而不互相踩配置。
- 环境变量前缀 `SIPVOICE_*` → `AGENTSIP_*`。
- 控制台从 9 个标签页减到 7 个。

### 现状与下一步

v1.0.0 的音频入口仍是 AudioSocket（与 Asterisk 协议兼容），
即前面需要放一个 SIP 服务器处理信令与 RTP。

下一步做**内置 SIP 栈**：仓库里已有 `internal/sip`（信令内核）、
`internal/calltest`（UAC + 双向 RTP）、`internal/media`（µ-law / 重采样 / RTP 头）
作为起点，目标是 UAS/UAC + RTP 媒体循环，彻底去掉 AudioSocket 这一跳。
