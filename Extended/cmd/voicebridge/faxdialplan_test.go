package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"sipvoice/internal/fax"
)

// 回归：安装脚本用 -mode faxdialplan 生成 extensions_sipfax.conf。
// 这个输出必须和 fax.RenderDialplan() 逐字一致，否则全新部署与
// 「控制台保存传真页」会得到两份不同的拨号方案。
func TestFaxDialplanModeMatchesRender(t *testing.T) {
	dir := t.TempDir()
	out := filepath.Join(dir, "extensions_sipfax.conf")

	runFaxDialplan(out)

	got, err := os.ReadFile(out)
	if err != nil {
		t.Fatalf("读取生成结果失败: %v", err)
	}
	want := fax.RenderDialplan(fax.DefaultConfig())
	if string(got) != want {
		t.Fatalf("生成内容与 RenderDialplan 不一致\n---- got ----\n%s\n---- want ----\n%s", got, want)
	}
}

// 装全新机器上缺这两个上下文时，传真发送和 AI 回拨都是静默失效：
// Asterisk 对 include 缺失的文件只记一行警告，不报错。
// 所以这里把两个上下文的标志性指令都断言一遍。
func TestFaxDialplanHasBothContexts(t *testing.T) {
	dir := t.TempDir()
	out := filepath.Join(dir, "extensions_sipfax.conf")
	runFaxDialplan(out)

	raw, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	got := string(raw)

	musts := []string{
		"[fax-send]",
		"[fax-callback]",
		"SendFAX(",
		"AudioSocket(",
		"/var/lib/agentsip-pbx/callmap/",
		"USER_NO_FAX",
	}
	for _, m := range musts {
		if !strings.Contains(got, m) {
			t.Errorf("缺少 %q\n---- 实际 ----\n%s", m, got)
		}
	}

	// callmap 必须写在 AudioSocket 之前，否则 Go 侧读不到主叫号码
	iMap := strings.Index(got, "/callmap/")
	iSock := strings.Index(got, "AudioSocket(")
	if iMap < 0 || iSock < 0 || iMap > iSock {
		t.Errorf("callmap 写入必须在 AudioSocket 之前（map=%d sock=%d）", iMap, iSock)
	}
}
