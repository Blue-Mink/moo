import { describe, it, expect } from 'vitest';
import { canCancelOp, canCancelStep } from './appOpState';

describe('取消按钮可见性（0.6.588）', () => {
  it('下载阶段 starting 可取消（用户实报的 0% 卡住就是这一步）', () => {
    expect(canCancelStep('starting')).toBe(true);
  });
  it('downloading/pulling 可取消', () => {
    expect(canCancelStep('downloading')).toBe(true);
    expect(canCancelStep('pulling')).toBe(true);
  });
  it('安装/校验/卸载阶段不可取消', () => {
    for (const s of ['installing', 'verifying', 'uninstalling', 'done', 'canceled', 'error', '']) {
      expect(canCancelStep(s)).toBe(false);
    }
    expect(canCancelStep(undefined)).toBe(false);
  });
});

// 0.6.589（用户实报）：下载阶段 step 是操作种类 install/stage，取消按钮
// 一度永不出现；改由后端 phase="download" 判定。
describe('canCancelOp', () => {
  it('phase=download 时可取消（即使 step 是 install/stage）', () => {
    expect(canCancelOp({ step: 'install', phase: 'download', id: 'op-1' })).toBe(true);
    expect(canCancelOp({ step: 'stage', phase: 'download', cancel: () => {} })).toBe(true);
    expect(canCancelOp({ step: 'update', phase: 'download', id: 'op-2' })).toBe(true);
  });
  it('下载完成进入安装/暂存阶段后不再显示取消', () => {
    expect(canCancelOp({ step: 'install', phase: '', id: 'op-1' })).toBe(false);
    expect(canCancelOp({ step: 'install', phase: undefined, id: 'op-1' })).toBe(false);
  });
  it('0.6.590：SSE 首帧还没带 opID 时也要显示取消（点击时本地兜底）', () => {
    expect(canCancelOp({ step: 'starting' })).toBe(true);
    expect(canCancelOp({ step: 'install', phase: 'download' })).toBe(true);
    expect(canCancelOp({ step: 'install', phase: undefined })).toBe(false);
  });
  it('download-task 通道仍按 step=downloading 可取消', () => {
    expect(canCancelOp({ step: 'downloading', id: 'op-3' })).toBe(true);
    expect(canCancelOp({ step: 'starting', cancel: () => {} })).toBe(true);
  });
  it('空操作不显示', () => {
    expect(canCancelOp(null)).toBe(false);
    expect(canCancelOp(undefined)).toBe(false);
  });
});
