# Agent-SIP

A lightweight SIP client kit that puts phone calls into your AI agent.

Agent-SIP does one thing: **let a human call and talk to an AI**. No PBX, no fax,
no extension bookkeeping. One binary and two config fields later, the caller is
talking to your agent.

## Relationship to SIPVoice

Agent-SIP is derived from [SIPVoice](https://github.com/wuri114514/sipvoice):

| | SIPVoice | Agent-SIP |
|---|---|---|
| Scope | full telephony voice platform | lightweight SIP ⇄ AI kit |
| Asterisk | required (signalling + media + fax) | not required |
| Fax (receive / send) | yes (T.38 / G.711) | **removed** |
| Extension / phone management | yes (generates pjsip/extensions) | **removed** |
| AI dialogue / sessions / notifications | yes | yes |
| Console | 9 tabs | 7 tabs |

What was removed is gone from the code, not hidden: `internal/fax`,
`internal/phones`, all fax/phone handlers, worker tasks, panel pages and JS.

## Status (v1.0.0)

Done:

- Forked from SIPVoice 2.1.12, trimmed; builds and tests pass
- Voice loop: VAD segmentation, barge-in, ASR → LLM → TTS, beep alignment, playback prefill
- Sessions: per-caller context with configurable TTL and message cap
- Three AI modes: staged (ASR/LLM/TTS), end-to-end realtime model, vision analysis
- Notifications: ServerChan + email
- Console: overview / local models / AI / calls / voice / storage / system
- Config export / import with a version-independent bundle format

Next:

- **Native SIP stack**: built-in UAS/UAC plus an RTP media loop, dropping the
  AudioSocket dependency. The repo already contains `internal/sip` (signalling
  core), `internal/calltest` (UAC + bidirectional RTP) and `internal/media`
  (µ-law, resampling, RTP header) as the starting point.

> In v1.0.0 audio still arrives over AudioSocket: you need a SIP server
> (Asterisk / FreeSWITCH or similar) in front to handle signalling and RTP.
> The native stack will replace that hop.

## Requirements

- Linux (amd64 / arm64) with systemd
- `ffmpeg`, `curl`, CA certificates
- An OpenAI-compatible AI service for chat / ASR / TTS (each may be a different provider)
- Optional: local whisper.cpp models, local edge-tts

## Quick start

```bash
sudo ./install.sh ./voicebridge
# open https://<your-ip>:8080 and create the admin account
# then fill API Base / API Key / models on the "AI" tab
```

## Configuration

`/etc/agentsip/config.json`; secrets live encrypted in `secrets.json`
(AES-256-GCM keyed by `/etc/machine-id`), so `config.json` never holds plaintext keys.

| Env var | Meaning |
|---|---|
| `AGENTSIP_WEB` | console bind address (default `0.0.0.0:8080`) |
| `AGENTSIP_MODELS_DIR` | local ASR models (default `/opt/agentsip/models`) |
| `AGENTSIP_USERS` | users file (default `/etc/agentsip/users.json`) |
| `AGENTSIP_TLS_DIR` | certificate dir (default `/etc/agentsip/tls`) |
| `AGENTSIP_API_KEY` | fallback AI key |

## Config export / import

**System → Config import / export** packs the whole configuration into one JSON
file and loads it back. The bundle format is independent of the app version:
old bundles always load, and sections a build does not know are preserved and
carried back on the next export. See [docs/CONFIG-BUNDLE.md](docs/CONFIG-BUNDLE.md).

## Architecture

```
phone  ──SIP──> [ SIP server ] ──AudioSocket──> Agent-SIP ──HTTP/WSS──> ASR / LLM / TTS
                                                     │
                                                     └── console (8080)
```

Planned native form:

```
phone ──SIP/RTP──> Agent-SIP (built-in UAS/UAC) ──HTTP/WSS──> ASR / LLM / TTS
```

## License

MIT — see [LICENSE](LICENSE).
