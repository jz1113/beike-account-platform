import { useState, useMemo, useEffect, useCallback } from 'react';
import { useI18n } from '@client/shared/i18n';
import MaterialAssetCard from './MaterialAssetCard';
import MaterialLibraryToolbar, {
  type DedicatedMediaCategory,
  type HistoryStatusFilter,
  type HistoryTimeFilter,
} from './MaterialLibraryToolbar';
import { groupTasksByTimeline, filterMaterialTasks } from '../../model/materialTimeline';
import { getAssetMediaKind, type MergedAssetTask } from '../../model/agentAssetFilter';
import { openAgentDocument } from '@client/shared/ui/AppErrorBoundary';

/** Selection can only act on items visible in the current filter and project. */
export function useMaterialSelection(items: { id: string }[], scope: string) {
  const [selection, setSelection] = useState<{ scope: string; ids: string[] }>({ scope, ids: [] });
  const available = useMemo(() => new Set(items.map((item) => item.id)), [items]);
  const ids = useMemo(() => selection.scope === scope ? selection.ids.filter((id) => available.has(id)) : [], [selection, scope, available]);

  useEffect(() => {
    setSelection((previous) => {
      const next = previous.scope === scope ? previous.ids.filter((id) => available.has(id)) : [];
      return previous.scope === scope && next.length === previous.ids.length ? previous : { scope, ids: next };
    });
  }, [scope, available]);

  const clear = useCallback(() => setSelection({ scope, ids: [] }), [scope]);
  const toggle = useCallback((id: string, event?: { stopPropagation: () => void }) => {
    event?.stopPropagation();
    if (!available.has(id)) return;
    setSelection((previous) => {
      const current = previous.scope === scope ? previous.ids.filter((key) => available.has(key)) : [];
      return { scope, ids: current.includes(id) ? current.filter((key) => key !== id) : [...current, id] };
    });
  }, [scope, available]);
  const toggleAll = useCallback(() => {
    setSelection((previous) => ({ scope, ids: previous.scope === scope && available.size > 0 && [...available].every((id) => previous.ids.includes(id)) ? [] : [...available] }));
  }, [scope, available]);

  return { ids, clear, toggle, toggleAll };
}

interface Props {
  mergedTasks: MergedAssetTask[];
  now?: Date;
  sourceType?: 'ai' | 'uploaded';
  setPreviewTask: (task: MergedAssetTask, queue?: MergedAssetTask[]) => void;
  onBatchDelete: (ids: string[]) => Promise<boolean>;
  onBatchDownload: (ids: string[]) => void;
  onUnavailableImage?: (id: string, resultUrl: string, localRecordId?: string) => void;
  isDownloadingZip?: boolean;
  isDeleting?: boolean;
}

const INITIAL_VISIBLE_TASKS = 60;
const VISIBLE_TASKS_STEP = 60;

export default function MaterialLibraryView({
  mergedTasks,
  now,
  sourceType = 'ai',
  setPreviewTask,
  onBatchDelete,
  onBatchDownload,
  onUnavailableImage,
  isDownloadingZip = false,
  isDeleting = false,
}: Props) {
  const { t, locale } = useI18n();
  const [mediaCategory, setMediaCategory] = useState<DedicatedMediaCategory>('image');
  const [statusFilter, setStatusFilter] = useState<HistoryStatusFilter>('all');
  const [aspectFilter, setAspectFilter] = useState<string>('all');
  const [timeFilter, setTimeFilter] = useState<HistoryTimeFilter>('all');

  // 按日期正/倒序排列与搜索
  const [sortOrder, setSortOrder] = useState<'newest' | 'oldest'>('newest');
  const [searchInput, setSearchInput] = useState('');

  const [batchModeRequested, setBatchModeRequested] = useState(false);
  const effectiveAspectFilter = mediaCategory === 'image' || mediaCategory === 'video' ? aspectFilter : 'all';
  const filterScope = `${sourceType}:${mediaCategory}:${statusFilter}:${effectiveAspectFilter}:${timeFilter}:${sortOrder}:${searchInput}`;
  const [pagination, setPagination] = useState(() => ({ scope: filterScope, limit: INITIAL_VISIBLE_TASKS }));
  const visibleLimit = pagination.scope === filterScope ? pagination.limit : INITIAL_VISIBLE_TASKS;
  const handleLoadMore = useCallback(() => {
    setPagination((previous) => ({
      scope: filterScope,
      limit: (previous.scope === filterScope ? previous.limit : INITIAL_VISIBLE_TASKS) + VISIBLE_TASKS_STEP,
    }));
  }, [filterScope]);
  const [loadMoreEl, setLoadMoreEl] = useState<HTMLDivElement | null>(null);
  const flatTasks = useMemo(() =>
    filterMaterialTasks(mergedTasks, {
      sourceType,
      mediaCategory,
      searchInput,
      sortOrder,
      statusFilter,
      aspectFilter: effectiveAspectFilter,
      timeFilter,
    }, locale, now),
  [mergedTasks, sourceType, mediaCategory, statusFilter, effectiveAspectFilter, timeFilter, searchInput, sortOrder, locale, now]);

  const renderedTasks = useMemo(
    () => (flatTasks.length > visibleLimit ? flatTasks.slice(0, visibleLimit) : flatTasks),
    [flatTasks, visibleLimit],
  );
  const hasMoreTasks = flatTasks.length > renderedTasks.length;

  useEffect(() => {
    if (!hasMoreTasks || !loadMoreEl || typeof IntersectionObserver === 'undefined') return;
    const observer = new IntersectionObserver(
      (entries) => {
        if (entries.some((entry) => entry.isIntersecting)) {
          handleLoadMore();
        }
      },
      { rootMargin: '320px 0px' },
    );
    observer.observe(loadMoreEl);
    return () => observer.disconnect();
  }, [hasMoreTasks, loadMoreEl, handleLoadMore]);

  // 按日期时间分组（仅针对当前已渐进展开的切片构建分组，大幅降低大素材库首屏 DOM 体积）
  const timelineGroups = useMemo(
    () => groupTasksByTimeline(renderedTasks, sortOrder, locale, now),
    [renderedTasks, sortOrder, locale, now]
  );

  const tasksSelection = useMaterialSelection(flatTasks, JSON.stringify([sourceType, mediaCategory, statusFilter, effectiveAspectFilter, timeFilter, searchInput]));
  const selectedTaskIds = tasksSelection.ids;
  const isBatchMode = batchModeRequested || selectedTaskIds.length > 0;
  const toggleSelectTask = tasksSelection.toggle;
  const clearTasks = tasksSelection.clear;

  const handleExitBatchMode = useCallback(() => {
    setBatchModeRequested(false);
    clearTasks();
  }, [clearTasks]);

  useEffect(() => {
    if (!isBatchMode) return;
    const handleKeyDown = (event: KeyboardEvent) => {
      if (event.key === 'Escape' && !event.defaultPrevented) handleExitBatchMode();
    };
    window.addEventListener('keydown', handleKeyDown);
    return () => window.removeEventListener('keydown', handleKeyDown);
  }, [isBatchMode, handleExitBatchMode]);

  const handleCardClick = useCallback((task: MergedAssetTask) => {
    if (getAssetMediaKind(task) === 'document') {
      const title = (task.title || task.prompt || 'AI交付方案').replace(/[\\/:*?"<>|]/g, '').slice(0, 24);
      openAgentDocument({
        filename: `${title}.md`,
        content: task.prompt || '方案内容',
        createdAt: typeof task.createdAt === 'number' ? task.createdAt : Date.now(),
      });
      return;
    }
    const valid = flatTasks.filter((t) => t.resultUrl && t.status !== 'FAILURE');
    setPreviewTask(task, valid.length > 0 ? valid : [task]);
  }, [flatTasks, setPreviewTask]);

  const groupGridClass =
    mediaCategory === 'video'
      ? 'grid grid-cols-1 sm:grid-cols-2 md:grid-cols-3 lg:grid-cols-5 gap-2.5'
      : mediaCategory === 'image'
      ? 'grid grid-cols-2 sm:grid-cols-[repeat(auto-fill,minmax(156px,176px))] gap-2'
      : 'grid grid-cols-2 sm:grid-cols-3 md:grid-cols-4 lg:grid-cols-5 gap-3';

  return (
    <div className="flex flex-col min-h-0 flex-1">
      <MaterialLibraryToolbar
        mediaCategory={mediaCategory}
        onMediaCategoryChange={setMediaCategory}
        statusFilter={statusFilter}
        onStatusFilterChange={setStatusFilter}
        aspectFilter={effectiveAspectFilter}
        onAspectFilterChange={setAspectFilter}
        timeFilter={timeFilter}
        onTimeFilterChange={setTimeFilter}
        searchInput={searchInput}
        onSearchInputChange={setSearchInput}
        sortOrder={sortOrder}
        onSortOrderChange={setSortOrder}
        isBatchMode={isBatchMode}
        onEnterBatchMode={() => setBatchModeRequested(true)}
        onExitBatchMode={handleExitBatchMode}
        selectedCount={selectedTaskIds.length}
        totalCount={flatTasks.length}
        onToggleSelectAll={tasksSelection.toggleAll}
        onBatchDelete={async () => { if (await onBatchDelete(selectedTaskIds)) handleExitBatchMode(); }}
        onBatchDownload={() => onBatchDownload(selectedTaskIds)}
        isDownloading={isDownloadingZip}
        isDeleting={isDeleting}
      />

      {/* 主视图内容区域 */}
      {timelineGroups.length === 0 ? (
        <div className="flex h-64 flex-col items-center justify-center gap-2 text-slate-400">
          <p className="text-xs font-medium">{t('assets.noMatchingMaterials')}</p>
        </div>
      ) : (
        <div className="space-y-8 pt-2 sm:pl-4">
          {timelineGroups.map((group) => (
            <section key={group.key} className="space-y-4 [content-visibility:auto] [contain-intrinsic-size:auto_360px]">
              {group.label && <h2 className="text-[22px] sm:text-[24px] font-normal leading-8 tracking-tight text-slate-900 dark:text-white select-none">
                {group.label}
              </h2>}

              <div className={groupGridClass}>
                {group.tasks.map((task) => (
                  <MaterialAssetCard
                    key={task.id}
                    task={task}
                    isSelected={selectedTaskIds.includes(task.id)}
                    isBatchMode={isBatchMode}
                    onToggleSelect={toggleSelectTask}
                    onClick={handleCardClick}
                    onUnavailableImage={onUnavailableImage}
                  />
                ))}
              </div>
            </section>
          ))}
          {hasMoreTasks && (
            <div ref={setLoadMoreEl} className="flex justify-center pt-2">
              <button
                type="button"
                onClick={handleLoadMore}
                className="rounded-xl border border-slate-200/80 bg-white px-4 py-2 text-xs font-medium text-slate-600 hover:bg-slate-50 dark:border-white/10 dark:bg-[#1e1f24] dark:text-slate-300 dark:hover:bg-white/10 cursor-pointer"
              >
                加载更多 ({renderedTasks.length} / {flatTasks.length})
              </button>
            </div>
          )}
        </div>
      )}

    </div>
  );
}
