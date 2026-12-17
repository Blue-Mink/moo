/**
 * 0.6.685：依赖阶段进度消息 → 顶部 toast（借鉴 FnDepot 0.9.1 的依赖反馈）。
 * 只做纯映射，不改升级流程；后端 in upgrade_deps.go 负责把依赖方名字写进进度消息。
 */
export type DependencyProgressToast = {
  kind: 'info' | 'success' | 'error';
  text: string;
  duration?: number;
};

const STOPPED = '已停用依赖应用：';
const RESTORED = '已恢复依赖应用：';
const RESTORE_FAILED = '部分依赖应用恢复失败：';

export function dependencyProgressToast(message?: string | null): DependencyProgressToast | null {
  const msg = (message || '').trim();
  if (!msg) return null;

  if (msg.startsWith(STOPPED)) {
    const names = msg
      .slice(STOPPED.length)
      .replace(/，开始升级…?$/, '')
      .trim();
    if (!names) return null;
    return { kind: 'info', text: `已停用依赖应用：${names}，升级完成后将自动恢复` };
  }

  if (msg.startsWith(RESTORED)) {
    const names = msg.slice(RESTORED.length).trim();
    if (!names) return null;
    return { kind: 'success', text: `已恢复依赖应用：${names}` };
  }

  if (msg.startsWith(RESTORE_FAILED)) {
    const names = msg.slice(RESTORE_FAILED.length).trim();
    if (!names) return null;
    return { kind: 'error', text: `部分依赖应用恢复失败：${names}，请手动启动`, duration: 8000 };
  }

  return null;
}
