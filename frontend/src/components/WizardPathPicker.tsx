import { useCallback, useEffect, useRef, useState } from 'react';
import { ArrowUp, FileText, Folder, FolderPlus, Loader2, RotateCcw } from 'lucide-react';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { browseFsPaths, mkdirFsPath, type FsBrowseEntry, type FsBrowseResult } from '@/api/client';

export interface WizardPathPickerProps {
  open: boolean;
  initialPath?: string;
  mode: 'dir' | 'file';
  accept?: string;
  onSelect: (path: string) => void;
  onClose: () => void;
}

/** 根 / 与卷根 /volN 不可作为选择结果（只能进入其子目录）。 */
function selectableDir(path: string): boolean {
  return path !== '/' && !/^\/vol[1-9][0-9]*$/.test(path);
}

export function WizardPathPicker({
  open,
  initialPath,
  mode,
  accept,
  onSelect,
  onClose,
}: WizardPathPickerProps) {
  const [current, setCurrent] = useState('/');
  const [parent, setParent] = useState('');
  const [entries, setEntries] = useState<FsBrowseEntry[]>([]);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState('');
  const [selectedFile, setSelectedFile] = useState('');
  const [mkdirOpen, setMkdirOpen] = useState(false);
  const [mkdirName, setMkdirName] = useState('');
  const [mkdirError, setMkdirError] = useState('');
  const [mkdirBusy, setMkdirBusy] = useState(false);
  // 0.6.684：请求序号守卫——旧 load 迟到（乱序返回/重开换 initialPath）不得覆盖新请求状态。
  const loadSeqRef = useRef(0);

  const cancelMkdir = () => {
    setMkdirOpen(false);
    setMkdirName('');
    setMkdirError('');
  };

  const submitMkdir = async () => {
    if (mkdirBusy) return;
    const name = mkdirName.trim();
    if (!name) {
      setMkdirError('请输入文件夹名称');
      return;
    }
    if (name.includes('/') || name.includes('\\')) {
      setMkdirError('文件夹名称不能包含斜杠');
      return;
    }
    if (name === '.' || name === '..') {
      setMkdirError('文件夹名称不能为 . 或 ..');
      return;
    }
    // 0.6.681：与后端 validateMkdirName 对齐，避免发注定 400 的请求。
    if (name.startsWith('.')) {
      setMkdirError('文件夹名称不能以 . 开头（隐藏目录）');
      return;
    }
    if (Array.from(name).length > 128 || new TextEncoder().encode(name).length > 255) {
      setMkdirError('文件夹名称过长（最多 128 字符）');
      return;
    }
    for (const ch of name) {
      const code = ch.codePointAt(0) ?? 0;
      if (code < 0x20 || (code >= 0x7f && code <= 0x9f)) {
        setMkdirError('文件夹名称不能包含控制字符');
        return;
      }
    }
    setMkdirBusy(true);
    setMkdirError('');
    try {
      const res = await mkdirFsPath(current, name);
      setMkdirOpen(false);
      setMkdirName('');
      await load(res.path);
    } catch (err) {
      setMkdirError(err instanceof Error ? err.message : '新建文件夹失败');
    } finally {
      setMkdirBusy(false);
    }
  };

  const load = useCallback(
    async (target: string) => {
      const seq = ++loadSeqRef.current;
      setLoading(true);
      setError('');
      setSelectedFile('');
      setMkdirOpen(false);
      setMkdirName('');
      setMkdirError('');
      try {
        const res: FsBrowseResult = await browseFsPaths(
          target,
          mode,
          mode === 'file' ? accept : undefined,
        );
        if (seq !== loadSeqRef.current) return;
        setCurrent(res.path || target);
        setParent(res.parent || '');
        setEntries(res.entries || []);
      } catch (err) {
        if (seq !== loadSeqRef.current) return;
        setCurrent(target);
        setParent('');
        setEntries([]);
        setError(err instanceof Error ? err.message : '读取目录失败');
      } finally {
        if (seq === loadSeqRef.current) setLoading(false);
      }
    },
    [mode, accept],
  );

  useEffect(() => {
    if (!open) return;
    let start = initialPath && initialPath.startsWith('/') ? initialPath : '/';
    // 文件模式下回填值本身是文件路径；浏览目录要从它的父目录开始，
    // 否则重开选择器会拿文件路径请求目录列表而直接报错。
    if (mode === 'file' && start !== '/' && !start.endsWith('/')) {
      start = start.slice(0, start.lastIndexOf('/')) || '/';
    }
    void load(start);
  }, [open, initialPath, mode, load]);

  const confirmDisabled =
    loading || (mode === 'dir' ? !selectableDir(current) : !selectedFile);
  const handleConfirm = () => {
    if (mode === 'dir') {
      if (selectableDir(current)) onSelect(current);
    } else if (selectedFile) {
      onSelect(selectedFile);
    }
  };
  const title = mode === 'dir' ? '选择文件夹' : '选择文件';
  const confirmLabel = mode === 'dir' ? '选择此文件夹' : '选择文件';

  return (
    <Dialog
      open={open}
      onOpenChange={(next) => {
        if (!next) onClose();
      }}
    >
      <DialogContent className="max-w-md gap-3 p-4 sm:p-5" data-testid="wizard-path-picker">
        <DialogHeader className="space-y-1 pr-6 text-left">
          <DialogTitle className="text-base">{title}</DialogTitle>
          <DialogDescription className="break-all font-mono text-xs text-muted-foreground">
            当前目录：{current}
          </DialogDescription>
        </DialogHeader>
        <div className="flex items-center gap-2">
          <Button
            type="button"
            variant="outline"
            size="sm"
            disabled={loading || !parent}
            onClick={() => {
              if (parent) void load(parent);
            }}
          >
            <ArrowUp className="h-4 w-4" />
            返回上级
          </Button>
          <Button
            type="button"
            variant="ghost"
            size="sm"
            disabled={loading || current === '/'}
            onClick={() => void load('/')}
          >
            <RotateCcw className="h-4 w-4" />
            根目录
          </Button>
        </div>
        {mode === 'dir' && current !== '/' && (
          <div className="space-y-1" data-testid="wizard-path-new-dir">
            {!mkdirOpen ? (
              <Button
                type="button"
                variant="outline"
                size="sm"
                disabled={loading || mkdirBusy}
                onClick={() => {
                  setMkdirOpen(true);
                  setMkdirName('');
                  setMkdirError('');
                }}
              >
                <FolderPlus className="h-4 w-4" />
                新建文件夹
              </Button>
            ) : (
              <div className="space-y-1">
                <div className="flex items-center gap-2">
                  <Input
                    autoFocus
                    value={mkdirName}
                    onChange={(e) => {
                      setMkdirName(e.target.value);
                      if (mkdirError) setMkdirError('');
                    }}
                    onKeyDown={(e) => {
                      if (e.key === 'Enter') void submitMkdir();
                      if (e.key === 'Escape') cancelMkdir();
                    }}
                    placeholder="文件夹名称"
                    disabled={mkdirBusy || loading}
                    aria-invalid={mkdirError ? true : undefined}
                    className="min-w-0 flex-1"
                    data-testid="wizard-path-mkdir-input"
                  />
                  <Button
                    type="button"
                    size="sm"
                    disabled={mkdirBusy || loading}
                    onClick={() => void submitMkdir()}
                    data-testid="wizard-path-mkdir-submit"
                  >
                    {mkdirBusy || loading ? <Loader2 className="h-4 w-4 animate-spin" /> : '新建'}
                  </Button>
                  <Button
                    type="button"
                    variant="outline"
                    size="sm"
                    disabled={mkdirBusy}
                    onClick={cancelMkdir}
                  >
                    取消
                  </Button>
                </div>
                {mkdirError && (
                  <p className="text-xs text-destructive" role="alert">
                    {mkdirError}
                  </p>
                )}
              </div>
            )}
          </div>
        )}
        <div
          className="max-h-64 min-h-32 overflow-y-auto rounded-md border border-border/50 p-1"
          data-testid="wizard-path-list"
        >
          {loading ? (
            <div className="flex items-center justify-center gap-2 py-8 text-sm text-muted-foreground">
              <Loader2 className="h-4 w-4 animate-spin" />
              加载中…
            </div>
          ) : error ? (
            <div className="space-y-2 px-2 py-6 text-center text-sm text-destructive" role="alert">
              <div className="break-all">{error}</div>
              <Button type="button" variant="outline" size="sm" onClick={() => void load(current)}>
                重试
              </Button>
            </div>
          ) : entries.length === 0 ? (
            <div className="px-2 py-8 text-center text-sm text-muted-foreground">
              {mode === 'file' ? '此目录下没有可选择的文件' : '此目录下没有可选子文件夹'}
            </div>
          ) : (
            <div className="space-y-0.5">
              {entries.map((entry) => {
                const isDir = entry.type === 'dir';
                const selected = !isDir && selectedFile === entry.path;
                return (
                  <button
                    key={entry.path}
                    type="button"
                    data-testid="wizard-path-entry"
                    className={`flex w-full items-center gap-2 rounded-md px-2 py-1.5 text-left text-sm hover:bg-accent/60 ${
                      selected ? 'bg-primary/15 text-primary' : ''
                    }`}
                    onClick={() => {
                      if (isDir) {
                        void load(entry.path);
                        return;
                      }
                      setSelectedFile(entry.path);
                    }}
                  >
                    {isDir ? (
                      <Folder className="h-4 w-4 shrink-0 text-primary" />
                    ) : (
                      <FileText className="h-4 w-4 shrink-0 text-muted-foreground" />
                    )}
                    <span className="truncate">{entry.name}</span>
                  </button>
                );
              })}
            </div>
          )}
        </div>
        {mode === 'file' && selectedFile ? (
          <div className="break-all text-xs text-muted-foreground">已选：{selectedFile}</div>
        ) : null}
        {mode === 'dir' && !selectableDir(current) && !loading && !error ? (
          <div className="text-xs text-muted-foreground">请进入一个子文件夹后再选择</div>
        ) : null}
        <DialogFooter className="gap-2 sm:space-x-0">
          <Button type="button" variant="outline" size="sm" onClick={onClose}>
            取消
          </Button>
          <Button type="button" size="sm" disabled={confirmDisabled} onClick={handleConfirm}>
            {confirmLabel}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
