package netx

import (
	"net/url"
	"strings"
)

// RedactURL 用于日志/设置回显/备份脱敏：
//   - 去掉 URL 内嵌凭据（userinfo，整段删除，不保留用户名）
//   - 敏感查询参数（token/signature/key/auth/password/credential/policy 等）值替换为 ***
//   - 无法解析时返回占位符，绝不原样输出（防凭据随原文泄漏）
//
// 无敏感内容的 URL 原样返回（保持日志可读与幂等）。
func RedactURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil {
		return "[无法解析的 URL]"
	}
	changed := false
	if u.User != nil {
		u.User = nil
		changed = true
	}
	if u.RawQuery != "" {
		q := u.Query()
		for k := range q {
			if sensitiveURLParam(k) {
				q.Set(k, "***")
				changed = true
			}
		}
		if changed {
			u.RawQuery = q.Encode()
		}
	}
	if !changed {
		return raw
	}
	return u.String()
}

// RedactText 把任意日志/错误文本里出现的 http(s) URL 逐个脱敏（凭据、
// 敏感 query），其余文本原样保留（用于错误链/日志行统一脱敏）。
func RedactText(s string) string {
	if !strings.Contains(s, "http://") && !strings.Contains(s, "https://") {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	i := 0
	for i < len(s) {
		rest := s[i:]
		j := strings.Index(rest, "http://")
		if k := strings.Index(rest, "https://"); k >= 0 && (j < 0 || k < j) {
			j = k
		}
		if j < 0 {
			b.WriteString(rest)
			break
		}
		j += i
		b.WriteString(s[i:j])
		end := j
		for end < len(s) && !urlTextDelimiter(s[end]) {
			end++
		}
		cut := end
		for cut > j && (s[cut-1] == ',' || s[cut-1] == '.' || s[cut-1] == ';' || s[cut-1] == ':') {
			cut--
		}
		b.WriteString(RedactURL(s[j:cut]))
		b.WriteString(s[cut:end])
		i = end
	}
	return b.String()
}

func urlTextDelimiter(c byte) bool {
	return c <= 0x20 || c >= 0x80 || c == '"' || c == '\'' || c == '<' || c == '>' ||
		c == '`' || c == ')' || c == ']' || c == '}'
}

func sensitiveURLParam(k string) bool {
	k = strings.ToLower(strings.TrimSpace(k))
	for _, needle := range []string{
		"token", "signature", "sig", "credential", "password", "passwd",
		"secret", "auth", "key", "policy",
	} {
		if strings.Contains(k, needle) {
			return true
		}
	}
	return false
}
