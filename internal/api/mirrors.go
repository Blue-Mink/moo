package api

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"moo/internal/config"
	"moo/internal/netguard"
	"moo/internal/notify"
)

// MirrorStat 镜像健康状态（前端契约）。
type MirrorStat struct {
	Key       string `json:"key"`
	Label     string `json:"label"`
	LatencyMS int64  `json:"latency_ms"`
	// SpeedBPS 吞吐测速（字节/秒；GitHub 文件加速源拉 release 资产、
	// Docker 镜像加速源拉 library/nginx 层；0 = 未测出）。
	// 2026-09-22 实测：延迟相近的镜像吞吐差可达 400 倍（57MB/s ↔ 139KB/s），
	// 故选路以 SpeedBPS 为准、LatencyMS（首字节延迟）仅作参考。
	SpeedBPS int64 `json:"speed_bps,omitempty"`
	// Status 健康状态（0.6.333 F2 扩为三态）：
	//   ok      = 探测通过（参与优选排名）
	//   limited = 429 限流（链路可达但被限流，临时性；不算故障——冻结连败
	//             计数、不计入「全部加速源不可用」判定、不参与优选排名）
	//   fail    = 真实故障（403/5xx/超时/慢/404）
	//   ""      = 未探测
	Status string `json:"status"`
	// Error 原因短语（0.6.321 F6，issue #4「失败原因不可见」缺口闭合）：
	// 429 限流（临时）/ 403 拒绝 / HTTP 5xx / 慢（低于吞吐门槛）/ 连接被拒 /
	// DNS 解析失败 / 探测资产 404。Status=fail 或 limited 时有值；
	// 可选字段，旧前端忽略。
	Error string `json:"error,omitempty"`
	// RetryAfterS / LimitedUntil（2026-11-22 P2-1）：429 响应带 Retry-After 时
	// 把「等多久」「等到什么时候」一并下发——前端只显示「429 限流（临时）」
	// 时用户不知道是等 5 秒还是等 10 分钟。可选字段，旧前端忽略。
	RetryAfterS  int64  `json:"retry_after_s,omitempty"`
	LimitedUntil string `json:"limited_until,omitempty"` // RFC3339
	LastCheck    string `json:"last_check"`
	ConsecFails  int    `json:"consec_fails"`
	// ResumeOK 深测（续传能力）结论（2026-11-04，PR #14 纯收益部分）：
	// true=通过 / false=深测失败 / 未下发=尚未深测。同速优选时优先 true。
	ResumeOK *bool `json:"resume_ok,omitempty"`
}

// MirrorCheckResult 手动全量测速结果（POST /api/mirrors/check）。
type MirrorCheckResult struct {
	Key       string `json:"key"`
	Label     string `json:"label"`
	LatencyMS int64  `json:"latency_ms"`
	SpeedBPS  int64  `json:"speed_bps,omitempty"`
	Status    string `json:"status"` // ok | limited（429 限流）| timeout | error
	Error     string `json:"error,omitempty"`
}

// MirrorSwitch 记录一次自动优选切换（前端「最近一次自动优选」横幅）。
type MirrorSwitch struct {
	From   string `json:"from"`
	To     string `json:"to"`
	Time   string `json:"time"`
	Reason string `json:"reason"`
}

const mirrorCacheTTL = 5 * time.Minute

// mirrorMonitor 镜像健康缓存：GitHub 文件加速 + Docker 镜像加速两组。
type mirrorMonitor struct {
	mu        sync.Mutex
	ghStats   []MirrorStat
	dkStats   []MirrorStat
	lastProbe time.Time
	// 0.6.148：两组各自最近探测时间（间隔独立可配置）
	lastProbeGh time.Time
	lastProbeDk time.Time
	// 自动优选切换跟踪（仅记录最近一次，供前端横幅展示）
	prevActiveGh string
	prevActiveDk string
	lastSwitchGh *MirrorSwitch
	lastSwitchDk *MirrorSwitch
	// 连续失败计数（ok 清零、fail 累加；前端「失败×N」显示）
	ghFails map[string]int
	dkFails map[string]int
	// 0.6.321 F7：「智能选源包含直连」开关（config.MirrorIncludeDirect，默认关）。
	// Server 每探测周期/按需入口前 set；probeGh 据此决定是否追加 direct 候选。
	ghIncludeDirect bool
	// 2026-11-27 盲点 4b：用户触发（面板「立即测速」/?refresh=1）专用闸门。
	// 单独一把锁：只在 ensureFresh() 外层短暂持有，不与探测过程抢 m.mu。
	userMu        sync.Mutex
	userProbeDone chan struct{} // 非 nil = 一轮用户触发探测在进行（single-flight 门闩）
	lastUserProbe time.Time     // 上次用户触发**强制**探测的起始时刻（5s 最小间隔判据）
	// issue #39 纯收益版：空闲档探针开关。仅后台空闲轮次（uiInactive）置 true 用
	// 轻量载荷；活跃/用户触发保持 false（原精度，体验不变）。atomic 免数据竞争。
	idleProbe atomic.Bool
}

// setIdleProbe 切换探针档位（仅 mirrorProbeLoopGh/Dk 空闲轮次临时开，完事复位）。
func (m *mirrorMonitor) setIdleProbe(v bool) { m.idleProbe.Store(v) }

// setGhIncludeDirect 设置「智能选源包含直连」开关（0.6.321 F7）。
func (m *mirrorMonitor) setGhIncludeDirect(v bool) {
	m.mu.Lock()
	m.ghIncludeDirect = v
	m.mu.Unlock()
}

func newMirrorMonitor() *mirrorMonitor {
	return &mirrorMonitor{ghFails: map[string]int{}, dkFails: map[string]int{}}
}

// NewMirrorMonitor 供 main 构造 Server 时注入。
func NewMirrorMonitor() *mirrorMonitor { return newMirrorMonitor() }

// ghProbeAssets 吞吐测速用的固定大文件（pinned release 资产，永不过期）。
// issue #39 纯收益版：活跃探测保持原精度（10s 内读前 2MB，1.5MB 门槛）；
// 仅空闲轮次（uiInactive）用轻量档（512KB Range / 8s）。镜像可能忽略 Range
// 而发整份文件，读完即主动截断。
//
// 0.6.333 F3：首位改为 Moo 自有 release 资产（4.98MB，实测直连与各代理均
// 200）——第三方 pinned 资产（ollama 等）一旦被上游下线/移动，全部镜像会
// 同时「探测资产 404」被误判为故障。旧资产保留在后作为后备（404 时自动
// 顺延试下一个，逻辑未变）。
// 0.6.511 F1：首位由 FPK 换成本 release 的非安装包资产 moo-server-linux-amd64
// （11.1MB）。GitHub 会给每一次测速请求记一次 release asset download——原来拿
// 0.6.325 的 x86 FPK 当探针，实测把它灌到 41 万次（占 moo 应用累计 95%，
// 且 2026-11-06 仍以 125~275 次/分钟增长）。换成非 .fpk 资产后测速语义完全
// 不变（读完上限即断），但不再进入任何应用的下载量统计。
//
// ⚠️ 新增探针资产不得使用 .fpk（internal/api/mirrors_probe_511_test.go 会拦）。
var ghProbeAssets = []string{
	"github.com/Blue-Mink/moo/releases/download/v0.6.325/moo-server-linux-amd64",
	"github.com/ollama/ollama/releases/download/v0.34.2/ollama-linux-amd64.tar.zst",
	"github.com/ollama/ollama/releases/download/v0.12.6/ollama-linux-amd64.tgz",
}

// ghProbeAssetsConversun conversun hub 只代理 conversun 仓库（与 New Store 同结论），
// 用 ollama 资产探测会恒 404 → 误判失败。改用 conversun 自有 release 资产。
// 文件较小（~80KB），读取下限相应放宽（见 ghProbeConversunMinBytes）。
var ghProbeAssetsConversun = []string{
	"github.com/conversun/fnos-apps/releases/download/sub-store/v2.41.0/sub-store_2.41.0_x86.fpk",
	"github.com/conversun/fnos-apps/releases/download/vibenvr/v1.35.8/vibenvr_1.35.8_x86.fpk",
}

const ghProbeConversunMinBytes = 8 * 1024 // 小文件资产：读到 8KB 即可证明代理链路可用

// issue #39 纯收益版：
//   - 活跃（页面打开/用户触发）沿用原精度：10s 内读满 1.5MB（≈150KB/s）、
//     不带 Range，镜像测速排名与下载速度与 0.6.685 一致（不影响体验）。
//   - 仅空闲轮次（uiInactive：>30min 无真实页面）用轻量档：512KB Range +
//     8s 内 ≥256KB 且 ≥96KB/s；没人看时只刷新健康度，流量 ~22MB→~5.5MB/轮。
const (
	ghProbeMaxBytes    = 2 * 1024 * 1024
	ghProbeMinBytes    = 1536 * 1024
	ghProbeReadTimeout = 10 * time.Second
	// 空闲小载荷档（仅 idleProbe=true 生效）
	ghProbeIdleMaxBytes    = 512 * 1024
	ghProbeIdleMinBytes    = 256 * 1024
	ghProbeIdleMinSpeedBPS = 96 * 1024
	ghProbeIdleReadTimeout = 8 * time.Second
	// ghProbeBatchSize 单批并发探测数（0.6.526）：全部源同时拉探针会把出口
	// 带宽打满、排名每轮翻转（详见 probeGh 注释）；批内并发、批间串行。
	ghProbeBatchSize = 8
)

type mirrorProbeRes struct {
	key string
	ms  MirrorStat
}

// shortNetErr 把错误压成面板可展示短语（0.6.321 F6，#4 可感知性）。
func shortNetErr(err error) string {
	if err == nil {
		return ""
	}
	var dnsErr *net.DNSError
	if errors.As(err, &dnsErr) {
		return "DNS 解析失败"
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "超时"
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return "超时"
	}
	if errors.Is(err, syscall.ECONNREFUSED) {
		return "连接被拒"
	}
	s := err.Error()
	if len(s) > 60 {
		s = s[:60] + "…"
	}
	return s
}

// ghProbeURL 把探测资产拼成完整 URL（0.6.333 F1）。
//
// 加速镜像的 URL 是「前缀」形态（如 https://gh-proxy.com/），直接拼
// github.com/owner/repo/... 资产路径即可；而 direct 没有前缀（其 URL 为空），
// 资产本身就是 github.com/... 的裸路径，必须补 https:// 协议头。
//
// 旧实现给 direct 塞了一个 raw.githubusercontent.com 前缀，拼出来是
// https://raw.githubusercontent.com/github.com/ollama/... —— 非法地址，恒 404，
// 导致「直连 GitHub」永远显示失败（0.6.321 F7 引入的回归）。
func ghProbeURL(opt config.MirrorOption, asset string) string {
	// 资产已是绝对 URL（备用资产若写成直链）→ 原样使用
	if strings.HasPrefix(asset, "https://") || strings.HasPrefix(asset, "http://") {
		return asset
	}
	if opt.Key == "direct" {
		return "https://" + asset
	}
	return opt.URL + asset
}

// probeGhOne 探测单个 GitHub 加速源（0.6.333：从 probeGh 内闭包抽出为方法，
// 便于用 httptest 直测 429/404/慢 等分支）。返回该源的 MirrorStat。
// issue #39：负载/时间上限已提为包级常量（见 ghProbeMaxBytes 注释）。
func (m *mirrorMonitor) probeGhOne(ctx context.Context, opt config.MirrorOption) MirrorStat {
	// 0.6.321 F6：失败带原因短语（面板状态列展示；旧前端忽略可选字段）
	fail := func(reason string) MirrorStat {
		return MirrorStat{Key: opt.Key, Label: opt.Label, Status: "fail", Error: reason}
	}
	// 0.6.333 F2：429 限流单列「limited」——链路本身可达，属临时性限流，
	// 既不算故障（冻结连败计数、不触发「全部不可用」告警），也不参与优选。
	limited := func(reason string) MirrorStat {
		return MirrorStat{Key: opt.Key, Label: opt.Label, Status: "limited", Error: reason}
	}
	idle := m != nil && m.idleProbe.Load()
	maxBytes, timeout := int64(ghProbeMaxBytes), ghProbeReadTimeout
	minBytes, minBPS := int64(ghProbeMinBytes), int64(0)
	if idle {
		maxBytes, timeout = ghProbeIdleMaxBytes, ghProbeIdleReadTimeout
		minBytes, minBPS = ghProbeIdleMinBytes, ghProbeIdleMinSpeedBPS
	}
	assets := ghProbeAssets
	if opt.Key == "conversun" {
		// 小文件资产（~80KB）：只要求读满 8KB 证明链路，不用速度下限误杀。
		assets, minBytes, minBPS = ghProbeAssetsConversun, ghProbeConversunMinBytes, 0
	}
	pctx, pcancel := context.WithTimeout(ctx, timeout)
	defer pcancel()
	for _, asset := range assets {
		start := time.Now()
		req, err := http.NewRequestWithContext(pctx, http.MethodGet, ghProbeURL(opt, asset), nil)
		if err != nil {
			return fail(shortNetErr(err))
		}
		if idle {
			// 空闲档才带 Range（活跃保持原请求形态与精度）。
			req.Header.Set("Range", fmt.Sprintf("bytes=0-%d", maxBytes-1))
		}
		resp, err := probeHTTPClient.Do(req)
		if err != nil {
			return fail(shortNetErr(err))
		}
		if resp.StatusCode == http.StatusNotFound {
			resp.Body.Close()
			continue // 资产下线 → 试下一个
		}
		switch resp.StatusCode {
		case http.StatusTooManyRequests:
			// 2026-11-22 P2-1：解析 Retry-After，把等待时长与解除时刻带给前端
			// （没有头时保持原提示，不编造时长）。
			secs := parseRetryAfterHeader(resp.Header.Get("Retry-After"), time.Now())
			resp.Body.Close()
			if secs > 0 {
				st := limited(fmt.Sprintf("429 限流（临时；Retry-After %ds）", secs))
				st.RetryAfterS = secs
				st.LimitedUntil = time.Now().Add(time.Duration(secs) * time.Second).UTC().Format(time.RFC3339)
				return st
			}
			return limited("429 限流（临时）")
		case http.StatusForbidden:
			resp.Body.Close()
			return fail("403 拒绝")
		}
		if resp.StatusCode < 200 || resp.StatusCode >= 400 {
			resp.Body.Close()
			return fail(fmt.Sprintf("HTTP %d", resp.StatusCode))
		}
		ttfb := time.Now()
		var read int64
		buf := make([]byte, 64*1024)
		for read < maxBytes {
			chunk := buf
			if rem := int(maxBytes - read); rem < len(chunk) {
				chunk = buf[:rem]
			}
			n, rerr := resp.Body.Read(chunk)
			if n > 0 {
				read += int64(n)
			}
			if rerr != nil {
				break
			}
		}
		resp.Body.Close() // 主动截断（镜像可能发整份文件）
		elapsed := time.Since(start)
		st := MirrorStat{Key: opt.Key, Label: opt.Label, Status: "fail"}
		bpsNow := int64(0)
		if elapsed > 0 {
			bpsNow = read * int64(time.Second) / int64(elapsed)
		}
		if read >= minBytes && elapsed > 0 && (minBPS == 0 || bpsNow >= minBPS) {
			st.Status = "ok"
			st.LatencyMS = ttfb.Sub(start).Milliseconds() // 首字节延迟
			st.SpeedBPS = bpsNow
		} else {
			// 失败原因带上实测吞吐：面板只看「慢」无从判断是 5KB/s 还是
			// 140KB/s，带速率后用户能自己决定要不要手选它兜底。
			bps := bpsNow
			if bps > 0 {
				st.SpeedBPS = bps // 供无达标源时的兜底排序（见 fallbackSpeedKeys）
			}
			floor := minBPS >> 10
			if floor == 0 {
				floor = (minBytes >> 10) / int64(timeout/time.Second)
				if floor <= 0 {
					floor = 64 // conversun 小文件门槛提示用
				}
			}
			if elapsed >= time.Second {
				st.Error = fmt.Sprintf("慢（%d 秒读 %dKB ≈ %dKB/s < %dKB/s 门槛）",
					int(timeout/time.Second), read>>10, bps>>10, floor)
			} else {
				// 短时间内就断流：报「读到多少就没了」比报瞬时速率有用
				st.Error = fmt.Sprintf("慢（中途断流，仅读 %dKB < %dKB 门槛）", read>>10, minBytes>>10)
			}
		}
		return st
	}
	return fail("探测资产 404（资产下线或未代理）")
}

// maxRetryAfterS 单次限流窗口上限（秒）：防止源返回离谱的 Retry-After
// 让前端/用户以为要等一整天。
const maxRetryAfterS = 3600

// parseRetryAfterHeader 解析 Retry-After（秒数或 HTTP-date，RFC 7231 §7.1.3），
// 返回秒数：非法 / 过去 / 空 → 0；超过 maxRetryAfterS → 截断。
// 与 internal/task 的同名逻辑保持一致（两处行为要相同，但不跨包导出私货）。
func parseRetryAfterHeader(v string, now time.Time) int64 {
	v = strings.TrimSpace(v)
	if v == "" {
		return 0
	}
	if n, err := strconv.ParseInt(v, 10, 64); err == nil {
		switch {
		case n <= 0:
			return 0
		case n > maxRetryAfterS:
			return maxRetryAfterS
		}
		return n
	}
	for _, layout := range []string{http.TimeFormat, time.RFC1123, time.RFC1123Z, time.RFC850, time.ANSIC} {
		t, err := time.Parse(layout, v)
		if err != nil {
			continue
		}
		d := t.Sub(now)
		switch {
		case d <= 0:
			return 0
		case d > time.Duration(maxRetryAfterS)*time.Second:
			return maxRetryAfterS
		default:
			return int64(d / time.Second)
		}
	}
	return 0
}

// bumpGhFail 单源连败计数（0.6.333 F2 三态语义，调用方须持有 m.mu）：
// ok → 清零；limited（429 临时限流）→ 冻结（不清零也不累加）；其余 → 累加。
func (m *mirrorMonitor) bumpGhFail(st *MirrorStat) {
	switch st.Status {
	case "ok":
		m.ghFails[st.Key] = 0
	case "limited":
		// 冻结：保持原计数不变
	default:
		m.ghFails[st.Key]++
	}
	st.ConsecFails = m.ghFails[st.Key]
}

// probeGh GitHub 加速组测速（0.6.148 从 ensureFresh 拆出）：并发探测全部 gh
// 镜像（活跃档读前 2MB、空闲档 512KB 测吞吐），更新 ghStats/ghFails/lastProbeGh。
// 后台间隔由 mirrorProbeLoopGh 按配置（gh_probe_hours/minutes）驱动。
func (m *mirrorMonitor) probeGh() {
	// 0.6.321 F7：「智能选源包含直连」开启（默认关=零行为变化）时追加合成
	// 候选 direct——探同一 pinned 资产，bestKey 可返回 direct
	// = 直连参与排名而非仅兜底（#4 建议 #1 承接；知情开启，大陆无代理场景
	// 直连常态慢，开关默认关）。
	// 0.6.333 F1：URL 留空——地址由 ghProbeURL 按 key=direct 拼 https://+资产。
	m.mu.Lock()
	includeDirect := m.ghIncludeDirect
	m.mu.Unlock()

	opts := make([]config.MirrorOption, 0, 24)
	for _, opt := range config.GitHubMirrorOptions() {
		if opt.URL == "" {
			continue // auto/direct/custom 不可探测
		}
		opts = append(opts, opt)
	}
	if includeDirect {
		opts = append(opts, config.MirrorOption{Key: "direct", Label: "直连 GitHub"})
	}

	// 0.6.526（用户实报「自动选最快有时候没选到最快」）：分批探测。
	// 原实现把全部源（实测 19 个）同时发起、各读前 2MB——出口带宽被瞬时
	// 打满，测出来的是「谁抢到带宽」而不是「谁真的快」：同一源相邻两轮
	// 7.28MB/s ↔ 1.0MB/s、直连 7.4MB/s ↔ 超时，排名每轮翻转，优选自然
	// 常常选不到真最快的。改批内并发、批间串行（总流量不变；总耗时最多
	// 批数×12s，后台循环每 5 分钟一轮，可接受）。
	ghMap := map[string]MirrorStat{}
	for i := 0; i < len(opts); i += ghProbeBatchSize {
		end := i + ghProbeBatchSize
		if end > len(opts) {
			end = len(opts)
		}
		batch := opts[i:end]
		bctx, bcancel := context.WithTimeout(context.Background(), ghProbeReadTimeout+2*time.Second)
		ch := make(chan mirrorProbeRes, len(batch))
		var wg sync.WaitGroup
		for _, opt := range batch {
			wg.Add(1)
			go func(o config.MirrorOption) {
				defer wg.Done()
				ch <- mirrorProbeRes{o.Key, m.probeGhOne(bctx, o)}
			}(opt)
		}
		wg.Wait()
		bcancel()
		close(ch)
		for r := range ch {
			ghMap[r.key] = r.ms
		}
	}

	// 按声明顺序收集（保持前端列表顺序）
	ghOut := make([]MirrorStat, 0, len(ghMap))
	for _, opt := range config.GitHubMirrorOptions() {
		if st, ok := ghMap[opt.Key]; ok {
			ghOut = append(ghOut, st)
		}
	}

	now := time.Now()
	m.mu.Lock()
	for i := range ghOut {
		// 0.6.333 F2：三态连败计数见 bumpGhFail（ok 清零 / limited 冻结 / fail 累加）
		m.bumpGhFail(&ghOut[i])
		// 2026-11-04：深测结论回填（有则下发，无则不下发该字段）
		if r, ok := ResumeResultOf(ghOut[i].Key); ok {
			v := r.OK
			ghOut[i].ResumeOK = &v
		}
	}
	m.ghStats = ghOut
	m.lastProbeGh = now
	m.lastProbe = now
	m.mu.Unlock()
}

// ghStatsSnapshot ghStats 的并发安全快照（深测选对象用）。
func (m *mirrorMonitor) ghStatsSnapshot() []MirrorStat {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]MirrorStat, 0, len(m.ghStats))
	out = append(out, m.ghStats...)
	return out
}

// probeDk Docker 镜像组探测（0.6.148 从 ensureFresh 拆出）：registry 可达性
// + 吞吐测速（拉 library/nginx 首层：活跃档 1MB、空闲档 256KB），更新 dkStats/dkFails/lastProbeDk。
// 后台间隔由 mirrorProbeLoopDk 按配置（dk_probe_hours/minutes）驱动。
func (m *mirrorMonitor) probeDk() {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	dk := make(chan mirrorProbeRes, 32)

	dkProbe := func(ch chan mirrorProbeRes, opt config.MirrorOption) {
		base, client := opt.URL, probeHTTPClient
		if opt.Key == "kspeeder" {
			base = "https://" + config.KSpeederLocalAddr + "/"
			client = dkLocalClient
		}
		start := time.Now()
		resp, err := dkGet(ctx, base+"v2/", nil, client)
		lat := time.Since(start).Milliseconds()
		st := MirrorStat{Key: opt.Key, Label: opt.Label, Status: "fail"}
		if err != nil {
			st.Error = shortNetErr(err) // 0.6.321 F6
			ch <- mirrorProbeRes{opt.Key, st}
			return
		}
		ok := resp.StatusCode == http.StatusOK || resp.StatusCode == http.StatusUnauthorized
		_ = resp.Body.Close()
		if ok {
			st.Status = "ok"
			st.LatencyMS = lat
			// 测速失败（403 / 不代理 Docker Hub / 太慢）只影响速度列，不改可达判定
			st.SpeedBPS = dkSpeedProbeMode(ctx, base, client, m != nil && m.idleProbe.Load())
		}
		ch <- mirrorProbeRes{opt.Key, st}
	}

	var wg sync.WaitGroup
	for _, opt := range config.DockerMirrorOptions() {
		if opt.URL == "" && opt.Key != "kspeeder" {
			continue // kspeeder 无 URL（本地回环探测），其余空 URL（auto/direct/custom）不可探测
		}
		wg.Add(1)
		go func(o config.MirrorOption) {
			defer wg.Done()
			dkProbe(dk, o)
		}(opt)
	}
	wg.Wait()
	close(dk)

	// 按声明顺序收集（保持前端列表顺序）
	dkMap := map[string]MirrorStat{}
	for r := range dk {
		dkMap[r.key] = r.ms
	}
	dkOut := make([]MirrorStat, 0, len(dkMap))
	for _, opt := range config.DockerMirrorOptions() {
		if st, ok := dkMap[opt.Key]; ok {
			dkOut = append(dkOut, st)
		}
	}

	now := time.Now()
	m.mu.Lock()
	for i := range dkOut {
		st := &dkOut[i]
		if st.Status == "ok" {
			m.dkFails[st.Key] = 0
		} else {
			m.dkFails[st.Key]++
		}
		st.ConsecFails = m.dkFails[st.Key]
	}
	m.dkStats = dkOut
	m.lastProbeDk = now
	m.lastProbe = now
	m.mu.Unlock()
}

// ensureFresh 按需入口（设置面板「立即测速」/ ?refresh=1）：过期（或 force）
// 的组各探一次。0.6.148 起后台循环保留给 probeGh/probeDk 独立间隔驱动
// （mirrorProbeLoopGh/Dk，间隔可配置），此处只防按需调用时的重复全量探测。
func (m *mirrorMonitor) ensureFresh(force bool) {
	// 按需/用户触发一律用原精度档（idleProbe=false），避免并发撞上后台空闲轮次时
	// 拿到降精度结果。
	m.setIdleProbe(false)
	m.mu.Lock()
	ghFresh := time.Since(m.lastProbeGh) < mirrorCacheTTL
	dkFresh := time.Since(m.lastProbeDk) < mirrorCacheTTL
	m.mu.Unlock()
	if force || !ghFresh {
		m.probeGh()
	}
	if force || !dkFresh {
		m.probeDk()
	}
}

// mirrorUserProbeMinGap 用户触发强制探测的服务端最小间隔（2026-11-27 盲点 4b）。
// 前端按钮有连点保护，但浏览器多标签 / 页面刷新 / curl 仍可能连发强制探测；
// 一轮探测本身就要数秒，5s 内的重复强制探测对结果毫无增益，只会把出口带宽
// 打满（issue #39 起空闲轮次探针缩到 512KB；活跃/用户触发保持原精度）。
const mirrorUserProbeMinGap = 5 * time.Second

// ensureFreshUser 用户触发入口（面板「立即测速」/?refresh=1 专用）：在
// ensureFresh 之上叠加两道闸门，**不改 ensureFresh 自身语义**（后台循环与
// 三个内部调用方行为完全不变）。
//
//  1. single-flight：同一时刻只允许一轮用户触发探测。并发 N 个请求只有第一个
//     真正探测，其余阻塞等待该轮结束（<-done）后立即返回，不叠加探测。
//  2. 最小间隔：距上次用户触发**强制**探测不足 mirrorUserProbeMinGap 的再次
//     强制请求直接返回，不触发新探测。
//
// 返回 throttled = 本次请求没有被单独执行探测（复用了进行中/刚完成的一轮）。
// 调用方把它作为 additive 字段 throttled 下发给前端（旧前端忽略即可）。
func (m *mirrorMonitor) ensureFreshUser(force bool) (throttled bool) {
	m.userMu.Lock()
	if done := m.userProbeDone; done != nil {
		m.userMu.Unlock()
		<-done // 复用进行中的这一轮，不叠加探测
		return true
	}
	if force && !m.lastUserProbe.IsZero() && time.Since(m.lastUserProbe) < mirrorUserProbeMinGap {
		m.userMu.Unlock()
		return true
	}
	done := make(chan struct{})
	m.userProbeDone = done
	if force {
		m.lastUserProbe = time.Now()
	}
	m.userMu.Unlock()

	defer func() {
		m.userMu.Lock()
		m.userProbeDone = nil
		m.userMu.Unlock()
		close(done) // 唤醒等待者（必须在放锁之后 close，避免等待者抢锁空转）
	}()
	m.ensureFresh(force)
	return false
}

// Docker 镜像探测流量常量（issue #39 纯收益版）。gh 探针常量见 ghProbeMaxBytes 块。
// 活跃档保持原值（manifest 4MB + blob 1MB，精度不变）；空闲档才用
// 256KB 小载荷（Range 优先）+ 6s 预算。
const (
	dkSpeedJSONMax  = 4 << 20
	dkSpeedMaxBytes = 1 << 20
	dkSpeedMinBytes = 256 << 10
	dkSpeedTime     = 10 * time.Second
	// 空闲小载荷档（仅 idleProbe=true 生效）
	dkSpeedIdleJSONMax  = 256 << 10
	dkSpeedIdleMaxBytes = 256 << 10
	dkSpeedIdleMinBytes = 64 << 10
	dkSpeedIdleTime     = 6 * time.Second
)

// dkWWWAuthRe WWW-Authenticate Bearer 参数解析（预编译）。
var (
	dkRealmRe = regexp.MustCompile(`realm="([^"]+)"`)
	dkSvcRe   = regexp.MustCompile(`service="([^"]+)"`)
	dkScopeRe = regexp.MustCompile(`scope="([^"]+)"`)
)

// dkLocalClient 本地 KSpeeder 引擎探测专用：自签名证书跳过校验。
// 目标是 127.0.0.1 回环（仅本机进程可达，无外部 MITM 面），与 docker daemon
// 对 127.0.0.1:port insecure-registry 的处理等效（同 New Store 做法）。
// probeHTTPClient 镜像/Docker 探测专用安全 client（连接层 + 重定向严格校验；
// 显式忽略环境代理；管理员登记的自建镜像 origin 仍可直连）。禁止回退 DefaultClient。
var probeHTTPClient = netguard.NewClient(0)

var dkLocalClient = &http.Client{
	Transport: &http.Transport{
		TLSClientConfig: &tls.Config{InsecureSkipVerify: true},
		MaxIdleConns:    4,
		IdleConnTimeout: 30 * time.Second,
	},
}

// dkGet 带 Docker 客户端 User-Agent 的 GET（多镜像站对 python/curl 默认 UA 返回 403，
// 2026-09-24 测试机实测需 docker 风格 UA 才能过鉴权链路）。
func dkGet(ctx context.Context, rawURL string, extra map[string]string, client *http.Client) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Docker/24.0.7 go/go1.21.3 git/79b8d9b os/linux arch/amd64")
	for k, v := range extra {
		req.Header.Set(k, v)
	}
	if client == nil {
		client = probeHTTPClient
	}
	return client.Do(req)
}

// dkSpeedProbe 测 registry 镜像的拉层吞吐（字节/秒）：
// manifest（401 时走 WWW-Authenticate 匿名 token 流程）→ 首个 layer digest →
// blobs 读前 1MB 计时（空闲档 256KB）。任一步失败返回 0（前端显示「—」，不影响可达性判定）。
// 镜像不代理 Docker Hub（如纯 ghcr 源）或限速过慢同样得 0。
//
// issue #39 纯收益版：活跃档保持原精度（manifest 4MB + blob 1MB + 10s）；
// 空闲轮次才用 JSON/blob 256KB（Range 优先）+ 6s 小载荷档，挂机一轮 8 源
// 流量从 ~10–30MB 降到 ~2MB 量级。
func dkSpeedProbe(ctx context.Context, base string, client *http.Client) int64 {
	return dkSpeedProbeMode(ctx, base, client, false)
}

// dkSpeedProbeMode idle=false（活跃/用户触发）用原精度常量；idle=true 用 256KB
// 小载荷档（仅后台空闲轮次）。逻辑完全一致。
func dkSpeedProbeMode(ctx context.Context, base string, client *http.Client, idle bool) int64 {
	maxBytes, minBytes, maxJSON, speedTime := int64(dkSpeedMaxBytes), int64(dkSpeedMinBytes), int64(dkSpeedJSONMax), dkSpeedTime
	if idle {
		maxBytes, minBytes, maxJSON, speedTime = dkSpeedIdleMaxBytes, dkSpeedIdleMinBytes, dkSpeedIdleJSONMax, dkSpeedIdleTime
	}
	accept := "application/vnd.docker.distribution.manifest.v2+json, " +
		"application/vnd.oci.image.manifest.v1+json, " +
		"application/vnd.docker.distribution.manifest.list.v2+json, " +
		"application/vnd.oci.image.index.v1+json"

	sctx, cancel := context.WithTimeout(ctx, speedTime)
	defer cancel()

	h := map[string]string{"Accept": accept}
	resp, err := dkGet(sctx, base+"v2/library/nginx/manifests/latest", h, client)
	if err != nil {
		return 0
	}
	if resp.StatusCode == http.StatusUnauthorized {
		wa := resp.Header.Get("WWW-Authenticate")
		_ = resp.Body.Close()
		realmM := dkRealmRe.FindStringSubmatch(wa)
		if realmM == nil {
			return 0
		}
		var svc string
		if m := dkSvcRe.FindStringSubmatch(wa); m != nil {
			svc = m[1]
		}
		scope := "repository:library/nginx:pull"
		if m := dkScopeRe.FindStringSubmatch(wa); m != nil {
			scope = m[1]
		}
		tokURL := realmM[1] + "?" + url.Values{
			"service": {svc},
			"scope":   {scope},
		}.Encode()
		tr, terr := dkGet(sctx, tokURL, nil, client)
		if terr != nil {
			return 0
		}
		var tok struct {
			Token       string `json:"token"`
			AccessToken string `json:"access_token"`
		}
		tb, rerr := io.ReadAll(io.LimitReader(tr.Body, maxJSON))
		_ = tr.Body.Close()
		if rerr != nil || json.Unmarshal(tb, &tok) != nil {
			return 0
		}
		if tok.Token == "" {
			tok.Token = tok.AccessToken
		}
		if tok.Token == "" {
			return 0
		}
		h["Authorization"] = "Bearer " + tok.Token
		resp, err = dkGet(sctx, base+"v2/library/nginx/manifests/latest", h, client)
		if err != nil {
			return 0
		}
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		_ = resp.Body.Close()
		return 0
	}
	body, rerr := io.ReadAll(io.LimitReader(resp.Body, maxJSON))
	_ = resp.Body.Close()
	if rerr != nil {
		return 0
	}

	digest, ok := dkLayerDigest(sctx, base, h, body, client)
	if !ok {
		return 0
	}

	t0 := time.Now()
	bh := map[string]string{}
	for k, v := range h {
		bh[k] = v
	}
	if idle {
		bh["Range"] = fmt.Sprintf("bytes=0-%d", maxBytes-1)
	}
	bresp, err := dkGet(sctx, base+"v2/library/nginx/blobs/"+digest, bh, client)
	if err != nil {
		return 0
	}
	var read int64
	buf := make([]byte, 64*1024)
	for read < maxBytes {
		chunk := buf
		if rem := int(maxBytes - read); rem < len(chunk) {
			chunk = buf[:rem]
		}
		n, rerr := bresp.Body.Read(chunk)
		if n > 0 {
			read += int64(n)
		}
		if rerr != nil {
			break
		}
	}
	_ = bresp.Body.Close()
	if read < minBytes {
		return 0
	}
	return read * int64(time.Second) / int64(time.Since(t0))
}

// dkManifest manifest 或 index（二选一有 layers / manifests）。
type dkManifest struct {
	Layers []struct {
		Digest string `json:"digest"`
	} `json:"layers"`
	Manifests []struct {
		Digest string `json:"digest"`
	} `json:"manifests"`
}

// dkLayerDigest 从 manifest 体取首个 layer digest；index 时再取一个平台 manifest。
func dkLayerDigest(ctx context.Context, base string, h map[string]string, body []byte, client *http.Client) (string, bool) {
	var m dkManifest
	if json.Unmarshal(body, &m) != nil {
		return "", false
	}
	if len(m.Layers) > 0 {
		return m.Layers[0].Digest, true
	}
	if len(m.Manifests) == 0 {
		return "", false
	}
	r2, err := dkGet(ctx, base+"v2/library/nginx/manifests/"+m.Manifests[0].Digest, h, client)
	if err != nil {
		return "", false
	}
	b2, rerr := io.ReadAll(io.LimitReader(r2.Body, dkSpeedJSONMax))
	_ = r2.Body.Close()
	if rerr != nil {
		return "", false
	}
	var m2 dkManifest
	if json.Unmarshal(b2, &m2) != nil || len(m2.Layers) == 0 {
		return "", false
	}
	return m2.Layers[0].Digest, true
}

// trackSwitch 生效镜像变化时记录一次优选切换（仅最近一次；初始值不记）。
func (m *mirrorMonitor) trackSwitch(group, active, reason string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	prev, sw := &m.prevActiveGh, &m.lastSwitchGh
	if group == "dk" {
		prev, sw = &m.prevActiveDk, &m.lastSwitchDk
	}
	if *prev != "" && *prev != active {
		*sw = &MirrorSwitch{From: *prev, To: active, Time: time.Now().Format(time.RFC3339), Reason: reason}
	}
	*prev = active
}

// peekActive 读当前记录的生效镜像（0.6.133 通知挂点：trackSwitch 前后比对）。
func (m *mirrorMonitor) peekActive(group string) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	if group == "dk" {
		return m.prevActiveDk
	}
	return m.prevActiveGh
}

var mirrorSwitchNotified = struct {
	sync.Mutex
	at map[string]time.Time
}{at: map[string]time.Time{}}

// mirrorSwitchNotifyOK 切换通知 30 分钟冷却（防 A→B→A 抖动刷屏）。
func (s *Server) mirrorSwitchNotifyOK(group string) bool {
	mirrorSwitchNotified.Lock()
	defer mirrorSwitchNotified.Unlock()
	if t, ok := mirrorSwitchNotified.at[group]; ok && time.Since(t) < 30*time.Minute {
		return false
	}
	mirrorSwitchNotified.at[group] = time.Now()
	return true
}

// mirrorLabel 镜像 key → 渠道通知用的可读标签（0.6.210）：
// direct=直连、custom=自定义源，其余查内置选项表（GH-Proxy HK 等），
// 查不到回退原始 key。
func mirrorLabel(group, key string) string {
	switch key {
	case "direct":
		return "直连"
	case "custom":
		return "自定义源"
	}
	opts := config.GitHubMirrorOptions()
	if group == "dk" {
		opts = config.DockerMirrorOptions()
	}
	for _, o := range opts {
		if o.Key == key {
			return o.Label
		}
	}
	return key
}

func (m *mirrorMonitor) lastSwitchOf(group string) *MirrorSwitch {
	m.mu.Lock()
	defer m.mu.Unlock()
	if group == "gh" {
		return m.lastSwitchGh
	}
	return m.lastSwitchDk
}

// StartMirrorProbeLoop 后台加速源测速循环：启动 10s 后先全量探一次
// （首批 FPK 下载 / 列表图标竞速就有新鲜测速数据），之后 GitHub / Docker
// 两组各自按配置间隔独立探测（0.6.148：设置页双齿轮可调，默认 5 分钟；
// 此前固定 mirrorCacheTTL 5 分钟，不再依赖用户打开设置面板）。
func (s *Server) StartMirrorProbeLoop(ctx context.Context) {
	select {
	case <-ctx.Done():
		return
	case <-time.After(10 * time.Second):
	}
	s.applyMirrorProbeFlags()
	// 首批：两组各全量探一次。2026-11-26：改为分组建模单探（原 ensureFresh(true)
	// 一次探两组），每组落一行摘要日志（P1-1），探测语义不变。
	tGh := time.Now()
	s.Mirrors.probeGh()
	ghActive, _ := s.evaluateMirror(orAuto(cfgMirror(s)), "gh", s.Mirrors.gh())
	s.logMirrorRound("gh", tGh, s.Mirrors.gh(), ghActive)
	tDk := time.Now()
	s.Mirrors.probeDk()
	dkActive, _ := s.evaluateMirror(orAuto(cfgDockerMirror(s)), "dk", s.Mirrors.dk())
	s.logMirrorRound("dk", tDk, s.Mirrors.dk(), dkActive)
	// 0.6.187：首轮也评估一次——建立 prevActive 基线（首调不推），
	// 之后后台循环每齿轮周期自动评估，UI 不开也推。
	go s.mirrorProbeLoopGh(ctx)
	go s.mirrorProbeLoopDk(ctx)
}

// mirrorProbeLoopGh GitHub 加速组后台测速循环（0.6.148：间隔可配置，
// 每周期现读配置——改设置后下一周期即生效，无需重启）。
func (s *Server) mirrorProbeLoopGh(ctx context.Context) {
	for {
		mins := config.DefaultProbeIntervalMinutes
		if s.cfg() != nil {
			mins = s.cfg().GhProbeIntervalMinutes()
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Duration(mins) * time.Minute):
		}
		// 0.6.312 B3/F6（活性门控）：不活跃（>30min 无 UI）时探针 5→15min——
		// tick 按配置间隔不变，仅跳过「距上次探测不足 15min」的不活跃 tick。
		if s.uiInactive() && time.Since(s.probeGhLast()) < mirrorProbeIdleGap {
			continue
		}
		s.applyMirrorProbeFlags()
		tProbe := time.Now()
		// issue #39 纯收益版：仅空闲（无真实页面）轮次用小载荷档；活跃保持原精度。
		s.Mirrors.setIdleProbe(s.uiInactive())
		s.Mirrors.probeGh()
		s.Mirrors.setIdleProbe(false)
		s.lastProbeGh.Store(time.Now().Unix())
		// 0.6.187：每齿轮周期评估优选切换（生效源变化 → 通知，30min 冷却防抖）
		active, _ := s.evaluateMirror(orAuto(cfgMirror(s)), "gh", s.Mirrors.gh())
		// 2026-11-26 P1-1：每轮恰一行摘要（不逐源刷屏）
		s.logMirrorRound("gh", tProbe, s.Mirrors.gh(), active)
		s.mirrorsAllFailedCheck() // D3：全部镜像+直连失败 = 网络层异常（30min 冷却）
		// 2026-11-04：续传深测——对吞吐 Top3 低频执行（每源 24h 一次），
		// 独立 goroutine，不阻塞本轮测速与优选。
		s.startResumeProbeRound(s.Mirrors.ghStatsSnapshot())
	}
}

// mirrorProbeLoopDk Docker 镜像组后台探测循环（同上，独立间隔）。
func (s *Server) mirrorProbeLoopDk(ctx context.Context) {
	for {
		mins := config.DefaultProbeIntervalMinutes
		if s.cfg() != nil {
			mins = s.cfg().DkProbeIntervalMinutes()
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Duration(mins) * time.Minute):
		}
		// 0.6.312 B3/F6（活性门控）：同 gh 组，dk 组独立计时
		if s.uiInactive() && time.Since(s.probeDkLast()) < mirrorProbeIdleGap {
			continue
		}
		tProbe := time.Now()
		s.Mirrors.setIdleProbe(s.uiInactive())
		s.Mirrors.probeDk()
		s.Mirrors.setIdleProbe(false)
		s.lastProbeDk.Store(time.Now().Unix())
		// 0.6.187：每齿轮周期评估优选切换（同 gh，独立组）
		active, _ := s.evaluateMirror(orAuto(cfgDockerMirror(s)), "dk", s.Mirrors.dk())
		// 2026-11-26 P1-1：每轮恰一行摘要
		s.logMirrorRound("dk", tProbe, s.Mirrors.dk(), active)
		// 0.6.188：dk 组全挂/恢复监测（与 gh 组对偶）
		s.mirrorsAllFailedCheckOf("dk")
	}
}

// cfgMirror/cfgDockerMirror 读当前选中的加速源（nil 配置安全）。
func cfgMirror(s *Server) string {
	if s.cfg() == nil {
		return ""
	}
	return s.cfg().Mirror
}

func cfgDockerMirror(s *Server) string {
	if s.cfg() == nil {
		return ""
	}
	return s.cfg().DockerMirror
}

// applyMirrorProbeFlags 应用本周期探测开关（0.6.321 F7；Cfg 为 nil 时 no-op）。
func (s *Server) applyMirrorProbeFlags() {
	if s.cfg() != nil {
		s.Mirrors.setGhIncludeDirect(s.cfg().MirrorIncludeDirect)
	}
}

func (m *mirrorMonitor) gh() []MirrorStat {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.ghStats
}

func (m *mirrorMonitor) dk() []MirrorStat {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.dkStats
}

func (m *mirrorMonitor) lastProbeTime() time.Time {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.lastProbe
}

// lastProbeOf 指定组（"gh"/"dk"）的最近探测时间（0.6.148 两组独立）。
func (m *mirrorMonitor) lastProbeOf(group string) time.Time {
	m.mu.Lock()
	defer m.mu.Unlock()
	if group == "dk" {
		return m.lastProbeDk
	}
	return m.lastProbeGh
}

// statusOf 返回指定 key 的健康状态（"" = 无数据）。
func statusOf(stats []MirrorStat, key string) string {
	for _, s := range stats {
		if s.Key == key {
			return s.Status
		}
	}
	return ""
}

// GHMirrorHealth 供 config.SetGHMirrorHealth 注入：返回某个加速源的健康态
// （"ok"/"limited"/"fail"/""）。2026-11-21（FnDepot#24）用于 ghVariants 健康序。
func (s *Server) GHMirrorHealth(key string) string {
	if s == nil || s.Mirrors == nil {
		return ""
	}
	return statusOf(s.Mirrors.gh(), key)
}

// bestKey 返回健康数据里吞吐最高的 ok 镜像 key（无速度数据时退回首字节延迟最低）。
func bestKey(stats []MirrorStat) string {
	keys := topSpeedKeys(stats)
	if len(keys) > 0 {
		return keys[0]
	}
	return ""
}

// topSpeedKeys 按吞吐降序返回全部 ok 镜像 key（无速度数据时按首字节延迟升序兜底）。
// 0.6.333 F2：只收 ok——limited（限流）与 fail 均不参与优选排名（限流源没有
// 吞吐数据，纳入排名会把它顶到「最快」位置，与实际可用性相反）。
func topSpeedKeys(stats []MirrorStat) []string {
	type e struct {
		key   string
		speed int64
		lat   int64
	}
	var ok []e
	for _, s := range stats {
		if s.Status != "ok" {
			continue
		}
		ok = append(ok, e{s.Key, s.SpeedBPS, s.LatencyMS})
	}
	// 速度降序；同速时深测通过（支持 Range 续传）优先；再同则延迟升序。
	// 2026-11-04：把 #14 的 orderByResume 直接并进主排序——原 PR 里它只在
	// 测试中被调用，生产优选完全没用到，深测就只剩「徽标」没有决策价值。
	sort.SliceStable(ok, func(i, j int) bool {
		if ok[i].speed != ok[j].speed {
			return ok[i].speed > ok[j].speed
		}
		if ri, rj := resumeOKOf(ok[i].key), resumeOKOf(ok[j].key); ri != rj {
			return ri
		}
		return ok[i].lat < ok[j].lat
	})
	keys := make([]string, 0, len(ok))
	for _, x := range ok {
		keys = append(keys, x.key)
	}
	return keys
}

// fallbackSpeedKeys 兜底序：没有任何源达到吞吐门槛时，用「有实测吞吐但未
// 达标」的源按吞吐降序顶上。没有它，门槛提高会带来一个更糟的后果——面板上
// 全是红点、下载候选为空、连直连也不通时任务直接失败；而实际上那些慢源
// 仍然能下完，只是久。慢 ≠ 不可用，达标与否只影响「优先」，不该影响「能否」。
func fallbackSpeedKeys(stats []MirrorStat) []string {
	type e struct {
		key   string
		speed int64
	}
	var cand []e
	for _, s := range stats {
		if s.Status == "ok" || s.SpeedBPS <= 0 {
			continue // ok 已在上层处理；无吞吐数据（429/403/超时）不兜底
		}
		cand = append(cand, e{s.Key, s.SpeedBPS})
	}
	sort.SliceStable(cand, func(i, j int) bool { return cand[i].speed > cand[j].speed })
	keys := make([]string, 0, len(cand))
	for _, x := range cand {
		keys = append(keys, x.key)
	}
	return keys
}

// evaluateMirror 计算本组生效镜像（手选优先规则）并做优选切换跟踪/通知。
// 生效规则（2026-09-24 用户定案「手选优先」）：
//   - auto/空     = 智能优选（吞吐/健康最快）
//   - 手动指定源  = 未失效时优先用它；最近测速 fail 时自动切到智能优选，
//     并记录可见的切换原因（手测恢复后自动回到手选源首位）
//   - direct/custom = 按所选生效
//
// 0.6.187：从 healthOf 抽出——切换判定 + 通知（0.6.133）+ trackSwitch 由
// 后台探测循环（mirrorProbeLoopGh/Dk，按时/分齿轮间隔）与 healthOf 视图
// 共同调用：UI 不开也按齿轮周期自动推（用户定案：齿轮选多久就多久推一次）。
// 30min 冷却 + prevActive 去重保证多调用点幂等（重复调用不重复推）。
func (s *Server) evaluateMirror(selected, group string, stats []MirrorStat) (active, reason string) {
	autoReason := "Docker 源按健康度自动优选"
	if group == "gh" {
		autoReason = "按吞吐测速自动优选"
	}
	active, reason = "", autoReason
	switch {
	case selected == "" || selected == "auto":
		active = bestKey(stats)
		if active == "" {
			active = "direct"
		}
	case selected == "direct" || selected == "custom":
		active = selected
	default:
		// 0.6.333 F2：只有真实故障（fail）才判手选源失效并自动切换；
		// limited（429 临时限流）视为可用 → 保持手选，不弹「已失效，自动切换」。
		if statusOf(stats, selected) == "fail" {
			active = bestKey(stats)
			if active == "" {
				active = selected
			}
			reason = "手选源已失效，自动切换智能优选"
		} else {
			active = selected
		}
	}
	// 加速源自动切换优选通知：生效源真实变化才推（30min 冷却防抖动）。
	// 0.6.210 排版统一：key 换可读标签（gh-proxy-hk → GH-Proxy HK），
	// 此前渠道里直接显示原始 key 不好读。
	if before := s.Mirrors.peekActive(group); before != "" && before != active {
		if s.mirrorSwitchNotifyOK(group) && s.IsNotifyEventOn("mirror_switched") {
			grp := "GitHub"
			if group == "dk" {
				grp = "Docker"
			}
			label := mirrorLabel(group, before)
			labelNew := mirrorLabel(group, active)
			// 0.6.212 排版统一（对齐其余通知的美观排版）：简洁/友好/完整
			// 变体 + 卡片两列行（加速组/原生效源/新生效源/切换原因）+
			// markdown_v2 表格。
			reasonText := reason
			if reasonText == "" {
				reasonText = "自动优选"
			}
			body := fmt.Sprintf("%s 加速源：%s → %s\n原因：%s", grp, label, labelNew, reasonText)
			var tb strings.Builder
			fmt.Fprintf(&tb, "| 项目 | 值 |\n| :-- | :-- |\n")
			fmt.Fprintf(&tb, "| 加速组 | %s |\n", grp)
			fmt.Fprintf(&tb, "| 原生效源 | %s |\n", mdCell(label))
			fmt.Fprintf(&tb, "| 新生效源 | %s |\n", mdCell(labelNew))
			fmt.Fprintf(&tb, "| 切换原因 | %s |\n", mdCell(reasonText))
			rowsFull := []notify.CardRow{
				{Key: "加速组", Value: grp},
				{Key: "原生效源", Value: label},
				{Key: "新生效源", Value: labelNew},
				{Key: "切换原因", Value: reasonText},
			}
			rowsConcise := []notify.CardRow{
				{Key: "原生效源", Value: label},
				{Key: "新生效源", Value: labelNew},
			}
			s.notifyEventRichV("mirror_switched", "加速源自动切换优选",
				body, tb.String(), rowsFull, "", "", true,
				&notify.Variants{
					ContentConcise: fmt.Sprintf("%s：%s → %s", grp, label, labelNew),
					ContentFull:    body,
					TableFull:      tb.String(),
					RowsConcise:    rowsConcise,
					ConciseSub:     fmt.Sprintf("%s → %s", label, labelNew),
					RowsFull:       rowsFull,
				})
		}
	}
	s.Mirrors.trackSwitch(group, active, reason)
	return active, reason
}

// healthOf 生成前端 MirrorHealth 视图（group: gh/dk，用于优选切换跟踪）。
func (s *Server) healthOf(selected, group string, stats []MirrorStat) MirrorHealth {
	active, _ := s.evaluateMirror(selected, group, stats)
	last := ""
	if t := s.Mirrors.lastProbeOf(group); !t.IsZero() {
		last = t.Format(time.RFC3339)
	}
	// 0.6.148：上报本组配置的有效测速间隔（齿轮选择框改后实时跟随）
	intervalS := config.DefaultProbeIntervalMinutes * 60
	if s.cfg() != nil {
		if group == "gh" {
			intervalS = s.cfg().GhProbeIntervalMinutes() * 60
		} else {
			intervalS = s.cfg().DkProbeIntervalMinutes() * 60
		}
	}
	out := make([]MirrorStat, len(stats))
	copy(out, stats)
	// 2026-11-26 P1-2：下一轮到期时刻 = last_probe + interval_s（配置口径）。
	// 不活跃门控生效时实际最慢 mirrorProbeIdleGap，由 idle_throttled + idle_gap_s
	// 告知前端（门控阈值本身本批不改）。
	nextProbe := ""
	if tp := s.Mirrors.lastProbeOf(group); !tp.IsZero() {
		nextProbe = tp.Add(time.Duration(intervalS) * time.Second).Format(time.RFC3339)
	}
	return MirrorHealth{
		Mirrors:       out,
		Selected:      selected,
		Active:        active,
		LastProbe:     last,
		IntervalS:     intervalS,
		LastSwitch:    s.Mirrors.lastSwitchOf(group),
		NextProbe:     nextProbe,
		IdleThrottled: s.uiInactive(),
		IdleGapS:      int(mirrorProbeIdleGap / time.Second),
	}
}

// ghOrderedKeys 返回 GitHub 加速源的优先顺序（手选优先）：
// 手动指定源（未失效）排首位，其后按吞吐序排健康源；auto = 纯吞吐序；
// custom 排首位（其后接智能优选）；direct = 空（仅直连）。
// 手选源最近测速 fail 时从序列剔除 —— 选路自动切到智能优选，
// 测速恢复 ok 后自动回到首位（无需改设置）。
func (s *Server) ghOrderedKeys() []string {
	tops := topSpeedKeys(s.Mirrors.gh())
	if len(tops) == 0 {
		tops = fallbackSpeedKeys(s.Mirrors.gh())
	}
	mirror, custom := "auto", ""
	if s.cfg() != nil {
		mirror, custom = s.cfg().Mirror, s.cfg().CustomGitHubMirror
	}
	switch mirror {
	case "", "auto":
		return tops
	case "direct":
		return nil
	case "custom":
		if custom == "" {
			return tops
		}
		out := make([]string, 0, len(tops)+1)
		out = append(out, "custom")
		for _, k := range tops {
			if k != "custom" {
				out = append(out, k)
			}
		}
		return out
	default:
		// 0.6.333 F2：limited（限流）不剔除手选源，与 evaluateMirror 同口径。
		if statusOf(s.Mirrors.gh(), mirror) == "fail" {
			return tops
		}
		out := make([]string, 0, len(tops)+1)
		out = append(out, mirror)
		for _, k := range tops {
			if k != mirror {
				out = append(out, k)
			}
		}
		return out
	}
}
