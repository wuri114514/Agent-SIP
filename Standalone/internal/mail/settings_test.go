package mail

import (
	"os"
	"path/filepath"
	"testing"
)

// mail.json 可能是 install 时由 root 建的，服务以 agentsip 身份保存时
// 必须靠「目录内建临时文件 + rename」才能成功；顺带确认不留垃圾文件。
func TestStoreSaveAtomic(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "mail.json")
	st := &Store{Path: p}

	s := DefaultSettings()
	s.Enabled = true
	s.NotifyTo = "boss@example.com"
	s.Primary.Host = "smtp.example.com"
	s.Primary.Username = "notify@example.com"
	s.Primary.Password = "code"
	if err := st.Save(s); err != nil {
		t.Fatalf("Save: %v", err)
	}

	got := st.Load()
	if !got.Enabled || got.NotifyTo != "boss@example.com" {
		t.Errorf("读回来的设置不对: %+v", got)
	}
	if got.Primary.Host != "smtp.example.com" || got.Primary.Password != "code" {
		t.Errorf("SMTP 配置不对: %+v", got.Primary)
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	if len(names) != 1 || names[0] != "mail.json" {
		t.Fatalf("目录里应只有 mail.json，实际 %v", names)
	}
}
