import { createElement } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { describe, expect, it, vi } from 'vitest';

const labels: Record<string, string> = {
  'sidebar.assetWorkspace': '资产中心',
  'sidebar.generationHistory': '生成历史',
  'assets.canvas': '画布',
  'canvas.mediaLibrary': '素材库',
  'canvas.loadingProjects': '正在加载画布…',
  'assets.loadingMedia': '正在加载素材…',
};

vi.mock('@client/shared/i18n', () => ({
  useI18n: () => ({ t: (key: string) => labels[key] ?? key }),
}));

vi.mock('@client/shared/hooks/useAppTheme', () => ({
  useAppTheme: () => ({ backgroundStyle: 'clean' }),
}));

import AssetWorkspace from './AssetWorkspace';
import MaterialLibraryToolbar from '@client/features/assets/components/material/MaterialLibraryToolbar';

describe('AssetWorkspace unified tabs', () => {
  it('renders unified asset tabs with Jimeng-aligned Canvas label and backward-compatible hrefs', () => {
    const html = renderToStaticMarkup(
      createElement(
        AssetWorkspace,
        {
          tab: 'history',
          onTabChange: vi.fn(),
          onEnterCanvas: vi.fn(),
          onOpenHome: vi.fn(),
        },
        createElement('div', { 'data-testid': 'history-feed' }, '生成历史内容'),
      ),
    );

    expect(html).toContain('aria-label="资产中心"');
    expect(html).toContain('href="/history"');
    expect(html).toContain('href="/history?tab=canvas"');
    expect(html).toContain('href="/library"');
    expect(html).toContain('>生成历史<');
    expect(html).toContain('>画布<');
    expect(html).toContain('>素材库<');
    expect(html).toContain('生成历史内容');
    expect(html).not.toContain('短剧工作室');
    expect(html).not.toContain('动效工作室');
    expect(html).not.toContain('营销工作室');
  });

  it('marks the selected media tab as current page', () => {
    const html = renderToStaticMarkup(
      createElement(AssetWorkspace, {
        tab: 'media',
        onTabChange: vi.fn(),
        onEnterCanvas: vi.fn(),
        onOpenHome: vi.fn(),
      }),
    );

    expect(html).toMatch(/href="\/library"[^>]*aria-current="page"/);
    expect(html).not.toMatch(/href="\/history"[^>]*aria-current="page"/);
  });

  it('renders dedicated history media tabs and ghost Filter/Time/Sort triggers without All tab', () => {
    const markup = renderToStaticMarkup(
      createElement(MaterialLibraryToolbar, {
        mediaCategory: 'image',
        onMediaCategoryChange: vi.fn(),
        statusFilter: 'all',
        onStatusFilterChange: vi.fn(),
        aspectFilter: 'all',
        onAspectFilterChange: vi.fn(),
        timeFilter: 'all',
        onTimeFilterChange: vi.fn(),
        searchInput: '',
        onSearchInputChange: vi.fn(),
        sortOrder: 'newest',
        onSortOrderChange: vi.fn(),
        isBatchMode: false,
        onEnterBatchMode: vi.fn(),
        onExitBatchMode: vi.fn(),
        selectedCount: 0,
        totalCount: 0,
        onToggleSelectAll: vi.fn(),
        onBatchDelete: vi.fn(),
        onBatchDownload: vi.fn(),
      }),
    );
    expect(markup).not.toContain('assets.all<');
    expect(markup).toContain('>assets.image<');
    expect(markup).toContain('>assets.video<');
    expect(markup).toContain('>assets.audio<');
    expect(markup).toContain('>assets.document<');
    expect(markup).toContain('>assets.filterLabel<');
    expect(markup).toContain('>canvas.time<');
    expect(markup).toContain('>assets.sort<');
    expect(markup).toContain('glide-select--ghost');
  });
});
