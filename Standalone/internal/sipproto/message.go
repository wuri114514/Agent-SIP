// Package sipproto 是 Agent-SIP 自实现的 SIP 协议栈。
//
// 设计取向：
//   - 纯标准库，零第三方依赖（这样才能单二进制、交叉编译到 Windows）；
//   - 只实现「电话 ⇄ AI」真正需要的那部分 RFC 3261：UAS/UAC、注册、
//     对话内请求、G.711 媒体协商；
//   - 解析宽容、构造严格：对端发来的报文尽量读懂，我们发出去的必须合规。
//
// 分层：
//
//	message.go  报文解析/构造、URI、头部参数
//	sdp.go      SDP 会话描述（只关心单路音频）
//	digest.go   Digest 认证（MD5 / SHA-256，qop=auth）
//	transport.go  UDP/TCP 收发、NAT 修正
//	transaction.go 客户端/服务端事务（超时重传）
//	dialog.go   对话状态
//	ua.go       用户代理：监听、发起、注册
package sipproto

import (
	"bytes"
	"fmt"
	"strconv"
	"strings"
)

// Message 是一条 SIP 报文（请求或响应）。
type Message struct {
	// StartLine 是原始起始行（请求行或状态行）。
	StartLine string
	// Method 为请求方法；响应时为空。
	Method string
	// StatusCode 为响应码；请求时为 0。
	StatusCode int
	// Reason 是响应的原因短语。
	Reason string
	// URI 是请求行里的目标地址；响应时为 nil。
	URI *URI
	// Headers 以小写名索引，保留原始值顺序。
	Headers map[string][]string
	// Body 是消息体（通常是 SDP）。
	Body []byte
}

// commonHeaders 是解析时用来判断「头部结束」的常见名，
// 不依赖它们，只用于极端情况下的容错。
var commonHeaders = map[string]bool{
	"via": true, "from": true, "to": true, "call-id": true, "cseq": true,
	"contact": true, "max-forwards": true, "content-type": true,
	"content-length": true, "user-agent": true, "subject": true,
}

// Parse 解析一条完整 SIP 报文。
func Parse(raw []byte) (*Message, error) {
	// 统一到 \n，便于处理折行
	s := string(raw)
	s = strings.ReplaceAll(s, "\r\n", "\n")
	if strings.HasPrefix(s, "\n") {
		s = s[1:]
	}
	headEnd := strings.Index(s, "\n\n")
	var head, bodyStr string
	if headEnd < 0 {
		head, bodyStr = s, ""
	} else {
		head, bodyStr = s[:headEnd], s[headEnd+2:]
	}

	lines := strings.Split(head, "\n")
	if len(lines) == 0 || strings.TrimSpace(lines[0]) == "" {
		return nil, fmt.Errorf("sipproto: 缺少起始行")
	}

	m := &Message{StartLine: strings.TrimSpace(lines[0]), Headers: map[string][]string{}}
	if err := m.parseStartLine(); err != nil {
		return nil, err
	}

	// 头部：支持折行（以空格或 tab 开头的续行）
	var lastKey string
	for _, ln := range lines[1:] {
		if ln == "" {
			continue
		}
		if ln[0] == ' ' || ln[0] == '\t' {
			if lastKey != "" {
				v := m.Headers[lastKey]
				if len(v) > 0 {
					v[len(v)-1] += " " + strings.TrimSpace(ln)
					m.Headers[lastKey] = v
				}
			}
			continue
		}
		i := strings.Index(ln, ":")
		if i <= 0 {
			continue
		}
		key := strings.ToLower(strings.TrimSpace(ln[:i]))
		val := strings.TrimSpace(ln[i+1:])
		m.Headers[key] = append(m.Headers[key], val)
		lastKey = key
	}

	// 按 Content-Length 截取消息体（UDP 下可能带多余字节）
	body := []byte(bodyStr)
	if cl := m.Get("content-length"); cl != "" {
		if n, err := strconv.Atoi(strings.TrimSpace(cl)); err == nil && n >= 0 && n <= len(body) {
			body = body[:n]
		}
	}
	m.Body = body
	return m, nil
}

func (m *Message) parseStartLine() error {
	parts := strings.Fields(m.StartLine)
	if len(parts) < 2 {
		return fmt.Errorf("sipproto: 起始行不合法: %q", m.StartLine)
	}
	if strings.HasPrefix(parts[0], "SIP/") {
		code, err := strconv.Atoi(parts[1])
		if err != nil {
			return fmt.Errorf("sipproto: 状态码不合法: %q", parts[1])
		}
		m.StatusCode = code
		if len(parts) >= 3 {
			m.Reason = strings.Join(parts[2:], " ")
		}
		return nil
	}
	m.Method = strings.ToUpper(parts[0])
	if len(parts) >= 2 {
		u, err := ParseURI(parts[1])
		if err == nil {
			m.URI = u
		}
	}
	return nil
}

// IsRequest 表示这是请求报文。
func (m *Message) IsRequest() bool { return m.Method != "" }

// Get 读取首个同名头（名字不区分大小写）。
func (m *Message) Get(name string) string {
	v := m.Headers[strings.ToLower(name)]
	if len(v) == 0 {
		return ""
	}
	return v[0]
}

// GetAll 读取全部同名头。
func (m *Message) GetAll(name string) []string {
	return m.Headers[strings.ToLower(name)]
}

// Set 覆盖某个头（只保留一个值）。
func (m *Message) Set(name, value string) {
	m.Headers[strings.ToLower(name)] = []string{value}
}

// Add 追加一个头值。
func (m *Message) Add(name, value string) {
	k := strings.ToLower(name)
	m.Headers[k] = append(m.Headers[k], value)
}

// Del 删除某个头。
func (m *Message) Del(name string) {
	delete(m.Headers, strings.ToLower(name))
}

// Bytes 把报文编码成字节流（CRLF 分隔，自动补 Content-Length）。
func (m *Message) Bytes() []byte {
	var b bytes.Buffer
	if m.IsRequest() {
		target := "*"
		if m.URI != nil {
			target = m.URI.String()
		}
		fmt.Fprintf(&b, "%s %s SIP/2.0\r\n", m.Method, target)
	} else {
		reason := m.Reason
		if reason == "" {
			reason = StatusReason(m.StatusCode)
		}
		fmt.Fprintf(&b, "SIP/2.0 %d %s\r\n", m.StatusCode, reason)
	}
	for k, vals := range m.Headers {
		if k == "content-length" {
			continue
		}
		name := CanonicalHeader(k)
		for _, v := range vals {
			fmt.Fprintf(&b, "%s: %s\r\n", name, v)
		}
	}
	fmt.Fprintf(&b, "Content-Length: %d\r\n\r\n", len(m.Body))
	b.Write(m.Body)
	return b.Bytes()
}

// Clone 深拷贝，便于在事务重传时复用同一份报文。
func (m *Message) Clone() *Message {
	c := &Message{
		StartLine:  m.StartLine,
		Method:     m.Method,
		StatusCode: m.StatusCode,
		Reason:     m.Reason,
		Headers:    make(map[string][]string, len(m.Headers)),
		Body:       append([]byte(nil), m.Body...),
	}
	if m.URI != nil {
		u := *m.URI
		c.URI = &u
	}
	for k, v := range m.Headers {
		c.Headers[k] = append([]string(nil), v...)
	}
	return c
}

// HeaderParam 从头部值里取分号参数，例如
// `"Bob" <sip:bob@a.com>;tag=abc` 取 tag → "abc"。
func HeaderParam(value, name string) string {
	name = strings.ToLower(name)
	parts := splitOutsideQuotes(value, ';')
	for _, p := range parts[1:] {
		i := strings.Index(p, "=")
		if i < 0 {
			continue
		}
		if strings.ToLower(strings.TrimSpace(p[:i])) == name {
			return strings.Trim(strings.TrimSpace(p[i+1:]), `"`)
		}
	}
	return ""
}

// HeaderURI 从 From/To/Contact 里取出 <...> 内的 URI（或裸 URI）。
func HeaderURI(value string) string {
	if i := strings.Index(value, "<"); i >= 0 {
		if j := strings.Index(value[i:], ">"); j > 0 {
			return strings.TrimSpace(value[i+1 : i+j])
		}
	}
	// 没有尖括号：取分号前的部分
	if i := strings.Index(value, ";"); i >= 0 {
		return strings.TrimSpace(value[:i])
	}
	return strings.TrimSpace(value)
}

// HeaderUser 取 From/To 里的用户名部分，用于识别主叫。
func HeaderUser(value string) string {
	u, err := ParseURI(HeaderURI(value))
	if err != nil {
		return ""
	}
	return u.User
}

// splitOutsideQuotes 按分隔符切分，但跳过引号内的内容。
func splitOutsideQuotes(s string, sep byte) []string {
	var out []string
	var cur strings.Builder
	inQuote := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c == '"':
			inQuote = !inQuote
			cur.WriteByte(c)
		case c == sep && !inQuote:
			out = append(out, cur.String())
			cur.Reset()
		default:
			cur.WriteByte(c)
		}
	}
	out = append(out, cur.String())
	return out
}

// canonicalHeaderNames 让输出的头名符合惯例（大小写）。
var canonicalHeaderNames = map[string]string{
	"via": "Via", "from": "From", "to": "To", "call-id": "Call-ID",
	"cseq": "CSeq", "contact": "Contact", "max-forwards": "Max-Forwards",
	"content-type": "Content-Type", "content-length": "Content-Length",
	"user-agent": "User-Agent", "subject": "Subject",
	"expires": "Expires", "allow": "Allow", "supported": "Supported",
	"www-authenticate":   "WWW-Authenticate",
	"proxy-authenticate": "Proxy-Authenticate",
	"authorization":      "Authorization", "proxy-authorization": "Proxy-Authorization",
	"record-route": "Record-Route", "route": "Route", "rseq": "RSeq",
	"reason": "Reason", "min-se": "Min-SE", "session-expires": "Session-Expires",
	"server": "Server", "warning": "Warning", "retry-after": "Retry-After",
	"p-asserted-identity": "P-Asserted-Identity", "remote-party-id": "Remote-Party-ID",
	"diversion": "Diversion",
}

// CanonicalHeader 把内部小写名转回惯用大小写。
func CanonicalHeader(lower string) string {
	if v, ok := canonicalHeaderNames[lower]; ok {
		return v
	}
	// 未知头：每个连字符后的首字母大写
	parts := strings.Split(lower, "-")
	for i, p := range parts {
		if p == "" {
			continue
		}
		parts[i] = strings.ToUpper(p[:1]) + p[1:]
	}
	return strings.Join(parts, "-")
}

// statusReasons 是常用状态码的原因短语。
var statusReasons = map[int]string{
	100: "Trying", 180: "Ringing", 181: "Call Is Being Forwarded",
	182: "Queued", 183: "Session Progress",
	200: "OK", 202: "Accepted", 300: "Multiple Choices",
	301: "Moved Permanently", 302: "Moved Temporarily",
	400: "Bad Request", 401: "Unauthorized", 402: "Payment Required",
	403: "Forbidden", 404: "Not Found", 405: "Method Not Allowed",
	406: "Not Acceptable", 407: "Proxy Authentication Required",
	408: "Request Timeout", 415: "Unsupported Media Type",
	416: "Unsupported URI Scheme", 420: "Bad Extension",
	480: "Temporarily Unavailable", 481: "Call/Transaction Does Not Exist",
	482: "Loop Detected", 483: "Too Many Hops",
	486: "Busy Here", 487: "Request Terminated",
	488: "Not Acceptable Here", 491: "Request Pending",
	500: "Server Internal Error", 501: "Not Implemented",
	502: "Bad Gateway", 503: "Service Unavailable",
	504: "Server Time-out", 505: "Version Not Supported",
	600: "Busy Everywhere", 603: "Decline", 604: "Does Not Exist Anywhere",
	606: "Not Acceptable",
}

// StatusReason 返回状态码对应的原因短语。
func StatusReason(code int) string {
	if r, ok := statusReasons[code]; ok {
		return r
	}
	return "Unknown"
}
