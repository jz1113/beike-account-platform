import { renderToStaticMarkup } from 'react-dom/server';
import { describe, expect, it } from 'vitest';
import { BrandShellMark } from './UnifiedSidebarIcons';

describe('BrandShellMark (creator)', () => {
  it('使用与管理端 1:1 同源的标准正方形 viewBox 与核心几何路径', () => {
    const html = renderToStaticMarkup(<BrandShellMark />);
    expect(html).toContain('viewBox="24 24 464 464"');
    expect(html).toContain('M 380 363.8 L 254 410.5');
    expect(html).toContain('M 363 315 L 373 304.5');
    expect(html).toContain('M 306 154 A 90 90 0 0 0 216 244');
    expect(html).toContain('M 216 334 A 90 90 0 0 0 306 244');
    expect(html).not.toContain('<circle');
  });
});
