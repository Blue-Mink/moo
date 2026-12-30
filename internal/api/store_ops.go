package api

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"moo/internal/config"
	"moo/internal/lang"
	"moo/internal/logagg"
	"moo/internal/netguard"
	"moo/internal/netx"
	"moo/internal/operation"
	"moo/internal/panel"
	"moo/internal/pipeline"
	"moo/internal/platform"
	"moo/internal/source"
	"moo/internal/task"
)

// appCenterDir 是飞牛应用中心程序目录（本地图标回退用）。
const appCenterDir = "/vol1/@appcenter"

// sysAppDir 是系统空间（root）应用目录（/var/apps，本地图标回退用）。
const sysAppDir = "/var/apps"

// resolveKey 把目录 key（appname 或 appname@源名）解析为源名 + 应用。
func (s *Server) resolveKey(key string) (string, *source.App, error) {
	a, err := s.Src.GetByKey(key)
	if err != nil {
		return "", nil, err
	}
	return a.Source, a, nil
}

// resolveInstallEntry（0.6.272）：跨源同宗更新（策略=同源/同宗）时，真正的
// 更新目标包在**同宗源**里——安装/下载条目必须跟随卡片上的
// UpdateFromSource，否则管线取规范源自己的（更旧）版本：版本交叉校验
// 报「并不比已安装的更新」而失败（手动更新 409 / 自动更新空转）。
// 返回实际安装源名+条目；同宗源条目已不存在（源被删/应用消失）时诚实报错。
// 卡片无 UpdateFromSource（strict / 自身源更新）时原样返回。
func (s *Server) resolveInstallEntry(key, srcName string, a *source.App) (string, *source.App, error) {
	if ai, ok := s.catalogByKey(key); ok && ai.UpdateFromSource != "" && ai.UpdateFromSource != srcName {
		sa := s.Src.Get(ai.UpdateFromSource, a.Name)
		if sa == nil || sa.DownloadURL == "" {
			return "", nil, fmt.Errorf("更新来源 %s 不可用（源已删除或应用不存在），请先刷新源", ai.UpdateFromSource)
		}
		return ai.UpdateFromSource, sa, nil
	}
	return srcName, a, nil
}

// daemonAppNameFor 解析 daemon 通道操作（启动/停用/卸载/暂停-继续）用的
// appname。源目录 key → 源应用的 appname；裸 key（自装 FPK / 系统自带
// 应用不在任何源目录里，如 fndepot/moo，卡片 key 就是 appname）→ 直接用
// key 本身（带 @源名 后缀时剥掉——源已删除的残留 key 也尽量还原 appname）。
// key 非法时不在此拦截：交给 daemon 报「应用不存在」，错误语义保持诚实。
// （停用按钮对自装应用恒 404「应用不存在: fndepot」的根因修复。）
//
// 0.6.208：daemon 以安装时的 appname 记账，与源 feed appname 大小写可能
// 不一致（daemon "Gitea" vs feed "gitea"）；已装应用的规范卡 key 恰是
// daemon appname。故已装条目优先按 EqualFold 解析出 daemon 名，避免把
// feed 名（大小写不同者）交给 daemon 导致启动/停用/卸载落空。
func (s *Server) daemonAppNameFor(ctx context.Context, key string) string {
	if s.isOfficialKey(key) {
		ai, _ := s.catalogByKey(key)
		return ai.AppName
	}
	bare := key
	if i := strings.Index(key, "@"); i > 0 {
		bare = key[:i]
	}
	if installed, err := platform.ListInstalled(ctx); err == nil {
		for _, ia := range installed {
			if strings.EqualFold(ia.AppName, key) || strings.EqualFold(ia.AppName, bare) {
				return ia.AppName
			}
		}
	}
	if _, a, err := s.resolveKey(key); err == nil {
		return a.Name
	}
	if i := strings.Index(key, "@"); i > 0 {
		return key[:i]
	}
	return key
}

// catalogByKey 从合并目录（含官方应用中心）按 key 查应用。
// 兼容两种 key 形态：精确 key；以及 appname@fnos-official（已装官方应用
// 的条目 key 是裸 appname，前端两种形态都可能出现）。
// catalogByKey 在目录里按 key 查找条目。目录只构建一次（buildCatalog
// 含已装状态合并，单次 ~50ms；此前每个回退分支各构建一次，panel-detail
// 一条请求最多触发 7 次 → 详情页「卡一下」的主因之一）。
func (s *Server) catalogByKey(key string) (AppInfo, bool) {
	// 0.6.269：目录语言——查表用（key 匹配与语言无关），统一按后台语言取。
	catalog := s.cachedCatalog(s.bgLang())
	return catalogByKeyIn(catalog, key)
}

// catalogByKeyIn 在已构建的目录切片里查找（调用方复用同一次构建结果）。
func catalogByKeyIn(catalog []AppInfo, key string) (AppInfo, bool) {
	for _, a := range catalog {
		if a.Key == key {
			return a, true
		}
	}
	if rest, ok := strings.CutSuffix(key, "@"+OfficialSourceID); ok {
		for _, a := range catalog {
			if a.AppName == rest && a.Source == OfficialSourceID {
				return a, true
			}
		}
	}
	// 裸 appname 回退：纯官方卡 Key 带 @fnos-official 后缀，但前端多处按
	// 裸 appname 请求（panel-detail 取 poster 等）。只认官方卡——社区重名
	// 条目 Source 不同，不会误命中。
	for _, a := range catalog {
		if a.AppName == key && a.Source == OfficialSourceID {
			return a, true
		}
	}
	return AppInfo{}, false
}

// officialCatalogByKey 只解析官方应用中心条目（0.6.350 F1）。
// 背景：社区源可能存在与官方应用同名的条目，其裸 key 恰好等于 appname
// （如社区源里的 1Panel），catalogByKeyIn 的「精确 key 优先」会先命中社区卡，
// 使 panel-detail 恒 404 并报「未连接」误导排查。本函数跳过非官方条目：
// 精确 key（官方）→ appname@fnos-official → 裸 appname（仅官方）。
func officialCatalogByKey(catalog []AppInfo, key string) (AppInfo, bool) {
	for _, a := range catalog {
		if a.Key == key && a.Source == OfficialSourceID {
			return a, true
		}
	}
	if rest, ok := strings.CutSuffix(key, "@"+OfficialSourceID); ok {
		for _, a := range catalog {
			if a.AppName == rest && a.Source == OfficialSourceID {
				return a, true
			}
		}
	}
	for _, a := range catalog {
		if a.AppName == key && a.Source == OfficialSourceID {
			return a, true
		}
	}
	return AppInfo{}, false
}

// isOfficialKey 目录条目是否走面板 cloud 通道。
// 0.6.255：官方源恒存在（不再以面板账号开关判定）。
func (s *Server) isOfficialKey(key string) bool {
	ai, ok := s.catalogByKey(key)
	return ok && ai.Source == OfficialSourceID
}

// appWizard GET /api/apps/{key}/wizard：官方应用走面板（先下载再取 install/info），
// FPK 应用暂存包后读取向导定义（不安装）。
func (s *Server) appWizard(w http.ResponseWriter, r *http.Request) {
	if s.isOfficialKey(r.PathValue("key")) {
		ai, _ := s.catalogByKey(r.PathValue("key"))
		s.panelWizard(w, r, ai.AppName)
		return
	}
	srcName, a, err := s.resolveKey(r.PathValue("key"))
	if err != nil {
		writeErr(w, http.StatusNotFound, err)
		return
	}
	// 远端下架黑名单（2026-11-22）：向导是把安装包**完整下载**到缓存目录的
	// 一步，必须与下载/安装同口径拦截（否则「先暂存再装」绕过动作闸）。
	if s.isBlacklisted(a.Name, srcName, a.Sha256) {
		writeJSON(w, addScopeFields(map[string]any{"appname": a.Name, "has_wizard": false, "error": s.blacklistBlockMessage(a.Name, srcName, a.Sha256)}, nil, nil))
		return
	}
	staged, err := s.Pipe.StageOnly(r.Context(), srcName, a.Name, nil)
	if err != nil {
		writeJSON(w, addScopeFields(map[string]any{"appname": a.Name, "has_wizard": false, "error": err.Error()}, nil, nil))
		return
	}
	wz, err := platform.FetchWizard(r.Context(), staged)
	if err != nil {
		writeJSON(w, addScopeFields(map[string]any{"appname": a.Name, "has_wizard": false, "error": err.Error()}, nil, nil))
		return
	}
	writeJSON(w, addScopeFields(map[string]any{
		"appname":           a.Name,
		"version":           staged.Version,
		"has_wizard":        wz.HasWizard,
		"content":           wz.Content,
		"install_volume_id": wz.InstallVolumeID,
	}, wz.APIScope, wz.OldAPIScope))
}

// appInstallSSE POST /api/apps/{key}/install?wizard=[{key,value}]&panel={volumeID}。
func (s *Server) appInstallSSE(w http.ResponseWriter, r *http.Request) {
	if s.isOfficialKey(r.PathValue("key")) {
		s.panelInstallSSE(w, r, "install")
		return
	}
	srcName, a, err := s.resolveKey(r.PathValue("key"))
	if err != nil {
		writeErr(w, http.StatusNotFound, err)
		return
	}
	// 远端下架黑名单（2026-11-22）：安装动作拦截（SSE step=error）。
	if s.blacklistGuardSSE(w, a.Name, srcName, a.Sha256) {
		return
	}
	wparams, werr := parseWizardQuery(r)
	if werr != nil {
		writeErr(w, http.StatusBadRequest, errors.New("wizard 参数解析失败: "+werr.Error()))
		return
	}
	allow, aerr := parseAllowUserAuthorizationPaths(r)
	if aerr != nil {
		writeErr(w, http.StatusBadRequest, aerr)
		return
	}
	params := platformWizardParams(wparams)
	f := sseStart(w)
	s.sseRunOp(r, w, f, "install", a.Name, func(ctx context.Context, progress func(string, float64)) error {
		return s.Pipe.InstallWithOptions(ctx, srcName, a.Name, pipeline.InstallOptions{
			Params: params, UserAccess: allow,
		}, progress)
	})
}

// appStageSSE POST /api/apps/{key}/stage：0.6.321r6 方案2「先下载、后弹安装向导」——
// FPK 下载+暂存作为独立操作推送 SSE 进度（完成后 GET /wizard 缓存命中毫秒级返回）。
// 进度刻度重映射（StageOnly 内部沿用安装管线刻度 5→35/8→9.2，独立展示需单调）：
// 下载段 5→35 → 5→90；缓存复用 → 95；暂存段 8→9.2 → 90→100。
func (s *Server) appStageSSE(w http.ResponseWriter, r *http.Request) {
	if s.isOfficialKey(r.PathValue("key")) {
		// 0.6.595：官方应用同样「先下载（进度可见、可取消）→ 再弹安装确认」。
		s.officialStageSSE(w, r)
		return
	}
	srcName, a, err := s.resolveKey(r.PathValue("key"))
	if err != nil {
		writeErr(w, http.StatusNotFound, err)
		return
	}
	// 远端下架黑名单（2026-11-22）：暂存（先下载后弹向导）同样拦截。
	if s.blacklistGuardSSE(w, a.Name, srcName, a.Sha256) {
		return
	}
	f := sseStart(w)
	s.sseRunOp(r, w, f, "stage", a.Name, func(ctx context.Context, progress func(string, float64)) error {
		remap := func(msg string, pct float64) {
			switch {
			case strings.Contains(msg, "下载安装包"):
				progress(msg, 5+(pct-5)*85/30)
			case msg == "复用已下载的安装包":
				progress("复用已下载的安装包", 88)
			case strings.Contains(msg, "暂存安装包"):
				progress(msg, 90+(pct-8)*10/1.2)
			default:
				progress(msg, pct)
			}
		}
		_, err := s.Pipe.StageOnly(ctx, srcName, a.Name, remap)
		return err
	})
}

// officialStageSSE POST /api/apps/{key}/stage 的官方分支（0.6.595）。
//
// 背景（用户 2026-11-30）：「飞牛官方的应用安装流程和社区应用的不一样 社区先走下载
// 再弹向导页面 飞牛官方先弹向导再走下载安装 这个也要修」。社区通道 0.6.321r6 起就是
// 「先下载（进度可见、可取消）→ 下载完再弹向导」，官方通道却仍是「先弹卷/依赖确认
// → 后端静默下载（最长 12 分钟）」——用户点完确认看不到任何进展，也没有取消入口。
//
// 本函数把官方下载拆成独立的 stage 操作：走 app-center daemon 的 cloud 下载通道
// （platform.DownloadCloud，与应用中心「下载」按钮同一路径），进度量程与社区 stage
// 对齐（5→90，社区是 5→90），下载完成后前端再拉 panel-detail 弹确认框。
//
// 已知限制：取消 SSE 只是断开前端监听，daemon 侧的下载任务**不会**被取消
// （平台没有暴露「取消下载任务」的 RPC）。包最终仍会落到应用中心下载目录，
// 下次安装/取向导直接复用（panelWizard 的快路径），不会重复下载。
func (s *Server) officialStageSSE(w http.ResponseWriter, r *http.Request) {
	ai, ok := s.catalogByKey(r.PathValue("key"))
	if !ok {
		writeErr(w, http.StatusNotFound, errors.New("官方目录里没有该应用（请点「立即检查」后重试）"))
		return
	}
	pa, err := s.panelApp(ai.AppName)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err)
		return
	}
	f := sseStart(w)
	s.sseRunOp(r, w, f, "stage", ai.AppName, func(ctx context.Context, progress func(string, float64)) error {
		_, err := platform.DownloadCloud(ctx, ai.AppName, pa.SourceID, pa.Version, s.panelDefaultVolume(), func(pct float64) {
			// daemon 的进度只在「运行中」上报（0~100）→ 重映射到总进度 5~90。
			progress(fmt.Sprintf("下载官方安装包… %d%%", int(pct)), 5+pct*85/100)
		})
		if err != nil {
			return err
		}
		// 收尾一条 90%：daemon 成功时不再上报进度，否则进度条会停在最后一次
		// 采样值（如 47%）就跳 done，观感上像「没下完」。
		progress("官方安装包已下载完成，等待安装确认…", 90)
		return nil
	})
}

// parseWizardQuery 解析 `?wizard=[{key,value}]`（安装与升级共用同一契约）。
// query 缺失返回 (nil, nil)。格式错误必须显式报错：此前官方通道静默吞掉
// 解析失败，用户会在「升级确认」里反复确认、永远升不上去（0.6.5xx 修复）。
func parseWizardQuery(r *http.Request) ([]panel.WizardParam, error) {
	qz := r.URL.Query().Get("wizard")
	if qz == "" {
		return nil, nil
	}
	var params []panel.WizardParam
	if err := jsonUnmarshal([]byte(qz), &params); err != nil {
		return nil, err
	}
	return params, nil
}

// parseAllowUserAuthorizationPaths 解析 ?allow_user_authorization_paths=true|false。
// 缺省返回 (nil, nil) = 调用方未给出 trim.file.userAccess 决策（不代授权）；
// 非法值必须显式报错（SSE 路径在启动流之前返回 HTTP 400）。
func parseAllowUserAuthorizationPaths(r *http.Request) (*bool, error) {
	raw := strings.TrimSpace(r.URL.Query().Get("allow_user_authorization_paths"))
	if raw == "" {
		return nil, nil
	}
	switch strings.ToLower(raw) {
	case "true":
		v := true
		return &v, nil
	case "false":
		v := false
		return &v, nil
	default:
		return nil, fmt.Errorf("allow_user_authorization_paths 参数非法（只支持 true/false）: %q", raw)
	}
}

// addScopeFields 为向导 JSON 响应拼上 api_scope / old_api_scope（空数组也给出）。
func addScopeFields(m map[string]any, apiScope, oldAPIScope []string) map[string]any {
	m["api_scope"] = platform.NormalizeScopes(apiScope)
	m["old_api_scope"] = platform.NormalizeScopes(oldAPIScope)
	return m
}

// panelInstallSSE 官方应用中心 cloud 安装/更新（SSE）。
func (s *Server) panelInstallSSE(w http.ResponseWriter, r *http.Request, opName string) {
	ai, _ := s.catalogByKey(r.PathValue("key"))
	wparams, err := parseWizardQuery(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, errors.New("wizard 参数解析失败: "+err.Error()))
		return
	}
	allow, aerr := parseAllowUserAuthorizationPaths(r)
	if aerr != nil {
		writeErr(w, http.StatusBadRequest, aerr)
		return
	}
	f := sseStart(w)
	pparams := parsePanelParams(r)
	// 0.6.547：?stop_deps=1 = 用户已确认「停用依赖方并重试」。
	// 停用依赖方与恢复都放进同一个升级操作里——关浏览器/SSE 中断也会恢复，
	// 不再依赖前端内存态（此前只在页面活着时才恢复）。
	stopDeps := opName == "update" && r.URL.Query().Get("stop_deps") == "1"
	s.sseRunOp(r, w, f, opName, ai.AppName, func(ctx context.Context, progress func(string, float64)) error {
		err := s.withUpgradeDeps(ctx, ai.AppName, stopDeps, progress, func() error {
			return s.runPanelInstall(ctx, ai.AppName, pparams, wparams, allow, progress)
		})
		if err == nil && s.InstalledMeta != nil {
			// 官方通道换装后重新由 manifest 归属（版本策略也会作废旧事实，这里主动清）。
			s.InstalledMeta.Forget(ai.AppName)
		}
		if err == nil && s.Attr != nil {
			// 官方通道安装/升级成功：平台账本为准，清掉旧的 Moo 安装账本，
			// 避免同版本换装后账本残留造成误归属（2026-12-11）。
			s.Attr.Forget(ai.AppName)
		}
		return err
	})
}

// platformWizardParams 把面板通道的向导参数转成平台通道的结构（字段一致，
// 两套类型各自属于 panel / platform 包，这里只做一次显式转换，避免出现
// 「官方通道解析一份、社区通道又内联解析一份」的双份契约）。
func platformWizardParams(in []panel.WizardParam) []platform.WizardParam {
	if len(in) == 0 {
		return nil
	}
	out := make([]platform.WizardParam, 0, len(in))
	for _, p := range in {
		out = append(out, platform.WizardParam{Key: p.Key, Value: p.Value})
	}
	return out
}

type updateRouteKind int

const (
	updateRouteCommunity updateRouteKind = iota
	updateRouteOfficial
	updateRouteBlocked
)

type installedUpdatePlan struct {
	route  updateRouteKind
	reason string
}

// planInstalledUpdate 把「卡片更新目标」和「点击更新实际动作」统一到同一
// 判定源（#46/#47 根因：卡片可更新来自平台 upgradeInfo/规范卡合并，点更新
// 却只拿社区源条目版本比较 → 409）。
//
//   - appcenter 跟踪的应用：只认 daemon 权威；有可执行的平台目标（带 sourceID
//     且高于已装）走官方通道，否则不升级、明确提示去应用中心；
//   - 手动 FPK：平台目标只有在高于源目标/源无更新且带 sourceID 时才成为展示
//     目标，因此这种情况交官方通道；其余保留社区 FPK 更新；
//   - 源条目版本不高于已装且无可用平台目标：返回可执行提示（刷新源/去应用中心），
//     不再只给误导性的「没有可更新的更高版本」。
func planInstalledUpdate(ia platform.InstalledApp, sourceVersion string) installedUpdatePlan {
	platV, platOK := platformUpgradeTarget(ia)
	if platformUpdateAuthorityTracked(ia) {
		if platOK {
			return installedUpdatePlan{route: updateRouteOfficial}
		}
		return installedUpdatePlan{
			route: updateRouteBlocked,
			reason: fmt.Sprintf("该应用由飞牛应用中心管理更新，当前没有可用的官方升级目标，请到应用中心升级（已装 %s，源条目 %s）",
				ia.Version, sourceVersion),
		}
	}
	sourceNewer := compareVersions(sourceVersion, ia.Version) > 0
	if platOK && (!sourceNewer || compareVersions(platV, sourceVersion) > 0) {
		return installedUpdatePlan{route: updateRouteOfficial}
	}
	if sourceNewer {
		return installedUpdatePlan{route: updateRouteCommunity}
	}
	if ia.UpgradeInfo != nil && strings.TrimSpace(ia.UpgradeInfo.Version) != "" && strings.TrimSpace(ia.SourceID) == "" {
		return installedUpdatePlan{
			route: updateRouteBlocked,
			reason: fmt.Sprintf("飞牛应用中心显示有更高版本 %s，但平台未提供应用源 ID，无法通过 Moo 升级；请到应用中心升级（当前 %s）",
				strings.TrimSpace(ia.UpgradeInfo.Version), ia.Version),
		}
	}
	return installedUpdatePlan{
		route:  updateRouteBlocked,
		reason: fmt.Sprintf("没有可更新的更高版本（已装 %s，源条目 %s）；请刷新应用源后重试", ia.Version, sourceVersion),
	}
}

// appUpdateSSE POST /api/apps/{key}/update：官方应用走面板 cloud 通道，其余走 FPK 升级管线。
func (s *Server) appUpdateSSE(w http.ResponseWriter, r *http.Request) {
	if s.isOfficialKey(r.PathValue("key")) {
		s.panelInstallSSE(w, r, "update")
		return
	}
	srcName, a, err := s.resolveKey(r.PathValue("key"))
	if err != nil {
		// 0.6.667（FnDepot#30）：已装但不在任何启用源里的「裸卡片」——
		// 旧行为直接透传 ErrNotFound「应用不存在: X」，与事实相反（应用装
		// 着，只是没有源条目可用来更新）。给可执行提示，别再把用户引向
		// 「应用不存在」的错方向。
		bare := r.PathValue("key")
		if i := strings.Index(bare, "@"); i > 0 {
			bare = bare[:i]
		}
		if inst, ierr := platform.ListInstalled(r.Context()); ierr == nil {
			for _, ia := range inst {
				if strings.EqualFold(ia.AppName, bare) {
					writeErr(w, http.StatusConflict, fmt.Errorf("应用 %s 已安装，但当前启用的应用源里没有它的条目，Moo 无法从源更新它；请到「飞牛应用中心」更新，或先添加包含该应用的源后刷新", ia.AppName))
					return
				}
			}
		}
		writeErr(w, http.StatusNotFound, err)
		return
	}
	// 0.6.272：跨源同宗更新从同宗源安装（版本校验也随之用同宗源条目）
	srcName, a, err = s.resolveInstallEntry(r.PathValue("key"), srcName, a)
	if err != nil {
		writeErr(w, http.StatusConflict, err)
		return
	}
	// 远端下架黑名单（2026-11-22）：更新动作拦截（含跨源同宗更新目标）。
	if s.blacklistGuardSSE(w, a.Name, srcName, a.Sha256) {
		return
	}
	installed, _ := platform.ListInstalled(r.Context())
	// 0.6.208：daemon appname 与源 feed appname 大小写可能不一致
	//（daemon "Gitea" vs feed "gitea"），按 EqualFold 匹配，
	// 否则已装应用会被误判「尚未安装」。
	found := false
	for _, ia := range installed {
		if strings.EqualFold(ia.AppName, a.Name) {
			found = true
			plan := planInstalledUpdate(ia, a.Version)
			switch plan.route {
			case updateRouteOfficial:
				// 卡片展示目标是平台/官方升级（applyPlatformUpgrades /
				// applyPlatformUpdateAuthority 写入），点击必须走官方通道；
				// 继续走社区 FPK 会拿源条目版本比较并误报 409。
				s.panelInstallSSE(w, r, "update")
				return
			case updateRouteBlocked:
				// 目录展示与动作判定不一致时（旧缓存/平台目标无 sourceID），
				// 顺手失效目录缓存，避免前端 reload 后仍看到假更新徽章。
				s.invalidateCatalog()
				writeErr(w, http.StatusConflict, errors.New(plan.reason))
				return
			}
			// updateRouteCommunity：源条目版本高于已装，走 FPK 升级管线
			break
		}
	}
	if !found {
		writeErr(w, http.StatusNotFound, errors.New("应用尚未安装"))
		return
	}
	// 0.6.574（复核 B-UPDATE-CHANNEL-10371）：先探「平台是否允许 FPK 升级通道」。
	// 已由官方应用中心安装的应用，平台对 packageType=fpk 的 update/info 恒回
	// 10371；原流程要先下载整包、到「读取安装向导」才失败，用户只看到裸码。
	// 这里只拦 10371，探测本身失败一律放行（不挡住正常升级）。
	if err := platform.ProbeFPKUpgrade(r.Context(), a.Name, a.Version); err != nil {
		writeErr(w, http.StatusConflict, err)
		return
	}
	// 0.6.542/0.6.545：社区源升级同样支持「升级确认」——前端收到 wizard_required
	// 细节后弹窗收集参数，再带 ?wizard=[{key,value}] 重入本端点。
	// 与官方 cloud 通道共用 parseWizardQuery（只留一份解析/报错契约）。
	wparams, werr := parseWizardQuery(r)
	if werr != nil {
		writeErr(w, http.StatusBadRequest, errors.New("wizard 参数解析失败: "+werr.Error()))
		return
	}
	allow, aerr := parseAllowUserAuthorizationPaths(r)
	if aerr != nil {
		writeErr(w, http.StatusBadRequest, aerr)
		return
	}
	params := platformWizardParams(wparams)
	f := sseStart(w)
	stopDeps := r.URL.Query().Get("stop_deps") == "1"
	s.sseRunOp(r, w, f, "update", a.Name, func(ctx context.Context, progress func(string, float64)) error {
		return s.withUpgradeDeps(ctx, a.Name, stopDeps, progress, func() error {
			return s.Pipe.InstallWithOptions(ctx, srcName, a.Name, pipeline.InstallOptions{
				Params: params, UserAccess: allow,
			}, progress)
		})
	})
}

// appUninstallSSE POST /api/apps/{key}/uninstall?delete_data=1。
//
// 0.6.615（用户令）：卸载在前端弹窗里二选一 —— 保留数据（默认）/ 删除数据。
// 平台卸载向导的 wizard_delete_data 由 platform.Uninstall 按 deleteData 组装，
// 这里只负责把用户的选择如实透传，不替用户做决定。
func (s *Server) appUninstallSSE(w http.ResponseWriter, r *http.Request) {
	appName := s.daemonAppNameFor(r.Context(), r.PathValue("key"))
	del, err := uninstallDeleteData(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	f := sseStart(w)
	s.sseRunOp(r, w, f, "uninstall", appName, func(ctx context.Context, progress func(string, float64)) error {
		err := s.Pipe.Uninstall(ctx, appName, del, progress)
		if err == nil && s.InstalledMeta != nil {
			// 卸载成功后清掉已装事实：换装来源不同时不能让旧 manifest 作者残留。
			s.InstalledMeta.Forget(appName)
		}
		return err
	})
}

// uninstallDeleteData 解析 ?delete_data= 的取值。
// 缺省（空）= false（保留数据）；只接受 strconv.ParseBool 认的写法（1/0/true/false 等）。
// 拼错的值一律 400：宁可让用户重选，也不能把「2」「yes」猜成删除或保留。
func uninstallDeleteData(r *http.Request) (bool, error) {
	raw := strings.TrimSpace(r.URL.Query().Get("delete_data"))
	if raw == "" {
		return false, nil
	}
	v, err := strconv.ParseBool(raw)
	if err != nil {
		return false, fmt.Errorf("delete_data 只接受 1/0/true/false，收到 %q", raw)
	}
	return v, nil
}

// appDownloadTaskSSE POST /api/apps/{key}/download-task：FPK 应用后台下载到缓存目录；
// 官方应用走面板 cloud 下载（落到面板下载目录），完成后把 .fpk 复制进
// moo 下载缓存（设置页「FPK 下载目录」列表/删除/直接安装同一套）。
func (s *Server) appDownloadTaskSSE(w http.ResponseWriter, r *http.Request) {
	if s.isOfficialKey(r.PathValue("key")) {
		ai, _ := s.catalogByKey(r.PathValue("key"))
		f := sseStart(w)
		sseRunOpDownload := func(ctx context.Context, progress func(string, float64)) error {
			// 0.6.347：官方云下载同样占 daemon 通道，需过平台闸门
			if s.Pipe != nil && s.Pipe.Gate != nil {
				release, err := s.Pipe.Gate.Acquire(ctx, func(pos int) {
					progress(fmt.Sprintf("等待平台通道空闲（前面还有 %d 个任务）…", pos), 1)
				})
				if err != nil {
					return err
				}
				defer release()
			}
			// 0.6.261：不再按 app_type 拦截——TPK 型官方应用（原生/docker）
			// 下载产物是目录，由 copyOfficialFpk 重打包为标准 FPK；真正无法
			// 产包的应用由 daemon 下载环节给出诚实报错。
			pa, err := s.panelApp(ai.AppName)
			if err != nil {
				return err
			}
			ver := pa.Version
			// 已装官方应用：目录版本可能滞后于平台可升级版本（实测
			// trim.preview 目录 0.1.16 vs 目标 0.2.4），下载目标取高者。
			if ia, err := platform.SingleInstalled(ctx, ai.AppName); err == nil && ia != nil &&
				ia.UpgradeInfo != nil && ia.UpgradeInfo.Version != "" &&
				compareVersions(ia.UpgradeInfo.Version, ver) > 0 {
				ver = ia.UpgradeInfo.Version
			}
			// 0.6.261：daemon unix socket 免登录通道（与应用中心 UI「下载」
			// 同一路径，不触发任何面板登录、不受面板限流影响）；下载过程
			// 回报进度。sourceID 由统一目录入口提供，OAuth/面板账号两通道
			// 均可用（底层同一 app/list API）。
			pth, err := platform.DownloadCloud(ctx, ai.AppName, pa.SourceID, ver, s.panelDefaultVolume(),
				func(pct float64) {
					progress(fmt.Sprintf("官方云下载中 %d%%", int(pct)), pct)
				})
			if err != nil {
				return err
			}
			progress("官方下载完成，存入 FPK 下载目录…", 90)
			return s.copyOfficialFpk(ai.AppName, ver, pth, progress)
		}
		s.sseRunOp(r, w, f, "download", ai.AppName, sseRunOpDownload)
		return
	}
	srcName, a, err := s.resolveKey(r.PathValue("key"))
	if err != nil {
		writeErr(w, http.StatusNotFound, err)
		return
	}
	// 0.6.272：跨源同宗更新下载同宗源的包（DownloadURL/大小/sha 跟随）
	if srcName, a, err = s.resolveInstallEntry(r.PathValue("key"), srcName, a); err != nil {
		writeErr(w, http.StatusConflict, err)
		return
	}
	// 远端下架黑名单（2026-11-22）：后台下载到缓存目录也是分发通道，同样拦截
	// （否则「先下载任务、再从 FPK 目录直接安装」可绕过安装闸）。
	if s.blacklistGuardSSE(w, a.Name, srcName, a.Sha256) {
		return
	}
	if a.DownloadURL == "" {
		writeErr(w, http.StatusBadRequest, errors.New("该应用没有下载链接"))
		return
	}
	// A3 缓存复用：成品已完整（无 aria2 续传残留、大小已知时匹配）则跳过下载
	fileName := a.Name + ".fpk"
	sizeCands := task.ParseSizeMB(a.SizeMB)
	// 0.6.326z3：条目已归一的字节值优先——源把字节数写进 MB 槽位时
	// ParseSizeMB 会算出天文数字（fnmusic-ext：27257554 → 2.7e13 字节），
	// 使缓存判定永不命中、下载任务总量显示离谱。
	if a.SizeBytes > 0 {
		sizeCands = append([]int64{a.SizeBytes}, sizeCands...)
	}
	sizeBytes := int64(0)
	if len(sizeCands) > 0 {
		sizeBytes = sizeCands[0]
	}
	if _, ok := s.Tasks.Cached(fileName, sizeCands...); ok {
		f := sseStart(w)
		sseSend(w, f, map[string]any{"step": "done", "message": "安装包已缓存，跳过下载"})
		return
	}
	f := sseStart(w)
	// 0.6.589：先落来源侧车，供「已下载 FPK」列表显示真实来源
	writeDownloadMeta(filepath.Join(s.Tasks.DownloadDir(), fileName), a.Name, a.Source)
	t, err := s.Tasks.Start(a.Source, a.Name, s.FpkCandidates(a), fileName, sizeBytes, a.Sha256)
	if err != nil {
		sseSend(w, f, map[string]any{"step": "error", "error": err.Error()})
		return
	}
	s.streamDownloadTask(r, w, f, t)
}

// copyOfficialFpk 把官方 cloud 下载完成的产物存入 moo 下载缓存目录
// （与社区源同一目录：设置页「FPK 下载目录」可列表/删除/直接安装）。
// 产物两种形态：.fpk 文件直接复制；TPK 目录（原生/docker 型官方应用，
// 布局 = manifest + app.tgz + cmd/ + config/ + wizard/ + ICON*）重打包为
// 标准 FPK（0.6.261：生命周期脚本/向导全保留，保真度高于旧的
// 「没有 FPK 安装包」拦截）。
func (s *Server) copyOfficialFpk(appName, version, srcPath string, progress func(string, float64)) error {
	if srcPath == "" {
		return errors.New("官方下载完成但未返回安装包路径")
	}
	fi, err := os.Stat(srcPath)
	if err != nil {
		return fmt.Errorf("官方下载完成后安装包不存在: %w", err)
	}
	if fi.IsDir() {
		name := appName + "-" + version + ".fpk"
		dst := filepath.Join(s.Tasks.DownloadDir(), name)
		if err := repackTpkDirToFpk(srcPath, dst); err != nil {
			return fmt.Errorf("官方 TPK 包重打包失败: %w", err)
		}
		writeDownloadMeta(dst, appName, OfficialSourceID)
		progress(fmt.Sprintf("已存入 FPK 下载目录: %s", name), 100)
		return nil
	}
	name := filepath.Base(srcPath)
	if !strings.HasSuffix(strings.ToLower(name), ".fpk") {
		name = appName + "-" + version + ".fpk"
	}
	data, err := os.ReadFile(srcPath)
	if err != nil {
		return fmt.Errorf("读取安装包失败: %w", err)
	}
	dst := filepath.Join(s.Tasks.DownloadDir(), name)
	if err := os.WriteFile(dst, data, 0o644); err != nil {
		return fmt.Errorf("保存安装包失败: %w", err)
	}
	writeDownloadMeta(dst, appName, OfficialSourceID)
	progress(fmt.Sprintf("已存入 FPK 下载目录: %s", name), 100)
	return nil
}

// FpkCandidates 生成 GitHub 托管 FPK 的候选 URL 顺序（手选优先、直连兜底）：
// 手选镜像（未失效）排首位 + 吞吐测速最快的健康镜像补位（共 3 个）；
// 手选源失效时自动切到智能优选；custom 排首位；direct = 仅直连。
// 非 GitHub 链接（自建/CDN）原样返回。
func (s *Server) FpkCandidates(a *source.App) []string {
	base := a.DownloadURL
	if base == "" {
		return nil
	}
	// 2026-11-21（FnDepot#24）：不再以「host != github.com」一刀切。
	// 下载地址可能已被镜像前缀固化（https://cdn.gh-proxy.org/https://raw...），
	// 或本身就是 raw.githubusercontent.com 直链 —— 两者都应展开多候选。
	if !isAccelerableURL(mirrorInner(base)) {
		return buildFPKCandidates(base, nil)
	}
	if s.cfg() != nil && s.cfg().Mirror == "direct" {
		// 强制直连：不展开镜像，也不触达镜像清单（省掉一次无谓的清单刷新）。
		return buildFPKCandidates(base, nil)
	}
	s.applyMirrorProbeFlags()
	s.Mirrors.ensureFresh(false)
	urlByKey := map[string]string{}
	for _, opt := range config.GitHubMirrorOptions() {
		urlByKey[opt.Key] = opt.URL
	}
	// 手选优先：手动指定源（未失效）排首位，其后按吞吐优选序，共取 3 个，直连兜底
	var prefixes []string
	for _, k := range s.ghOrderedKeys() {
		if len(prefixes) >= 3 {
			break
		}
		if k == "custom" {
			if s.cfg().CustomGitHubMirror != "" {
				prefixes = append(prefixes, ensureTrailingSlash(s.cfg().CustomGitHubMirror))
			}
			continue
		}
		if p, ok := urlByKey[k]; ok && p != "" {
			prefixes = append(prefixes, p)
		}
	}
	// 选中的 key 可能已被下架（2026-11-22 清理死源），而冷启动尚无测速数据时
	// ghOrderedKeys 会返回空 —— 绝不能因此退化成「只有一条直连候选」。
	// 按清单健康序补足前 3 个镜像（buildFPKCandidates 内部会去重）。
	prefixes = fillMirrorPrefixes(prefixes, 3)
	out := buildFPKCandidates(base, prefixes)
	// P0-1（2026-11-21 FnDepot#24）：可加速地址在非「强制直连」时必须有镜像覆盖，
	// 只有一条候选意味着展开失效（历史上必然 100% 失败）。运行期留一条聚合告警，
	// 让下次回归在日志里现身，而不是等用户报障。
	forceDirect := s.cfg() != nil && s.cfg().Mirror == "direct"
	if mirrorCoverageGap(len(prefixes), len(out), isAccelerableURL(mirrorInner(base)), forceDirect) {
		logagg.Default.Record("dl", "fpkcand", "候选覆盖不足 [%s] %s: prefixes=%d out=%d", a.Name, base, len(prefixes), len(out))
	}
	return out
}

// mirrorCoverageGap 判断候选覆盖是否不足（纯函数，便于单测）。
func mirrorCoverageGap(prefixes, out int, accelerable, forceDirect bool) bool {
	if !accelerable || forceDirect {
		return false
	}
	return prefixes == 0 || out < 2
}

// fillMirrorPrefixes 在候选前缀不足时按清单健康序补位（最多 limit 个）。
// 2026-11-22（FnDepot#24 回归加固）：下架某个手选源后，老配置里的 mirror key
// 会失效；冷启动无测速数据时 ghOrderedKeys 为空，旧实现只剩单条直连候选。
// 2026-11-22 批次⑤（P2-2）：有测速数据时按健康准入补位——
// fail/limited 的源不补，从未测过的源最多补 1 个（避免把一堆未验证的源塞进候选）。
// fail-open：过滤后一个都没补上（全新装机 / 健康数据异常 / 全部 fail）时按原逻辑
// 再补一轮，绝不退化成「只有直连候选」（P0-1 教训）。
func fillMirrorPrefixes(prefixes []string, limit int) []string {
	if len(prefixes) >= limit {
		return prefixes
	}
	if !config.GHMirrorHealthKnown() {
		return appendMirrorPrefixes(prefixes, limit, nil)
	}
	before := len(prefixes)
	untested := 0
	filled := appendMirrorPrefixes(prefixes, limit, func(opt config.MirrorOption) bool {
		switch config.GHMirrorHealth(opt.Key) {
		case "ok":
			return true
		case "":
			// 从未测过：最多补 1 个，其后不再补未测源。
			if untested >= 1 {
				return false
			}
			untested++
			return true
		default: // fail / limited
			return false
		}
	})
	if len(filled) == before {
		// fail-open：健康数据不可用或全部不达标，退回不过滤的清单补位。
		return appendMirrorPrefixes(prefixes, limit, nil)
	}
	return filled
}

// appendMirrorPrefixes 按清单健康序把镜像前缀补到 limit（自动去重）。
// allow 为 nil 表示不做健康准入。
func appendMirrorPrefixes(prefixes []string, limit int, allow func(config.MirrorOption) bool) []string {
	for _, opt := range config.GitHubMirrorOptionsHealthy() {
		if len(prefixes) >= limit {
			break
		}
		if opt.URL == "" {
			continue
		}
		dup := false
		for _, p := range prefixes {
			if p == opt.URL {
				dup = true
				break
			}
		}
		if dup {
			continue
		}
		if allow != nil && !allow(opt) {
			continue
		}
		prefixes = append(prefixes, opt.URL)
	}
	return prefixes
}

// buildFPKCandidates 把下载地址展开成候选列表（纯函数，便于单测）。
// 2026-11-21（FnDepot#24）：
//  1. 先脱镜像壳（<mirror>/<https://github.com|raw…> → 内层），否则死镜像会把
//     地址固化成只有一条候选，镜像一挂就 100% 失败；
//  2. 内层是可加速的 GitHub 主机时，按 prefixes 展开镜像候选，再追加内层直连；
//  3. 原地址（可能是仍存活的镜像壳）排最后兜底；全程去重。
func buildFPKCandidates(base string, prefixes []string) []string {
	base = strings.TrimSpace(base)
	if base == "" {
		return nil
	}
	inner := mirrorInner(base)
	out := make([]string, 0, len(prefixes)+2)
	if isAccelerableURL(inner) {
		for _, p := range prefixes {
			if p == "" {
				continue
			}
			out = appendCandUnique(out, p+inner)
		}
	}
	out = appendCandUnique(out, inner)
	out = appendCandUnique(out, base)
	return out
}

// mirrorInner 剥掉镜像前缀取内层地址；无壳时原样返回。
// 2026-11-21（FnDepot#24 实例测试发现的盲点）：不能只复用 unwrapMirrorURL——
// 那个函数白名单只认 raw.githubusercontent.com / github.com / jsDelivr（用于
// icon/readme 防误判）。下载地址的镜像壳内层可以是任意绝对 URL（例如第三方
// CDN），只认白名单会漏脱壳、又退化成单条候选。
func mirrorInner(base string) string {
	base = strings.TrimSpace(base)
	low := strings.ToLower(base)
	var rest string
	switch {
	case strings.HasPrefix(low, "https://"):
		rest = base[len("https://"):]
	case strings.HasPrefix(low, "http://"):
		rest = base[len("http://"):]
	default:
		return base
	}
	rl := strings.ToLower(rest)
	for _, marker := range []string{"/https://", "/http://"} {
		i := strings.Index(rl, marker)
		if i <= 0 {
			continue
		}
		inner := rest[i+1:]
		if u, err := url.Parse(inner); err == nil && u.Host != "" && (u.Scheme == "http" || u.Scheme == "https") {
			return inner
		}
	}
	return base
}

// isAccelerableURL 判断地址是否属于可被 GitHub 加速前缀代理的主机。
func isAccelerableURL(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" {
		return false
	}
	switch strings.ToLower(u.Host) {
	case "github.com", "raw.githubusercontent.com", "objects.githubusercontent.com", "codeload.github.com":
		return true
	}
	return false
}

// appendCandUnique 追加候选并去重（保持顺序）。
func appendCandUnique(list []string, u string) []string {
	for _, x := range list {
		if x == u {
			return list
		}
	}
	return append(list, u)
}

// ensureTrailingSlash 保证前缀以 / 结尾。
func ensureTrailingSlash(s string) string {
	if s == "" {
		return s
	}
	if s[len(s)-1] == '/' {
		return s
	}
	return s + "/"
}

// streamDownloadTask 轮询下载任务直至终态（download-task 与暂停/继续后恢复共用）。
func (s *Server) streamDownloadTask(r *http.Request, w http.ResponseWriter, f http.Flusher, t *task.Task) {
	for {
		select {
		case <-r.Context().Done():
			return
		case <-time.After(600 * time.Millisecond):
		}
		v := task.ViewOf(t)
		ev := map[string]any{
			"step":       "downloading", // 前端按此值更新进度
			"downloaded": v.Done,
			"total":      v.Size,
		}
		if v.Size > 0 {
			ev["progress"] = v.Percent
		}
		switch v.State {
		case task.StateDone:
			// 终态事件对齐满值：aria2 进度行有显示取整/尾行竞态，
			// 完成即 100%（真实字节数已由引擎落盘校验）。
			if v.Size > 0 {
				ev["downloaded"] = v.Size
				ev["progress"] = 100
			}
			ev["step"] = "done"
			ev["message"] = "下载完成"
			sseSend(w, f, ev)
			return
		case task.StateError:
			ev["step"] = "error"
			ev["error"] = v.Err
			sseSend(w, f, ev)
			return
		default:
			sseSend(w, f, ev)
		}
	}
}

// appTaskPause POST /api/apps/{key}/task/pause。
func (s *Server) appTaskPause(w http.ResponseWriter, r *http.Request) {
	appName := s.daemonAppNameFor(r.Context(), r.PathValue("key"))
	t := s.Tasks.FindByApp(appName)
	if t == nil {
		writeErr(w, http.StatusNotFound, errors.New("没有进行中的下载任务"))
		return
	}
	if err := s.Tasks.Pause(t.ID); err != nil {
		writeErr(w, http.StatusConflict, err)
		return
	}
	writeJSON(w, task.ViewOf(t))
}

// appTaskResume POST /api/apps/{key}/task/resume。
func (s *Server) appTaskResume(w http.ResponseWriter, r *http.Request) {
	appName := s.daemonAppNameFor(r.Context(), r.PathValue("key"))
	t := s.Tasks.FindByApp(appName)
	if t == nil {
		writeErr(w, http.StatusNotFound, errors.New("没有进行中的下载任务"))
		return
	}
	if err := s.Tasks.Resume(t.ID); err != nil {
		writeErr(w, http.StatusConflict, err)
		return
	}
	writeJSON(w, task.ViewOf(t))
}

// maxUpdateIgnored 忽略更新集合上限（防误操作膨胀，同收藏）。
const maxUpdateIgnored = 500

// ignoreUpdate PUT/DELETE /api/apps/{key}/ignore-update：加入/移出忽略更新
// 集合（幂等，0.6.181 起真实落库 config.UpdateIgnored，顺序 = 忽略先后）。
// 被忽略应用的更新信号在目录构建期统一抑制（HasUpdate=false +
// UpdateIgnored=true），更新角标/计数/自动更新/更新摘要通知自动排除；
// available_version 保留供发现页「忽略更新」列表展示旧→新版本。
func (s *Server) ignoreUpdate(w http.ResponseWriter, r *http.Request) {
	appName := strings.TrimSpace(s.daemonAppNameFor(r.Context(), r.PathValue("key")))
	if appName == "" {
		writeErr(w, http.StatusBadRequest, errors.New("无法解析应用标识"))
		return
	}
	add := r.Method == http.MethodPut
	ignored := s.cfg().UpdateIgnored[:0:0] // 重建切片，避免 alias 原底层数组
	found := false
	for _, n := range s.cfg().UpdateIgnored {
		if n == appName {
			found = true
			if add {
				ignored = append(ignored, n) // PUT 幂等：保留原位置
			}
			continue
		}
		ignored = append(ignored, n)
	}
	if add && !found {
		if len(ignored) >= maxUpdateIgnored {
			writeErr(w, http.StatusConflict, errors.New("忽略数量已达上限（500）"))
			return
		}
		ignored = append(ignored, appName)
	}
	if ignored == nil {
		ignored = []string{}
	}
	s.cfg().UpdateIgnored = ignored
	_ = s.cfg().Save(dataDirOf(s))
	s.invalidateCatalog() // 忽略态影响更新判定，旧缓存立即作废
	writeJSON(w, map[string]any{"ok": true, "ignored": ignored})
}

// maxHiddenApps 禁用应用集合上限（防误操作膨胀，同忽略更新/收藏）。
const maxHiddenApps = 500

// hideApp PUT/DELETE /api/apps/{key}/hide：应用级「禁用」（0.6.326 溯源批次）。
// PUT = 加入隐藏集合（幂等，顺序 = 禁用先后），DELETE = 恢复（幂等）。
//
// 语义（与「忽略更新」区分）：纯展示层屏蔽——列表/搜索/推荐不展示；
// 已安装的禁用卡仍在列表（前端按 user_hidden 过滤、「已安装」tab 保留，
// 保证可恢复）；详情按 key 仍可达（逃生门）。不改更新判定。
//
// key 原样存（不经过 daemonAppNameFor）：前端传的是卡片 key（appname@源名
// 或裸 appname），禁用粒度就是「那张卡」；构建期按 key 匹配、回落 appname。
func (s *Server) hideApp(w http.ResponseWriter, r *http.Request) {
	key := strings.TrimSpace(r.PathValue("key"))
	if key == "" {
		writeErr(w, http.StatusBadRequest, errors.New("无法解析应用标识"))
		return
	}
	add := r.Method == http.MethodPut
	hidden := s.cfg().HiddenApps[:0:0] // 重建切片，避免 alias 原底层数组
	found := false
	for _, k := range s.cfg().HiddenApps {
		if k == key {
			found = true
			if add {
				hidden = append(hidden, k) // PUT 幂等：保留原位置
			}
			continue
		}
		hidden = append(hidden, k)
	}
	if add && !found {
		if len(hidden) >= maxHiddenApps {
			writeErr(w, http.StatusConflict, errors.New("禁用数量已达上限（500）"))
			return
		}
		hidden = append(hidden, key)
	}
	if hidden == nil {
		hidden = []string{}
	}
	s.cfg().HiddenApps = hidden
	_ = s.cfg().Save(dataDirOf(s))
	s.invalidateCatalog() // 隐藏态影响列表下发，旧缓存立即作废
	writeJSON(w, map[string]any{"ok": true, "hidden": hidden})
}

// appStart / appStop。
func (s *Server) appStart(w http.ResponseWriter, r *http.Request) {
	s.appStartStop(w, r, true)
}

func (s *Server) appStop(w http.ResponseWriter, r *http.Request) {
	s.appStartStop(w, r, false)
}

func (s *Server) appStartStop(w http.ResponseWriter, r *http.Request, start bool) {
	appName := s.daemonAppNameFor(r.Context(), r.PathValue("key"))
	kind := "stop"
	fn := func(ctx context.Context, progress func(string, float64)) error {
		return s.Pipe.StopApp(ctx, appName, progress)
	}
	if start {
		kind = "start"
		fn = func(ctx context.Context, progress func(string, float64)) error {
			return s.Pipe.StartApp(ctx, appName, progress)
		}
	}
	op, err := s.Ops.Start(kind, appName, fn)
	if err != nil {
		writeErr(w, http.StatusConflict, err)
		return
	}
	// 轮询到终态后返回。
	// 注意：Queue 在操作完成时会清空 current，Current() 随后返回 nil——
	// 直接解引用 nil 会 panic 掐断连接（停用/启动按钮空响应事故，
	// 操作其实已执行但客户端收到网络错误并误报「失败」）。
	// 0.6.346：改为按 ID 查 Status（当前/排队/历史），并发提交时不会被
	// 别的应用的操作视图顶掉；排队中的启动/停用也在这里等同轮询。
	for op.State == operation.StateRunning || op.State == operation.StateQueued {
		select {
		case <-r.Context().Done():
			return
		case <-time.After(700 * time.Millisecond):
		}
		if cur := s.Ops.Status(op.ID); cur != nil {
			op = *cur
			continue
		}
		// 极端情况（历史被 20 条上限挤出）：按完成处理
		op.State = operation.StateDone
	}
	if op.State == operation.StateError {
		writeErr(w, http.StatusBadGateway, errors.New(orAnon(op.Err)))
		return
	}
	// 0.6.348：启停后真实运行态变了，目录与 /api/apps 响应体必须重建，
	// 否则列表仍显示旧状态（体缓存只在 invalidateCatalog 时失效）。
	s.invalidateCatalog()
	writeJSON(w, op)
}

// appPanelDetail 官方应用中心详情（描述/依赖/建议卷）；非官方应用未启用。
func (s *Server) appPanelDetail(w http.ResponseWriter, r *http.Request) {
	key := r.PathValue("key")
	// 目录走缓存：官方判定 + 条目解析 + panelDetail 同名依赖共用
	// （此前每次 buildCatalog ~50ms，isOfficialKey/catalogByKey 各自再
	// 构建会把本请求拖到 ~300ms——详情页「卡一下」的主因之一）。
	catalog := s.cachedCatalog(lang.From(r.Context()))
	ai, ok := officialCatalogByKey(catalog, key)
	// 0.6.255：官方源恒存在（纯 OAuth；未连接时 panelDetail 内部透传「未连接」）
	if !ok {
		// 0.6.350 F1：区分「未连接官方源」与「没有官方条目/同名社区卡不走官方通道」，
		// 避免已连接时仍报「尚未连接」把排查带偏。
		msg := "该应用没有官方应用中心条目（同名卡可能来自社区源，不走官方通道）"
		if s.Official != nil {
			if au, _ := s.Official.Status(time.Now())["authorized"].(bool); !au {
				msg = "官方应用中心尚未连接（未找到该应用的官方条目）"
			}
		}
		writeErr(w, http.StatusNotFound, errors.New(msg))
		return
	}
	s.panelDetail(w, r, ai.AppName, ai.LatestVersion, catalog)
}

// installedDetail GET /api/installed-detail?appname=X：
// 已安装但不在任何源里的应用（自装 FPK / 系统自带）目录条目没有元数据，
// 详情页靠面板 app/detail 补描述/开发者/截图（面板对已装应用同样有详情）。
// 官方目录应用优先走回填缓存（免一次面板往返）；都拿不到返回 404。
func (s *Server) installedDetail(w http.ResponseWriter, r *http.Request) {
	appName := r.URL.Query().Get("appname")
	if appName == "" {
		writeErr(w, http.StatusBadRequest, errors.New("appname 不能为空"))
		return
	}
	// 0.6.255：走 OAuth 包装的 detailFn（未连接时返回「未连接」错误）
	if s.Panel == nil {
		writeErr(w, http.StatusNotFound, errors.New("官方应用中心通道不可用，无法补全应用详情"))
		return
	}
	if d, ok := s.Panel.detailGet(appName, ""); ok &&
		(d.AppDetail.Desc != "" || d.AppDetail.Maintainer != "") {
		writeJSON(w, map[string]any{"app": d})
		return
	}
	detail, err := s.Panel.detailFn(r.Context(), appName, "")
	if err != nil || detail == nil {
		writeErr(w, http.StatusNotFound, err)
		return
	}
	writeJSON(w, map[string]any{"app": detail})
}

// appAsset GET /api/apps/{key}/asset?type=icon|readme|preview。
// icon 走后端代理（前端外部源图标统一经此端点）：应用声明的 icon_url →
// 源仓库布局候选 → 本机已装应用目录，全部失败 404（前端回退占位图）。
func (s *Server) appAsset(w http.ResponseWriter, r *http.Request) {
	kind := r.URL.Query().Get("type")
	key := r.PathValue("key")
	ai, inCatalog := s.catalogByKey(key)
	// 0.6.255：官方源恒存在（纯 OAuth；图标抓取失败时下方回退社区通道/占位图）
	officialCard := inCatalog && ai.Source == OfficialSourceID && s.Panel != nil

	switch kind {
	case "icon":
		iconCtx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
		defer cancel()
		if officialCard {
			// 官方卡：优先官方图标；官方通道失败/地址无效时回退社区通道。
			// 源徽章统一会把社区条目（Key 仍指向社区源）的 Source 改成官方，
			// 此时 IconURL 还是空的或社区相对路径——只走面板通道必 404，
			// 这正是「已装官方重名应用图标缺失」的根因。
			ictx, icancel := context.WithTimeout(iconCtx, 20*time.Second)
			// 0.6.200 缓存 key 带版本：官方应用升级后图标可能随包更新，
			// 不带版本时 24h 内存层会一直供旧图标
			iconVer := ai.InstalledVersion
			if iconVer == "" {
				iconVer = ai.LatestVersion
			}
			data, ctype, perr := s.Panel.panelIconFetch(ictx, key+"@"+iconVer, s.officialIconURL(ai))
			icancel()
			if perr == nil {
				writeIcon(w, data, ctype)
				return
			}
			if _, a, rerr := s.resolveKey(key); rerr == nil {
				if data, ctype, ierr := s.resolveIcon(iconCtx, a); ierr == nil {
					writeIcon(w, data, ctype)
					return
				}
			}
			// 本机已装应用的 UI 图标（bunjs/moo 等面板图标 404 或无源条目）
			if data, ok := localAppIcon(ai.AppName); ok {
				writeIcon(w, data, "image/png")
				return
			}
			writeErr(w, http.StatusNotFound, perr)
			return
		}
		_, a, err := s.resolveKey(key)
		if err != nil {
			// 裸 key（已装应用无对应源条目，如 moo/fndepot）→ 本机 UI 图标兜底
			if data, ok := localAppIcon(key); ok {
				writeIcon(w, data, "image/png")
				return
			}
			// 0.6.314 C：固定推荐快照图标——源被删/抓取失败后推荐卡详情
			// 仍完整渲染（内嵌 base64 图标，不依赖上游 URL 存活）。
			if snap := snapshotForKey(key); snap != nil {
				if data, ctype, iok := snap.Icon(); iok {
					writeIcon(w, data, ctype)
					return
				}
			}
			writeErr(w, http.StatusNotFound, err)
			return
		}
		data, ctype, ierr := s.resolveIcon(iconCtx, a)
		if ierr != nil {
			// 0.6.321 F3：图标错误响应挂短负缓存（B10 实锤：错误响应此前零
			// 缓存头 → React 重渲/切 tab 全量重请，放大 #3 风暴）：确定缺失
			// 300s / 瞬态 30s。仅本 handler；全局 writeErr 不动（API JSON 错
			// 误不可缓存）。
			var ie *iconFetchErr
			if errors.As(ierr, &ie) && ie.defMiss {
				w.Header().Set("Cache-Control", "public, max-age=300")
			} else {
				w.Header().Set("Cache-Control", "public, max-age=30")
			}
			writeErr(w, http.StatusNotFound, ierr)
			return
		}
		writeIcon(w, data, ctype)
	case "readme":
		// 官方卡（源徽章统一）也先走社区源 README——合并条目常带社区
		// readme_url，比面板 404 更实用；纯官方条目解析不到源即无 README
		var a *source.App
		if _, ra, rerr := s.resolveKey(key); rerr == nil {
			a = ra
		}
		if a != nil && a.ReadmeURL == "" {
			// 0.6.314 C：固定推荐快照优先（内嵌全文，源被删也能渲染）
			if snap := snapshotForKey(key); snap != nil {
				if md := snap.ReadmeText(); md != "" {
					w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
					_, _ = w.Write([]byte(md))
					return
				}
			}
			// 0.6.326：未声明 README 的条目惰性自动发现（<appname>/README.md）。
			s.proxyReadmeAuto(w, r, a)
			return
		}
		if a == nil {
			// 0.6.314 C：固定推荐快照 README（内嵌全文）——源被删后详情页
			// README 区仍完整渲染，不再 404。
			if snap := snapshotForKey(key); snap != nil {
				if md := snap.ReadmeText(); md != "" {
					w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
					_, _ = w.Write([]byte(md))
					return
				}
			}
			writeErr(w, http.StatusNotFound, errors.New("该应用没有 README"))
			return
		}
		s.proxyReadme(w, r, a.ReadmeURL)
	case "readme-img":
		// README 内嵌图片代理：社区 README 的图片大量指向 github.com /
		// raw.githubusercontent.com（国内浏览器直连慢/挂），前端把这类
		// src 改写到本端点，后端走镜像竞速 + 缓存取回（仅放行 github 系
		// host，其余拒绝——防 SSRF）。
		s.proxyReadmeImg(w, r)
	case "preview":
		idx, perr := strconv.Atoi(r.URL.Query().Get("index"))
		if perr != nil || idx < 0 {
			writeErr(w, http.StatusBadRequest, errors.New("preview index 无效"))
			return
		}
		// 优先 catalog 条目：官方合并卡的 Key 指向社区源条目，但预览可能
		// 是从别的同名源借来的（borrowOfficialPreviews）——source.App 里
		// 只有合并目标源自己的 preview_urls，会误判「没有预览图」。
		var urls []string
		if ai, ok := s.catalogByKey(key); ok {
			urls = ai.PreviewURLs
		}
		if len(urls) == 0 {
			if _, a, err := s.resolveKey(key); err == nil {
				urls = a.PreviewURLs
			}
		}
		if len(urls) == 0 {
			// 0.6.314 C：固定推荐快照预览（URL 直链，源删后上游仓库仍在，
			// 与实时条目同一代理路径）。
			if snap := snapshotForKey(key); snap != nil {
				urls = snap.PreviewURLs
			}
		}
		if idx >= len(urls) {
			writeErr(w, http.StatusNotFound, errors.New("该应用没有预览图"))
			return
		}
		s.proxyPreview(w, r, urls[idx])
	default:
		writeErr(w, http.StatusBadRequest, errors.New("type 必须是 icon、readme 或 preview"))
	}
}

// writeIcon 统一图标响应头（24h 浏览器缓存）。H-1（2026-12-21）：
// 忽略上游 Content-Type，按字节重新判定安全 MIME；SVG 追加 sandbox CSP；
// 非图片拒绝服务（不再把源数据声明的 xhtml/html 之类透传给浏览器）。
func writeIcon(w http.ResponseWriter, data []byte, _ string) {
	mime, ok := imageMimeFromBytes(data)
	if !ok {
		writeUnsupportedImage(w)
		return
	}
	setImageAssetHeaders(w, mime)
	w.Header().Set("Cache-Control", "public, max-age=86400")
	_, _ = w.Write(data)
}

func writeUnsupportedImage(w http.ResponseWriter) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	http.Error(w, "不支持的图片格式或内容无效", http.StatusUnsupportedMediaType)
}

// setImageAssetHeaders 统一资产图片响应头：安全 MIME + nosniff；
// SVG 强制 sandbox（直接打开也不能执行脚本/外链）。
func setImageAssetHeaders(w http.ResponseWriter, mime string) {
	w.Header().Set("Content-Type", mime)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if mime == "image/svg+xml" {
		w.Header().Add("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; sandbox")
	}
}

// imageMimeFromBytes 仅按内容字节派生安全图片 MIME（H-1）：不采信上游
// Content-Type；SVG 必须是 XML 根元素 <svg>（拒绝 <?xml 包装的 HTML）。
func imageMimeFromBytes(b []byte) (string, bool) {
	switch {
	case len(b) >= 4 && b[0] == 0x89 && b[1] == 'P' && b[2] == 'N' && b[3] == 'G':
		return "image/png", true
	case len(b) >= 3 && b[0] == 0xFF && b[1] == 0xD8 && b[2] == 0xFF:
		return "image/jpeg", true
	case len(b) >= 4 && b[0] == 'G' && b[1] == 'I' && b[2] == 'F' && b[3] == '8':
		return "image/gif", true
	case len(b) >= 12 && string(b[0:4]) == "RIFF" && string(b[8:12]) == "WEBP":
		return "image/webp", true
	case len(b) >= 2 && b[0] == 'B' && b[1] == 'M':
		return "image/bmp", true
	case len(b) >= 4 && b[0] == 0x00 && b[1] == 0x00 && b[2] == 0x01 && b[3] == 0x00:
		return "image/x-icon", true
	}
	if isSVGBytes(b) {
		return "image/svg+xml", true
	}
	return "", false
}

func isSVGBytes(b []byte) bool {
	t := bytes.TrimSpace(b)
	t = bytes.TrimPrefix(t, []byte{0xEF, 0xBB, 0xBF})
	if len(t) == 0 || t[0] != '<' {
		return false
	}
	limit := len(t)
	if limit > 4096 {
		limit = 4096
	}
	dec := xml.NewDecoder(bytes.NewReader(t[:limit]))
	for i := 0; i < 12; i++ {
		tok, err := dec.Token()
		if err != nil {
			return false
		}
		switch v := tok.(type) {
		case xml.StartElement:
			return strings.EqualFold(v.Name.Local, "svg")
		case xml.CharData:
			if len(bytes.TrimSpace(v)) > 0 {
				return false
			}
		default:
			// ProcInst / Directive / Comment 继续找根元素
		}
	}
	return false
}

// officialIconURL 给官方卡挑一个面板通道能用的图标地址：
// 纯官方条目（已装/官方目录）IconURL 本身是面板静态地址，直接用；
// 社区条目被源徽章统一后 IconURL 仍是社区地址——改用面板官方列表
// 里同名条目的 IconURL（权威）；都没有则退回原值让通道自己判错。
func (s *Server) officialIconURL(ai AppInfo) string {
	if u := strings.TrimSpace(ai.IconURL); u != "" &&
		(strings.HasPrefix(u, "/") || strings.Contains(u, "app-center-static")) {
		return u
	}
	if s.Panel != nil {
		if official, _ := s.Panel.Apps(context.Background()); len(official) > 0 {
			for _, oa := range official {
				if oa.AppName == ai.AppName && oa.IconURL != "" {
					return oa.IconURL
				}
			}
		}
	}
	return ai.IconURL
}

// upstreamClient GitHub 上游出网（readme/图标抓取，0.6.206 起带「科学加速」
// 代理：GitHub 域名走本机代理、镜像域名直连）。不设整体超时，由调用方 ctx 封顶。
var upstreamClient = netx.NewClient(0)

// readmeCandidateURLs 给 README 直链补候选：main↔master 分支互换、
// raw.githubusercontent → jsDelivr gh 变体（正确格式 gh/U/R@BRANCH/PATH——
// 旧的字符串直替会产生 gh/U/R/BRANCH/PATH，jsDelivr 301 弹回 raw，
// 候选等于绕回不稳定直链、纯浪费竞速槽位）、raw 直链附加最健康镜像
// （社区源 README 分支不统一，单链接一断详情页 README 整块失败）。
// normalizeReadmeURL 把 github.com blob/raw 页面归一化为 raw 直链：
// blob URL 抓到的是 GitHub HTML 页（整页塞进 README 区），不是 README
// 正文；相对图片补全也依赖这个 raw 目录基准。
func normalizeReadmeURL(raw string) string {
	if pu, err := url.Parse(raw); err == nil && pu.Hostname() == "github.com" {
		seg := strings.SplitN(strings.TrimPrefix(pu.Path, "/"), "/", 4)
		if len(seg) == 4 && (seg[2] == "blob" || seg[2] == "raw") {
			return "https://raw.githubusercontent.com/" + seg[0] + "/" + seg[1] + "/" + seg[3]
		}
	}
	return raw
}

// jsdelivrToRaw 0.6.331 A：把 jsDelivr 的 GitHub 直链反推回 raw 直链。
//
// 背景：readmeCandidateURLs 此前只做 raw → jsDelivr 的单向展开；源索引里
// 直接写 cdn.jsdelivr.net/gh/<o>/<r>@<ref>/<path> 的条目（README 与预览图都有）
// 候选恒为 1 个——jsDelivr 403/301/挂起时无任何退路（实测日志「[race] 候选 1 个」）。
// 反推出 raw 后，既多一条直连，也能让 mirrorVariants 正常生成镜像候选。
//
// 形态：https://cdn.jsdelivr.net/gh/{owner}/{repo}@{ref}/{path}
//
//	{ref} 可以是分支、tag、commit sha —— raw 全支持。
//	无 @{ref}（包根/非 @ref 形态）无法推定分支 → 返回空，不制造噪点候选。
func jsdelivrToRaw(u string) string {
	const prefix = "https://cdn.jsdelivr.net/gh/"
	if !strings.HasPrefix(u, prefix) {
		return ""
	}
	rest := strings.TrimPrefix(u, prefix)
	if i := strings.IndexAny(rest, "?#"); i >= 0 {
		rest = rest[:i]
	}
	slash := strings.IndexByte(rest, '/')
	if slash <= 0 {
		return ""
	}
	owner := rest[:slash]
	rest = rest[slash+1:]
	at := strings.IndexByte(rest, '@')
	if at <= 0 {
		return ""
	}
	repo := rest[:at]
	rest = rest[at+1:]
	slash = strings.IndexByte(rest, '/')
	if slash <= 0 {
		return ""
	}
	ref := rest[:slash]
	path := rest[slash+1:]
	if owner == "" || repo == "" || ref == "" || path == "" {
		return ""
	}
	return "https://raw.githubusercontent.com/" + owner + "/" + repo + "/" + ref + "/" + path
}

// readmeRepoPageCandidates 把 GitHub「仓库页面」链接展开为 README 文件直链候选。
//
// 只接受两种页面形态（其余保持原有行为，绝不猜测）：
//
//	github.com/<owner>/<repo>              → README.md / readme.md @ main、master
//	github.com/<owner>/<repo>/tree/<br>   → 同上，分支用 <br>
//
// 返回 ok=true 表示该 URL 是「页面而非文档」，调用方应只用返回的文件候选。
// /blob/、/raw/ 直链已由 normalizeReadmeURL 归一，不在此展开。
func readmeRepoPageCandidates(raw string) ([]string, bool) {
	u, err := url.Parse(raw)
	if err != nil || !strings.EqualFold(u.Host, "github.com") {
		return nil, false
	}
	seg := strings.Split(strings.Trim(u.Path, "/"), "/")
	if len(seg) < 2 || seg[0] == "" || seg[1] == "" {
		return nil, false
	}
	branches := []string{"main", "master"}
	switch {
	case len(seg) == 2: // 仓库首页
	case len(seg) >= 4 && seg[2] == "tree": // 指定分支（可带子目录）
		branches = []string{seg[3]}
	default:
		return nil, false
	}
	out := make([]string, 0, len(branches)*2)
	for _, br := range branches {
		for _, name := range []string{"README.md", "readme.md"} {
			out = append(out, "https://raw.githubusercontent.com/"+seg[0]+"/"+seg[1]+"/"+br+"/"+name)
		}
	}
	return out, true
}

// readmeWinnerBase 把「实际命中的候选 URL」还原成可做相对路径 base 的地址。
//
// 竞速候选里既有 GitHub 直链，也有镜像前缀（形如
// https://hub.conversun.com/https://raw.githubusercontent.com/…）与
// jsDelivr 变体。若直接拿镜像 URL 当 base，`![](./a.png)` 会被补成
// 「镜像前缀 + 嵌套 https」这种前端不认的地址 → 破图。
//
// 处理：先归一 blob 页；再剥已知镜像前缀；最后兜底——URL 里出现嵌套的
// raw.githubusercontent.com 就取最后一段（兼容自定义镜像）。jsDelivr
// 的 `…/gh/o/r@br/path` 本身可直接做 base（相对图会自然落到同目录）。
func readmeWinnerBase(winner string) string {
	u := normalizeGitHubURL(winner)
	for _, opt := range config.GitHubMirrorOptions() {
		p := strings.TrimRight(opt.URL, "/")
		if p == "" {
			continue
		}
		if strings.HasPrefix(u, p+"/") {
			return strings.TrimPrefix(u, p+"/")
		}
	}
	if i := strings.Index(u, "https://raw.githubusercontent.com/"); i > 0 {
		return u[i:]
	}
	return u
}

// readmePathKey 归一候选「目标路径」，用于「同一文件被两个独立来源都判 404
// → 真缺失」的快速判死。0.6.326：B 的仓库页回落会一次给出 4 个变体
// （main/master × README.md/readme.md），旧实现按「任意两个 404」判死，会在
// 前两个不存在的变体（小写 readme.md）返回时就提前中止，把随后 200 的
// README.md 挡掉 → 假「无 README」。改为按路径聚合：只有同一条路径被
// 两个不同来源 404 才判死。
func readmePathKey(u string) string {
	x := normalizeGitHubURL(u)
	// 与 deadVoteEligible 共用同一份镜像前缀清单（包级变量便于单测注入）
	for _, p := range mirrorPrefixesForVote() {
		if p != "" && strings.HasPrefix(x, p+"/") {
			x = strings.TrimPrefix(x, p+"/")
		}
	}
	if i := strings.Index(x, "https://raw.githubusercontent.com/"); i > 0 {
		x = x[i:]
	}
	pu, err := url.Parse(x)
	if err != nil {
		return x
	}
	if pu.RawQuery != "" {
		return pu.Path + "?" + pu.RawQuery
	}
	return pu.Path
}

// mirrorPrefixesForVote 返回镜像前缀清单（包级变量便于单测注入）。
// 生产直接用 config.GitHubMirrorOptions()，与候选构造、readmePathKey 同源。
var mirrorPrefixesForVote = func() []string {
	var out []string
	for _, opt := range config.GitHubMirrorOptions() {
		if p := strings.TrimRight(opt.URL, "/"); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// mirrorPrefixedURL 判定候选是否为「镜像前缀 + 原始 URL」形态。
func mirrorPrefixedURL(u string) bool {
	for _, p := range mirrorPrefixesForVote() {
		if strings.HasPrefix(u, p+"/") {
			return true
		}
	}
	return false
}

// rawHostURL 判定候选是否 raw.githubusercontent.com 直链。
func rawHostURL(u string) bool {
	p := mustParseURL(u)
	return p != nil && strings.EqualFold(p.Hostname(), "raw.githubusercontent.com")
}

// deadVoteEligible 0.6.382：一个候选的 404 能否当作「源确实缺失」的证据。
// 只有两类算数：①声明候选本身（cands[0]）；②非镜像候选（源真身）。
// 镜像候选仅在**声明地址是 raw.githubusercontent.com** 时才认——gh-proxy 系
// 对 raw 是 1:1 路径代理，而对 github.com/user-attachments/、/assets/<id>/、
// user-images.githubusercontent.com 等路径一律回 404（它们根本不代理）。
// 2026-10-31 实锤：图标空间站的 8 张 README 图，两条镜像 0.8s 就凑满「同路径
// 两票」判死，而直链 302→S3 实际 200/877KB —— 好图被镜像的 404 吞掉。
func deadVoteEligible(u string, cands []string) bool {
	if len(cands) == 0 {
		return true
	}
	if u == cands[0] {
		return true
	}
	if !mirrorPrefixedURL(u) {
		return true
	}
	return rawHostURL(cands[0])
}

// githubUserAssetURL 判定「GitHub 用户附件类」路径：镜像一律不代理。
// 这类 URL 只走原链（github.com 302 → S3 签名地址），挂镜像只会每次多打
// 二十多个必败请求、并往 [race] 日志灌 404。
func githubUserAssetURL(u *url.URL) bool {
	if u == nil {
		return false
	}
	switch strings.ToLower(u.Hostname()) {
	case "user-images.githubusercontent.com", "avatars.githubusercontent.com":
		return true
	case "github.com":
		if strings.HasPrefix(u.Path, "/user-attachments/") {
			return true
		}
		seg := strings.Split(strings.TrimPrefix(u.Path, "/"), "/")
		// /<owner>/<repo>/assets/<userID>/<uuid>（旧版附件路径，同样 302→S3）
		if len(seg) >= 4 && seg[2] == "assets" {
			return true
		}
	}
	return false
}

// swapReadmeCase 在 README.md / readme.md 之间互换大小写（同目录兜底候选）。
func swapReadmeCase(u string) string {
	i := strings.LastIndex(u, "/")
	if i < 0 {
		return ""
	}
	base := u[i+1:]
	switch base {
	case "README.md":
		return u[:i+1] + "readme.md"
	case "readme.md":
		return u[:i+1] + "README.md"
	}
	return ""
}

func (s *Server) readmeCandidateURLs(raw string, withMirrors bool) []string {
	raw = normalizeReadmeURL(raw)
	cands := []string{raw}
	// 0.6.326：readme_url 也可能是「镜像前缀 + 原始 URL」（wget.la / gh-proxy
	// / git.yylx.win 等）。镜像限流时整批 429（实测 shuangji66 源 37 应用
	// 全 502），而剥前缀后的 raw 直链是好的 → 必须同时挂 raw 候选。
	if inner := unwrapMirrorURL(raw); inner != "" {
		cands = append(cands, normalizeReadmeURL(inner))
	}
	// 0.6.326：上游把 readme_url 写成「仓库首页」是常见写法（实测 cmbya 源
	// 9/9 应用都是 github.com/<owner>/<repo>）——页面本身是 HTML，拉下来必然
	// 被 looksLikeWebPage 拒服。这里改为只尝试该仓库的 README 文件；
	// 页面 URL 必须从候选里剔除，否则 200 的 HTML 会先胜出（竞速取首个 200）。
	if files, ok := readmeRepoPageCandidates(raw); ok {
		cands = files
	} else if strings.HasSuffix(strings.ToLower(raw), ".md") {
		// 0.6.326：声明文件名大小写常与仓库不一致（README.md vs readme.md）。
		// 同目录大小写变体只是兜底候选，不影响已命中的正路。
		if alt := swapReadmeCase(raw); alt != "" && alt != raw {
			cands = append(cands, alt)
		}
	}
	if u := strings.Replace(raw, "/main/", "/master/", 1); u != raw {
		cands = append(cands, u)
	} else if u := strings.Replace(raw, "/master/", "/main/", 1); u != raw {
		cands = append(cands, u)
	}
	// 0.6.331 A：候选里出现的 jsDelivr 地址反推回 raw（源索引直接写 jsDelivr
	// 的条目此前只有 1 个候选）。必须在 mirrorVariants 之前——反推出的 raw
	// 才能参与镜像展开；用副本遍历，避免边遍历边追加。
	for _, u := range append([]string(nil), cands...) {
		if rev := jsdelivrToRaw(u); rev != "" {
			cands = append(cands, rev)
		}
	}
	const rawPrefix = "https://raw.githubusercontent.com/"
	if strings.HasPrefix(raw, rawPrefix) {
		parts := strings.SplitN(strings.TrimPrefix(raw, rawPrefix), "/", 3)
		if len(parts) == 3 {
			cands = append(cands, "https://cdn.jsdelivr.net/gh/"+parts[0]+"/"+parts[1]+"@"+parts[2])
		}
	}
	if withMirrors {
		// 0.6.326（审计 MEDIUM-1）：自动发现不挂镜像候选——一个未命中应用
		// main+master 会放大成 24 个镜像请求，sweep 实测 7 分钟把 gh-proxy
		// 打成 4088 条 429，还会连带拖慢图标/已声明 README。
		cands = append(cands, s.mirrorVariants(cands, 2)...)
	}
	return dedupeMirrors(cands)
}

// fetchReadmeRace 并发竞速拉取 README（纯取，不写响应）。
// 返回 dead404=true 表示原始 URL 明确 404（README 确实不存在）。
// 瞬态失败（上游 429 限流窗口/镜像 5xx）重试一次：请求预算 25s、
// 单轮竞速 13s 封顶（2026-09-23 实锤：源同步风暴触发 GitHub raw
// 限流窗口，单轮竞速全部候选非 200，重试窗口内即恢复）。
func (s *Server) fetchReadmeRace(ctx context.Context, rawURL string, withMirrors bool) ([]byte, string, bool, string, error) {
	return s.fetchReadmeRaceN(ctx, rawURL, withMirrors, 2)
}

// fetchReadmeRaceN 同上，attempts 控制重试轮数。
// 0.6.331 P1：预览图用 attempts=1——总预算 15s，失败让下一次请求重试，
// 避免「两轮各 13s」把用户等待顶到 25s（实测最坏 21.9s 才拿到 502）。
func (s *Server) fetchReadmeRaceN(ctx context.Context, rawURL string, withMirrors bool, attempts int) ([]byte, string, bool, string, error) {
	return s.fetchReadmeRaceNFast(ctx, rawURL, withMirrors, attempts, false)
}

// fetchReadmeRaceNFast 同 fetchReadmeRaceN，fastDead=true 时启用预览图快判死
// （0.6.335 C1：声明地址 raw 直链 404 → 立即判死，不等慢候选吃满 15s 预算）。
func (s *Server) fetchReadmeRaceNFast(ctx context.Context, rawURL string, withMirrors bool, attempts int, fastDead bool) ([]byte, string, bool, string, error) {
	if attempts < 1 {
		attempts = 1
	}
	var lastErr error
	for attempt := 0; attempt < attempts; attempt++ {
		body, mime, dead, winner, err := s.raceFetchWith(ctx, s.readmeCandidateURLs(rawURL, withMirrors), fastDead)
		if err == nil {
			return body, mime, false, winner, nil
		}
		if dead {
			return nil, "", true, "", errors.New("源仓库返回 404（README 可能不在仓库内）")
		}
		lastErr = err
		if ctx.Err() != nil {
			return nil, "", false, "", lastErr
		}
	}
	return nil, "", false, "", errors.New("拉取失败: " + lastErr.Error())
}

// proxyReadme 并发竞速拉取 README，第一个 200 即透传；全败返回 502。
// proxyReadme 拉取并透传 README：两级缓存优先（内存 1h + 磁盘 7 天，
// 上游限流/抖动窗口内直接吃缓存，详情页不再 13s 死等）；缓存未命中走
// 候选竞速；竞速失败回退旧缓存（stale-while-revalidate）；原始 URL
// 明确 404 记负缓存 30min（真缺失不反复重试）。
// serveReadmeURL 拉取并写出一个 README 地址（缓存/竞速/回退全在这里）。
// 返回 served=true 表示已写出正文；dead=true 表示确认不存在（可负缓存）。
// 失败时**不写响应**，由调用方决定错误文案/是否再试下一个候选。
func (s *Server) serveReadmeURL(w http.ResponseWriter, r *http.Request, rawURL string, withMirrors bool) (served bool, dead bool) {
	cacheKey := "readme2|" + rawURL
	base := normalizeReadmeURL(rawURL)
	st := s.readmeStore()
	if body, ct, ok, stale := st.GetMeta(cacheKey); ok && !looksLikeWebPage(body) {
		// 0.6.580 软过期（stale-while-revalidate）：**绝不阻塞**——本次照旧秒出
		// 旧内容，后台重验（single-flight、并发 ≤ readmeRevalSem、失败退避
		// readmeRevalGap）。响应带 X-Readme-Stale: 1，前端约 2.5s 后自动补刷
		// 一次即可拿到新内容（用户感知：秒开 → 内容自己变成新的）。
		if stale {
			fetch := func(c context.Context) ([]byte, string, bool) {
				b, mime, _, winner, err := s.fetchReadmeRace(c, rawURL, withMirrors)
				if err != nil || len(b) == 0 || looksLikeWebPage(b) {
					return nil, "", false
				}
				if winner != "" {
					b = rewriteRelImages(b, readmeWinnerBase(winner))
				}
				return b, mime, true
			}
			// 0.6.667：无论重验是否真的发起（退避/并发额度满），只要正文是旧内容
			// 就打 stale 头——否则前端把「没有头」当成已是最新，从此不再补刷。
			// 补刷本身带 cache-busting，不会命中浏览器缓存。
			st.Revalidate(cacheKey, fetch)
			w.Header().Set("X-Readme-Stale", "1")
		}
		serveReadme(w, r, body, ct, base, stale)
		return true, false
	}
	if st.IsNegative(cacheKey) {
		return false, true
	}
	ctx, cancel := context.WithTimeout(r.Context(), readmeDeclBudget)
	defer cancel()
	body, mime, isDead, winner, err := s.fetchReadmeRace(ctx, rawURL, withMirrors)
	if err == nil {
		if looksLikeWebPage(body) {
			return false, true
		}
		if winner != "" {
			body = rewriteRelImages(body, readmeWinnerBase(winner))
		}
		st.Put(cacheKey, body, mime)
		serveReadme(w, r, body, mime, base, false)
		return true, false
	}
	if body, ct, ok := st.Get(cacheKey); ok && !looksLikeWebPage(body) {
		// 竞速失败回退旧缓存：保持 Get（不做软过期重验，避免失败路径再排队）。
		serveReadme(w, r, body, ct, base, false)
		return true, false
	}
	if isDead {
		st.MarkNegative(cacheKey)
		return false, true
	}
	return false, false
}

// readmeAutoCandidates 对**未声明 README** 的条目做惰性自动发现：
// 从下载地址/源地址反推 GitHub 仓库，再尝试 <appname>/README.md（main/master）。
// 只在详情页请求 README 时触发（不预热），失败按应用负缓存 30min。
func (s *Server) readmeAutoCandidates(a *source.App) []string {
	repo, br := githubRepoFromURLs(a.DownloadURL, s.sourceBaseURL(a.Source), a.IconURL, a.ReadmeURL)
	dir := strings.TrimSpace(a.Name)
	if repo == "" || dir == "" {
		return nil
	}
	branches := []string{}
	if br != "" {
		branches = append(branches, br)
	}
	for _, b := range []string{"main", "master"} {
		if b != br {
			branches = append(branches, b)
		}
	}
	var out []string
	for _, b := range branches {
		out = append(out, "https://raw.githubusercontent.com/"+repo+"/"+b+"/"+dir+"/README.md")
	}
	return out
}

// githubRepoFromURLs 从若干 URL 中反推 GitHub 仓库 owner/repo 与分支：
// github.com/o/r(/...) → o/r；raw.githubusercontent.com/o/r/<branch>/...
// → o/r + branch。镜像前缀会先剥掉。
func githubRepoFromURLs(urls ...string) (string, string) {
	for _, raw := range urls {
		if raw == "" {
			continue
		}
		u := raw
		if inner := unwrapMirrorURL(raw); inner != "" {
			u = inner
		}
		p, err := url.Parse(u)
		if err != nil || p.Host == "" {
			continue
		}
		host := strings.ToLower(p.Hostname())
		segs := strings.Split(strings.Trim(p.Path, "/"), "/")
		if strings.HasSuffix(host, "github.com") && len(segs) >= 2 {
			return segs[0] + "/" + segs[1], ""
		}
		if host == "raw.githubusercontent.com" && len(segs) >= 3 {
			return segs[0] + "/" + segs[1], segs[2]
		}
	}
	return "", ""
}

// proxyReadmeAuto 自动发现失败/命中统一出口：命中即写出正文；
// 全部候选确认不存在才 404 并记负缓存；存在瞬态失败（超时/429/5xx）
// 时返回 502 且**不**记负——避免把限流窗口当成「应用没有 README」缓存 30 分钟。
func (s *Server) proxyReadmeAuto(w http.ResponseWriter, r *http.Request, a *source.App) {
	key := "auto-readme|" + a.Source + "@" + a.Name + "@" + a.Version
	st := s.readmeStore()
	if st.IsNegative(key) {
		writeErr(w, http.StatusNotFound, errors.New("该应用没有 README"))
		return
	}
	// 0.6.326 A1（2026-10-17 实测）：原预算 20s = 阶段 1（10s）+ 阶段 2（单镜像），
	// raw 挂起时 30 张抽样里 10 张卡满 20.0s 再 502，占全目录 86%（1849/2157）
	// 未声明 readme_url 的卡——开详情必付。现改为总 5s（阶段 1 3s + 镜像兜底
	// ≤2s）：有 README 的正常命中都在 0.3s 级（[race] 实测中位 0.35s / p90 0.70s），
	// 5s 足够；挂起窗口不再把详情页拖 20s。瞬态失败走 10min 短负缓存（见下）。
	ctx, cancel := context.WithTimeout(r.Context(), readmeAutoBudget)
	defer cancel()
	cands := s.readmeAutoCandidates(a)

	// 阶段 1：只用 raw + jsDelivr（审计 MEDIUM-1：不挂镜像，避免每次探测放大 8 倍）。
	// 预算 3s，够快的命中；raw 挂起时立刻让位给镜像兜底。
	ctx1, cancel1 := context.WithTimeout(ctx, readmeAutoStage1)
	r1 := r.WithContext(ctx1)
	allDead := true
	for _, u := range cands {
		served, dead := s.serveReadmeURL(w, r1, u, false)
		if served {
			cancel1()
			return
		}
		if !dead {
			allDead = false
		}
	}
	cancel1()
	if allDead {
		st.MarkNegative(key) // 审计 MEDIUM-3：只有「全部确定 404」才记负
		writeErr(w, http.StatusNotFound, errors.New("该应用没有 README"))
		return
	}

	// 阶段 2：阶段 1 出现瞬态失败（raw 连接挂起/429）时才补**单个**健康镜像兜底。
	// 背景（2026-10-17 终版实测）：去掉镜像后 raw 偶发 SYN 挂起 → 全部候选判不出
	// 死，2157 张卡里约 190 张 README 由 200/404 退化成 502。只在失败路径加镜像，
	// 正常路径仍是 6 个候选，不重新引入 24 候选的放大。
	mirrorCands := s.mirrorVariants(cands, 1)
	if len(mirrorCands) > 0 {
		log.Printf("[readme-auto] 阶段1 未命中（瞬态），镜像兜底 %d 个候选", len(mirrorCands))
		allDead2 := true
		for _, u := range mirrorCands {
			served, dead := s.serveReadmeURL(w, r.WithContext(ctx), u, false)
			if served {
				return
			}
			if !dead {
				allDead2 = false
			}
		}
		if allDead2 {
			st.MarkNegative(key)
			writeErr(w, http.StatusNotFound, errors.New("该应用没有 README"))
			return
		}
	}
	// 0.6.326 A1：瞬态失败（raw 挂起/429/5xx，判不出「确实没有」）也记 10 分钟
	// 短负缓存——否则同一条目每次打开都重付 5s 探测预算，用户观感仍是「README
	// 一直在转」。确定性 404 仍走 30min（上面的 MarkNegative）。
	st.markNegativeTTL(key, readmeAutoNegTTL)
	writeErr(w, http.StatusBadGateway, errors.New("拉取失败: 所有候选均不可达"))
}

func (s *Server) proxyReadme(w http.ResponseWriter, r *http.Request, rawURL string) {
	// 0.6.326：缓存键加版本段——升级前写入的正文未按 winner 绝对化相对图片，
	// 直接复用会在 serve 阶段用页面 base 二次改写 → 破图（审计 MED-1 残留）。
	// 旧条目按 7 天自然淘汰，这里直接换段使其立即失效。
	if served, dead := s.serveReadmeURL(w, r, rawURL, true); served {
		return
	} else if dead {
		writeErr(w, http.StatusNotFound, errors.New("该应用没有可用 README"))
		return
	}
	writeErr(w, http.StatusBadGateway, errors.New("拉取失败: 所有候选均不可达"))
}

// proxyPreview 代理详情页预览图：与 README 同一套「镜像竞速 + 两级缓存」，
// 缓存键 preview|<url>（7 天磁盘层，预览图随版本走、不常变）。
// 魔数终审：抓到的不是图片（HTML 页/文本）拒服不入缓存。
// 0.6.331 P1：预览图的两道并发闸门。
//
// 现象（2026-10-18 深度测试）：源同步风暴期间（sync-all 160 源）抽样 20 次
// 预览请求，12 次 502、平均等待 21.9s——每个详情页会并发打 10+ 个候选，
// 叠加起来把出网连接打满，竞速预算（13s×2 轮）被吃光。
// 处置：用户请求限 8 并发、后台预热限 4 并发，单张图在 15s 预算内跑完，
// 而不是互相拖死；失败交由下一次请求重试（single-flight + 瞬态负缓存兜底）。
const (
	previewUserSem = 8
	previewWarmSem = 4
	// previewBudget 单次预览请求的总预算（旧=25s，用户实测最坏要等 21.9s）。
	previewBudget = 15 * time.Second
)

var previewUserSemCh = make(chan struct{}, previewUserSem)

// 0.6.331 C：预览图失败负缓存分档（与 README 同一精神）。
// 确定性 404 走 MarkNegative（30min）；瞬态失败（超时/429/5xx）只压 60s，
// 窗口过后自动重试，不会把限流当「没有预览图」长期隐藏。
const previewTransientNegTTL = 60 * time.Second

// errPreviewNotImage 上游返回的不是图片（网页/文本），属确定性无效地址。
var errPreviewNotImage = errors.New("预览图地址无效（非图片）")

// errPreviewTruncated 图片传输不完整（0.6.372）：属瞬态，短负缓存后可重试。
var errPreviewTruncated = errors.New("预览图传输不完整（已丢弃，可稍后重试）")

// imageComplete 判断图片字节流是否完整（0.6.372）。
// 事故背景：上游直连/镜像在传输中断时仍可能回 200 + 半截内容，而老逻辑只看
// 魔数（looksLikeImage）→ 截断图被当成功写入预览缓存 → 前端 <img> 解码失败，
// 表现为「预览图加载不出来」且缓存命中后长期不恢复（实测 2230 条预览缓存里
// 629 条截断/缺失）。
func imageComplete(b []byte) bool {
	// 0.6.377：去掉「<1024 B 一律放行」的豁免——全量测试 F5b 实测 900 B 的
	// 截断 JPEG（无 Content-Length 时）就是从这里漏进缓存的；而合法的极小图
	// （1×1 PNG 68 B / GIF 43 B）本身就带正确尾部标记，照常通过。
	// 合法图片不可能短于 16 B，更短视为残缺（空 body 也在这里被拒）。
	if len(b) < 16 {
		return false
	}
	// 尾窗安全切片：短于窗口就整段当尾窗，避免 b[len-n:] 越界。
	tail := func(n int) string {
		if len(b) <= n {
			return string(b)
		}
		return string(b[len(b)-n:])
	}
	switch {
	case b[0] == 0x89 && b[1] == 'P' && b[2] == 'N' && b[3] == 'G':
		// PNG 以 IEND chunk 收尾（\x00\x00\x00\x00IEND\xaeB`\x82）
		return strings.Contains(tail(32), "IEND")
	case b[0] == 0xFF && b[1] == 0xD8:
		return strings.Contains(tail(64), "\xff\xd9")
	case b[0] == 'G' && b[1] == 'I' && b[2] == 'F' && b[3] == '8':
		return b[len(b)-1] == 0x3B
	case b[0] == 'R' && b[1] == 'I' && b[2] == 'F' && b[3] == 'F' &&
		b[8] == 'W' && b[9] == 'E' && b[10] == 'B' && b[11] == 'P':
		return int(binary.LittleEndian.Uint32(b[4:8]))+8 == len(b)
	}
	// SVG / BMP / ICO 无统一尾部标记，交回魔数判定。
	return true
}

// respLenOK 声明长度与实收字节是否一致（0.6.377：从竞速候选处下沉，
// README/图片共用同一口径）。declared<=0（无 Content-Length / chunked）
// 或 >4MB（我们主动限读）时无法比对，返回 true —— 这类情况只能靠
// imageComplete 的尾部标记兜底。
func respLenOK(got, declared int64) bool {
	if declared <= 0 || declared > 4<<20 {
		return true
	}
	return got == declared
}

// truncLogAction 判定一次「读取失败」该记哪类日志（"" = 不记）。
// 0.6.377：线上 130 条 TRUNC 里绝大多数是竞速落选被父 ctx 取消
// （err=context canceled，甚至 got==want 已读满），把真截断彻底淹没。
// 取消 → 不记（与上方 err 分支口径一致）；自身 12s 超时 → TIMEOUT；
// 其余（读中断 / 声明长度不足）→ TRUNC。
func truncLogAction(rerr error, got, want int64) string {
	switch {
	case rerr != nil && errors.Is(rerr, context.Canceled):
		return ""
	case rerr != nil && errors.Is(rerr, context.DeadlineExceeded):
		return "TIMEOUT"
	case rerr == nil && want > 0 && got == want:
		return "" // 长度一致，不是截断（防御：边界口径变化时别误报）
	}
	return "TRUNC"
}

// previewFastDeadGrace 0.6.335 C1：声明地址（raw 直链）无响应、而其余候选
// 已全部失败时，最多再等这么久就判死。实测 1Panel 预览：raw master 挂到
// 12s 超时，镜像们 0.4s 就全 404——旧逻辑要陪挂满 13s 预算。
const previewFastDeadGrace = 4 * time.Second

// previewRaceFetch 是可替换的抓取入口：生产走 fetchReadmeRace（镜像竞速 +
// 两级缓存外的纯取层），单测注入假 fetcher 以避开真实网络（netguard 会拒内网）。
var previewRaceFetch = func(s *Server, ctx context.Context, rawURL string) ([]byte, string, bool, string, error) {
	// 0.6.331 P1：单轮竞速（预算 15s 内跑完，不在请求线程里重试两轮）。
	// 0.6.335 C1：预览启用快判死（声明 raw 直链 404 → 立即 404）。
	return s.fetchReadmeRaceNFast(ctx, rawURL, true, 1, true)
}

// previewCall 是一次预览图抓取的共享结果（0.6.331 C）。
// 详情页轮播多张、灯箱重试、多标签页会并发请求同一 URL；没有去重时每个
// 请求都各跑一遍候选竞速（实测同一张图 3 秒内被重复抓 3 次）。
type previewCall struct {
	done chan struct{}
	body []byte
	mime string
	dead bool
	err  error
}

var (
	previewMu    sync.Mutex
	previewCalls = map[string]*previewCall{}
)

// fetchPreviewShared 同 URL 并发只抓一次，其余等待者共享结果。
func (s *Server) fetchPreviewShared(ctx context.Context, rawURL string) ([]byte, string, bool, error) {
	previewMu.Lock()
	if call := previewCalls[rawURL]; call != nil {
		previewMu.Unlock()
		select {
		case <-call.done:
			return call.body, call.mime, call.dead, call.err
		case <-ctx.Done():
			return nil, "", false, ctx.Err()
		}
	}
	call := &previewCall{done: make(chan struct{})}
	previewCalls[rawURL] = call
	previewMu.Unlock()
	defer func() {
		previewMu.Lock()
		delete(previewCalls, rawURL)
		previewMu.Unlock()
		close(call.done) // 结果已写入，唤醒等待者
	}()
	// 共享抓取跑在脱离请求的 ctx 上：某个等待者取消不应连累其它等待者。
	workCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), previewBudget+5*time.Second)
	defer cancel()
	body, mime, dead, _, err := previewRaceFetch(s, workCtx, rawURL)
	if err == nil && !looksLikeImage(body) {
		err = errPreviewNotImage
		body, mime = nil, ""
	}
	// 0.6.372：截断图不能进缓存（否则前端永远加载不出来）。
	if err == nil && !imageComplete(body) {
		err = errPreviewTruncated
		body, mime = nil, ""
	}
	call.body, call.mime, call.dead, call.err = body, mime, dead, err
	return call.body, call.mime, call.dead, call.err
}

func (s *Server) proxyPreview(w http.ResponseWriter, r *http.Request, rawURL string) {
	rawURL = strings.TrimSpace(rawURL)
	cacheKey := "preview|" + rawURL
	st := s.readmeStore()
	if body, ct, ok := st.Get(cacheKey); ok && looksLikeImage(body) && imageComplete(body) {
		servePreview(w, body, ct)
		return
	}
	// 0.6.331 C：负缓存先判——确定性 404 与瞬态失败都不再重付竞速预算。
	if st.IsNegative(cacheKey) {
		writeErr(w, http.StatusNotFound, errors.New("该应用没有预览图"))
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), previewBudget)
	defer cancel()
	// 0.6.331 P1：用户请求闸门。源同步风暴期详情页会同时开多张图，
	// 不限并发时每张图 10+ 候选会把出网连接打满、竞速预算被吃光。
	select {
	case previewUserSemCh <- struct{}{}:
		defer func() { <-previewUserSemCh }()
	case <-ctx.Done():
		writeErr(w, http.StatusBadGateway, errors.New("预览图拉取排队超时"))
		return
	}
	body, mime, dead, err := s.fetchPreviewShared(ctx, rawURL)
	if err == nil {
		st.Put(cacheKey, body, mime)
		servePreview(w, body, mime)
		return
	}
	if body, ct, ok := st.Get(cacheKey); ok && looksLikeImage(body) && imageComplete(body) {
		servePreview(w, body, ct)
		return
	}
	if errors.Is(err, errPreviewNotImage) {
		st.MarkNegative(cacheKey)
		writeErr(w, http.StatusNotFound, errors.New("预览图地址无效（非图片）"))
		return
	}
	if dead {
		st.MarkNegative(cacheKey)
		writeErr(w, http.StatusNotFound, errors.New("该应用没有预览图"))
		return
	}
	st.markNegativeTTL(cacheKey, previewTransientNegTTL)
	writeErr(w, http.StatusBadGateway, errors.New(err.Error()))
}

// servePreview 统一预览图响应：按字节重新派生安全 MIME（不采信上游/缓存里
// 的 Content-Type；H-1 2026-12-21）+ 1h 浏览器缓存；非图片拒绝服务。
func servePreview(w http.ResponseWriter, body []byte, _ string) {
	mime, ok := imageMimeFromBytes(body)
	if !ok {
		writeUnsupportedImage(w)
		return
	}
	setImageAssetHeaders(w, mime)
	w.Header().Set("Cache-Control", "public, max-age=3600")
	_, _ = w.Write(body)
}

// serveReadme 统一 README 响应：serve 时按 README 所在目录把相对路径
// 图片补成绝对直链（幂等——已是绝对的不再匹配；github 系补全后前端
// 自动改走 readme-img 代理）+ ETag 协商缓存。
//
// 0.6.580：浏览器缓存 1h → 5min（max-age=300）+ 强 ETag（正文 sha1）。
// 「README 已更新、详情页还是旧缓存」的主因是浏览器 1h 不回源叠加服务端
// 7 天不校验；现在 5min 后浏览器必回源，服务端软过期（1h）后台重验，
// 未变时回 304 省流量。
func serveReadme(w http.ResponseWriter, r *http.Request, body []byte, ct string, readmeBase string, stale bool) {
	body = rewriteRelImages(body, readmeBase)
	sum := sha1.Sum(body)
	etag := `W/"` + hex.EncodeToString(sum[:]) + `"`
	w.Header().Set("Content-Type", normalizeReadmeCT(ct))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if stale {
		// 0.6.667：旧内容绝不能带 max-age——否则浏览器在 5 分钟里直接用本地
		// 副本（ETag 304），前端 2.5s 补刷请求根本到不了后端，用户一直看旧版。
		// no-cache 表示「可以缓存但每次必须回源校验」，ETag 未变时仍是 304。
		w.Header().Set("Cache-Control", "no-cache, max-age=0")
	} else {
		w.Header().Set("Cache-Control", "public, max-age=300")
	}
	w.Header().Set("ETag", etag)
	// If-None-Match 命中（含弱比较 / 多值 / "*"）→ 304 不写正文。
	if r != nil {
		if inm := strings.TrimSpace(r.Header.Get("If-None-Match")); inm != "" {
			hit := false
			for _, part := range strings.Split(inm, ",") {
				p := strings.TrimSpace(part)
				if p == "*" || p == etag || strings.TrimPrefix(p, "W/") == strings.TrimPrefix(etag, "W/") {
					hit = true
					break
				}
			}
			if hit {
				w.WriteHeader(http.StatusNotModified)
				return
			}
		}
	}
	_, _ = w.Write(body)
}

// normalizeReadmeCT（H-1 2026-12-21）：README 一律以 text/markdown 下发，
// 不再回传上游可能声明的 text/html / xhtml+xml（同源主动内容 XSS 面）。
// 前端按正文内容渲染，不依赖该头；missing/plain/octet-stream 等同样归一。
func normalizeReadmeCT(string) string {
	return "text/markdown; charset=utf-8"
}

// github 系图片 host 白名单（readme-img 代理只放行这些，防 SSRF）。
var readmeImgHosts = map[string]bool{
	"raw.githubusercontent.com":         true,
	"github.com":                        true,
	"github.githubassets.com":           true,
	"user-images.githubusercontent.com": true,
	"camo.githubusercontent.com":        true,
	"codeload.github.com":               true,
	"objects.githubusercontent.com":     true,
}

// readmeImgRaceFetch 是可替换的抓取入口（生产走 raceFetch；单测注入假
// fetcher 以避开真实网络与 netguard 的私网拦截）。
var readmeImgRaceFetch = func(s *Server, ctx context.Context, cands []string) ([]byte, string, bool, string, error) {
	// 0.6.382：README 内嵌图常见 1MB 级 PNG/WebP，弱网下首字节+整包可能 >12s
	// （实测 GitHub user-asset 的 S3 出口 877KB 用 16s）。单候选预算单独放宽到
	// 20s，避免「源是好的、只是慢」被当成失败。
	return s.raceFetchWithBudget(ctx, cands, false, 20*time.Second)
}

// readmeImgCacheUsable 判断 readme-img 缓存内容能否直接服务（0.6.374）：
// 图片必须完整；非图片（上游错误页等）保持原有行为，不在这里拦。
func readmeImgCacheUsable(body []byte) bool {
	return !looksLikeImage(body) || imageComplete(body)
}

// proxyReadmeImg README 内嵌图片代理（type=readme-img&u=<原始URL>）：
// github 系走镜像竞速（raw 直链补 main↔master/jsDelivr/镜像候选，
// github.com 资源走 gh-proxy 全路径代理），命中两级缓存（7 天）。
func (s *Server) proxyReadmeImg(w http.ResponseWriter, r *http.Request) {
	u := r.URL.Query().Get("u")
	pu, err := url.Parse(u)
	if err != nil || (pu.Scheme != "https" && pu.Scheme != "http") || !readmeImgHosts[pu.Hostname()] {
		writeErr(w, http.StatusBadRequest, errors.New("仅支持 github 系图片代理"))
		return
	}
	cacheKey := "readme-img|" + u
	// 0.6.507：徽章图（版本号/架构文字）随发版变化，但 URL 不变，7 天磁盘
	// 缓存会让用户长期看到旧徽章（实测 Moo 自己的 FPK 徽章停在 0.6.383、
	// 图还是 2 倍尺寸）。对 /badges/ 路径按天换 key：最迟 24h 换新，旧 key
	// 由 TTL 自然回收，不影响其它 README 图片的 7 天缓存。
	if strings.Contains(pu.Path, "/badges/") {
		cacheKey += "|d=" + time.Now().Format("2006-01-02")
	}
	st := s.readmeStore()
	// 0.6.374：缓存命中同样要校验完整性。0.6.372 只给预览图加了这道关，
	// readme-img 会把「修复前写入的截断图」一直供到 7 天 TTL 到期——实测
	// moo 自己 README 的两张手机截图（1,485 B / 4,125 B，缺 IEND）就是这样
	// 坏了一整轮，浏览器解码失败 = 「README 图片加载不出来」。
	// 不完整/非图片缓存视为未命中 → 走下面重抓并覆盖。
	if body, _, ok := st.Get(cacheKey); ok && readmeImgCacheUsable(body) {
		if serveReadmeImgBytes(w, body) {
			return
		}
		// 旧缓存里的非图片（上游错误页等）绝不按上游 MIME 下发；当未命中重抓。
	}
	// 候选构造：raw 直链 → 完整竞速链；github.com/<u>/<r>/raw/BR/PATH →
	// 转 raw 直链再竞速；其余 github 资源（release 附件等）→ 原链 +
	// gh-proxy 全路径变体
	// 0.6.382：GitHub 用户附件类路径（user-attachments / assets/<id> /
	// user-images）镜像一律不代理，只走原链（302→S3 签名地址）。实测原链
	// 2.7s 出图，而二十多个镜像全 404 —— 挂上去纯浪费并把日志灌满。
	noMirror := githubUserAssetURL(pu)
	var cands []string
	switch pu.Hostname() {
	case "raw.githubusercontent.com":
		cands = s.readmeCandidateURLs(u, true)
	case "github.com":
		seg := strings.SplitN(strings.TrimPrefix(pu.Path, "/"), "/", 4)
		if len(seg) == 4 && seg[2] == "raw" {
			cands = s.readmeCandidateURLs("https://raw.githubusercontent.com/"+seg[0]+"/"+seg[1]+"/"+seg[3], true)
		} else {
			cands = []string{u}
			for _, st2 := range s.Mirrors.gh() {
				if noMirror {
					break
				}
				if st2.Status != "ok" {
					continue
				}
				if prefix := mirrorURLByKey(st2.Key); prefix != "" {
					cands = append(cands, prefix+u)
				}
			}
		}
	default:
		cands = []string{u}
		for _, st2 := range s.Mirrors.gh() {
			if noMirror {
				break
			}
			if st2.Status != "ok" {
				continue
			}
			if prefix := mirrorURLByKey(st2.Key); prefix != "" {
				cands = append(cands, prefix+u)
			}
		}
	}
	// 0.6.382：单候选预算 20s，整体留出一次瞬态重试的余量。
	ctx, cancel := context.WithTimeout(r.Context(), 45*time.Second)
	defer cancel()
	body, mime, dead, _, rerr := readmeImgRaceFetch(s, ctx, cands)
	if rerr != nil && !dead && ctx.Err() == nil {
		// 瞬态失败（raw 限流/黑洞窗口）：剩余预算内重试一次竞速
		body, mime, dead, _, rerr = readmeImgRaceFetch(s, ctx, cands)
	}
	if rerr == nil {
		// 0.6.374：截断图不入缓存（与预览图 0.6.372 同一道关）。
		// 上游偶发「200 + 半截 body」且未声明长度时，读不会报错，
		// 只能靠尾部标记判定——不拦就会像事故那样被缓存 7 天。
		if looksLikeImage(body) && !imageComplete(body) {
			writeErr(w, http.StatusBadGateway, errors.New("图片不完整（传输中断），已拒绝缓存"))
			return
		}
		// H-1（2026-12-21）：服务/入库前按字节重新派生安全 MIME，上游声明的
		// text/html / image/svg+xml 等一律不采信；非图片直接拒绝。
		derived, ok := imageMimeFromBytes(body)
		if !ok {
			writeErr(w, http.StatusBadGateway, errors.New("图片内容无效（非图片），已拒绝"))
			return
		}
		mime = derived
		st.Put(cacheKey, body, mime)
		if !serveReadmeImgBytes(w, body) {
			writeUnsupportedImage(w)
		}
		return
	}
	if dead {
		st.MarkNegative(cacheKey)
		writeErr(w, http.StatusNotFound, errors.New("图片源 404"))
		return
	}
	writeErr(w, http.StatusBadGateway, errors.New("图片拉取失败: "+rerr.Error()))
}

// serveReadmeImgBytes 以安全 MIME（按字节派生）+ 1 天缓存回图片；非图片
// 返回 false 由调用方决定重抓或报错（H-1）。
func serveReadmeImgBytes(w http.ResponseWriter, body []byte) bool {
	mime, ok := imageMimeFromBytes(body)
	if !ok {
		return false
	}
	setImageAssetHeaders(w, mime)
	w.Header().Set("Cache-Control", "public, max-age=86400")
	_, _ = w.Write(body)
	return true
}

// raceFetch 通用候选竞速（README/图片共用）：任一 200 即胜，全败带
// dead404 判定（仅原始 URL 404 算真缺失）。
// 0.6.332 F2（全量测试 P2-1）：逐轮「候选 N 个」与逐候选「状态码 URL t=」
// 改为进程内 60s 聚合（见 race_stats.go），单次 ≥3s 的慢命中仍单独告警。
func (s *Server) raceFetch(ctx context.Context, cands []string) ([]byte, string, bool, string, error) {
	return s.raceFetchWith(ctx, cands, false)
}

// fastDeadOnDeclared 0.6.335 C1：预览图快判死判定。
// 条件：①状态 404；②返回者就是**声明地址本身**（cands[0]，不是镜像变体）；
// ③该地址是 raw.githubusercontent.com 直链（镜像 1:1 代理同一路径，
// raw 明确没有 = 镜像也没有；jsDelivr 对未收录仓库的 404 有歧义，不参与）。
// 仅预览图启用：README 有 main/master、README.md/readme.md 变体候选，
// 按首候选判死会误杀慢候选的 200。
func fastDeadOnDeclared(decl, resURL string, status int) bool {
	if status != http.StatusNotFound || resURL != decl {
		return false
	}
	u := mustParseURL(decl)
	if u == nil {
		return false
	}
	return strings.EqualFold(u.Hostname(), "raw.githubusercontent.com")
}

// raceFetchWith 竞速（fastDead 仅预览图使用，见 fastDeadOnDeclared）。
func (s *Server) raceFetchWith(ctx context.Context, cands []string, fastDead bool) ([]byte, string, bool, string, error) {
	return s.raceFetchWithBudget(ctx, cands, fastDead, 12*time.Second)
}

// raceFetchWithBudget 同 raceFetchWith，perCand 指定单个候选的抓取预算。
func (s *Server) raceFetchWithBudget(ctx context.Context, cands []string, fastDead bool, perCand time.Duration) ([]byte, string, bool, string, error) {
	if perCand <= 0 {
		perCand = 12 * time.Second
	}
	raceAgg.begin()
	body, mime, dead, winner, err := s.raceFetchOnce(ctx, cands, fastDead, perCand)
	if err != nil {
		raceAgg.fail()
	} else {
		raceAgg.hit()
	}
	return body, mime, dead, winner, err
}

// raceFetchOnce 竞速本体（只在聚合器里记数；具体失败仍走 logagg）。
func (s *Server) raceFetchOnce(ctx context.Context, cands []string, fastDead bool, perCand time.Duration) ([]byte, string, bool, string, error) {
	type rres struct {
		u      string
		body   []byte
		mime   string
		status int
		t      time.Duration
	}
	ch := make(chan rres, len(cands))
	for _, u := range cands {
		go func(u string) {
			t0 := time.Now()
			// 安全（2026-09-27 审核）：候选含源数据驱动的任意 URL
			// （readme_url/preview_urls/icon_url，发布者可控）——非公共
			// 地址（内网/环回/元数据）拒绝抓取，防 SSRF。
			if host, gerr := netguard.PublicTrusted(u); gerr != nil {
				// 0.6.321 F1：host 级聚合（DNS 抖动窗口内同主机只留首条+窗口末聚合行）
				logagg.Default.Record("race", host, "跳过（安全策略）%s: %v", netx.RedactURL(u), gerr)
				ch <- rres{u: u, status: http.StatusForbidden}
				return
			}
			cctx, c2 := context.WithTimeout(ctx, perCand)
			defer c2()
			resp, err := upstreamClient.Do((&http.Request{Method: http.MethodGet, URL: mustParseURL(u)}).WithContext(cctx))
			if err != nil {
				// 胜出后落选者被父 ctx 取消（context canceled）属正常，
				// 不记日志；只记真实网络错误。
				if !errors.Is(err, context.Canceled) {
					// 0.6.321 F1：host 级聚合
					logagg.Default.Record("race", mustParseURL(u).Hostname(), "ERR %s: %v (t=%v)", netx.RedactURL(u), err, time.Since(t0).Round(time.Millisecond))
				}
				return
			}
			defer resp.Body.Close()
			elapsed := time.Since(t0)
			if resp.StatusCode != http.StatusNotFound && resp.StatusCode != http.StatusForbidden {
				// 0.6.372：读中断 / 声明长度不足 → 该候选直接判失败。老逻辑
				// 丢掉 ReadAll 的错误，把截断的图/README 当成功返回并写缓存，
				// 造成「预览图加载不出来」长期不愈（实测 629/2230 条缓存坏）。
				b, rerr := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
				// 0.6.377：长度口径下沉到 respLenOK（README / 图片共用）。
				if rerr != nil || !respLenOK(int64(len(b)), resp.ContentLength) {
					// 0.6.377：按类别记日志（取消不记 / 超时 TIMEOUT / 真截断 TRUNC），
					// 但无论记不记，该候选一律判失败——截断内容绝不进缓存。
					if act := truncLogAction(rerr, int64(len(b)), resp.ContentLength); act != "" {
						logagg.Default.Record("race", mustParseURL(u).Hostname(),
							"%s %s: err=%v got=%d want=%d", act, netx.RedactURL(u), rerr, len(b), resp.ContentLength)
					}
					ch <- rres{u: u, status: 0, t: time.Since(t0)}
					return
				}
				mime := resp.Header.Get("Content-Type")
				if mime == "" {
					mime = detectImageCT(b)
					if mime == "" {
						mime = "application/octet-stream"
					}
				}
				ch <- rres{u: u, body: b, mime: mime, status: resp.StatusCode, t: elapsed}
				return
			}
			ch <- rres{u: u, status: resp.StatusCode, t: elapsed}
		}(u)
	}
	deadline := time.After(perCand + time.Second)
	miss := map[string]int{}   // 目标路径 → 404 来源数（仅直链/镜像）
	paths := map[string]bool{} // 需被判定的不同目标路径（jsDelivr 不作证据，也不计入）
	for _, u := range cands {
		if strings.Contains(u, "cdn.jsdelivr.net") {
			continue
		}
		paths[readmePathKey(u)] = true
	}
	deadPaths := map[string]bool{}
	// 全部候选都明确 404（无超时/无 5xx）→ 也判真缺失：镜像变体常常一条
	// 路径只有一个来源，按「同路径两源」规则永远攒不到 2 票，会把确定缺失
	// 误报成瞬态 502（便签记事本 12:18 实测：3 个候选全 404 却回 502）。
	all404 := true
	sawNonJd := false
	nonJdAll404 := true
	sawResult := false
	// 0.6.335 C1（fastDead）：声明地址是否已回、其余候选失败数、宽限计时器
	declaredSeen := false
	// 0.6.382：声明候选自己是否明确 404（末尾「全 404」判死必须由它背书，
	// 否则镜像的 404 + 声明候选超时会被误判成源缺失）
	declared404 := false
	othersFailed := 0
	var graceCh <-chan time.Time
	allDead := func() bool {
		if len(deadPaths) == 0 || len(deadPaths) < len(paths) {
			return false
		}
		return true
	}
	for i := 0; i < len(cands); i++ {
		select {
		case res := <-ch:
			sawResult = true
			if len(cands) > 0 && res.u == cands[0] && res.status == http.StatusNotFound {
				declared404 = true
			}
			raceAgg.cand(res.t, res.u)
			isJd := strings.Contains(res.u, "cdn.jsdelivr.net")
			if !isJd {
				sawNonJd = true
			}
			if res.status != http.StatusNotFound || isJd {
				all404 = false
			}
			if !isJd && res.status != http.StatusNotFound {
				nonJdAll404 = false
			}
			if res.status == http.StatusOK && len(res.body) > 0 {
				raceAgg.slowHit(res.t, res.u)
				return res.body, res.mime, false, res.u, nil
			}
			// 0.6.335 C1：预览图快判死——声明地址（cands[0]）是 raw 直链且明确
			// 404 时，镜像只是同一路径的代理，不再等慢候选吃满预算（实测 13s）。
			if fastDead && len(cands) > 0 {
				if res.u == cands[0] {
					declaredSeen = true
				} else if res.status != http.StatusOK {
					othersFailed++
				}
				if fastDeadOnDeclared(cands[0], res.u, res.status) {
					return nil, "", true, "", errors.New("源 404（首候选）")
				}
				// 其余候选全失败 + 声明地址仍无响应 → 给 4s 宽限后判死
				if !declaredSeen && len(cands) > 1 && othersFailed >= len(cands)-1 && graceCh == nil {
					graceCh = time.After(previewFastDeadGrace)
				}
			}
			// 404 证据：仅认直链/镜像（路径 1:1 语义）；jsDelivr 对
			// 非默认分支/未收录仓库的 404/301 有歧义，不作证据。
			// **同一路径**被两个独立来源 404 → 该文件真缺失，快速判死；
			// 不同变体（README.md vs readme.md、main vs master）互不背书。
			// 0.6.382：镜像的 404 只在声明地址是 raw 直链时才算票（见
			// deadVoteEligible）——否则「两个镜像都不代理该路径」会被当成
			// 「源没有这个文件」。
			if res.status == http.StatusNotFound && !strings.Contains(res.u, "cdn.jsdelivr.net") &&
				deadVoteEligible(res.u, cands) {
				k := readmePathKey(res.u)
				miss[k]++
				if miss[k] >= 2 {
					deadPaths[k] = true
					// 只有**所有**候选目标路径都被两源判 404 才提前判死；
					// 单一路径死掉不能终止竞速——README.md/readme.md、
					// main/master 是并列变体，慢的那个仍可能 200。
					if allDead() {
						return nil, "", true, "", errors.New("源 404")
					}
				}
			}
		case <-graceCh:
			// 0.6.335 C1：镜像全败、声明地址（raw）挂住 → 不再陪满 13s。
			return nil, "", true, "", errors.New("预览图快判死（声明地址无响应）")
		case <-ctx.Done():
			all404 = false
			return nil, "", allDead(), "", errors.New("拉取超时")
		case <-deadline:
			all404 = false
			return nil, "", allDead(), "", errors.New("拉取超时")
		}
	}
	// 0.6.382：末尾这档「回过话的候选都 404」必须由**声明候选自己 404**
	// 背书——此前声明候选超时/挂起时，两条镜像的 404 就能把好图判死
	// （图标空间站实锤）。deadPaths 那档已在投票时按来源过滤，不受影响。
	if allDead() || (declared404 && ((sawResult && all404) || (sawNonJd && nonJdAll404))) {
		return nil, "", true, "", errors.New("源 404")
	}
	return nil, "", false, "", errors.New("所有候选均不可达")
}

// looksLikeWebPage 判断缓存体是否完整 HTML 文档（GitHub 页面等）。
// 合法 HTML README 是片段（<p>/<div> 开头），完整文档（<!DOCTYPE/<html/
// <head）几乎必然是抓错了页面。
func looksLikeWebPage(b []byte) bool {
	t := strings.ToLower(strings.TrimLeft(string(b[:min(160, len(b))]), " \t\r\n"))
	return strings.HasPrefix(t, "<!doctype") || strings.HasPrefix(t, "<html") || strings.HasPrefix(t, "<head")
}

// detectImageCT 按字节内容识别安全图片 MIME（不采信上游声明）。
func detectImageCT(b []byte) string {
	m, _ := imageMimeFromBytes(b)
	return m
}

// mirrorURLByKey 镜像 key → URL 前缀。
func mirrorURLByKey(key string) string {
	for _, opt := range config.GitHubMirrorOptions() {
		if opt.Key == key {
			return opt.URL
		}
	}
	return ""
}

func mustParseURL(u string) *url.URL {
	p, _ := url.Parse(u)
	return p
}

var (
	readmeMdImgRe   = regexp.MustCompile(`(!\[[^\]]*\]\()\s*([^)\s]+)\s*(\))`)
	readmeHtmlImgRe = regexp.MustCompile(`(src=")([^"]+)(")`)
)

// rewriteRelImages 把 README 里的相对路径图片补成绝对直链。
// 社区 README 常写 `![x](docs/shot.png)`——按 README 所在目录解析
// （raw.githubusercontent 与 jsDelivr gh 的目录结构一致，直接拼路径）。
// 绝对 URL / data: / #锚点 不动。
func rewriteRelImages(body []byte, readmeURL string) []byte {
	u, err := url.Parse(readmeURL)
	if err != nil {
		return body
	}
	if u.Scheme != "https" && u.Scheme != "http" {
		return body
	}
	dirSlash := strings.LastIndex(u.Path, "/") + 1
	if dirSlash <= 0 {
		return body
	}
	base := u.Scheme + "://" + u.Host + u.Path[:dirSlash]
	abs := func(target string) string {
		t := strings.TrimSpace(target)
		if t == "" || strings.Contains(t, "://") || strings.HasPrefix(t, "#") || strings.HasPrefix(t, "data:") {
			return target
		}
		return base + path.Clean(t)
	}
	out := readmeMdImgRe.ReplaceAllStringFunc(string(body), func(m string) string {
		sub := readmeMdImgRe.FindStringSubmatch(m)
		return sub[1] + abs(sub[2]) + sub[3]
	})
	out = readmeHtmlImgRe.ReplaceAllStringFunc(out, func(m string) string {
		sub := readmeHtmlImgRe.FindStringSubmatch(m)
		return sub[1] + abs(sub[2]) + sub[3]
	})
	return []byte(out)
}

// iconFPKFallbackEligible 判断本次 resolveIcon 是否允许走「下载完整 FPK 取图标」
// 最后兜底：声明了 icon_url、下载地址存在、包体积已知且不超上限（与 0.6.685
// HEAD 门槛一致；issue #39 起不再区分后台预热/用户按需上下文）。
func iconFPKFallbackEligible(a *source.App) bool {
	return a != nil && a.IconURL != "" && a.DownloadURL != "" && a.SizeBytes > 0 && a.SizeBytes <= fpkIconMaxFPKBytes
}

// resolveIcon 按优先级取应用图标字节：两级缓存（内存 10min + 磁盘 7 天）
// → 声明的 icon_url → 仓库布局候选 → 本机已装目录。候选间并发竞速，
// GitHub 直链附 jsDelivr 镜像变体；全败走负缓存 30min（不再每次重赛）。
// iconCacheKey 图标两级缓存键（0.6.200 起含版本）：应用升级后发布者常
// 同步换图标（icon_url 指向仓库 main 分支——URL 不变、内容更新）；不带
// 版本时 7 天磁盘层会一直供旧图标（对标 FnDepot v0.6.6 修复的同款根因）。
// 版本变化 → 新 key → 重新抓取；旧条目由磁盘层容量（iconDiskMax）淘汰。
// unwrapMirrorURL 剥掉「镜像前缀 + 嵌套 https」的外层，返回内层原始 URL；
// 非嵌套形态返回空串（调用方忽略）。
func unwrapMirrorURL(u string) string {
	// 形如 https://<mirror>/https://raw.githubusercontent.com/… 的「镜像前缀」
	// 写法。注意内层 https 出现在**第二个**位置——首个 https:// 是镜像自己的
	// scheme（旧实现从 0 开始找、命中 i==0 直接放弃，等于此兜底从未生效）。
	// 0.6.326（审计 MEDIUM-2）：最短合法形态 = https://a/https://b（≥16 字节）；
	// 不足长度直接返回，否则 rest[8:] 对短串 panic（第三方源写 icon_url:"x"
	// 时每个详情页请求都会 panic serving）。
	if len(u) < 16 {
		return ""
	}
	rest := strings.ToLower(u)
	idx := strings.Index(rest[8:], "https://")
	if idx < 0 {
		return ""
	}
	inner := u[8+idx:]
	low := strings.ToLower(inner)
	if strings.HasPrefix(low, "https://") && (strings.Contains(low, "raw.githubusercontent.com/") ||
		strings.Contains(low, "github.com/") || strings.Contains(low, "cdn.jsdelivr.net/")) {
		return inner
	}
	return ""
}

func iconCacheKey(a *source.App) string {
	return a.Source + "@" + a.Name + "@" + a.Version
}

const (
	// iconFetchPerCand 单候选子超时（0.6.338 E）：直连 raw 被黑洞时
	// 5s 内必须让位，旧值 8s 会把整轮尾巴拖到 8~10s。
	iconFetchPerCand = 5 * time.Second
	// iconMirrorGrace 镜像 200 的交叉验证宽限（0.6.338 E）：旧实现把镜像
	// 200 一直挂起到全部候选结束/10s 兜底——直连 IPv4 SYN 黑洞时，镜像
	// 明明 0.9s 就拿到图，用户却要等 8~10s 图标才出现。直链 404 通常在
	// 1s 内回来，超过该窗口仍无直链证据就直接采用镜像结果。
	iconMirrorGrace = 1200 * time.Millisecond
)

func (s *Server) resolveIcon(ctx context.Context, a *source.App) ([]byte, string, error) {
	cacheKey := iconCacheKey(a)
	stalePrefix := a.Source + "@" + a.Name + "@"
	st := s.iconStore()
	if data, ctype, ok := st.Get(cacheKey); ok {
		return data, ctype, nil
	}
	// 负缓存：最近 30min 已确认所有候选失败 → 直接本机兜底/404，不重赛
	if st.IsNegative(cacheKey) {
		if data, ok := localAppIcon(a.Name); ok {
			return data, "image/png", nil
		}
		// 0.6.289：负缓存/键位移时旧版本图标兜底（显示旧图 > 空白）
		if data, ct, ok := st.GetStale(stalePrefix); ok {
			return data, ct, nil
		}
		return nil, "", errors.New("图标不存在或拉取失败")
	}
	var cands []string
	if a.IconURL != "" {
		cands = append(cands, normalizeGitHubURL(a.IconURL))
		// 0.6.326：部分源把 icon_url 写成「镜像前缀 + 原始 URL」（如
		// https://git.yylx.win/https://raw.githubusercontent.com/…）。镜像
		// 对缺失文件常回 HTML 404，必须同时尝试剥前缀后的原始地址。
		if inner := unwrapMirrorURL(a.IconURL); inner != "" {
			cands = append(cands, normalizeGitHubURL(inner))
		}
	}
	cands = append(cands, iconCandidates(a.Name, s.sourceBaseURL(a.Source))...)
	// raw 直链加 3 个最健康镜像进竞速（直连挂起时镜像兜底；0.6.338 E 由 2 提至 3）
	cands = append(cands, s.mirrorVariants(cands, 3)...)
	cands = dedupeMirrors(cands)

	// 镜像交叉验证：镜像变体形如 "<镜像前缀>https://raw.githubusercontent.com/…"，
	// 部分镜像对不存在的文件返回 200+占位图（魔数合法，无法靠魔数拒绝）。
	// 规则：① 占位图黑名单哈希直接拒；② 直链 200 直接赢；③ 镜像 200 先
	// 挂起，若同一路径的直链随后明确 404/403 → 占位图，弃用；直链彻底
	// 失联（超时，发不出明确 404）→ 镜像结果放行。
	var mirrorPrefixes []string
	for _, opt := range config.GitHubMirrorOptions() {
		if p := strings.TrimRight(opt.URL, "/"); p != "" {
			mirrorPrefixes = append(mirrorPrefixes, p+"/")
		}
	}
	stripMirror := func(u string) string {
		for _, p := range mirrorPrefixes {
			if strings.HasPrefix(u, p) {
				return u[len(p):]
			}
		}
		return u
	}
	isMirror := func(u string) bool { return stripMirror(u) != u }

	type result struct {
		u       string
		data    []byte
		ctype   string
		ok      bool
		defMiss bool // 远端明确 404/403/410
	}
	var tried []string // 诊断：失败时打印候选与结果（低音量：仅失败路径）
	ch := make(chan result, len(cands))
	for _, u := range cands {
		go func(rawURL string) {
			// 单候选 5s 子超时（0.6.338 E）：挂起的候选不拖住整体
			cctx, cancel := context.WithTimeout(ctx, iconFetchPerCand)
			data, ctype, ok, miss := fetchIconBytes(cctx, rawURL)
			cancel()
			ch <- result{u: rawURL, data: data, ctype: ctype, ok: ok, defMiss: miss}
		}(u)
	}
	// ctx 15s 封顶 + 10s 兜底防挂起候选
	deadline := time.After(10 * time.Second)
	// 0.6.338 E：首个镜像 200 起算宽限窗口，到点直接采用（除非直链已明确 404）
	var graceC <-chan time.Time
	startGrace := func() {
		if graceC == nil {
			graceC = time.After(iconMirrorGrace)
		}
	}
	defMissPaths := map[string]bool{}
	var pending []result // 挂起的镜像 200（等待直链交叉验证）
	resolved := 0
	giveUp := false
	for resolved < len(cands) && !giveUp {
		select {
		case r := <-ch:
			resolved++
			tried = append(tried, fmt.Sprintf("%s(ok=%v,miss=%v)", r.u, r.ok, r.defMiss))
			if r.defMiss {
				defMissPaths[stripMirror(r.u)] = true
				continue
			}
			if !r.ok {
				continue
			}
			if ghPlaceholderIconHash(r.data) {
				// gh-proxy 系镜像的 404 占位图（2026-09 实测三镜像同哈希）：
				// 直接拒绝并视同该路径明确 404，连带拒掉同路径其他镜像
				defMissPaths[stripMirror(r.u)] = true
				continue
			}
			if !isMirror(r.u) {
				// 0.6.201 降采样后再入缓存/返回（只缩不放，失败原样）
				data, ct, _ := downsampleIcon(r.data, r.ctype)
				st.Put(cacheKey, data, ct)
				return data, ct, nil
			}
			if defMissPaths[stripMirror(r.u)] {
				continue // 直链已明确 404 → 这是占位图
			}
			pending = append(pending, r)
			startGrace()
		case <-ctx.Done():
			giveUp = true
		case <-graceC:
			// 宽限到点：采用已挂起的镜像 200（下面统一过滤直链 404 否决）
			giveUp = true
		case <-deadline:
			giveUp = true
		}
	}
	for _, r := range pending {
		if !defMissPaths[stripMirror(r.u)] {
			// 0.6.201 降采样后再入缓存/返回
			data, ct, _ := downsampleIcon(r.data, r.ctype)
			st.Put(cacheKey, data, ct)
			return data, ct, nil
		}
	}
	// 0.6.326（审计 M-2）：本机已有图标（已装应用的 @appcenter/ui/images、
	// /var/apps 等）必须在**别名网络探测之前**命中——别名回落失败/冷缓存时
	// 最坏要付 ~20s 网络成本，而本地文件零成本，且比上游仓库图更贴近本机应用。
	if data, ok := localAppIcon(a.Name); ok {
		// 0.6.201 本地图标同样过降采样（UI 图标多为小图，零开销）
		small, ct, _ := downsampleIcon(data, "image/png")
		st.Put(cacheKey, small, ct) // 本地图标也进缓存
		return small, ct, nil
	}
	// 0.6.326d 目录名别名回落（icon_alias.go）：主链路候选全败后，若源是
	// GitHub 系，用 jsDelivr 列举仓库目录，按「归一化相等 / 唯一目录」找回
	// 目录名与 appname 不一致的图标（smartdns→SmartDNS、小松鼠→xiansongshu）。
	// 拿不到清单/无匹配/取图失败一律静默降级，维持下面的 404 行为。
	// 0.6.326：FPK 兜底与目录别名探测**并行**——两者都在等网络，串行会超出
	// 图标请求 15s 预算（便签记事本实测：别名 8s + 下载 3s + 竞速已耗尽）。
	type fpkResult struct {
		data []byte
		ct   string
		ok   bool
	}
	var fpkCh chan fpkResult
	fpkCtx, fpkCancel := context.WithCancel(ctx)
	defer fpkCancel()
	if iconFPKFallbackEligible(a) {
		fpkCh = make(chan fpkResult, 1)
		go func() {
			d, ct, ok := s.fpkIconFallback(fpkCtx, a)
			fpkCh <- fpkResult{d, ct, ok}
		}()
	}
	if adata, act, aok := s.resolveIconAlias(ctx, a, defMissPaths); aok {
		fpkCancel() // 别名已命中：停止下载，省流量
		st.Put(cacheKey, adata, act)
		return adata, act, nil
	}
	fpkPending := false
	if fpkCh != nil {
		select {
		case r := <-fpkCh:
			if r.ok {
				small, sct, _ := downsampleIcon(r.data, r.ct)
				st.Put(cacheKey, small, sct)
				return small, sct, nil
			}
		case <-time.After(3 * time.Second):
			// 预算内没等到：先按原有语义继续，末尾再等一次（不重复下载）
			fpkPending = true
		}
	}
	// 0.6.326：上游图标文件本身损坏（如整份 PNG 被 UTF-8 替换符污染、
	// 仓库 ICON.PNG 与 icon_url 同为坏文件）时的最后兜底——从发布包 FPK
	// 内取图标（根 ICON*.PNG / app.tgz → ui/images/*）。门槛与上限见
	// fpk_icon_326.go；失败静默，不改变后面「真实缺失 vs 瞬态」的判定。
	// 0.6.326（审计 326AD MED-2）：FPK 兜底只发起一次——上面已并行启动，
	// 这里只对同一 goroutine 的结果做第二轮有界等待。旧实现在 3s 超时后
	// 再同步调用一次 fpkIconFallback = 同一包下载两遍，且慢的那次可能用
	// 失败结果把成功缓存覆盖成负缓存。
	if fpkPending {
		select {
		case r := <-fpkCh:
			if r.ok {
				small, sct, _ := downsampleIcon(r.data, r.ct)
				st.Put(cacheKey, small, sct)
				return small, sct, nil
			}
		case <-time.After(5 * time.Second):
		case <-ctx.Done():
		}
	}
	// 0.6.339：最后一层确定性兜底——源仓目录名大小写变体 + 同 owner
	// 自动构建仓（apps/<name>/fnos/ICON.PNG）。只在以上全部候选失败后
	// 串行执行；规则与边界见 icon_fallback_339.go。
	if data, ct, ok := s.resolveIconFallbackExtra(ctx, a, defMissPaths); ok {
		st.Put(cacheKey, data, ct)
		return data, ct, nil
	}
	// 负缓存只认真实缺失的确定性证据（明确 404/403 或占位图拒绝）：
	// 纯网络超时（镜像风暴/限流/直连挂起）不能记负，否则健康图标会被
	// 误判缺失 30 分钟（2026-09 预热风暴实测：igame 等被瞬时故障误杀）
	if len(defMissPaths) > 0 {
		st.MarkNegative(cacheKey)
	}
	// 0.6.289 空白墙治本：本版本键竞速全败（DNS 瞬断/镜像限流/键位移）时
	// 回退磁盘层同应用旧版本图标——2026-10-06 部署风暴实锤：516 图标键位移
	// 重抓撞本地 DNS 瞬断，整面图标墙空白；旧版本条目一直躺在盘上没人取。
	if data, ct, ok := st.GetStale(stalePrefix); ok {
		return data, ct, nil
	}
	// 0.6.321 F3：区分「确定缺失」（defMiss=true：候选全有 404/403/410/占位
	// 图确定性证据）与「瞬态失败」（DNS 超时/限流/挂起）——icon handler 据此
	// 给错误响应挂短负缓存头（UI 重请放大=B10）；文案不变，只换错误类型。
	iconFailLog(a.Source+"@"+a.Name, "[iconfail] %s@%s decl=%q 候选=%s", a.Source, a.Name, a.IconURL, summarizeTried(tried))
	if len(defMissPaths) > 0 {
		return nil, "", &iconFetchErr{msg: "图标不存在或拉取失败", defMiss: true}
	}
	return nil, "", &iconFetchErr{msg: "图标不存在或拉取失败", defMiss: false}
}

// iconFailEvery 0.6.335 C3：同一应用图标失败日志的最小间隔。
// 原实现每轮预热都为同一批确证缺失的图标各打一行（42 分钟 65 行），
// 真实故障被噪声掩盖；6 小时足够让「一直失败」仍可观测。
var iconFailEvery = 6 * time.Hour

var (
	iconFailMu   sync.Mutex
	iconFailSeen = map[string]time.Time{}
)

// iconFailAllow 同一 key 在 iconFailEvery 内只允许返回 true 一次。
// 抽成函数便于单测（TTL 可改小）；表超 2000 条时顺手清过期项。
func iconFailAllow(key string) bool {
	iconFailMu.Lock()
	defer iconFailMu.Unlock()
	now := time.Now()
	if t, ok := iconFailSeen[key]; ok && now.Sub(t) < iconFailEvery {
		return false
	}
	if len(iconFailSeen) > 2000 {
		for k, t := range iconFailSeen {
			if now.Sub(t) >= iconFailEvery {
				delete(iconFailSeen, k)
			}
		}
	}
	iconFailSeen[key] = now
	return true
}

// iconFailLog 限频后的失败日志。
// summarizeTried 0.6.343：候选清单压缩打印（用户报「日志页面很乱」）。
// 原实现把 24 条候选 URL 原样展开 → 单行 3~4KB：200 行日志里 96 行超长、
// 占日志字符量 90%+，日志页一屏只能看一条，5MB 轮转也被这类行迅速吃满。
// 保留前 2 条完整 URL（排障够用）+ 总数与「确定缺失 / 网络失败」计数。
func summarizeTried(tried []string) string {
	if len(tried) == 0 {
		return "[]"
	}
	miss := 0
	for _, t := range tried {
		if strings.Contains(t, "miss=true") {
			miss++
		}
	}
	const keep = 2
	if len(tried) <= keep {
		return fmt.Sprintf("[%s]（共 %d 条，确定缺失 %d）", strings.Join(tried, " "), len(tried), miss)
	}
	return fmt.Sprintf("[%s …]（共 %d 条，确定缺失 %d / 其它 %d）",
		strings.Join(tried[:keep], " "), len(tried), miss, len(tried)-miss)
}

func iconFailLog(key, format string, args ...any) {
	if iconFailAllow(key) {
		log.Printf(format, args...)
	}
}

// iconFetchErr 区分图标确定的缺失（defMiss=true）与瞬态失败（0.6.321 F3）。
type iconFetchErr struct {
	msg     string
	defMiss bool
}

func (e *iconFetchErr) Error() string { return e.msg }

// mirrorVariants 给候选里的 raw.githubusercontent 直链附加 n 个最健康镜像前缀变体
// （声明顺序即 2026-09 实测延迟序，取前 n 个健康镜像）。
func (s *Server) mirrorVariants(cands []string, n int) []string {
	rawCnt := 0
	for _, u := range cands {
		if strings.HasPrefix(u, "https://raw.githubusercontent.com/") {
			rawCnt++
		}
	}
	if rawCnt == 0 || n <= 0 {
		return nil
	}
	urlByKey := map[string]string{}
	for _, opt := range config.GitHubMirrorOptions() {
		urlByKey[opt.Key] = opt.URL
	}
	// 镜像 key 选择：健康数据有 ok 镜像 → 按吞吐序；健康数据冷（重启后
	// 首探未完成）→ 退回声明顺序前 n 个作 best-effort 候选。没有这一步，
	// raw 黑洞窗口内竞速只剩 raw+jsDelivr（jsDelivr 对未收录仓库 301 回
	// raw，形同虚设）→ 全候选同主机全超时（GenOffice 2026-09-23 实锤）。
	// conversun 只代理 conversun 仓库，不能当通用镜像（别仓库恒 404，
	// 会污染 404 证据），一律排除。
	var keys []string
	if ordered := s.ghOrderedKeys(); len(ordered) > 0 {
		keys = ordered
	} else {
		for _, opt := range config.GitHubMirrorOptions() {
			if opt.URL == "" || opt.Key == "conversun" {
				continue
			}
			keys = append(keys, opt.Key)
		}
	}
	var out []string
	used := 0
	for _, key := range keys {
		if key == "conversun" {
			continue
		}
		prefix, ok := urlByKey[key]
		if key == "custom" {
			prefix, ok = "", false
			if s.cfg() != nil {
				prefix, ok = ensureTrailingSlash(s.cfg().CustomGitHubMirror), s.cfg().CustomGitHubMirror != ""
			}
		}
		if !ok || prefix == "" {
			continue
		}
		for _, u := range cands {
			if strings.HasPrefix(u, "https://raw.githubusercontent.com/") {
				out = append(out, prefix+u)
			}
		}
		used++
		if used >= n {
			break
		}
	}
	return out
}

// dedupeMirrors 对 raw.githubusercontent 直链附 jsDelivr 镜像变体，并去重。
func dedupeMirrors(cands []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(cands)*2)
	for _, u := range cands {
		if seen[u] {
			continue
		}
		seen[u] = true
		out = append(out, u)
		if m := jsDelivrMirror(u); m != "" && !seen[m] {
			seen[m] = true
			out = append(out, m)
		}
	}
	return out
}

// jsDelivrMirror 把 raw.githubusercontent.com/o/r/<branch>/path 映射为
// cdn.jsdelivr.net/gh/o/r/path（jsDelivr 走默认分支，社区仓库基本都是 main）。
func jsDelivrMirror(rawURL string) string {
	u, err := url.Parse(rawURL)
	if err != nil || u.Host != "raw.githubusercontent.com" {
		return ""
	}
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	if len(parts) < 4 {
		return ""
	}
	// 正确格式：/gh/owner/repo@branch/路径（把分支当路径段会 301/挂起）
	return "https://cdn.jsdelivr.net/gh/" + parts[0] + "/" + parts[1] + "@" + parts[2] + "/" + strings.Join(parts[3:], "/")
}

// ghPlaceholderIconHashes gh-proxy 系镜像对不存在文件返回的 404 占位图
// （2026-09 实测 hk/cdn/gh-proxy.com 三镜像字节一致）。合法社区图标
// 与占位图逐字节相同的概率可忽略；发现新变体往这里加。
var ghPlaceholderIconHashes = map[string]bool{
	"0e1557067c76e6e86a5f95264daa32aa43ae0764045f8172e14fbebb785aee3a": true,
}

func ghPlaceholderIconHash(data []byte) bool {
	if len(data) != 40528 {
		return false
	}
	sum := sha256.Sum256(data)
	return ghPlaceholderIconHashes[hex.EncodeToString(sum[:])]
}

// repairPngUTF8Mangle 修复「PNG 签名首字节被 UTF-8 转码」的上游坏图：
// 原始 0x89 被写成 U+FFFD（EF BF BD），后续 7 字节签名与 IHDR 完好
// （实测 cmbya/FnDepot 的 assets/icons/ZJJX.png 即此类；浏览器同样渲染不出）。
//
// 只放行结构可验证的字节：IHDR 长度=13、类型=IHDR、CRC 自洽。任何一项
// 不符都返回 nil（保持原样 → 仍由 looksLikeImage 拒收），避免把 HTML/JSON
// 错误体或其它损坏数据"修"成图片。
func repairPngUTF8Mangle(b []byte) []byte {
	const mangled = "\xEF\xBF\xBDPNG\r\n\x1a\n"
	if len(b) <= len(mangled) || string(b[:len(mangled)]) != mangled {
		return nil
	}
	rest := b[3:] // 去掉 U+FFFD：剩 7 字节签名（PNG\r\n\x1a\n）+ chunks
	if len(rest) < 32 {
		return nil
	}
	// rest[0:7] 是签名余部；IHDR 长度在 rest[7:11]，类型在 rest[11:15]，
	// CRC 在 rest[28:32]（IHDR 4 + 数据 13 = 17 字节的校验）。
	if binary.BigEndian.Uint32(rest[7:11]) != 13 || string(rest[11:15]) != "IHDR" {
		return nil
	}
	if crc32.ChecksumIEEE(rest[11:28]) != binary.BigEndian.Uint32(rest[28:32]) {
		return nil
	}
	out := make([]byte, len(rest)+1)
	out[0] = 0x89
	copy(out[1:], rest)
	return out
}

// looksLikeImage 魔数校验真实图片字节。镜像对不存在的文件会返回
// 200+损坏字节（PNG 头 0x89 被转码成 U+FFFD）、源数据也可能把
// icon_url 错写成 README.md——200 状态码不可信，魔数才是终审。
func looksLikeImage(b []byte) bool {
	switch {
	case len(b) > 8 && b[0] == 0x89 && b[1] == 'P' && b[2] == 'N' && b[3] == 'G':
		return true
	case len(b) > 3 && b[0] == 'G' && b[1] == 'I' && b[2] == 'F' && b[3] == '8':
		return true
	case len(b) > 4 && b[0] == 0xFF && b[1] == 0xD8:
		return true
	case len(b) > 12 && b[0] == 'R' && b[1] == 'I' && b[2] == 'F' && b[3] == 'F' &&
		b[8] == 'W' && b[9] == 'E' && b[10] == 'B' && b[11] == 'P':
		return true
	case len(b) > 4 && b[0] == 0x00 && b[1] == 0x00 && b[2] == 0x01 && b[3] == 0x00:
		return true // BMP / ICO
	}
	t := strings.TrimSpace(string(b[:min(64, len(b))]))
	return strings.HasPrefix(t, "<svg") || strings.HasPrefix(t, "<?xml")
}

// sniffImageMime 按字节内容派生安全图片 MIME；认不出返回空。
func sniffImageMime(b []byte) string {
	m, _ := imageMimeFromBytes(b)
	return m
}

// fetchIconBytes 拉取远端字节（整体由 ctx 封顶）。
// 返回 (data, ctype, ok, defMiss)：defMiss=true 表示远端明确
// 404/403/410（供镜像交叉验证判定占位图）。
func fetchIconBytes(ctx context.Context, rawURL string) ([]byte, string, bool, bool) {
	// 安全（2026-09-27 审核）：icon_url 由源数据提供（发布者可控），
	// 图标预热在启动时自动批量触发——非公共地址一律拒绝（防 SSRF）。
	if host, gerr := netguard.PublicTrusted(rawURL); gerr != nil {
		// 0.6.321 F1：host 级聚合（DNS 抖动窗口内同主机只留首条+窗口末聚合行）
		logagg.Default.Record("icon", host, "跳过（安全策略）%s: %v", netx.RedactURL(rawURL), gerr)
		return nil, "", false, false
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, "", false, false
	}
	resp, err := upstreamClient.Do(req)
	if err != nil {
		return nil, "", false, false
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusNotFound, http.StatusForbidden, http.StatusGone:
		return nil, "", false, true
	case http.StatusOK:
		// 继续
	default:
		return nil, "", false, false
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil || len(body) == 0 {
		return nil, "", false, false
	}
	// 0.6.326：上游把 PNG 首字节 0x89 经 UTF-8 转码成 EF BF BD（U+FFFD）——
	// 严格校验 IHDR+CRC 后就地修复；不合格字节原样返回（下面魔数仍会拒）。
	if fixed := repairPngUTF8Mangle(body); fixed != nil {
		body = fixed
	}
	// H-1（2026-12-21）：按字节派生安全 MIME（不采信上游 Content-Type；
	// xhtml+xml/HTML 等一律不可能被当成图标，非真实图片判无效候选）。
	// 0.6.326：**不记 defMiss**——镜像限流/风控偶尔会回 HTML 200，若按
	// 确定性缺失处理会把它误写 30min 负缓存（图标整块消失）。
	mime, ok := imageMimeFromBytes(body)
	if !ok {
		return nil, "", false, false
	}
	return body, mime, true, false
}

// normalizeGitHubURL 把 github.com blob 页面链接归一化为 raw 直链。
func normalizeGitHubURL(rawURL string) string {
	u, err := url.Parse(rawURL)
	if err != nil || !strings.HasSuffix(u.Host, "github.com") {
		return rawURL
	}
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	for i, seg := range parts {
		if seg == "blob" && i+2 < len(parts) {
			filePath := strings.Join(parts[i+2:], "/")
			return "https://raw.githubusercontent.com/" + parts[0] + "/" + parts[1] + "/" + parts[i+1] + "/" + filePath
		}
	}
	return rawURL
}

// sourceBaseURL 按源名查配置里的源地址。
func (s *Server) sourceBaseURL(name string) string {
	if s == nil || s.cfg() == nil {
		return ""
	}
	for _, sr := range s.cfg().Sources {
		if sr.Name == name {
			return strings.TrimRight(sr.URL, "/")
		}
	}
	return ""
}

// iconCandidates 按 FnDepot 仓库布局推导候选图标地址：<appname>/ICON.PNG 等。
func iconCandidates(appName, sourceBase string) []string {
	if sourceBase == "" {
		return nil
	}
	u, err := url.Parse(sourceBase)
	if err != nil || u.Host == "" {
		// 无协议裸域名（如 github.com/Owner/Repo）：补 https
		if strings.Contains(sourceBase, "github.com/") {
			u, _ = url.Parse("https://" + sourceBase)
		} else {
			return nil
		}
	}
	var base string
	if strings.HasSuffix(u.Host, "github.com") {
		parts := strings.Split(strings.Trim(u.Path, "/"), "/")
		if len(parts) < 2 {
			return nil
		}
		// raw 接口要求具体分支（HEAD 无效），main/master 都试
		baseMain := "https://raw.githubusercontent.com/" + parts[0] + "/" + parts[1] + "/main/"
		baseMaster := "https://raw.githubusercontent.com/" + parts[0] + "/" + parts[1] + "/master/"
		return []string{
			baseMain + appName + "/ICON.PNG",
			baseMain + appName + "/ICON_256.PNG",
			baseMain + appName + "/icon.png",
			baseMain + "ICON.PNG",
			baseMaster + appName + "/ICON.PNG",
			baseMaster + "ICON_256.PNG",
		}
	}
	base = strings.TrimSuffix(sourceBase, path.Base(sourceBase))
	if !strings.HasSuffix(base, "/") {
		base += "/"
	}
	return []string{
		base + appName + "/ICON.PNG",
		base + appName + "/ICON_256.PNG",
		base + appName + "/icon.png",
		base + "ICON.PNG",
		base + "ICON_256.PNG",
	}
}

// localAppIcon 读本机已装应用目录的图标（/vol1/@appcenter/<app>/ui/images/）。
// localAppIcon 本机已装应用的 UI 图标（面板图标 404 或无源条目时兜底）：
// ① 用户空间 /vol1/@appcenter/<app>/ui/images（FPK 标准布局）；
// ② 0.6.320 补系统空间 /var/apps/<app>/——trim.* 等 15 个官方系统应用
// 的图标地址是面板相对路径（/app-center-static/…），需 ost 登录态才能抓，
// 0.6.255 面板账号通道移除（纯 OAuth）后恒 404，本地兜底是唯一来源
// （系统空间布局：图标在应用根目录，部分也带 ui/images）。
func localAppIcon(appName string) ([]byte, bool) {
	return localAppIconFrom(appName, []string{
		filepath.Join(appCenterDir, appName, "ui", "images"),
		filepath.Join(sysAppDir, appName),
		filepath.Join(sysAppDir, appName, "ui", "images"),
	})
}

func localAppIconFrom(appName string, dirs []string) ([]byte, bool) {
	// 安全（2026-09-27 审核）：appName 来自源数据，含路径分隔符时
	// 拒读（防目录穿越探测）。
	if appName == "" || strings.ContainsAny(appName, "/\\") || appName == "." || appName == ".." {
		return nil, false
	}
	for _, dir := range dirs {
		for _, f := range []string{
			// ICON.PNG 是 fnOS FPK 应用的标准图标名，优先
			"ICON.PNG", "ICON.png", "icon_256.png", "icon-256.png",
			"icon_0_256.png", "icon_256.PNG", "icon.png", "icon_0.png",
			"icon-64.png", "icon_64.png",
		} {
			if b, err := os.ReadFile(filepath.Join(dir, f)); err == nil && len(b) > 0 {
				return b, true
			}
		}
	}
	return nil, false
}

// appDiagnostic 应用诊断（0.6.269，M4 排障能力；契约 = 前端
// ReportFailureDialog/fetchDiagnostic，此前 501 桩导致「上报」按钮恒败）：
// GET /api/apps/{key}/diagnostic?step=<步骤>&error=<错误> →
// {report: {app, display_name, version, arch, app_type, failed_step,
//
//	error_message, log_tail, log_truncated, store_version, platform,
//	timestamp}, issue_url}。只读收集，不改动任何状态。
func (s *Server) appDiagnostic(w http.ResponseWriter, r *http.Request) {
	key := r.PathValue("key")
	step := r.URL.Query().Get("step")
	errMsg := r.URL.Query().Get("error")

	ai, ok := s.catalogByKey(key)
	appname, displayName := key, key
	if ok {
		appname, displayName = ai.AppName, ai.DisplayName
	}
	version := ""
	appType := ""
	if ok {
		version = ai.InstalledVersion
		if version == "" {
			version = ai.LatestVersion
		}
		appType = ai.AppType
	}

	arch := "x86"
	if runtime.GOARCH == "arm64" || runtime.GOARCH == "arm" {
		arch = "ARM"
	}
	lines, truncated := diagnosticLogTail(appname, 2000, 50, 8000)
	fnosVersion, kernel := diagnosticSystemVersions()

	report := map[string]any{
		"app":           appname,
		"display_name":  displayName,
		"version":       version,
		"arch":          arch,
		"app_type":      appType,
		"failed_step":   step,
		"error_message": errMsg,
		"error_code":    diagnosticErrorCode(errMsg),
		"log_tail":      strings.Join(lines, "\n"),
		"log_truncated": truncated,
		"store_version": s.Version,
		"platform":      "fnos",
		"fnos_version":  fnosVersion,
		"kernel":        kernel,
		"timestamp":     time.Now().Format(time.RFC3339),
	}
	// 0.6.617：失败弹窗的「打开应用中心」入口。后端解析本机面板基址；
	// 回环地址（127.0.0.1/localhost）由前端换成当前 origin——用户浏览器
	// 未必能访问 Moo 进程视角的回环地址。
	appCenterURL := ""
	baseURL := ""
	if cfg := s.cfg(); cfg != nil {
		baseURL = cfg.PanelBaseURL
	}
	if base := strings.TrimSpace(panel.ResolveBaseCached(baseURL).URL); base != "" {
		appCenterURL = strings.TrimRight(base, "/") + "/app-center"
	}
	// 0.6.610：上报落到 Moo 自己的仓库。此前默认指向 FnDepot（应用源索引仓），
	// 安装/升级失败属于 Moo 的链路，报到索仓会绕一圈才回到我们这里。
	writeJSON(w, map[string]any{
		"report":         report,
		"issue_url":      "https://github.com/Blue-Mink/moo/issues/new",
		"app_center_url": appCenterURL,
	})
}

// diagnosticSystemVersions 读取 fnOS 版本与内核（只读；读不到给空串，不影响上报）。
func diagnosticSystemVersions() (fnos, kernel string) {
	if b, err := os.ReadFile("/usr/trim/etc/version"); err == nil {
		fnos = strings.TrimSpace(string(b))
	}
	if b, err := os.ReadFile("/proc/sys/kernel/osrelease"); err == nil {
		kernel = strings.TrimSpace(string(b))
	}
	return fnos, kernel
}

// diagnosticKnownCodes 是 Moo 会翻译成中文提示的平台错误码。日志里虽然也有，
// 但单列成字段更利于 issue 按码检索（10500 忙 / 10900 签名确认 / 10100 包缺失…）。
var diagnosticKnownCodes = []int{10030, 10050, 10100, 10371, 10500, 10900, 16006, 19000}

func diagnosticErrorCode(msg string) int {
	for _, tok := range regexp.MustCompile(`\d{4,5}`).FindAllString(msg, -1) {
		n, err := strconv.Atoi(tok)
		if err != nil {
			continue
		}
		for _, c := range diagnosticKnownCodes {
			if n == c {
				return n
			}
		}
	}
	return 0
}

// diagnosticLogTail 读 Moo 日志尾部 scanLines 行，取最近 maxLines 条提及
// appname（大小写不敏感）的行；拼接超过 maxBytes 时截断并置 truncated。
// 文件缺失/无命中返回空切片。
func diagnosticLogTail(appname string, scanLines, maxLines, maxBytes int) ([]string, bool) {
	dir := dataDirOf(nil)
	logPath := resolveMooLogPath(dir)
	f, err := os.Open(logPath)
	if err != nil {
		return []string{}, false
	}
	defer f.Close()
	var all []string
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for sc.Scan() {
		all = append(all, sc.Text())
		if len(all) > scanLines {
			all = all[len(all)-scanLines:]
		}
	}
	needle := strings.ToLower(appname)
	var hit []string
	for i := len(all) - 1; i >= 0 && len(hit) < maxLines; i-- {
		if strings.Contains(strings.ToLower(all[i]), needle) {
			hit = append([]string{all[i]}, hit...)
		}
	}
	truncated := false
	joined := strings.Join(hit, "\n")
	if len(joined) > maxBytes {
		joined = joined[:maxBytes]
		hit = strings.Split(joined, "\n")
		truncated = true
	}
	return hit, truncated
}

// jsonUnmarshal 小工具。
func jsonUnmarshal(b []byte, v any) error { return json.Unmarshal(b, v) }

// bumpLocalInstalls 本机安装/更新次数加一并持久化（下载量展示回退链用）。
func (s *Server) bumpLocalInstalls(appName string) {
	if appName == "" {
		return
	}
	if s.cfg().LocalInstalls == nil {
		s.cfg().LocalInstalls = make(map[string]int)
	}
	s.cfg().LocalInstalls[appName]++
	_ = s.cfg().Save(dataDirOf(s))
}

// sseRunOp 启动长操作并以 SSE 事件流式回报进度（前端 ProgressOverlay 消费）。
// 终态必须按操作 ID 从 history 取回：操作结束时「清空 current + 入 history」
// 是同一把锁内的原子动作，700ms 轮询可能恰好错过 running→error 的窗口，
// 只看 Current()==nil 会把失败误报成「完成」（2026-09-25 实锤：kspeeder
// 升级失败、fnlogpush 下载失败，SSE 却都发了 done）。
//
// SSE_RESUME（2026-11-21，B 方案）：首条事件改在 Ops.Start 之后发，并带上
// "id": <opID>——移动端断流后客户端凭它 GET /api/operations/{id}/events 续传；
// 轮询循环抽成 sseFollowOp，与续传端点共用同一套事件格式与幂等终态副作用。
// opCancel POST /api/ops/{id}/cancel（admin）：真取消排队中/运行中的操作（0.6.587）。
func (s *Server) opCancel(w http.ResponseWriter, r *http.Request) {
	v, err := s.Ops.Cancel(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusNotFound, err)
		return
	}
	writeJSON(w, map[string]any{"op": v})
}

func (s *Server) sseRunOp(r *http.Request, w http.ResponseWriter, f http.Flusher, kind, target string, fn func(ctx context.Context, progress func(string, float64)) error) {
	view, err := s.Ops.StartUnique(kind, target, fn)
	if err != nil {
		if errors.Is(err, operation.ErrOpBusy) {
			// 同一应用已有长操作：用 SSE 事件告知（而不是 HTTP 409），
			// 前端流解析不分叉，existing_op 可用于提示/跳转（0.6.616）。
			sseSend(w, f, map[string]any{"step": "error", "busy": true, "existing_op": view.ID,
				"error": "该应用已有操作正在进行，请等当前操作结束或先取消"})
			return
		}
		sseSend(w, f, map[string]any{"step": "error", "error": err.Error()})
		return
	}
	sseSend(w, f, opEvent(view.ID, map[string]any{"step": kind, "progress": 0, "message": "启动…"}))
	// announce=false：首条事件上面已发，循环内不再补发当前状态。
	s.sseFollowOp(r.Context(), w, f, view.ID, false)
}
