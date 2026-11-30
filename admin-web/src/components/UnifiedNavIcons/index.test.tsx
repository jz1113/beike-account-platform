import { renderToStaticMarkup } from 'react-dom/server';
import { describe, expect, it } from 'vitest';
import { BrandShellMark, SidebarToggleIcon } from './index';

describe('BrandShellMark (admin-web)', () => {
  it('使用与创作端同源的标准正方形 viewBox 与核心几何路径', () => {
    const html = renderToStaticMarkup(<BrandShellMark size={28} />);
    expect(html).toContain('viewBox="24 24 464 464"');
    expect(html).toContain('width="28"');
    expect(html).toContain('height="28"');
    expect(html).toContain('M 380 363.8 L 254 410.5');
    expect(html).toContain('M 363 315 L 373 304.5');
    expect(html).toContain('M 306 154 A 90 90 0 0 0 216 244');
    expect(html).toContain('M 216 334 A 90 90 0 0 0 306 244');
    expect(html).not.toContain('<circle');
  });
});

describe('SidebarToggleIcon (admin-web)', () => {
  it('使用与创作端同源的胶囊框与分割线几何路径', () => {
    const html = renderToStaticMarkup(<SidebarToggleIcon size={18} />);
    expect(html).toContain('viewBox="0 0 24 24"');
    expect(html).toContain('width="18"');
    expect(html).toContain('height="18"');
    expect(html).toContain('x="3" y="4.5" width="18" height="15" rx="4"');
    expect(html).toContain('x1="8.8" y1="7.5" x2="8.8" y2="16.5"');
  });
});
