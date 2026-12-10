package api

// 0.6.622 分享海报「保存到相册」：把前端 canvas 渲染好的 PNG 暂存成一个
// 真实 HTTP 图片地址。
//
// 为什么要这一步：手机 WebView（iOS WKWebView / 飞牛 App / 微信）对
// data: URL 的图片长按不弹「保存到相册」菜单；普通 http(s) 图片长按总能
// 保存（飞牛自带分享页用的就是真实图片地址 +「请长按保存图片」）。
// 所以保存流程改为：上传 PNG → 拿真实 URL → 浮层里用 <img src="…">
// 展示，用户长按即可存相册；桌面端仍走直接下载。
//
// 约束：PNG / JPEG（魔数校验）、≤12MiB、TTL 30 分钟、内存最多 48MiB / 32 条；
// id 为 16 字节随机数（不可枚举）。GET 不挂鉴权：WebView 里的 <img> 请求
// 带不上管理头，只能凭随机 id 取到用户自己刚生成的那张海报。

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"
	"unicode"
)

const (
	sharePosterMaxBytes = 12 << 20
	sharePosterMaxTotal = 48 << 20
	sharePosterMaxItems = 32
	sharePosterTTL      = 30 * time.Minute
	sharePosterMaxUA    = 200
	// 0.6.652 P2-1：UA 节流表的硬上限与条目存活期（此前只节流不清理 =
	// 每次客户端升级 / 换浏览器都永久占一个槽位，缓慢无界增长）。
	shareUALogMax = 512
	shareUALogTTL = 30 * time.Minute
	// 0.6.652 P2-新-1：随机 UA 可刷日志行，按分钟限额输出（诊断足够，真实场景个位数）。
	shareUALogLinesPerMin = 30
)

type sharePosterEntry struct {
	body []byte
	// 0.6.639：按上传时的真实类型回 Content-Type 与下载扩展名（PNG=.png / JPEG=.jpg）
	mime string
	ext  string
	exp  time.Time
}

// sharePosterImageType 按魔数判定图片类型（不解析像素，只看文件头）。
// 0.6.639：前端在上传失败时会转 JPEG(0.9) 重试一次体积更小的图，后端必须接受。
func sharePosterImageType(b []byte) (mime, ext string, ok bool) {
	if len(b) >= 8 && string(b[:8]) == "\x89PNG\r\n\x1a\n" {
		return "image/png", "png", true
	}
	if len(b) >= 3 && b[0] == 0xFF && b[1] == 0xD8 && b[2] == 0xFF {
		return "image/jpeg", "jpg", true
	}
	return "", "", false
}

type sharePosterCache struct {
	mu    sync.Mutex
	data  map[string]sharePosterEntry
	total int
	uaLog map[string]time.Time
	// 0.6.652 P2-新-1：TTL 回收节奏（低负载下也要回收，不能只在表满时做）+ 日志分钟额度。
	uaLastSweep time.Time
	uaLogWindow time.Time
	uaLogBudget int
}

// shareUALog 记录客户端 UA（按 kind+UA 节流 10 分钟），用来判断手机端
// 走到哪一步：qr=弹窗渲染出二维码；poster=点了保存；get=浮层图片被加载。
func (s *Server) shareUALog(kind, ua string) {
	ua = sanitizeShareUA(ua)
	if ua == "" {
		return
	}
	c := &s.sharePoster
	c.mu.Lock()
	if c.uaLog == nil {
		c.uaLog = map[string]time.Time{}
	}
	key := kind + "\x00" + ua
	now := time.Now()
	if t, ok := c.uaLog[key]; ok && now.Sub(t) < 10*time.Minute {
		c.mu.Unlock()
		return
	}
	// 0.6.652 P2-1：表必须有界（512 条 / TTL 30 分钟）。
	// 0.6.652 P2-新-1：TTL 回收不能只在表满时做——低负载下过期项会滞留到 512 才清。
	// 改为每 10 分钟（与节流窗口同量级）顺带扫一遍，512 项遍历成本可忽略。
	if c.uaLastSweep.IsZero() || now.Sub(c.uaLastSweep) >= 10*time.Minute {
		for k, t := range c.uaLog {
			if now.Sub(t) > shareUALogTTL {
				delete(c.uaLog, k)
			}
		}
		c.uaLastSweep = now
	}
	if len(c.uaLog) >= shareUALogMax {
		oldestKey := ""
		var oldest time.Time
		for k, t := range c.uaLog {
			if oldestKey == "" || t.Before(oldest) {
				oldestKey, oldest = k, t
			}
		}
		if oldestKey != "" {
			delete(c.uaLog, oldestKey)
		}
	}
	c.uaLog[key] = now
	// 0.6.652 P2-新-1：随机 UA 能刷日志行——按分钟限额输出（超出静默，表照常更新）。
	logIt := false
	if c.uaLogWindow.IsZero() || now.Sub(c.uaLogWindow) >= time.Minute {
		c.uaLogWindow, c.uaLogBudget = now, shareUALogLinesPerMin
	}
	if c.uaLogBudget > 0 {
		c.uaLogBudget--
		logIt = true
	}
	c.mu.Unlock()
	if logIt {
		log.Printf("[share] %s ua=%q", kind, ua)
	}
}

func sanitizeShareUA(ua string) string {
	ua = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f || r == '"' {
			return ' '
		}
		return r
	}, ua)
	ua = strings.Join(strings.Fields(ua), " ")
	if len(ua) > sharePosterMaxUA {
		ua = ua[:sharePosterMaxUA]
	}
	return ua
}

// sharePosterPost 处理 POST /api/share/poster（请求体 = PNG 原始字节）。
func (s *Server) sharePosterPost(w http.ResponseWriter, r *http.Request) {
	var body []byte
	if strings.Contains(r.Header.Get("Content-Type"), "application/json") {
		// 0.6.643：面板网关拒绝一切「二进制 body 的 POST」（实测 image/png /
		// application/octet-stream / text/plain 的 8KB 包全部 403，而同样 POST
		// 的纯文本 JSON 正常）。所以改用 JSON + base64 上传，body 全为 ASCII。
		raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, sharePosterMaxBytes*3/2))
		if err != nil {
			http.Error(w, "poster too large", http.StatusRequestEntityTooLarge)
			return
		}
		var req struct {
			B64  string `json:"b64"`
			Data string `json:"data"`
		}
		if err := json.Unmarshal(raw, &req); err != nil {
			http.Error(w, "bad json", http.StatusBadRequest)
			return
		}
		enc := req.B64
		if enc == "" {
			enc = req.Data
		}
		if i := strings.Index(enc, "base64,"); i >= 0 {
			enc = enc[i+7:]
		}
		dec, err := base64.StdEncoding.DecodeString(enc)
		if err != nil || len(dec) == 0 {
			http.Error(w, "bad base64", http.StatusBadRequest)
			return
		}
		body = dec
	} else {
		var err error
		body, err = io.ReadAll(http.MaxBytesReader(w, r.Body, sharePosterMaxBytes))
		if err != nil {
			http.Error(w, "poster too large", http.StatusRequestEntityTooLarge)
			return
		}
	}
	mime, ext, ok := sharePosterImageType(body)
	if !ok {
		http.Error(w, "unsupported image", http.StatusBadRequest)
		return
	}
	idb := make([]byte, 16)
	if _, err := rand.Read(idb); err != nil {
		http.Error(w, "id failed", http.StatusInternalServerError)
		return
	}
	id := hex.EncodeToString(idb)
	now := time.Now()

	c := &s.sharePoster
	c.mu.Lock()
	if c.data == nil {
		c.data = make(map[string]sharePosterEntry, sharePosterMaxItems)
	}
	// 过期清理由写入路径顺带完成：海报是低频一次性对象，无需后台 ticker。
	for k, v := range c.data {
		if now.After(v.exp) {
			c.total -= len(v.body)
			delete(c.data, k)
		}
	}
	for len(c.data) >= sharePosterMaxItems || c.total+len(body) > sharePosterMaxTotal {
		dropped := false
		for k, v := range c.data {
			c.total -= len(v.body)
			delete(c.data, k)
			dropped = true
			break
		}
		if !dropped {
			break
		}
	}
	c.data[id] = sharePosterEntry{body: body, mime: mime, ext: ext, exp: now.Add(sharePosterTTL)}
	c.total += len(body)
	c.mu.Unlock()

	s.shareUALog("poster", r.UserAgent())
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	fmt.Fprintf(w, `{"id":%q,"url":%q,"ttl":%d}`, id, "/api/share/poster/"+id+"."+ext, int(sharePosterTTL.Seconds()))
}

// sharePosterGet 处理 GET /api/share/poster/{id}（id 允许带 .png / .jpg 后缀）。
func (s *Server) sharePosterGet(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	for _, suf := range []string{".png", ".jpg", ".jpeg"} {
		if strings.HasSuffix(id, suf) {
			id = strings.TrimSuffix(id, suf)
			break
		}
	}
	if len(id) != 32 {
		http.NotFound(w, r)
		return
	}
	if _, err := hex.DecodeString(id); err != nil {
		http.NotFound(w, r)
		return
	}
	c := &s.sharePoster
	c.mu.Lock()
	e, ok := c.data[id]
	c.mu.Unlock()
	if !ok || time.Now().After(e.exp) {
		http.NotFound(w, r)
		return
	}
	s.shareUALog("get", r.UserAgent())
	mime, ext := e.mime, e.ext
	if mime == "" {
		mime = "image/png"
	}
	if ext == "" {
		ext = "png"
	}
	h := w.Header()
	h.Set("Content-Type", mime)
	h.Set("Content-Length", fmt.Sprint(len(e.body)))
	h.Set("Cache-Control", "no-store")
	if r.URL.Query().Get("download") == "1" {
		// 0.6.638：下载分支改用 octet-stream —— 飞牛 App 的 WebView 把 image/png 当
		// 「可渲染内容」，可能直接在页面里显示而不交给系统下载通道；octet-stream
		// 强制按非渲染内容处理，Android 才会走 DownloadListener/下载管理器。
		// 0.6.639：文件名跟真实类型（png / jpg），下载后系统相册能正常识别。
		// 0.6.652+：文件名按应用名（前端传 ?name=），不再恒为 moo-poster；
		// filename= 给纯 ASCII 兜底（Android 下载管理器只认它），
		// filename*= 给原名（中文应用名在 iOS/新版 WebView 正常显示）。
		h.Set("Content-Type", "application/octet-stream")
		stem := posterStem(r.URL.Query().Get("name"))
		full := "moo-" + stem + "." + ext
		ascii := "moo-" + posterAsciiStem(stem) + "." + ext
		h.Set("Content-Disposition", `attachment; filename="`+ascii+`"; filename*=UTF-8''`+rfc5987Escape(full))
	}
	_, _ = w.Write(e.body)
}

// shareDiag 处理 POST /api/share/diag：前端把「保存 / 复制」实际走到的分支、
// 失败原因与能力探测（share/canShare/clipboard/execCommand/是否安全上下文）
// 上报成一行日志。
//
// 为什么要这个：手机端的飞牛 App WebView 无法在本地调试，光看「点了没反应」
// 猜不出是下载被拦、剪贴板被拒还是手势丢失。这里只写日志（不落盘、不返回数据），
// 限 2KB，够定位问题即可。
func (s *Server) shareDiag(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(io.LimitReader(r.Body, 2048))
	if err != nil {
		http.Error(w, "bad report", http.StatusBadRequest)
		return
	}
	var p struct {
		Action string         `json:"a"`
		Path   string         `json:"p"`
		OK     bool           `json:"ok"`
		Err    string         `json:"e"`
		Flags  map[string]any `json:"f"`
	}
	if json.Unmarshal(body, &p) != nil {
		http.Error(w, "bad report", http.StatusBadRequest)
		return
	}
	// 0.6.633：a=probe 的 p 是原生桥探针带回的键名清单（键名:类型），
	// 需要比普通分支名更长的上限，否则会被截断到看不见。
	plen := 40
	if p.Action == "probe" {
		plen = 240
	}
	// 0.6.638：深探针（probe2）带的是「对象:类型(方法名|…)」，需要更长上限。
	if p.Action == "probe2" {
		plen = 600
	}
	log.Printf("[share] diag a=%q p=%q ok=%v e=%q f=%s ua=%q",
		shareClip(p.Action, 24), shareClip(p.Path, plen), p.OK,
		shareClip(p.Err, 80), shareFlagsJSON(p.Flags), sanitizeShareUA(r.UserAgent()))
	w.WriteHeader(http.StatusNoContent)
}

// shareFlagsJSON 把 diag 的 flags 序列化成单行文本（0.6.652 P2-2）：
// 此前用 %v 直接格式化，字符串值里的换行会原样落到日志里，可伪造日志行。
// json.Marshal 会把换行/回车转义成字面量，再限长防刷屏。
func shareFlagsJSON(v any) string {
	if v == nil {
		return ""
	}
	b, err := json.Marshal(v)
	if err != nil {
		s := strings.NewReplacer("\r", " ", "\n", " ").Replace(fmt.Sprintf("%v", v))
		return shareClip(s, 600)
	}
	return shareClip(string(b), 600)
}

// shareClip 按字符截断（不切坏 UTF-8），用于日志字段防刷屏。
func shareClip(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}

// posterStem 清洗前端传来的应用名，用作下载文件名主干：
// 控制字符与空白并入文件系统非法字符集、连续替换合并为一个 '-'（0.6.652 P2-4：
// 与前端 posterFilename 的 [\\s\\/:*?"<>|]+ 规则对齐，否则桌面下载与手机保存
// 会得到 moo-A-B.jpg / moo-A B.jpg 两个不同名字），去首尾点/连字符，
// 最多 60 个字符；空结果回退 "app"（与前端一致）。同时挡住 CRLF，避免响应头注入。
func posterStem(raw string) string {
	var b strings.Builder
	dash := false
	for _, r := range raw {
		// 0.6.652 P2-新-2：unicode.IsSpace 覆盖 NBSP(U+00A0)/全角空格(U+3000) 等，
		// 与 JS 正则 \s 的字符集对齐（此前只认 0x20，双端会得到不同文件名）。
		if unicode.IsSpace(r) || r < 0x20 || r == 0x7f || r == '/' || r == '\\' || r == ':' ||
			r == '*' || r == '?' || r == '"' || r == '<' || r == '>' || r == '|' {
			if !dash {
				b.WriteRune('-')
				dash = true
			}
			continue
		}
		b.WriteRune(r)
		dash = false
	}
	out := strings.Trim(b.String(), "-. ")
	if rs := []rune(out); len(rs) > 60 {
		out = string(rs[:60])
	}
	if out == "" {
		return "app"
	}
	return out
}

// posterAsciiStem 把主干缩成纯 ASCII：非 ASCII 字符折叠成单个 '-'，
// 供 Content-Disposition 的 filename= 参数（旧 WebView / Android 只认它）。
func posterAsciiStem(stem string) string {
	var b strings.Builder
	dash := false
	for _, r := range stem {
		if r > 0x20 && r < 0x7f && r != '"' && r != '\\' {
			b.WriteRune(r)
			dash = false
			continue
		}
		if !dash {
			b.WriteByte('-')
			dash = true
		}
	}
	out := strings.Trim(b.String(), "-. ")
	if out == "" {
		return "app"
	}
	return out
}

// rfc5987Escape 按 RFC 5987 编码 attr-char（filename*=UTF-8”…）。
func rfc5987Escape(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') ||
			strings.IndexByte("!#$&+-.^_`|~", c) >= 0 {
			b.WriteByte(c)
			continue
		}
		b.WriteString(fmt.Sprintf("%%%02X", c))
	}
	return b.String()
}
