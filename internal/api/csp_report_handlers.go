package api

import (
	"errors"
	"io"
	"net/http"
)

// cspReportPost POST /api/csp-report（0.6.686 后续批次 P1-3）。
// 浏览器（Report-Only CSP 的 report-uri）自动上报违规；无鉴权、只写内存：
// 16KiB 体上限 + Content-Type 白名单 + 每秒条数上限 + 字段脱敏截断。
// 成功一律 204（不因单条异常给浏览器制造重试风暴）。
func (s *Server) cspReportPost(w http.ResponseWriter, r *http.Request) {
	if !cspAcceptedReportType(r.Header.Get("Content-Type")) {
		writeErr(w, http.StatusUnsupportedMediaType, errors.New("不支持的上报内容类型"))
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, cspReportMaxBody)
	raw, err := io.ReadAll(r.Body)
	if err != nil {
		var mbe *http.MaxBytesError
		if errors.As(err, &mbe) {
			writeErr(w, http.StatusRequestEntityTooLarge, errors.New("上报体过大"))
			return
		}
		writeErr(w, http.StatusBadRequest, errors.New("读取上报失败"))
		return
	}
	entries, err := parseCSPReportPayload(raw)
	if err != nil {
		writeErr(w, http.StatusBadRequest, errors.New("上报内容无法解析"))
		return
	}
	s.cspReporter.add(entries)
	w.WriteHeader(http.StatusNoContent)
}

// cspReportsGet GET /api/csp/reports（admin）：只读统计 + 最近违规（有界）。
func (s *Server) cspReportsGet(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	snap := s.cspReporter.snapshot()
	mode := "report-only"
	if s.cspEnforceEnabled() {
		mode = "enforce"
	}
	snap["mode"] = mode
	snap["report_endpoint"] = cspReportEndpoint(r)
	writeJSON(w, snap)
}
