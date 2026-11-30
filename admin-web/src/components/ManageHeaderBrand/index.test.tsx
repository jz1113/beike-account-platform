import { RouteContext } from '@ant-design/pro-components';
import { renderToStaticMarkup } from 'react-dom/server';
import { describe, expect, it } from 'vitest';
import { ManageHeaderBrand } from './index';

describe('ManageHeaderBrand', () => {
  it('RouteContext 展开态渲染品牌标、标题与收起侧边栏按钮', () => {
    const html = renderToStaticMarkup(
      <RouteContext.Provider value={{ collapsed: false }}>
        <ManageHeaderBrand title="贝壳AGI" />
      </RouteContext.Provider>,
    );
    expect(html).toContain('beike-header-brand');
    expect(html).not.toContain('is-collapsed');
    expect(html).toContain('贝壳AGI');
    expect(html).toContain('aria-label="收起侧边栏"');
    expect(html).toContain('aria-expanded="true"');
    expect(html).toContain('M 380 363.8 L 254 410.5');
  });

  it('RouteContext 收缩态隐藏品牌标题并渲染展开侧边栏按钮（不依赖 GlobalHeader 硬编码 props）', () => {
    const html = renderToStaticMarkup(
      <RouteContext.Provider value={{ collapsed: true }}>
        <ManageHeaderBrand title="贝壳AGI" />
      </RouteContext.Provider>,
    );
    expect(html).toContain('beike-header-brand is-collapsed');
    expect(html).not.toContain('贝壳AGI');
    expect(html).toContain('aria-label="展开侧边栏"');
    expect(html).toContain('aria-expanded="false"');
    expect(html).toContain('M 380 363.8 L 254 410.5');
  });
});
