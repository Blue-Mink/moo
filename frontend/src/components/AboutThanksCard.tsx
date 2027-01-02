import React from 'react';
import ReactMarkdown from 'react-markdown';
import remarkGfm from 'remark-gfm';
import rehypeRaw from 'rehype-raw';
import rehypeSanitize from 'rehype-sanitize';

/**
 * 关于页「致谢」卡片（0.6.689 用户确认改读远程清单 thanks.md）：
 * - 文本来自 /api/about 的 thanks 字段（远程 thanks.md；不可达时后端回内嵌兜底）；
 * - 空值时不渲染卡片，避免出现空盒；
 * - 渲染与 AppDetailDialog 的 README 同款消毒配置（remarkGfm + rehypeRaw + rehypeSanitize）。
 */
const AboutThanksCard: React.FC<{ thanks?: string }> = ({ thanks }) => {
  const md = (thanks || '').trim();
  if (!md) return null;
  return (
    <div className="bg-card/95 sm:bg-card/55 sm:backdrop-blur-xl rounded-[18px] border border-white/10 shadow-appstore px-4 py-4 space-y-3">
      <div className="text-base font-semibold text-center">Moo is more</div>
      <div className="space-y-2 text-xs leading-relaxed text-muted-foreground">
        <p className="py-0.5 text-center text-[13px] font-medium tracking-wide text-foreground/80">致谢</p>
        <div className="space-y-2 [&_a]:text-primary [&_a]:hover:underline [&_p]:m-0 [&_p:last-child]:pt-1 [&_p:last-child]:text-center [&_p:last-child]:text-[11px] [&_p:last-child]:text-muted-foreground/70">
          <ReactMarkdown
            remarkPlugins={[remarkGfm]}
            rehypePlugins={[rehypeRaw, rehypeSanitize]}
            components={{
              // 致谢外链一律新窗口打开（与旧版静态致谢一致）
              a: ({ node, ...props }: any) => <a {...props} target="_blank" rel="noreferrer" />,
            }}
          >
            {md}
          </ReactMarkdown>
        </div>
      </div>
    </div>
  );
};

export default AboutThanksCard;
