package sipproto

import (
	"strings"
	"testing"
)

func TestParseRequest(t *testing.T) {
	raw := strings.Join([]string{
		"INVITE sip:9000@example.com SIP/2.0",
		"Via: SIP/2.0/UDP 192.0.2.1:5060;branch=z9hG4bK1;rport",
		"From: \"Alice\" <sip:1001@example.com>;tag=abc123",
		"To: <sip:9000@example.com>",
		"Call-ID: 1234@192.0.2.1",
		"CSeq: 1 INVITE",
		"Contact: <sip:1001@192.0.2.1:5060>",
		"Content-Type: application/sdp",
		"Content-Length: 0",
		"",
		"",
	}, "\r\n")

	m, err := Parse([]byte(raw))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if !m.IsRequest() || m.Method != "INVITE" {
		t.Fatalf("方法解析错误: %q", m.Method)
	}
	if m.URI == nil || m.URI.User != "9000" || m.URI.Host != "example.com" {
		t.Fatalf("URI 解析错误: %+v", m.URI)
	}
	if got := HeaderUser(m.Get("from")); got != "1001" {
		t.Errorf("主叫解析错误: %q", got)
	}
	if got := HeaderParam(m.Get("from"), "tag"); got != "abc123" {
		t.Errorf("tag 解析错误: %q", got)
	}
	if got := HeaderParam(m.Get("via"), "branch"); got != "z9hG4bK1" {
		t.Errorf("branch 解析错误: %q", got)
	}
}

func TestParseResponseRoundTrip(t *testing.T) {
	raw := strings.Join([]string{
		"SIP/2.0 200 OK",
		"Via: SIP/2.0/UDP 192.0.2.1:5060;branch=z9hG4bK1",
		"From: <sip:1001@example.com>;tag=abc",
		"To: <sip:9000@example.com>;tag=xyz",
		"Call-ID: 1234@192.0.2.1",
		"CSeq: 1 INVITE",
		"Content-Type: application/sdp",
		"Content-Length: 5",
		"",
		"hello",
	}, "\r\n")

	m, err := Parse([]byte(raw))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if m.IsRequest() || m.StatusCode != 200 || m.Reason != "OK" {
		t.Fatalf("响应解析错误: %d %q", m.StatusCode, m.Reason)
	}
	if string(m.Body) != "hello" {
		t.Errorf("消息体错误: %q", m.Body)
	}

	// 重新编码后应能再次被解析，且关键头不变
	again, err := Parse(m.Bytes())
	if err != nil {
		t.Fatalf("重新解析失败: %v", err)
	}
	if again.StatusCode != 200 || again.Get("call-id") != m.Get("call-id") {
		t.Errorf("往返后不一致")
	}
	if string(again.Body) != "hello" {
		t.Errorf("往返后消息体错误: %q", again.Body)
	}
}

func TestParseFoldedHeader(t *testing.T) {
	raw := "INVITE sip:a@b SIP/2.0\r\nSubject: hello\r\n world\r\nContent-Length: 0\r\n\r\n"
	m, err := Parse([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	if got := m.Get("subject"); got != "hello world" {
		t.Errorf("折行未合并: %q", got)
	}
}

func TestBuildRequest(t *testing.T) {
	m := &Message{
		Method:  "INVITE",
		URI:     &URI{Scheme: "sip", User: "9000", Host: "example.com", Port: 5060, Params: map[string]string{}},
		Headers: map[string][]string{},
	}
	m.Set("Via", "SIP/2.0/UDP 192.0.2.1:5060;branch=z9hG4bK2")
	m.Set("From", "<sip:1001@example.com>;tag=t1")
	m.Set("To", "<sip:9000@example.com>")
	m.Set("Call-ID", "c1@192.0.2.1")
	m.Set("CSeq", "1 INVITE")
	m.Body = []byte("v=0\r\n")

	out := string(m.Bytes())
	for _, want := range []string{
		"INVITE sip:9000@example.com SIP/2.0\r\n",
		"Via: SIP/2.0/UDP 192.0.2.1:5060;branch=z9hG4bK2\r\n",
		"Call-ID: c1@192.0.2.1\r\n",
		"Content-Length: 5\r\n",
		"v=0\r\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("编码结果缺少 %q\n实际:\n%s", want, out)
		}
	}
}

func TestParseURI(t *testing.T) {
	cases := []struct {
		in, user, host string
		port           int
	}{
		{"sip:1001@192.0.2.1:5060", "1001", "192.0.2.1", 5060},
		{"sip:9000@example.com", "9000", "example.com", 5060},
		{"<sip:bob@host:5070;transport=tcp>", "bob", "host", 5070},
		{"sip:host", "", "host", 5060},
	}
	for _, c := range cases {
		u, err := ParseURI(c.in)
		if err != nil {
			t.Errorf("%s: %v", c.in, err)
			continue
		}
		if u.User != c.user || u.Host != c.host || u.Port != c.port {
			t.Errorf("%s → user=%q host=%q port=%d，期望 %q %q %d",
				c.in, u.User, u.Host, u.Port, c.user, c.host, c.port)
		}
	}
}

func TestParseSDPAndNegotiate(t *testing.T) {
	body := strings.Join([]string{
		"v=0",
		"o=- 1 1 IN IP4 203.0.113.5",
		"s=-",
		"c=IN IP4 203.0.113.5",
		"t=0 0",
		"m=audio 40002 RTP/AVP 8 101",
		"a=rtpmap:8 PCMA/8000",
		"a=rtpmap:101 telephone-event/8000",
		"a=sendrecv",
	}, "\r\n")

	s := ParseSDP([]byte(body))
	if s.Address != "203.0.113.5" {
		t.Errorf("连接地址错误: %q", s.Address)
	}
	if s.AudioPort() != 40002 {
		t.Errorf("端口错误: %d", s.AudioPort())
	}
	pt, name, ok := s.Negotiate()
	if !ok || pt != PayloadPCMA || name != "PCMA" {
		t.Errorf("协商结果错误: pt=%d name=%q ok=%v", pt, name, ok)
	}
}

func TestBuildSDP(t *testing.T) {
	out := string(Session{Address: "192.0.2.9"}.Build())
	for _, want := range []string{
		"c=IN IP4 192.0.2.9",
		"m=audio 0 RTP/AVP 0 8 101",
		"a=rtpmap:0 PCMU/8000",
		"a=rtpmap:101 telephone-event/8000",
		"a=sendrecv",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("SDP 缺少 %q\n实际:\n%s", want, out)
		}
	}
}

func TestDigestAuth(t *testing.T) {
	a, ok := ParseChallenge(`Digest realm="asterisk", nonce="1234abcd", qop="auth,auth-int", algorithm=MD5, opaque="xyz"`)
	if !ok {
		t.Fatal("应能解析认证挑战")
	}
	if a.Realm != "asterisk" || a.Nonce != "1234abcd" || a.Qop != "auth" || a.Opaque != "xyz" {
		t.Fatalf("挑战解析错误: %+v", a)
	}

	a.Username = "1001"
	a.Password = "secret"
	h := a.Authorization("REGISTER", "sip:example.com")
	for _, want := range []string{`username="1001"`, `realm="asterisk"`, `qop=auth`, `nc=00000001`, `response="`} {
		if !strings.Contains(h, want) {
			t.Errorf("Authorization 缺少 %q\n实际: %s", want, h)
		}
	}

	// RFC 2617 的经典测试向量（MD5 + qop=auth）
	ref := &DigestAuth{
		Username: "Mufasa", Password: "Circle Of Life",
		Realm: "testrealm@host.com", Nonce: "dcd98b7102dd2f0e8b11d0f600bfb0c093",
		Qop: "auth", Algorithm: "MD5", CNonce: "0a4f113b", NC: 0,
		Opaque: "5ccc069c403ebaf9f0171e9517f40e41",
	}
	got := ref.Authorization("GET", "/dir/index.html")
	if !strings.Contains(got, `response="6629fae49393a05397450978507c4ef1"`) {
		t.Errorf("RFC 2617 向量不匹配:\n%s", got)
	}
}

func TestStatusReason(t *testing.T) {
	if StatusReason(200) != "OK" || StatusReason(486) != "Busy Here" {
		t.Errorf("原因短语映射错误")
	}
}
