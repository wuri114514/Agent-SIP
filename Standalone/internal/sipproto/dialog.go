package sipproto

import (
	"context"
	"fmt"
	"net"
	"sync"
	"time"
)

// Dialog 是一条已建立的 SIP 对话（一通通话的信令部分）。
type Dialog struct {
	ua *UA

	CallID     string
	LocalTag   string
	RemoteTag  string
	LocalURI   *URI
	RemoteURI  *URI
	RemoteAddr *net.UDPAddr
	// RemoteTarget 是对端 Contact，对话内请求应发往这里
	RemoteTarget string
	// RemoteSDP 是对端在 INVITE/200 里给的媒体描述
	RemoteSDP *Session
	// InviteReq 仅在 UAS 侧保留，用于重传 200 之外的对账
	InviteReq *Message

	CSeq  uint32
	isUAS bool

	mu       sync.Mutex
	answered bool
	lastOK   *Message
	closed   bool
	// Ended 在对话结束时关闭
	Ended chan struct{}
}

// IsIncoming 表示这是来电。
func (d *Dialog) IsIncoming() bool { return d.isUAS }

// Caller 返回主叫号码（From 头的用户部分）。
func (d *Dialog) Caller() string {
	if d.RemoteURI == nil {
		return ""
	}
	return d.RemoteURI.User
}

// Callee 返回被叫号码。
func (d *Dialog) Callee() string {
	if d.LocalURI == nil {
		return ""
	}
	return d.LocalURI.User
}

// markEnded 关闭 Ended 通道（幂等）。
func (d *Dialog) markEnded() {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.closed {
		return
	}
	d.closed = true
	close(d.Ended)
}

// EndedCh 返回结束通知通道。
func (d *Dialog) EndedCh() <-chan struct{} { return d.Ended }

// EndedByPeer 在本地判定对话已结束时调用（如拒接、协商失败）。
func (d *Dialog) EndedByPeer() { d.markEnded() }

// toHeader 生成本对话的 To 头值。
func (d *Dialog) toHeader() string {
	uri := d.RemoteURI
	if d.isUAS {
		uri = d.LocalURI
	}
	tag := d.RemoteTag
	if d.isUAS {
		tag = d.LocalTag
	}
	return "<" + uri.String() + ">;tag=" + tag
}

// fromHeader 生成本对话的 From 头值。
func (d *Dialog) fromHeader() string {
	uri := d.LocalURI
	if d.isUAS {
		uri = d.RemoteURI
	}
	tag := d.LocalTag
	if d.isUAS {
		tag = d.RemoteTag
	}
	return "<" + uri.String() + ">;tag=" + tag
}

// Respond 发送一个响应（UAS 用）。
func (d *Dialog) Respond(code int, reason string, body []byte) error {
	if d.InviteReq == nil {
		return fmt.Errorf("sipproto: 非来电对话不能直接响应")
	}
	res := NewResponse(d.InviteReq, code, reason, body, d.RemoteAddr)
	// 保证 To tag 与本对话一致
	res.Set("To", d.toHeader())
	if code == 200 {
		res.Set("Contact", "<"+d.ua.ContactURI()+">")
	}
	if err := d.ua.tx.Send(res, d.RemoteAddr); err != nil {
		return err
	}
	if code >= 200 && code < 300 {
		d.mu.Lock()
		d.lastOK = res
		d.answered = true
		d.mu.Unlock()
	}
	return nil
}

// Answered 表示 200 OK 已发出/收到。
func (d *Dialog) Answered() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.answered
}

// NextCSeq 递增并返回 CSeq 序号。
func (d *Dialog) NextCSeq() uint32 {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.CSeq++
	return d.CSeq
}

// NewRequest 在对话内构造一个请求。
func (d *Dialog) NewRequest(method string) *Message {
	target := d.RemoteTarget
	if target == "" {
		target = d.RemoteURI.String()
	}
	uri := mustURI(target)
	m := &Message{Method: method, URI: uri, Headers: map[string][]string{}}
	m.Set("Via", "SIP/2.0/UDP "+d.ua.LocalAddrWithPort()+";branch="+NewBranch()+";rport")
	m.Set("Max-Forwards", "70")
	m.Set("From", d.fromHeader())
	m.Set("To", d.toHeader())
	m.Set("Call-ID", d.CallID)
	m.Set("CSeq", fmt.Sprintf("%d %s", d.NextCSeq(), method))
	m.Set("Contact", "<"+d.ua.ContactURI()+">")
	m.Set("User-Agent", d.ua.cfg.UserAgent)
	return m
}

// Ack 发送 ACK（UAC 用；UAS 收到 ACK 时不需要回）。
func (d *Dialog) Ack(ctx context.Context) error {
	if d.isUAS {
		return nil
	}
	ack := d.NewRequest("ACK")
	ack.Set("CSeq", fmt.Sprintf("%d ACK", d.CSeq))
	remote, err := net.ResolveUDPAddr("udp", d.remoteHostPort())
	if err != nil {
		return err
	}
	// ACK 不需要事务：直接发
	return d.ua.tx.Send(ack, remote)
}

// Bye 挂断。
func (d *Dialog) Bye(ctx context.Context) error {
	bye := d.NewRequest("BYE")
	remote, err := net.ResolveUDPAddr("udp", d.remoteHostPort())
	if err != nil {
		return err
	}
	// 对话内请求也走事务，确保收到 200
	tctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	_, err = d.ua.tx.Do(tctx, bye, remote)
	d.markEnded()
	return err
}

// remoteHostPort 返回对话内请求的目标地址。
func (d *Dialog) remoteHostPort() string {
	if d.RemoteTarget != "" {
		if u, err := ParseURI(d.RemoteTarget); err == nil {
			return u.HostPort()
		}
	}
	if d.RemoteURI != nil {
		return d.RemoteURI.HostPort()
	}
	return ""
}

// SendInfo 在对话内发送 INFO（可用于带内 DTMF 的兼容路径）。
func (d *Dialog) SendInfo(ctx context.Context, contentType string, body []byte) error {
	info := d.NewRequest("INFO")
	info.Body = body
	if contentType != "" {
		info.Set("Content-Type", contentType)
	}
	remote, err := net.ResolveUDPAddr("udp", d.remoteHostPort())
	if err != nil {
		return err
	}
	tctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	_, err = d.ua.tx.Do(tctx, info, remote)
	return err
}
