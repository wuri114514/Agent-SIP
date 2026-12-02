package main

import (
	"encoding/binary"
	"time"

	"agentsip/internal/audiosock"
	"agentsip/internal/voice"
)

// audioCall 把 AudioSocket 连接适配成 voice.Call。
//
// 这是「兼容入口」：前面挂 Asterisk / FreeSWITCH 时走这条路，
// 自研 SIP 栈走 sipphone.Call，两者对 Agent 完全等价。
type audioCall struct {
	c *audiosock.Conn
}

// ReadFrame 读一帧并转换成 voice.Frame。
func (a audioCall) ReadFrame() (voice.Frame, error) {
	fr, err := a.c.ReadFrame()
	if err != nil {
		return voice.Frame{}, err
	}
	switch fr.Type {
	case audiosock.TypeSlin8k:
		pcm := make([]int16, len(fr.Payload)/2)
		for i := range pcm {
			pcm[i] = int16(binary.LittleEndian.Uint16(fr.Payload[i*2:]))
		}
		return voice.Frame{PCM: pcm}, nil
	case audiosock.TypeDTMF:
		return voice.Frame{DTMF: string(fr.Payload)}, nil
	case audiosock.TypeHangup:
		return voice.Frame{Hangup: true}, nil
	}
	return voice.Frame{}, nil
}

// WriteAudio 直接转发 PCM。
func (a audioCall) WriteAudio(pcm []byte) error { return a.c.WriteAudio(pcm) }

// Hangup 挂断。
func (a audioCall) Hangup() { a.c.Hangup() }

// LastWrite 返回最近写入时间。
func (a audioCall) LastWrite() time.Time { return a.c.LastWrite() }

// Caller 返回主叫号码（来自 Asterisk 的 CALLERID）。
func (a audioCall) Caller() string { return a.c.Caller }

// IsCallback 判断是否为系统主动外呼（拨号方案写的 .flag 标记）。
func (a audioCall) IsCallback() bool { return audiosock.IsFlagged(a.c.UUID) }

// FramesIn / FramesOut 用于统计。
func (a audioCall) FramesIn() int64  { return a.c.FramesIn }
func (a audioCall) FramesOut() int64 { return a.c.FramesOut }

// Started 返回通话开始时间。
func (a audioCall) Started() time.Time { return a.c.Start }

// SetPlaying 标记当前是否正在播放音频（转给 audiosock.Conn）。
func (a audioCall) SetPlaying(v bool) { a.c.SetPlaying(v) }

// Playing 返回当前是否正在播放音频。
func (a audioCall) Playing() bool { return a.c.Playing() }
