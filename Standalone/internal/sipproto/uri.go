package sipproto

import (
	"fmt"
	"net"
	"strconv"
	"strings"
)

// URI 是 sip:/sips: 地址。
type URI struct {
	Scheme   string // sip / sips，默认 sip
	User     string
	Password string
	Host     string
	Port     int
	Params   map[string]string // 分号参数，如 transport=udp
}

// ParseURI 解析 sip:user@host:port;params。
func ParseURI(s string) (*URI, error) {
	s = strings.TrimSpace(s)
	s = strings.Trim(s, "<>")
	if s == "" {
		return nil, fmt.Errorf("sipproto: 空 URI")
	}
	u := &URI{Scheme: "sip", Params: map[string]string{}}

	if i := strings.Index(s, ":"); i > 0 {
		scheme := strings.ToLower(s[:i])
		if scheme == "sip" || scheme == "sips" {
			u.Scheme = scheme
			s = s[i+1:]
		}
	}
	// 去掉 ? 后的头部参数，保留；分号参数单独处理
	if i := strings.Index(s, "?"); i >= 0 {
		s = s[:i]
	}
	// 分号参数
	if i := strings.Index(s, ";"); i >= 0 {
		for _, p := range strings.Split(s[i+1:], ";") {
			if p == "" {
				continue
			}
			k, v, _ := strings.Cut(p, "=")
			u.Params[strings.ToLower(strings.TrimSpace(k))] = strings.TrimSpace(v)
		}
		s = s[:i]
	}
	// userinfo
	if i := strings.LastIndex(s, "@"); i >= 0 {
		userinfo := s[:i]
		s = s[i+1:]
		if j := strings.Index(userinfo, ":"); j >= 0 {
			u.User = unescape(userinfo[:j])
			u.Password = unescape(userinfo[j+1:])
		} else {
			u.User = unescape(userinfo)
		}
	}
	// host[:port]
	if h, p, err := net.SplitHostPort(s); err == nil {
		u.Host = h
		u.Port, _ = strconv.Atoi(p)
	} else {
		u.Host = s
	}
	if u.Host == "" {
		return nil, fmt.Errorf("sipproto: URI 缺少主机: %q", s)
	}
	if u.Port == 0 {
		if u.Scheme == "sips" {
			u.Port = 5061
		} else {
			u.Port = 5060
		}
	}
	return u, nil
}

// String 输出规范形式。
func (u *URI) String() string {
	if u == nil {
		return ""
	}
	scheme := u.Scheme
	if scheme == "" {
		scheme = "sip"
	}
	var b strings.Builder
	b.WriteString(scheme)
	b.WriteString(":")
	if u.User != "" {
		b.WriteString(escape(u.User))
		if u.Password != "" {
			b.WriteString(":")
			b.WriteString(escape(u.Password))
		}
		b.WriteString("@")
	}
	b.WriteString(u.Host)
	if u.Port > 0 && u.Port != 5060 {
		b.WriteString(":")
		b.WriteString(strconv.Itoa(u.Port))
	}
	for k, v := range u.Params {
		b.WriteString(";")
		b.WriteString(k)
		if v != "" {
			b.WriteString("=")
			b.WriteString(v)
		}
	}
	return b.String()
}

// HostPort 返回 host:port，用于网络发送。
func (u *URI) HostPort() string {
	if u == nil {
		return ""
	}
	p := u.Port
	if p == 0 {
		p = 5060
	}
	return net.JoinHostPort(u.Host, strconv.Itoa(p))
}

// Transport 返回 URI 上声明的传输层，默认 udp。
func (u *URI) Transport() string {
	if u == nil {
		return "udp"
	}
	if t, ok := u.Params["transport"]; ok && t != "" {
		return strings.ToLower(t)
	}
	return "udp"
}

// escape 把用户部分里不该出现的字符编码。
func escape(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9':
			b.WriteByte(c)
		case strings.ContainsRune("-_.!~*'()+=:$", rune(c)):
			b.WriteByte(c)
		default:
			fmt.Fprintf(&b, "%%%02X", c)
		}
	}
	return b.String()
}

func unescape(s string) string {
	if !strings.Contains(s, "%") {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '%' && i+2 < len(s) {
			if v, err := strconv.ParseUint(s[i+1:i+3], 16, 8); err == nil {
				b.WriteByte(byte(v))
				i += 2
				continue
			}
		}
		b.WriteByte(s[i])
	}
	return b.String()
}
