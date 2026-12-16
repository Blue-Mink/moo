package official

// 0.6.670：官方云商店列表虚报 total（实测 total=1000、唯一应用 500，
// 后半段的页重放前面的条目）。StoreList 必须去重、并在「整页无新增」时
// 提前停止，否则源卡片 app_count 与应用列表数量口径不一致。

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
)

func newStoreListManager(t *testing.T, h http.HandlerFunc) *Manager {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	m := NewManagerWithBase(t.TempDir(), srv.URL)
	m.mu.Lock()
	m.session = &Session{AccessToken: "tok", ExpiresAt: 4102444800000}
	m.mu.Unlock()
	return m
}

func storeItems(from, count int) []map[string]any {
	out := make([]map[string]any, 0, count)
	for i := 0; i < count; i++ {
		n := from + i
		out = append(out, map[string]any{
			"appName": "app-" + strconv.Itoa(n),
			"name":    "App " + strconv.Itoa(n),
			"version": "1.0." + strconv.Itoa(n),
		})
	}
	return out
}

func serveStoreList(pages map[int][]map[string]any, total *int, calls *int) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/ogh/ac/h/app-center/v1/app/list" {
			http.NotFound(w, r)
			return
		}
		if calls != nil {
			(*calls)++
		}
		page, _ := strconv.Atoi(r.URL.Query().Get("page"))
		list := pages[page]
		t := len(list)
		if total != nil {
			t = *total
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"code": 0,
			"data": map[string]any{"page": page, "limit": 200, "total": t, "list": list},
		})
	}
}

// 虚报 total=1000：第 3 页开始重放第 1 页 → 只返回 400 条唯一，并在第 3 页停。
func TestStoreListDedupStopsOnReplayPage(t *testing.T) {
	pages := map[int][]map[string]any{
		1: storeItems(0, 200),
		2: storeItems(200, 200),
		3: storeItems(0, 200),
	}
	total := 1000
	calls := 0
	m := newStoreListManager(t, serveStoreList(pages, &total, &calls))
	got, err := m.StoreList(context.Background())
	if err != nil {
		t.Fatalf("StoreList: %v", err)
	}
	if len(got) != 400 {
		t.Fatalf("去重后应为 400，实际 %d", len(got))
	}
	if calls != 3 {
		t.Fatalf("应在第 3 页（整页重复）停止，实际请求 %d 页", calls)
	}
	seen := map[string]bool{}
	for _, a := range got {
		if seen[a.AppName] {
			t.Fatalf("重复条目未去重: %s", a.AppName)
		}
		seen[a.AppName] = true
	}
}

// 正常分页：3 页唯一、total=600 → 返回 600 并停止（不误伤正常数据）。
func TestStoreListNormalPaginationUnaffected(t *testing.T) {
	pages := map[int][]map[string]any{
		1: storeItems(0, 200),
		2: storeItems(200, 200),
		3: storeItems(400, 200),
	}
	total := 600
	calls := 0
	m := newStoreListManager(t, serveStoreList(pages, &total, &calls))
	got, err := m.StoreList(context.Background())
	if err != nil {
		t.Fatalf("StoreList: %v", err)
	}
	if len(got) != 600 {
		t.Fatalf("应为 600，实际 %d", len(got))
	}
	if calls != 3 {
		t.Fatalf("应在满足 total 后停止，实际请求 %d 页", calls)
	}
}

// 同名不同版本必须各自保留；同名同版本才去重。
func TestStoreListKeepsSameNameDifferentVersion(t *testing.T) {
	items := []map[string]any{
		{"appName": "x", "name": "X", "version": "1.0.0"},
		{"appName": "x", "name": "X", "version": "2.0.0"},
		{"appName": "x", "name": "X", "version": "2.0.0"},
	}
	pages := map[int][]map[string]any{1: items}
	total := 3
	m := newStoreListManager(t, serveStoreList(pages, &total, nil))
	got, err := m.StoreList(context.Background())
	if err != nil {
		t.Fatalf("StoreList: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("同名不同版本应保留 2 条，实际 %d", len(got))
	}
}
