package api

// 0.6.622 分享海报暂存：手机 WebView 只能长按保存真实 http 图片，
// 这里锁住「上传 PNG → 随机 id → 无鉴权取图 → 过期/非法请求拒绝」契约。

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"log"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"
)

var sharePosterPNG = append([]byte("\x89PNG\r\n\x1a\n"), []byte("poster-body")...)

func newSharePosterServer() *Server {
	return &Server{sharePoster: sharePosterCache{}}
}

func TestSharePosterUploadAndFetch(t *testing.T) {
	s := newSharePosterServer()

	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/share/poster", s.sharePosterPost)
	mux.HandleFunc("GET /api/share/poster/{id}", s.sharePosterGet)

	req := httptest.NewRequest("POST", "/api/share/poster", bytes.NewReader(sharePosterPNG))
	req.Header.Set("Content-Type", "image/png")
	req.Header.Set("User-Agent", "Mozilla/5.0 (iPhone) FNOS/1.2.0701 FNAppType/iOS")
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("upload status = %d body=%s", rec.Code, rec.Body.String())
	}
	var got struct {
		ID  string `json:"id"`
		URL string `json:"url"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("bad json: %v (%s)", err, rec.Body.String())
	}
	if len(got.ID) != 32 || got.URL != "/api/share/poster/"+got.ID+".png" {
		t.Fatalf("unexpected id/url: %+v", got)
	}

	// GET 不带任何管理头：WebView 里的 <img> 就是这么取的
	rec2 := httptest.NewRecorder()
	mux.ServeHTTP(rec2, httptest.NewRequest("GET", got.URL, nil))
	if rec2.Code != http.StatusOK {
		t.Fatalf("fetch status = %d", rec2.Code)
	}
	if ct := rec2.Header().Get("Content-Type"); ct != "image/png" {
		t.Fatalf("content-type = %q", ct)
	}
	if cc := rec2.Header().Get("Cache-Control"); cc != "no-store" {
		t.Fatalf("cache-control = %q", cc)
	}
	if !bytes.Equal(rec2.Body.Bytes(), sharePosterPNG) {
		t.Fatal("取回的海报字节与上传不一致")
	}
}

// 0.6.639：前端上传 PNG 失败会转 JPEG(0.9) 重试一次（体积更小），
// 后端必须接受 JPEG 并按真实类型回 Content-Type 与 .jpg 地址。
func TestSharePosterJPEG(t *testing.T) {
	s := newSharePosterServer()
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/share/poster", s.sharePosterPost)
	mux.HandleFunc("GET /api/share/poster/{id}", s.sharePosterGet)

	jpeg := append([]byte{0xFF, 0xD8, 0xFF, 0xE0}, []byte("poster-jpeg-body")...)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("POST", "/api/share/poster", bytes.NewReader(jpeg)))
	if rec.Code != http.StatusOK {
		t.Fatalf("jpeg upload status = %d body=%s", rec.Code, rec.Body.String())
	}
	var got struct {
		ID  string `json:"id"`
		URL string `json:"url"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("bad json: %v (%s)", err, rec.Body.String())
	}
	if len(got.ID) != 32 || got.URL != "/api/share/poster/"+got.ID+".jpg" {
		t.Fatalf("unexpected id/url: %+v", got)
	}

	rec2 := httptest.NewRecorder()
	mux.ServeHTTP(rec2, httptest.NewRequest("GET", got.URL, nil))
	if rec2.Code != http.StatusOK {
		t.Fatalf("fetch status = %d", rec2.Code)
	}
	if ct := rec2.Header().Get("Content-Type"); ct != "image/jpeg" {
		t.Fatalf("content-type = %q", ct)
	}
	if !bytes.Equal(rec2.Body.Bytes(), jpeg) {
		t.Fatal("取回的 JPEG 字节与上传不一致")
	}
}

func TestSharePosterRejectsBadInput(t *testing.T) {
	s := newSharePosterServer()
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/share/poster", s.sharePosterPost)
	mux.HandleFunc("GET /api/share/poster/{id}", s.sharePosterGet)

	cases := []struct {
		name string
		body []byte
	}{
		{"empty", nil},
		{"not-png", []byte("GIF89a not a png")},
	}
	for _, c := range cases {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest("POST", "/api/share/poster", bytes.NewReader(c.body)))
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("%s: status = %d, want 400", c.name, rec.Code)
		}
	}

	for _, path := range []string{
		"/api/share/poster/not-hex.png",
		"/api/share/poster/00112233445566778899aabbccddeeff.png", // 合法格式但不存在
	} {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
		if rec.Code != http.StatusNotFound {
			t.Fatalf("%s: status = %d, want 404", path, rec.Code)
		}
	}
}

func TestSharePosterExpires(t *testing.T) {
	s := newSharePosterServer()
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/share/poster", s.sharePosterPost)
	mux.HandleFunc("GET /api/share/poster/{id}", s.sharePosterGet)

	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("POST", "/api/share/poster", bytes.NewReader(sharePosterPNG)))
	var got struct {
		URL string `json:"url"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &got)

	// 直接把过期时间拨到过去（同包内可改），验证读取时按 TTL 拒绝
	s.sharePoster.mu.Lock()
	for k, v := range s.sharePoster.data {
		v.exp = time.Now().Add(-time.Second)
		s.sharePoster.data[k] = v
	}
	s.sharePoster.mu.Unlock()

	rec2 := httptest.NewRecorder()
	mux.ServeHTTP(rec2, httptest.NewRequest("GET", got.URL, nil))
	if rec2.Code != http.StatusNotFound {
		t.Fatalf("expired status = %d, want 404", rec2.Code)
	}
}

func TestSharePosterDownloadDisposition(t *testing.T) {
	s := newSharePosterServer()
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/share/poster", s.sharePosterPost)
	mux.HandleFunc("GET /api/share/poster/{id}", s.sharePosterGet)

	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("POST", "/api/share/poster", bytes.NewReader(sharePosterPNG)))
	var got struct {
		URL string `json:"url"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &got)

	rec2 := httptest.NewRecorder()
	mux.ServeHTTP(rec2, httptest.NewRequest("GET", strings.Replace(got.URL, ".png", ".png?download=1", 1), nil))
	if cd := rec2.Header().Get("Content-Disposition"); !strings.Contains(cd, "attachment") {
		t.Fatalf("download disposition = %q", cd)
	}
}

// sharePosterUpload 上传一张海报并返回真实地址（每次新 id）。
func sharePosterUpload(t *testing.T, mux *http.ServeMux) string {
	t.Helper()
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("POST", "/api/share/poster", bytes.NewReader(sharePosterPNG)))
	if rec.Code != http.StatusOK {
		t.Fatalf("upload status = %d body=%s", rec.Code, rec.Body.String())
	}
	var got struct {
		URL string `json:"url"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || got.URL == "" {
		t.Fatalf("upload json: %v body=%s", err, rec.Body.String())
	}
	return got.URL
}

// TestSharePosterDownloadFilenameByApp：下载文件名按 ?name= 的应用名，
// 非法字符与 CRLF 必须先清洗（防响应头注入），中文走 filename*=。
func TestSharePosterDownloadFilenameByApp(t *testing.T) {
	s := newSharePosterServer()
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/share/poster", s.sharePosterPost)
	mux.HandleFunc("GET /api/share/poster/{id}", s.sharePosterGet)

	cases := []struct {
		name      string
		wantAscii string
		wantFull  string
	}{
		{"ANI-RSS", `filename="moo-ANI-RSS.png"`, "moo-ANI-RSS.png"},
		{"a/b:c*d?e", `filename="moo-a-b-c-d-e.png"`, "moo-a-b-c-d-e.png"},
		// 0.6.652 P2-4：空白与非法字符同一规则（连续合并），与前端 moo-A-B.jpg 对齐
		{"A B", `filename="moo-A-B.png"`, "moo-A-B.png"},
		// 0.6.652 P2-新-2：NBSP(U+00A0) / 全角空格(U+3000) 也必须并入 '-'（与 JS \s 对齐）
		{"测试\u3000应用", `filename="moo-app.png"`, "moo-%E6%B5%8B%E8%AF%95-%E5%BA%94%E7%94%A8.png"},
		{"a\u00a0b", `filename="moo-a-b.png"`, "moo-a-b.png"},
		// 首尾点与连字符一起 trim（与前端 ^[-.]+|[-.]+$ 对齐）
		{" .a. ", `filename="moo-a.png"`, "moo-a.png"},
		{"测试应用", `filename="moo-app.png"`, "moo-%E6%B5%8B%E8%AF%95%E5%BA%94%E7%94%A8.png"},
		{"bad\r\nX-Injected: 1", `X-Injected`, ""},
	}
	for _, c := range cases {
		u := sharePosterUpload(t, mux) + "?download=1&name=" + url.QueryEscape(c.name)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest("GET", u, nil))
		cd := rec.Header().Get("Content-Disposition")
		if !strings.Contains(cd, "attachment") || !strings.Contains(cd, c.wantAscii) {
			t.Fatalf("%q disposition = %q", c.name, cd)
		}
		if c.wantFull != "" && !strings.Contains(cd, "filename*=UTF-8''"+c.wantFull) {
			t.Fatalf("%q filename* missing: %q", c.name, cd)
		}
		if strings.ContainsAny(cd, "\r\n") {
			t.Fatalf("%q header injection: %q", c.name, cd)
		}
	}
}

func TestSharePosterUploadBase64JSON(t *testing.T) {
	s := newSharePosterServer()
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/share/poster", s.sharePosterPost)
	mux.HandleFunc("GET /api/share/poster/{id}", s.sharePosterGet)

	payload := map[string]string{"b64": base64.StdEncoding.EncodeToString(sharePosterPNG)}
	raw, _ := json.Marshal(payload)
	req := httptest.NewRequest("POST", "/api/share/poster", bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("base64 upload status = %d body=%s", rec.Code, rec.Body.String())
	}
	var got struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || got.ID == "" {
		t.Fatalf("bad json resp: %s", rec.Body.String())
	}
	get := httptest.NewRequest("GET", "/api/share/poster/"+got.ID+".png", nil)
	grec := httptest.NewRecorder()
	mux.ServeHTTP(grec, get)
	if grec.Code != http.StatusOK || !bytes.Equal(grec.Body.Bytes(), sharePosterPNG) {
		t.Fatalf("GET after base64 upload: code=%d equal=%v", grec.Code, bytes.Equal(grec.Body.Bytes(), sharePosterPNG))
	}
}

// 0.6.652 P2-1：UA 节流表必须有界——1 万个不同 UA 之后仍 <= 512，且最新一条保留。
func TestShareUALogBounded(t *testing.T) {
	s := newSharePosterServer()
	for i := 0; i < 10000; i++ {
		s.shareUALog("get", "UA-Test/1."+strconv.Itoa(i))
	}
	s.sharePoster.mu.Lock()
	n := len(s.sharePoster.uaLog)
	_, newest := s.sharePoster.uaLog["get\x00"+sanitizeShareUA("UA-Test/1.9999")]
	s.sharePoster.mu.Unlock()
	if n > shareUALogMax {
		t.Fatalf("uaLog = %d, want <= %d", n, shareUALogMax)
	}
	if !newest {
		t.Fatalf("最新 UA 被淘汰，表不是按时间淘汰")
	}
}

// 0.6.652 P2-2：diag flags 里的换行不能落到日志行里（防伪造日志行），且必须限长。
func TestShareFlagsJSONSingleLine(t *testing.T) {
	got := shareFlagsJSON(map[string]any{"x": "line1\nline2", "y": "a\rb"})
	if strings.ContainsAny(got, "\r\n") {
		t.Fatalf("flags 含裸换行: %q", got)
	}
	if !strings.Contains(got, "line1") || !strings.Contains(got, "line2") {
		t.Fatalf("内容丢失: %q", got)
	}
	long := shareFlagsJSON(map[string]any{"p": strings.Repeat("x", 2000)})
	if len([]rune(long)) > 601 {
		t.Fatalf("flags 未限长: %d", len([]rune(long)))
	}
}

// 0.6.652 P2-新-1：TTL 回收不能只在表满时发生——写入时每 10 分钟顺带清一次过期项。
func TestShareUALogTTLSweptOnWrite(t *testing.T) {
	s := newSharePosterServer()
	old := time.Now().Add(-40 * time.Minute)
	s.sharePoster.uaLog = map[string]time.Time{
		"get\x00stale-1": old,
		"get\x00stale-2": old,
		"get\x00fresh":   time.Now().Add(-time.Minute),
	}
	s.shareUALog("get", "new-UA")
	s.sharePoster.mu.Lock()
	n := len(s.sharePoster.uaLog)
	_, staleAlive := s.sharePoster.uaLog["get\x00stale-1"]
	_, freshAlive := s.sharePoster.uaLog["get\x00fresh"]
	s.sharePoster.mu.Unlock()
	if n != 2 || staleAlive || !freshAlive {
		t.Fatalf("n=%d staleAlive=%v freshAlive=%v, want 2/false/true", n, staleAlive, freshAlive)
	}
}

// 0.6.652 P2-新-1：随机 UA 不能无限刷日志行——每分钟最多 shareUALogLinesPerMin 行。
func TestShareUALogLinesPerMinute(t *testing.T) {
	s := newSharePosterServer()
	var buf bytes.Buffer
	prev := log.Writer()
	log.SetOutput(&buf)
	defer log.SetOutput(prev)
	for i := 0; i < 100; i++ {
		s.shareUALog("get", "UA-Limit/"+strconv.Itoa(i))
	}
	if n := strings.Count(buf.String(), "[share] get ua="); n != shareUALogLinesPerMin {
		t.Fatalf("logged %d lines, want %d", n, shareUALogLinesPerMin)
	}
}
