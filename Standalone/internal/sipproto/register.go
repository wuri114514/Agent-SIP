package sipproto

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"strings"
	"time"
)

// Register 做一次注册（含 Digest 认证重试）。
func (u *UA) Register(ctx context.Context) error {
	hostPort, err := u.RegistrarHostPort()
	if err != nil {
		return err
	}
	remote, err := net.ResolveUDPAddr("udp", hostPort)
	if err != nil {
		return err
	}
	req := u.buildRegister(u.cfg.Expires, nil)

	tctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	res, err := u.tx.Do(tctx, req, remote)
	if err != nil {
		u.setRegState(false, err)
		return err
	}
	switch res.StatusCode {
	case 200:
		u.setRegState(true, nil)
		return nil
	case 401, 407:
		// 带认证重试
		hdr := res.Get("www-authenticate")
		if res.StatusCode == 407 {
			hdr = res.Get("proxy-authenticate")
		}
		auth, ok := ParseChallenge(hdr)
		if !ok {
			err := fmt.Errorf("sipproto: 收到 %d 但无法解析认证挑战", res.StatusCode)
			u.setRegState(false, err)
			return err
		}
		auth.Username = u.cfg.Username
		auth.Password = u.cfg.Password
		if auth.Realm == "" {
			auth.Realm = u.cfg.Realm
		}
		req2 := u.buildRegister(u.cfg.Expires, func(m *Message) {
			m.Set("Authorization", auth.Authorization("REGISTER", m.URI.String()))
		})
		tctx2, cancel2 := context.WithTimeout(ctx, 10*time.Second)
		defer cancel2()
		res2, err := u.tx.Do(tctx2, req2, remote)
		if err != nil {
			u.setRegState(false, err)
			return err
		}
		if res2.StatusCode != 200 {
			err := fmt.Errorf("sipproto: 注册失败：%d %s", res2.StatusCode, res2.Reason)
			u.setRegState(false, err)
			return err
		}
		u.setRegState(true, nil)
		return nil
	default:
		err := fmt.Errorf("sipproto: 注册失败：%d %s", res.StatusCode, res.Reason)
		u.setRegState(false, err)
		return err
	}
}

// buildRegister 构造 REGISTER 请求。
func (u *UA) buildRegister(expires int, decorate func(*Message)) *Message {
	reg := u.cfg.Registrar
	uri := mustURI(reg)
	if !strings.Contains(reg, "sip:") {
		uri = &URI{Scheme: "sip", Host: strings.TrimSuffix(strings.SplitN(reg, ":", 2)[0], ""), Port: portOf(DefaultPort(reg)), Params: map[string]string{}}
	}
	m := &Message{Method: "REGISTER", URI: uri, Headers: map[string][]string{}}
	m.Set("Via", "SIP/2.0/UDP "+u.LocalAddrWithPort()+";branch="+NewBranch()+";rport")
	m.Set("Max-Forwards", "70")
	from := "<sip:" + u.cfg.Username + "@" + uri.Host + ">"
	m.Set("From", from+";tag="+NewTag())
	m.Set("To", from)
	m.Set("Call-ID", randomHex(12)+"@"+u.tx.LocalIP())
	m.Set("CSeq", "1 REGISTER")
	m.Set("Contact", "<sip:"+u.cfg.ContactUser+"@"+u.LocalHostPort()+">")
	m.Set("Expires", fmt.Sprintf("%d", expires))
	m.Set("User-Agent", u.cfg.UserAgent)
	m.Set("Allow", "INVITE, ACK, CANCEL, BYE, OPTIONS, INFO")
	if decorate != nil {
		decorate(m)
	}
	return m
}

// Unregister 注销（Expires: 0）。
func (u *UA) Unregister(ctx context.Context) error {
	hostPort, err := u.RegistrarHostPort()
	if err != nil {
		return err
	}
	remote, err := net.ResolveUDPAddr("udp", hostPort)
	if err != nil {
		return err
	}
	req := u.buildRegister(0, nil)
	tctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	res, err := u.tx.Do(tctx, req, remote)
	if err != nil {
		return err
	}
	if res.StatusCode == 401 || res.StatusCode == 407 {
		hdr := res.Get("www-authenticate")
		if res.StatusCode == 407 {
			hdr = res.Get("proxy-authenticate")
		}
		if auth, ok := ParseChallenge(hdr); ok {
			auth.Username = u.cfg.Username
			auth.Password = u.cfg.Password
			req2 := u.buildRegister(0, func(m *Message) {
				m.Set("Authorization", auth.Authorization("REGISTER", m.URI.String()))
			})
			tctx2, cancel2 := context.WithTimeout(ctx, 8*time.Second)
			defer cancel2()
			_, err = u.tx.Do(tctx2, req2, remote)
		}
	}
	u.setRegState(false, nil)
	return err
}

// StartRegisterLoop 周期性续注册，直到 ctx 取消或调用 stopRegister。
func (u *UA) StartRegisterLoop(ctx context.Context) {
	u.registerOnce.Do(func() {
		if u.cfg.Registrar == "" {
			return
		}
		interval := u.cfg.RegisterInterval
		if interval <= 0 {
			sec := u.cfg.Expires / 2
			if sec < 30 {
				sec = 30
			}
			interval = time.Duration(sec) * time.Second
		}
		stop := make(chan struct{})
		u.registerStop = stop
		go func() {
			// 首次立即注册
			if err := u.Register(ctx); err != nil {
				log.Printf("[sipproto] 注册失败: %v", err)
			} else {
				log.Printf("[sipproto] 已注册到 %s（账号 %s，有效期 %ds）",
					u.cfg.Registrar, u.cfg.Username, u.cfg.Expires)
			}
			t := time.NewTicker(interval)
			defer t.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-stop:
					return
				case <-t.C:
					if err := u.Register(ctx); err != nil {
						log.Printf("[sipproto] 续注册失败: %v", err)
					}
				}
			}
		}()
	})
}

// stopRegister 停止续注册。
func (u *UA) stopRegister() {
	if u.registerStop != nil {
		select {
		case <-u.registerStop:
		default:
			close(u.registerStop)
		}
	}
}

// ErrNoRegistrar 表示未配置注册器。
var ErrNoRegistrar = errors.New("sipproto: 未配置注册器")
