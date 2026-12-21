// Package pipeline 编排 Moo 的安装/升级/卸载操作流：
// 源应用 → 本地 FPK（复用下载或直下）→ daemon 暂存 → 向导自动填充 → 安装任务 → 验证。
package pipeline

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"moo/internal/attribution"
	"moo/internal/operation"
	"moo/internal/platform"
	"moo/internal/source"
	"moo/internal/task"
)

// ProgressFn 是进度回调（消息 + 0-100）。
type ProgressFn func(msg string, pct float64)

// Pipeline 聚合管道依赖。
type Pipeline struct {
	Src       *source.Manager
	Staging   string // 临时 FPK 目录（{dataDir}/staging）
	Downloads string // 已下载 FPK 目录（{dataDir}/downloads）
	// FallbackDownloads 兜底下载目录（0.6.617）：用户配置的下载目录可能因
	// 卷未挂载/权限变更而不可写；此时自动回退到这里，并把原因报到进度里，
	// 不再让用户只看到「全部候选失败」。
	FallbackDownloads string
	Engine            *task.Engine // 统一下载引擎（aria2 多连接 + 镜像候选 + 续传）
	// FPKCandidates 生成 GitHub FPK 候选 URL 顺序（可选；nil = 仅直连）
	FPKCandidates func(app *source.App) []string
	// InstallVolumeFn 返回设置「应用安装位置」配置的用户卷（>0=指定；
	// 返回 0 或 nil = 未设置 → 平台 DefaultVolume 探测/诚实报错）。
	// 0.6.325：由 api 层注入，pipeline 不反向依赖 config/api。
	// 只作用于新装；升级沿用应用当前所在卷（UpgradeFpk 内部逻辑）。
	InstallVolumeFn func() int
	// StartAfterInstallFn 返回设置「安装后自动启动」（0.6.613）。
	// nil = 默认 true（与官方 cloud 通道历史行为一致）。
	StartAfterInstallFn func() bool
	// Gate 平台通道闸门（0.6.347）：下载阶段可并行，但暂存/安装/升级/
	// 卸载/启停必须经这道容量 1 的闸门串行（daemon 任务表只容得下一个任务）。
	// nil = 不加锁（单测/老路径）。
	Gate *operation.Gate
	// Ledger 安装账本（2026-12-11）：成功安装/升级后记录「哪个源装的、什么
	// 版本」，卸载后清账——同名应用归属的确定性证据。nil = 不记账。
	Ledger *attribution.Ledger
}

// enterPlatform 进入平台通道：先让出队列并发额度（下载阶段已结束），
// 再按先进先出排队；需要等待时报告「前面还有 N 个任务」。
// 返回 release（幂等），调用方用 defer 释放。
func (p *Pipeline) enterPlatform(ctx context.Context, progress ProgressFn, waitMsg string, pct float64) (func(), error) {
	if p.Gate == nil {
		return func() {}, nil
	}
	operation.Detach(ctx)
	release, err := p.Gate.Acquire(ctx, func(pos int) {
		progress(fmt.Sprintf("%s（前面还有 %d 个任务）…", waitMsg, pos), pct)
	})
	if err != nil {
		return nil, fmt.Errorf("等待平台通道失败: %w", err)
	}
	return release, nil
}

func New(src *source.Manager, staging, downloads string) *Pipeline {
	_ = os.MkdirAll(staging, 0o755)
	_ = os.MkdirAll(downloads, 0o755)
	return &Pipeline{Src: src, Staging: staging, Downloads: downloads}
}

// SetDownloads 运行时切换已下载 FPK 目录（设置页「FPK 下载目录」选择器用）。
// 调用方负责先迁移旧目录缓存文件。
func (p *Pipeline) SetDownloads(dir string) {
	_ = os.MkdirAll(dir, 0o755)
	p.Downloads = dir
}

// SetFallbackDownloads 设置兜底下载目录（0.6.617）。
func (p *Pipeline) SetFallbackDownloads(dir string) { p.FallbackDownloads = dir }

// SetLedger 注入安装账本（2026-12-11）。
func (p *Pipeline) SetLedger(l *attribution.Ledger) { p.Ledger = l }

// recordInstall 安装/升级确定成功后记账。账本只作补充证据：写入失败仅告警，
// 返回值永远不影响安装结果。
func (p *Pipeline) recordInstall(app *source.App, staged *platform.StagedPackage) {
	if p.Ledger == nil || app == nil || staged == nil {
		return
	}
	p.Ledger.Record(attribution.Entry{
		AppName: staged.AppName,
		Source:  app.Source,
		Version: staged.Version,
		Sha256:  app.Sha256,
	})
}

// dirWritable 用「建目录 + 临时文件」实测目录可写（0.6.617）。
// 只依赖 os 权限位不够：只读挂载/配额满/父目录不可写都会在真正落盘时失败。
func dirWritable(dir string) error {
	if strings.TrimSpace(dir) == "" {
		return errors.New("目录为空")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".moo-write-test-*")
	if err != nil {
		return err
	}
	name := f.Name()
	_ = f.Close()
	_ = os.Remove(name)
	return nil
}

// DirWritable 导出版本（api 设置页探测用；同一个判定口径）。
func DirWritable(dir string) error { return dirWritable(dir) }

// resolveDownloadDir 返回本次下载实际可用的目录（0.6.617）：
// 首选 Downloads；不可写时回退 FallbackDownloads，并通过 progress 明示，
// 两处都不可写才报错（文案带可执行建议，而不是笼统的下载失败）。
func (p *Pipeline) resolveDownloadDir(progress ProgressFn) (string, error) {
	primaryErr := dirWritable(p.Downloads)
	if primaryErr == nil {
		return p.Downloads, nil
	}
	fallback := strings.TrimSpace(p.FallbackDownloads)
	if fallback != "" && fallback != p.Downloads {
		if ferr := dirWritable(fallback); ferr == nil {
			log.Printf("[download] 下载目录 %s 不可写（%v），本次回退 %s", p.Downloads, primaryErr, fallback)
			if progress != nil {
				progress(fmt.Sprintf("下载目录 %s 不可写，已临时改用 %s", p.Downloads, fallback), 3)
			}
			return fallback, nil
		} else {
			return "", fmt.Errorf("下载目录 %s 不可写（%v），兜底目录 %s 也不可写（%v）；请在设置页更换 FPK 下载目录", p.Downloads, primaryErr, fallback, ferr)
		}
	}
	return "", fmt.Errorf("下载目录 %s 不可写（%v）；请在设置页更换 FPK 下载目录", p.Downloads, primaryErr)
}

// checkStagedAppIdentity 防「源条目 appname 与包内 manifest appname 不一致」（0.6.684）：
// 典型如源条目声明 fnmonitor，但 FPK manifest 的 appname 已改成 fnmonitor.appstore——
// 平台会把包装成另一个应用身份，原条目永远显示「有更新」，更新动作每次回
// 「已安装 X，无需重复安装」，形成永远消不掉的假更新循环。
// 大小写差异（源条目 gitea vs manifest Gitea）是既有源数据惯例，EqualFold 放行。
func checkStagedAppIdentity(app *source.App, staged *platform.StagedPackage) error {
	if app == nil || staged == nil {
		return nil
	}
	want := strings.TrimSpace(app.Name)
	got := strings.TrimSpace(staged.AppName)
	if want == "" || got == "" || strings.EqualFold(want, got) {
		return nil
	}
	return fmt.Errorf("安装包身份不一致：源条目应用名为 %s，但安装包 manifest 声明的应用名为 %s——继续会装到另一个应用身份，导致「有更新」永远无法消除；本次已取消，请向源维护者反馈该源条目 appname 有误，或改用其他来源", want, got)
}

// Install 从源安装（或升级）应用，向导参数自动填充，全流程阻塞至完成。
func (p *Pipeline) Install(ctx context.Context, sourceName, appName string, progress ProgressFn) error {
	return p.InstallWithParams(ctx, sourceName, appName, nil, progress)
}

// InstallOptions 安装/升级选项（0.6.681）：可选的用户授权范围决策。
// UserAccess 为 nil 表示调用方未给出 trim.file.userAccess 决策（不代授权）。
type InstallOptions struct {
	Params     []platform.WizardParam
	UserAccess *bool
}

// InstallWithParams 安装/升级；params 非空时用作向导参数（跳过自动填充）。
func (p *Pipeline) InstallWithParams(ctx context.Context, sourceName, appName string, params []platform.WizardParam, progress ProgressFn) error {
	return p.InstallWithOptions(ctx, sourceName, appName, InstallOptions{Params: params}, progress)
}

// InstallWithOptions 安装/升级（可携带用户授权范围决策）。
func (p *Pipeline) InstallWithOptions(ctx context.Context, sourceName, appName string, opts InstallOptions, progress ProgressFn) error {
	params := opts.Params
	userAccess := opts.UserAccess
	if progress == nil {
		progress = func(string, float64) {}
	}
	app := p.Src.Get(sourceName, appName)
	if app == nil {
		return fmt.Errorf("应用不存在: %s/%s", sourceName, appName)
	}
	if app.DownloadURL == "" {
		return fmt.Errorf("该应用没有下载链接")
	}

	// 0.6.548：社区源升级也做依赖预检（官方 cloud 通道 0.6.547 已有同款）。
	// 平台拒绝覆盖被运行中应用依赖的运行时目录并记 16006 `dependent app not
	// stopped`；提前拦截可省一次整包下载，且能让前端按 detail.kind=
	// dependency_blocked 弹「停用并重试」。预检失败/未装一律忽略（不阻断）。
	if deps, checked := platform.RunningDependentsForInstalled(ctx, app.Name); checked && len(deps) > 0 {
		return &platform.DependencyBlockedError{App: app.Name, Blockers: deps}
	}

	// 1) 本地 FPK（下载/复用不占平台闸门——多个应用可以同时下载）
	progress("准备安装包…", 2)
	fpkPath, err := p.ensureFpk(ctx, app, progress)
	if err != nil {
		return err
	}

	// 1.5) 平台闸门（0.6.347）：从暂存开始就要独占 daemon 通道，
	// 多个应用并行下载完成后在这里按先进先出排队安装。
	release, err := p.enterPlatform(ctx, progress, "下载完成，等待安装队列", 35)
	if err != nil {
		return err
	}
	defer release()

	// 1.6) 0.6.398：重复安装保护——同一应用连点两次/排队时，后一个任务
	// 开始前前一个可能已经装好；此时再提交 install/task 会被平台以
	// 10500「当前状态不支持该操作」拒绝，用户看到「错误代码10500」，
	// 但其实应用已经安装成功。先回查已装版本，达标就直接按完成处理。
	if app.Version != "" {
		if inst, ierr := platform.FindInstalled(ctx, app.Name); ierr == nil && inst != nil &&
			(source.VersionEqual(inst.Version, app.Version) || source.IsNewer(inst.Version, app.Version)) {
			progress(fmt.Sprintf("已安装 %s，无需重复安装", inst.Version), 100)
			return nil
		}
	}

	// 2) 暂存
	// 0.6.325 H4(D2)：daemon 进度可能是千分比（2110=21.1%），先归一到
	// 0~1 再映射进度窗口，避免 SSE 透出 >100 的进度。
	progress("暂存安装包…", 8)
	staged, err := platform.StageFpk(ctx, fpkPath, func(f float64) {
		progress("暂存安装包…", 8+platform.NormalizeProgress(f)*12)
	})
	if err != nil {
		return err
	}
	// 0.6.684：源条目 appname 与包内 manifest appname 不一致 → 立即拒绝
	//（见 checkStagedAppIdentity）。刚解的 -tpk 先清掉，后续流程与平台任务
	// 一律不再提交，避免装成另一个应用身份后留下永远消不掉的「有更新」。
	if err := checkStagedAppIdentity(app, staged); err != nil {
		platform.RemoveStagedPackage(staged.Path)
		return err
	}
	// 注意：暂存目录不能在 defer 里清理——客户端断开/任务被平台回收时
	// 平台侧安装任务（及其 ~3 分钟自动重试）仍在运行，删掉 -tpk 会导致
	// 平台报 10111 manifest not exist。只在最终成功后清理（见函数尾部）。

	what := "安装"
	if staged.Installed {
		what = "升级"
	}

	// 2.5) 包版本交叉校验（防「源声明版本 ≠ 实际包」的假升级）：
	// 升级时包版本必须严格高于已装版本，否则平台任务会「成功」地把
	// 旧版本再装一遍，版本纹丝不动却从「有更新」里消失不了。
	// 0.6.398：同版本重复安装（重复点击/排队）直接按完成处理，
	// 不再提交 update/task 去撞平台 10500。
	if staged.Installed {
		if inst, err := platform.FindInstalled(ctx, staged.AppName); err == nil && inst != nil {
			if source.VersionEqual(inst.Version, staged.Version) || source.IsNewer(inst.Version, staged.Version) {
				platform.RemoveStagedPackage(staged.Path)
				progress(fmt.Sprintf("已安装 %s，无需重复安装", inst.Version), 100)
				return nil
			}
			if !source.IsNewer(staged.Version, inst.Version) {
				return fmt.Errorf("源提供的包版本为 %s，并不比已安装的 %s 更新——源的版本数据可能有误，本次未执行更新", staged.Version, inst.Version)
			}
		}
	}
	if !source.VersionEqual(staged.Version, app.Version) && source.VersionLess(staged.Version, app.Version) {
		progress(fmt.Sprintf("包实际版本为 %s（源声明 %s），按实际版本继续…", staged.Version, app.Version), 20)
	}

	// 3) 向导参数：前端传入则直接用；否则自动填充（取 initValue；必填无默认 → 明确报错）
	progress("读取安装向导…", 20)
	if params == nil {
		var missing []string
		var wz *platform.AppWizard
		wz, params, missing, err = platform.AutoFillParamsWithWizard(ctx, staged)
		if err != nil {
			return err
		}
		// 社区源升级：新增 trim.file.userAccess 授权且调用方未给决策时，
		// 与必填缺项同一款 WizardRequiredError（前端弹升级确认收集决策）。
		// 新装不强制此错误（前端会先取向导）。
		if len(missing) > 0 || scopeWizardRequired(staged, wz, userAccess) {
			return missingWizardErr(staged, wz, missing)
		}
	}

	// 4) 安装/升级
	if staged.Installed {
		progress(fmt.Sprintf("升级 %s → %s…", app.Name, staged.Version), 30)
		err = platform.UpgradeFpkWithScope(ctx, staged, params, userAccess, func(f float64) {
			progress("升级中…", 30+platform.NormalizeProgress(f)*65)
		})
	} else {
		// 0.6.325：新装传用户配置卷（未设置=0 → InstallFpk 回落默认卷探测）
		vol := 0
		if p.InstallVolumeFn != nil {
			vol = p.InstallVolumeFn()
		}
		// 0.6.613：包签名未通过时先明示（平台要求确认后才会安装）。
		// 读取失败一律降级为无提示，绝不因提示逻辑阻断安装。
		if st, reason, need, serr := platform.InstallSignature(ctx, staged); serr == nil && need {
			msg := fmt.Sprintf("安装包未通过签名校验（%s）", st)
			if reason != "" {
				msg += "：" + reason
			}
			progress(msg+"，按平台要求确认后继续…", 27)
		}
		startAfter := true
		if p.StartAfterInstallFn != nil {
			startAfter = p.StartAfterInstallFn()
		}
		progress(fmt.Sprintf("安装 %s %s…", app.DisplayName, app.Version), 30)
		err = platform.InstallFpkWithScope(ctx, staged, vol, startAfter, params, userAccess, func(f float64) {
			progress("安装中…", 30+platform.NormalizeProgress(f)*65)
		})
	}
	if err != nil {
		// 0.6.398：平台状态机偶发误报（典型 10500「当前状态不支持该操作」），
		// 实际安装可能已经完成——回查已装版本，达标就按成功处理，
		// 不再把假失败弹给用户。
		// 0.6.617（FnDepot#28）：任务记录被平台回收（ErrTaskOutcomeUnknown）时
		// 大应用可能仍在后台跑（实测 rsync 数据 16 分钟以上），20s 回查必然
		// 不够 → 把这类「未知」单独放宽到 90s，并持续反馈进度；仍未达标再
		// 给「可能仍在后台、请稍后到应用中心核对、勿重复提交」的专用文案。
		unknown := errors.Is(err, platform.ErrTaskOutcomeUnknown)
		budget := outcomeVerifyBudget(err)
		if unknown {
			progress("平台任务记录已被回收，正在确认实际结果…", 96)
		}
		if p.installedAtLeastProgress(ctx, staged.AppName, staged.Version, budget, func() {
			progress("仍在确认实际结果（任务可能还在后台执行）…", 96)
		}) {
			log.Printf("[install] %s %s 平台返回错误但已装版本已达标，按成功处理: %v",
				staged.AppName, staged.Version, err)
			p.recordInstall(app, staged)
			platform.RemoveStagedPackage(staged.Path)
			progress(fmt.Sprintf("%s完成（平台返回错误，已按实际安装结果确认）", what), 100)
			return nil
		}
		if unknown {
			return fmt.Errorf("平台任务记录已被回收，暂时无法确认%s结果（任务可能仍在后台执行）。请稍后到「应用中心」核对，确认前请勿重复提交（原始信息：%w）", what, err)
		}
		return err
	}

	// 5) 验证结果：新装=出现在已装列表；升级=已装版本必须达到目标版本
	// （平台「升级任务成功」也可能只是把旧版本再装一遍，版本不升反是
	// 假成功——必须以版本为准回查）
	progress("验证安装结果…", 97)
	if err := p.verifyResult(ctx, staged.AppName, staged.Version, staged.Installed); err != nil {
		return err
	}
	p.recordInstall(app, staged)
	// 安装确定成功（任务已终态）才清理暂存目录——daemon 不自动回收，
	// 不清理会累积；失败/未知路径保留，供平台自动重试复用。
	platform.RemoveStagedPackage(staged.Path)
	progress(fmt.Sprintf("%s完成", what), 100)
	return nil
}

// scopeWizardRequired 判断是否因「新增 trim.file.userAccess 授权范围且调用方
// 未给出决策」而需要升级确认（仅升级强制；新装由前端先取向导）。
func scopeWizardRequired(staged *platform.StagedPackage, wz *platform.AppWizard, userAccess *bool) bool {
	return staged != nil && staged.Installed && userAccess == nil && wz != nil &&
		platform.NeedsUserAccessScope(wz.APIScope, wz.OldAPIScope)
}

// missingWizardErr 把「向导必填项缺值」转成前端能处理的错误。
//
// 升级（0.6.542）：返回 *platform.WizardRequiredError，把缺项 + 完整向导定义
// 带进操作终态 detail（kind=wizard_required）——前端弹「升级确认」收集参数，
// 再带 ?wizard= 重试。此前这里只有一句 fmt.Errorf，社区源应用升级遇到新增必填
// 向导时永远失败，提示还让用户「去飞牛官方应用中心安装并配置」——社区源应用在
// 应用中心里根本没有这个入口。自动更新也据此识别为「需人工确认」而非失败。
//
// 新装：保留原文案（安装路径前端已先取 /api/apps/{key}/wizard 收集参数，
// 走到这里说明探测与暂存之间向导发生了变化，属异常情况）。
func missingWizardErr(staged *platform.StagedPackage, wz *platform.AppWizard, missing []string) error {
	if staged.Installed {
		var content json.RawMessage
		var apiScope, oldAPIScope []string
		if wz != nil {
			content = wz.Content
			apiScope = wz.APIScope
			oldAPIScope = wz.OldAPIScope
		}
		return &platform.WizardRequiredError{
			App:         staged.AppName,
			Version:     staged.Version,
			Missing:     missing,
			Content:     content,
			APIScope:    apiScope,
			OldAPIScope: oldAPIScope,
		}
	}
	return fmt.Errorf("以下字段必填且无默认值: %s（请先在飞牛官方应用中心安装该应用并配置）", strings.Join(missing, "、"))
}

// StageOnly 下载（或复用）FPK 并暂存，返回暂存包（供读取向导定义，不安装）。
func (p *Pipeline) StageOnly(ctx context.Context, sourceName, appName string, progress ProgressFn) (*platform.StagedPackage, error) {
	if progress == nil {
		progress = func(string, float64) {}
	}
	app := p.Src.Get(sourceName, appName)
	if app == nil {
		return nil, fmt.Errorf("应用不存在: %s/%s", sourceName, appName)
	}
	if app.DownloadURL == "" {
		return nil, fmt.Errorf("该应用没有下载链接")
	}
	fpkPath, err := p.ensureFpk(ctx, app, progress)
	if err != nil {
		return nil, err
	}
	// 0.6.347：暂存也走平台通道，需排队（下载已完成，先让出并发额度）
	release, err := p.enterPlatform(ctx, progress, "下载完成，等待暂存队列", 90)
	if err != nil {
		return nil, err
	}
	defer release()
	staged, err := platform.StageFpk(ctx, fpkPath, func(f float64) {
		// 0.6.325 H4(D2)：同款千分位归一（StageOnly 与 InstallWithParams
		// 消费同一个 daemon 进度字段，量纲一致）。
		progress("暂存安装包…", platform.NormalizeProgress(f)*100)
	})
	if err != nil {
		return nil, err
	}
	// 0.6.684：同 InstallWithOptions——身份不一致提前拒绝（向导/预下载阶段也不放行）。
	if err := checkStagedAppIdentity(app, staged); err != nil {
		platform.RemoveStagedPackage(staged.Path)
		return nil, err
	}
	return staged, nil
}

// downloadPct 把下载字节进度映射到安装管线「下载段」刻度 5→35。
//
// 0.6.592（用户实报「下载进度百分比不精准」根因）：原式为 5+ratio*0.3，
// 整个下载过程只从 5.00 爬到 5.30，再被下面 «>0.5 才回报» 的节流判据挡住，
// 于是 UI 从第一帧起就停在 5% 不动（stage 侧再乘 85/30 只剩 5→5.85）。
// 正确刻度是 5→35（stage 再重映射到 5→90），乘数必须是 30。
func downloadPct(done, size int64) float64 {
	if size <= 0 {
		return 5
	}
	r := float64(done) / float64(size)
	if r < 0 {
		r = 0
	}
	if r > 1 {
		r = 1
	}
	return 5 + r*30
}

// ensureFpk 返回本地 FPK 路径：downloads/staging 里已有完整文件则复用，
// 否则走统一下载引擎（aria2 多连接 + 镜像候选）下载到持久缓存。
func (p *Pipeline) ensureFpk(ctx context.Context, app *source.App, progress ProgressFn) (string, error) {
	fileName := filepath.Base(app.Name) + ".fpk"
	sizeCands := task.ParseSizeMB(app.SizeMB)
	sizeBytes := app.SizeBytes
	if sizeBytes <= 0 && len(sizeCands) > 0 {
		sizeBytes = sizeCands[0]
	}
	// 0.6.617：先解析出本次真正可写的下载目录（配置目录不可写 → 兜底目录）。
	dlDir, derr := p.resolveDownloadDir(progress)
	if derr != nil {
		return "", derr
	}
	// 复用已下载（A3：严格核验——缓存文件名跨源共享 <appname>.fpk，
	// 其他源/其他版本的同名文件不得误复用；排除 aria2 续传残留）
	// 仍然先看配置目录：它不可写但可读时，旧缓存依旧可以复用。
	for _, dir := range []string{p.Downloads, dlDir, p.Staging} {
		cand := filepath.Join(dir, fileName)
		info, err := os.Stat(cand)
		if err != nil || info.Size() <= 0 {
			continue
		}
		if _, err := os.Stat(cand + ".aria2"); err == nil {
			continue // aria2 续传残留 = 未完成
		}
		if reuseOK(cand, app, info.Size(), sizeCands) {
			progress("复用已下载的安装包", 5)
			writeSourceMeta(cand, app.Name, app.Source)
			return cand, nil
		}
	}
	// 下载落持久缓存（与「下载 FPK」任务共享，装完不丢）
	dst := filepath.Join(dlDir, fileName)
	progress("下载安装包…", 5)
	var cands []string
	if p.FPKCandidates != nil {
		cands = p.FPKCandidates(app)
	}
	if len(cands) == 0 {
		cands = []string{app.DownloadURL}
	}
	var lastPct float64
	err := p.Engine.Download(ctx, task.DownloadOpts{
		DestPath:   dst,
		AllowAria2: true, // 经本机受保护 egress 代理走 aria2 多连接；失败自动回退单连接
		Candidates: cands,
		SizeBytes:  sizeBytes,
		Progress: func(done, size int64) {
			if size <= 0 {
				return
			}
			pct := downloadPct(done, size)
			if pct-lastPct > 0.5 || pct >= 35 {
				progress(fmt.Sprintf("下载安装包… %.1fMB/%.1fMB", float64(done)/(1<<20), float64(size)/(1<<20)), pct)
				lastPct = pct
			}
		},
	})
	if err != nil {
		return "", fmt.Errorf("下载安装包失败: %w", err)
	}
	// 下载后核验源声明的 sha256/精确大小：源存在「版本声明领先于包文件」
	// 的滚动覆盖模式（多版本指向同一仓库文件），直接照装会把旧包当新版
	// 升级，表现为「升级成功但版本不变」的假成功。
	if err := verifyDownloaded(dst, app); err != nil {
		return "", err
	}
	// 0.6.589：记录「这个包来自哪个源」——FPK 下载列表按 appname 反查源名时，
	// 同名多源（magpie：Blue-Mink / zcc050）会命中错误的那一个（用户实报
	// 「下载的是 zcc050 的包，列表里显示 Blue-Mink」）。
	writeSourceMeta(dst, app.Name, app.Source)
	return dst, nil
}

// writeSourceMeta 在 FPK 旁边写来源侧车 <fpk>.meta.json（尽力而为，
// 失败只影响下载列表里的源名展示，不影响安装/下载本身）。
func writeSourceMeta(fpkPath, appName, srcName string) {
	if fpkPath == "" || srcName == "" {
		return
	}
	b, err := json.Marshal(map[string]string{"app_name": appName, "source": srcName})
	if err != nil {
		return
	}
	_ = os.WriteFile(fpkPath+".meta.json", b, 0o644)
}

// reuseOK 判断现有缓存文件能否作为当前源当前版本的包复用（三级核验，
// 有强证据用强证据，全无时用 manifest 版本兜底）：
//  1. 源提供 sha256 → 文件哈希必须一致（最强）
//  2. 源提供精确字节大小 → 必须一致（否则回退粗粒度 MB 容差）
//  3. 两者皆无 → 解析 manifest 的 version 与声明版本一致才复用
func reuseOK(cand string, app *source.App, fileSize int64, sizeCands []int64) bool {
	if app.Sha256 != "" {
		actual, err := Sha256OfFile(cand)
		return err == nil && strings.EqualFold(actual, app.Sha256)
	}
	if app.SizeBytes > 0 {
		if fileSize != app.SizeBytes {
			return false
		}
	} else if len(sizeCands) > 0 && !task.SizeMatches(fileSize, sizeCands...) {
		return false
	}
	if app.Version != "" {
		v, err := ManifestVersion(cand)
		if err != nil || !source.VersionEqual(v, app.Version) {
			return false
		}
	}
	return true
}

// verifyDownloaded 下载完成后按源声明核验包体（sha256 优先，其次精确大小）。
// 不匹配时给出「实际版本 vs 声明版本」的明确错误（不再静默照装）。
func verifyDownloaded(path string, app *source.App) error {
	if app.Sha256 != "" {
		actual, err := Sha256OfFile(path)
		if err != nil {
			return fmt.Errorf("校验安装包失败: %w", err)
		}
		if strings.EqualFold(actual, app.Sha256) {
			return nil
		}
		return sourceMismatchErr(app, path,
			fmt.Sprintf("源声明的版本 %s 与提供的包内容不符（校验和不匹配）", app.Version))
	}
	if app.SizeBytes > 0 {
		if fi, err := os.Stat(path); err == nil && fi.Size() != app.SizeBytes {
			return sourceMismatchErr(app, path,
				fmt.Sprintf("源声明的版本 %s 与提供的包大小不符（期望 %d 字节，实际 %d 字节）", app.Version, app.SizeBytes, fi.Size()))
		}
	}
	return nil
}

// sourceMismatchErr 生成「源声明版本与实际包不符」的明确错误。
func sourceMismatchErr(app *source.App, path, head string) error {
	msg := head
	if v, err := ManifestVersion(path); err == nil && v != "" && !source.VersionEqual(v, app.Version) {
		msg += fmt.Sprintf("，包内实际版本为 %s", v)
	}
	msg += "——源的包文件可能未及时更新，请等源维护者修复后再试，或从其他源安装"
	return errors.New(msg)
}

// outcomeVerifyBudget 返回「平台报错后回查已装版本」的预算（0.6.617）。
// ErrTaskOutcomeUnknown = 平台任务记录被回收（大应用仍可能在后台跑），
// 20s 必然不够 → 放宽到 90s；其它错误保持既有的 20s。
func outcomeVerifyBudget(err error) time.Duration {
	if err != nil && errors.Is(err, platform.ErrTaskOutcomeUnknown) {
		return 90 * time.Second
	}
	return 20 * time.Second
}

// installedAtLeast 回查已装版本是否已达到 target（0.6.398：错误补偿用，
// 必须比版本，不能只看「出现在已装列表」——旧版本已在列表里时那会误判）。
func (p *Pipeline) installedAtLeast(ctx context.Context, appName, target string, budget time.Duration) bool {
	return p.installedAtLeastProgress(ctx, appName, target, budget, nil)
}

// installedAtLeastProgress 同 installedAtLeast，额外每 5s 调一次 tick（0.6.617）：
// 「结果未知」的复核可能等 90s，没有进度反馈会被误认为卡死。
func (p *Pipeline) installedAtLeastProgress(ctx context.Context, appName, target string, budget time.Duration, tick func()) bool {
	if target == "" {
		return false
	}
	deadline := time.Now().Add(budget)
	lastTick := time.Now()
	for {
		if inst, err := platform.FindInstalled(ctx, appName); err == nil && inst != nil {
			if source.VersionEqual(inst.Version, target) || source.IsNewer(inst.Version, target) {
				return true
			}
		}
		if time.Now().After(deadline) {
			return false
		}
		if tick != nil && time.Since(lastTick) >= 5*time.Second {
			tick()
			lastTick = time.Now()
		}
		select {
		case <-ctx.Done():
			return false
		case <-time.After(2 * time.Second):
		}
	}
}

// verifyResult 验证安装/升级的最终状态（60s 上限，2s 轮询）：
//   - 新装：应用出现在已安装列表即通过
//   - 升级：已装版本必须达到 targetVersion（平台可能报告任务成功但
//     实际装回的仍是旧版本，仅查存在性会放行假成功）
func (p *Pipeline) verifyResult(ctx context.Context, appName, targetVersion string, isUpgrade bool) error {
	deadline := time.Now().Add(60 * time.Second)
	lastSeen := ""
	var lastListErr error
	for {
		list, err := platform.ListInstalled(ctx)
		lastListErr = err
		if err == nil {
			for _, a := range list {
				// 0.6.684：已装名与源/staged 名大小写可能不同。
				if !strings.EqualFold(a.AppName, appName) {
					continue
				}
				lastSeen = a.Version
				if !isUpgrade {
					return nil
				}
				if source.VersionEqual(a.Version, targetVersion) || source.IsNewer(a.Version, targetVersion) {
					return nil
				}
			}
		}
		if time.Now().After(deadline) {
			if isUpgrade {
				if lastSeen != "" {
					return fmt.Errorf("平台报告升级完成，但实际安装版本仍为 %s（期望 %s）——源提供的包可能不是新版本", lastSeen, targetVersion)
				}
				if lastListErr != nil {
					return fmt.Errorf("验证升级结果失败: %w", lastListErr)
				}
				return fmt.Errorf("验证升级结果失败: 应用未出现在已安装列表")
			}
			if lastListErr != nil {
				return fmt.Errorf("验证安装结果失败: %w", lastListErr)
			}
			return fmt.Errorf("应用未出现在已安装列表")
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(2 * time.Second):
		}
	}
}

// Uninstall 卸载应用（默认保留 @appdata）。
func (p *Pipeline) Uninstall(ctx context.Context, appname string, deleteData bool, progress ProgressFn) error {
	if progress == nil {
		progress = func(string, float64) {}
	}
	what := "卸载"
	if deleteData {
		what = "卸载并删除数据"
	}
	release, err := p.enterPlatform(ctx, progress, "等待平台通道空闲", 5)
	if err != nil {
		return err
	}
	defer release()
	progress(fmt.Sprintf("%s %s…", what, appname), 5)
	if err := platform.Uninstall(ctx, appname, deleteData, func(f float64) {
		progress("卸载中…", 5+f*0.9)
	}); err != nil {
		return err
	}
	if p.Ledger != nil {
		p.Ledger.Forget(appname)
	}
	if !deleteData {
		return nil
	}
	// 0.6.615：平台的 wizard_delete_data 在部分 fnOS 版本上不落地（应用已卸载、
	// @appdata 目录还在），所以这里按 appname 精确兜底删除，见 appdata_delete.go。
	progress("清理应用数据…", 96)
	removed, err := RemoveAppDataDirs(appname)
	if err != nil {
		return fmt.Errorf("应用已卸载，但删除数据目录失败：%w", err)
	}
	if len(removed) == 0 {
		progress("应用数据目录已不存在（可能由平台删除）", 98)
	}
	return nil
}

// StartApp 启动已安装应用。
func (p *Pipeline) StartApp(ctx context.Context, appname string, progress ProgressFn) error {
	if progress == nil {
		progress = func(string, float64) {}
	}
	release, err := p.enterPlatform(ctx, progress, "等待平台通道空闲", 10)
	if err != nil {
		return err
	}
	defer release()
	progress(fmt.Sprintf("启动 %s…", appname), 10)
	return platform.StartApp(ctx, appname)
}

// StopApp 停用已安装应用。
func (p *Pipeline) StopApp(ctx context.Context, appname string, progress ProgressFn) error {
	if progress == nil {
		progress = func(string, float64) {}
	}
	release, err := p.enterPlatform(ctx, progress, "等待平台通道空闲", 10)
	if err != nil {
		return err
	}
	defer release()
	progress(fmt.Sprintf("停用 %s…", appname), 10)
	return platform.StopApp(ctx, appname)
}
