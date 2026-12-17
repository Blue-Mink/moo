package api

// 0.6.685：卸载前只读依赖预检（纯提示，不自动停用任何应用）。
//
// FnDepot 0.9.1 的完整做法是「卸载前停用依赖方 + 事后提醒」；Moo 先落只读
// 部分：读取依赖方状态并在卸载弹窗里提示影响范围。任何失败都按空清单返回
//（fail-open），绝不阻断卸载弹窗或确认按钮。

import (
	"context"
	"net/http"
	"strings"

	"moo/internal/platform"
)

type uninstallImpactApp struct {
	AppName     string `json:"appname"`
	DisplayName string `json:"display_name"`
	Running     bool   `json:"running"`
}

type uninstallImpactResponse struct {
	Dependents []uninstallImpactApp `json:"dependents"`
}

func emptyUninstallImpact() uninstallImpactResponse {
	return uninstallImpactResponse{Dependents: []uninstallImpactApp{}}
}

func dependentIsRunning(status string) bool {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "running", "start", "starting":
		return true
	}
	return false
}

// uninstallImpactAppName 只认已装应用（daemon 规范名）；未装或查询失败返回
// ok=false，调用方直接按空清单 fail-open。复刻 daemonAppNameFor 的 EqualFold
// 语义，避免 case 差异导致预检落空。
func uninstallImpactAppName(ctx context.Context, key string) (string, bool) {
	bare := key
	if i := strings.Index(key, "@"); i > 0 {
		bare = key[:i]
	}
	installed, err := platform.ListInstalled(ctx)
	if err != nil {
		return "", false
	}
	for _, ia := range installed {
		if strings.EqualFold(ia.AppName, key) || strings.EqualFold(ia.AppName, bare) {
			return ia.AppName, true
		}
	}
	return "", false
}

func buildUninstallImpact(deps []platform.DepBlocker) uninstallImpactResponse {
	out := emptyUninstallImpact()
	for _, d := range deps {
		if d.AppName == "" {
			continue
		}
		name := d.DisplayName
		if name == "" {
			name = d.AppName
		}
		out.Dependents = append(out.Dependents, uninstallImpactApp{
			AppName:     d.AppName,
			DisplayName: name,
			Running:     dependentIsRunning(d.Status),
		})
	}
	return out
}

// appUninstallImpact GET /api/apps/{key}/uninstall-impact
func (s *Server) appUninstallImpact(w http.ResponseWriter, r *http.Request) {
	// 依赖方运行状态随时变化，禁用缓存，避免弹窗看到过期名单。
	w.Header().Set("Cache-Control", "no-store")
	appName, ok := uninstallImpactAppName(r.Context(), r.PathValue("key"))
	if !ok {
		writeJSON(w, emptyUninstallImpact())
		return
	}
	deps, _, err := platform.DependentApps(r.Context(), appName)
	if err != nil {
		// fail-open：daemon 抖动/旧版本没有 stop/check 时保持原有卸载体验。
		writeJSON(w, emptyUninstallImpact())
		return
	}
	writeJSON(w, buildUninstallImpact(deps))
}
