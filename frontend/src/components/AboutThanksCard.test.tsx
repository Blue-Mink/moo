/**
 * 0.6.689 关于页「致谢」远端清单 thanks.md：
 * - 有 thanks 时渲染远程 Markdown（链接可点、html 被消毒）；
 * - 无 thanks 时不渲染空卡片（回退 = 不显示，后端正常会回内嵌兜底文本）。
 */
import { describe, expect, it } from 'vitest';
import { renderToStaticMarkup } from 'react-dom/server';
import AboutThanksCard from './AboutThanksCard';

describe('AboutThanksCard', () => {
  it('有 thanks 时渲染远程 Markdown 正文', () => {
    const html = renderToStaticMarkup(
      <AboutThanksCard thanks={'感谢 [@Went0706](https://github.com/Went0706) 的反馈。\n\n开源许可：MIT · © 2026–2027 Blue-Mink'} />,
    );
    expect(html).toContain('Moo is more');
    expect(html).toContain('致谢');
    expect(html).toContain('Went0706');
    expect(html).toContain('href="https://github.com/Went0706"');
    expect(html).toContain('2026–2027 Blue-Mink');
  });

  it('无 thanks / 空白时不渲染卡片（避免空盒）', () => {
    expect(renderToStaticMarkup(<AboutThanksCard />)).toBe('');
    expect(renderToStaticMarkup(<AboutThanksCard thanks={'  \n '} />)).toBe('');
  });

  it('危险 html 被消毒（rehype-sanitize 兜底）', () => {
    const html = renderToStaticMarkup(<AboutThanksCard thanks={'<script>alert(1)</script>\n\n[坏](javascript:alert(1))'} />);
    expect(html).not.toContain('<script');
    expect(html).not.toContain('javascript:');
  });
});
