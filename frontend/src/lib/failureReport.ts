/**
 * 故障上报：类型推断 + Markdown 报告 + GitHub issue URL 组装（纯函数，便于单测）。
 *
 * 设计参考 conversun/fnos-store 的「诊断报告 + 预填 issue」思路，字段按 Moo 的
 * 实际失败链路重排：先给用户能改的「故障类型 / 故障描述」，再附环境与日志，
 * 避免把一大段 JSON 直接丢进 issue。
 */
import type { DiagnosticReport } from '@/api/client';

export type FaultType = 'install' | 'download' | 'start' | 'platform' | 'source' | 'other';

export interface FaultTypeOption {
  id: FaultType;
  label: string;
}

export const FAULT_TYPES: FaultTypeOption[] = [
  { id: 'install', label: '安装/升级失败' },
  { id: 'download', label: '下载失败' },
  { id: 'start', label: '启动/运行异常' },
  { id: 'platform', label: '应用中心拒绝' },
  { id: 'source', label: '应用源/索引异常' },
  { id: 'other', label: '其他' },
];

export const STEP_LABELS: Record<string, string> = {
  starting: '下载',
  downloading: '下载',
  pulling: '拉取镜像',
  installing: '安装/升级',
  verifying: '验证',
  uninstalling: '卸载',
  stage: '准备安装包',
  request: '提交请求',
};

/** Moo 会翻译成中文提示的平台错误码（与后端 diagnosticKnownCodes 同源）。 */
export const PLATFORM_CODES = [10030, 10050, 10100, 10371, 10500, 10900, 16006, 19000];

/** 预填正文的 URL 长度上限：GitHub 能收更长的 URL，但浏览器/代理会开始截断。 */
export const ISSUE_BODY_LIMIT = 5600;

export function stepLabel(step: string): string {
  return STEP_LABELS[step] || step || '未知';
}

export function detectErrorCode(message: string): number | null {
  const tokens = message.match(/\d{4,5}/g) || [];
  for (const t of tokens) {
    const n = Number(t);
    if (PLATFORM_CODES.includes(n)) return n;
  }
  return null;
}

/** 按失败步骤 + 错误信息推断故障类型；用户可在弹窗里改。 */
export function inferFaultType(step: string, message: string): FaultType {
  if (detectErrorCode(message)) return 'platform';
  switch (step) {
    case 'stage':
    case 'starting':
    case 'downloading':
    case 'pulling':
      return 'download';
    case 'installing':
    case 'verifying':
    case 'uninstalling':
      return 'install';
    case 'request':
      return 'platform';
    default:
      break;
  }
  if (/(应用源|源索引|索引|同步|source)/i.test(message)) return 'source';
  if (/(启动|运行|starting)/i.test(message)) return 'start';
  return 'other';
}

export function faultLabel(type: FaultType): string {
  return FAULT_TYPES.find((f) => f.id === type)?.label || '其他';
}

export function asFaultType(id: string): FaultType {
  return FAULT_TYPES.some((f) => f.id === id) ? (id as FaultType) : 'other';
}

export function issueTitle(report: DiagnosticReport, type: FaultType): string {
  const name = report.display_name || report.app;
  const version = report.version ? ` v${report.version}` : '';
  return `[故障] ${faultLabel(type)}：${name}${version}`;
}

export interface ComposeOptions {
  /** 日志最多保留多少字符（用于 URL 预填，复制报告时不限）。 */
  logLimit?: number;
}

/** 生成给 issue 用的 Markdown；description 为用户填写的故障描述。 */
export function composeReportMarkdown(
  report: DiagnosticReport,
  type: FaultType,
  description: string,
  opts: ComposeOptions = {},
): string {
  const code = report.error_code || detectErrorCode(report.error_message);
  const lines: string[] = [];
  lines.push('### 故障类型', faultLabel(type), '');
  lines.push('### 故障描述', description.trim() || '（未填写）', '');
  lines.push('### 环境');
  lines.push(`- 应用：${report.display_name || report.app}${report.version ? ` v${report.version}` : ''}（\`${report.app}\`）`);
  lines.push(`- 设备架构：${report.arch}`);
  lines.push(`- Moo 版本：${report.store_version || '未知'}`);
  if (report.fnos_version) lines.push(`- fnOS 版本：${report.fnos_version}`);
  if (report.kernel) lines.push(`- 内核：${report.kernel}`);
  lines.push(`- 失败步骤：${stepLabel(report.failed_step)}`);
  if (code) lines.push(`- 错误码：${code}`);
  lines.push(`- 发生时间：${report.timestamp}`);
  lines.push('', '### 错误信息', '```text', report.error_message || '（空）', '```');
  let log = report.log_tail || '（无相关日志）';
  if (opts.logLimit && log.length > opts.logLimit) {
    log = `${log.slice(-opts.logLimit)}\n…（仅保留最后 ${opts.logLimit} 字符）`;
  }
  lines.push('', '### 相关日志', '```text', log, '```');
  return lines.join('\n');
}

/** 组装 GitHub 预填 URL；正文超长时截尾并提示改用「复制报告」。 */
export function buildIssueUrl(base: string, title: string, body: string): string {
  const sep = base.includes('?') ? '&' : '?';
  let text = body;
  if (text.length > ISSUE_BODY_LIMIT) {
    text = `${text.slice(0, ISSUE_BODY_LIMIT)}\n…（正文过长已截断，完整报告请用「复制报告」粘贴）`;
  }
  return `${base}${sep}title=${encodeURIComponent(title)}&body=${encodeURIComponent(text)}`;
}
