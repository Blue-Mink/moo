// Engine：统一 FPK 下载引擎。
//
// 三条下载路径（「下载 FPK」任务 / 安装 / 升级）共用：
//   - aria2 多连接（-x16 -s16）：快镜像上 +30–50%，直连抽风时自动兜住掐线；
//   - 候选 URL 依次试错（最佳镜像在前，直连兜底）；
//   - 断点续传：aria2 用 .aria2 控制文件，内置单连接用 .part（Range）。
//
// 2026-09-22 测试机实测：GitHub 直连间歇 0B/s↔13.5MB/s；hk.gh-proxy 单连接
// 57MB/s、aria2×16 达 82MiB/s（15/16 连接存活）；wget.la 延迟过线仅 139KB/s。
package task

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"moo/internal/netguard"
)

// Engine 可复用下载引擎（任务管理器与安装管线共享同一实例）。
type Engine struct {
	Aria2Bin  string // 空 = aria2 不可用，全部走内置单连接
	Aria2Conn int    // aria2 并行连接/分片数
	// MinAria2Bytes：已知大小低于该值时跳过 aria2（小文件无多连接收益，
	// 还浪费镜像的并行连接额度——镜像会掐部分并行连接）。
	MinAria2Bytes int64

	client *http.Client

	proxyMu sync.Mutex
	egress  *netguard.EgressProxy

	// P1-4 观测计数（进程内累计，重启归零）：aria2 尝试/成功/失败/回退
	// 与最近一次回退原因（截断，仅 admin 统计接口可见）。
	aria2Attempts atomic.Int64
	aria2Success  atomic.Int64
	aria2Failed   atomic.Int64
	aria2Fallback atomic.Int64
	statMu        sync.Mutex
	lastFallback  string
}

// NewEngine 创建引擎；aria2Bin 为空表示自动探测失败/显式禁用。
func NewEngine(aria2Bin string) *Engine {
	return &Engine{
		Aria2Bin:      aria2Bin,
		Aria2Conn:     16,
		MinAria2Bytes: 2 * 1024 * 1024,
		client:        netguard.NewClient(0), // 不设超时：大文件下载；连接/重定向均经 netguard 校验
	}
}

// egressProxy 懒启动本机受保护出站代理（aria2 只能经它下载）。
func (e *Engine) egressProxy() (*netguard.EgressProxy, error) {
	e.proxyMu.Lock()
	defer e.proxyMu.Unlock()
	if e.egress != nil {
		return e.egress, nil
	}
	p, err := netguard.NewEgressProxy()
	if err != nil {
		return nil, err
	}
	e.egress = p
	return p, nil
}

// Close 释放本机受保护出站代理（进程退出/测试收尾；重复调用安全）。
func (e *Engine) Close() {
	e.proxyMu.Lock()
	p := e.egress
	e.egress = nil
	e.proxyMu.Unlock()
	if p != nil {
		_ = p.Close()
	}
}

// DetectAria2 寻找可用 aria2c（显式配置 > fnOS 内置 > 通用路径；override="off" 禁用）。
func DetectAria2(override string) string {
	if override == "off" {
		return ""
	}
	var cands []string
	if override != "" {
		cands = append(cands, override)
	}
	cands = append(cands,
		"/usr/trim/bin/trim-aria2c", // fnOS 内置（aria2 1.36）
		"/usr/bin/aria2c",
		"/usr/local/bin/aria2c",
	)
	for _, p := range cands {
		if p == "" {
			continue
		}
		if fi, err := os.Stat(p); err == nil && !fi.IsDir() && fi.Mode()&0o111 != 0 {
			return p
		}
	}
	return ""
}

// DownloadOpts 描述一次下载。
type DownloadOpts struct {
	DestPath   string   // 成品最终路径（成功后完整文件在此）
	Candidates []string // 候选 URL（偏好顺序；任一成功即返回）
	SizeBytes  int64    // 0 = 未知；已知时用于成品大小校验与 aria2 决策
	// SHA256 源声明的包哈希（小写 hex）；非空时下载成品校验，不匹配即丢弃。
	SHA256   string
	Progress func(done, size int64)
	// OnFail 每个候选（含 aria2 阶段）失败时的回调，可选（日志/SSE 提示）。
	OnFail func(candidate, stage string, err error)
	// AllowAria2 默认 false；为 true 时尝试 aria2 多连接。0.6.686 后续批次起，
	// aria2 只能经本机回环受保护 egress 代理出站（netguard 每次请求做 DNS/IP
	// 校验 + 不跟随重定向；代理启动失败/aria2 失败自动回退内置 Go 单连接）。
	// 生产安装/手动下载调用点显式置 true；其它调用保持默认安全单连接。
	AllowAria2 bool
}

// Download 下载到完成：候选按序尝试，每个候选内先 aria2（如适用）再内置单连接。
// ctx 取消（暂停）时返回 ctx.Err()，已写部分保留供续传。
//
// 安全（2026-09-27 审核）：候选 URL 来自源数据（任意发布者可控），
// 下载前先过 netguard.Public（scheme 限定 http/https + 主机须为公共地址）
// ——既挡 aria2 选项注入（--exec=… 这类以 - 开头的值过不了 URL 校验），
// 也挡 SSRF（内网/元数据地址）。源声明了 sha256 时，下载成品逐一校验，
// 不匹配的候选丢弃文件继续试下一个（镜像投毒可被干净镜像纠正）。
func (e *Engine) Download(ctx context.Context, o DownloadOpts) error {
	if len(o.Candidates) == 0 {
		return fmt.Errorf("无下载候选")
	}
	var errs []string
	for i, u := range o.Candidates {
		// 2026-11-22 P2-1：每个候选先打线路标签（同一个 429，停在镜像那一跳
		// 和停在源站是两回事），最终汇总天然是线路级的。
		line := lineLabel(u)
		// 该 host 仍在 429 限流窗内 → 不发请求（省额度、免一串重复 429）。
		if d := downloadLimiter.remaining(urlHost(u)); d > 0 {
			rerr := fmt.Errorf("429 限流中（剩 %s，跳过）", remainingText(d))
			errs = append(errs, fmt.Sprintf("%s %s: %v", line, u, rerr))
			if o.OnFail != nil {
				o.OnFail(u, "限流跳过", rerr)
			}
			continue
		}
		if _, gerr := netguard.PublicTrusted(u); gerr != nil {
			errs = append(errs, fmt.Sprintf("%s %s: 地址被安全策略拒绝: %v", line, u, gerr))
			if o.OnFail != nil {
				o.OnFail(u, fmt.Sprintf("候选%d/%d", i+1, len(o.Candidates)), gerr)
			}
			continue
		}
		if err := e.tryOne(ctx, o, u); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			errs = append(errs, fmt.Sprintf("%s %s: %v", line, u, err))
			if o.OnFail != nil {
				o.OnFail(u, fmt.Sprintf("候选%d/%d", i+1, len(o.Candidates)), err)
			}
			continue
		}
		if o.SHA256 != "" {
			if herr := e.checkSHA256(o); herr != nil {
				_ = os.Remove(o.DestPath)
				_ = os.Remove(o.DestPath + ".part")
				errs = append(errs, fmt.Sprintf("%s %s: %v", line, u, herr))
				if o.OnFail != nil {
					o.OnFail(u, "sha256", herr)
				}
				continue
			}
		}
		return nil
	}
	detail := strings.Join(errs, " | ")
	return fmt.Errorf("全部候选失败: %s%s", detail, aggregateHint(errs))
}

// HTTPHint 把 HTTP 状态码翻译成可执行的排查提示（0.6.504 B2：
// 此前失败只剩 network error，用户无法区分「源已下架」「索引与包不同步」「真网络故障」）。
func HTTPHint(code int) string {
	switch {
	case code == 404 || code == 410:
		return "下载地址不存在，源可能已下架或索引地址失效"
	case code == 401 || code == 403:
		return "源拒绝访问（可能需要鉴权或已撤权）"
	case code == 429:
		return "源限流，稍后重试"
	case code >= 500:
		return "源站故障，稍后重试"
	}
	return "下载请求被拒绝"
}

// HTTPHintFor 是 HTTPHint 的 URL 感知版本（2026-11-21，FnDepot#24）：
// 同一个 5xx，停在「加速镜像」这一跳和停在源站是两回事，旧实现统一报
// 「源站故障」，把用户的排查方向指向作者仓库。
func HTTPHintFor(code int, rawURL string) string {
	if code >= 500 && isMirrorWrappedURL(rawURL) {
		return "加速源故障（镜像不可用），与源站无关"
	}
	return HTTPHint(code)
}

// isMirrorWrappedURL 判断地址是否是「镜像前缀 + 嵌套绝对地址」形态
// （https://<mirror>/https://raw.githubusercontent.com/…）。
func isMirrorWrappedURL(u string) bool {
	low := strings.ToLower(u)
	rest := low
	switch {
	case strings.HasPrefix(low, "https://"):
		rest = low[len("https://"):]
	case strings.HasPrefix(low, "http://"):
		rest = low[len("http://"):]
	}
	return strings.Contains(rest, "/https://") || strings.Contains(rest, "/http://")
}

// aria2Hint 从 aria2 客户端输出里识别常见原因（它只给英文短句）。
func aria2Hint(tail string) string {
	l := strings.ToLower(tail)
	switch {
	case strings.Contains(l, "resource not found"), strings.Contains(l, "errorcode=3"):
		return "（404 下载地址不存在，源可能已下架或索引地址失效）"
	case strings.Contains(l, "timeout"), strings.Contains(l, "timed out"):
		return "（连接超时）"
	case strings.Contains(l, "name resolution"), strings.Contains(l, "could not resolve"):
		return "（域名解析失败）"
	}
	return ""
}

// aggregateHint 所有候选都失败时给一句结论，避免用户只看到一长串 URL。
func aggregateHint(errs []string) string {
	if len(errs) == 0 {
		return ""
	}
	missing, shaBad := 0, 0
	for _, e := range errs {
		switch {
		case strings.Contains(e, "HTTP 404"), strings.Contains(e, "HTTP 410"),
			strings.Contains(e, "Resource not found"), strings.Contains(e, "errorCode=3"),
			strings.Contains(e, "errorcode=3"):
			missing++
		case strings.Contains(e, "sha256 不匹配"), strings.Contains(e, "校验和"):
			shaBad++
		}
	}
	mirrorFail, limited := 0, 0
	for _, e := range errs {
		if strings.Contains(e, "加速源故障") {
			mirrorFail++
		}
		// 「429 限流中」= 跳过未发请求；「源限流」= 真收到 429
		if strings.Contains(e, "429 限流") || strings.Contains(e, "源限流") {
			limited++
		}
	}
	switch {
	case missing == len(errs):
		return "\n结论：所有候选地址都不存在（404）——源索引里的下载地址已失效，请等源维护者修复或换一个源安装。"
	case shaBad == len(errs):
		return "\n结论：下载到的包与索引 sha256 全部不一致——源索引与包文件不同步，请联系源维护者。"
	case limited == len(errs):
		return "\n结论：所有候选都被限流（429）——稍后重试，或换一条线路。"
	case mirrorFail == len(errs):
		return "\n结论：所有候选都停在加速镜像这一跳（镜像不可用），源站本身未必有问题——换一个加速源或稍后重试即可。"
	}
	return ""
}

// checkSHA256 校验下载成品与源声明哈希（大小写不敏感；空声明=跳过）。
func (e *Engine) checkSHA256(o DownloadOpts) error {
	f, err := os.Open(o.DestPath)
	if err != nil {
		return fmt.Errorf("成品校验失败: %w", err)
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return fmt.Errorf("成品校验失败: %w", err)
	}
	got := strings.ToLower(hex.EncodeToString(h.Sum(nil)))
	want := strings.ToLower(strings.TrimSpace(o.SHA256))
	if got != want {
		return fmt.Errorf("安装包 sha256 不匹配（期望 %s…，实际 %s…）", want[:8], got[:8])
	}
	return nil
}

// EngineStats 是下载引擎的运行观测快照（GET /api/aria2/stats）。
type EngineStats struct {
	Aria2Attempts int64
	Aria2Success  int64
	Aria2Failed   int64
	Aria2Fallback int64
	LastFallback  string
	Egress        *netguard.EgressStats
}

// Stats 汇总 aria2 计数与受保护代理统计（无副作用）。
func (e *Engine) Stats() EngineStats {
	st := EngineStats{
		Aria2Attempts: e.aria2Attempts.Load(),
		Aria2Success:  e.aria2Success.Load(),
		Aria2Failed:   e.aria2Failed.Load(),
		Aria2Fallback: e.aria2Fallback.Load(),
	}
	e.statMu.Lock()
	st.LastFallback = e.lastFallback
	e.statMu.Unlock()
	e.proxyMu.Lock()
	p := e.egress
	e.proxyMu.Unlock()
	if p != nil {
		es := p.Stats()
		st.Egress = &es
	}
	return st
}

func (e *Engine) setLastFallback(s string) {
	e.statMu.Lock()
	e.lastFallback = s
	e.statMu.Unlock()
}

func downloadURLHost(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return "?"
	}
	return u.Hostname()
}

func shortErrText(err error, max int) string {
	if err == nil || max <= 0 {
		return ""
	}
	s := strings.Join(strings.Fields(err.Error()), " ")
	rs := []rune(s)
	if len(rs) > max {
		return string(rs[:max]) + "…"
	}
	return s
}

// tryOne 单个候选：AllowAria2 且 aria2 可用/大小合适时走受保护代理版 aria2
// （失败回退同 URL 内置单连接）；默认全程内置安全单连接。
// P1-4：成功/失败均计数并打日志（回退不再静默）。
func (e *Engine) tryOne(ctx context.Context, o DownloadOpts, u string) error {
	if o.AllowAria2 && e.Aria2Bin != "" && (o.SizeBytes <= 0 || o.SizeBytes >= e.MinAria2Bytes) {
		e.aria2Attempts.Add(1)
		start := time.Now()
		err := e.runAria2(ctx, o, u)
		if err == nil {
			e.aria2Success.Add(1)
			sz := o.SizeBytes
			if fi, statErr := os.Stat(o.DestPath); statErr == nil {
				sz = fi.Size()
			}
			log.Printf("[aria2] 完成 host=%s 用时=%s size=%d", downloadURLHost(u), time.Since(start).Round(time.Millisecond), sz)
			return nil
		}
		if ctx.Err() != nil {
			return ctx.Err() // 暂停：不试下一个候选
		}
		e.aria2Failed.Add(1)
		e.aria2Fallback.Add(1)
		reason := shortErrText(err, 240)
		e.setLastFallback(reason)
		log.Printf("[aria2] 回退内置单连接 host=%s 原因=%s", downloadURLHost(u), reason)
		if o.OnFail != nil {
			o.OnFail(u, "aria2", err)
		}
	}
	return e.runHTTP(ctx, o, u)
}

// aria2CleanEnv 过滤子进程环境里的所有代理变量（*_proxy，大小写不敏感）。
// 根因（2026-12-21 实测）：宿主 no_proxy 含回环与私网网段时，
// aria2 会按 no_proxy 绕过 --all-proxy 直连——既让受保护出站代理形同虚设
// （私有目标可被源数据诱导直连，H-2 SSRF 失效），也让「真实 aria2 经代理」
// 测试假通过（日志里代理计数全 0）。去掉后所有请求都必须经本机代理。
func aria2CleanEnv(environ []string) []string {
	out := make([]string, 0, len(environ))
	for _, kv := range environ {
		key := kv
		if i := strings.IndexByte(kv, '='); i >= 0 {
			key = kv[:i]
		}
		k := strings.ToLower(strings.TrimSpace(key))
		if strings.HasSuffix(k, "_proxy") {
			continue
		}
		out = append(out, kv)
	}
	return out
}

var aria2ProgressRe = regexp.MustCompile(`\[(?:#[0-9a-f]+|[^#\s]+) ([\d.]+)([KMG]iB)/([\d.]+)([KMG]iB)\(`)

// 单位换算（aria2 输出 MiB 等二进制单位）。
var aria2Unit = map[string]int64{"KiB": 1 << 10, "MiB": 1 << 20, "GiB": 1 << 30}

// runAria2 以 CLI 方式跑 aria2c 下载 o.DestPath（候选 u）。
// 暂停 = SIGTERM（aria2 保存 .aria2 控制文件，可续传），5s 后升级 SIGKILL；
// 进度 = 解析 --summary-interval 输出行。
//
// 注意：io.Pipe 的 EOF 只能来自 pw.Close()（子进程退出不会自动关 pw），
// 因此必须由 Wait 完成后显式关 pw，否则解析 goroutine 永久阻塞。
func (e *Engine) runAria2(ctx context.Context, o DownloadOpts, u string) error {
	px, err := e.egressProxy()
	if err != nil {
		return fmt.Errorf("本机受保护出站代理不可用: %w", err)
	}
	// 单 URI 用 CLI 参数（-o 绝对落盘名 + URL 位置参数），不用输入文件——
	// 输入文件里 out= 的绝对路径在部分 aria2 版本会被按 CWD 相对解析（2026-09-22
	// 实测 aria2 1.36：out=/tmp/x → 落到 <CWD>/tmp/x）。
	// .aria2 控制文件自动伴随 dest，暂停/续传依赖它。
	if dir := filepath.Dir(o.DestPath); dir != "" && dir != "." {
		_ = os.MkdirAll(dir, 0o755)
	}
	args := []string{
		"--no-conf=true",
		"--all-proxy=http://" + px.Addr(),
		"--all-proxy-user=" + px.User(),
		"--all-proxy-passwd=" + px.Password(),
		fmt.Sprintf("-x%d", e.Aria2Conn),
		fmt.Sprintf("-s%d", e.Aria2Conn),
		"--max-tries=2",
		"--timeout=20",
		"--connect-timeout=15",
		// 慢源快速淘汰：公益镜像常见「首包很快、整份文件掉到几十 KB/s」，
		// 旧参数下 aria2 会挂满 timeout×tries 才放弃，用户看到的是进度条
		// 长时间不动（实测某 CDN 节点 52KB/s 下 5MB 包要 100s，两次重试
		// 后仍失败）。低于阈值直接判该候选不可用，交给下一个候选。
		// 阈值取 20K（不是 50K）：FN Connect 中继与弱网常在 20–50KB/s，
		// 50K 会先被 aria2 判死、再由 runHTTP 从头重下 = 白下一段；
		// 20K 只挡「基本停滞」的候选，真·慢源仍由测速门槛(150KB/s)在候选层淘汰。
		"--lowest-speed-limit=20K",
		"--summary-interval=2",
		"--allow-overwrite=true",
		"-d", filepath.Dir(o.DestPath),
		"-o", filepath.Base(o.DestPath),
		u,
	}
	cmd := exec.Command(e.Aria2Bin, args...) // 不用 CommandContext：暂停要 SIGTERM 保存续传状态
	cmd.Env = aria2CleanEnv(os.Environ())    // 清代理环境：NO_PROXY 命中会让 aria2 绕过 --all-proxy（P1-4）
	var outBuf syncBuffer
	pr, pw := io.Pipe()
	cmd.Stdout = pw
	cmd.Stderr = pw
	if err := cmd.Start(); err != nil {
		pw.Close()
		return fmt.Errorf("启动 aria2 失败: %w", err)
	}

	// 解析进度/错误输出
	go func() {
		sc := bufio.NewScanner(pr)
		sc.Buffer(make([]byte, 64*1024), 1024*1024)
		for sc.Scan() {
			line := sc.Text()
			if m := aria2ProgressRe.FindStringSubmatch(line); m != nil {
				if done, ok := parseAria2Size(m[1], m[2]); ok {
					if total, ok2 := parseAria2Size(m[3], m[4]); ok2 && total > 0 {
						if o.Progress != nil {
							o.Progress(done, total)
						}
					}
				}
			} else if outBuf.Len() < 64*1024 && !strings.HasPrefix(line, "[#") {
				outBuf.WriteString(line + "\n") // 保留错误输出尾部
			}
		}
	}()

	// Wait 完成（子进程退出 + 内部拷贝结束）后关 pw 给出 EOF
	waitCh := make(chan error, 1)
	go func() {
		waitCh <- cmd.Wait()
		pw.Close()
	}()

	// ctx 取消（暂停）：SIGTERM 让 aria2 保存续传状态，5s 未退再 SIGKILL
	go func() {
		<-ctx.Done()
		if p := cmd.Process; p != nil {
			_ = p.Signal(syscall.SIGTERM)
			go func() {
				time.Sleep(5 * time.Second)
				_ = p.Kill()
			}()
		}
	}()

	err = <-waitCh
	pr.Close()
	if ctx.Err() != nil {
		return ctx.Err() // 暂停：.aria2 控制文件 + 已写部分保留
	}
	if err != nil {
		tail := strings.TrimSpace(outBuf.String())
		tail = strings.ReplaceAll(tail, px.Password(), "***")
		if len(tail) > 300 {
			tail = "…" + tail[len(tail)-300:]
		}
		return fmt.Errorf("aria2 退出码 %v: %s%s", err, tail, aria2Hint(tail))
	}
	// aria2 成功后已删除 .aria2 控制文件；校验成品
	if err := checkDest(o.DestPath, o.SizeBytes); err != nil {
		return err
	}
	return nil
}

// syncBuffer 线程安全 strings.Builder（解析 goroutine 写、主 goroutine 读）。
type syncBuffer struct {
	mu  sync.Mutex
	buf strings.Builder
}

func (b *syncBuffer) Len() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Len()
}

func (b *syncBuffer) WriteString(s string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.buf.WriteString(s)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func parseAria2Size(v, unit string) (int64, bool) {
	f, err := strconv.ParseFloat(v, 64)
	if err != nil {
		return 0, false
	}
	mul, ok := aria2Unit[unit]
	if !ok {
		return 0, false
	}
	return int64(f * float64(mul)), true
}

// checkDest 校验成品存在且非空。
// 不做声明大小比对：源目录 size 字段单位/精度不可靠（2026-09-22 实测同源
// 混用十进制 MB 与 MiB），误判会丢弃已成功下载并触发整包重下。
// 完整性由传输层保证（HTTP ContentLength 全程校验 / aria2 分片计数）。
func checkDest(dest string, _ int64) error {
	fi, err := os.Stat(dest)
	if err != nil {
		return fmt.Errorf("成品不存在: %w", err)
	}
	if fi.Size() <= 0 {
		return fmt.Errorf("成品为空: %s", dest)
	}
	return nil
}

// runHTTP 内置单连接下载（.part 断点续传，Range）。
func (e *Engine) runHTTP(ctx context.Context, o DownloadOpts, u string) error {
	part := o.DestPath + ".part"

	offset := int64(0)
	if info, err := os.Stat(part); err == nil {
		offset = info.Size()
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	if offset > 0 {
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-", offset))
	}
	resp, err := e.client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return err
	}
	defer resp.Body.Close()

	// 2026-11-22 P2-1：429 = 源限流。解析 Retry-After 记下这条线路的解除时刻
	// （Download 循环据此跳过同 host 的后续候选），并把等待时长回报给用户。
	// 注意放在总量判定之前：offset>0 时 429 响应若走下面的分支会被当成数据流。
	if resp.StatusCode == http.StatusTooManyRequests {
		hint := HTTPHintFor(resp.StatusCode, u)
		d := parseRetryAfter(resp.Header.Get("Retry-After"), time.Now())
		if d > 0 {
			downloadLimiter.mark(urlHost(u), d)
			return fmt.Errorf("HTTP %d（%s；Retry-After %s）", resp.StatusCode, hint, remainingText(d))
		}
		return fmt.Errorf("HTTP %d（%s）", resp.StatusCode, hint)
	}

	// 真实总量（ContentLength）优先于源声明值（声明单位/精度不可靠）
	actualTotal := o.SizeBytes
	switch {
	case offset > 0 && resp.StatusCode == http.StatusPartialContent:
		if resp.ContentLength > 0 {
			actualTotal = offset + resp.ContentLength
		}
		e.notify(o, offset, actualTotal)
	case offset > 0:
		offset = 0 // 服务器不支持 Range → 从头开始
		if resp.ContentLength > 0 {
			actualTotal = resp.ContentLength
		}
		e.notify(o, 0, actualTotal)
	case resp.StatusCode == http.StatusOK:
		if resp.ContentLength > 0 {
			actualTotal = resp.ContentLength
		}
		e.notify(o, 0, actualTotal)
	default:
		return fmt.Errorf("HTTP %d（%s）", resp.StatusCode, HTTPHintFor(resp.StatusCode, u))
	}

	f, err := os.OpenFile(part, os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	if offset > 0 {
		if _, err := f.Seek(offset, io.SeekStart); err != nil {
			f.Close()
			return err
		}
	}

	buf := make([]byte, 256*1024)
	written := offset
	for {
		n, rerr := resp.Body.Read(buf)
		if n > 0 {
			if _, werr := f.Write(buf[:n]); werr != nil {
				f.Close()
				return werr
			}
			written += int64(n)
			e.notify(o, written, actualTotal)
		}
		if rerr == io.EOF {
			f.Close()
			if err := os.Rename(part, o.DestPath); err != nil {
				return fmt.Errorf("落盘改名失败: %w", err)
			}
			return checkDest(o.DestPath, o.SizeBytes)
		}
		if rerr != nil {
			f.Close()
			if ctx.Err() != nil {
				return ctx.Err() // 暂停：已写部分保留在 .part
			}
			return rerr
		}
	}
}

// notify 转发进度（size 未知时保持 0）。
func (e *Engine) notify(o DownloadOpts, done, size int64) {
	if o.Progress == nil {
		return
	}
	o.Progress(done, size)
}
