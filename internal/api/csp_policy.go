package api

import (
	"context"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"

	"moo/internal/panel"
)

// cspReportEndpoint 返回本请求对应的上报路径：面板网关挂载在 /app/moo 前缀下，
// 浏览器按文档源解析绝对路径；直连 38100 则无前缀。按请求实际路径决定，避免
// 网关模式上报打到错误路径（404）。
type cspPrefixCtxKey struct{}

// cspPrefixedRequest 在安全头中间件（StripPrefix 外层）把「请求带网关前缀」
// 记入 context，供内层 handler（已剥前缀）正确展示 report_endpoint。
func cspPrefixedRequest(r *http.Request) *http.Request {
	if r == nil || r.URL == nil {
		return r
	}
	p := r.URL.Path
	if p == GatewayPrefix || strings.HasPrefix(p, GatewayPrefix+"/") {
		return r.WithContext(context.WithValue(r.Context(), cspPrefixCtxKey{}, true))
	}
	return r
}

func cspReportEndpoint(r *http.Request) string {
	if r == nil {
		return cspReportPath
	}
	if v, _ := r.Context().Value(cspPrefixCtxKey{}).(bool); v {
		return GatewayPrefix + cspReportPath
	}
	if r.URL != nil {
		p := r.URL.Path
		if p == GatewayPrefix || strings.HasPrefix(p, GatewayPrefix+"/") {
			return GatewayPrefix + cspReportPath
		}
	}
	return cspReportPath
}

// cspEnforceEnabled：默认仍 Report-Only（观察阶段）。强制条件（任一）：
//   - 环境变量 MOO_CSP_ENFORCE=1（显式 =0 可强制关闭并优先于配置）；
//   - 配置 csp_enforce=true（主 NAS 原生应用无平台 env 注入入口，
//     用配置开关即可 A/B，不必改平台启动方式）。
func (s *Server) cspEnforceEnabled() bool {
	if v := os.Getenv("MOO_CSP_ENFORCE"); v != "" {
		return v == "1"
	}
	if c := s.cfg(); c != nil {
		return c.CSPEnforce
	}
	return false
}

// cspPolicy 组装完整 CSP（Report-Only 或强制共用）：
//   - script-src 的内联脚本哈希由 tools/gen_csp_hash.py 构建期生成；
//   - frame-src 只列精确 origin（'self' + 已知/记录的面板 origin），绝不用 *；
//   - report-uri 指向本应用的上报端点（带网关前缀）。
func (s *Server) cspPolicy(r *http.Request) string {
	script := "'self'"
	if h := strings.TrimSpace(cspInlineScriptHashes); h != "" {
		script += " " + h
	}
	parts := []string{
		"default-src 'self'",
		"base-uri 'self'",
		"object-src 'none'",
		"frame-ancestors 'self'",
		"script-src " + script,
		"style-src 'self' 'unsafe-inline'",
		// img-src 额外放行 http:/https:（只放行外部图片方案源，不是 *）：README 里
		// shields.io 等非 GitHub 徽章/截图长期由浏览器直连（0.6.685 行为）。强制 CSP
		// 实测只留 'self' 会拦掉这些可见图片（详情页 img-src 违规），属用户可见回归；
		// 主动内容仍由 script-src/style-src/object-src/frame-src/connect-src 等约束。
		"img-src 'self' data: blob: https: http:",
		"font-src 'self' data:",
		"connect-src 'self'",
		"media-src 'self' blob:",
		"worker-src 'self' blob:",
		"frame-src " + strings.Join(s.cspFrameSources(r), " "),
		"manifest-src 'self'",
		"form-action 'self'",
		"report-uri " + cspReportEndpoint(r),
	}
	return strings.Join(parts, "; ")
}

// cspHostForURL 把 host 渲染成 URL 主机部分（IPv6 加方括号）。
func cspHostForURL(host string) string {
	if strings.Contains(host, ":") {
		return "[" + host + "]"
	}
	return host
}

// cspOriginFromRaw 从任意 URL 提取精确 origin（scheme://host[:port]）；
// 仅接受 http/https、host 非空、不带 userinfo。默认端口省略。
func cspOriginFromRaw(raw string) (string, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", false
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil {
		return "", false
	}
	host := strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
	if host == "" {
		return "", false
	}
	port := u.Port()
	if port == "" {
		if u.Scheme == "https" {
			port = "443"
		} else {
			port = "80"
		}
	}
	if (u.Scheme == "http" && port == "80") || (u.Scheme == "https" && port == "443") {
		return u.Scheme + "://" + cspHostForURL(host), true
	}
	return u.Scheme + "://" + net.JoinHostPort(host, port), true
}

func cspRequestHostname(r *http.Request) string {
	if r == nil {
		return ""
	}
	h := strings.TrimSpace(r.Host)
	if h == "" {
		return ""
	}
	if host, _, err := net.SplitHostPort(h); err == nil {
		h = host
	}
	h = strings.Trim(h, "[]")
	return strings.ToLower(strings.TrimSuffix(h, "."))
}

func cspIsLoopbackHost(h string) bool {
	switch strings.ToLower(h) {
	case "127.0.0.1", "::1", "localhost":
		return true
	}
	return false
}

// cspRebasedPanelOrigin 把本机解析出的面板基址（回环）换到当前页面主机名
// （与前端 panelBaseForBrowser 同一口径），协议与端口保持不变。
func cspRebasedPanelOrigin(resolved, pageHost string) (string, bool) {
	u, err := url.Parse(strings.TrimSpace(resolved))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", false
	}
	host := strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
	if host == "" {
		return "", false
	}
	if pageHost != "" && cspIsLoopbackHost(host) && !cspIsLoopbackHost(pageHost) {
		host = pageHost
	}
	port := u.Port()
	return cspOriginFromRaw(u.Scheme + "://" + net.JoinHostPort(host, firstNonEmpty(port, map[bool]string{true: "443", false: "80"}[u.Scheme == "https"])))
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// cspFrameSources 返回 frame-src 白名单：'self' + 精确面板 origin 候选。
//  1. 配置 panel_base_url；
//  2. 运行期 GET /api/official/authorize?base= 记录过的 origin（内存，有界）；
//  3. 本机解析出的面板回环基址换页主机名（自定义端口生效）；
//  4. 非网关直连时同主机默认面板端口 5666/5667（前端 guessPanelBase 口径）。
func (s *Server) cspFrameSources(r *http.Request) []string {
	seen := map[string]bool{"'self'": true}
	out := []string{"'self'"}
	add := func(raw string) {
		o, ok := cspOriginFromRaw(raw)
		if !ok || seen[o] {
			return
		}
		seen[o] = true
		out = append(out, o)
	}
	if c := s.cfg(); c != nil {
		add(c.PanelBaseURL)
	}
	s.cspFrameMu.Lock()
	for o := range s.cspFrameExtra {
		if !seen[o] {
			seen[o] = true
			out = append(out, o)
		}
	}
	s.cspFrameMu.Unlock()
	pageHost := cspRequestHostname(r)
	if pb := panel.ResolveBaseCached("").URL; pb != "" {
		if o, ok := cspRebasedPanelOrigin(pb, pageHost); ok {
			add(o)
		}
	}
	if r != nil && r.URL != nil && !strings.HasPrefix(r.URL.Path, GatewayPrefix) && pageHost != "" {
		add("http://" + net.JoinHostPort(pageHost, "5666"))
		add("https://" + net.JoinHostPort(pageHost, "5667"))
	}
	return out
}

// recordCSPFrameOrigin 记录一次 authorize ?base= 的精确 origin（有界 16 个）。
func (s *Server) recordCSPFrameOrigin(raw string) {
	o, ok := cspOriginFromRaw(raw)
	if !ok {
		return
	}
	s.cspFrameMu.Lock()
	defer s.cspFrameMu.Unlock()
	if s.cspFrameExtra == nil {
		s.cspFrameExtra = map[string]struct{}{}
	}
	if len(s.cspFrameExtra) >= 16 {
		return
	}
	s.cspFrameExtra[o] = struct{}{}
}
