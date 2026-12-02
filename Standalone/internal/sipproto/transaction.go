package sipproto

import (
	"context"
	"fmt"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"
)

// 事务计时参数（RFC 3261 的 Timer A/B，取公网环境下稳妥的值）。
const (
	timerA     = 500 * time.Millisecond // 初始重传间隔，逐次翻倍
	timerB     = 32 * time.Second       // 客户端事务总超时
	maxRetrans = 4 * time.Second        // 重传间隔上限
)

// ClientTransaction 是一次「发请求、等最终响应」的客户端事务。
type ClientTransaction struct {
	req    *Message
	tx     *Transport
	remote *net.UDPAddr

	responses chan *Message
	done      chan struct{}
	err       error
	mu        sync.Mutex
	stopped   bool
	branch    string
}

// Responses 返回响应通道。
func (t *ClientTransaction) Responses() <-chan *Message { return t.responses }

// Done 在事务结束时关闭。
func (t *ClientTransaction) Done() <-chan struct{} { return t.done }

// Err 返回事务失败原因。
func (t *ClientTransaction) Err() error {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.err
}

// Branch 返回本事务的 Via branch。
func (t *ClientTransaction) Branch() string { return t.branch }

// Stop 主动结束事务。
func (t *ClientTransaction) Stop() {
	t.mu.Lock()
	if t.stopped {
		t.mu.Unlock()
		return
	}
	t.stopped = true
	t.mu.Unlock()
	close(t.done)
	t.tx.unregisterClientTx(t)
}

// finish 结束事务并记录错误。
func (t *ClientTransaction) finish(err error) {
	t.mu.Lock()
	if t.stopped {
		t.mu.Unlock()
		return
	}
	t.stopped = true
	t.err = err
	t.mu.Unlock()
	close(t.done)
	t.tx.unregisterClientTx(t)
}

// deliver 把响应投递给等待方；通道满则丢弃。
func (t *ClientTransaction) deliver(res *Message) {
	select {
	case t.responses <- res:
	default:
	}
}

// matches 判断响应是否属于本事务。
func (t *ClientTransaction) matches(res *Message) bool {
	if res.Get("call-id") != t.req.Get("call-id") {
		return false
	}
	if HeaderParam(res.Get("via"), "branch") != t.branch {
		return false
	}
	_, method := SplitCSeq(res.Get("cseq"))
	return method == t.req.Method
}

// SplitCSeq 拆分 CSeq 为序号与方法。
func SplitCSeq(v string) (uint32, string) {
	f := strings.Fields(v)
	if len(f) < 2 {
		return 0, ""
	}
	n, _ := strconv.ParseUint(f[0], 10, 32)
	return uint32(n), strings.ToUpper(f[1])
}

// NewClientTransaction 发出请求并开始等待响应。
//
// 调用方负责填好 From/To/Call-ID/CSeq；Via 上会自动补 branch。
func (t *Transport) NewClientTransaction(req *Message, remote *net.UDPAddr) (*ClientTransaction, error) {
	via := req.Get("via")
	branch := HeaderParam(via, "branch")
	if branch == "" {
		branch = NewBranch()
		if via == "" {
			via = fmt.Sprintf("SIP/2.0/UDP %s;branch=%s", t.LocalAddr(), branch)
		} else {
			via += ";branch=" + branch
		}
		req.Set("Via", via)
	}
	ct := &ClientTransaction{
		req:       req,
		tx:        t,
		remote:    remote,
		responses: make(chan *Message, 16),
		done:      make(chan struct{}),
		branch:    branch,
	}
	t.registerClientTx(ct)

	if err := t.Send(req, remote); err != nil {
		ct.finish(err)
		return ct, err
	}
	go ct.run()
	return ct, nil
}

// run 处理重传与超时。
func (ct *ClientTransaction) run() {
	deadline := time.Now().Add(timerB)
	interval := timerA
	timer := time.NewTimer(interval)
	defer timer.Stop()

	for {
		select {
		case <-ct.done:
			return
		case <-timer.C:
			if time.Now().After(deadline) {
				ct.finish(fmt.Errorf("sipproto: %s 请求超时", ct.req.Method))
				return
			}
			// ACK 不重传，其余方法按指数退避重传
			if ct.req.Method != "ACK" {
				_ = ct.tx.Send(ct.req, ct.remote)
			}
			if interval < maxRetrans {
				interval *= 2
			}
			timer.Reset(interval)
		}
	}
}

// WaitFinal 阻塞等待第一个 >=200 的响应，或事务结束。
func (ct *ClientTransaction) WaitFinal(ctx context.Context) (*Message, error) {
	for {
		select {
		case <-ctx.Done():
			ct.Stop()
			return nil, ctx.Err()
		case <-ct.done:
			return nil, ct.Err()
		case res := <-ct.responses:
			if res.StatusCode >= 200 {
				ct.Stop()
				return res, nil
			}
		}
	}
}

// Do 是「发一个请求并等最终响应」的便捷封装。
func (t *Transport) Do(ctx context.Context, req *Message, remote *net.UDPAddr) (*Message, error) {
	ct, err := t.NewClientTransaction(req, remote)
	if err != nil {
		return nil, err
	}
	return ct.WaitFinal(ctx)
}
