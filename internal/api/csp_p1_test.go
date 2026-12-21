package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestCSPReportPostAndStatsP1(t *testing.T) {
	s := &Server{}
	post := func(ct, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/api/csp-report", strings.NewReader(body))
		if ct != "" {
			req.Header.Set("Content-Type", ct)
		}
		rec := httptest.NewRecorder()
		s.cspReportPost(rec, req)
		return rec
	}
	legacy := `{"csp-report":{"document-uri":"https://nas.example:5666/app/moo/apps/x?token=secret#f","effective-directive":"script-src-elem","blocked-uri":"https://cdn.example/x.js?k=v","source-file":"https://nas.example/app/moo/assets/a.js?token=secret","line-number":12,"column-number":3,"disposition":"report","script-sample":"alert(1)\n\u0000"}}`
	if rec := post("application/csp-report", legacy); rec.Code != http.StatusNoContent {
		t.Fatalf("legacy 上报应 204，实际 %d %s", rec.Code, rec.Body.String())
	}
	modern := `[{"type":"csp-violation","body":{"documentURL":"https://nas.example:5666/app/moo/","effectiveDirective":"img-src","blockedURL":"data:image/png;base64,AAAA","disposition":"report"}},{"type":"other","body":{"effectiveDirective":"ignored"}}]`
	if rec := post("application/reports+json", modern); rec.Code != http.StatusNoContent {
		t.Fatalf("modern 上报应 204，实际 %d", rec.Code)
	}
	if rec := post("text/plain", legacy); rec.Code != http.StatusUnsupportedMediaType {
		t.Errorf("非法 Content-Type 应 415，实际 %d", rec.Code)
	}
	if rec := post("application/csp-report", "{bad"); rec.Code != http.StatusBadRequest {
		t.Errorf("坏 JSON 应 400，实际 %d", rec.Code)
	}
	if rec := post("application/csp-report", `{"nope":1}`); rec.Code != http.StatusBadRequest {
		t.Errorf("缺 csp-report 应 400，实际 %d", rec.Code)
	}
	big := `{"csp-report":{"script-sample":"` + strings.Repeat("a", 17<<10) + `"}}`
	if rec := post("application/csp-report", big); rec.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("超 16KiB 应 413，实际 %d", rec.Code)
	}
	stats := httptest.NewRecorder()
	s.cspReportsGet(stats, httptest.NewRequest("GET", "/api/csp/reports", nil))
	if stats.Code != http.StatusOK {
		t.Fatalf("统计应 200，实际 %d", stats.Code)
	}
	body := stats.Body.String()
	for _, leak := range []string{"token=secret", "?k=v", "k=v", "\x00"} {
		if strings.Contains(body, leak) {
			t.Errorf("统计回显不应含敏感/控制字符 %q: %s", leak, body)
		}
	}
	var got struct {
		Total          int64            `json:"total"`
		ByDirective    map[string]int64 `json:"by_directive"`
		Recent         []cspReportEntry `json:"recent"`
		Mode           string           `json:"mode"`
		ReportEndpoint string           `json:"report_endpoint"`
	}
	if err := json.Unmarshal(stats.Body.Bytes(), &got); err != nil {
		t.Fatalf("统计 JSON: %v", err)
	}
	if got.Total != 2 || got.ByDirective["script-src-elem"] != 1 || got.ByDirective["img-src"] != 1 {
		t.Fatalf("统计不符: %+v", got)
	}
	if got.Mode != "report-only" || got.ReportEndpoint != "/api/csp-report" {
		t.Errorf("mode/endpoint 不符: %+v", got)
	}
	// 网关前缀经 context 带入内层 handler：report_endpoint 应带 /app/moo
	gwRec := httptest.NewRecorder()
	s.cspReportsGet(gwRec, cspPrefixedRequest(httptest.NewRequest("GET", GatewayPrefix+"/api/csp/reports", nil)))
	var gw struct {
		ReportEndpoint string `json:"report_endpoint"`
	}
	if err := json.Unmarshal(gwRec.Body.Bytes(), &gw); err != nil || gw.ReportEndpoint != GatewayPrefix+"/api/csp-report" {
		t.Errorf("网关前缀 report_endpoint 不符: %+v err=%v", gw, err)
	}
	if len(got.Recent) != 2 {
		t.Fatalf("recent 应有 2 条: %d", len(got.Recent))
	}
	if got.Recent[0].Document != "https://nas.example:5666/app/moo/apps/x" ||
		got.Recent[0].SourceFile != "https://nas.example/app/moo/assets/a.js" ||
		got.Recent[0].Disposition != "report" || got.Recent[0].Line != 12 {
		t.Errorf("legacy 归一化不符: %+v", got.Recent[0])
	}
	if strings.ContainsAny(got.Recent[0].Sample, "\n\x00") || got.Recent[0].Sample == "" {
		t.Errorf("sample 应清洗控制字符: %q", got.Recent[0].Sample)
	}
	if got.Recent[1].BlockedURI != "data:image/png;base64,AAAA" || got.Recent[1].Directive != "img-src" {
		t.Errorf("modern 归一化不符: %+v", got.Recent[1])
	}
}

func TestCSPReporterBoundsP1(t *testing.T) {
	// 环形缓冲 ≤100
	c := &cspReporter{}
	for i := 0; i < 130; i++ {
		c.mu.Lock()
		c.winSec = time.Now().Unix() + int64(i) + 1
		c.winCnt = 0
		c.mu.Unlock()
		c.add([]cspReportEntry{{Directive: "d"}})
	}
	if len(c.recent) != cspReportRingCap || c.total != 130 {
		t.Fatalf("环形缓冲/计数不符: recent=%d total=%d", len(c.recent), c.total)
	}
	// 单秒 150 条 → 收 100 丢 50
	c2 := &cspReporter{}
	batch := make([]cspReportEntry, 150)
	for i := range batch {
		batch[i] = cspReportEntry{Directive: "x"}
	}
	c2.add(batch)
	snap := c2.snapshot()
	if snap["total"].(int64) != cspReportRateSec || snap["dropped"].(int64) != 50 {
		t.Fatalf("限流不符: total=%v dropped=%v", snap["total"], snap["dropped"])
	}
	// 维度上界 60；超限归并/丢弃且 total+dropped 守恒
	c3 := &cspReporter{}
	for i := 0; i < 80; i++ {
		c3.mu.Lock()
		c3.winSec = time.Now().Unix() + int64(i) + 1
		c3.winCnt = 0
		c3.mu.Unlock()
		c3.add([]cspReportEntry{{Directive: "dir-" + strconv.Itoa(i)}})
	}
	if len(c3.byDir) > cspReportMaxDirs {
		t.Fatalf("by_directive 超上界: %d", len(c3.byDir))
	}
	if c3.total+c3.dropped != 80 {
		t.Fatalf("总量不守恒: total=%d dropped=%d", c3.total, c3.dropped)
	}
}
