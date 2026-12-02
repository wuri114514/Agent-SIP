package webui

import (
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"

	"agentsip/internal/mail"
)

// handleMail 读取/保存通知邮局设置，发送测试邮件。
//
// Agent-SIP 只用邮件做通知（告警、AI 回拨失败等），
// 不做收信转传真，因此这里没有 IMAP 相关分支。
func (s *Server) handleMail(w http.ResponseWriter, r *http.Request) {
	store := s.mailStore()

	switch r.Method {
	case http.MethodGet:
		st := store.Load()
		// 不回传授权码明文，只标记是否已设置
		st.Primary.Password = maskSecret(st.Primary.Password)
		st.Backup.Password = maskSecret(st.Backup.Password)
		writeJSON(w, map[string]any{"ok": true, "settings": st, "default_to": mail.DefaultNotifyTo})

	case http.MethodPost:
		// 先把原始 JSON 留着：要判断请求里到底带了哪几块配置，
		// 缺块不能当成“清空”（老版本页面/部分提交会把整块写成零值）。
		body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
		if err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		var env struct {
			Action   string          `json:"action"`
			Settings json.RawMessage `json:"settings"`
			To       string          `json:"to"`
		}
		if err := json.Unmarshal(body, &env); err != nil {
			http.Error(w, "配置解析失败: "+err.Error(), 400)
			return
		}

		var in mail.Settings
		if len(env.Settings) > 0 {
			if err := json.Unmarshal(env.Settings, &in); err != nil {
				http.Error(w, "配置解析失败: "+err.Error(), 400)
				return
			}
		}

		cur := store.Load()
		present := map[string]json.RawMessage{}
		_ = json.Unmarshal(env.Settings, &present)
		if _, ok := present["primary"]; !ok {
			in.Primary = cur.Primary
		}
		if _, ok := present["backup"]; !ok {
			in.Backup = cur.Backup
		}

		// 未修改时保留原授权码
		if in.Primary.Password == "" || strings.Contains(in.Primary.Password, "***") {
			in.Primary.Password = cur.Primary.Password
		}
		if in.Backup.Password == "" || strings.Contains(in.Backup.Password, "***") {
			in.Backup.Password = cur.Backup.Password
		}

		switch env.Action {
		case "save":
			if err := store.Save(in); err != nil {
				log.Printf("[webui] 保存邮件设置失败: %v", err)
				writeJSON(w, map[string]any{"ok": false, "message": "保存失败: " + err.Error()})
				return
			}
			log.Printf("[webui] 邮件设置已保存（发信 %s）", describeSMTP(in.Primary))
			writeJSON(w, map[string]any{"ok": true, "message": "邮件设置已保存"})

		case "test":
			// 先落盘再做测试：用户填完点按钮，输入不该因为测试失败而丢掉
			if err := store.Save(in); err != nil {
				log.Printf("[webui] 保存邮件设置失败（继续测试）: %v", err)
			}
			to := strings.TrimSpace(env.To)
			if to == "" {
				to = in.NotifyTo
			}
			if to == "" {
				to = mail.DefaultNotifyTo
			}
			via, err := mail.Test(in.Primary, to)
			if err != nil {
				store.SetLastTest(err.Error(), false)
				log.Printf("[webui] 测试邮件失败: %v", err)
				writeJSON(w, map[string]any{"ok": false, "message": "发送失败: " + err.Error()})
				return
			}
			msg := "测试邮件已发送到 " + to + "（" + via + "）"
			store.SetLastTest(msg, true)
			log.Printf("[webui] %s", msg)
			writeJSON(w, map[string]any{"ok": true, "message": msg})

		default:
			http.Error(w, "未知操作", 400)
		}
	default:
		http.Error(w, "method not allowed", 405)
	}
}

// describeSMTP 生成不含密码的日志摘要。
func describeSMTP(c mail.Config) string {
	if c.Host == "" {
		return "未配置"
	}
	user := c.Username
	if user == "" {
		user = "-"
	}
	return fmt.Sprintf("%s:%d/%s", c.Host, c.Port, user)
}

func maskSecret(s string) string {
	if s == "" {
		return ""
	}
	return "******"
}
