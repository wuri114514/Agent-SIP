package main

import (
	"context"
	"log"
	"sync"

	"agentsip/internal/config"
	"agentsip/internal/sipphone"
	"agentsip/internal/voice"
)

// sipRuntime 管理内置 SIP 终端的生命周期（支持面板改配置后热启停）。
type sipRuntime struct {
	mu    sync.Mutex
	phone *sipphone.Phone
	agent *voice.Agent
	ctx   context.Context
}

// newSIPRuntime 创建一个运行时。
func newSIPRuntime(ctx context.Context, ag *voice.Agent) *sipRuntime {
	return &sipRuntime{agent: ag, ctx: ctx}
}

// Apply 按当前配置重建 SIP 终端。
//
// 每次面板保存都会调用：先停旧的，再按新配置起。
// 未启用时只是停掉，不影响 AudioSocket 入口。
func (r *sipRuntime) Apply(cfg *config.Config) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.phone != nil {
		r.phone.Stop()
		r.phone = nil
		log.Printf("[sip] 已停止内置 SIP 终端")
	}

	s := cfg.SIP
	s.Normalize()
	if !s.Enabled {
		return
	}
	if s.User == "" {
		log.Printf("[sip] 未填号码，跳过启动")
		return
	}

	ph := sipphone.New(sipphone.Config{
		ListenAddr:  s.ListenAddr,
		User:        s.User,
		Password:    s.Password,
		Registrar:   s.Registrar,
		Realm:       s.Realm,
		DisplayName: s.DisplayName,
		Expires:     s.Expires,
		RTPPortMin:  s.RTPPortMin,
		RTPPortMax:  s.RTPPortMax,
		JitterDepth: s.JitterDepth,
		PreferCodec: s.PreferCodec,
		OnCall: func(c voice.Call) {
			// 与 AudioSocket 入口走同一个 Agent：VAD、打断、会话、回拨全部复用
			if err := r.agent.Handle(r.ctx, c); err != nil {
				log.Printf("[sip] 通话处理结束: %v", err)
			}
		},
	})
	if err := ph.Start(r.ctx); err != nil {
		log.Printf("[sip] 启动失败: %v", err)
		return
	}
	r.phone = ph
	log.Printf("[sip] 内置 SIP 终端已启动：监听 %s，号码 %s，注册器 %q",
		s.ListenAddr, s.User, s.Registrar)
}

// Stop 停止终端。
func (r *sipRuntime) Stop() {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.phone != nil {
		r.phone.Stop()
		r.phone = nil
	}
}

// Status 返回状态（供面板展示）。
func (r *sipRuntime) Status() sipphone.Status {
	r.mu.Lock()
	ph := r.phone
	r.mu.Unlock()
	if ph == nil {
		return sipphone.Status{}
	}
	return ph.Status()
}
