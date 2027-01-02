package api

// 0.6.689（用户确认）：关于页「致谢」改读远程清单 thanks.md。
// 仓库根 thanks.md 是远端真源；本目录 thanks_default.md 是内嵌兜底副本
// （远程不可达时返回它，与 changelog 同款兜底；一致性由测试守着）。

import (
	_ "embed"
	"regexp"
	"strings"
)

//go:embed thanks_default.md
var aboutThanksDefaultRaw string

var aboutThanksLinkRe = regexp.MustCompile(`\[([^\]\n]+)\]\(([^)\s]+)\)`)

// cleanAboutThanks 规范化致谢 Markdown：去 BOM、统一换行、裁剪首尾空白，
// 并把非 http(s) 的链接降级为纯文本（前端渲染仍有 rehype-sanitize 兜底）。
func cleanAboutThanks(body string) string {
	body = strings.TrimPrefix(body, "\ufeff")
	body = strings.ReplaceAll(body, "\r\n", "\n")
	body = strings.ReplaceAll(body, "\r", "\n")
	body = strings.TrimSpace(body)
	if body == "" {
		return ""
	}
	body = aboutThanksLinkRe.ReplaceAllStringFunc(body, func(m string) string {
		sub := aboutThanksLinkRe.FindStringSubmatch(m)
		if sub == nil {
			return m
		}
		if isHTTPURL(sub[2]) {
			return m
		}
		return sub[1]
	})
	return body
}

// aboutThanksFallback 内嵌兜底致谢文本（规范化后）。
func aboutThanksFallback() string {
	return cleanAboutThanks(aboutThanksDefaultRaw)
}
