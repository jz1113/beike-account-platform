import { beforeEach, describe, expect, it, vi } from 'vitest';
import { useAssetActions } from './useAssetActions';
import { useAssetHistoryQuery } from './useAssetHistoryQuery';
import { agentHistoryTasks } from '../model/agentAssetFilter';
import { useMaterialSelection } from '../components/material/MaterialLibraryView';
import { syncSignedInWorkspace } from '@client/shared/api/workspaceClient';
import { getNextAssetPage } from '@client/shared/utils/assetTaskData';
import { permanentDeleteGeneration } from '@client/shared/api/permanentDeleteGeneration';
import { confirmAction } from '@client/shared/utils/confirmAction';
import { exportZipDownload } from '@client/shared/api/exportZipDownload';

const hooks = vi.hoisted(() => ({
  index: 0,
  state: [] as unknown[],
  effects: [] as (() => void)[],
  hidden: false,
  historyQuery: vi.fn(),
  query: { fetchNextPage: vi.fn(), hasNextPage: true, isFetching: false, isError: false, refetch: vi.fn(), data: undefined },
}));

vi.mock('react', async (original) => ({
  ...await original<typeof import('react')>(),
  useMemo: (fn: () => unknown) => fn(),
  useSyncExternalStore: (_subscribe: unknown, read: () => unknown) => read(),
  useCallback: (fn: unknown) => fn,
  useRef: (current: unknown) => ({ current }),
  useEffect: (fn: () => void) => hooks.effects.push(fn),
  useState: <T>(initial: T) => {
    const index = hooks.index++;
    if (!(index in hooks.state)) hooks.state[index] = initial;
    return [hooks.state[index], (next: T | ((previous: T) => T)) => {
      hooks.state[index] = typeof next === 'function' ? (next as (previous: T) => T)(hooks.state[index] as T) : next;
    }];
  },
}));
vi.mock('@tanstack/react-query', () => ({ useInfiniteQuery: (options: unknown) => { hooks.historyQuery(options); return hooks.query; }, useQueryClient: () => ({}) }));
vi.mock('@client/shared/api/generation/generationApi', () => ({ fetchAssetTasks: vi.fn() }));
vi.mock('@client/shared/hooks/useSafeTimeout', () => ({ useDocumentHidden: () => hooks.hidden }));
vi.mock('@client/shared/api/permanentDeleteGeneration', () => ({ permanentDeleteGeneration: vi.fn() }));
vi.mock('@client/shared/utils/confirmAction', () => ({ confirmAction: vi.fn() }));
vi.mock('@client/shared/api/exportZipDownload', () => ({ exportZipDownload: vi.fn() }));

function Harness(overrides: Partial<Parameters<typeof useAssetActions>[0]> = {}) {
  hooks.index = 0;
  const params = {
    mergedTasks: [{ id: 'db-1', dbId: 'db-1', sessionId: 'session-1', resultUrl: '/image.png' }],
    canvasProjects: [{ id: 'c', title: '画布', createdAt: 1, updatedAt: 1, nodes: [{ id: 'n', type: 'image', imageUrl: '/image.png' }] }],
    showToast: vi.fn(), refetchAssetTasks: vi.fn().mockResolvedValue(undefined),
    ...overrides,
  };
  return { params, actions: useAssetActions(params) };
}

beforeEach(() => {
  vi.clearAllMocks();
  hooks.index = 0;
  hooks.state = [];
  hooks.effects = [];
  hooks.hidden = false;
  Object.assign(hooks.query, { hasNextPage: true, isFetching: false, isError: false });
  vi.mocked(confirmAction).mockResolvedValue(true);
  vi.mocked(permanentDeleteGeneration).mockResolvedValue({ ok: true, ids: ['db-1'], urls: [] });
  vi.mocked(exportZipDownload).mockResolvedValue({ partial: false, succeeded: 1, failed: 0, savedVia: 'browser', total: 1 });
});

describe('media deletion', () => {
  it('opens one confirmation and waits for approval before deleting the selected items once', async () => {
    let answer!: (confirmed: boolean) => void;
    vi.mocked(confirmAction).mockImplementationOnce(() => new Promise(resolve => { answer = resolve; }));
    const { actions } = Harness();
    const deletion = actions.handleBatchDeleteTasks(['db-1']);
    expect(await actions.handleBatchDeleteTasks(['db-1'])).toBe(false);
    expect(confirmAction).toHaveBeenCalledExactlyOnceWith({
      appearance: 'neutral', deletion: true, description: '删除后无法恢复。',
    });
    expect(permanentDeleteGeneration).not.toHaveBeenCalled();
    answer(true);
    await expect(deletion).resolves.toBe(true);
    expect(permanentDeleteGeneration).toHaveBeenCalledOnce();
  });

  it('drops a pending deletion when confirmation returns to a different workspace', async () => {
    syncSignedInWorkspace('first');
    try {
      vi.mocked(confirmAction).mockImplementationOnce(async () => {
        syncSignedInWorkspace('second');
        return true;
      });
      await expect(Harness().actions.handleBatchDeleteTasks(['db-1'])).resolves.toBe(false);
      expect(permanentDeleteGeneration).not.toHaveBeenCalled();
    } finally {
      syncSignedInWorkspace();
    }
  });

  it('acknowledges a completed delete even when the following history refresh fails', async () => {
    const { actions, params } = Harness();
    vi.mocked(params.refetchAssetTasks).mockRejectedValue(new Error('刷新失败'));
    expect(await actions.handleBatchDeleteTasks(['db-1'])).toBe(true);
    expect(params.refetchAssetTasks).toHaveBeenCalledOnce();
    expect(params.showToast).not.toHaveBeenCalledWith(expect.stringContaining('删除未全部完成'));
  });

  it('returns false to keep the selection after cancellation or failed deletion', async () => {
    const { actions } = Harness();
    vi.mocked(confirmAction).mockResolvedValueOnce(false);
    expect(await actions.handleBatchDeleteTasks(['db-1'])).toBe(false);
    vi.mocked(permanentDeleteGeneration).mockResolvedValueOnce({ ok: false, ids: [], urls: [], error: '失败' });
    expect(await actions.handleBatchDeleteTasks(['db-1'])).toBe(false);
  });

  it('deletes only visible history records and protects media referenced by a canvas', async () => {
    const archived = { id: 'db-1', dbId: 'db-1', resultUrl: '/image.png' };
    const canvasArchive = { id: 'canvas-record', dbId: 'canvas-record', canvasProjectId: 'c' };
    const canvasNode = { id: 'canvas-c-cover', canvasProjectId: 'c', nodeId: 'cover' };
    const mergedTasks = agentHistoryTasks([archived, canvasArchive, canvasNode], []);
    const { actions, params } = Harness({ mergedTasks });
    expect(await actions.handleBatchDeleteTasks([canvasArchive.id, canvasNode.id])).toBe(false);
    expect(permanentDeleteGeneration).not.toHaveBeenCalled();

    expect(await actions.handleBatchDeleteTasks([archived.id, canvasArchive.id, canvasNode.id])).toBe(true);
    expect(permanentDeleteGeneration).toHaveBeenCalledExactlyOnceWith([archived], { protectUrls: ['/image.png'] });
    expect(params.refetchAssetTasks).toHaveBeenCalledOnce();
  });
});

function RunHistoryEffect(enabled = true) {
  hooks.index = 0;
  hooks.effects = [];
  useAssetHistoryQuery(enabled);
  hooks.effects[0]();
}

describe('asset history pagination', () => {
  it('changes the actual pagination key on logout and on entry to another workspace', () => {
    try {
      for (const workspace of ['A', undefined, 'B']) {
        syncSignedInWorkspace(workspace);
        RunHistoryEffect();
        expect(hooks.historyQuery).toHaveBeenLastCalledWith(expect.objectContaining({ queryKey: ['assets', 'tasks', 'history', workspace] }));
      }
    } finally {
      syncSignedInWorkspace();
    }
  });

  it('requests the next history page without cancelling a refresh already in progress', () => {
    RunHistoryEffect();
    expect(hooks.query.fetchNextPage).toHaveBeenCalledExactlyOnceWith({ cancelRefetch: false });
  });

  it('continues after each page and stops after the last page', () => {
    RunHistoryEffect();
    hooks.query.isFetching = true;
    RunHistoryEffect();
    expect(hooks.query.fetchNextPage).toHaveBeenCalledTimes(1);
    hooks.query.isFetching = false;
    RunHistoryEffect();
    expect(hooks.query.fetchNextPage).toHaveBeenCalledTimes(2);
    hooks.query.hasNextPage = false;
    RunHistoryEffect();
    expect(hooks.query.fetchNextPage).toHaveBeenCalledTimes(2);
  });

  it.each(['inactive', 'hidden', 'error', 'fetching', 'complete'])('pauses loading when %s', (reason) => {
    if (reason === 'hidden') hooks.hidden = true;
    if (reason === 'error') hooks.query.isError = true;
    if (reason === 'fetching') hooks.query.isFetching = true;
    if (reason === 'complete') hooks.query.hasNextPage = false;
    RunHistoryEffect(reason !== 'inactive');
    expect(hooks.query.fetchNextPage).not.toHaveBeenCalled();
  });

  it('resumes pagination once a failed query is refreshed successfully', () => {
    hooks.query.isError = true;
    RunHistoryEffect();
    hooks.query.isError = false;
    RunHistoryEffect();
    expect(hooks.query.fetchNextPage).toHaveBeenCalledOnce();
  });

  it('uses server totals to reach history beyond 40 records and stops on an empty response', () => {
    expect(getNextAssetPage({ tasks: Array(40), total: 81 }, 1)).toBe(2);
    expect(getNextAssetPage({ tasks: Array(40), total: 81 }, 2)).toBe(3);
    expect(getNextAssetPage({ tasks: [{}], total: 81 }, 3)).toBeUndefined();
    expect(getNextAssetPage({ tasks: [], total: 81 }, 2)).toBeUndefined();
  });
});

function RenderSelection(ids = ['a', 'b'], scope = 'flat:ai', flush = true) {
  hooks.index = 0;
  hooks.effects = [];
  const selection = useMaterialSelection(ids.map((id) => ({ id })), scope);
  if (flush) hooks.effects.forEach((effect) => effect());
  return selection;
}

describe('material selection', () => {
  it('only selects visible IDs and stops a card click from opening the preview', () => {
    const selection = RenderSelection();
    const event = { stopPropagation: vi.fn() };
    selection.toggle('a', event);
    selection.toggle('hidden');
    expect(event.stopPropagation).toHaveBeenCalledOnce();
    expect(RenderSelection().ids).toEqual(['a']);
  });

  it('excludes hidden IDs immediately, before effects run', () => {
    RenderSelection().toggle('a');
    expect(RenderSelection(['b'], 'flat:ai', false).ids).toEqual([]);
  });

  it('prunes removed items so they are not selected if they later reappear', () => {
    RenderSelection().toggleAll();
    expect(RenderSelection(['b']).ids).toEqual(['b']);
    expect(RenderSelection().ids).toEqual(['b']);
  });

  it.each(['flat:uploaded', 'flat:ai:video', 'flat:ai:search', 'project:ai', 'project:s2'])('clears selection when filter or project scope changes to %s', (scope) => {
    RenderSelection().toggle('a');
    expect(RenderSelection(['a', 'b'], scope).ids).toEqual([]);
    expect(RenderSelection().ids).toEqual([]);
  });

  it('selects all by membership even when a previous selection has the same count', () => {
    RenderSelection(['a']).toggleAll();
    const changed = RenderSelection(['b'], 'flat:ai', false);
    changed.toggleAll();
    expect(RenderSelection(['b']).ids).toEqual(['b']);
    RenderSelection(['b']).toggleAll();
    expect(RenderSelection(['b']).ids).toEqual([]);
  });

  it('clears selection on successful completion while supporting a failed operation retry', () => {
    RenderSelection().toggleAll();
    expect(RenderSelection().ids).toEqual(['a', 'b']);
    RenderSelection().clear();
    expect(RenderSelection().ids).toEqual([]);
  });
});
