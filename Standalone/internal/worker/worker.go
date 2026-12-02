// Package worker 执行会话里的异步任务。
//
// Agent-SIP 只保留「AI 主动回拨」这一类任务：通话中 AI 判断需要再联系用户时，
// 会议话里挂一个 callback 任务，由 worker 到点执行。
//
// 回拨能力通过 Originate 注入：上层决定是走 SIP 外呼还是别的通道，
// worker 不关心具体传输层。
package worker

import (
	"context"
	"fmt"
	"log"
	"sync"
	"time"

	"agentsip/internal/config"
	"agentsip/internal/session"
)

// Worker 是后台任务执行器。
type Worker struct {
	Sessions *session.Manager
	// Originate 由上层注入：向外呼叫指定号码，接通后执行指定上下文。
	Originate func(ctx context.Context, number, contextName, exten string) error
	// Notify 发通知（失败/完成时用）。
	Notify func(ctx context.Context, title, body string) error

	mu   sync.Mutex
	busy map[string]bool // 正在执行的任务 id
}

// New 创建 worker。
func New(sm *session.Manager) *Worker {
	return &Worker{Sessions: sm, busy: map[string]bool{}}
}

// Run 阻塞轮询待办任务，直到 ctx 取消。
func (w *Worker) Run(ctx context.Context) {
	tick := time.NewTicker(3 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			w.sweep(ctx)
		}
	}
}

// sweep 扫一遍所有会话的待办任务并执行。
func (w *Worker) sweep(ctx context.Context) {
	if w.Sessions == nil {
		return
	}
	for _, item := range w.Sessions.PendingTasks() {
		key, task := item.Key, item.Task
		if !taskReady(task.CreatedAt, task.Params) {
			continue
		}
		w.mu.Lock()
		if w.busy[task.ID] {
			w.mu.Unlock()
			continue
		}
		w.busy[task.ID] = true
		w.mu.Unlock()

		go func() {
			defer func() {
				w.mu.Lock()
				delete(w.busy, task.ID)
				w.mu.Unlock()
			}()
			w.exec(ctx, key, task)
		}()
	}
}

// exec 执行单个任务。
func (w *Worker) exec(ctx context.Context, key string, t session.Task) {
	c := config.Get()
	switch t.Type {
	case "callback":
		w.doCallback(ctx, key, t, c)
	default:
		log.Printf("[worker] 未知任务类型 %q，跳过", t.Type)
		w.Sessions.FinishTask(key, t.ID, true, "未知任务类型")
	}
}

// taskReady 判断带延迟的任务是否已到执行时间。
// 参数 delay 单位为秒；缺省表示立即执行。
func taskReady(created time.Time, params map[string]any) bool {
	if params == nil {
		return true
	}
	raw, ok := params["delay"]
	if !ok {
		return true
	}
	var sec int
	switch v := raw.(type) {
	case int:
		sec = v
	case int64:
		sec = int(v)
	case float64:
		sec = int(v)
	default:
		return true
	}
	if sec <= 0 {
		return true
	}
	return time.Since(created) >= time.Duration(sec)*time.Second
}

// doCallback 按回拨策略决定是否主动拨打用户号码。
func (w *Worker) doCallback(ctx context.Context, key string, t session.Task, c *config.Config) {
	policy := c.Session.CallbackPolicy
	msg, _ := t.Params["message"].(string)
	if msg == "" {
		msg = "我这里有一件事想跟您确认一下。"
	}

	switch policy {
	case "never":
		log.Printf("[worker] 回拨策略为 never，跳过（号码 %s）", key)
		w.Sessions.FinishTask(key, t.ID, false, "策略为 never")
		return
	case "notify":
		if w.Notify != nil {
			if err := w.Notify(ctx, "Agent-SIP 有话想跟您说",
				fmt.Sprintf("AI 想回拨到 %s：%s", key, msg)); err != nil {
				log.Printf("[worker] 回拨通知失败: %v", err)
			}
		}
		log.Printf("[worker] 回拨策略为 notify，已发通知（号码 %s）", key)
		w.Sessions.FinishTask(key, t.ID, false, "")
		return
	}

	// 默认 ask：直接拨一次，拨不通再发通知
	if w.Originate == nil {
		log.Printf("[worker] 未配置拨号能力，改为发通知（号码 %s）", key)
		if w.Notify != nil {
			_ = w.Notify(ctx, "Agent-SIP 有话想跟您说",
				fmt.Sprintf("AI 想回拨到 %s：%s", key, msg))
		}
		w.Sessions.FinishTask(key, t.ID, false, "未配置拨号能力")
		return
	}

	log.Printf("[worker] 主动回拨 → %s", key)
	if err := w.Originate(ctx, key, "ai-callback", "reply"); err != nil {
		log.Printf("[worker] 回拨失败: %v", err)
		w.Sessions.FinishTask(key, t.ID, true, err.Error())
		w.Sessions.EndCall(key)
		if w.Notify != nil {
			_ = w.Notify(ctx, "Agent-SIP 回拨失败",
				fmt.Sprintf("尝试回拨 %s 失败：%v", key, err))
		}
		return
	}
	log.Printf("[worker] 回拨完成 → %s", key)
	w.Sessions.FinishTask(key, t.ID, false, "")
	w.Sessions.EndCall(key) // 复位为 idle，避免卡在 in_call
}
