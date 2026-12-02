package sipproto

import (
	"crypto/md5"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
)

// DigestAuth 是 Digest 认证参数（RFC 2617 / RFC 7616 的子集）。
type DigestAuth struct {
	Username  string
	Password  string
	Realm     string
	Nonce     string
	Qop       string // "auth" 或不带
	Algorithm string // MD5 / MD5-sess / SHA-256 / SHA-256-sess
	Opaque    string
	CNonce    string
	NC        int
}

// ParseChallenge 解析 WWW-Authenticate / Proxy-Authenticate 头。
//
// 形如：Digest realm="x", nonce="y", qop="auth", algorithm=MD5
func ParseChallenge(header string) (*DigestAuth, bool) {
	h := strings.TrimSpace(header)
	if len(h) < 6 || !strings.EqualFold(h[:6], "digest") {
		return nil, false
	}
	a := &DigestAuth{Algorithm: "MD5"}
	rest := strings.TrimSpace(h[6:])

	// 逐项解析 key=value，值可能带引号
	for _, item := range splitAuthParams(rest) {
		k, v, ok := strings.Cut(item, "=")
		if !ok {
			continue
		}
		k = strings.ToLower(strings.TrimSpace(k))
		v = strings.Trim(strings.TrimSpace(v), `"`)
		switch k {
		case "realm":
			a.Realm = v
		case "nonce":
			a.Nonce = v
		case "opaque":
			a.Opaque = v
		case "qop":
			// 可能是 "auth,auth-int"
			for _, q := range strings.Split(v, ",") {
				if strings.EqualFold(strings.TrimSpace(q), "auth") {
					a.Qop = "auth"
					break
				}
			}
			if a.Qop == "" {
				a.Qop = strings.TrimSpace(v) // 保留原值，按不支持处理
			}
		case "algorithm":
			a.Algorithm = v
		}
	}
	if a.Nonce == "" {
		return nil, false
	}
	return a, true
}

// splitAuthParams 按逗号切分，但跳过引号内的逗号。
func splitAuthParams(s string) []string {
	var out []string
	var cur strings.Builder
	inQuote := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c == '"':
			inQuote = !inQuote
			cur.WriteByte(c)
		case c == ',' && !inQuote:
			if v := strings.TrimSpace(cur.String()); v != "" {
				out = append(out, v)
			}
			cur.Reset()
		default:
			cur.WriteByte(c)
		}
	}
	if v := strings.TrimSpace(cur.String()); v != "" {
		out = append(out, v)
	}
	return out
}

// Authorization 生成 Authorization / Proxy-Authorization 头值。
//
// method / uri 必须是实际请求行里的值（uri 即 Request-URI 字符串）。
func (a *DigestAuth) Authorization(method, uri string) string {
	algo := a.Algorithm
	if algo == "" {
		algo = "MD5"
	}
	base := strings.TrimSuffix(strings.ToUpper(algo), "-SESS")

	ha1 := hashHex(base, a.Username+":"+a.Realm+":"+a.Password)
	ha2 := hashHex(base, strings.ToUpper(method)+":"+uri)
	if strings.HasSuffix(strings.ToUpper(algo), "-SESS") {
		ha1 = hashHex(base, ha1+":"+a.Nonce+":"+a.CNonce)
	}

	if a.CNonce == "" {
		a.CNonce = randomHex(8)
	}
	a.NC++

	var response string
	if a.Qop == "auth" {
		nc := fmt.Sprintf("%08x", a.NC)
		response = hashHex(base, strings.Join([]string{
			ha1, a.Nonce, nc, a.CNonce, "auth", ha2,
		}, ":"))
	} else {
		response = hashHex(base, ha1+":"+a.Nonce+":"+ha2)
	}

	var b strings.Builder
	fmt.Fprintf(&b, `Digest username="%s", realm="%s", nonce="%s", uri="%s"`,
		a.Username, a.Realm, a.Nonce, uri)
	if a.Qop == "auth" {
		fmt.Fprintf(&b, `, qop=auth, nc=%08x, cnonce="%s"`, a.NC, a.CNonce)
	}
	fmt.Fprintf(&b, `, response="%s"`, response)
	if a.Algorithm != "" {
		fmt.Fprintf(&b, ", algorithm=%s", a.Algorithm)
	}
	if a.Opaque != "" {
		fmt.Fprintf(&b, `, opaque="%s"`, a.Opaque)
	}
	return b.String()
}

// hashHex 按算法取摘要。
func hashHex(algo, s string) string {
	switch strings.ToUpper(algo) {
	case "SHA-256":
		sum := sha256.Sum256([]byte(s))
		return hex.EncodeToString(sum[:])
	default: // MD5
		sum := md5.Sum([]byte(s))
		return hex.EncodeToString(sum[:])
	}
}

// randomHex 生成 n 字节的随机十六进制串。
func randomHex(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		// 随机失败就退化（仅影响 cnonce 的唯一性）
		for i := range b {
			b[i] = byte(i * 37)
		}
	}
	return hex.EncodeToString(b)
}

// NonceGenerator 生成服务端 nonce 并校验（简版，不做时间窗）。
type NonceGenerator struct {
	secret string
}

// NewNonceGenerator 创建 nonce 生成器。
func NewNonceGenerator() *NonceGenerator {
	return &NonceGenerator{secret: randomHex(16)}
}

// Nonce 生成一个新的 nonce。
func (g *NonceGenerator) Nonce() string {
	return randomHex(16)
}

// Challenge 生成 WWW-Authenticate 头值。
func (g *NonceGenerator) Challenge(realm, nonce string) string {
	return fmt.Sprintf(`Digest realm="%s", nonce="%s", qop="auth", algorithm=MD5`, realm, nonce)
}
