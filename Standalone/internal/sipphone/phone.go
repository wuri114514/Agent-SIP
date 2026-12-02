// Package sipphone 把自研的 SIP 栈（sipproto）与媒体层（rtpmedia）
// 组装成一个可直接喂给 voice.Agent 的电话终端。
//
// 它实现 voice.Call，因此 Agent 完全不需要知道底层是 SIP 还是 AudioSocket。
//
//	Phone.Start()  → 监听 5060、注册到 PBX/运营商、接听来电
//	Phone.Call()   → 主动外呼（AI 回拨用）
package sipphone

import (
	"context"
	"fmt"
	"log"
	"net"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"agentsip/internal/rtpmedia"
	"agentsip/internal/sipproto"
	"agentsip/internal/voice"
)

// Config 是 SIP 终端的配置。
type Config struct {
	// ListenAddr 是 SIP 监听地址，如 0.0.0.0:5060。
	ListenAddr string
	// User 是本机号码/分机号，同时作为注册用户名。
	User string
	// Password 是注册密码（Digest）。
	Password string
	// Registrar 是注册服务器，如 sip:pbx.example.com 或 1.2.3.4:5060。
	// 留空则不注册，只做被叫（对方需直拨本机 IP）。
	Registrar string
	// Realm 留空则用注册器域名。
	Realm string
	// Expires 注册有效期（秒），默认 300。
	Expires int
	// DisplayName 是 From 头里的显示名。
	DisplayName string

	// RTPPortMin / RTPPortMax 是媒体端口范围；0 表示随机。
	RTPPortMin int
	RTPPortMax int
	// JitterDepth 抖动缓冲深度（帧），默认 6。
	JitterDepth int
	// PreferCodec 为 PCMU / PCMA / auto。
	PreferCodec string

	// OnCall 在来电接通后调用（参数是已建立的通话）。
	OnCall func(voice.Call)
}

// Status 是对外展示的状态。
type Status struct {
	Enabled    bool   `json:"enabled"`
	ListenAddr string `json:"listen_addr"`
	User       string `json:"user"`
	Registrar  string `json:"registrar"`
	Registered bool   `json:"registered"`
	LastError  string `json:"last_error,omitempty"`
	ActiveCall int    `json:"active_calls"`
}

// Phone 是 SIP 终端。
type Phone struct {
	cfg Config
	ua  *sipproto.UA

	mu       sync.Mutex
	active   int
	portMu   sync.Mutex
	usedPort map[int]bool

	started bool
}

// New 创建 SIP 终端（不启动）。
func New(cfg Config) *Phone {
	if cfg.Expires <= 0 {
		cfg.Expires = 300
	}
	if cfg.JitterDepth <= 0 {
		cfg.JitterDepth = 6
	}
	if cfg.ListenAddr == "" {
		cfg.ListenAddr = "0.0.0.0:5060"
	}
	if cfg.DisplayName == "" {
		cfg.DisplayName = "Agent-SIP"
	}
	return &Phone{cfg: cfg, usedPort: map[int]bool{}}
}

// Start 监听并开始注册（非阻塞）。
func (p *Phone) Start(ctx context.Context) error {
	p.mu.Lock()
	if p.started {
		p.mu.Unlock()
		return nil
	}
	p.started = true
	p.mu.Unlock()

	ua := sipproto.NewUA(sipproto.Config{
		ListenAddr:  p.cfg.ListenAddr,
		UserAgent:   p.cfg.DisplayName,
		Registrar:   p.cfg.Registrar,
		Username:    p.cfg.User,
		Password:    p.cfg.Password,
		Realm:       p.cfg.Realm,
		ContactUser: p.cfg.User,
		Expires:     p.cfg.Expires,
	})
	ua.SetInviteHandler(p.onInvite)
	ua.SetByeHandler(func(d *sipproto.Dialog, req *sipproto.Request) {
		log.Printf("[sipphone] 收到 BYE（主叫 %s）", d.Caller())
	})
	ua.SetOptionsHandler(func(req *sipproto.Request) {
		// OPTIONS 已在 UA 内回 200，这里只做日志
	})
	if err := ua.Listen(); err != nil {
		return err
	}
	p.ua = ua
	log.Printf("[sipphone] SIP 监听 %s（号码 %s，注册器 %q）",
		p.cfg.ListenAddr, p.cfg.User, p.cfg.Registrar)

	if p.cfg.Registrar != "" {
		ua.StartRegisterLoop(ctx)
	}
	return nil
}

// Stop 停止终端。
func (p *Phone) Stop() {
	if p.ua != nil {
		_ = p.ua.Close()
	}
	p.mu.Lock()
	p.started = false
	p.mu.Unlock()
}

// ListenHostPort 返回实际的监听地址（ListenAddr 用 :0 时返回真实端口）。
func (p *Phone) ListenHostPort() string {
	if p.ua == nil {
		return p.cfg.ListenAddr
	}
	return p.ua.LocalHostPort()
}

// Status 返回当前状态。
func (p *Phone) Status() Status {
	st := Status{
		Enabled:    p.started,
		ListenAddr: p.cfg.ListenAddr,
		User:       p.cfg.User,
		Registrar:  p.cfg.Registrar,
	}
	if p.ua != nil {
		ok, err := p.ua.RegistrationState()
		st.Registered = ok
		if err != nil {
			st.LastError = err.Error()
		}
	}
	p.mu.Lock()
	st.ActiveCall = p.active
	p.mu.Unlock()
	return st
}

// onInvite 处理来电：协商编码 → 回 200 → 起 RTP → 交给 Agent。
func (p *Phone) onInvite(d *sipproto.Dialog, req *sipproto.Request) {
	caller := d.Caller()
	log.Printf("[sipphone] 来电：%s → %s（Call-ID %s）", caller, d.Callee(), d.CallID)

	// 先回 180 Ringing，让对端知道我们在处理
	_ = d.Respond(180, "Ringing", nil)

	// 协商编码
	pt, codecName, ok := d.RemoteSDP.Negotiate()
	if !ok {
		log.Printf("[sipphone] 对端没有可用的 G.711 编码，拒绝来电")
		_ = d.Respond(488, "Not Acceptable Here", nil)
		d.EndedByPeer()
		return
	}
	if pref := strings.ToUpper(p.cfg.PreferCodec); pref == "PCMU" || pref == "PCMA" {
		if pref == "PCMA" && pt == rtpmedia.CodecPCMU {
			// 对端只给了 PCMU，仍用 PCMU
		}
	}

	// 分配媒体端口并开 RTP
	rtpSess, err := p.openRTP(pt, d.RemoteSDP)
	if err != nil {
		log.Printf("[sipphone] 打开 RTP 失败: %v", err)
		_ = d.Respond(500, "Server Internal Error", nil)
		d.EndedByPeer()
		return
	}

	// 回 200 OK，带我们的 SDP
	sdp := p.answerSDP(rtpSess.Port(), pt, codecName)
	if err := d.Respond(200, "OK", sdp); err != nil {
		log.Printf("[sipphone] 发送 200 OK 失败: %v", err)
		rtpSess.Close()
		p.releasePort(rtpSess.Port())
		return
	}
	log.Printf("[sipphone] 已接通：RTP %d ⇄ %s:%d（%s）",
		rtpSess.Port(), d.RemoteSDP.Address, d.RemoteSDP.AudioPort(), codecName)

	c := &Call{
		phone:      p,
		dlg:        d,
		rtp:        rtpSess,
		caller:     caller,
		started:    time.Now(),
		callback:   false,
		hangupOnce: sync.Once{},
	}
	p.mu.Lock()
	p.active++
	p.mu.Unlock()

	// 对话结束（对端 BYE）时释放资源
	go func() {
		<-d.EndedCh()
		c.close()
	}()

	if p.cfg.OnCall != nil {
		go func() {
			// 处理器（通常是 voice.Agent.Handle）返回即表示这通电话处理完了，
			// 正常挂断；若对端已先挂断，Hangup/close 都是幂等的。
			defer c.Hangup()
			p.cfg.OnCall(c)
		}()
	}
}

// Call 主动外呼。
func (p *Phone) Call(ctx context.Context, target string) (*Call, error) {
	if p.ua == nil {
		return nil, fmt.Errorf("sipphone: 终端未启动")
	}
	// 先开 RTP 拿到端口
	pt := rtpmedia.CodecPCMU
	rtpSess, err := p.openRTP(pt, nil)
	if err != nil {
		return nil, err
	}
	sdp := p.answerSDP(rtpSess.Port(), pt, "PCMU")

	d, err := p.ua.Invite(ctx, target, sdp, p.cfg.User)
	if err != nil {
		rtpSess.Close()
		p.releasePort(rtpSess.Port())
		return nil, err
	}
	// 对端地址来自 200 OK 的 SDP
	if d.RemoteSDP != nil && d.RemoteSDP.AudioPort() > 0 {
		rtpSess.SetRemote(d.RemoteSDP.Address, d.RemoteSDP.AudioPort())
	}

	p.mu.Lock()
	p.active++
	p.mu.Unlock()

	c := &Call{
		phone:      p,
		dlg:        d,
		rtp:        rtpSess,
		caller:     target,
		started:    time.Now(),
		callback:   true,
		hangupOnce: sync.Once{},
	}
	go func() {
		<-d.EndedCh()
		c.close()
	}()
	return c, nil
}

// answerSDP 生成应答 SDP：一路音频 + 我们选定的编码 + telephone-event。
func (p *Phone) answerSDP(port, pt int, codecName string) []byte {
	if codecName == "" {
		codecName = sipproto.CodecName(pt)
	}
	m := sipproto.Media{
		Type:  "audio",
		Port:  port,
		Proto: "RTP/AVP",
		Codecs: []sipproto.Codec{
			{PayloadType: pt, Name: codecName, ClockRate: 8000},
			{PayloadType: rtpmedia.DTMFPayload, Name: "telephone-event", ClockRate: 8000},
		},
		Direction: "sendrecv",
	}
	s := sipproto.Session{Address: p.localIP(), Media: []sipproto.Media{m}}
	return s.Build()
}

// localIP 返回用于 SDP 的本机地址。
func (p *Phone) localIP() string {
	hp := ""
	if p.ua != nil {
		hp = p.ua.LocalHostPort()
	}
	if host, _, err := net.SplitHostPort(hp); err == nil && host != "" {
		return host
	}
	return "127.0.0.1"
}

// openRTP 分配端口并打开媒体会话。
func (p *Phone) openRTP(pt int, remote *sipproto.Session) (*rtpmedia.Session, error) {
	port, addr := p.pickPort()
	cfg := rtpmedia.Config{
		LocalAddr:   addr,
		PayloadType: pt,
		JitterDepth: p.cfg.JitterDepth,
		DTMFPT:      rtpmedia.DTMFPayload,
	}
	sess, err := rtpmedia.Open(cfg)
	if err != nil {
		p.releasePort(port)
		return nil, err
	}
	if remote != nil && remote.AudioPort() > 0 {
		sess.SetRemote(remote.Address, remote.AudioPort())
	}
	p.markPort(sess.Port())
	return sess, nil
}

// pickPort 从配置的范围内找一个可用端口。
func (p *Phone) pickPort() (int, string) {
	lo, hi := p.cfg.RTPPortMin, p.cfg.RTPPortMax
	if lo <= 0 || hi <= lo {
		return 0, "0.0.0.0:0" // 随机端口
	}
	p.portMu.Lock()
	defer p.portMu.Unlock()
	for port := lo; port <= hi; port += 2 {
		if p.usedPort[port] {
			continue
		}
		if !portFree(port) {
			continue
		}
		p.usedPort[port] = true
		return port, fmt.Sprintf("0.0.0.0:%d", port)
	}
	return 0, "0.0.0.0:0"
}

func (p *Phone) markPort(port int) {
	p.portMu.Lock()
	p.usedPort[port] = true
	p.portMu.Unlock()
}

func (p *Phone) releasePort(port int) {
	if port <= 0 {
		return
	}
	p.portMu.Lock()
	delete(p.usedPort, port)
	p.portMu.Unlock()
}

func portFree(port int) bool {
	c, err := net.ListenUDP("udp", &net.UDPAddr{Port: port})
	if err != nil {
		return false
	}
	_ = c.Close()
	return true
}

// decActive 递减活跃通话计数。
func (p *Phone) decActive() {
	p.mu.Lock()
	if p.active > 0 {
		p.active--
	}
	p.mu.Unlock()
}

// 保证 Call 实现 voice.Call（编译期检查）。
var _ voice.Call = (*Call)(nil)

// 保留 atomic 引用，供 call.go 使用。
var _ = atomic.Int64{}
