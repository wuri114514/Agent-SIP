package config

// SIPConfig 是本机作为 SIP 终端的设置。
//
// AudioSocket 是兼容入口（前面挂 Asterisk/FreeSWITCH），
// SIP 是主入口：Agent-SIP 自己注册、自己接听，不需要任何 PBX。
type SIPConfig struct {
	// Enabled 为 true 时启动内置 SIP 终端。
	Enabled bool `json:"enabled"`
	// ListenAddr 是 SIP 监听地址，如 0.0.0.0:5060。
	ListenAddr string `json:"listen_addr"`
	// User 是本机号码（注册用户名，也是 Contact 的用户部分）。
	User string `json:"user"`
	// Password 走 secrets.json 加密保存；这里只留是否已设置。
	Password string `json:"password"`
	// Registrar 是注册服务器，如 sip:pbx.example.com 或 1.2.3.4:5060。
	// 留空则不注册，只做被叫（对方直拨本机地址）。
	Registrar string `json:"registrar"`
	// Realm 留空则用注册器域名。
	Realm string `json:"realm"`
	// DisplayName 是 From 头的显示名。
	DisplayName string `json:"display_name"`
	// Expires 注册有效期（秒）。
	Expires int `json:"expires"`
	// RTPPortMin / RTPPortMax 是媒体端口范围；都为 0 表示随机。
	RTPPortMin int `json:"rtp_port_min"`
	RTPPortMax int `json:"rtp_port_max"`
	// JitterDepth 抖动缓冲深度（20ms 帧数）。
	JitterDepth int `json:"jitter_depth"`
	// PreferCodec 为 auto / PCMU / PCMA。
	PreferCodec string `json:"prefer_codec"`
}

// DefaultSIPConfig 返回一份可直接用的默认设置。
//
// 默认不启用：用户填好号码与注册服务器后再打开。
func DefaultSIPConfig() SIPConfig {
	return SIPConfig{
		Enabled:     false,
		ListenAddr:  "0.0.0.0:5060",
		Expires:     300,
		RTPPortMin:  40000,
		RTPPortMax:  40100,
		JitterDepth: 6,
		PreferCodec: "auto",
		DisplayName: "Agent-SIP",
	}
}

// Normalize 清理字段。
func (s *SIPConfig) Normalize() {
	d := DefaultSIPConfig()
	if s.ListenAddr == "" {
		s.ListenAddr = d.ListenAddr
	}
	if s.Expires <= 0 {
		s.Expires = d.Expires
	}
	if s.DisplayName == "" {
		s.DisplayName = d.DisplayName
	}
	if s.JitterDepth <= 0 {
		s.JitterDepth = d.JitterDepth
	}
	if s.JitterDepth > 32 {
		s.JitterDepth = 32
	}
	if s.RTPPortMin <= 0 {
		s.RTPPortMin = d.RTPPortMin
	}
	if s.RTPPortMax <= 0 {
		s.RTPPortMax = s.RTPPortMin + 100
	}
	if s.RTPPortMax < s.RTPPortMin {
		s.RTPPortMax = s.RTPPortMin + 100
	}
	switch s.PreferCodec {
	case "PCMU", "PCMA", "auto", "":
	default:
		s.PreferCodec = "auto"
	}
	if s.PreferCodec == "" {
		s.PreferCodec = "auto"
	}
}
