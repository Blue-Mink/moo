import { describe, expect, it } from 'vitest';
import { dependencyProgressToast } from './dependencyProgressToast';

describe('dependencyProgressToast（0.6.685）', () => {
  it('已停用依赖应用：剥离后缀并提示会自动恢复', () => {
    expect(dependencyProgressToast('已停用依赖应用：dep-a、dep-b，开始升级…')).toEqual({
      kind: 'info',
      text: '已停用依赖应用：dep-a、dep-b，升级完成后将自动恢复',
    });
  });
  it('已恢复依赖应用：成功提示带名字', () => {
    expect(dependencyProgressToast('已恢复依赖应用：dep-a、dep-b')).toEqual({
      kind: 'success',
      text: '已恢复依赖应用：dep-a、dep-b',
    });
  });
  it('恢复失败：错误提示保留名字和 8 秒时长', () => {
    expect(dependencyProgressToast('部分依赖应用恢复失败：dep-b')).toEqual({
      kind: 'error',
      text: '部分依赖应用恢复失败：dep-b，请手动启动',
      duration: 8000,
    });
  });
  it('普通进度消息与空消息不触发 toast', () => {
    expect(dependencyProgressToast('正在下载安装包… 10%')).toBeNull();
    expect(dependencyProgressToast('正在更新 Demo…')).toBeNull();
    expect(dependencyProgressToast('')).toBeNull();
    expect(dependencyProgressToast(undefined)).toBeNull();
    expect(dependencyProgressToast('已停用依赖应用：')).toBeNull();
  });
});
