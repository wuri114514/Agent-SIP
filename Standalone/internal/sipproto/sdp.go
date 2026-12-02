package sipproto

import (
	"fmt"
	"strconv"
	"strings"
)

// 常用载荷类型。
const (
	PayloadPCMU           = 0   // G.711 µ-law
	PayloadPCMA           = 8   // G.711 A-law
	PayloadTelephoneEvent = 101 // RFC 4733 DTMF
)

// Codec 描述 SDP 里的一条媒体编码。
type Codec struct {
	PayloadType int
	Name        string // PCMU / PCMA / telephone-event
	ClockRate   int
	Channels    int
}

// Media 是一路媒体描述。
type Media struct {
	Type   string // audio
	Port   int
	Proto  string // RTP/AVP
	Codecs []Codec
	// Direction 为 sendrecv / sendonly / recvonly / inactive
	Direction string
}

// Session 是最小 SDP 会话。
type Session struct {
	Address string // 连接地址（c= 行），通常是本机 IP
	Media   []Media
}

// Build 生成 SDP 文本。
//
// Address 为空时用 0.0.0.0（多数对端会按对称 RTP 处理，不必强填公网地址）。
func (s Session) Build() []byte {
	addr := s.Address
	if addr == "" {
		addr = "0.0.0.0"
	}
	var b strings.Builder
	b.WriteString("v=0\r\n")
	fmt.Fprintf(&b, "o=- %d %d IN IP4 %s\r\n", 1, 1, addr)
	b.WriteString("s=Agent-SIP\r\n")
	fmt.Fprintf(&b, "c=IN IP4 %s\r\n", addr)
	b.WriteString("t=0 0\r\n")

	media := s.Media
	if len(media) == 0 {
		media = []Media{DefaultAudio(0)}
	}
	for _, m := range media {
		proto := m.Proto
		if proto == "" {
			proto = "RTP/AVP"
		}
		typ := m.Type
		if typ == "" {
			typ = "audio"
		}
		var pts []string
		for _, c := range m.Codecs {
			pts = append(pts, strconv.Itoa(c.PayloadType))
		}
		fmt.Fprintf(&b, "m=%s %d %s %s\r\n", typ, m.Port, proto, strings.Join(pts, " "))
		for _, c := range m.Codecs {
			name := c.Name
			if name == "" {
				name = CodecName(c.PayloadType)
			}
			rate := c.ClockRate
			if rate == 0 {
				rate = 8000
			}
			fmt.Fprintf(&b, "a=rtpmap:%d %s/%d\r\n", c.PayloadType, name, rate)
			if c.Channels > 1 {
				fmt.Fprintf(&b, "a=fmtp:%d 0-15\r\n", c.PayloadType)
			}
		}
		dir := m.Direction
		if dir == "" {
			dir = "sendrecv"
		}
		fmt.Fprintf(&b, "a=%s\r\n", dir)
		fmt.Fprintf(&b, "a=ptime:20\r\n")
	}
	return []byte(b.String())
}

// DefaultAudio 生成一路标准音频媒体（PCMU + PCMA + telephone-event）。
func DefaultAudio(port int) Media {
	return Media{
		Type:  "audio",
		Port:  port,
		Proto: "RTP/AVP",
		Codecs: []Codec{
			{PayloadType: PayloadPCMU, Name: "PCMU", ClockRate: 8000},
			{PayloadType: PayloadPCMA, Name: "PCMA", ClockRate: 8000},
			{PayloadType: PayloadTelephoneEvent, Name: "telephone-event", ClockRate: 8000},
		},
	}
}

// CodecName 返回常见载荷类型名。
func CodecName(pt int) string {
	switch pt {
	case PayloadPCMU:
		return "PCMU"
	case PayloadPCMA:
		return "PCMA"
	case PayloadTelephoneEvent:
		return "telephone-event"
	}
	return "unknown"
}

// ParseSDP 解析对端 SDP，取第一路音频。
//
// 只关心：连接地址、端口、可用的 G.711 载荷类型、方向。
// 解析不出来的字段留空，不报错——真实设备发的 SDP 五花八门。
func ParseSDP(body []byte) *Session {
	s := &Session{}
	lines := strings.Split(strings.ReplaceAll(string(body), "\r\n", "\n"), "\n")

	var cur *Media
	for _, ln := range lines {
		ln = strings.TrimSpace(ln)
		if ln == "" || len(ln) < 2 || ln[1] != '=' {
			continue
		}
		key, val := ln[0], ln[2:]
		switch key {
		case 'c':
			// c=IN IP4 1.2.3.4
			f := strings.Fields(val)
			if len(f) >= 3 {
				s.Address = f[2]
			}
		case 'm':
			// m=audio 4000 RTP/AVP 0 8 101
			f := strings.Fields(val)
			if len(f) < 3 || !strings.EqualFold(f[0], "audio") {
				cur = nil
				continue
			}
			port, _ := strconv.Atoi(f[1])
			m := Media{Type: "audio", Port: port, Proto: f[2]}
			for _, pt := range f[3:] {
				if n, err := strconv.Atoi(pt); err == nil {
					m.Codecs = append(m.Codecs, Codec{PayloadType: n, ClockRate: 8000})
				}
			}
			s.Media = append(s.Media, m)
			cur = &s.Media[len(s.Media)-1]
		case 'a':
			if cur == nil {
				continue
			}
			name, rest, _ := strings.Cut(val, ":")
			switch strings.ToLower(name) {
			case "rtpmap":
				// 0 PCMU/8000
				f := strings.Fields(rest)
				if len(f) < 2 {
					continue
				}
				pt, err := strconv.Atoi(f[0])
				if err != nil {
					continue
				}
				cname, rateStr, _ := strings.Cut(f[1], "/")
				rate, _ := strconv.Atoi(rateStr)
				for i := range cur.Codecs {
					if cur.Codecs[i].PayloadType == pt {
						cur.Codecs[i].Name = cname
						cur.Codecs[i].ClockRate = rate
					}
				}
			case "sendrecv", "sendonly", "recvonly", "inactive":
				cur.Direction = strings.ToLower(name)
			}
		}
	}
	// 回填名称
	for i := range s.Media {
		for j := range s.Media[i].Codecs {
			if s.Media[i].Codecs[j].Name == "" {
				s.Media[i].Codecs[j].Name = CodecName(s.Media[i].Codecs[j].PayloadType)
			}
		}
	}
	return s
}

// AudioPort 返回第一路音频端口，没有则 0。
func (s *Session) AudioPort() int {
	if s == nil || len(s.Media) == 0 {
		return 0
	}
	return s.Media[0].Port
}

// AudioCodecs 返回第一路音频的编码清单。
func (s *Session) AudioCodecs() []Codec {
	if s == nil || len(s.Media) == 0 {
		return nil
	}
	return s.Media[0].Codecs
}

// Negotiate 在「对端提供」与「我们支持」之间选一个双方都能用的语音编码。
//
// 返回选中的载荷类型与其名称（PCMU/PCMA）。都不可用时返回 false。
func (s *Session) Negotiate() (pt int, name string, ok bool) {
	codecs := s.AudioCodecs()
	// 优先 PCMU（兼容性最好），其次 PCMA
	for _, want := range []int{PayloadPCMU, PayloadPCMA} {
		for _, c := range codecs {
			if c.PayloadType == want {
				return c.PayloadType, CodecName(want), true
			}
		}
	}
	// 对端可能用非标准载荷类型声明 PCMU/PCMA
	for _, c := range codecs {
		switch strings.ToUpper(c.Name) {
		case "PCMU":
			return c.PayloadType, "PCMU", true
		case "PCMA":
			return c.PayloadType, "PCMA", true
		}
	}
	return 0, "", false
}
