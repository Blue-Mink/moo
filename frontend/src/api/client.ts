import { apiUrl } from './base';
import { formatCount } from '../lib/utils';

// 0.6.207-panel 安全（D2 CSRF 纵深防御）：所有非 GET 的 /api 请求附带自定义头
// X-Moo-Admin。跨站 simple 请求（表单 POST / no-cors fetch）无法附加自定义头
//（需 CORS 预检，而网关无 CORS 头 → 浏览器直接拦截），即使平台网关不校验
// Origin，CSRF 也在应用层被封死。后端 requireAdmin 强制校验该头。
const nativeFetch: typeof fetch = window.fetch.bind(window);
export const apiFetch = (input: RequestInfo | URL, init?: RequestInit): Promise<Response> => {
  const method = (init?.method || 'GET').toUpperCase();
  if (method !== 'GET' && method !== 'HEAD' && method !== 'OPTIONS') {
    const headers = new Headers(init?.headers);
    headers.set('X-Moo-Admin', '1');
    init = { ...init, headers };
  }
  return nativeFetch(input, init);
};

/** 0.6.312 B2：同名组条目（详情页候选表 + 安装冲突判定数据源）。 */
export interface SameNameEntry {
  key: string;
  source: string;
  display_name?: string;
  version?: string;
  arch?: string;
  installed: boolean;
  is_rep: boolean;
  origin?: string;
  sha256?: string;
  /** 0.6.575（P0 溯源标注）：本源仓库是 GitHub fork。 */
  source_is_fork?: boolean;
  /** 0.6.575：该卡被判定搬运时的上游 owner/repo。 */
  upstream_repo?: string;
  /** 0.6.575：该卡是组内其它卡的上游（发布仓库 == 兄弟卡的 upstream_repo）。 */
  is_upstream?: boolean;
  /** D3（0.6.579）：本条与目标卡 appname 大小写不敏感相同、字面不同（只有
   *  `same_name_ci` 的条目会是 true）。前端据此打「大小写变体」标签。 */
  case_variant?: boolean;
}

export interface AppInfo {
  /** 注册表内部键（外部源应用为 appname@源名）；同名应用共存时用它做唯一标识。 */
  key: string;
  appname: string;
  display_name: string;
  description?: string;
  installed: boolean;
  installed_version: string;
  latest_version: string;
  /**
   * Package versions. `installed_version` / `latest_version` are UPSTREAM
   * strings produced by two different sources and can disagree for the same
   * package (headscale reports installed 0.29.7 against catalog 0.29.3 while
   * both sides are 0.29.3-rN packages). The fpk pair below is what the backend
   * actually compares, so prefer it for display.
   */
  installed_fpk_version?: string;
  available_version?: string;
  // 跨源同宗更新的来源源名（0.6.272，策略=同源/同宗时）；空=安装源自身
  update_from_source?: string;
  has_update: boolean;
  update_ignored?: boolean;
  /** 已忽略且确有被压住的更新（0.6.197：dock「有更新」列表含它） */
  update_ignored_pending?: boolean;
  /**
   * P1-4 已下架：命中远端 blacklist.json（= 停止分发，不是已卸载）。
   * 命中的卡**仍留在列表里**（旧行为是直接剔除，连已装卡一起消失）：
   * 卡面灰化 + 「已下架」角标 + 原因浮层；安装/更新被后端闸拦住，前端也不再渲染。
   */
  blacklisted?: boolean;
  /** 下架原因码（malware / fraud / copyright / security / policy / author；未知码由前端回落短句）。 */
  blacklist_reason?: string;
  /** 下架说明（≤60 字，展示用；不参与判定）。为空时前端回落「moo 已停止提供下载与更新」。 */
  blacklist_notice?: string;
  /** 下架生效时间（YYYY-MM-DD），详情红条展示。 */
  blacklist_since?: string;
  /**
   * 0.6.326 应用溯源：用户手动禁用的应用（列表/搜索/推荐视图隐藏；「已安装」
   * tab 与详情仍可见，保证可恢复）。后端置位，按卡片 key 持久化。
   */
  user_hidden?: boolean;
  /** 0.6.326 应用溯源：该应用包来自本源的其它 owner 仓库，且 Moo 已收录该上游源 → 上游源名。 */
  upstream_source?: string;
  /** 0.6.326 应用溯源：上游仓库 owner/repo（上游未收录为源时的回落展示值）。 */
  upstream_repo?: string;
  /** 0.6.326 应用溯源：上游源里同名应用的最新版本（自动纠正的判定依据）。 */
  upstream_version?: string;
  /** 0.6.326 应用溯源：上游仓库主页（https://github.com/<owner>/<repo>）。 */
  upstream_url?: string;
  /**
   * 0.6.326e：「添加为源」可加性（后端探测，7 天缓存）。非空 = 显示按钮，
   * 点击添加该地址；本仓可加时=上游仓地址，本仓只是打包仓而 owner 有索引仓
   * 时=那个索引仓地址。
   */
  upstream_add_url?: string;
  /** 0.6.326e：不可加时的一行原因（如「该上游仓库未发布应用源索引」）。 */
  upstream_add_note?: string;
  /**
   * 0.6.326f：该卡所属源的**本源仓库**是 GitHub fork（parent 非空）→
   * 详情页溯源第二行出「禁用fork源」按钮（非 fork / 关系未知不出）。
   */
  source_is_fork?: boolean;
  /** 0.6.326f：该卡所属源当前已禁用（enabled=false）→ 按钮切「恢复fork源」。 */
  source_disabled?: boolean;
  platform: string;
  /** 当前选中安装包的架构（0.6.303：x86/arm/all；源未提供时为空）。 */
  arch?: string;
  /** 源提供的全部架构（展示序 x86→arm→all；如 ["x86","arm"]）。 */
  archs?: string[];
  release_url: string;
  release_notes: string;
  /**
   * 应用中心 daemon 上报的运行状态：running / stopped / starting / stopping /
   * nostart（系统组件，无独立启停）等。未安装应用为空。
   */
  status: string;
  /** daemon 能力位：是否支持启动/停用（nostart 系统组件为 false）。缺省按支持处理。 */
  start_stop?: boolean;
  /** daemon 能力位：是否可卸载。缺省按可卸载处理。 */
  uninstallable?: boolean;
  /**
   * 已安装应用的可打开 Web 入口（daemon appServiceInfo，与应用中心"打开"同源）。
   * web_url 在 daemon 提供了 host 时为完整 URL；否则用 web_protocol/web_port/
   * web_path 由前端按当前访问主机拼出（直达 :38011 或 Web UI 内嵌 iframe 均成立）。
   */
  web_protocol?: string;
  web_url?: string;
  web_port?: number;
  web_path?: string;
  /** Web 入口由 fnOS Web UI 自身服务（:5666 + web_path），无独立端口。 */
  web_on_webui?: boolean;
  /** daemon appServiceInfo.serviceName（如 "Gitea.Application"）：
   *  内嵌 fnOS Web UI 时"打开"走壳窗口 openApp(serviceName) 在壳内打开。 */
  web_service_name?: string;
  service_port?: number;
  /** 0.6.337：已装应用真实安装位置（Volume>0=/volN/@appcenter/<app>；
   *  Volume=0 且 install_path 非空=/var/apps/<app> 系统空间）。 */
  install_volume?: number;
  install_path?: string;
  homepage?: string;
  /** 源声明的问题反馈地址（moo.json / fnpack.json 的 bug_report_url）。
   *  仅详情接口下发（列表瘦身剥离），详情页渲染「问题反馈」链接。 */
  bug_report_url?: string;
  icon_url?: string;
  updated_at?: string;
  download_count?: number;
  /** 当前版本资产的下载量（GitHub Releases）；download_count 是应用级累计。 */
  download_current?: number;
  /** 下载量口径：official / source / github / github_current / local。 */
  download_scope?: string;
  /** 应用级累计里已排除的「本机镜像测速探针」下载量（0.6.511）。
   *  探针资产的计数几乎全是 Moo 自己的测速请求，不计入累计；该值仅用于
   *  详情页透明展示「已排除测速 N 次」。 */
  download_excluded?: number;
  /** 本机安装/更新次数（无全局下载量时回退展示「本机安装 N 次」）。 */
  local_installs?: number;
  app_type?: string;
  category?: string;
  post_install_note?: string;
  /** 应用来自哪个目录源（内置目录无此字段；外部 FnDepot 源为其显示名）。 */
  source?: string;
  /**
   * 0.6.536（用户令）：发现页推荐位该卡的极光配色（`aurora-1`..`aurora-12`），
   * 由远程清单 recommend_list 行尾指定；只有 GET /api/recommended 会带，
   * 缺省 = 前端按应用名哈希取色（旧行为）。
   */
  reco_color?: string;
  // 外部源详情页扩展元数据（内置目录应用无这些字段）。
  maintainer?: string;
  maintainer_url?: string;
  distributor?: string;
  distributor_url?: string;
  changelog?: string;
  /** changelog 解析后的版本化条目（最新在前）；无 changelog 时缺省。 */
  changelog_entries?: { version?: string; text: string }[];
  /** 0.6.312 B2：同名组卡片数（>1 = 有重复，详情页出候选表） */
  same_name_count?: number;
  /** 0.6.312 B2：同名组全部卡片（仅详情下发；候选表 + 安装冲突判定） */
  same_name?: SameNameEntry[];
  /**
   * D3（0.6.579）：大小写同名变体卡数 —— 与本卡 appname **大小写不敏感相同、
   * 字面不同**的其它卡（0 / 缺省 = 无变体）。**只做展示提示**：后端不合并、
   * 不隐藏任何卡，列表卡数量与去重档计数都不变。旧后端缺此字段 ⇒ 不渲染角标。
   */
  same_name_ci_count?: number;
  /** D3：大小写同名变体卡（仅详情下发；与 `same_name` **互补**，两者并集 = 大小写不敏感全组） */
  same_name_ci?: SameNameEntry[];
  /** 0.6.312 B2：安装冲突分支（仅详情下发）：same/lineage/different/official */
  install_conflict?: string;
  size_bytes?: number;
  /** moo.json 扩展：应用运行方式/安装位置（root / 用户空间 / 系统空间） */
  install_type?: string;
  /** moo.json 扩展：该应用最早发布时间 */
  first_release_at?: string;
  /** moo.json 扩展：富文本简介（后端已原样下发；前端消毒后渲染） */
  desc_html?: string;
  /** moo.json 扩展：许可协议（如 MIT） */
  license?: string;
  /** moo.json 扩展：最低 fnOS 版本（详情页提示；安装期由平台校验） */
  min_fnos?: string;
  /** moo.json 扩展：源声明的安装向导参数（安装时收集，键名由应用定义） */
  wizard?: {
    fields?: {
      key: string;
      label?: string;
      default?: string;
      required?: boolean;
    }[];
  };
  sha256?: string;
  preview_count?: number;
  has_readme?: boolean;
}

/**
 * The installed version to SHOW. Prefers the package version the backend
 * compares on, so it lines up with `available_version` instead of pairing two
 * unrelated upstream strings. Falls back to the upstream version for packages
 * built before fpk_version existed.
 */
export const installedVersionLabel = (app: AppInfo): string =>
  app.installed_fpk_version || app.installed_version;

/** The version an update would move the app TO. */
/**
 * 下载量展示回退链：全局应用级累计 download_count（官方/源声明/GitHub）→
 * 当前版本 download_current（累计暂缺时）→ 本机安装次数。
 * 本机安装只叫「本机安装」，不再冒充下载量。
 */
export const appDownloadLabel = (app: AppInfo): string | null => {
  if (app.download_count != null && app.download_count > 0) {
    const prefix = app.download_scope === 'github' ? '累计 ' : '';
    return prefix + formatCount(app.download_count) + ' 次下载';
  }
  if (app.download_current != null && app.download_current > 0) {
    return `当前版本 ${formatCount(app.download_current)} 次`;
  }
  if (app.local_installs != null && app.local_installs > 0) {
    return `本机安装 ${app.local_installs} 次`;
  }
  return null;
};

/** 0.6.675（用户令）：移动端标准模式版本/下载量行只要数字，不拼说明文案。
 *  数值回退顺序与 appDownloadLabel 一致（累计 → 当前版本 → 本机安装）。 */
export const appDownloadNumberLabel = (app: AppInfo): string | null => {
  if (app.download_count != null && app.download_count > 0) {
    return formatCount(app.download_count);
  }
  if (app.download_current != null && app.download_current > 0) {
    return formatCount(app.download_current);
  }
  if (app.local_installs != null && app.local_installs > 0) {
    return formatCount(app.local_installs);
  }
  return null;
};

export const availableVersionLabel = (app: AppInfo): string =>
  app.available_version || app.latest_version;

/** 0.6.363（用户定稿）：是否存在「有效的」更新——已装 + 有更新 + 未被忽略。
 *  后端 applyIgnoredUpdates 已把忽略项的 has_update 置假，这里再判一次
 *  update_ignored 属前端自洽防御：任何视图（卡面/行/详情）都不会在被忽略
 *  的应用上给出「更新」主操作，与 ⋯ 菜单里的「取消忽略更新」不再自相矛盾。 */
export const hasActiveUpdate = (
  app: Pick<AppInfo, 'installed' | 'has_update' | 'update_ignored'>,
): boolean => !!app.installed && !!app.has_update && !app.update_ignored;


/**
 * 已安装应用的"打开"目标 URL（等价于 fnOS 应用中心的"打开"按钮）。
 * daemon 通常不带 host（实测 host 恒为空），此时按当前访问 store 的主机拼接：
 * 用户从 http://<nas>:38011 直达，或在 fnOS Web UI 内嵌 iframe 使用，
 * 两种情况下 location.hostname 都是 NAS 主机，拼出的地址一致。
 * 无 Web 入口的应用返回 null（不渲染"打开"按钮）。
 */
export const appWebUrl = (app: AppInfo): string | null => {
  if (!app.installed) return null;
  // daemon 的 host 字段为空（=当前访问主机）：后端只下发协议/端口/path
  // 结构化字段，主机按当前访问上下文重建——http 直连 / https 反代 /
  // fnOS 桌面壳（fn connect）三种访问方式下都指向用户实际所在的主机。
  // 历史坑：旧版后端拼了字面量 "${host}" 进 web_url，浏览器按字面量
  // 解析 → 打开按钮 ERR_NAME_NOT_RESOLVED（deepseek-harness 实测）。
  if (app.web_url && !app.web_url.includes('${')) return app.web_url;
  if (app.web_port) {
    const protocol = app.web_protocol || (window.location.protocol === 'https:' ? 'https' : 'http');
    return `${protocol}://${window.location.hostname}:${app.web_port}${app.web_path || '/'}`;
  }
  // 无端口的入口由 fnOS Web UI 网关自身服务（/app/xxx、/cgi/xxx、/vm 等），
  // 与 Moo 同一网关：直接用当前 origin 拼 path（比写死 5666 通用，
  // https 反代 / 自定义端口下也能走通）。
  if (app.web_path) {
    return `${window.location.origin}${app.web_path}`;
  }
  return null;
};

/**
 * hostname 是否为「内网本地」身份。
 * 私网 IP（10.x / 192.168.x / 172.16-31.x / 169.254.x）、回环、
 * mDNS（.local / .localhost）或 .home.arpa 视为内网；其余一律视为公网。
 */
export const isLanHost = (h: string): boolean => {
  if (h === 'localhost') return true;
  if (h.endsWith('.local') || h.endsWith('.localhost') || h.endsWith('.home.arpa')) return true;
  const m = h.match(/^(\d{1,3})\.(\d{1,3})\.(\d{1,3})\.(\d{1,3})$/);
  if (!m) return false;
  const a = Number(m[1]);
  const b = Number(m[2]);
  return (
    a === 10 ||
    a === 127 ||
    (a === 169 && b === 254) ||
    (a === 172 && b >= 16 && b <= 31) ||
    (a === 192 && b === 168)
  );
};

/**
 * 当前是否「公网上下文」访问（非内网直达）。
 *
 * 反向白名单判定，覆盖所有公网入口：FN Connect（*.fnos.net）、
 * 公网 IP 直连、自建 DDNS/fn-knock 自定义域名（如 office.app.5ddd.com，
 * 飞牛 app 公网入口实测即此类，每次会话端口还可能不同）。
 * 公网入口通常只暴露 Web 网关端口，不暴露应用端口 → 端口型 URL 不能直开。
 * 内网 IP / mDNS 访问永不命中 → 内网行为零变化。
 */
export const isPublicAccessContext = (): boolean =>
  !isLanHost(window.location.hostname.toLowerCase());

/**
 * 是否运行在飞牛官方 App（FNOS App）的 WebView 内。
 * App WebView 的 UA 带 FNOS/<版本> FNAppType/<Android|iOS> 标识
 * （nginx 访问日志实测：`... FNOS/1.2.0701 FNAppType/Android FNAppVer/1.36.2`）。
 *
 * 行为差异：App 为每个应用隔离 WebView 会话——`window.open` 新开的
 * 上下文不携带当前会话 cookie，跳飞牛主页会 302 到登录页；
 * 而当前 WebView 自身持有有效会话（网关 /app/moo/ 能 200 为证），
 * 同页跳转不会掉登录。浏览器无此问题，维持新标签页。
 */
export const isFnOSAppWebview = (): boolean =>
  /FNAppType\/|FNOS\/\d/.test(navigator.userAgent);

/**
 * 公网上下文下，appWebUrl 拼出的 URL 是否真实可达：
 *
 * - 端口型（web_port 拼当前 host）→ 公网入口不转发应用端口
 *   （实测 check.fnos.net:3000/5701/18090 等全 000），平台按 fnDomain
 *   子域名转发但清单（appcgi.netsvr.domain.list）不开放给第三方应用
 *   → 一律不可达，调用方引导用户回飞牛主页打开
 * - 显式 web_url 指向当前 host / *.fnos.net → 可达
 * - 显式 web_url 指向其他地址（如 NAS 局域网 IP 的 VM 服务）→ 公网不可达
 * - 网关 path（同 origin，如 /app/xxx）→ 可达（与 Moo 同一会话）
 */
export const urlReachableInPublicContext = (app: AppInfo, url: string): boolean => {
  if (app.web_port && !app.web_url) return false;
  try {
    const h = new URL(url).hostname.toLowerCase();
    if (h === window.location.hostname.toLowerCase()) return true;
    return h.endsWith('fnos.net');
  } catch {
    return false;
  }
};

export interface AppsResponse {
  apps: AppInfo[];
  last_check: string;
  /** false on fnOS builds where an in-store update would destroy the app. */
  upgrade_allowed?: boolean;
  upgrade_blocked_reason?: string;
}

// 0.6.314（用户定稿）：发现页固定前三——后端 /api/recommended 返回 AppInfo 形态
// 全量条目（源在=实时目录数据；源缺=内嵌快照回落，字段同构），前端把前三
// 钉在发现页列表前三位（见 App.tsx displayApps）。旧最小字段定义废弃。
export type RecommendedApp = AppInfo;

export interface RecommendedAppsResponse {
  apps: AppInfo[];
}

export interface CheckResponse {
  status: string;
  checked: number;
  updates_available: number;
}

/** 失败事件的结构化补充（0.6.5xx：后端 operation.Detailer 提供）。
 *  目前只有官方 cloud 升级向导缺项一种；未识别的 kind 一律按普通失败处理。 */
export interface OperationErrorDetail {
  kind: 'wizard_required' | 'dependency_blocked' | 'license_required' | string;
  appname?: string;
  version?: string;
  /** 缺项的字段标签（与 wizard.content 里的 label 对应）。 */
  missing?: string[];
  /** 与 GET /api/apps/{key}/wizard 同形状，直接喂 WizardDialog。 */
  wizard?: AppWizard;
  /** dependency_blocked：正在占用目标应用、需要先停用的依赖方。 */
  blockers?: { appname: string; display_name?: string; status?: string }[];
}

export interface UpdateProgress {
  type?: string;
  step: string;
  progress?: number;
  message?: string;
  new_version?: string;
  app?: string;
  error?: string;
  /** 失败原因的结构化补充（升级向导缺项等）。 */
  detail?: OperationErrorDetail;
  /** 0.6.616（B1）：同一应用已有长操作在跑时后端发的拒绝（step 仍是 error，
   *  但**不是失败终态**）：busy=true 且 existing_op = 那条操作的 id。
   *  前端切到该操作继续跟随（见 streamSSE 的 switchOp 分支）。 */
  busy?: boolean;
  existing_op?: string;
  speed?: number;
  downloaded?: number;
  total?: number;
}

export interface AppOperation {
  step: string;
  /** 0.6.589：后端推断的当前阶段（目前只有 "download"）。step 是操作种类
   * （install/stage/update），下载阶段同样发 install，不能用来判断能否取消。 */
  phase?: string;
  /** 0.6.587：后端操作 id（真取消接口 /api/ops/{id}/cancel 用）。 */
  id?: string;
  /** 0.6.586：底层 appname（操作表按卡片 key 键控；busy 判定跨源识别用，可选）。 */
  appname?: string;
  progress: number;
  message: string;
  cancel?: () => void;
  speed?: number;
  downloaded?: number;
  total?: number;
}

/**
 * GET /api/apps；可选 `?source=<源 id>`。
 * 0.6.611（B-DEDUP-TRUESOURCE）：带 source 的请求是**显式上下文**——后端不施加
 * 去重隐藏，返回该源全部卡片（含在「去重」档下被隐藏的非代表卡）。
 * 不带 source 的全量响应仍走 body 缓存 + ETag。
 */
export const appsPath = (source?: string): string =>
  source ? `/api/apps?source=${encodeURIComponent(source)}` : '/api/apps';

export const fetchApps = async (source?: string): Promise<AppsResponse> => {
  const response = await apiFetch(apiUrl(appsPath(source)));
  if (!response.ok) {
    throw new Error(`Failed to fetch apps: ${response.statusText}`);
  }
  return response.json();
};

/**
 * 0.6.549：「允许自动停用的应用」弹窗用 —— 应用 → 它依赖的运行时映射。
 * 平台没有正向接口，后端对已装应用逐个 stop/check 反查后反转，结果缓存 10 分钟。
 * runtimes: {nodejs_v24: ["app1","app2"]}；apps: {"app1": ["nodejs_v24"]}。
 */
export const fetchAutoUpdateDepMap = async (): Promise<{
  runtimes: Record<string, string[]>;
  apps: Record<string, string[]>;
  checked_at?: string;
}> => {
  const response = await apiFetch(apiUrl('/api/auto-update/dep-map'));
  if (!response.ok) {
    throw new Error(`Failed to fetch dep map: ${response.statusText}`);
  }
  return response.json();
};

/**
 * 单应用完整详情。列表载荷为瘦身省略了 changelog/homepage/release_url/
 * sha256 与外部源 icon_url，详情弹窗打开后调本接口补齐（LAN 内几 KB，瞬时）。
 */
export const fetchAppDetail = async (key: string): Promise<AppInfo> => {
  const response = await apiFetch(apiUrl(`/api/apps/${encodeURIComponent(key)}`));
  if (!response.ok) {
    throw new Error(`Failed to fetch app detail: ${response.statusText}`);
  }
  return response.json();
};

export const fetchRecommended = async (): Promise<RecommendedAppsResponse> => {
  const response = await apiFetch(apiUrl('/api/recommended'));
  if (!response.ok) {
    return { apps: [] };
  }
  return response.json();
};

/** 去重计数（0.6.312 B2；0.6.575 两档：all / one）。 */
export interface DedupSummary {
  policy: string;
  total: number;
  /** 已废弃：后端仍回（旧前端三档胶囊兼容），值恒等于 `one`。 */
  merged: number;
  one: number;
}

export const fetchDedupSummary = async (): Promise<DedupSummary | null> => {
  const response = await apiFetch(apiUrl('/api/dedup'));
  if (!response.ok) {
    return null;
  }
  return response.json();
};

export const triggerCheck = async (): Promise<CheckResponse> => {
  const response = await apiFetch(apiUrl('/api/check'), {
    method: 'POST',
  });
  if (!response.ok) {
    throw new Error(`Failed to trigger check: ${response.statusText}`);
  }
  return response.json();
};

export type SSECallback = (event: UpdateProgress) => void;

export interface SSEHandle {
  promise: Promise<void>;
  cancel: () => void;
}

/** 断线续传彻底失败时抛出的错误：操作很可能仍在后台继续（UI 据此改为提示+刷新）。 */
export interface SSEBackgroundError extends Error {
  background?: boolean;
  opId?: string;
  /** 底层原因（供 console/上报，不直接给用户看）。 */
  detail?: string;
}

/** 流所属操作的标识：没有 opID 时按 kind+target 兜底匹配（续传用）。 */
export interface OpStreamContext {
  kind: string;
  target: string;
}

/** 服务端 GET /api/operations 返回条目的最小形状。 */
interface OpViewLike {
  id?: string;
  kind?: string;
  target?: string;
  state?: string;
  started_at?: string;
}

/** 续传重试退避：最多 3 次（1s / 2s / 4s）。 */
const SSE_RESUME_BACKOFF_MS = [1000, 2000, 4000];
/** P0-1 终态轮询退避：续传也失败后按 opID 查状态，逐步放缓（最长 12s 一次）。 */
const SSE_POLL_BACKOFF_MS = [3000, 5000, 8000, 12000];
/** 轮询总时长上限（30 分钟）：大包弱网下载可能很久，够覆盖正常场景。 */
const SSE_POLL_TIMEOUT_MS = 30 * 60 * 1000;
/** 连续查不到该操作（history 只留最近 20 条）多少次后放弃轮询。 */
const SSE_POLL_MAX_MISSES = 3;
/**
 * 测试钩子：用例把退避改小，避免真等几十秒。
 * 生产代码只读这里，不写；未设置时用上面的默认值。
 */
export const __sseTimingForTests: {
  resumeBackoff?: number[];
  pollBackoff?: number[];
  pollTimeoutMs?: number;
  pollMaxMisses?: number;
} = {};

const sseResumeBackoff = (): number[] => __sseTimingForTests.resumeBackoff ?? SSE_RESUME_BACKOFF_MS;
const ssePollBackoff = (): number[] => __sseTimingForTests.pollBackoff ?? SSE_POLL_BACKOFF_MS;
const ssePollTimeout = (): number => __sseTimingForTests.pollTimeoutMs ?? SSE_POLL_TIMEOUT_MS;
const ssePollMaxMisses = (): number => __sseTimingForTests.pollMaxMisses ?? SSE_POLL_MAX_MISSES;
/** 兜底匹配窗口：开始时间距今超过 5 分钟的操作不属于本次点击。 */
const SSE_FOLLOW_WINDOW_MS = 5 * 60 * 1000;

const sleep = (ms: number): Promise<void> =>
  new Promise((resolve) => { setTimeout(resolve, ms); });

function isAbort(e: unknown): boolean {
  return (e as { name?: string } | null)?.name === 'AbortError';
}

interface SSEStreamState {
  /** 最后一条事件带的 opID（续传凭据；旧服务端事件没有该字段）。 */
  lastId: string | null;
  /** 最后一条事件里的进度：断流推 reconnecting 时沿用，避免进度条被打回 0。 */
  lastProgress: number | null;
  /** 0.6.616（B1）：遇到的「同应用已有操作」id（busy 事件的 existing_op）。
   *  非空表示本次提交被拒、应切到该操作继续跟随，而不是按失败结算。 */
  switchOp?: string | null;
  terminal: { kind: 'done' } | { kind: 'error'; err: Error } | null;
}

/**
 * 读一条 SSE 响应直到终态或 EOF。读流阶段的异常原样抛出，由调用方决定是否续传。
 * 事件里的 opID 记进 state.lastId —— 断流后客户端凭它 GET /api/operations/{id}/events。
 */
async function consumeSSE(response: Response, onEvent: SSECallback, st: SSEStreamState): Promise<void> {
  const reader = response.body?.getReader();
  if (!reader) {
    throw new Error('No response body');
  }

  const decoder = new TextDecoder();
  let buffer = '';
  let pendingData = '';

  const dispatchPending = () => {
    if (!pendingData) return;
    let parsed: unknown = null;
    try {
      parsed = JSON.parse(pendingData);
    } catch (e) {
      // Don't silently drop terminal events ('done' / 'error') -- log so
      // we can debug a UI stuck in a spinner. Truncate the raw payload to
      // avoid leaking large/sensitive data into the browser console.
      const preview = pendingData.length > 200
        ? pendingData.slice(0, 200) + `...(+${pendingData.length - 200} chars)`
        : pendingData;
      console.warn('streamSSE: failed to parse event payload', e, 'preview:', preview);
    }
    pendingData = '';
    if (parsed == null) return;
    const ev = parsed as { step?: string; error?: string; id?: string; progress?: number; busy?: boolean; existing_op?: string };
    if (typeof ev.id === 'string' && ev.id) st.lastId = ev.id;
    if (typeof ev.progress === 'number' && Number.isFinite(ev.progress)) st.lastProgress = ev.progress;
    // 0.6.616（B1）：busy=true + existing_op = 「同一应用已有操作在跑」，本次提交
    // 被拒——这**不是失败**，不能当 error 终态结算。回调照常收到这条事件（App
    // 据此提示「已切换到该进度」并把进度层指到该操作），随后由 streamSSE 跟随
    // existing_op。existing_op 缺失时保持原语义（按普通 error 处理）。
    const switchOp = typeof ev.existing_op === 'string' ? ev.existing_op : '';
    if (ev.busy === true && switchOp) {
      st.switchOp = switchOp;
      onEvent(parsed as UpdateProgress);
      return;
    }
    onEvent(parsed as UpdateProgress);
    if (ev.step === 'done') {
      st.terminal = { kind: 'done' };
    } else if (ev.step === 'error' || ev.error) {
      st.terminal = {
        kind: 'error',
        err: new Error(typeof ev.error === 'string' && ev.error ? ev.error : '操作失败'),
      };
    }
  };

  try {
    while (true) {
      if (st.terminal) break;
      const { done, value } = await reader.read();
      if (done) break;
      buffer += decoder.decode(value, { stream: true });
      const lines = buffer.split('\n');
      buffer = lines.pop() || '';

      for (const rawLine of lines) {
        // Trim trailing CR so CRLF-style streams (some proxies/servers) parse correctly.
        const line = rawLine.endsWith('\r') ? rawLine.slice(0, -1) : rawLine;
        if (line.startsWith('data: ')) {
          // SSE spec: multiple consecutive data: lines are joined with newline.
          pendingData += (pendingData ? '\n' : '') + line.slice(6);
        } else if (line === '' && pendingData) {
          dispatchPending();
          if (st.terminal) break;
        }
      }
    }
    // EOF flush: if the stream ends after a 'data:' line but BEFORE the
    // blank-line terminator (e.g. server killed mid-event), dispatch what
    // we have. Without this, the final 'done' / 'error' event can be lost,
    // leaving the UI stuck on a spinner.
    buffer += decoder.decode();
    if (buffer) {
      const tail = buffer.endsWith('\r') ? buffer.slice(0, -1) : buffer;
      if (tail.startsWith('data: ')) {
        pendingData += (pendingData ? '\n' : '') + tail.slice(6);
      }
    }
    dispatchPending();
  } finally {
    reader.releaseLock();
  }
}

/**
 * GET /api/operations：按 kind+target 且 5 分钟内开始匹配操作 id。
 * 没有 opID 时（旧服务端事件不带 id / 首条事件就断了）靠它找到要跟随的操作。
 */
async function matchOperationId(ctx: OpStreamContext, signal: AbortSignal, notBeforeMs: number): Promise<string | null> {
  try {
    const r = await apiFetch(apiUrl('/api/operations'), { signal });
    if (!r.ok) return null;
    const body = (await r.json()) as { current?: OpViewLike | null; history?: OpViewLike[] };
    const all: OpViewLike[] = [];
    if (body?.current) all.push(body.current);
    if (Array.isArray(body?.history)) all.push(...body.history);
    // 审计 D1：窗口下界必须取「本次请求发出时刻」，不能只取「现在-5min」——
    // 否则会把同一 kind+target 的上一次终态操作当成本次结果（假成功/假失败）。
    // 留 5s 容差吸收客户端/服务端时钟差。
    const cutoff = Math.max(notBeforeMs - 5000, Date.now() - SSE_FOLLOW_WINDOW_MS);
    const matches = all
      .filter((op) => {
        if (!op || op.kind !== ctx.kind || op.target !== ctx.target || !op.id) return false;
        const started = Date.parse(op.started_at || '');
        return Number.isFinite(started) && started >= cutoff;
      })
      .sort((a, b) => Date.parse(b.started_at || '') - Date.parse(a.started_at || ''));
    // 优先跟随仍在排队/执行的操作；都已是终态时取最近一条（很可能就是刚跑完的那次）。
    const live = matches.find((op) => op.state !== 'done' && op.state !== 'error');
    return (live ?? matches[0])?.id ?? null;
  } catch (e) {
    if (isAbort(e)) throw e;
    return null;
  }
}

/** GET /api/operations/{id}/events 跟随已有操作；404 = id 过期或服务端没有该端点。 */
async function followOperationStream(
  id: string,
  onEvent: SSECallback,
  st: SSEStreamState,
  signal: AbortSignal,
): Promise<boolean> {
  const resp = await apiFetch(apiUrl(`/api/operations/${encodeURIComponent(id)}/events`), { signal });
  if (resp.status === 404) return false;
  if (!resp.ok) throw new Error(`续传失败：HTTP ${resp.status}`);
  await consumeSSE(resp, onEvent, st);
  return true;
}

/** 服务端 GET /api/operations/{id} 的完整形状（只取轮询用到的字段）。 */
interface OpStatusView extends OpViewLike {
  msg?: string;
  progress?: number;
  error?: string;
}

/** GET /api/operations/{id}；404 = 操作已过期/不存在（history 只留 20 条）。 */
async function fetchOperationStatus(id: string, signal: AbortSignal): Promise<OpStatusView | null> {
  const r = await apiFetch(apiUrl(`/api/operations/${encodeURIComponent(id)}`), { signal });
  if (r.status === 404) return null;
  if (!r.ok) throw new Error(`查询操作状态失败：HTTP ${r.status}`);
  return (await r.json()) as OpStatusView;
}

/**
 * P0-1 终态轮询兜底：SSE 与续传都断了之后，按 opID 定时查
 * GET /api/operations/{id}，直到 done/error、连续 3 次查不到，或超过 30 分钟。
 *
 * 为什么需要它：移动端/网关持续掐长连接时，续传 3 次都可能失败，而操作仍在
 * 后台跑（用户实测「提示失败、实际成功」）。短轮询没有长连接，弱网下更可靠。
 * 该端点在终态时执行一次幂等的目录失效 → 轮询到 done 后列表能立刻刷新。
 */
async function pollOperationUntilTerminal(
  id: string,
  onEvent: SSECallback,
  st: SSEStreamState,
  signal: AbortSignal,
): Promise<void> {
  const backoff = ssePollBackoff();
  const timeoutMs = ssePollTimeout();
  const maxMisses = ssePollMaxMisses();
  const startedMs = Date.now();
  let misses = 0;
  let attempt = 0;
  while (!st.terminal) {
    if (Date.now() - startedMs > timeoutMs) return;
    await sleep(backoff[Math.min(attempt, backoff.length - 1)]);
    attempt += 1;
    if (st.terminal) return;
    let view: OpStatusView | null;
    try {
      view = await fetchOperationStatus(id, signal);
    } catch (e) {
      if (isAbort(e)) throw e;
      continue; // 网络仍不通：退避后重试，直到超时
    }
    if (!view) {
      misses += 1;
      if (misses >= maxMisses) return; // 操作记录已被回收，无法继续跟随
      continue;
    }
    misses = 0;
    const state = view.state || '';
    if (state === 'done') {
      const msg = view.msg || '操作已完成';
      onEvent({ step: 'done', progress: 100, message: msg });
      st.terminal = { kind: 'done' };
      return;
    }
    if (state === 'error') {
      const msg = view.error || view.msg || '操作失败';
      onEvent({ step: 'error', error: msg, message: msg });
      st.terminal = { kind: 'error', err: new Error(msg) };
      return;
    }
    // queued / running：把服务端进度同步给 UI（message 明确是「状态同步」而非重连中）
    const progress = typeof view.progress === 'number' && Number.isFinite(view.progress)
      ? view.progress
      : (st.lastProgress ?? 0);
    if (typeof view.progress === 'number' && Number.isFinite(view.progress)) st.lastProgress = view.progress;
    const detail = view.msg ? `（${view.msg}）` : '';
    onEvent({ step: 'reconnecting', progress, message: `连接中断，正在同步后台进度…${detail}` });
  }
}

/**
 * 断流后续传：按已知 opID 跟随；404 或无 id 时用 kind+target 兜底匹配，
 * 最多 3 次（退避 1s/2s/4s）。终态写进 st.terminal，彻底失败则静默返回。
 */
async function resumeAfterBreak(
  opCtx: OpStreamContext | undefined,
  onEvent: SSECallback,
  st: SSEStreamState,
  signal: AbortSignal,
  requestStartedMs: number,
): Promise<void> {
  let id = st.lastId;
  const backoff = sseResumeBackoff();
  for (let attempt = 0; attempt < backoff.length; attempt += 1) {
    await sleep(backoff[attempt]);
    if (st.terminal) return;
    try {
      if (!id) {
        // 旧服务端（事件不带 id）或首条事件就断了：按 kind+target 兜底匹配一次。
        if (!opCtx) return;
        id = await matchOperationId(opCtx, signal, requestStartedMs);
        if (!id) return; // 找不到可跟随的操作，无法续传
      }
      const followed = await followOperationStream(id, onEvent, st, signal);
      if (st.terminal) return;
      if (followed) return;
      // 404：id 已过期或服务端没有该端点 → 重新按 kind+target 匹配一次
      const alt = opCtx ? await matchOperationId(opCtx, signal, requestStartedMs) : null;
      if (!alt || alt === id) return;
      id = alt;
    } catch (e) {
      if (isAbort(e)) throw e;
      // 网络层再次失败：退避后重试
    }
  }
}

/** 续传全部失败：操作可能仍在后台继续（UI 据此提示并刷新目录）。 */
function backgroundError(opId: string | null, detail: string): SSEBackgroundError {
  const err = new Error('连接可能已中断，操作仍在后台继续，请稍后查看已安装列表。') as SSEBackgroundError;
  err.background = true;
  err.detail = detail;
  if (opId) err.opId = opId;
  return err;
}

/**
 * Stream a POST endpoint's SSE body.
 *
 * `url` must already be mount-point resolved by the caller (`apiUrl(...)`).
 * Resolving it a second time here would double-apply the prefix and produce
 * `/store/store/api/...` behind a sub-path proxy.
 *
 * SSE_RESUME（2026-11-21）：移动端 WebKit 在首块事件之后断流（读流阶段抛
 * `TypeError: Load failed`），而服务端操作仍在后台跑完——旧实现把该异常原样
 * 上抛，用户看到「提示失败、实际成功」。现在：事件带 opID，读流中断（读流
 * 异常、或网关把流「干净关闭」却没送终态）后先推一条
 * `reconnecting`，再按 `GET /api/operations/{id}/events` 续传（最多 3 次，
 * 退避 1s/2s/4s）；无 id/404 时按 `opCtx.kind + opCtx.target` + 5 分钟窗口
 * 兜底匹配。续传仍失败则按 opID 短轮询 `GET /api/operations/{id}`（3s 起，
 * 最长 12s 一次、30 分钟上限），直到 done/error ——长连接被网关持续掐断时
 * 也能把真实结果送回 UI。只有轮询也查不到（记录被回收）才抛错，且带上
 * `background=true` + `opId`（UI 提示「操作仍在后台继续」并刷新目录）。
 */
function streamSSE(url: string, onEvent: SSECallback, opCtx?: OpStreamContext): SSEHandle {
  const controller = new AbortController();
  const requestStartedMs = Date.now();

  const promise = (async () => {
    // 0.6.504（B2）：网络层异常（断网 / 网关断流 / WebView 的 TypeError）此前会原样
    // 上抛成 "network error" 之类无诊断价值的文本，这里统一成可执行的中文提示。
    let response: Response;
    try {
      response = await apiFetch(url, { method: 'POST', signal: controller.signal });
    } catch (e) {
      if (isAbort(e)) throw e;
      const raw = e instanceof Error ? e.message : String(e);
      throw new Error(`无法连接 Moo 服务：${raw}（请检查面板网关/网络后重试）`);
    }
    if (!response.ok) {
      // 后端错误体是 JSON {error: "..."}（如"应用已安装"），优先展示具体原因。
      let detail = `Request failed: ${response.statusText}`;
      try {
        const j = await response.json();
        if (j && (j.error || j.message)) detail = j.error || j.message;
      } catch { /* 非 JSON 错误体，沿用 statusText */ }
      throw new Error(detail);
    }

    // 0.6.261：终态事件（done/error）= 操作结束，promise 立即结算——
    // 面板网关（nginx→unix socket）在上游关闭后可能继续持有下游连接，
    // 只等流 EOF 会让 UI 永远卡在「安装中…」蓝条（已安装状态永不翻转）。
    const st: SSEStreamState = { lastId: null, lastProgress: null, switchOp: null, terminal: null };
    let readErr: unknown = null;
    try {
      await consumeSSE(response, onEvent, st);
    } catch (e) {
      if (isAbort(e)) throw e;
      readErr = e;
    }

    // 0.6.616（B1）：本次提交被「同应用已有操作」拒绝（busy 事件）→ 切到那条
    // 操作继续跟随：复用断流续传的 GET /api/operations/{id}/events 与终态轮询，
    // 进度画在发起卡上，终态由该操作给出；promise 因此到真正结束才结算，
    // 调用方的 finally/loadApps 也就落在正确时刻。
    if (!st.terminal && st.switchOp) {
      const target = st.switchOp;
      st.lastId = target;
      let followed = false;
      try {
        followed = await followOperationStream(target, onEvent, st, controller.signal);
      } catch (e) {
        if (isAbort(e)) throw e;
      }
      if (!st.terminal) await pollOperationUntilTerminal(target, onEvent, st, controller.signal);
      if (!st.terminal) {
        throw backgroundError(target, followed ? '切换到的操作仍无终态' : '切换到的操作已过期');
      }
    }

    // 读流中断：有操作上下文（或已知 opID）才续传。审计 E4：/api/apps/reload、
    // /api/store-update 这类“没有操作”的流不能走续传，否则会被误报成
    // 「操作仍在后台继续」——它们断流就是断流，让调用方按普通错误重试。
    const canResume = Boolean(opCtx || st.lastId);
    // P1-2（2026-11-22）：干净 EOF（reader 读到 done）与读流异常同属「断流」。
    // 此前只看 readErr，网关正常关闭流时会跳过续传/轮询——opID 明明已到手，
    // 真实的 done/error（含失败原因）却永远送不回来。旧服务端（事件不带 id）
    // 的干净 EOF 仍按既有语义 resolve：没有 opID 就无从续传。
    const interrupted = Boolean(readErr) || Boolean(st.lastId);
    if (!st.terminal && canResume && interrupted) {
      // 带上最后已知进度：App.tsx 的通用分支会用 progress||0 覆盖进度条。
      onEvent({ step: 'reconnecting', message: '连接中断，正在恢复…', progress: st.lastProgress ?? 0 });
      await resumeAfterBreak(opCtx, onEvent, st, controller.signal, requestStartedMs);
      // P0-1：续传 3 次仍没拿到终态（网关持续掐长连接）→ 退化为按 opID 短轮询，
      // 直到 done/error。此前这里直接放弃（只提示「操作仍在后台继续」），
      // 用户看不到「其实已经成功」，列表也要手动刷新才更新。
      if (!st.terminal) {
        let id = st.lastId;
        if (!id && opCtx) {
          try {
            id = await matchOperationId(opCtx, controller.signal, requestStartedMs);
          } catch (e) {
            if (isAbort(e)) throw e;
          }
        }
        if (id) await pollOperationUntilTerminal(id, onEvent, st, controller.signal);
      }
    }

    const terminal = st.terminal;
    if (terminal) {
      // 终态已送达：主动断开连接（网关可能继续持有），再按语义结算。
      controller.abort();
      if (terminal.kind === 'error') throw terminal.err;
      return;
    }
    // 旧服务端（事件不带 id）干净 EOF：保持既有行为（resolve，不误报失败）。
    if (!readErr && !st.lastId) return;
    const raw = readErr instanceof Error ? readErr.message : readErr ? String(readErr) : '连接已中断';
    if (!canResume) {
      // 非操作流（刷新源/商店更新检查等）：中文包装后按普通错误上抛，由调用方重试。
      throw new Error(`连接中断：${raw}（请重试）`);
    }
    throw backgroundError(st.lastId, raw);
  })();

  return { promise, cancel: () => controller.abort() };
}

/** One answer to an app's install wizard. */
export interface WizardParam {
  key: string;
  value: string;
}

/** An app's install-time form, as the app itself declares it. */
export interface AppWizard {
  appname: string;
  version?: string;
  has_wizard: boolean;
  /** Raw fnOS wizard definition; rendered as-is so new field types keep working. */
  content?: WizardStep[];
  install_volume_id?: number;
  error?: string;
  /** 0.6.681：官方应用中心声明的授权范围（snake_case）。 */
  api_scope?: string[];
  /** 升级前（已安装版本）声明的授权范围，用于判断是否新增用户授权。 */
  old_api_scope?: string[];
}

export { USER_ACCESS_SCOPE, wizardNeedsDialog, wizardShowsUserAccess } from '../lib/wizardScope';

export interface WizardStep {
  stepTitle?: string;
  items?: WizardItem[];
}

export interface WizardItem {
  type: string;
  field?: string;
  label?: string;
  helpText?: string;
  initValue?: string;
  /** fnOS radio/select 字段的选项（0.6.321：渲染为可选项+默认预选，不再掉级为文本框）。 */
  options?: { label?: string; value: string }[];
  rules?: { required?: boolean; message?: string; min?: number }[];
  /** 0.6.680：fnOS `type:"file"` 字段：directory:true 选文件夹，false 选已有文件。 */
  directory?: boolean;
  /** 0.6.680：file 字段可选文件扩展名/后缀（逗号分隔，仅 directory:false 时生效）。 */
  accept?: string;
}

export const fetchWizard = async (key: string): Promise<AppWizard> => {
  const r = await apiFetch(apiUrl(`/api/apps/${encodeURIComponent(key)}/wizard`));
  if (!r.ok) return { appname: key, has_wizard: false };
  return r.json();
};

/** 官方应用中心（fnos-official）安装参数：安装卷 + 用户对每个依赖的选择。 */
export interface PanelInstallParams {
  volumeID?: number;
  deps?: { appName: string; action: 'install' | 'skip' }[];
}

export const installApp = (key: string, onEvent: SSECallback, wizard?: WizardParam[], panel?: PanelInstallParams, allowUserAuthorizationPaths?: boolean): SSEHandle => {
  const params = new URLSearchParams();
  if (wizard && wizard.length) params.set('wizard', JSON.stringify(wizard));
  if (panel) params.set('panel', JSON.stringify(panel));
  if (typeof allowUserAuthorizationPaths === 'boolean') {
    params.set('allow_user_authorization_paths', allowUserAuthorizationPaths ? 'true' : 'false');
  }
  const qs = params.toString() ? `?${params.toString()}` : '';
  return streamSSE(apiUrl(`/api/apps/${encodeURIComponent(key)}/install${qs}`), onEvent, { kind: 'install', target: key });
};

// 0.6.321r6 方案2：仅下载+暂存 FPK（SSE 进度）——「先下载、后弹安装向导」的下载阶段；
// 完成后 GET /wizard 因包已落缓存而毫秒级返回。
export const stageApp = (key: string, onEvent: SSECallback): SSEHandle =>
  streamSSE(apiUrl(`/api/apps/${encodeURIComponent(key)}/stage`), onEvent, { kind: 'stage', target: key });

/** 0.6.524（用户令）：KSpeeder 安装包信息改为读远端清单 lists/kspeeder.txt。 */
export interface KspeederLatest {
  arch: string;
  version: string;
  filename: string;
  url: string;
  sha256: string;
  size: number;
}

export const fetchKspeederLatest = async (): Promise<KspeederLatest> => {
  const r = await apiFetch(apiUrl('/api/kspeeder/latest'));
  if (!r.ok) throw new Error((await r.text()) || `HTTP ${r.status}`);
  return await r.json() as KspeederLatest;
};

/** 按远端清单下载 + 校验 + 安装 KSpeeder（SSE 进度）。 */
export const installKspeeder = (onEvent: SSECallback): SSEHandle =>
  streamSSE(apiUrl('/api/kspeeder/install'), onEvent);

/** 「下载 fpk」：后端按镜像链下载 FPK 到本地缓存，并登记进面板官方下载通道（SSE 进度）。 */
/** 下载 FPK 到本地缓存。key 必须是卡片 key（`appname@源名`）——传裸 appname
 * 会按「第一个含该 appname 的源」解析，同名多源时下错包（0.6.589 修复）。 */
export const downloadFpk = (key: string, onEvent: SSECallback): SSEHandle =>
  streamSSE(apiUrl(`/api/apps/${key}/download-task`), onEvent);

/** 官方应用详情页 + 依赖弹窗数据（面板实时状态 + 商店目录同名条目）。 */
export interface PanelDep {
  sourceID: string;
  appName: string;
  name: string;
  icon: string;
  version: string;
  /** noinstall / nostart / running（面板实时状态）。 */
  status: string;
}

export interface PanelDetailApp {
  appName: string;
  name: string;
  version: string;
  icon: string;
  docker: boolean;
  installDepApps: PanelDep[];
  appDetail: {
    desc?: string;
    maintainer?: string;
    maintainerUrl?: string;
    distributor?: string;
    distributorUrl?: string;
    installSize?: number;
    osMinVersion?: string;
    /** 官方详情页预览截图 URL（部分应用为空）。 */
    poster?: string[];
  };
}

export interface PanelDetailResponse {
  app: PanelDetailApp;
  volume: number;
  /** 卷对应路径（/volN，卷目录不存在时为空）——确认框标注用（0.6.325 G4）。 */
  volume_path?: string;
  /** 卷用户友好名（0.6.325 C1；当前来源不可用恒空，有值时优先显示）。 */
  volume_name?: string;
  /** depAppname -> 商店目录里同名应用展示标签（可「用已有的」）。 */
  same_name_apps?: Record<string, string[]>;
}

export const fetchPanelDetail = async (appname: string): Promise<PanelDetailResponse> => {
  const r = await apiFetch(apiUrl(`/api/apps/${encodeURIComponent(appname)}/panel-detail`));
  if (!r.ok) {
    const body = await r.json().catch(() => null);
    throw new Error(body?.error || `获取官方应用详情失败: ${r.statusText}`);
  }
  return r.json();
};

// 官方详情前端会话缓存：同一 SPA 会话内重复打开官方应用详情，
// 描述/预览图/发布者/体积 10 分钟内不再发请求（配合服务端 detailCache，
// 二次打开详情 bodyReady 只剩 fetchAppDetail 一个快请求，不再「卡一下」）。
// 安装/更新完成后的强制重拉走 fetchPanelDetail（绕过缓存拿最新）。
const panelDetailCache = new Map<string, { at: number; data: PanelDetailResponse }>();
const PANEL_DETAIL_TTL_MS = 10 * 60 * 1000;
export const fetchPanelDetailCached = async (appname: string): Promise<PanelDetailResponse> => {
  const hit = panelDetailCache.get(appname);
  if (hit && Date.now() - hit.at < PANEL_DETAIL_TTL_MS) return hit.data;
  const data = await fetchPanelDetail(appname);
  panelDetailCache.set(appname, { at: Date.now(), data });
  return data;
};

/**
 * 已安装但无源元数据的应用（自装 FPK/系统自带）：从面板补详情
 * （描述/开发者/截图）。拿不到返回 null（详情页用列表条目兜底渲染）。
 */
export const fetchInstalledDetail = async (appname: string): Promise<PanelDetailResponse | null> => {
  try {
    const r = await apiFetch(apiUrl(`/api/installed-detail?appname=${encodeURIComponent(appname)}`));
    if (!r.ok) return null;
    const d = await r.json();
    if (!d?.app) return null;
    return { app: d.app, volume: 0 };
  } catch {
    return null;
  }
};

// 0.6.255：testPanelLogin（POST /api/panel/test）已随面板账号一并移除。
// 官方源连接见 officialAuthorize / officialAuthorizeHeadless（OAuth）。

/** 更新（升级）。官方 cloud 应用若需要升级确认（必填向导字段），
 *  首次调用会以 error 事件 + detail.wizard_required 返回；前端弹窗收集后
 *  带 wizard 参数重入本函数（后端 panelInstallSSE 早已解析 ?wizard=）。 */
export const updateApp = (
  key: string,
  onEvent: SSECallback,
  wizard?: WizardParam[],
  // stopDeps：用户已在「依赖占用」弹窗确认「停用并重试」。停用与恢复都由
  // 后端在同一个升级操作里完成（关浏览器也会恢复），前端不再自己停应用。
  stopDeps?: boolean,
  allowUserAuthorizationPaths?: boolean,
): SSEHandle => {
  const params = new URLSearchParams();
  if (wizard && wizard.length) params.set('wizard', JSON.stringify(wizard));
  if (stopDeps) params.set('stop_deps', '1');
  if (typeof allowUserAuthorizationPaths === 'boolean') {
    params.set('allow_user_authorization_paths', allowUserAuthorizationPaths ? 'true' : 'false');
  }
  const qs = params.toString() ? `?${params.toString()}` : '';
  return streamSSE(apiUrl(`/api/apps/${encodeURIComponent(key)}/update${qs}`), onEvent, { kind: 'update', target: key });
};

/** 卸载应用。deleteData=true = 连应用数据目录（@appdata/<appname>）一并删除；
 *  缺省 false = 保留数据（0.6.615 用户令：由卸载弹窗二选一决定）。 */
export const uninstallApp = (key: string, onEvent: SSECallback, deleteData = false): SSEHandle => {
  const qs = deleteData ? '?delete_data=1' : '';
  return streamSSE(apiUrl(`/api/apps/${encodeURIComponent(key)}/uninstall${qs}`), onEvent, { kind: 'uninstall', target: key });
};

/** 0.6.685：卸载前只读依赖预检（仅提示，不自动停用；失败时调用方静默按空处理）。 */
export interface UninstallImpactApp {
  appname: string;
  display_name: string;
  running: boolean;
}
export interface UninstallImpact {
  dependents: UninstallImpactApp[];
}
export const fetchUninstallImpact = async (key: string): Promise<UninstallImpact> => {
  const r = await apiFetch(apiUrl(`/api/apps/${encodeURIComponent(key)}/uninstall-impact`));
  if (!r.ok) {
    const b = await r.json().catch(() => null);
    throw new Error(b?.error || `依赖检查失败 (${r.status})`);
  }
  return r.json() as Promise<UninstallImpact>;
};

// 启动 / 停用已安装应用（与 fnOS 应用中心同步）
/** 0.6.587：真取消（后端取消 op ctx；此前「取消」只断 SSE，后台继续跑）。 */
export const cancelOp = async (id: string): Promise<void> => {
  const r = await apiFetch(apiUrl(`/api/ops/${encodeURIComponent(id)}/cancel`), { method: 'POST' });
  if (!r.ok) {
    const b = await r.json().catch(() => null);
    throw new Error(b?.error || `取消失败 (${r.status})`);
  }
};

export const controlApp = async (appname: string, action: 'start' | 'stop'): Promise<void> => {
  const response = await apiFetch(apiUrl(`/api/apps/${encodeURIComponent(appname)}/${action}`), { method: 'POST' });
  if (!response.ok) {
    const body = await response.json().catch(() => null);
    throw new Error(body?.error || `${action === 'start' ? '启动' : '停用'}失败: ${response.statusText}`);
  }
};

export const reloadApps = (onEvent: SSECallback): SSEHandle => {
  return streamSSE(apiUrl('/api/apps/reload'), onEvent);
};

export interface MirrorOption {
  key: string;
  label: string;
  description: string;
}

export interface VolumeOption {
  index: number;
  path: string;
  total_bytes: number;
  free_bytes: number;
  /** 用户命名的卷友好名（0.6.325 C1；后端当前恒空=fnOS 无改卷名来源，见 FIX_325C_IMPL.md）。 */
  name?: string;
}

export interface Settings {
  check_interval_hours: number;
  mirror: string;
  mirror_options?: MirrorOption[];
  // 0.6.321 F7：「智能选源包含直连」（默认关=零行为变化）
  mirror_include_direct?: boolean;
  docker_mirror: string;
  docker_mirror_options?: MirrorOption[];
  custom_github_mirror?: string;
  custom_docker_mirror?: string;
  // 0.6.521：多条自定义加速源（单值字段=第一条）
  custom_github_mirrors?: string[];
  custom_docker_mirrors?: string[];
  install_volume: number;
  // 0.6.613：安装后自动启动（默认 true；false = 装完保持停止）
  install_auto_start: boolean;
  volume_options?: VolumeOption[];
  // 内置源列表自动同步（空/缺省 = 内置默认列表地址）
  source_list_url?: string;
  source_list_disabled?: boolean;
  // 0.6.325 安全加固 R1：允许源列表同步添加内网/环回源（默认 false）
  source_list_allow_private?: boolean;
  // 0.6.334：是否已配置 GitHub API token（只回传布尔，token 本身不下发）
  github_token_set?: boolean;
  /** 2026-11-26（加固 B2）：官方源会话文件是否加密落盘（opt-in，默认关） */
  official_session_encrypt?: boolean;
  /**
   * 2026-11-26（加固 A）：官方源授权范围偏好（恒为显式值 full/minimal；
   * 缺省=旧后端 → 按 full 处理）。
   */
  official_scope_mode?: OfficialScopeMode;
  // FPK 下载目录 + 应用源自动监测（缺省 = 目录默认 / 监测开启）
  download_dir?: string;
  // 0.6.617（FnDepot#27）：下载目录可写性（false = 设置页红字；安装会自动回退）
  download_dir_writable?: boolean;
  download_dir_error?: string;
  source_auto_care_disabled?: boolean;
  // 自动更新应用（周期检查发现更新时后台自动安装，无需打开应用）
  auto_update?: boolean;
  // 0.6.326x：已弃用——语义并入 update_policy="upstream"（强制上游）；服务端读旧配置自动迁移。
  auto_correct?: boolean;
  // 目录语言（0.6.269）：auto（默认，跟随浏览器语言）/ zh-CN / en-US
  catalog_language?: string;
  // 已装应用跨源更新判定策略（0.6.272；0.6.326x 加 upstream=强制上游）：strict（默认）/ origin / lineage / upstream
  update_policy?: string;
  // 0.6.548：自动更新遇到「依赖方正在运行」时的处理策略 skip（默认）/ notify / stop
  auto_update_dep_policy?: string;
  /** 0.6.548：允许自动停用的依赖方（daemon appName）；全部在名单内才动手 */
  auto_update_dep_allow?: string[];
  /** 0.6.548：自动停用时段起（HH:MM）；仅在该时段内自动停用依赖 */
  auto_update_window_start?: string;
  /** 0.6.548：自动停用时段止（HH:MM） */
  auto_update_window_end?: string;
  /** 列表去重展示策略（0.6.312 B2）：all（默认）/ merge / one */
  dedup_policy?: string;
  // 0.6.255：面板账号字段（panel_enabled/panel_username/panel_base_url/
  // panel_has_password/panel_decrypt_failed）已从设置中彻底移除——官方源
  // 改为纯 OAuth，授权时临时输入面板账号（不落地存储）。
  // 备份设置（备份设置 tab）
  backup_dir?: string;
  backup_auto?: boolean;
  backup_interval_days?: number;
  cache_clean_days?: number;
  cache_clean_every_days?: number;
  // 日志页显示行数（0.6.261；缺省 = 默认 200）
  log_lines?: number;
  // 加速源自动测速间隔（0.6.148 齿轮选择框）：0h0m = 未设置（后端按 5 分钟）
  gh_probe_hours?: number;
  gh_probe_minutes?: number;
  dk_probe_hours?: number;
  dk_probe_minutes?: number;
  /** 实际生效分钟数（P1-3：0h0m/越界 → 后端按默认值跑，界面据此提示） */
  gh_probe_interval_minutes?: number;
  dk_probe_interval_minutes?: number;
  /** 该组配置是否已回落默认（齿轮值 ≠ 生效值） */
  gh_probe_fallback?: boolean;
  dk_probe_fallback?: boolean;
  /** 回落时使用的默认分钟数（当前 5） */
  probe_interval_default_minutes?: number;
  // 科学加速（0.6.206）：本机代理（仅 GitHub 域名改道）
  proxy_enabled?: boolean;
  proxy_url?: string;
  // Dock 主导航 / 设置 tab 当前生效顺序（0.6.122；缺省 = 默认顺序）
  dock_order?: string[];
  settings_tab_order?: string[];
}

/** 一个备份文件（config.json 全量快照）。 */
export interface BackupEntry {
  name: string;
  size: number;
  mod_at: string;
  created?: string;
}

/** Moo 应用缓存统计（图标/README 等；已下载 FPK 不在其列）。 */
export interface AppCacheStats {
  dir: string;
  file_count: number;
  total_bytes: number;
  old_count: number;
  old_bytes: number;
}

/** GET /api/backups 响应：备份列表 + 备份/清理设置 + 应用缓存统计。 */
export interface BackupsResponse {
  dir: string;
  auto: boolean;
  interval_days: number;
  last_backup_at?: string;
  files: BackupEntry[];
  app_cache: AppCacheStats;
  cache_clean_days: number;
  cache_clean_every_days: number;
}

export interface SourceListSyncResult {
  fetched: number;
  already: number;
  added: number;
  failed: number;
  added_names?: string[];
  errors?: string[];
  /** 2026-11-26：本轮因连续失败退避而跳过的地址数（>0 才下发） */
  backoff_skipped?: number;
}

export interface MirrorCheckResult {
  key: string;
  label: string;
  latency_ms: number;
  /** 吞吐测速（字节/秒，仅 GitHub 文件加速源） */
  speed_bps?: number;
  status: 'ok' | 'limited' | 'timeout' | 'error';
  /** 0.6.321 F6：失败原因短语（429 限流/403 拒绝/慢/连接被拒/DNS/资产 404） */
  error?: string;
}

export interface MirrorCheckResponse {
  github_mirrors: MirrorCheckResult[];
  docker_mirrors: MirrorCheckResult[];
}

export const checkMirrors = async (type?: 'github' | 'docker'): Promise<MirrorCheckResponse> => {
  const params = type ? `?type=${type}` : '';
  const response = await apiFetch(apiUrl(`/api/mirrors/check${params}`), { method: 'POST' });
  if (!response.ok) {
    throw new Error(`Failed to check mirrors: ${response.statusText}`);
  }
  return response.json();
};

/** 单个加速源的健康状态（来自后台周期探测 + 手动测速，服务端汇总）。 */
export interface MirrorStat {
  key: string;
  label: string;
  /** 首字节延迟（ms）；GitHub 源体检以吞吐为准，此值仅参考 */
  latency_ms: number;
  /** 吞吐测速（字节/秒，仅 GitHub 文件加速源；0 = 未测出） */
  speed_bps?: number;
  /** 0.6.333 F2：ok 正常 / limited 429 限流（临时、链路可达）/ fail 真实故障 / '' 未探测 */
  status: 'ok' | 'limited' | 'fail' | '';
  /** 0.6.321 F6：原因短语（fail 与 limited 时有值） */
  error?: string;
  last_check: string;
  consec_fails: number;
  /** 2026-11-04：续传深测结论（true=支持 Range 续传 / false=深测失败 / undefined=未深测） */
  resume_ok?: boolean;
}

export interface MirrorSwitchInfo {
  from: string;
  to: string;
  time: string;
  reason: string;
}

/** GitHub 加速源健康监测快照（智能监测 + 自动切换）。 */
export interface MirrorHealth {
  mirrors: MirrorStat[];
  /** 用户在设置里选定的镜像 key（auto = 智能模式） */
  selected: string;
  /** 当前实际生效的镜像 key（auto 时 = 最稳定源） */
  active: string;
  last_probe: string;
  last_switch?: MirrorSwitchInfo | null;
  interval_s: number;
  /** 下一轮测速到期时刻（= last_probe + interval_s，后端 RFC3339）。
   *  2026-11-26 B-MIRROR-PROBE-VISIBILITY P1-2：降频不再隐形。 */
  next_probe?: string;
  /** 当前是否被「UI 不活跃」门控拉长（实际最慢 idle_gap_s）。 */
  idle_throttled?: boolean;
  /** 不活跃时的最大间隔（秒，issue #39：21600 = 6 小时）。 */
  idle_gap_s?: number;
  /** 2026-11-27 盲点 4b：本次 ?refresh=1 是否被服务端去重/节流（并发合并或
   *  距上次用户触发探测 <5s）。true = 本轮没有单独跑探测，last_probe 不会变。
   *  旧后端不带该字段 → undefined，按"未被节流"处理。 */
  throttled?: boolean;
}

export const fetchMirrorHealth = async (refresh = false): Promise<MirrorHealth> => {
  const params = refresh ? '?refresh=1' : '';
  const response = await apiFetch(apiUrl(`/api/mirrors/health${params}`));
  if (!response.ok) {
    throw new Error(`Failed to fetch mirror health: ${response.statusText}`);
  }
  return response.json();
};

/** Docker 镜像加速健康监测快照（与 GitHub 版同构）。 */
export const fetchDockerMirrorHealth = async (refresh = false): Promise<MirrorHealth> => {
  const params = refresh ? '?refresh=1' : '';
  const response = await apiFetch(apiUrl(`/api/mirrors/docker/health${params}`));
  if (!response.ok) {
    throw new Error(`Failed to fetch docker mirror health: ${response.statusText}`);
  }
  return response.json();
};


// ── 外部应用源（FnDepot V1/V2 协议）──────────────────────────────────────────

export interface SourceEntry {
  id: string;
  name: string;
  url: string;
  author?: string;
  homepage?: string;
  /** 源声明的问题反馈地址（moo.json / fnpack.json 的 bug_report_url）。
   *  仅详情接口下发（列表瘦身剥离），详情页渲染「问题反馈」链接。 */
  bug_report_url?: string;
  app_count: number;
  error?: string;
  last_fetched?: string;
  /** 源是否启用（关闭后不再抓取）；内置官方源恒为 true */
  enabled?: boolean;
  /** 连续「刷新成功但 0 应用」次数（自动监测：连续 5 次自动关闭） */
  empty_streak?: number;
  /** 连续「确定性刷新失败」轮数（2026-11-26 CARE；与 empty_streak 分因展示：
   *  失败态与空源态在界面上不能都说成「无应用」）。 */
  fail_streak?: number;
  /** 最近一次刷新失败的简短原因（已脱敏；界面截 40 字，全文放 title） */
  last_error?: string;
  /** 停用来源（只读）：'auto-care' = 连续刷新失败被自动停用（会低频自愈）；
   *  空 = 未停用或用户手动关闭。仅用于分因展示，不影响开关语义。 */
  disabled_by?: 'auto-care' | '';
  /** 30 天内自动恢复已达上限（2026-11-26 CARE P1-1b，只读）：
   *  服务端已停止自动恢复，保持停用等人工确认；与 disabled_by='auto-care' 同时出现。 */
  heal_capped?: boolean;
  /** 30 天内已自动恢复次数（只读；配合 heal_capped 显示「已达 N 次」） */
  heal_count_30d?: number;
  /** 最近一次自动恢复时间（RFC3339，只读；24h 内展示「已自动恢复」并以相对时间标注） */
  last_recovered_at?: string;
  /** 是否关注（星标，0.6.143）；关注源新增应用时推通知 */
  favorite?: boolean;
  /** ── 源重合率（0.6.326z，只读信号）──
   * FnDepot 式内容重合率：该源与「最相似的对方源」的应用名/版本重合情况
   * （与 fork 标志无关，用于让「同 owner 且 fork=false 的整仓复制源」可见）。
   * **绝非停源依据**：无按钮、不影响源状态、不进应用详情页「溯源」行。
   * 官方源（fnos-official）恒无这些字段。 */
  overlap_risk?: 'none' | 'low' | 'medium' | 'high';
  /** 最相似的对方源名（平票取字典序小者） */
  overlap_with?: string;
  /** appname 重合数 */
  overlap_name_count?: number;
  /** appname|version 重合数 */
  overlap_exact_count?: number;
  /** 名称重合率 = 重合数 / max(两源应用数) */
  overlap_name_ratio?: number;
  /** 精确重合率（同名同版本） */
  overlap_exact_ratio?: number;
  /** 本方独有 appname 数（「停掉它会丢多少」） */
  overlap_unique_names?: number;
  /** 本方应用数（比值分母依据） */
  overlap_self_count?: number;
}

export interface SourcesResponse {
  sources: SourceEntry[];
  /** 上次源列表抓取成功时刻（RFC3339；从未跑过则缺省）。
   *  2026-11-26 B-SRC-LISTSYNC 缺陷 1：让「在跑」与「摆设」可区分。 */
  last_list_sync_at?: string;
  /** 上轮新增源数 / 清单条数 / 失败数 / 退避跳过数 */
  last_list_sync_added?: number;
  last_list_sync_fetched?: number;
  last_list_sync_failed?: number;
  last_list_sync_backoff?: number;
}

/** 0.6.198 搜索源链接：归一化 key → 源名集合（公开端点，不含原始 URL） */
export interface SearchSourceKeyEntry {
  key: string;
  names: string[];
}

export const fetchSearchSourceKeys = async (): Promise<SearchSourceKeyEntry[]> => {
  const response = await apiFetch(apiUrl('/api/search/source-keys'));
  if (!response.ok) {
    throw new Error(`Failed to fetch source keys: ${response.statusText}`);
  }
  return response.json();
};

const extractError = async (response: Response, fallback: string): Promise<string> => {
  try {
    const body = await response.json();
    if (body && body.error) return body.error;
  } catch {
    // 非 JSON 错误体，用 fallback
  }
  return fallback;
};

export const fetchSources = async (): Promise<SourcesResponse> => {
  const response = await apiFetch(apiUrl('/api/sources'));
  if (!response.ok) {
    throw new Error(await extractError(response, `获取应用源列表失败: ${response.statusText}`));
  }
  return response.json();
};

/** 添加外部应用源。后端会立即抓取+解析验证，可能耗时数秒。 */
export const addSource = async (url: string, name?: string): Promise<SourceEntry> => {
  const response = await apiFetch(apiUrl('/api/sources'), {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ url, name: name || undefined }),
  });
  if (!response.ok) {
    throw new Error(await extractError(response, `添加应用源失败: ${response.statusText}`));
  }
  const body = await response.json();
  return body.source as SourceEntry;
};

export interface BatchSourceResult {
  url: string;
  ok: boolean;
  name?: string;
  /** 0.6.173：与列表已有源/本批已加源同地址，跳过（只保留一个），非错误 */
  deduped?: boolean;
  error?: string;
}

/** 批量添加外部应用源（多行输入一次提交）。单条失败不影响其他条。 */
export const addSourcesBatch = async (
  items: { url: string; name?: string }[],
): Promise<{ added: number; deduped: number; results: BatchSourceResult[] }> => {
  const response = await apiFetch(apiUrl('/api/sources/batch'), {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ items }),
  });
  if (!response.ok) {
    throw new Error(await extractError(response, `批量添加应用源失败: ${response.statusText}`));
  }
  return response.json();
};

/** 手动同步单个外部源（立即抓取，返回最新应用数）。 */
export const syncSource = async (id: string): Promise<SourceEntry> => {
  const response = await apiFetch(apiUrl(`/api/sources/${encodeURIComponent(id)}/sync`), {
    method: 'POST',
  });
  if (!response.ok) {
    throw new Error(await extractError(response, `同步应用源失败: ${response.statusText}`));
  }
  const body = await response.json();
  return body.source as SourceEntry;
};

/** 一键刷新所有应用源（0.6.171，并发 8、只刷已启用源、单源失败不影响其他）。 */
export const syncAllSources = async (): Promise<{
  total: number;
  synced: number;
  failed: { name: string; error: string }[];
}> => {
  const response = await apiFetch(apiUrl('/api/sources/sync-all'), { method: 'POST' });
  if (!response.ok) {
    throw new Error(await extractError(response, `刷新所有应用源失败: ${response.statusText}`));
  }
  return response.json();
};

/** 一键恢复所有默认应用源（0.6.172）：补齐被删/缺失的默认源 +
 *  相同源地址去重（只保留一个，官方源永不被删）。 */
export const restoreDefaultSources = async (): Promise<{
  fetched: number;
  restored: number;
  already: number;
  failed: number;
  deduped: number;
  restored_names?: string[];
  removed_names?: string[];
  errors?: string[];
}> => {
  const response = await apiFetch(apiUrl('/api/sources/restore-defaults'), { method: 'POST' });
  if (!response.ok) {
    throw new Error(await extractError(response, `恢复默认应用源失败: ${response.statusText}`));
  }
  return response.json();
};

/** 0.6.318：一键删除历史默认源（dryRun=true 只预检不落变更）。
 *  范围=命中旧默认清单的现有源（含与默认精选源重叠的条目，
 *  删后可用「恢复源」找回）；官方源与清单外自加源不受影响。 */
export const deleteDefaultSources = async (dryRun: boolean): Promise<{
  dry_run: boolean;
  scanned: number;
  deleted: number;
  deleted_names?: string[];
  errors?: string[];
}> => {
  const response = await apiFetch(apiUrl(`/api/sources/delete-defaults${dryRun ? '?dry_run=1' : ''}`), { method: 'POST' });
  if (!response.ok) {
    throw new Error(await extractError(response, `删除默认源失败: ${response.statusText}`));
  }
  return response.json();
};

/** 同步内置源列表：自动发现并添加列表中未添加过的 FnDepot 应用源。 */
export const syncSourceList = async (): Promise<SourceListSyncResult> => {
  const response = await apiFetch(apiUrl('/api/sources/sync-list'), { method: 'POST' });
  if (!response.ok) {
    throw new Error(await extractError(response, `同步源列表失败: ${response.statusText}`));
  }
  return response.json();
};

/** 从同机 New Store（fnos-apps-store）同步全部应用源（含 0 应用源；只增不删）。 */
export const removeSource = async (id: string): Promise<void> => {
  const response = await apiFetch(apiUrl(`/api/sources/${encodeURIComponent(id)}`), {
    method: 'DELETE',
  });
  if (!response.ok) {
    throw new Error(await extractError(response, `删除应用源失败: ${response.statusText}`));
  }
};

/** 开启/关闭应用源（关闭后不再抓取，其应用从目录移除）。 */
/** 重命名应用源（应用列表的源徽章自动跟随）。 */
export const renameSource = async (id: string, name: string): Promise<void> => {
  const response = await apiFetch(apiUrl(`/api/sources/${encodeURIComponent(id)}/rename`), {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ name }),
  });
  if (!response.ok) {
    throw new Error(await extractError(response, `重命名应用源失败: ${response.statusText}`));
  }
};

/** 关注/取消关注应用源（0.6.143 源行星标）。关注源新增应用时推通知。 */
export const toggleSourceFavorite = async (id: string, favorite: boolean): Promise<void> => {
  const response = await apiFetch(apiUrl(`/api/sources/${encodeURIComponent(id)}/favorite`), {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ favorite }),
  });
  if (!response.ok) {
    throw new Error(await extractError(response, `更新源关注失败: ${response.statusText}`));
  }
};

export const toggleSource = async (id: string, enabled: boolean): Promise<void> => {
  const response = await apiFetch(apiUrl(`/api/sources/${encodeURIComponent(id)}/toggle`), {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ enabled }),
  });
  if (!response.ok) {
    throw new Error(await extractError(response, `切换应用源状态失败: ${response.statusText}`));
  }
};

/** 已下载的 FPK 缓存条目。 */
export interface FpkDownloadFile {
  name: string;
  size: number;
  mod_at: string;
  /** FPK 清单里的 appname（解析失败为空）。 */
  appname?: string;
  /** 包 manifest 的 display_name（中文名/正式名；后台索引未就绪时为空）。 */
  display_name?: string;
  /** 0.6.392：包 manifest 的 version（列表第三行，显示在安装包大小前）。 */
  version?: string;
  /** 0.6.332 F4：manifest 正在后台解析（首开列表的前几秒）。true 时副行显示「解析中…」。 */
  parsing?: boolean;
  /** 该应用当前是否已安装（含官方中心/其他方式安装）。 */
  installed?: boolean;
  /** 2026-11-26：包对应的应用源名（目录未就绪/不在目录里时为空；用于搜索/展示）。 */
  source?: string;
}

/**
 * 应用源显示名：官方应用中心 → 中文，内置目录（原 fnos-store 源）→ "fnos-store"，
 * 外部 FnDepot 源用其显示名。搜索/筛选/徽章统一走这里。
 */
export const sourceLabel = (app: AppInfo): string => {
  switch (app.source) {
    case 'fnos-official': return '飞牛应用中心源';
    case 'fnos-apps': return 'fnos-store';
    default: return app.source || '';
  }
};

/** 开发者显示名：内置目录（fnos-apps）的应用统一显示为 conversun。 */
export const effectiveMaintainer = (app: AppInfo): string =>
  app.maintainer || (app.source === 'fnos-apps' ? 'conversun' : '');

/**
 * 角色徽章归并（0.6.606）：源 / 开发者 / 发布者三者显示名相同（忽略大小写与首尾空格）
 * 时只渲染一枚徽章，图标按 source → author → distributor 顺序前置，名称只出现一次。
 * 三者的点击动作都是同一个文本筛选（App.tsx applyTextFilter），合并无功能损失。
 */
export type AppRoleKind = 'source' | 'author' | 'distributor';
export interface AppRoleBadge {
  name: string;
  roles: AppRoleKind[];
}
export const appRoleBadges = (app: AppInfo): AppRoleBadge[] => {
  const items: { kind: AppRoleKind; name: string }[] = [];
  const src = sourceLabel(app).trim();
  const author = effectiveMaintainer(app).trim();
  const dist = (app.distributor || '').trim();
  if (src) items.push({ kind: 'source', name: src });
  if (author) items.push({ kind: 'author', name: author });
  if (dist) items.push({ kind: 'distributor', name: dist });
  const groups: AppRoleBadge[] = [];
  for (const it of items) {
    const key = it.name.toLowerCase();
    const hit = groups.find(g => g.name.toLowerCase() === key);
    if (hit) {
      if (!hit.roles.includes(it.kind)) hit.roles.push(it.kind);
    } else {
      groups.push({ name: it.name, roles: [it.kind] });
    }
  }
  return groups;
};

/** 合并徽章的 title 文案：按包含的角色拼「源 / 开发者 / 发布者」。 */
export const appRoleLabel = (roles: AppRoleKind[]): string =>
  roles.map(r => (r === 'source' ? '源' : r === 'author' ? '开发者' : '发布者')).join(' / ');

/**
 * 把可能混有 HTML 片段的描述文本转成纯文本（列表卡/行列表按纯文本渲染）。
 * 部分官方应用 desc 里带 <h1>/<p>/<strong> 等标签，直接插会露出标签；
 * 去标签 + 解码常见实体 + 折叠空白。
 */
export const descriptionPlainText = (t: string): string => {
  if (!t) return '';
  let s = t;
  // 0.6.368：此前只在「存在 <字母 开标签」时才去标签——`</br>` / `</p>` 这类
  // 只有闭合标签的 desc（AMD-Container-Toolkit 等 16 个已装应用命中）原样把
  // 标签显示给用户。改为「出现完整标签片段（开或闭）」即清洗；`</br>` 按换行处理。
  if (/<\/?[a-z][a-z0-9]*(\s[^>]*)?\/?>/i.test(s)) {
    s = s
      .replace(/<\s*\/?\s*br\s*\/?\s*>/gi, '\n')
      .replace(/<\s*\/\s*(p|div|li|h[1-6]|tr|blockquote)\s*>/gi, '\n')
      .replace(/<[^>]+>/g, ' ');
  }
  s = s
    .replace(/&nbsp;/gi, ' ')
    .replace(/&amp;/gi, '&')
    .replace(/&lt;/gi, '<')
    .replace(/&gt;/gi, '>')
    .replace(/&quot;/gi, '"')
    .replace(/&#39;/gi, "'")
    .replace(/[ \t]+\n/g, '\n')
    .replace(/\n{2,}/g, '\n');
  return s.trim();
};

/** FPK 下载目录 + 已下载列表（设置页「FPK 下载目录」同步展示）。 */
export const fetchFpkDownloads = async (): Promise<{ dir: string; files: FpkDownloadFile[] }> => {
  const response = await apiFetch(apiUrl('/api/fpk-downloads'));
  if (!response.ok) {
    throw new Error(await extractError(response, `获取 FPK 下载列表失败: ${response.statusText}`));
  }
  return response.json();
};

/** 删除单个已下载 FPK 缓存。 */
export const deleteFpkDownload = async (name: string): Promise<void> => {
  const response = await apiFetch(apiUrl(`/api/fpk-downloads/${encodeURIComponent(name)}`), {
    method: 'DELETE',
  });
  if (!response.ok) {
    throw new Error(await extractError(response, `删除 FPK 缓存失败: ${response.statusText}`));
  }
};

/** 0.6.393：批量删除已下载 FPK 缓存（对齐 moo-mate 批量删除）。
 *  一次请求逐项处理：非法名/删除失败进 `failed`；文件本就不存在计入 `deleted`。 */
export interface FpkBatchDeleteResult {
  ok: boolean;
  deleted: number;
  failed?: { name: string; error: string }[];
}
export const batchDeleteFpkDownloads = async (names: string[]): Promise<FpkBatchDeleteResult> => {
  const response = await apiFetch(apiUrl('/api/fpk-downloads/batch-delete'), {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ names }),
  });
  if (!response.ok) {
    throw new Error(await extractError(response, `批量删除 FPK 缓存失败: ${response.statusText}`));
  }
  return response.json();
};

/** 321R7 E：上传本地 FPK 安装包（手机/电脑文件）到 FPK 下载目录。
 *  multipart 字段名 `file`；后端仅收 .fpk（大小写归一）、≤512MB、同名覆盖。 */
export const uploadFpkDownload = async (file: File): Promise<{ name: string; size: number; replaced: boolean }> => {
  const fd = new FormData();
  fd.append('file', file);
  // 勿设 Content-Type：浏览器需自管 multipart 边界；apiFetch 自动补 X-Moo-Admin
  const response = await apiFetch(apiUrl('/api/fpk-downloads/upload'), {
    method: 'POST',
    body: fd,
  });
  if (!response.ok) {
    throw new Error(await extractError(response, `上传 FPK 失败: ${response.statusText}`));
  }
  return response.json();
};

/** 直接安装已下载的 FPK 缓存（SSE 进度流；不重新下载，文件保留在缓存中）。 */
export const installFpkDownload = (name: string, onEvent: SSECallback, wizard?: WizardParam[], allowUserAuthorizationPaths?: boolean): SSEHandle => {
  const params = new URLSearchParams();
  if (wizard && wizard.length) params.set('wizard', JSON.stringify(wizard));
  if (typeof allowUserAuthorizationPaths === 'boolean') {
    params.set('allow_user_authorization_paths', allowUserAuthorizationPaths ? 'true' : 'false');
  }
  const qs = params.toString() ? `?${params.toString()}` : '';
  return streamSSE(apiUrl(`/api/fpk-downloads/${encodeURIComponent(name)}/install${qs}`), onEvent);
};

/** 0.6.614 B1：按服务端路径安装本地 FPK（文件管理器双击 .fpk 入口）。
 *  后端只接受管理员 + 存储卷内的常规 .fpk 文件。 */
export const installFpkPath = (path: string, onEvent: SSECallback): SSEHandle => {
  return streamSSE(apiUrl(`/api/fpk-downloads/install-path?path=${encodeURIComponent(path)}`), onEvent);
};

/** 0.6.651：本地/缓存 FPK 安装前的签名预检（对齐平台的 packageVerification）。
 *  ok=false 表示拿不到核验结果（网络/暂存失败），调用方按「无法校验」提示。
 *  requires_confirmation=true 时必须让用户确认后再安装。 */
export interface FpkSignatureInfo {
  ok: boolean;
  app_name?: string;
  version?: string;
  status?: string;
  reason?: string;
  requires_confirmation?: boolean;
  error?: string;
}

export const checkFpkSignature = async (target: { path?: string; name?: string }): Promise<FpkSignatureInfo> => {
  try {
    const response = await apiFetch(apiUrl('/api/fpk-downloads/signature'), {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(target),
    });
    if (!response.ok) return { ok: false, error: `签名预检失败（HTTP ${response.status}）` };
    return (await response.json()) as FpkSignatureInfo;
  } catch (e) {
    return { ok: false, error: e instanceof Error ? e.message : String(e) };
  }
};

/** Install wizard definition for a downloaded FPK (same shape as app source wizards). */
export const fetchFpkDownloadWizard = async (name: string): Promise<AppWizard> => {
  const response = await apiFetch(apiUrl(`/api/fpk-downloads/${encodeURIComponent(name)}/wizard`));
  if (!response.ok) throw new Error('获取安装向导失败');
  return response.json() as Promise<AppWizard>;
};

/** 手动排序应用源（传全部自定义源 ID 的新顺序；官方源固定置顶不受影响）。 */
export const reorderSources = async (order: string[]): Promise<void> => {
  const response = await apiFetch(apiUrl('/api/sources/reorder'), {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ order }),
  });
  if (!response.ok) {
    throw new Error(await extractError(response, `排序应用源失败: ${response.statusText}`));
  }
};

/** 应用详情页资源（README / 预览图 / README 内嵌图片代理）的代理地址，走后端镜像链。 */
export const assetUrl = (appname: string, type: 'readme' | 'preview' | 'readme-img', index?: number, imgUrl?: string): string =>
  apiUrl(`/api/apps/${encodeURIComponent(appname)}/asset?type=${type}${index != null ? `&index=${index}` : ''}${type === 'readme-img' && imgUrl ? `&u=${encodeURIComponent(imgUrl)}` : ''}`);

/**
 * README 内嵌图片改写：github 系 host 的图直连在国内浏览器常慢/挂，
 * 改走后端 readme-img 代理（镜像竞速 + 7 天缓存）。其余 host
 * （shields/juejin 等）浏览器直连更快，不动。
 */
const PROXY_IMG_HOSTS = new Set([
  'raw.githubusercontent.com',
  'github.com',
  'github.githubassets.com',
  'user-images.githubusercontent.com',
  'camo.githubusercontent.com',
  'codeload.github.com',
  'objects.githubusercontent.com',
]);

export const rewriteReadmeImgSrc = (src: string | undefined | null, appKey: string): string => {
  if (!src) return src || '';
  try {
    const u = new URL(src, window.location.origin);
    if (u.protocol === 'https:' || u.protocol === 'http:') {
      if (PROXY_IMG_HOSTS.has(u.hostname)) {
        return assetUrl(appKey, 'readme-img', undefined, u.toString());
      }
    }
  } catch {
    /* 非法 URL 原样返回 */
  }
  return src;
};

export interface StatusResponse {
  version?: string;
  platform: string;
}

export interface StoreUpdateInfo {
  current_version: string;
  available_version?: string;
  has_update: boolean;
  /** 0.6.299：探测失败时后端回带——有 last_error 而 has_update=false = 探测失败，不是「已是最新」 */
  last_check?: number;
  last_error?: string;
  /** 0.6.311：最新版本 release 正文（更新日志）；兜底探测通道无值时缺省 */
  latest_changelog?: string;
}

export const fetchSettings = async (): Promise<Settings> => {
  const response = await apiFetch(apiUrl('/api/settings'));
  if (!response.ok) {
    throw new Error(`Failed to fetch settings: ${response.statusText}`);
  }
  return response.json();
};

// 后台任务（安装/更新/下载在客户端断开后继续跑；轮询它看进度）
export interface BackgroundTask {
  /** 任务唯一 ID（下载任务）；同一应用多次下载是不同的 id。 */
  id?: string;
  appname: string;
  op: string; // "install" | "update" | "download"
  status: string; // "queued" | "running" | "paused" | "done" | "failed"
  step?: string;
  progress?: number;
  message?: string;
  new_version?: string;
  downloaded?: number;
  total?: number;
  speed?: number;
}

export const fetchTasks = async (): Promise<BackgroundTask[]> => {
  const response = await apiFetch(apiUrl('/api/tasks'));
  if (!response.ok) {
    throw new Error(`Failed to fetch tasks: ${response.statusText}`);
  }
  return response.json();
};

/** 清除已完成/失败/暂停的下载任务（运行中会 400；已写文件保留在下载目录）。 */
export const clearDownloadTask = async (id: string): Promise<void> => {
  const response = await apiFetch(apiUrl(`/api/tasks/${encodeURIComponent(id)}`), {
    method: 'DELETE',
  });
  if (!response.ok) {
    let msg = response.statusText;
    try {
      const j = await response.json();
      if (j?.error) msg = j.error;
    } catch { /* 忽略解析失败 */ }
    throw new Error(msg);
  }
};

/** 暂停进行中的 FPK 下载（.part 保留，可继续；释放该应用的队列槽位）。 */
export const pauseDownload = async (appname: string): Promise<void> => {
  const response = await apiFetch(apiUrl(`/api/apps/${encodeURIComponent(appname)}/task/pause`), {
    method: 'POST',
  });
  if (!response.ok) {
    throw new Error(await extractError(response, `暂停下载失败: ${response.statusText}`));
  }
};

/** 继续暂停的 FPK 下载（Range 续传；立即返回，进度走后台任务）。 */
export const resumeDownload = async (appname: string): Promise<void> => {
  const response = await apiFetch(apiUrl(`/api/apps/${encodeURIComponent(appname)}/task/resume`), {
    method: 'POST',
  });
  if (!response.ok) {
    throw new Error(await extractError(response, `继续下载失败: ${response.statusText}`));
  }
};

// 字段均可选：后端按「缺省不改动」处理（读全量→改单字段→写回），
// 允许局部更新（如只切下载目录 / 只切自动更新开关）。
/** PUT /api/settings 的响应（目前只用于「测速间隔已回退」提示）。 */
export interface UpdateSettingsResult {
  ok?: boolean;
  /** 键 = gh/dk，值 = 实际生效分钟数（仅本次提交的组发生回落时才出现）。 */
  probe_interval_fallback?: Record<string, number>;
}

export const updateSettings = async (settings: { check_interval_hours?: number; mirror?: string; mirror_include_direct?: boolean; docker_mirror?: string; custom_github_mirror?: string; custom_docker_mirror?: string; custom_github_mirrors?: string[]; custom_docker_mirrors?: string[]; install_volume?: number; install_auto_start?: boolean; source_list_url?: string; source_list_disabled?: boolean; source_list_allow_private?: boolean; github_token?: string; official_session_encrypt?: boolean; official_scope_mode?: OfficialScopeMode; download_dir?: string; source_auto_care_disabled?: boolean; auto_update?: boolean; auto_correct?: boolean; catalog_language?: string; update_policy?: string; dedup_policy?: string; auto_update_dep_policy?: string; auto_update_dep_allow?: string[]; auto_update_window_start?: string; auto_update_window_end?: string; backup_dir?: string | null; backup_auto?: boolean; backup_interval_days?: number; cache_clean_days?: number; cache_clean_every_days?: number; log_lines?: number; gh_probe_hours?: number; gh_probe_minutes?: number; dk_probe_hours?: number; dk_probe_minutes?: number; proxy_enabled?: boolean; proxy_url?: string; dock_order?: string[]; settings_tab_order?: string[] }): Promise<UpdateSettingsResult> => {
  const response = await apiFetch(apiUrl('/api/settings'), {
    method: 'PUT',
    headers: {
      'Content-Type': 'application/json',
    },
    body: JSON.stringify(settings),
  });
  if (!response.ok) {
    throw new Error(await extractError(response, `Failed to update settings: ${response.statusText}`));
  }
  // 2026-11-26 B-MIRROR-PROBE-VISIBILITY P1-3：0h0m/越界时后端会回落默认值，
  // 这里把「已回退」明细回给调用方（设置页据此 toast，不再静默）。
  return (await response.json().catch(() => ({}))) as UpdateSettingsResult;
};

// ── Docker 系统镜像源应用（0.6.269，M4 Docker 优选接入）────────────────
export interface DockerMirrorStatus {
  daemon_json_exists: boolean;
  mirrors: string[];
  docker_active: boolean;
  applied?: boolean;
  error?: string;
  last_applied?: {
    applied_at: string;
    mirror: string;
    mirrors: string[];
    backup_file?: string;
    docker_active: boolean;
  };
}
export const fetchDockerMirrorStatus = async (): Promise<DockerMirrorStatus> => {
  const res = await apiFetch(apiUrl('/api/settings/docker-mirror/status'));
  if (!res.ok) throw new Error(`获取 Docker 镜像源状态失败: ${res.status}`);
  return res.json();
};
/** 0.6.512 清单目录化：加速源清单同步 / 恢复 / 本机删除默认源。 */
export const syncMirrorLists = async (): Promise<{ ok: boolean; github?: number; docker?: number; error?: string }> => {
  const res = await apiFetch(apiUrl('/api/mirrors/sync'), { method: 'POST' });
  if (!res.ok) throw new Error(await extractError(res, `同步加速源清单失败: ${res.status}`));
  return res.json();
};

export const restoreMirrorLists = async (): Promise<{ ok: boolean; github?: number; docker?: number; error?: string }> => {
  const res = await apiFetch(apiUrl('/api/mirrors/restore'), { method: 'POST' });
  if (!res.ok) throw new Error(await extractError(res, `恢复默认加速源失败: ${res.status}`));
  return res.json();
};

export const setMirrorHidden = async (body: { keys?: string[]; add?: string[]; remove?: string[] }): Promise<{ ok: boolean; hidden: string[] }> => {
  const res = await apiFetch(apiUrl('/api/mirrors/hidden'), {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(body),
  });
  if (!res.ok) throw new Error(await extractError(res, `保存删除记录失败: ${res.status}`));
  return res.json();
};

export const applyDockerMirror = async (
  mirror: string,
  customUrl: string,
): Promise<{
  ok: boolean;
  message: string;
  mirrors: string[];
  restarted: boolean;
  // 0.6.325 安全加固 R2：mirror=auto 时后端回传的「实际选中源」（可据此告知用户）
  auto_mirror?: string;
  auto_label?: string;
  auto_latency_ms?: number;
}> => {
  const res = await apiFetch(apiUrl('/api/settings/docker-mirror/apply'), {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ mirror, custom_url: customUrl }),
  });
  if (!res.ok) {
    throw new Error(await extractError(res, `应用 Docker 镜像源失败: ${res.status}`));
  }
  return res.json();
};

/** 备份设置：备份列表 + 备份/清理设置 + FPK 缓存统计。 */
export const fetchBackups = async (): Promise<BackupsResponse> => {
  const response = await apiFetch(apiUrl('/api/backups'));
  if (!response.ok) {
    throw new Error(await extractError(response, `Failed to fetch backups: ${response.statusText}`));
  }
  return response.json();
};

// ── 通知设置（0.6.120，形式对齐 fn-knock 事件中心：渠道/规则/记录）──

/** 一类可通知事件（后端目录项）。 */
export interface NotifyEvent {
  key: string;
  label: string;
  desc: string;
  group: string;
  default: boolean;
}

/** GET /api/notify-settings 响应。events 为解析后的开/关（按目录缺省）。 */
export interface NotifySettings {
  enabled: boolean;
  events: Record<string, boolean>;
  catalog: NotifyEvent[];
  mem_alert_mb: number;
  cpu_alert_pct: number;
  /** 通知详情页基础地址（0.6.144，卡片形式跳转用；空 = 未配置）。 */
  view_base?: string;
}

// ── 推送渠道（0.6.121）──

/** 渠道连接参数字段定义（前端动态表单）。 */
export interface ChannelFieldDef {
  key: string;
  label: string;
  placeholder?: string;
  required: boolean;
  sensitive?: boolean;
  default?: string;
}

/** 一类渠道的静态定义。 */
export interface ChannelDef {
  type: string;
  label: string;
  desc: string;
  fields: ChannelFieldDef[];
  supports_markdown: boolean;
}

/** 一个推送渠道（params 为脱敏回显值，"****" 前缀 = 未改动）。 */
export interface NotifyChannel {
  id: string;
  type: string;
  name: string;
  enabled: boolean;
  params: Record<string, string>;
  timeout?: number;
  /** 通知形式（0.6.144，仅 wecom 生效）：""/markdown 默认 | markdown_v2 | card。 */
  format?: string;
  /** 通知信息长度（0.6.175，全部渠道）：""/friendly 友好默认 | concise 简洁 | full 完整详细。 */
  verbosity?: string;
}

export const fetchNotifySettings = async (): Promise<NotifySettings> => {
  const response = await apiFetch(apiUrl('/api/notify-settings'));
  if (!response.ok) {
    throw new Error(await extractError(response, `Failed to fetch notify settings: ${response.statusText}`));
  }
  return response.json();
};

/** GET /api/notify-channels：渠道列表（脱敏）+ 渠道定义。 */
export const fetchNotifyChannels = async (): Promise<{ channels: NotifyChannel[]; definitions: ChannelDef[] }> => {
  const response = await apiFetch(apiUrl('/api/notify-channels'));
  if (!response.ok) {
    throw new Error(await extractError(response, `Failed to fetch notify channels: ${response.statusText}`));
  }
  return response.json();
};

/** POST /api/notify-channels：新增渠道。 */
export const addNotifyChannel = async (ch: Omit<NotifyChannel, 'id'>): Promise<NotifyChannel> => {
  const response = await apiFetch(apiUrl('/api/notify-channels'), {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(ch),
  });
  if (!response.ok) {
    throw new Error(await extractError(response, `Failed to add notify channel: ${response.statusText}`));
  }
  const data = await response.json();
  return data.channel as NotifyChannel;
};

/** PUT /api/notify-channels/{id}：更新渠道（脱敏参数 = 未改动）。 */
export const updateNotifyChannel = async (id: string, ch: Partial<NotifyChannel>): Promise<NotifyChannel> => {
  const response = await apiFetch(apiUrl(`/api/notify-channels/${id}`), {
    method: 'PUT',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(ch),
  });
  if (!response.ok) {
    throw new Error(await extractError(response, `Failed to update notify channel: ${response.statusText}`));
  }
  const data = await response.json();
  return data.channel as NotifyChannel;
};

/** DELETE /api/notify-channels/{id}：删除渠道。 */
export const deleteNotifyChannel = async (id: string): Promise<void> => {
  const response = await apiFetch(apiUrl(`/api/notify-channels/${id}`), { method: 'DELETE' });
  if (!response.ok) {
    throw new Error(await extractError(response, `Failed to delete notify channel: ${response.statusText}`));
  }
};

/** POST /api/notify-channels/test：弹窗内「测试提供商」（0.6.139）——用当前表单值直接测试，不落盘。 */
export const testNotifyChannelDraft = async (
  channel: { id?: string; type: string; name: string; params: Record<string, string>; format?: string },
): Promise<void> => {
  const response = await apiFetch(apiUrl('/api/notify-channels/test'), {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(channel),
  });
  const data = await response.json().catch(() => ({}));
  if (!response.ok || data.ok === false) {
    throw new Error(data.error || `Failed to test notify channel: ${response.statusText}`);
  }
};

/** POST /api/notify-channels/{id}/test：发送测试消息。 */
export const testNotifyChannel = async (id: string): Promise<void> => {
  const response = await apiFetch(apiUrl(`/api/notify-channels/${id}/test`), { method: 'POST' });
  const data = await response.json().catch(() => ({}));
  if (!response.ok || data.ok === false) {
    throw new Error(data.error || `Failed to test notify channel: ${response.statusText}`);
  }
};

/** POST /api/notify/welcome：手动重发「欢迎使用Moo」欢迎语（0.6.155）。
 *  事件开关关闭时后端静默（sent=false + reason）。 */
export const fireNotifyWelcome = async (): Promise<{ sent: boolean; reason?: string }> => {
  const response = await apiFetch(apiUrl('/api/notify/welcome'), { method: 'POST' });
  const data = await response.json().catch(() => ({}));
  if (!response.ok || data.ok === false) {
    throw new Error(data.error || `Failed to fire welcome notification: ${response.statusText}`);
  }
  return { sent: data.sent !== false, reason: data.reason };
};

/** POST /api/notify/fire：手动触发任意事件通知（0.6.170，通知规则行门铃）。
 *  事件开关关闭时后端静默（sent=false + reason）。 */
export const fireNotifyEvent = async (event: string): Promise<{ sent: boolean; reason?: string }> => {
  const response = await apiFetch(apiUrl('/api/notify/fire'), {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ event }),
  });
  const data = await response.json().catch(() => ({}));
  if (!response.ok || data.ok === false) {
    throw new Error(data.reason || data.error || `Failed to fire notification: ${response.statusText}`);
  }
  return { sent: data.sent !== false, reason: data.reason };
};

/**
 * PUT /api/notify-settings。enabled / events 均为可选（缺省 = 不改动）；
 * events 为合并语义（只改提交的 key）。返回保存后的完整解析值（事件全集）。
 */
export const updateNotifySettings = async (
  patch: { enabled?: boolean; events?: Record<string, boolean>; view_base?: string },
): Promise<{ enabled: boolean; events: Record<string, boolean> }> => {
  const response = await apiFetch(apiUrl('/api/notify-settings'), {
    method: 'PUT',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(patch),
  });
  if (!response.ok) {
    throw new Error(await extractError(response, `Failed to update notify settings: ${response.statusText}`));
  }
  const data = await response.json();
  return { enabled: data.enabled, events: data.events };
};

/** 一条通知记录（时间戳 Unix 秒，新→旧）。 */
export interface NotifyLogEntry {
  ts: number;
  event: string;
  msg: string;
  ok: boolean;
  /** 完整通知正文（0.6.143：应用内记录方格折叠卡展示；外部渠道可能是紧凑版）。 */
  content?: string;
  /** 渠道名 → 发送错误（缺省/空 = 无渠道或全部成功）。 */
  channels?: Record<string, string>;
}

export const fetchNotifyLog = async (): Promise<NotifyLogEntry[]> => {
  const response = await apiFetch(apiUrl('/api/notify-log'));
  if (!response.ok) {
    throw new Error(await extractError(response, `Failed to fetch notify log: ${response.statusText}`));
  }
  const data = await response.json();
  return data.entries || [];
};

/** 前端任务事件上报（后端按开关决定是否入记录；fire-and-forget 用）。 */
export const recordNotifyEvent = async (event: string, msg: string, ok: boolean): Promise<void> => {
  try {
    await apiFetch(apiUrl('/api/notify-log'), {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ event, msg, ok }),
    });
  } catch {
    /* 记录失败不干扰主流程 */
  }
};

export const clearNotifyLog = async (): Promise<void> => {
  const response = await apiFetch(apiUrl('/api/notify-log/clear'), { method: 'POST' });
  if (!response.ok) {
    throw new Error(await extractError(response, `Failed to clear notify log: ${response.statusText}`));
  }
};

// ── 关于页 ──

export interface AboutDocItem {
  title: string;
  desc?: string;
  url: string;
}

export interface AboutInfo {
  version: string;
  /** 0.6.311r：当前构建内嵌的发布说明（构建时由 build.sh 从 moo.json 生成；空=回落源条目） */
  changelog?: string;
  /** 0.6.384：更新日志来源（remote=远程清单 changelog.md，embedded=构建内嵌） */
  changelog_source?: 'remote' | 'embedded';
  /** 0.6.387：远程更新日志里的最新版本段（药丸弹窗只显示这段） */
  changelog_latest?: string;
  /** 0.6.384：远程更新日志里解析出的版本号（内嵌时=运行版本） */
  changelog_version?: string;
  /** 0.6.689：关于页「致谢」Markdown（远程 thanks.md；不可达时为内嵌兜底文本） */
  thanks?: string;
  /** 0.6.689：致谢来源（remote=远程清单 thanks.md，embedded=内嵌兜底） */
  thanks_source?: 'remote' | 'embedded';
  /** 0.6.384：「文档和技能」卡条目（远程 docs.md；不可达时为空） */
  docs?: AboutDocItem[];
  /** 0.6.384：「开发者文档」卡条目（远程 devdocs.md；不可达时为空） */
  devdocs?: AboutDocItem[];
  platform: string;
  arch: string;
  go_version?: string;
  port: string;
  started_at: number;
  uptime_s: number;
  app: {
    name: string;
    display_name: string;
    desc: string;
    author: string;
    author_url: string;
    homepage: string;
  };
}

export const fetchAbout = async (): Promise<AboutInfo> => {
  const response = await apiFetch(apiUrl('/api/about'));
  if (!response.ok) {
    throw new Error(await extractError(response, `Failed to fetch about: ${response.statusText}`));
  }
  return response.json();
};

/** 0.6.531：关于页「内存占用」实时数据（3s 轮询；与 /api/about 分离，不触发清单刷新）。 */
export interface AboutMem {
  rss_bytes: number;
  heap_bytes: number;
  sys_bytes: number;
  goroutines: number;
}

export const fetchAboutMem = async (): Promise<AboutMem> => {
  const response = await apiFetch(apiUrl('/api/about/mem'));
  if (!response.ok) {
    throw new Error(await extractError(response, `Failed to fetch about mem: ${response.statusText}`));
  }
  return response.json();
};

/** 立即写一份设置备份快照。 */
export const runBackupNow = async (): Promise<{ ok: boolean; name: string }> => {
  const response = await apiFetch(apiUrl('/api/backups'), { method: 'POST' });
  if (!response.ok) {
    throw new Error(await extractError(response, `Failed to create backup: ${response.statusText}`));
  }
  return response.json();
};

/** 删除一个备份文件。 */
export const deleteBackup = async (name: string): Promise<void> => {
  const response = await apiFetch(apiUrl(`/api/backups/${encodeURIComponent(name)}`), { method: 'DELETE' });
  if (!response.ok) {
    throw new Error(await extractError(response, `Failed to delete backup: ${response.statusText}`));
  }
};

/** 科学加速（0.6.206）：代理连通性测试（单独校验给定地址，不保存、不影响当前生效配置）。 */
export const testProxy = async (proxyURL: string): Promise<{ ok: boolean; latency_ms?: number; error?: string }> => {
  const response = await apiFetch(apiUrl('/api/settings/proxy-test'), {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ proxy_url: proxyURL }),
  });
  if (!response.ok) {
    throw new Error(await extractError(response, `Failed to test proxy: ${response.statusText}`));
  }
  return response.json();
};

/** 手动清理应用缓存中超过 N 天的文件（不碰已下载 FPK；不依赖自动清理开关）。
 *  force=true 时强制清空全部缓存文件（不设年龄阈值）。 */
export const cleanAppCache = async (days: number, force = false): Promise<{ ok: boolean; removed: number; freed_bytes: number }> => {
  const response = await apiFetch(apiUrl('/api/backups/clean'), {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ days, force }),
  });
  if (!response.ok) {
    throw new Error(await extractError(response, `Failed to clean app cache: ${response.statusText}`));
  }
  return response.json();
};

/**
 * 备份下载地址（0.6.663，用户实报「下载按钮保存不到本地设备」）。
 *
 * 不再用 fetch→blob:：飞牛 App 的 WebView 会静默丢弃 blob: 下载（与 0.6.648
 * 分享海报同一坑，真机实证）。改成真实同源 URL + download=1，后端随即回
 * `application/octet-stream` + `Content-Disposition: attachment`，这样才会
 * 被 App 的系统下载通道接管；桌面浏览器同样直接落盘。
 */
export const backupDownloadPath = (name: string): string =>
  `/api/backups/${encodeURIComponent(name)}/download?download=1`;

export const backupDownloadSrc = (name: string): string => apiUrl(backupDownloadPath(name));

/** 用某个备份覆盖当前配置（随后应用自动重启）。 */
export const restoreBackup = async (name: string): Promise<{ ok: boolean; restarting: boolean }> => {
  const response = await apiFetch(apiUrl(`/api/backups/${encodeURIComponent(name)}/restore`), { method: 'POST' });
  if (!response.ok) {
    throw new Error(await extractError(response, `Failed to restore backup: ${response.statusText}`));
  }
  return response.json();
};

/** 可访问的 FPK 下载目录选项（/volN 卷根 + 卷下顶层共享目录）+ 当前生效目录。 */
export interface DownloadDirOption {
  path: string;
  label: string;
}

export const getDownloadDirOptions = async (): Promise<{ options: DownloadDirOption[]; current: string }> => {
  const response = await apiFetch(apiUrl('/api/settings/download-dirs'));
  if (!response.ok) {
    throw new Error(await extractError(response, `获取下载目录列表失败: ${response.statusText}`));
  }
  return response.json();
};

/** 目录浏览器单级列表：path="/" 列卷根；否则列该目录下可见子目录。 */
export const browseDownloadDirs = async (path: string): Promise<{
  path: string;
  parent: string;
  is_allowed: boolean;
  current: string;
  entries: { name: string; path: string }[];
}> => {
  const response = await apiFetch(apiUrl(`/api/settings/download-dirs/browse?path=${encodeURIComponent(path)}`));
  if (!response.ok) {
    throw new Error(await extractError(response, `读取目录失败: ${response.statusText}`));
  }
  return response.json();
};

/** 0.6.680：安装向导 file 字段的安全只读路径浏览（管理员）。 */
export interface FsBrowseEntry {
  name: string;
  path: string;
  type: 'dir' | 'file';
}

export interface FsBrowseResult {
  path: string;
  parent: string;
  mode: 'dir' | 'file';
  entries: FsBrowseEntry[];
}

export const browseFsPaths = async (
  path: string,
  mode: 'dir' | 'file' = 'dir',
  accept?: string,
): Promise<FsBrowseResult> => {
  const params = new URLSearchParams();
  params.set('path', path);
  params.set('mode', mode);
  if (accept) params.set('accept', accept);
  const response = await apiFetch(apiUrl(`/api/fs/browse?${params.toString()}`));
  if (!response.ok) {
    throw new Error(await extractError(response, `读取目录失败: ${response.statusText}`));
  }
  return response.json();
};

/** 0.6.681：在指定目录下新建文件夹（安装向导路径选择器用）。 */
export const mkdirFsPath = async (parent: string, name: string): Promise<{ path: string }> => {
  const response = await apiFetch(apiUrl('/api/fs/mkdir'), {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ parent, name }),
  });
  if (!response.ok) {
    throw new Error(await extractError(response, `新建文件夹失败: ${response.statusText}`));
  }
  return response.json();
};

export const fetchStatus = async (): Promise<StatusResponse> => {
  const response = await apiFetch(apiUrl('/api/status'));
  if (!response.ok) {
    throw new Error(`Failed to fetch status: ${response.statusText}`);
  }
  return response.json();
};

// 0.6.299：force=true → 后端强制重探（?force=1），用于版本 chip 告警态的手动重试
export const fetchStoreUpdate = async (force = false): Promise<StoreUpdateInfo> => {
  const response = await apiFetch(apiUrl('/api/store-update' + (force ? '?force=1' : '')));
  if (!response.ok) {
    throw new Error(`Failed to fetch store update info: ${response.statusText}`);
  }
  return response.json();
};

export const triggerStoreUpdate = (onEvent: SSECallback): SSEHandle => {
  return streamSSE(apiUrl('/api/store-update'), onEvent);
};

// ---------- 手动更新队列（P1-1） ----------

/**
 * P1-1：自动更新「需人工处理」队列条目。
 * 来源 = 后端 auto_update_skips.json（wizard / blocked / unknown 三类静默期），
 * 只读聚合，真正更新仍走原有手动链路。
 */
export interface ManualUpdateItem {
  app: string;
  version?: string;
  sha?: string;
  /** wizard | blocked | unknown（后端枚举，未知值也要能显示） */
  reason: string;
  reason_label?: string;
  /** RFC3339；到期后条目自行消失，前端只负责本地化展示 */
  until?: string;
  missing?: string;
}

export interface ManualUpdatesResponse {
  count: number;
  items: ManualUpdateItem[];
}

/**
 * 规整后端载荷：字段缺失 / 类型不对的条目直接丢弃，避免渲染期炸掉整页。
 * 纯函数（无 IO），单测覆盖 manual_updates.test.ts。
 */
export const normalizeManualUpdates = (raw: unknown): ManualUpdatesResponse => {
  const src = (raw && typeof raw === 'object' ? (raw as { items?: unknown }).items : null);
  const items: ManualUpdateItem[] = [];
  if (Array.isArray(src)) {
    for (const e of src) {
      if (!e || typeof e !== 'object') continue;
      const r = e as Record<string, unknown>;
      if (typeof r.app !== 'string' || r.app === '') continue;
      const str = (v: unknown) => (typeof v === 'string' ? v : '');
      items.push({
        app: r.app,
        version: str(r.version) || undefined,
        sha: str(r.sha) || undefined,
        reason: str(r.reason) || 'unknown',
        reason_label: str(r.reason_label) || undefined,
        until: str(r.until) || undefined,
        missing: str(r.missing) || undefined,
      });
    }
  }
  return { count: items.length, items };
};

/** 上次自更新的对账结果（P1-2，requireAdmin）。 */
export interface SelfUpdateLast {
  status: 'none' | 'submitted' | 'confirmed' | 'failed' | 'unknown' | string;
  from_version?: string;
  to_version?: string;
  detail?: string;
  submitted_at?: string;
}

/** GET /api/self-update/last；失败由调用方静默处理（403/旧后端）。 */
export const fetchSelfUpdateLast = async (): Promise<SelfUpdateLast> => {
  const r = await apiFetch(apiUrl('/api/self-update/last'));
  if (!r.ok) throw new Error(`Failed to fetch self-update state: ${r.statusText}`);
  return (await r.json()) as SelfUpdateLast;
};

/** 手动更新队列（requireAdmin）。失败由调用方静默处理（403/旧版本无此端点）。 */
export const fetchManualUpdates = async (): Promise<ManualUpdatesResponse> => {
  const response = await apiFetch(apiUrl('/api/updates/manual'));
  if (!response.ok) {
    throw new Error(`Failed to fetch manual updates: ${response.statusText}`);
  }
  return normalizeManualUpdates(await response.json());
};

// ---------- 应用收藏 ----------

export const fetchFavorites = async (): Promise<string[]> => {
  const response = await apiFetch(apiUrl('/api/favorites'));
  if (!response.ok) {
    throw new Error(`Failed to fetch favorites: ${response.statusText}`);
  }
  const data = await response.json();
  return Array.isArray(data.favorites) ? data.favorites : [];
};

export interface FavoriteToggleResult {
  favorited: boolean;
  favorites: string[];
}

/** 切换收藏（幂等：后端按 key 存在与否切换），返回切换后的完整集合。 */
export const toggleFavorite = async (key: string): Promise<FavoriteToggleResult> => {
  const response = await apiFetch(apiUrl('/api/favorites'), {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ key }),
  });
  if (!response.ok) {
    throw new Error(`Failed to toggle favorite: ${response.statusText}`);
  }
  return response.json();
};

export const ignoreUpdate = async (appname: string): Promise<void> => {
  const response = await apiFetch(apiUrl(`/api/apps/${appname}/ignore-update`), { method: 'PUT' });
  if (!response.ok) {
    throw new Error(`Failed to ignore update: ${response.statusText}`);
  }
};

export const unignoreUpdate = async (appname: string): Promise<void> => {
  const response = await apiFetch(apiUrl(`/api/apps/${appname}/ignore-update`), { method: 'DELETE' });
  if (!response.ok) {
    throw new Error(`Failed to unignore update: ${response.statusText}`);
  }
};

/**
 * 0.6.326 应用溯源：禁用某个应用（列表/搜索/推荐视图隐藏；已安装卡仍列出，
 * 详情页可恢复）。key = 卡片 key，可能是 `appname@源名` 形式 → 必须编码。
 */
export const hideApp = async (key: string): Promise<void> => {
  const response = await apiFetch(apiUrl(`/api/apps/${encodeURIComponent(key)}/hide`), { method: 'PUT' });
  if (!response.ok) {
    throw new Error(await extractError(response, `Failed to hide app: ${response.statusText}`));
  }
};

/** 0.6.326 应用溯源：恢复被禁用的应用。 */
export const unhideApp = async (key: string): Promise<void> => {
  const response = await apiFetch(apiUrl(`/api/apps/${encodeURIComponent(key)}/hide`), { method: 'DELETE' });
  if (!response.ok) {
    throw new Error(await extractError(response, `Failed to unhide app: ${response.statusText}`));
  }
};

export interface DiagnosticReport {
  app: string;
  display_name: string;
  version?: string;
  arch: 'x86' | 'ARM';
  app_type?: string;
  failed_step: string;
  error_message: string;
  error_code?: number;
  log_tail: string;
  log_truncated: boolean;
  store_version: string;
  platform: string;
  fnos_version?: string;
  kernel?: string;
  timestamp: string;
}

export interface DiagnosticResponse {
  report: DiagnosticReport;
  issue_url: string;
  /** 0.6.617：失败弹窗「打开应用中心」用（后端解析的面板基址 + /app-center） */
  app_center_url?: string;
}

export async function fetchDiagnostic(app: string, step: string, errorMsg: string): Promise<DiagnosticResponse> {
  const params = new URLSearchParams({ step, error: errorMsg });
  const res = await apiFetch(apiUrl(`/api/apps/${encodeURIComponent(app)}/diagnostic?${params}`));
  if (!res.ok) throw new Error(`获取诊断信息失败: ${res.status}`);
  return res.json();
}

// ── 官方应用中心 OAuth 免登录通道（0.6.253） ─────────────────────────────
// 授权页（面板 /signin + PKCE）在 iframe 内打开；code 换 token 后目录走
// /ogh/ac/h 代理，不再触发面板登录限流。

/**
 * 2026-11-26（加固 A）：官方源授权范围模式。
 * full = 既有 9 项权限（默认，旧版一致）；minimal = 仅应用中心（只读目录/版本）。
 */
export type OfficialScopeMode = 'full' | 'minimal';

/**
 * 2026-11-26（加固 A）：`POST /api/official/callback` 的失败细分。
 * 后端在「面板拒绝 minimal 范围」时返回 400 + `error_code:"scope_rejected"`
 * （其它失败仍是 502 无 error_code）→ 调用方据此自动改回 full 重试。
 */
export class OfficialCallbackError extends Error {
  readonly status: number;
  readonly errorCode?: string;
  readonly scope?: string;

  constructor(message: string, status: number, errorCode?: string, scope?: string) {
    super(message);
    this.name = 'OfficialCallbackError';
    this.status = status;
    this.errorCode = errorCode;
    this.scope = scope;
  }
}

/** 取出错误码（非 OfficialCallbackError / 旧后端缺字段 → undefined）。 */
export const officialErrorCodeOf = (e: unknown): string | undefined =>
  e instanceof OfficialCallbackError ? e.errorCode : undefined;

export interface OfficialStatus {
  authorized: boolean;
  expired?: boolean;
  expires_at?: number;
  scopes?: string[];
  pending?: boolean;
  last_error?: string;
  /** 0.6.254：面板前端是否支持 PKCE 授权页（fnOS 1.2.0800+；旧版只渲染普通登录页） */
  ui_supported?: boolean;
  /** ui_supported 是否已探测完成（false = 检测中） */
  ui_known?: boolean;
  /**
   * 0.6.349：后端解析出的本机面板基址（含用户自定义端口，issue moo#7）。
   * 局域网直连时前端优先用它，不再猜 5666/5667。
   */
  panel_base?: string;
  /** 解析来源：env / explicit / gateway-conf / probe / default */
  panel_base_source?: string;
  /**
   * 2026-11-26（加固 C）：当前身份是否有官方源管理权限。
   * false = 只读（后端已裁掉 panel_base / last_error）；**缺省视为有权限**
   * （兼容尚未裁剪的旧后端，避免旧后端下把授权入口误藏）。
   */
  can_admin?: boolean;
  /**
   * 2026-11-26（加固 B2）：磁盘上的会话文件当前是否为加密形态。
   * 公开字段（非管理员也给）——只表达形态，不含密钥与内容。
   */
  session_encrypted?: boolean;
  /** 会话加密是否可用（false = 本机密钥不可用，开关须禁用） */
  encryption_available?: boolean;
  /**
   * 2026-11-26（盲点修复）：加密开关的「意图」（配置/运行态），与磁盘形态
   * session_encrypted 分开。未连接时开启只改意图，开关据此保持「开」。
   * 缺省（旧后端）回退到 session_encrypted。
   */
  session_encryption_on?: boolean;
  /** 意图为开但文件仍是明文（旧版本重授权覆盖）——需要显式提示 */
  encryption_mismatch?: boolean;
  /**
   * 2026-11-26（加固 A）：配置里的授权范围偏好（非法值后端按 full 返回）。
   * 缺省（旧后端）视为 full。
   */
  scope_mode?: OfficialScopeMode;
  /** 是否可展示「仅应用中心」选项（旧后端缺省 → 不展示额外选项，只用 full） */
  scope_minimal_supported?: boolean;
}

export async function fetchOfficialStatus(): Promise<OfficialStatus> {
  const res = await apiFetch(apiUrl('/api/official/status'));
  if (!res.ok) throw new Error(`获取官方连接状态失败: ${res.status}`);
  return res.json();
}

/**
 * 开始授权。base = 用户浏览器可达的面板地址（如 http://192.0.2.22:5666）；
 * scope = 授权范围（缺省 full → 旧行为完全不变）。
 */
export async function officialAuthorize(base?: string, scope?: OfficialScopeMode): Promise<{ url: string }> {
  const params = new URLSearchParams();
  if (base) params.set('base', base);
  if (scope) params.set('scope', scope);
  const q = params.toString();
  const res = await apiFetch(apiUrl(`/api/official/authorize${q ? `?${q}` : ''}`));
  if (!res.ok) throw new Error(`发起授权失败: ${res.status}`);
  return res.json();
}

/**
 * 提交授权码。失败时抛 `OfficialCallbackError`（带 errorCode）：
 * `scope_rejected` = 面板不支持 minimal → 调用方改回 full 重试；
 * 旧后端 / 其它失败只有 message（errorCode 为 undefined），行为不变。
 */
export async function officialCallback(code: string): Promise<void> {
  const res = await apiFetch(apiUrl('/api/official/callback'), {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ code }),
  });
  if (!res.ok) {
    let msg = `验证码提交失败: ${res.status}`;
    let errorCode: string | undefined;
    let scope: string | undefined;
    try {
      const j = await res.json();
      if (j && j.error) msg = j.error;
      if (j && typeof j.error_code === 'string') errorCode = j.error_code;
      if (j && typeof j.scope === 'string') scope = j.scope;
    } catch { /* keep */ }
    throw new OfficialCallbackError(msg, res.status, errorCode, scope);
  }
}

export async function officialCancel(): Promise<void> {
  await apiFetch(apiUrl('/api/official/cancel'), { method: 'POST' });
}

export async function officialLogout(): Promise<void> {
  await apiFetch(apiUrl('/api/official/logout'), { method: 'POST' });
}

/**
 * 2026-11-26（加固 B2）：切换官方源会话的落盘加密（opt-in，默认关）。
 *
 * 开启时后端会把现有会话立即按新形态重写一次；本机密钥不可用 → 400。
 * 返回的 encrypted = 磁盘上「此刻」是否为密文（无会话时开启也会返回 false，
 * 因为还没有文件可写）。
 */
export async function setOfficialSessionEncryption(enabled: boolean): Promise<{ ok: boolean; encrypted: boolean }> {
  const res = await apiFetch(apiUrl('/api/official/session-encryption'), {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ enabled }),
  });
  if (!res.ok) {
    let msg = `切换会话加密失败: ${res.status}`;
    try { const j = await res.json(); if (j && j.error) msg = j.error; } catch { /* keep */ }
    throw new Error(msg);
  }
  return res.json();
}

/** 无头授权（0.6.255）：无需浏览器，临时面板账号登录取码换 token。
 *  username/password 仅本次请求使用，服务端不落盘/不缓存。 */
export async function officialAuthorizeHeadless(
  username: string,
  password: string,
  scope?: OfficialScopeMode,
): Promise<void> {
  const res = await apiFetch(apiUrl('/api/official/authorize-headless'), {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(scope ? { username, password, scope } : { username, password }),
  });
  if (!res.ok) {
    let msg = `无头授权失败: ${res.status}`;
    try { const j = await res.json(); if (j && j.error) msg = j.error; } catch { /* keep */ }
    throw new Error(msg);
  }
}

export interface OfficialStoreApp {
  appName: string;
  name: string;
  version: string;
  icon?: string;
  source?: string;
  sourceID?: string;
  status?: string;
  tags?: string[];
}

/** 授权后验证：拉官方全量目录（10 分钟缓存）。 */
export async function fetchOfficialApps(): Promise<{ total: number; list: OfficialStoreApp[] }> {
  const res = await apiFetch(apiUrl('/api/official/apps'));
  if (!res.ok) throw new Error(`拉取官方目录失败: ${res.status}`);
  return res.json();
}
