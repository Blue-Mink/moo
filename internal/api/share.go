package api

// 0.6.618 应用分享：详情页「分享」海报里的二维码由后端生成。
//
// 为什么放后端而不是前端引 qrcode 依赖：
//   - 前端包体零新增依赖（qrcode 库只进 Go 侧）；
//   - 生成结果可按 text+size 缓存，同一应用反复开分享弹窗不再重算；
//   - 后端可统一做入参约束（长度/尺寸），避免前端各自拼 URL。
//
// 约束：text ≤512 字节（GitHub 主页 + 应用名留足余量）、size 128~1024。
// 端点无副作用（纯图片生成），不挂鉴权：分享海报要在详情页即时渲染。

import (
	"net/http"
	"strconv"
	"strings"
	"sync"

	qrcode "github.com/skip2/go-qrcode"
)

const (
	shareQRMaxText = 512
	shareQRDefSize = 512
	shareQRMinSize = 128
	shareQRMaxSize = 1024
	// 缓存上限：一个应用一个 key，正常实例几百张卡也够用；超限整体清空重来。
	shareQRMaxEntries = 512
)

type shareQRCache struct {
	mu   sync.Mutex
	data map[string][]byte
}

func shareQRKey(text string, size int) string {
	return text + "\x00" + strconv.Itoa(size)
}

// shareQRGet 处理 GET /api/share/qr?text=<内容>&size=<边长>。
func (s *Server) shareQRGet(w http.ResponseWriter, r *http.Request) {
	// 0.6.622：只按 UA 节流记一行——手机端「分享弹窗有没有渲染出来」的唯一
	// 服务端线索（浏览器/飞牛 App 都会来取这张二维码）。
	s.shareUALog("qr", r.UserAgent())
	text := strings.TrimSpace(r.URL.Query().Get("text"))
	if text == "" {
		http.Error(w, "missing text", http.StatusBadRequest)
		return
	}
	if len(text) > shareQRMaxText {
		http.Error(w, "text too long", http.StatusBadRequest)
		return
	}
	size := shareQRDefSize
	if v := strings.TrimSpace(r.URL.Query().Get("size")); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < shareQRMinSize || n > shareQRMaxSize {
			http.Error(w, "bad size", http.StatusBadRequest)
			return
		}
		size = n
	}

	key := shareQRKey(text, size)
	c := &s.shareQR
	c.mu.Lock()
	if png, ok := c.data[key]; ok {
		c.mu.Unlock()
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("Cache-Control", "public, max-age=604800")
		_, _ = w.Write(png)
		return
	}
	c.mu.Unlock()

	png, err := qrcode.Encode(text, qrcode.Medium, size)
	if err != nil {
		http.Error(w, "encode failed", http.StatusInternalServerError)
		return
	}

	c.mu.Lock()
	if c.data == nil || len(c.data) >= shareQRMaxEntries {
		c.data = make(map[string][]byte, shareQRMaxEntries)
	}
	c.data[key] = png
	c.mu.Unlock()

	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "public, max-age=604800")
	_, _ = w.Write(png)
}
