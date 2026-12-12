package official

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

// 0.6.661：StoreDetail 必须把版本带到 app/detail 查询上。
// 面板/官方服务对已安装应用优先返回「已装包记录」（同 appName、版本为已装版本），
// 不带 version 会把官方卡身份串成已装包的发行者（magpie 实报）。
func TestStoreDetailSendsVersion_0661(t *testing.T) {
	var gotVersion string
	var gotAppName string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/ogh/ac/h/app-center/v1/app/detail" {
			http.NotFound(w, r)
			return
		}
		gotVersion = r.URL.Query().Get("version")
		gotAppName = r.URL.Query().Get("appName")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"code": 0,
			"data": map[string]any{
				"appName":  "magpie",
				"version":  "0.1.4409",
				"sourceID": "694",
				"appDetail": map[string]any{
					"distributor": "慕云兮",
					"desc":        "开源的本地模型网关（MIT）",
				},
			},
		})
	}))
	defer srv.Close()

	m := NewManagerWithBase(t.TempDir(), srv.URL)
	m.mu.Lock()
	m.session = &Session{AccessToken: "tok", ExpiresAt: 4102444800000}
	m.mu.Unlock()

	d, err := m.StoreDetail(context.Background(), "magpie", "0.1.4409")
	if err != nil {
		t.Fatalf("StoreDetail: %v", err)
	}
	if gotAppName != "magpie" || gotVersion != "0.1.4409" {
		t.Fatalf("查询参数不对: appName=%q version=%q", gotAppName, gotVersion)
	}
	if d["version"] != "0.1.4409" {
		t.Fatalf("返回版本不对: %v", d["version"])
	}
	ad, _ := d["appDetail"].(map[string]any)
	if ad == nil || ad["distributor"] != "慕云兮" {
		t.Fatalf("发行者不对: %+v", ad)
	}
}

// 不传版本时保持旧行为（不带 version 参数），避免影响既有调用方。
func TestStoreDetailOmitsEmptyVersion_0661(t *testing.T) {
	var hadVersion bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, hadVersion = r.URL.Query()["version"]
		_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": map[string]any{"appName": "x"}})
	}))
	defer srv.Close()

	m := NewManagerWithBase(t.TempDir(), srv.URL)
	m.mu.Lock()
	m.session = &Session{AccessToken: "tok", ExpiresAt: 4102444800000}
	m.mu.Unlock()

	if _, err := m.StoreDetail(context.Background(), "x", "  "); err != nil {
		t.Fatalf("StoreDetail: %v", err)
	}
	if hadVersion {
		t.Fatal("空版本不应带 version 参数")
	}
}
