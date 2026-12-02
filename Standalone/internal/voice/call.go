package voice

import "time"

// Frame 是传输层交给对话层的一帧。
//
// 三种情况互斥：
//   - PCM 非空：一帧 8kHz/16bit 单声道音频；
//   - DTMF 非空：收到一个按键；
//   - Hangup 为 true：对端挂断。
type Frame struct {
	PCM    []int16
	DTMF   string
	Hangup bool
}

// Call 是对话层需要的最小传输能力。
//
// 只要实现这 6 个方法，Agent 就能在任何传输层上跑：
// AudioSocket（兼容入口）、自研 SIP/RTP（主入口），或者将来的 WebRTC。
type Call interface {
	// ReadFrame 阻塞读下一帧；连接结束时返回错误。
	ReadFrame() (Frame, error)
	// WriteAudio 输出 8kHz/16bit 单声道 PCM。
	WriteAudio(pcm []byte) error
	// Hangup 主动挂断。
	Hangup()
	// LastWrite 返回最近一次成功写音频的时间（用于判断是否在播报）。
	LastWrite() time.Time
	// Caller 返回主叫号码（会话键、回拨都靠它）。
	Caller() string
	// IsCallback 表示这通电话是系统主动外呼（跳过开场问候）。
	IsCallback() bool
	// FramesIn / FramesOut 用于通话统计。
	FramesIn() int64
	FramesOut() int64
	// Started 返回通话开始时间。
	Started() time.Time

	// SetPlaying 标记当前是否正在播放音频。
	//
	// 为什么要这个：静音填充 goroutine 每 20ms 检查 LastWrite，
	// 超过 20ms 就补一帧静音。而播放是按 20ms 节拍写，
	// 两个 ticker 相位不同，填充会插进播放的帧之间，
	// 对端收到「语音帧|静音帧|语音帧」，听感就是吞字。
	// LastWrite 只能表达「刚写过」，表达不了「正在写」。
	SetPlaying(bool)
	// Playing 返回当前是否正在播放音频。
	Playing() bool
}
