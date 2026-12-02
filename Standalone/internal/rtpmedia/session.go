// Package rtpmedia 是 Agent-SIP 自实现的 RTP 媒体层。
//
// 只做「电话语音」需要的部分：
//   - RTP 收发（UDP），G.711 µ-law / A-law；
//   - 抖动缓冲：乱序重排、丢包跳过、按 20ms 出帧；
//   - RFC 4733 DTMF 事件收发；
//   - 对称 RTP（发往回包的地址），解决 NAT 后的单向音频。
//
// 复用 internal/media 的 RTP 头与 G.711 编解码，不重复实现。
package rtpmedia

import (
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"sync"
	"sync/atomic"
	"time"

	"agentsip/internal/media"
)

// 编码类型。
const (
	CodecPCMU = 0
	CodecPCMA = 8
)

// FrameMS 是一帧的时长（毫秒）。
const FrameMS = 20

// DTMFPayload 是 telephone-event 的默认载荷类型（RFC 4733 常用 101）。
const DTMFPayload = 101

// FrameSamples 是 8kHz 下 20ms 的采样点数。
const FrameSamples = 8000 * FrameMS / 1000 // 160

// Config 是媒体会话参数。
type Config struct {
	// LocalAddr 是本地监听地址（如 0.0.0.0:0 表示随机端口）。
	LocalAddr string
	// PayloadType 是协商好的语音载荷类型：0=PCMU，8=PCMA。
	PayloadType int
	// JitterDepth 是抖动缓冲深度（帧数），建议 4~8。
	JitterDepth int
	// DTMFPT 是 telephone-event 的载荷类型，0 表示不启用。
	DTMFPT int
}

// Session 是一通通话的 RTP 会话。
type Session struct {
	cfg  Config
	conn *net.UDPConn

	remoteIP   string
	remotePort int

	seq      uint16
	ts       uint32
	ssrc     uint32
	sendMu   sync.Mutex
	lastSend atomic.Int64 // UnixNano

	// 抖动缓冲
	jbMu   sync.Mutex
	jbuf   map[uint16]rtpFrame
	jbNext uint16
	jbSet  bool

	// pcm 出口
	pcmCh chan []int16
	dtmf  chan string

	closeOnce sync.Once
	done      chan struct{}
	readErr   error
	pmu       bool // true=µ-law，false=A-law
}

type rtpFrame struct {
	pcm []int16
	at  time.Time
}

// Open 在 cfg.LocalAddr 上开一个 RTP 会话。
func Open(cfg Config) (*Session, error) {
	if cfg.JitterDepth <= 0 {
		cfg.JitterDepth = 6
	}
	la, err := net.ResolveUDPAddr("udp", cfg.LocalAddr)
	if err != nil {
		return nil, fmt.Errorf("rtpmedia: 解析本地地址失败: %w", err)
	}
	conn, err := net.ListenUDP("udp", la)
	if err != nil {
		return nil, fmt.Errorf("rtpmedia: 监听失败: %w", err)
	}
	s := &Session{
		cfg:   cfg,
		conn:  conn,
		jbuf:  map[uint16]rtpFrame{},
		pcmCh: make(chan []int16, 64),
		dtmf:  make(chan string, 16),
		done:  make(chan struct{}),
		ssrc:  uint32(time.Now().UnixNano() & 0xffffffff),
		pmu:   cfg.PayloadType != CodecPCMA,
	}
	s.seq = uint16(s.ssrc)
	s.ts = uint32(time.Now().UnixNano() / int64(time.Millisecond))
	go s.readLoop()
	return s, nil
}

// Port 返回本地 RTP 端口。
func (s *Session) Port() int {
	if s.conn == nil {
		return 0
	}
	_, p, _ := net.SplitHostPort(s.conn.LocalAddr().String())
	n := 0
	fmt.Sscanf(p, "%d", &n)
	return n
}

// SetRemote 指定对端媒体地址。
func (s *Session) SetRemote(ip string, port int) {
	s.remoteIP = ip
	s.remotePort = port
}

// Remote 返回对端媒体地址。
func (s *Session) Remote() (string, int) { return s.remoteIP, s.remotePort }

// PCM 返回 PCM 帧通道（每帧 160 点，8kHz）。
func (s *Session) PCM() <-chan []int16 { return s.pcmCh }

// DTMF 返回 DTMF 通道。
func (s *Session) DTMF() <-chan string { return s.dtmf }

// readLoop 收包并推进抖动缓冲。
func (s *Session) readLoop() {
	buf := make([]byte, 2048)
	for {
		n, raddr, err := s.conn.ReadFromUDP(buf)
		if err != nil {
			select {
			case <-s.done:
				return
			default:
				continue
			}
		}
		if n < 12 {
			continue
		}
		// 对称 RTP：首个来包决定回发地址（NAT 后的常见做法）
		if s.remotePort == 0 || s.remoteIP == "" {
			s.remoteIP = raddr.IP.String()
			s.remotePort = raddr.Port
		}
		s.handlePacket(buf[:n])
	}
}

// handlePacket 解析一个 RTP 包。
func (s *Session) handlePacket(pkt []byte) {
	h, err := media.ParseHeader(pkt)
	if err != nil {
		return
	}
	payload := pkt[12:]
	// 处理 CSRC / extension（少数字段，按长度跳过）
	if h.CSRCCount > 0 {
		skip := 4 * int(h.CSRCCount)
		if len(payload) < skip {
			return
		}
		payload = payload[skip:]
	}
	if h.Extension {
		if len(payload) < 4 {
			return
		}
		extLen := int(binary.BigEndian.Uint16(payload[2:4])) * 4
		if len(payload) < 4+extLen {
			return
		}
		payload = payload[4+extLen:]
	}
	if len(payload) == 0 {
		return
	}

	// DTMF（RFC 4733）
	if s.cfg.DTMFPT != 0 && int(h.PayloadType) == s.cfg.DTMFPT {
		if d, ok := decodeDTMF(payload); ok && h.Marker {
			select {
			case s.dtmf <- d:
			default:
			}
		}
		return
	}

	// 语音：解 G.711 成 PCM
	if int(h.PayloadType) != s.cfg.PayloadType {
		return
	}
	pcm := media.PCMU2Linear(payload)
	if !s.pmu {
		pcm = alawToLinear(payload)
	}
	s.putFrame(h.SequenceNumber, pcm)
}

// mu_put 把帧放进抖动缓冲。
// putFrame 把一帧放进抖动缓冲并按序推出。
func (s *Session) putFrame(seq uint16, pcm []int16) {
	s.jbMu.Lock()
	defer s.jbMu.Unlock()

	if !s.jbSet {
		s.jbNext = seq
		s.jbSet = true
	}
	// 太旧的帧直接丢
	if seqBefore(seq, s.jbNext) {
		return
	}
	if len(s.jbuf) < 256 {
		s.jbuf[seq] = rtpFrame{pcm: pcm, at: time.Now()}
	}
	s.pumpLocked()
}

// pumpLocked 按序把可出的帧推出（调用方持锁）。
func (s *Session) pumpLocked() {
	for {
		f, ok := s.jbuf[s.jbNext]
		if ok {
			delete(s.jbuf, s.jbNext)
			s.jbNext++
			select {
			case s.pcmCh <- f.pcm:
			default:
				// 下游堵住就丢帧，避免无限堆积
			}
			continue
		}
		// 缺口：只有在缓冲里已有「更后面」的帧，且缺口超过深度时才跳过
		if len(s.jbuf) == 0 {
			return
		}
		var maxSeq uint16
		first := true
		for k := range s.jbuf {
			if first || seqAfter(k, maxSeq) {
				maxSeq = k
				first = false
			}
		}
		gap := uint16(maxSeq - s.jbNext)
		if int(gap) <= s.cfg.JitterDepth {
			return // 还在等这一帧
		}
		// 等太久了：视为丢包，前进
		s.jbNext++
	}
}

// WritePCM 把 PCM（8kHz）编码后按 20ms 分帧发出去。
func (s *Session) WritePCM(pcm []int16) error {
	s.sendMu.Lock()
	defer s.sendMu.Unlock()
	if s.remotePort == 0 || s.remoteIP == "" {
		return errors.New("rtpmedia: 对端地址未知")
	}
	addr := &net.UDPAddr{IP: net.ParseIP(s.remoteIP), Port: s.remotePort}
	pt := uint8(s.cfg.PayloadType)

	for off := 0; off < len(pcm); off += FrameSamples {
		end := off + FrameSamples
		if end > len(pcm) {
			end = len(pcm)
		}
		chunk := pcm[off:end]
		var payload []byte
		if s.pmu {
			payload = media.Linear2PCMU(chunk)
		} else {
			payload = linearToAlaw(chunk)
		}
		h := media.Header{
			Version:        2,
			PayloadType:    pt,
			SequenceNumber: s.seq,
			Timestamp:      s.ts,
			SSRC:           s.ssrc,
		}
		pkt := append(h.Marshal(), payload...)
		if _, err := s.conn.WriteToUDP(pkt, addr); err != nil {
			return err
		}
		s.seq++
		s.ts += FrameSamples
	}
	s.lastSend.Store(time.Now().UnixNano())
	return nil
}

// SendSilence 发一帧静音（部分对端在长时间无包时会挂断）。
func (s *Session) SendSilence() error {
	sil := make([]int16, FrameSamples)
	return s.WritePCM(sil)
}

// LastSend 返回最近一次发送时间。
func (s *Session) LastSend() time.Time {
	n := s.lastSend.Load()
	if n == 0 {
		return time.Time{}
	}
	return time.Unix(0, n)
}

// SendDTMF 发送一个 RFC 4733 DTMF 事件。
func (s *Session) SendDTMF(digit string) error {
	if s.cfg.DTMFPT == 0 {
		return errors.New("rtpmedia: 未协商 telephone-event")
	}
	code, ok := dtmfCode(digit)
	if !ok {
		return fmt.Errorf("rtpmedia: 不支持的 DTMF %q", digit)
	}
	s.sendMu.Lock()
	defer s.sendMu.Unlock()
	if s.remotePort == 0 {
		return errors.New("rtpmedia: 对端地址未知")
	}
	addr := &net.UDPAddr{IP: net.ParseIP(s.remoteIP), Port: s.remotePort}
	dur := uint16(FrameSamples * 10) // 200ms
	start := s.ts
	for i := 0; i < 10; i++ {
		ev := encodeDTMF(code, i == 9, dur, 10)
		h := media.Header{
			Version:        2,
			PayloadType:    uint8(s.cfg.DTMFPT),
			Marker:         i == 0,
			SequenceNumber: s.seq,
			Timestamp:      start,
			SSRC:           s.ssrc,
		}
		if _, err := s.conn.WriteToUDP(append(h.Marshal(), ev...), addr); err != nil {
			return err
		}
		s.seq++
		s.ts += FrameSamples
	}
	return nil
}

// Close 关闭会话。
func (s *Session) Close() error {
	var err error
	s.closeOnce.Do(func() {
		close(s.done)
		err = s.conn.Close()
	})
	return err
}

// seqBefore 判断 a 是否在 b 之前（处理回绕）。
func seqBefore(a, b uint16) bool { return int16(a-b) < 0 }

// seqAfter 判断 a 是否在 b 之后。
func seqAfter(a, b uint16) bool { return int16(a-b) > 0 }
