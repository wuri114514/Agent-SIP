package sipproto

import (
	"fmt"
	"log"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Transport 负责 SIP 报文的收发（当前实现 UDP；TCP/TLS 后续按需补）。
type Transport struct {
	conn    *net.UDPConn
	handler func(*Message, *net.UDPAddr)
	mu      sync.Mutex
	closed  bool

	// 客户端事务表：按 Via branch 索引，用于把响应分发给对应事务
	txMu     sync.Mutex
	clientTx map[string]*ClientTransaction
}

// ListenUDP 在 addr（如 0.0.0.0:5060）上监听，收到报文交给 handler。
func ListenUDP(addr string, handler func(*Message, *net.UDPAddr)) (*Transport, error) {
	ua, err := net.ResolveUDPAddr("udp", addr)
	if err != nil {
		return nil, fmt.Errorf("sipproto: 解析监听地址失败: %w", err)
	}
	conn, err := net.ListenUDP("udp", ua)
	if err != nil {
		return nil, fmt.Errorf("sipproto: 监听 %s 失败: %w", addr, err)
	}
	t := &Transport{conn: conn, handler: handler, clientTx: map[string]*ClientTransaction{}}
	go t.readLoop()
	return t, nil
}

func (t *Transport) readLoop() {
	buf := make([]byte, 64*1024)
	for {
		n, raddr, err := t.conn.ReadFromUDP(buf)
		if err != nil {
			t.mu.Lock()
			closed := t.closed
			t.mu.Unlock()
			if closed {
				return
			}
			// 端口不可达之类的瞬时错误，继续读
			continue
		}
		if n == 0 {
			continue
		}
		// 复制一份，避免下一轮 Read 覆盖
		raw := make([]byte, n)
		copy(raw, buf[:n])
		msg, perr := Parse(raw)
		if perr != nil {
			log.Printf("[sipproto] 丢弃无法解析的报文（%d 字节，来源 %s）: %v", n, raddr, perr)
			continue
		}
		if t.handler != nil {
			go t.handler(msg, raddr)
		}
	}
}

// Send 把报文发往 to。
func (t *Transport) Send(msg *Message, to *net.UDPAddr) error {
	t.mu.Lock()
	closed := t.closed
	t.mu.Unlock()
	if closed {
		return fmt.Errorf("sipproto: 传输层已关闭")
	}
	_, err := t.conn.WriteToUDP(msg.Bytes(), to)
	return err
}

// SendTo 按 host:port 发送。
func (t *Transport) SendTo(msg *Message, hostPort string) error {
	addr, err := net.ResolveUDPAddr("udp", hostPort)
	if err != nil {
		return err
	}
	return t.Send(msg, addr)
}

// registerClientTx 登记一个客户端事务。
func (t *Transport) registerClientTx(ct *ClientTransaction) {
	t.txMu.Lock()
	if t.clientTx == nil {
		t.clientTx = map[string]*ClientTransaction{}
	}
	t.clientTx[ct.Branch()] = ct
	t.txMu.Unlock()
}

// unregisterClientTx 移除客户端事务。
func (t *Transport) unregisterClientTx(ct *ClientTransaction) {
	t.txMu.Lock()
	delete(t.clientTx, ct.Branch())
	t.txMu.Unlock()
}

// matchClientTx 按响应的 Call-ID + branch + CSeq 方法找对应事务。
func (t *Transport) matchClientTx(res *Message) *ClientTransaction {
	branch := HeaderParam(res.Get("via"), "branch")
	if branch == "" {
		return nil
	}
	t.txMu.Lock()
	ct := t.clientTx[branch]
	t.txMu.Unlock()
	if ct != nil && ct.matches(res) {
		return ct
	}
	return nil
}

// LocalAddr 返回本地监听地址。
func (t *Transport) LocalAddr() string {
	if t.conn == nil {
		return ""
	}
	return t.conn.LocalAddr().String()
}

// LocalIP 返回本机出口 IP（用于 SDP 与 Contact）。
func (t *Transport) LocalIP() string {
	if t.conn == nil {
		return "127.0.0.1"
	}
	// 从监听地址取；0.0.0.0 时探测一个对外的本机地址
	host, _, _ := net.SplitHostPort(t.conn.LocalAddr().String())
	if host != "" && host != "0.0.0.0" && host != "::" {
		return host
	}
	if c, err := net.Dial("udp", "8.8.8.8:53"); err == nil {
		defer c.Close()
		if h, _, err := net.SplitHostPort(c.LocalAddr().String()); err == nil {
			return h
		}
	}
	return "127.0.0.1"
}

// Close 关闭监听。
func (t *Transport) Close() error {
	t.mu.Lock()
	if t.closed {
		t.mu.Unlock()
		return nil
	}
	t.closed = true
	t.mu.Unlock()
	return t.conn.Close()
}

// FixViaForResponse 修正响应里的 Via：补 received 与 rport。
//
// 对端在 NAT 后面时，Via 里的地址往往不可达；RFC 3581 要求按实际来源地址
// 回填 received/rport，响应才能沿着正确的路径回去。
func FixViaForResponse(req *Message, raddr *net.UDPAddr) string {
	via := req.Get("via")
	if via == "" || raddr == nil {
		return via
	}
	// 只处理最上面那一条（我们直接对端）
	host, port, err := net.SplitHostPort(raddr.String())
	if err != nil {
		return via
	}
	hasRport := strings.Contains(strings.ToLower(via), "rport")
	hasReceived := strings.Contains(strings.ToLower(via), "received=")

	// 把 rport（可能为空）填上端口
	if hasRport {
		via = fillEmptyParam(via, "rport", port)
	}
	if !hasReceived {
		via += ";received=" + host
	}
	if !hasRport {
		// 对端没请求 rport，但端口可能与 Via 不一致，仍然补上更安全
		via += ";rport=" + port
	}
	return via
}

// fillEmptyParam 把形如 `;rport` 或 `;rport=` 的参数补上值。
func fillEmptyParam(value, name, val string) string {
	lower := strings.ToLower(value)
	idx := strings.Index(lower, ";"+name)
	if idx < 0 {
		return value
	}
	rest := value[idx+1+len(name):]
	switch {
	case rest == "":
		return value + "=" + val
	case rest[0] == '=':
		// ;rport= / ;rport=1234
		end := strings.IndexAny(rest, ";")
		cur := rest[1:]
		if end >= 0 {
			cur = rest[1:end]
		}
		if strings.TrimSpace(cur) != "" {
			return value
		}
		if end >= 0 {
			return value[:idx+1+len(name)+1] + val + rest[end:]
		}
		return value[:idx+1+len(name)+1] + val
	case rest[0] == ';':
		return value[:idx+1+len(name)] + "=" + val + rest
	}
	return value
}

// NewResponse 基于请求构造响应，自动带上 Via/From/To/Call-ID/CSeq 并修正 Via。
func NewResponse(req *Message, code int, reason string, body []byte, raddr *net.UDPAddr) *Message {
	m := &Message{
		StatusCode: code,
		Reason:     reason,
		Headers:    map[string][]string{},
		Body:       body,
	}
	m.Set("Via", FixViaForResponse(req, raddr))
	m.Set("From", req.Get("from"))
	to := req.Get("to")
	if code > 100 && code != 100 && HeaderParam(to, "tag") == "" {
		to = to + ";tag=" + NewTag()
	}
	m.Set("To", to)
	m.Set("Call-ID", req.Get("call-id"))
	m.Set("CSeq", req.Get("cseq"))
	if len(body) > 0 {
		m.Set("Content-Type", "application/sdp")
	}
	m.Set("Server", "Agent-SIP")
	return m
}

// NewTag 生成一个对话 tag。
func NewTag() string {
	return randomHex(6)
}

// NewBranch 生成 Via 的 branch 参数（必须以 z9hG4bK 开头）。
func NewBranch() string {
	return "z9hG4bK" + randomHex(8)
}

// NowMillis 返回当前毫秒时间戳（用于日志与超时判断）。
func NowMillis() int64 { return time.Now().UnixNano() / int64(time.Millisecond) }

// DefaultPort 从 URI 或地址推断端口。
func DefaultPort(host string) string {
	if strings.Contains(host, ":") {
		return host
	}
	return net.JoinHostPort(host, strconv.Itoa(5060))
}
