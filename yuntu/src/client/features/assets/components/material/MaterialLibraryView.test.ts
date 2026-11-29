import { Children, isValidElement, type ReactElement, type ReactNode } from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import MaterialLibraryView from './MaterialLibraryView';
import type { MergedAssetTask } from '../../model/agentAssetFilter';
import MaterialLibraryToolbar from './MaterialLibraryToolbar';
import MaterialAssetCard, { MaterialAssetCard as renderAssetCard } from './MaterialAssetCard';

const hooks = vi.hoisted(() => ({ index: 0, values: [] as unknown[], effects: [] as (() => void)[] }));
vi.mock('react', async (original) => ({
  ...await original<typeof import('react')>(),
  useCallback: (fn: unknown) => fn,
  useMemo: (fn: () => unknown) => fn(),
  useEffect: (fn: () => void) => hooks.effects.push(fn),
  useState: <T>(initial: T | (() => T)) => {
    const index = hooks.index++;
    if (!(index in hooks.values)) hooks.values[index] = typeof initial === 'function' ? (initial as () => T)() : initial;
    return [hooks.values[index], (next: T | ((previous: T) => T)) => {
      hooks.values[index] = typeof next === 'function' ? (next as (previous: T) => T)(hooks.values[index] as T) : next;
    }];
  },
}));
vi.mock('@client/shared/i18n', async (original) => ({ ...await original<typeof import('@client/shared/i18n')>(), useI18n: () => ({ t: (key: string) => key, locale: 'zh-CN' }) }));
vi.mock('@client/shared/ui/AppErrorBoundary', () => ({ openAgentDocument: vi.fn() }));

function nodes(node: ReactNode): ReactElement<Record<string, unknown>>[] {
  return Children.toArray(node).flatMap((child) => isValidElement<Record<string, unknown>>(child) ? [child, ...nodes(child.props.children as ReactNode)] : []);
}
function child<T>(view: ReactNode, type: T): ReactElement<T extends (props: infer P) => unknown ? P : never> {
  const element = nodes(view).find((node) => node.type === type);
  expect(element).toBeDefined();
  return element as ReturnType<typeof child<T>>;
}
function Render<T>(component: () => T) {
  hooks.index = 0;
  hooks.effects = [];
  const view = component();
  hooks.effects.forEach((effect) => effect());
  return view;
}
function props() {
  return {
    mergedTasks: [{ id: 'generated', sessionId: 's', resultUrl: '/generated.png', referenceImageUrl: '/reference.png' }, { id: 'upload', sessionId: 's', isUploaded: true, resultUrl: '/upload.png' }] as MergedAssetTask[],
    sourceType: 'ai' as 'ai' | 'uploaded', setPreviewTask: vi.fn(),
    onBatchDelete: vi.fn().mockResolvedValue(true), onBatchDownload: vi.fn(),
  };
}

beforeEach(() => {
  hooks.index = 0; hooks.values = []; hooks.effects = [];
  vi.stubGlobal('window', { addEventListener: vi.fn(), removeEventListener: vi.fn() });
});
afterEach(() => vi.unstubAllGlobals());

describe('material library interactions', () => {
  it('shows recorded video seconds and leaves unknown durations blank', () => {
    const task = { id: 'video', mediaType: 'video', resultUrl: '/video.mp4' };
    const render = (item: MergedAssetTask) => Render(() => renderAssetCard({
      task: item, isSelected: false, onToggleSelect: vi.fn(), onClick: vi.fn(),
    }));
    const hasBadge = (item: MergedAssetTask, label: string) =>
      nodes(render(item)).some(node => node.type === 'span' && node.props.children === label);
    expect(hasBadge({ ...task, videoDuration: 3 }, '3s')).toBe(true);
    expect(hasBadge({ ...task, duration: '4.5s' }, '4.5s')).toBe(true);
    expect(hasBadge(task, '7s')).toBe(false);
  });

  it('prefers the loaded video duration and does not use it for a different file', () => {
    const task = { id: 'video', mediaType: 'video', resultUrl: '/video.mp4', videoDuration: 7 };
    const render = (item: MergedAssetTask) => Render(() => renderAssetCard({
      task: item, isSelected: false, onToggleSelect: vi.fn(), onClick: vi.fn(),
    }));
    const preview = nodes(render(task)).find(node => typeof node.props.onVideoDuration === 'function');
    expect(preview).toBeDefined();
    (preview!.props.onVideoDuration as (seconds: number) => void)(3.017);
    const hasBadge = (item: MergedAssetTask, label: string) =>
      nodes(render(item)).some(node => node.type === 'span' && node.props.children === label);
    expect(hasBadge(task, '3s')).toBe(true);
    expect(hasBadge({ ...task, resultUrl: '/new.mp4' }, '3s')).toBe(false);
  });

  it('keeps an image record selected when its result URL is replaced', async () => {
    const input = props();
    let view = Render(() => MaterialLibraryView(input));
    child(view, MaterialLibraryToolbar).props.onToggleSelectAll();
    input.mergedTasks = [{ ...input.mergedTasks[0], resultUrl: '/replacement.png' }, input.mergedTasks[1]];
    view = Render(() => MaterialLibraryView(input));
    expect(nodes(view).filter(node => node.type === MaterialAssetCard)).toHaveLength(1);
    expect(nodes(view).filter(node => node.type === 'section')).toHaveLength(1);
    expect(child(view, MaterialLibraryToolbar).props.totalCount).toBe(1);
    expect(child(view, MaterialLibraryToolbar).props.selectedCount).toBe(1);
    expect(child(view, MaterialAssetCard).props.task.resultUrl).toBe('/replacement.png');
    await child(view, MaterialLibraryToolbar).props.onBatchDelete();
    expect(input.onBatchDelete).toHaveBeenCalledWith(['generated']);
  });

  it('excludes failures from cards, counts, selection, downloads and previews', () => {
    const input = props();
    input.mergedTasks.push({ id: 'failed', sessionId: 's', resultUrl: '/failed.png', status: 'FAILURE' });
    let view = Render(() => MaterialLibraryView(input));
    expect(nodes(view).filter(node => node.type === MaterialAssetCard)).toHaveLength(1);
    expect(child(view, MaterialLibraryToolbar).props.totalCount).toBe(1);
    child(view, MaterialAssetCard).props.onClick(input.mergedTasks[0]);
    expect(input.setPreviewTask).toHaveBeenCalledWith(input.mergedTasks[0], [input.mergedTasks[0]]);
    child(view, MaterialLibraryToolbar).props.onToggleSelectAll();
    view = Render(() => MaterialLibraryView(input));
    child(view, MaterialLibraryToolbar).props.onBatchDownload();
    expect(input.onBatchDownload).toHaveBeenCalledWith(['generated']);
  });

  it('does not delete hidden selected media after source changes', async () => {
    const input = props();
    let view = Render(() => MaterialLibraryView(input));
    child(view, MaterialLibraryToolbar).props.onToggleSelectAll();
    expect(child(Render(() => MaterialLibraryView(input)), MaterialLibraryToolbar).props.selectedCount).toBe(1);
    input.sourceType = 'uploaded';
    view = Render(() => MaterialLibraryView(input));
    expect(child(view, MaterialLibraryToolbar).props.selectedCount).toBe(0);
    await child(view, MaterialLibraryToolbar).props.onBatchDelete();
    expect(input.onBatchDelete).toHaveBeenCalledWith([]);
  });

  it('preserves selection after cancelled deletion and clears it after success', async () => {
    const input = props();
    input.onBatchDelete.mockResolvedValueOnce(false);
    let view = Render(() => MaterialLibraryView(input));
    expect(child(view, MaterialLibraryToolbar).props.isBatchMode).toBe(false);
    child(view, MaterialAssetCard).props.onToggleSelect('generated', { stopPropagation: vi.fn() });
    view = Render(() => MaterialLibraryView(input));
    expect(child(view, MaterialLibraryToolbar).props.isBatchMode).toBe(true);
    await child(view, MaterialLibraryToolbar).props.onBatchDelete();
    view = Render(() => MaterialLibraryView(input));
    expect(child(view, MaterialLibraryToolbar).props.selectedCount).toBe(1);
    expect(child(view, MaterialLibraryToolbar).props.isBatchMode).toBe(true);
    await child(view, MaterialLibraryToolbar).props.onBatchDelete();
    view = Render(() => MaterialLibraryView(input));
    expect(child(view, MaterialLibraryToolbar).props.selectedCount).toBe(0);
    expect(child(view, MaterialLibraryToolbar).props.isBatchMode).toBe(false);
  });

  it('renders a flat grid without a view selector', () => {
    const view = Render(() => MaterialLibraryView(props()));
    expect(nodes(view).some(node => node.type === 'select')).toBe(false);
    expect(nodes(view).filter(node => node.type === MaterialAssetCard)).toHaveLength(1);
  });

  it('removes a selected task from actions as soon as it fails', async () => {
    const input = props();
    let view = Render(() => MaterialLibraryView(input));
    child(view, MaterialLibraryToolbar).props.onToggleSelectAll();
    input.mergedTasks[0] = { ...input.mergedTasks[0], status: 'FAILURE' };
    view = Render(() => MaterialLibraryView(input));
    expect(child(view, MaterialLibraryToolbar).props.totalCount).toBe(0);
    expect(child(view, MaterialLibraryToolbar).props.selectedCount).toBe(0);
    expect(nodes(view).some(node => node.type === MaterialAssetCard)).toBe(false);
    await child(view, MaterialLibraryToolbar).props.onBatchDelete();
    expect(input.onBatchDelete).toHaveBeenCalledWith([]);
  });

  it('renders large libraries in progressive batches of 60 while keeping full count and selection', () => {
    const baseTime = 1_700_000_000_000;
    const manyTasks: MergedAssetTask[] = Array.from({ length: 130 }, (_, index) => ({
      id: `task-${index}`,
      sessionId: 's',
      prompt: `batch-${index}`,
      resultUrl: `/img-${index}.png`,
      createdAt: baseTime - index * 1000,
    }));
    const input = { ...props(), mergedTasks: manyTasks };

    let view = Render(() => MaterialLibraryView(input));
    expect(nodes(view).filter(node => node.type === MaterialAssetCard)).toHaveLength(60);
    expect(child(view, MaterialLibraryToolbar).props.totalCount).toBe(130);

    child(view, MaterialLibraryToolbar).props.onToggleSelectAll();
    view = Render(() => MaterialLibraryView(input));
    expect(child(view, MaterialLibraryToolbar).props.selectedCount).toBe(130);

    // 点击加载更多分批展开到 120、再到 130 后隐藏按钮
    const findLoadMoreButton = (tree: ReactNode) =>
      nodes(tree).find(
        node => node.type === 'button' && Array.isArray(node.props.children) && String(node.props.children[0]).includes('加载更多'),
      );
    const loadMore1 = findLoadMoreButton(view);
    expect(loadMore1).toBeDefined();
    (loadMore1!.props.onClick as () => void)();
    view = Render(() => MaterialLibraryView(input));
    expect(nodes(view).filter(node => node.type === MaterialAssetCard)).toHaveLength(120);

    const loadMore2 = findLoadMoreButton(view);
    expect(loadMore2).toBeDefined();
    (loadMore2!.props.onClick as () => void)();
    view = Render(() => MaterialLibraryView(input));
    expect(nodes(view).filter(node => node.type === MaterialAssetCard)).toHaveLength(130);
    expect(findLoadMoreButton(view)).toBeUndefined();

    // 切换过滤词应立即重置回首批 60 项上限
    child(view, MaterialLibraryToolbar).props.onSearchInputChange('batch-');
    view = Render(() => MaterialLibraryView(input));
    expect(nodes(view).filter(node => node.type === MaterialAssetCard)).toHaveLength(60);
  });

  it('refreshes the active date filter when the clock crosses midnight with the same history records', () => {
    const input = props();
    input.mergedTasks = [{ id: 'midnight', resultUrl: '/before-midnight.png', createdAt: new Date(2026, 10, 23, 23, 50).getTime() }];
    const beforeMidnight = new Date(2026, 10, 23, 23, 59);
    const withClock = (now: Date) => Render(() => MaterialLibraryView({ ...input, now }));

    child(withClock(beforeMidnight), MaterialLibraryToolbar).props.onTimeFilterChange?.('today');
    expect(nodes(withClock(beforeMidnight)).filter(node => node.type === MaterialAssetCard)).toHaveLength(1);
    const afterMidnight = new Date(2026, 10, 24, 0, 1);
    const updated = withClock(afterMidnight);
    expect(nodes(updated).filter(node => node.type === MaterialAssetCard)).toHaveLength(0);
    child(updated, MaterialLibraryToolbar).props.onTimeFilterChange?.('yesterday');
    expect(nodes(withClock(afterMidnight)).filter(node => node.type === MaterialAssetCard)).toHaveLength(1);
  });

  it('defaults to dedicated image category, filters by status/aspect, and renders frameless image cards without bottom captions', () => {
    const input = {
      ...props(),
      mergedTasks: [
        { id: 'img-1', sessionId: 's', mediaType: 'image', resultUrl: '/a.png', aspectRatio: '16:9', prompt: '不要渲染在底部', createdAt: 10 },
        { id: 'vid-1', sessionId: 's', mediaType: 'video', resultUrl: '/v.mp4', aspectRatio: '16:9', createdAt: 20 },
      ] as MergedAssetTask[],
    };
    const cardTree = Render(() => renderAssetCard({
      task: input.mergedTasks[0], isSelected: false, onToggleSelect: vi.fn(), onClick: vi.fn(),
    }));
    expect(nodes(cardTree).some(node => node.type === 'p')).toBe(false);

    hooks.index = 0; hooks.values = []; hooks.effects = [];
    const view = Render(() => MaterialLibraryView(input));
    expect(nodes(view).filter(node => node.type === MaterialAssetCard).map(n => (n.props.task as MergedAssetTask).id)).toEqual(['img-1']);
    child(view, MaterialLibraryToolbar).props.onAspectFilterChange?.('1:1');
    const emptyView = Render(() => MaterialLibraryView(input));
    expect(nodes(emptyView).filter(node => node.type === MaterialAssetCard)).toHaveLength(0);
  });
});
