package api

// 0.6.253：官方应用中心 OAuth 免登录通道接线。
//
// 背景：官方目录/详情此前只走面板 WS 登录（账号密码 → 限流 errno 131072 →
// 0.6.252 退避）。面板 /signin 的 OAuth 2.0 + PKCE 授权页允许 iframe 嵌入
// （无 X-Frame-Options/CSP，2026-10-03 实测），授权后 Bearer token 走
// /ogh/ac/h 代理直调同一批 appcenter 端点，token 1h + refresh 自动续期，
// 与面板登录限流完全解耦。
//
// 策略：OAuth 会话有效时目录/详情/安装查询走 OAuth；会话缺失或 OAuth 拉取
// 失败时回退面板 WS 通道（含 0.6.252 失败退避），双通道行为对用户透明。

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"strings"
	"time"

	"moo/internal/official"
	"moo/internal/panel"
)

// errOfficialNotConnected 官方源未连接（OAuth 未授权且无面板账号）时的
// 统一错误文案——目录行/详情/安装入口都会透传这条提示引导用户去授权。
var errOfficialNotConnected = errors.New("官方应用中心未连接：请点「应用源 → 飞牛应用中心 → 🔑」完成授权")

// WireOfficialOAuth 把 OAuth 免登录通道接到官方目录抓取链路上。
// 0.6.255：官方源 = 纯 OAuth。会话有效走免登录通道；会话缺失且面板无账号
// （账号已随 0.6.255 移除）→ 返回明确的「未连接」错误（不再静默回退）。
func WireOfficialOAuth(s *Server) {
	if s == nil || s.Official == nil || s.Panel == nil {
		return
	}
	store := s.officialStoreV()
	p := s.Panel

	origList := p.listApps
	p.listApps = func(ctx context.Context) ([]panel.PanelApp, error) {
		apps, err, ok := store.oauthPanelAppsErr(ctx)
		if ok {
			return apps, nil
		}
		// 会话有效但 /ogh 拉取失败 → 透传真实错误（区别于「未连接」）。
		if err != nil {
			return nil, err
		}
		if !p.Enabled() {
			return nil, errOfficialNotConnected
		}
		return origList(ctx)
	}
	origDetail := p.detailFn
	// 0.6.660：带版本查询；OAuth 通道若返回的详情版本对不上目录版本
	// （或压根没有版本）则视为不可信，回退到面板按版本查询。
	p.detailFn = func(ctx context.Context, appName, version string) (*panel.PanelDetail, error) {
		if d, ok := store.oauthDetail(ctx, appName, version); ok && d != nil {
			if version == "" || paramsVersionEqual(d.Version, version) {
				return d, nil
			}
		}
		if !p.Enabled() {
			return nil, errOfficialNotConnected
		}
		return origDetail(ctx, appName, version)
	}
	// 0.6.259：官方目录专用端点（GET /api/official/apps，OAuth 对话框用）此前只走
	// OAuth Manager，老面板无会话时 502。同样接上面板账号兜底（转换 PanelApp→StoreApp）。
	store.fallback = func(ctx context.Context) ([]official.StoreApp, error) {
		if !p.Enabled() {
			return nil, errOfficialNotConnected
		}
		list, err := origList(ctx)
		if err != nil {
			return nil, err
		}
		out := make([]official.StoreApp, 0, len(list))
		for _, a := range list {
			out = append(out, official.StoreApp{
				AppName: a.AppName, Name: a.Name, Version: a.Version, Icon: a.Icon,
				Download: a.Download, Source: a.Source, SourceID: a.SourceID,
				Status: a.Status, Docker: a.Docker, Beta: a.Beta, Tags: a.Tags,
			})
		}
		return out, nil
	}
	log.Printf("官方应用中心：OAuth 免登录通道已接线（0.6.259：无 OAuth 时面板账号兜底）")
}

// paramsVersionEqual 版本比较（容忍 v 前缀与 -N 修订后缀，供 0.6.660 详情版本校验用）。
func paramsVersionEqual(a, b string) bool {
	return strings.TrimSpace(a) == strings.TrimSpace(b) || strictVersionEqual(a, b)
}

// hasOAuthSession 会话存在且可用：access 未过期（快速路径），或 access 已过期
// 但 refresh_token 仍在（Manager.Do 会内联自动刷新）。
//
// 0.6.312 修复：旧实现要求 access 未过期——过期 token 永远到不了 Do 的刷新分支，
// 官方源在授权后约 1 小时（access 有效期）必然转「未连接」，用户被迫反复重新
// 授权（refresh_token 明明有效却用不上）。
func (s *officialStore) hasOAuthSession() bool {
	sess := s.mgr.Session()
	if sess == nil || sess.AccessToken == "" {
		return false
	}
	if sess.Valid(time.Now()) {
		return true
	}
	return sess.RefreshToken != ""
}

// hadOAuthSession 曾经授权过（会话里仍有 access token，过期与否不计）。
//
// 0.6.326（M-1）：official_session_expired 只对「接通过官方源」的用户有意义。
// 从未授权的纯社区源用户，面板通道恒报「未连接」且目录 0 条 —— 旧判定
// （errStr != "" || apps == 0）会在首个轮次立刻推一条与事实不符的失效告警，
// 此后每 6h 复推。这里用「会话仍在」而不是「会话有效」：access 过期但
// refresh 失败/失效（真·需要重新授权）时仍应告警。
func (s *officialStore) hadOAuthSession() bool {
	if s == nil || s.mgr == nil {
		return false
	}
	sess := s.mgr.Session()
	return sess != nil && sess.AccessToken != ""
}

// oauthPanelApps 从 OAuth 通道拉全量官方目录并转成 panel.PanelApp。
// 仅当会话有效且拉取成功且非空时返回 ok=true。
func (s *officialStore) oauthPanelApps(ctx context.Context) ([]panel.PanelApp, bool) {
	if !s.hasOAuthSession() {
		return nil, false
	}
	apps, err := s.list(ctx)
	if err != nil || len(apps) == 0 {
		return nil, false
	}
	return s.convertPanelApps(apps), true
}

// oauthPanelAppsErr 同 oauthPanelApps，但返回底层真实错误（区分
// 「会话有效但 /ogh 拉取失败」与「未连接」，便于给诚实报错）。
// ok=false 且 err=nil = 未连接或拉空（由调用方判定）。
func (s *officialStore) oauthPanelAppsErr(ctx context.Context) (apps []panel.PanelApp, err error, ok bool) {
	if !s.hasOAuthSession() {
		return nil, nil, false
	}
	list, err := s.list(ctx)
	if err != nil {
		return nil, err, false
	}
	if len(list) == 0 {
		return nil, nil, false
	}
	return s.convertPanelApps(list), nil, true
}

func (s *officialStore) convertPanelApps(apps []official.StoreApp) []panel.PanelApp {
	out := make([]panel.PanelApp, 0, len(apps))
	for _, a := range apps {
		out = append(out, panel.PanelApp{
			SourceID: a.SourceID,
			AppName:  a.AppName,
			Name:     a.Name,
			Tags:     a.Tags,
			Icon:     a.Icon,
			Download: a.Download,
			Version:  a.Version,
			Beta:     a.Beta,
			Docker:   a.Docker,
			Status:   a.Status,
			Source:   a.Source,
		})
	}
	return out
}

// oauthDetail 从 OAuth 通道拉单个应用详情（与面板 app/detail 同端点同构）。
func (s *officialStore) oauthDetail(ctx context.Context, appName, version string) (*panel.PanelDetail, bool) {
	if !s.hasOAuthSession() {
		return nil, false
	}
	// 0.6.661：带目录版本查询，避免命中同名的「已装包」记录（身份串源）。
	detail, err := s.mgr.StoreDetail(ctx, appName, version)
	if err != nil || len(detail) == 0 {
		return nil, false
	}
	b, err := json.Marshal(detail)
	if err != nil {
		return nil, false
	}
	var d panel.PanelDetail
	if err := json.Unmarshal(b, &d); err != nil {
		return nil, false
	}
	return &d, true
}
