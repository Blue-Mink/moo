package api

import (
	"bytes"
	"encoding/json"
	"errors"
	"mime"
	"net/url"
	"strings"
)

// 0.6.686 后续批次：CSP 上报体解析与字段脱敏。
// 支持两种格式：
//   - 旧式 report-uri：Content-Type application/csp-report，
//     {"csp-report": {"document-uri":…, "effective-directive":…, …}}
//   - Reporting API：Content-Type application/reports+json，
//     [{"type":"csp-violation","body":{"documentURL":…, …}}]

type cspLegacyReport struct {
	DocumentURI        string `json:"document-uri"`
	BlockedURI         string `json:"blocked-uri"`
	EffectiveDirective string `json:"effective-directive"`
	ViolatedDirective  string `json:"violated-directive"`
	SourceFile         string `json:"source-file"`
	LineNumber         int    `json:"line-number"`
	ColumnNumber       int    `json:"column-number"`
	Disposition        string `json:"disposition"`
	ScriptSample       string `json:"script-sample"`
}

type cspLegacyEnvelope struct {
	CSPReport *cspLegacyReport `json:"csp-report"`
}

type cspModernBody struct {
	DocumentURL        string `json:"documentURL"`
	BlockedURL         string `json:"blockedURL"`
	EffectiveDirective string `json:"effectiveDirective"`
	SourceFile         string `json:"sourceFile"`
	LineNumber         int    `json:"lineNumber"`
	ColumnNumber       int    `json:"columnNumber"`
	Disposition        string `json:"disposition"`
	Sample             string `json:"sample"`
}

type cspModernItem struct {
	Type string         `json:"type"`
	Body *cspModernBody `json:"body"`
}

// cspAcceptedReportType 校验上报 Content-Type（空值容忍：按体嗅探）。
func cspAcceptedReportType(raw string) bool {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return true
	}
	mt, _, err := mime.ParseMediaType(raw)
	if err != nil {
		return false
	}
	switch mt {
	case "application/csp-report", "application/reports+json", "application/json":
		return true
	}
	return false
}

// parseCSPReportPayload 解析上报体并归一化脱敏。
func parseCSPReportPayload(raw []byte) ([]cspReportEntry, error) {
	trim := bytes.TrimSpace(raw)
	if len(trim) == 0 {
		return nil, errors.New("空上报")
	}
	var out []cspReportEntry
	if trim[0] == '[' {
		var items []cspModernItem
		if err := json.Unmarshal(trim, &items); err != nil {
			return nil, err
		}
		for _, it := range items {
			if it.Type != "csp-violation" || it.Body == nil {
				continue
			}
			b := it.Body
			out = append(out, normalizeCSPEntry(cspReportEntry{
				Directive:   b.EffectiveDirective,
				BlockedURI:  b.BlockedURL,
				Document:    b.DocumentURL,
				SourceFile:  b.SourceFile,
				Line:        b.LineNumber,
				Column:      b.ColumnNumber,
				Disposition: b.Disposition,
				Sample:      b.Sample,
			}))
		}
		return out, nil
	}
	var env cspLegacyEnvelope
	if err := json.Unmarshal(trim, &env); err != nil {
		return nil, err
	}
	if env.CSPReport == nil {
		return nil, errors.New("缺少 csp-report 字段")
	}
	r := env.CSPReport
	dir := r.EffectiveDirective
	if strings.TrimSpace(dir) == "" {
		dir = r.ViolatedDirective
	}
	out = append(out, normalizeCSPEntry(cspReportEntry{
		Directive:   dir,
		BlockedURI:  r.BlockedURI,
		Document:    r.DocumentURI,
		SourceFile:  r.SourceFile,
		Line:        r.LineNumber,
		Column:      r.ColumnNumber,
		Disposition: r.Disposition,
		Sample:      r.ScriptSample,
	}))
	return out, nil
}

// normalizeCSPEntry 对一条上报做脱敏与截断（任何浏览器来料都不可信）。
func normalizeCSPEntry(e cspReportEntry) cspReportEntry {
	e.Directive = cspSanitizeText(e.Directive, 80)
	e.BlockedURI = cspSanitizeURL(e.BlockedURI, cspReportFieldMax)
	e.Document = cspSanitizeURL(e.Document, cspReportFieldMax)
	e.SourceFile = cspSanitizeURL(e.SourceFile, cspReportFieldMax)
	e.Disposition = cspSanitizeText(e.Disposition, 24)
	e.Sample = cspSanitizeText(e.Sample, 120)
	e.Line = cspClampInt(e.Line)
	e.Column = cspClampInt(e.Column)
	return e
}

func cspClampInt(v int) int {
	if v < 0 {
		return 0
	}
	if v > 10_000_000 {
		return 10_000_000
	}
	return v
}

// cspSanitizeText 去掉控制字符并按 rune 截断（超长补 …）。
func cspSanitizeText(s string, max int) string {
	s = strings.TrimSpace(s)
	if s == "" || max <= 0 {
		return ""
	}
	var b strings.Builder
	n := 0
	truncated := false
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			r = ' '
		}
		if b.Len() == 0 && r == ' ' {
			continue
		}
		if n >= max {
			truncated = true
			break
		}
		b.WriteRune(r)
		n++
	}
	out := strings.TrimSpace(b.String())
	if truncated && out != "" {
		rs := []rune(out)
		if len(rs) > 1 {
			out = string(rs[:len(rs)-1]) + "…"
		}
	}
	return out
}

// cspSanitizeURL 对 URL 类字段：http/https 仅保留 scheme://host+path（丢弃
// userinfo/query/fragment，避免把页面/资源里的 token 带进内存与接口）；
// 其它形态（inline/eval/data:…）按普通文本脱敏截断。
func cspSanitizeURL(raw string, max int) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if u, err := url.Parse(raw); err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != "" {
		u.User = nil
		u.RawQuery = ""
		u.ForceQuery = false
		u.Fragment = ""
		u.RawFragment = ""
		return cspSanitizeText(u.String(), max)
	}
	return cspSanitizeText(raw, max)
}
