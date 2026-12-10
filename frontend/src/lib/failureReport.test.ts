import { describe, expect, it } from 'vitest';
import type { DiagnosticReport } from '@/api/client';
import {
  FAULT_TYPES,
  ISSUE_BODY_LIMIT,
  asFaultType,
  buildIssueUrl,
  composeReportMarkdown,
  detectErrorCode,
  faultLabel,
  inferFaultType,
  issueTitle,
  stepLabel,
} from './failureReport';

const report: DiagnosticReport = {
  app: 'moviepilot',
  display_name: 'MoviePilot',
  version: '3.3.1',
  arch: 'x86',
  app_type: 'native',
  failed_step: 'request',
  error_message: '安装提交失败: 应用中心正忙，请稍后重试（10500）',
  error_code: 10500,
  log_tail: 'line-1\nline-2 moviepilot',
  log_truncated: false,
  store_version: '0.6.609',
  platform: 'fnos',
  fnos_version: '1.2.0800',
  kernel: '6.18.18.c1274-trim',
  timestamp: '2026-12-07T12:00:00+08:00',
};

describe('故障类型推断（0.6.610）', () => {
  it('错误码优先判「应用中心拒绝」', () => {
    expect(inferFaultType('request', report.error_message)).toBe('platform');
    expect(inferFaultType('installing', 'app center 返回错误 10900')).toBe('platform');
  });
  it('下载/安装步骤各归各类', () => {
    expect(inferFaultType('downloading', '下载超时')).toBe('download');
    expect(inferFaultType('starting', '下载失败')).toBe('download');
    expect(inferFaultType('installing', '写入失败')).toBe('install');
    expect(inferFaultType('verifying', '版本不符')).toBe('install');
  });
  it('无错误码的 request 视为平台拒绝，未知步骤回落 other', () => {
    expect(inferFaultType('request', '网络错误')).toBe('platform');
    expect(inferFaultType('weird-step', '不知道发生了什么')).toBe('other');
  });
  it('只认已知平台码，不把端口号当错误码', () => {
    expect(detectErrorCode('http://127.0.0.1:38100/app/moo/api')).toBeNull();
    expect(detectErrorCode('错误 10500')).toBe(10500);
    expect(detectErrorCode('（10900）')).toBe(10900);
  });
  it('类型表与标签稳定', () => {
    expect(FAULT_TYPES.map((f) => f.id)).toEqual(['install', 'download', 'start', 'platform', 'source', 'other']);
    expect(faultLabel('install')).toBe('安装/升级失败');
    expect(asFaultType('bogus')).toBe('other');
    expect(stepLabel('stage')).toBe('准备安装包');
  });
});

describe('上报 Markdown 组装（0.6.610）', () => {
  it('包含类型、描述、环境与日志', () => {
    const md = composeReportMarkdown(report, 'platform', '点安装就报错');
    expect(md).toContain('### 故障类型\n应用中心拒绝');
    expect(md).toContain('点安装就报错');
    expect(md).toContain('MoviePilot v3.3.1');
    expect(md).toContain('fnOS 版本：1.2.0800');
    expect(md).toContain('错误码：10500');
    expect(md).toContain('line-2 moviepilot');
  });
  it('描述为空给占位，不把 undefined 写进正文', () => {
    const md = composeReportMarkdown(report, 'other', '   ');
    expect(md).toContain('（未填写）');
  });
  it('URL 版本按 logLimit 截尾并注明', () => {
    const long = { ...report, log_tail: 'x'.repeat(5000) };
    const md = composeReportMarkdown(long, 'platform', '', { logLimit: 100 });
    expect(md).toContain('仅保留最后 100 字符');
    expect(md.length).toBeLessThan(5000);
  });
  it('标题带类型与应用版本', () => {
    expect(issueTitle(report, 'install')).toBe('[故障] 安装/升级失败：MoviePilot v3.3.1');
  });
});

describe('issue URL 预填（0.6.610）', () => {
  it('默认落到 moo 仓并编码标题/正文', () => {
    const url = buildIssueUrl('https://github.com/Blue-Mink/moo/issues/new', '[故障] 安装/升级失败：A', '### 故障类型\n安装/升级失败');
    expect(url.startsWith('https://github.com/Blue-Mink/moo/issues/new?title=')).toBe(true);
    expect(url).toContain(encodeURIComponent('[故障] 安装/升级失败：A'));
    expect(url).toContain(encodeURIComponent('### 故障类型'));
    expect(url).not.toContain('FnDepot');
  });
  it('正文超限截断并提示复制报告', () => {
    const url = buildIssueUrl('https://github.com/Blue-Mink/moo/issues/new', 't', 'y'.repeat(ISSUE_BODY_LIMIT + 50));
    expect(url).toContain(encodeURIComponent('完整报告请用「复制报告」粘贴'));
  });
});
