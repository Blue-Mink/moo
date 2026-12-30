package api

// M1：自更新云端兜底（ESA /api/latest）单测。
// 只允许云端提供版本号/changelog；FPK/侧车 URL 必须由官方发布约定派生，
// 下载后仍走内嵌 minisign + sha256 fail-closed，不信任云端响应中的下载地址。

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"moo/internal/config"
)

func setCloudBase(u string) func() {
	old := selfUpdateCloudLatestURL
	selfUpdateCloudLatestURL = u
	return func() { selfUpdateCloudLatestURL = old }
}

func cloudPayloadJSON(tag, version, changelog, source string, stale bool) []byte {
	b, _ := json.Marshal(map[string]any{
		"ok": true, "app": "moo", "tag": tag, "version": version,
		"changelog": changelog, "source": source, "stale": stale,
	})
	return b
}

func TestDoProbeCloudFallback(t *testing.T) {
	suppressProbeNotify(t)
	var apiHits, webHits, cloudHits int32
	apiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&apiHits, 1)
		http.Error(w, "rate limited", http.StatusForbidden)
	}))
	defer apiSrv.Close()
	webSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&webHits, 1)
		http.NotFound(w, r)
	}))
	defer webSrv.Close()
	cloudSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&cloudHits, 1)
		if r.URL.Path != "/api/latest" {
			t.Errorf("cloud path = %q", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		// 故意放恶意下载 URL：客户端必须忽略，仍按官方约定派生三件套。
		_, _ = w.Write([]byte(`{"ok":true,"app":"moo","tag":"v8.8.8","version":"8.8.8",` +
			`"changelog":"- 云端日志\n- 第二条","source":"github","stale":false,` +
			`"x86":{"file":"evil.fpk","download_url":"https://evil.invalid/evil.fpk",` +
			`"sha256_url":"https://evil.invalid/evil.sha256","minisig_url":"https://evil.invalid/evil.minisig"}}`))
	}))
	defer cloudSrv.Close()
	restore := setProbeBases(apiSrv.URL, webSrv.URL, "https://should-not-be-called.invalid")
	defer restore()
	restoreCloud := setCloudBase(cloudSrv.URL + "/api/latest")
	defer restoreCloud()

	s := &Server{Cfg: config.Default()}
	tag, assetURL, asset, shaURL, msURL, body, rl, err := s.doProbe()
	if err != nil {
		t.Fatalf("doProbe (cloud fallback): %v", err)
	}
	suffix := selfUpdateArchSuffix()
	wantName := "moo_8.8.8" + suffix + ".fpk"
	wantURL := webSrv.URL + "/Blue-Mink/moo/releases/download/v8.8.8/" + wantName
	if tag != "8.8.8" || asset != wantName || body != "- 云端日志\n- 第二条" {
		t.Fatalf("tag/asset/body = %q/%q/%q", tag, asset, body)
	}
	if assetURL != wantURL || shaURL != wantURL+".sha256" || msURL != wantURL+".minisig" {
		t.Fatalf("asset/sha/minisig = %q / %q / %q, want %q 三件套", assetURL, shaURL, msURL, wantURL)
	}
	if strings.Contains(assetURL, "evil.invalid") {
		t.Fatalf("assetURL 采信了云端响应 URL: %s", assetURL)
	}
	if atomic.LoadInt32(&apiHits) != 1 || atomic.LoadInt32(&cloudHits) != 1 {
		t.Fatalf("hits api/cloud = %d/%d, want 1/1", apiHits, cloudHits)
	}
	if atomic.LoadInt32(&webHits) != 0 {
		t.Fatalf("webHits = %d, want 0 (cloud 成功时不应再打 web)", webHits)
	}
	if !rl.IsZero() {
		t.Fatalf("ratelimitUntil = %v, want zero", rl)
	}
}
func TestDoProbeCloudInvalidFallsThroughToWeb(t *testing.T) {
	suppressProbeNotify(t)
	cases := []struct {
		name string
		body string
	}{
		{"ok_false", `{"ok":false,"app":"moo","tag":"v9.9.9","version":"9.9.9"}`},
		{"wrong_app", `{"ok":true,"app":"mate","tag":"v9.9.9","version":"9.9.9"}`},
		{"stale", `{"ok":true,"app":"moo","tag":"v9.9.9","version":"9.9.9","source":"cache","stale":true}`},
		{"fallback_source", `{"ok":true,"app":"moo","tag":"v9.9.9","version":"9.9.9","source":"fallback","stale":false}`},
		{"mate_tag", `{"ok":true,"app":"moo","tag":"mate-v0.2.55","version":"0.2.55","source":"github"}`},
		{"tag_mismatch", `{"ok":true,"app":"moo","tag":"v9.9.9","version":"8.8.8","source":"github"}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var webHits, cloudHits int32
			apiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				http.Error(w, "boom", http.StatusInternalServerError)
			}))
			defer apiSrv.Close()
			webSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				atomic.AddInt32(&webHits, 1)
				http.Redirect(w, r, "/Blue-Mink/moo/releases/tag/v7.7.7", http.StatusFound)
			}))
			defer webSrv.Close()
			cloudSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				atomic.AddInt32(&cloudHits, 1)
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(tc.body))
			}))
			defer cloudSrv.Close()
			restore := setProbeBases(apiSrv.URL, webSrv.URL, "https://should-not-be-called.invalid")
			defer restore()
			restoreCloud := setCloudBase(cloudSrv.URL + "/api/latest")
			defer restoreCloud()

			s := &Server{Cfg: config.Default()}
			tag, _, _, _, _, _, _, err := s.doProbe()
			if err != nil {
				t.Fatalf("doProbe after invalid cloud: %v", err)
			}
			if tag != "7.7.7" {
				t.Fatalf("tag = %q, want web fallback 7.7.7", tag)
			}
			if atomic.LoadInt32(&cloudHits) != 1 || atomic.LoadInt32(&webHits) != 1 {
				t.Fatalf("cloud/web hits = %d/%d, want 1/1", cloudHits, webHits)
			}
		})
	}
}
func TestProbeCloudLatestValidation(t *testing.T) {
	s := &Server{Cfg: config.Default()}
	cases := []struct {
		name       string
		status     int
		body       []byte
		wantTag    string
		wantBody   string
		wantErrSub string
	}{
		{"success_min", 200, []byte(`{"ok":true,"app":"moo","tag":"v8.8.8","version":"8.8.8","source":"github"}`), "8.8.8", "", ""},
		{"success_body", 200, cloudPayloadJSON("v8.8.8", "8.8.8", "- 云端日志", "cache", false), "8.8.8", "- 云端日志", ""},
		{"malformed", 200, []byte(`{bad`), "", "", "云端兜底探测失败"},
		{"ok_false", 200, []byte(`{"ok":false}`), "", "", "ok=false"},
		{"wrong_app", 200, []byte(`{"ok":true,"app":"mate","tag":"v8.8.8","version":"8.8.8"}`), "", "", "app="},
		{"stale", 200, cloudPayloadJSON("v8.8.8", "8.8.8", "", "cache", true), "", "", "已过期"},
		{"fallback_source", 200, []byte(`{"ok":true,"app":"moo","tag":"v8.8.8","version":"8.8.8","source":"fallback"}`), "", "", "source="},
		{"mismatch", 200, []byte(`{"ok":true,"app":"moo","tag":"v8.8.8","version":"7.7.7"}`), "", "", "不一致"},
		{"mate_tag", 200, []byte(`{"ok":true,"app":"moo","tag":"mate-v0.2.55","version":"mate-v0.2.55"}`), "", "", "非 Moo"},
		{"http500", 500, []byte(`boom`), "", "", "HTTP 500"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(tc.status)
				_, _ = w.Write(tc.body)
			}))
			defer srv.Close()
			restore := setCloudBase(srv.URL + "/api/latest")
			defer restore()
			tag, body, err := s.probeCloudLatest()
			if tc.wantErrSub == "" {
				if err != nil || tag != tc.wantTag || body != tc.wantBody {
					t.Fatalf("tag/body/err = %q/%q/%v, want %q/%q/nil", tag, body, err, tc.wantTag, tc.wantBody)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.wantErrSub) {
				t.Fatalf("err = %v, want contains %q", err, tc.wantErrSub)
			}
		})
	}
}

func TestProbeCloudLatestDisabledForCustomEndpoint(t *testing.T) {
	var hits int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&hits, 1)
		_, _ = w.Write(cloudPayloadJSON("v8.8.8", "8.8.8", "", "github", false))
	}))
	defer srv.Close()
	restore := setCloudBase(srv.URL + "/api/latest")
	defer restore()
	s := &Server{Cfg: &config.Config{SelfUpdateBase: "http://192.0.2.10:3033", SelfUpdateRepo: "bluemink/moo"}}
	if _, _, err := s.probeCloudLatest(); err == nil || !strings.Contains(err.Error(), "自定义发布端点") {
		t.Fatalf("err = %v, want custom endpoint disabled", err)
	}
	if atomic.LoadInt32(&hits) != 0 {
		t.Fatalf("hits = %d, want 0 (custom endpoint must not call public cloud)", hits)
	}
}
