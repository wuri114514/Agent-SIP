package webui

import (
	"encoding/json"
	"log"
	"net/http"
	"strings"

	"agentsip/internal/config"
)

// SIPStatus 是 /api/sip 返回的运行状态（由上层注入）。
type SIPStatus struct {
	Enabled    bool   `json:"enabled"`
	ListenAddr string `json:"listen_addr,omitempty"`
	User       string `json:"user,omitempty"`
	Registrar  string `json:"registrar,omitempty"`
	Registered bool   `json:"registered"`
	LastError  string `json:"last_error,omitempty"`
	ActiveCall int    `json:"active_calls"`
}

// SIPView 是脱敏后的 SIP 设置。
type SIPView struct {
	config.SIPConfig
	// PasswordSet 表示已设置密码（不回传明文）
	PasswordSet bool `json:"password_set"`
}

// handleSIP 读取/保存内置 SIP 终端设置，并返回运行状态。
//
//	GET  /api/sip          → { settings, status }
//	POST /api/sip {config} → 保存并热重建终端
func (s *Server) handleSIP(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		cfg := config.Get()
		v := SIPView{SIPConfig: cfg.SIP, PasswordSet: cfg.SIP.Password != ""}
		v.Password = maskSecret(cfg.SIP.Password)
		writeJSON(w, map[string]any{"ok": true, "settings": v, "status": s.sipStatus()})

	case http.MethodPost:
		var in struct {
			Config config.SIPConfig `json:"config"`
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			http.Error(w, "配置解析失败: "+err.Error(), 400)
			return
		}
		c := in.Config
		// 密码留空或掩码时保留原值
		cur := config.Get()
		if c.Password == "" || strings.Contains(c.Password, "***") {
			c.Password = cur.SIP.Password
		}
		c.Normalize()

		// 校验：启用时必须填号码
		if c.Enabled && strings.TrimSpace(c.User) == "" {
			writeJSON(w, map[string]any{"ok": false, "message": "启用内置 SIP 前必须填写号码/账号"})
			return
		}

		next := *cur
		next.SIP = c
		if err := config.Set(&next); err != nil {
			log.Printf("[webui] 保存 SIP 设置失败: %v", err)
			writeJSON(w, map[string]any{"ok": false, "message": "保存失败: " + err.Error()})
			return
		}
		if s.opt.OnConfig != nil {
			s.opt.OnConfig(&next) // 触发重建（main 里的 sipRuntime）
		}
		log.Printf("[webui] SIP 设置已保存（启用=%v 号码=%s 注册器=%s RTP %d-%d）",
			c.Enabled, c.User, c.Registrar, c.RTPPortMin, c.RTPPortMax)

		msg := "SIP 设置已保存"
		if c.Enabled {
			msg += "，终端已按新配置重建"
		} else {
			msg += "，内置终端已关闭"
		}
		writeJSON(w, map[string]any{"ok": true, "message": msg, "status": s.sipStatus()})

	default:
		http.Error(w, "method not allowed", 405)
	}
}

// sipStatus 返回当前状态；未注入时返回空状态。
func (s *Server) sipStatus() SIPStatus {
	if s.opt.SIPStatus == nil {
		return SIPStatus{}
	}
	return s.opt.SIPStatus()
}
