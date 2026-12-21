// Package netguard 限制源数据驱动的出站抓取：只放行公共地址。
//
// 背景（2026-09-27 代码审核）：目录条目里的 readme_url / preview_urls /
// icon_url / download_url 均由源提供（155+ 源，任何发布者可控）。旧实现
// 直接 http.DefaultClient 抓取并把响应透传给浏览器，构成 SSRF——恶意源
// 可让 root 进程探测内网地址（路由器管理页/元数据服务/其它 NAS 服务）
// 并把响应展示给受害者。aria2 下载候选同理，且候选值以 - 开头时还会被
// aria2c 解析为选项（--exec=… → root 命令执行）。
//
// 信任线（2026-12-21 安全加固）：管理员显式配置的来源以「精确 Origin」
// 登记（scheme + host + port，30s TTL 重建）；Public() 是严格公共校验，
// PublicTrusted() 只对完全匹配的可信 Origin 放行私有地址；该放行不继承到
// 重定向目标（CheckRedirect 始终严格）。连接层 DialContext 再解析一次并
// 只连接校验过的 IP（防 DNS rebinding），且显式忽略环境代理变量。
// 源数据里的 URL 仍然一律受限：仅协议 http/https、公共地址或管理员显式
// 登记的精确 Origin（自托管源必需）；其它私网/环回/保留段全部拒绝。
package netguard

import (
	"context"
	"fmt"
	"net"
	"net/url"
	"strings"
	"sync"
	"time"
)

// negTTL 是 DNS 解析失败的负 TTL（0.6.321 F2，issue #3）：抖动窗口内同主机
// 只缓存「解析失败」（超时/无结果），TTL 内直接返回缓存错误（秒拒），不再
// 每候选裸跑 5s。解析成功→内网 IP 的实时判定路径零改动（安全语义不变）；
// 解析成功不缓存（防 IP 变化被旧值挡住）。
var negTTL = 30 * time.Second

type negEntry struct {
	err error
	at  time.Time
}

var (
	negMu    sync.Mutex
	negCache = map[string]negEntry{}
	// dnsLookup 可注入（单测用失败 resolver）；默认系统解析器。
	dnsLookup = func(ctx context.Context, host string) ([]net.IPAddr, error) {
		return net.DefaultResolver.LookupIPAddr(ctx, host)
	}
)

func ipOK(ip net.IP) bool {
	if ip == nil {
		return false
	}
	if ip4 := ip.To4(); ip4 != nil {
		// 私有/环回/链路本地/组播/未指定走标准库，再补 CGNAT、保留段与文档段。
		if ip4[0] == 0 || ip4[0] >= 224 { // 0.0.0.0/8 与 224.0.0.0/4+保留
			return false
		}
		if ip4[0] == 100 && ip4[1] >= 64 && ip4[1] <= 127 { // 100.64.0.0/10 CGNAT
			return false
		}
		if ip4[0] == 192 && ip4[1] == 0 && (ip4[2] == 0 || ip4[2] == 2) { // 192.0.0.0/24 + 192.0.2.0/24
			return false
		}
		if ip4[0] == 198 && (ip4[1] == 18 || ip4[1] == 19) { // 198.18.0.0/15 基准测试
			return false
		}
		if ip4[0] == 198 && ip4[1] == 51 && ip4[2] == 100 { // 198.51.100.0/24
			return false
		}
		if ip4[0] == 203 && ip4[1] == 0 && ip4[2] == 113 { // 203.0.113.0/24
			return false
		}
		return !ip4.IsLoopback() && !ip4.IsPrivate() && !ip4.IsLinkLocalUnicast() &&
			!ip4.IsLinkLocalMulticast() && !ip4.IsMulticast() &&
			!ip4.IsUnspecified() && !ip4.IsInterfaceLocalMulticast()
	}
	if len(ip) == net.IPv6len {
		if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() ||
			ip.IsLinkLocalMulticast() || ip.IsMulticast() ||
			ip.IsUnspecified() || ip.IsInterfaceLocalMulticast() {
			return false
		}
		// ::/96（IPv4-compatible 未指定/兼容地址）
		zero := true
		for i := 0; i < 12; i++ {
			if ip[i] != 0 {
				zero = false
				break
			}
		}
		if zero {
			return false
		}
		if ip[0] == 0x00 && ip[1] == 0x64 && ip[2] == 0xff && ip[3] == 0x9b { // 64:ff9b::/32（NAT64）
			return false
		}
		if ip[0] == 0x01 && ip[1] == 0x00 { // 100::/64 discard
			allZero := true
			for i := 2; i < 8; i++ {
				if ip[i] != 0 {
					allZero = false
					break
				}
			}
			if allZero {
				return false
			}
		}
		if ip[0] == 0x20 && ip[1] == 0x01 && ip[2] == 0x0d && ip[3] == 0xb8 { // 2001:db8::/32
			return false
		}
		if ip[0] == 0x20 && ip[1] == 0x01 && ip[2] == 0x00 && ip[3] == 0x02 { // 2001:2::/48 基准测试
			return false
		}
		if ip[0] == 0xfe && (ip[1]&0xc0) == 0xc0 { // fec0::/10 已废弃 site-local
			return false
		}
		return true
	}
	return false
}

// IsLoopback 主机是否为本地回环（127.0.0.0/8、::1、localhost）。
// 面板通道专用：面板客户端会把面板口令放进 WS 登录帧，目标地址必须
// 限定本机，防止 panel_base_url 被配置成外网地址导致口令外泄。
func IsLoopback(host string) bool {
	host = strings.ToLower(strings.TrimSpace(host))
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// Public 校验 rawURL 是否允许抓取（严格公共地址；不继承任何可信 Origin）：
//   - scheme 必须 http/https（顺带挡住以 - 开头的 aria2 选项注入值）
//   - 主机非空；IP 字面量直接判；域名解析后全部地址须为公共地址
//
// 返回主机名（日志用）。
func Public(rawURL string) (string, error) { return checkRawURL(rawURL, false) }

// PublicTrusted 在 Public 基础上仅放行精确匹配管理员登记 Origin 的 URL
// （scheme+host+port 全等）。用于源数据 URL 指向管理员显式配置的自托管源/
// 自建镜像的情形；重定向目标仍走严格 Public/CheckRedirect。
func PublicTrusted(rawURL string) (string, error) { return checkRawURL(rawURL, true) }

// CheckURL 校验已解析 URL（连接层与逐跳重定向共用）。
func CheckURL(u *url.URL, allowTrusted bool) error {
	if u == nil {
		return fmt.Errorf("URL 为空")
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return fmt.Errorf("禁止的协议 %q（仅 http/https）", u.Scheme)
	}
	if allowTrusted && originTrustedURL(u) {
		return nil
	}
	return checkHost(u.Hostname())
}

func checkRawURL(rawURL string, allowTrusted bool) (string, error) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return "", fmt.Errorf("URL 解析失败: %v", err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return "", fmt.Errorf("禁止的协议 %q（仅 http/https）", u.Scheme)
	}
	host := u.Hostname()
	if host == "" {
		return "", fmt.Errorf("缺少主机")
	}
	if allowTrusted && originTrustedURL(u) {
		return host, nil
	}
	return host, checkHost(host)
}

func checkHost(host string) error {
	if host == "" {
		return fmt.Errorf("缺少主机")
	}
	if ip := net.ParseIP(host); ip != nil {
		if !ipOK(ip) {
			return fmt.Errorf("禁止抓取内网/保留地址 %s", host)
		}
		return nil
	}
	// 负缓存命中=秒拒（不再白等 5s DNS 超时）
	hl := strings.ToLower(host)
	negMu.Lock()
	if e, ok := negCache[hl]; ok {
		if time.Since(e.at) < negTTL {
			negMu.Unlock()
			return e.err
		}
		delete(negCache, hl) // 过期：重新探测
	}
	negMu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	addrs, err := dnsLookup(ctx, host)
	if err != nil || len(addrs) == 0 {
		werr := fmt.Errorf("主机解析失败（拒绝抓取）: %v", err)
		negMu.Lock()
		if len(negCache) > 4096 {
			negCache = map[string]negEntry{} // 兜底防无界增长
		}
		negCache[hl] = negEntry{err: werr, at: time.Now()}
		negMu.Unlock()
		return werr
	}
	for _, a := range addrs {
		if !ipOK(a.IP) {
			return fmt.Errorf("主机 %s 解析到内网/保留地址 %s", host, a.IP)
		}
	}
	return nil
}
