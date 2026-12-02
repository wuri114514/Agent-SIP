package sipphone

import (
	"context"
	"errors"
	"log"
	"sync"
	"sync/atomic"
	"time"

	"agentsip/internal/rtpmedia"
	"agentsip/internal/sipproto"
	"agentsip/internal/voice"
)

// ErrCallEnded 表示通话已结束。
var ErrCallEnded = errors.New("sipphone: 通话已结束")

// Call 是一通通话，实现 voice.Call。
type Call struct {
	phone *Phone
	dlg   *sipproto.Dialog
	rtp   *rtpmedia.Session

	caller   string
	started  time.Time
	callback bool

	framesIn  atomic.Int64
	framesOut atomic.Int64
	lastWrite atomic.Int64

	// playing 为 true 时，静音填充要让路（见 voice.Call 的同名说明）。
	playing atomic.Bool

	hangupOnce sync.Once
	closeOnce  sync.Once
	closed     chan struct{}
	closeMu    sync.Mutex

	// 上行音频预取缓冲：ReadFrame 与底层的 PCM 通道之间
	pending []voice.Frame
}

// ReadFrame 读下一帧。
//
// 上行音频来自 RTP，DTMF 来自 RFC 4733 事件；对话结束则报错。
func (c *Call) ReadFrame() (voice.Frame, error) {
	if c.closed == nil {
		c.initClosed()
	}
	// 先吐预取
	if len(c.pending) > 0 {
		f := c.pending[0]
		c.pending = c.pending[1:]
		return f, nil
	}

	for {
		select {
		case <-c.closed:
			return voice.Frame{Hangup: true}, ErrCallEnded
		case pcm := <-c.rtp.PCM():
			c.framesIn.Add(1)
			return voice.Frame{PCM: pcm}, nil
		case d := <-c.rtp.DTMF():
			return voice.Frame{DTMF: d}, nil
		case <-c.dlg.EndedCh():
			return voice.Frame{Hangup: true}, ErrCallEnded
		}
	}
}

// WriteAudio 把 8kHz PCM 发到 RTP。
func (c *Call) WriteAudio(pcm []byte) error {
	select {
	case <-c.closed:
		return ErrCallEnded
	default:
	}
	samples := make([]int16, len(pcm)/2)
	for i := range samples {
		samples[i] = int16(uint16(pcm[i*2]) | uint16(pcm[i*2+1])<<8)
	}
	if err := c.rtp.WritePCM(samples); err != nil {
		return err
	}
	c.framesOut.Add(1)
	c.lastWrite.Store(time.Now().UnixNano())
	return nil
}

// Hangup 挂断。
func (c *Call) Hangup() {
	c.hangupOnce.Do(func() {
		if c.dlg != nil {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			_ = c.dlg.Bye(ctx)
			cancel()
		}
		c.close()
	})
}

// LastWrite 返回最近一次写音频的时间。
func (c *Call) LastWrite() time.Time {
	n := c.lastWrite.Load()
	if n == 0 {
		return c.started
	}
	return time.Unix(0, n)
}

// Caller 返回主叫号码（外呼时为被叫号码）。
func (c *Call) Caller() string { return c.caller }

// IsCallback 表示这是系统主动外呼。
func (c *Call) IsCallback() bool { return c.callback }

// FramesIn / FramesOut 用于统计。
func (c *Call) FramesIn() int64  { return c.framesIn.Load() }
func (c *Call) FramesOut() int64 { return c.framesOut.Load() }

// Started 返回通话开始时间。
func (c *Call) Started() time.Time { return c.started }

// SetPlaying 标记当前是否正在播放音频。
func (c *Call) SetPlaying(v bool) { c.playing.Store(v) }

// Playing 返回当前是否正在播放音频。
func (c *Call) Playing() bool { return c.playing.Load() }

// Dialog 返回底层 SIP 对话（测试/诊断用）。
func (c *Call) Dialog() *sipproto.Dialog { return c.dlg }

// RTP 返回媒体会话。
func (c *Call) RTP() *rtpmedia.Session { return c.rtp }

// initClosed 惰性初始化关闭通道。
func (c *Call) initClosed() {
	c.closeMu.Lock()
	if c.closed == nil {
		c.closed = make(chan struct{})
	}
	c.closeMu.Unlock()
}

// close 释放媒体资源（幂等）。
func (c *Call) close() {
	if c.closed == nil {
		c.initClosed()
	}
	c.closeOnce.Do(func() {
		close(c.closed)
		if c.rtp != nil {
			_ = c.rtp.Close()
			c.phone.releasePort(c.rtp.Port())
		}
		c.phone.decActive()
		log.Printf("[sipphone] 通话结束：%s（上行 %d 帧 / 下行 %d 帧）",
			c.caller, c.framesIn.Load(), c.framesOut.Load())
	})
}

// 编译期检查接口实现。
var _ voice.Call = (*Call)(nil)
