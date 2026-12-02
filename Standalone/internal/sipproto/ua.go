package sipproto

import (
	"context"
	"fmt"
	"log"
	"net"
	"strings"
	"sync"
	"time"
)

// Config 是 UA 的运行参数。
type Config struct {
	// ListenAddr 是本地监听地址，如 0.0.0.0:5060。
	ListenAddr string
	// UserAgent 出现在 User-Agent 头里。
	UserAgent string

	// 注册相关；Registrar 为空则不注册。
	Registrar string // 如 sip:pbx.example.com 或 1.2.3.4:5060
	Username  string
	Password  string
	Realm     string // 留空则用注册器域名
	// ContactUser 是 Contact 头里的用户名（通常是本机号码/分机号），
	// 留空则用 Username。
	ContactUser string
	// Expires 是注册有效期（秒）。
	Expires int
	// RegisterInterval 是续注册间隔；留空按 Expires/2。
	RegisterInterval time.Duration
}

// UA 是用户代理：负责监听、分发请求/响应、注册、发起呼叫。
type UA struct {
	cfg Config
	tx  *Transport

	mu      sync.Mutex
	dialogs map[string]*Dialog // key: Call-ID
	// 服务端事务去重：同一 branch 的重传请求只处理一次
	seen map[string]time.Time

	// 请求回调
	onInvite  func(*Dialog, *Request)
	onAck     func(*Dialog, *Request)
	onBye     func(*Dialog, *Request)
	onCancel  func(*Dialog, *Request)
	onInfo    func(*Dialog, *Request)
	onOptions func(*Request)

	registerStop chan struct{}
	registerOnce sync.Once
	regMu        sync.Mutex
	registered   bool
	lastRegErr   error
}

// Request 封装一次来信令请求（含来源地址，用于回包）。
type Request struct {
	*Message
	Remote *net.UDPAddr
}

// NewUA 创建 UA（不监听）。
func NewUA(cfg Config) *UA {
	if cfg.Expires <= 0 {
		cfg.Expires = 300
	}
	if cfg.UserAgent == "" {
		cfg.UserAgent = "Agent-SIP"
	}
	if cfg.ContactUser == "" {
		cfg.ContactUser = cfg.Username
	}
	return &UA{
		cfg:     cfg,
		dialogs: map[string]*Dialog{},
		seen:    map[string]time.Time{},
	}
}

// SetHandlers 注册请求回调。
func (u *UA) SetInviteHandler(f func(*Dialog, *Request)) { u.onInvite = f }
func (u *UA) SetAckHandler(f func(*Dialog, *Request))    { u.onAck = f }
func (u *UA) SetByeHandler(f func(*Dialog, *Request))    { u.onBye = f }
func (u *UA) SetCancelHandler(f func(*Dialog, *Request)) { u.onCancel = f }
func (u *UA) SetInfoHandler(f func(*Dialog, *Request))   { u.onInfo = f }
func (u *UA) SetOptionsHandler(f func(*Request))         { u.onOptions = f }

// Listen 开始监听并处理来包。
func (u *UA) Listen() error {
	if u.tx != nil {
		return nil
	}
	t, err := ListenUDP(u.cfg.ListenAddr, u.dispatch)
	if err != nil {
		return err
	}
	u.tx = t
	return nil
}

// Transport 返回底层传输层（测试用）。
func (u *UA) Transport() *Transport { return u.tx }

// Close 停止 UA。
func (u *UA) Close() error {
	u.stopRegister()
	if u.tx != nil {
		return u.tx.Close()
	}
	return nil
}

// LocalHostPort 返回本机对外的 host:port（用于 Contact）。
func (u *UA) LocalHostPort() string {
	if u.tx == nil {
		return "127.0.0.1:5060"
	}
	_, port, _ := net.SplitHostPort(u.tx.LocalAddr())
	ip := u.tx.LocalIP()
	if port == "" {
		port = "5060"
	}
	return net.JoinHostPort(ip, port)
}

// dispatch 是所有来包的总入口。
func (u *UA) dispatch(msg *Message, raddr *net.UDPAddr) {
	if !msg.IsRequest() {
		if ct := u.tx.matchClientTx(msg); ct != nil {
			ct.deliver(msg)
			return
		}
		// 未匹配的响应：可能是对话内请求（如 BYE 的 200）
		u.handleDialogResponse(msg)
		return
	}

	// 服务端事务去重：同一 Call-ID + branch + CSeq 的请求重传直接忽略
	key := msg.Get("call-id") + "|" + HeaderParam(msg.Get("via"), "branch") + "|" + msg.Get("cseq")
	u.mu.Lock()
	if _, dup := u.seen[key]; dup {
		u.mu.Unlock()
		return
	}
	u.seen[key] = time.Now()
	if len(u.seen) > 4096 {
		for k, t := range u.seen {
			if time.Since(t) > 60*time.Second {
				delete(u.seen, k)
			}
		}
	}
	u.mu.Unlock()

	req := &Request{Message: msg, Remote: raddr}
	switch msg.Method {
	case "OPTIONS":
		if u.onOptions != nil {
			u.onOptions(req)
		}
		u.reply(req, 200, "OK", nil)
	case "REGISTER":
		// 作为 UAS 被注册：本项目只需能应答，不维护注册表
		u.reply(req, 200, "OK", nil)
	case "INVITE":
		u.handleInvite(req)
	case "ACK":
		if d := u.dialogOf(msg.Get("call-id")); d != nil && u.onAck != nil {
			u.onAck(d, req)
		}
	case "CANCEL":
		if d := u.dialogOf(msg.Get("call-id")); d != nil {
			if u.onCancel != nil {
				u.onCancel(d, req)
			}
			d.markEnded()
		}
		u.reply(req, 200, "OK", nil)
	case "BYE":
		if d := u.dialogOf(msg.Get("call-id")); d != nil {
			if u.onBye != nil {
				u.onBye(d, req)
			}
			d.markEnded()
			u.reply(req, 200, "OK", nil)
			u.removeDialog(msg.Get("call-id"))
			return
		}
		u.reply(req, 481, "Call/Transaction Does Not Exist", nil)
	case "INFO":
		if d := u.dialogOf(msg.Get("call-id")); d != nil && u.onInfo != nil {
			u.onInfo(d, req)
		}
		u.reply(req, 200, "OK", nil)
	default:
		u.reply(req, 501, "Not Implemented", nil)
	}
}

// reply 发一个响应。
func (u *UA) reply(req *Request, code int, reason string, body []byte) {
	res := NewResponse(req.Message, code, reason, body, req.Remote)
	if err := u.tx.Send(res, req.Remote); err != nil {
		log.Printf("[sipproto] 回响应失败（%d %s）: %v", code, reason, err)
	}
}

// handleInvite 处理来电。
func (u *UA) handleInvite(req *Request) {
	callID := req.Get("call-id")
	if callID == "" {
		u.reply(req, 400, "Bad Request", nil)
		return
	}

	// 立刻回 100 Trying，避免对端重传
	u.reply(req, 100, "Trying", nil)

	d := &Dialog{
		ua:         u,
		CallID:     callID,
		LocalTag:   HeaderParam(req.Get("to"), "tag"),
		RemoteTag:  HeaderParam(req.Get("from"), "tag"),
		LocalURI:   mustURI(HeaderURI(req.Get("to"))),
		RemoteURI:  mustURI(HeaderURI(req.Get("from"))),
		RemoteAddr: req.Remote,
		InviteReq:  req.Message,
		RemoteSDP:  ParseSDP(req.Body),
		Ended:      make(chan struct{}),
		isUAS:      true,
	}
	if d.LocalTag == "" {
		d.LocalTag = NewTag()
	}
	if c := req.Get("contact"); c != "" {
		d.RemoteTarget = HeaderURI(c)
	} else {
		d.RemoteTarget = HeaderURI(req.Get("from"))
	}
	d.CSeq, _ = SplitCSeq(req.Get("cseq"))

	u.mu.Lock()
	u.dialogs[callID] = d
	u.mu.Unlock()

	if u.onInvite != nil {
		u.onInvite(d, req)
		return
	}
	// 没有处理器就拒接
	u.reply(req, 486, "Busy Here", nil)
	d.markEnded()
	u.removeDialog(callID)
}

// handleDialogResponse 处理对话内请求的响应（BYE/INFO 等）。
func (u *UA) handleDialogResponse(msg *Message) {
	// 目前只关心 BYE 的结果，用于释放对话
	if _, method := SplitCSeq(msg.Get("cseq")); method == "BYE" {
		if code := msg.StatusCode; code >= 200 {
			u.removeDialog(msg.Get("call-id"))
		}
	}
}

// dialogOf 按 Call-ID 找对话。
func (u *UA) dialogOf(callID string) *Dialog {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.dialogs[callID]
}

func (u *UA) removeDialog(callID string) {
	u.mu.Lock()
	delete(u.dialogs, callID)
	u.mu.Unlock()
}

func (u *UA) addDialog(d *Dialog) {
	u.mu.Lock()
	u.dialogs[d.CallID] = d
	u.mu.Unlock()
}

// mustURI 解析失败时返回一个占位 URI，避免各处判空。
func mustURI(s string) *URI {
	if s == "" {
		return &URI{Scheme: "sip", Host: "unknown", Params: map[string]string{}}
	}
	if u, err := ParseURI(s); err == nil {
		return u
	}
	return &URI{Scheme: "sip", Host: "unknown", Params: map[string]string{}}
}

// Invite 发起外呼，返回已建立的对话（等待 ACK 之后返回）。
//
// sdpPort 为 0 时只做信令（不带 SDP）。
func (u *UA) Invite(ctx context.Context, target string, sdp []byte, callerID string) (*Dialog, error) {
	uri, err := ParseURI(target)
	if err != nil {
		return nil, err
	}
	callID := randomHex(12) + "@" + u.tx.LocalIP()
	localTag := NewTag()
	fromUser := callerID
	if fromUser == "" {
		fromUser = u.cfg.ContactUser
	}
	fromURI := &URI{Scheme: "sip", User: fromUser, Host: u.tx.LocalIP(), Port: portOf(u.LocalHostPort()), Params: map[string]string{}}

	req := &Message{Method: "INVITE", URI: uri, Headers: map[string][]string{}}
	req.Set("Via", "SIP/2.0/UDP "+u.LocalAddrWithPort()+";branch="+NewBranch()+";rport")
	req.Set("Max-Forwards", "70")
	req.Set("From", "<"+fromURI.String()+">;tag="+localTag)
	req.Set("To", "<"+uri.String()+">")
	req.Set("Call-ID", callID)
	req.Set("CSeq", "1 INVITE")
	req.Set("Contact", "<sip:"+u.cfg.ContactUser+"@"+u.LocalHostPort()+">")
	req.Set("User-Agent", u.cfg.UserAgent)
	req.Set("Allow", "INVITE, ACK, CANCEL, BYE, OPTIONS, INFO")
	req.Body = sdp
	if len(sdp) > 0 {
		req.Set("Content-Type", "application/sdp")
	}

	remote, err := net.ResolveUDPAddr("udp", uri.HostPort())
	if err != nil {
		return nil, err
	}
	res, err := u.tx.Do(ctx, req, remote)
	if err != nil {
		return nil, err
	}
	if res.StatusCode != 200 {
		return nil, fmt.Errorf("sipproto: 外呼被拒：%d %s", res.StatusCode, res.Reason)
	}

	d := &Dialog{
		ua:           u,
		CallID:       callID,
		LocalTag:     localTag,
		RemoteTag:    HeaderParam(res.Get("to"), "tag"),
		LocalURI:     fromURI,
		RemoteURI:    uri,
		RemoteAddr:   remote,
		RemoteTarget: HeaderURI(res.Get("contact")),
		RemoteSDP:    ParseSDP(res.Body),
		CSeq:         1,
		Ended:        make(chan struct{}),
		isUAS:        false,
	}
	if d.RemoteTarget == "" {
		d.RemoteTarget = uri.String()
	}
	// 发 ACK
	if err := d.Ack(ctx); err != nil {
		return nil, err
	}
	u.addDialog(d)
	return d, nil
}

// LocalAddrWithPort 返回 Via 里用的本地地址。
func (u *UA) LocalAddrWithPort() string {
	return u.LocalHostPort()
}

func portOf(hostPort string) int {
	_, p, err := net.SplitHostPort(hostPort)
	if err != nil {
		return 5060
	}
	n := 0
	fmt.Sscanf(p, "%d", &n)
	return n
}

// ContactURI 返回本机 Contact 的 URI 字符串。
func (u *UA) ContactURI() string {
	return "sip:" + u.cfg.ContactUser + "@" + u.LocalHostPort()
}

// RegistrarHostPort 解析注册器地址为 host:port。
func (u *UA) RegistrarHostPort() (string, error) {
	r := strings.TrimSpace(u.cfg.Registrar)
	if r == "" {
		return "", fmt.Errorf("sipproto: 未配置注册器")
	}
	if uri, err := ParseURI(r); err == nil {
		return uri.HostPort(), nil
	}
	if strings.Contains(r, ":") {
		return r, nil
	}
	return net.JoinHostPort(r, "5060"), nil
}

// RegistrationState 返回当前注册状态与最近错误。
func (u *UA) RegistrationState() (bool, error) {
	u.regMu.Lock()
	defer u.regMu.Unlock()
	return u.registered, u.lastRegErr
}

func (u *UA) setRegState(ok bool, err error) {
	u.regMu.Lock()
	u.registered = ok
	u.lastRegErr = err
	u.regMu.Unlock()
}
