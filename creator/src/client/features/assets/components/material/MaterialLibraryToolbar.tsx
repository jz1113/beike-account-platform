import { useContext, useEffect, useRef, useState } from 'react';
import { createPortal } from 'react-dom';
import {
  ChevronDown,
  Download,
  Loader2,
  Search,
  ListChecks,
  Trash2,
  X,
} from 'lucide-react';
import { useI18n } from '@client/shared/i18n';
import { AssetHeaderSlotContext } from '@client/shared/hooks/useSafeTimeout';
import GlideSelect from '@client/shared/ui/GlideSelect';

export type DedicatedMediaCategory = 'image' | 'video' | 'audio' | 'document';
export type HistoryTimeFilter = 'all' | 'today' | 'yesterday' | '7days' | '30days';
export type HistoryStatusFilter = 'all' | 'completed' | 'in_progress';

const ASPECT_RATIO_OPTIONS = ['21:9', '16:9', '3:2', '4:3', '1:1', '3:4', '2:3', '9:16'] as const;
const selectionButton = 'inline-flex h-8 items-center justify-center gap-1.5 whitespace-nowrap rounded-md px-2 text-[13px] font-medium cursor-pointer transition-colors enabled:hover:bg-black/[0.06] dark:enabled:hover:bg-white/[0.08] focus-visible:outline-2 focus-visible:outline-current disabled:cursor-default disabled:opacity-40 sm:px-2.5';

interface HistoryFilterPopoverProps {
  mediaCategory: DedicatedMediaCategory;
  statusFilter: HistoryStatusFilter;
  onStatusFilterChange: (next: HistoryStatusFilter) => void;
  aspectFilter: string;
  onAspectFilterChange: (next: string) => void;
}

function HistoryFilterPopover({
  mediaCategory,
  statusFilter,
  onStatusFilterChange,
  aspectFilter,
  onAspectFilterChange,
}: HistoryFilterPopoverProps) {
  const { t } = useI18n();
  const [open, setOpen] = useState(false);
  const rootRef = useRef<HTMLDivElement>(null);
  const supportsAspect = mediaCategory === 'image' || mediaCategory === 'video';
  const hasActiveFilter = statusFilter !== 'all' || (supportsAspect && aspectFilter !== 'all');

  useEffect(() => {
    if (!open) return;
    const onDown = (event: MouseEvent) => {
      if (rootRef.current && !rootRef.current.contains(event.target as Node)) setOpen(false);
    };
    const onKey = (event: KeyboardEvent) => {
      if (event.key === 'Escape') setOpen(false);
    };
    window.addEventListener('mousedown', onDown);
    window.addEventListener('keydown', onKey);
    return () => {
      window.removeEventListener('mousedown', onDown);
      window.removeEventListener('keydown', onKey);
    };
  }, [open]);

  const activeSummary = [
    statusFilter === 'completed' ? t('generate.completed') : statusFilter === 'in_progress' ? t('generate.generating') : '',
    supportsAspect && aspectFilter !== 'all' ? aspectFilter : '',
  ].filter(Boolean).join(' · ');

  return (
    <div ref={rootRef} className="relative inline-flex">
      <button
        type="button"
        aria-haspopup="dialog"
        aria-expanded={open}
        aria-label={t('assets.filterLabel')}
        onClick={() => setOpen(prev => !prev)}
        className={`inline-flex h-7 items-center gap-1 rounded-lg px-2.5 text-[13px] font-medium leading-[22px] transition-colors cursor-pointer ${
          hasActiveFilter
            ? 'bg-slate-900/[0.06] text-slate-950 dark:bg-white/[0.06] dark:text-white'
            : open
            ? 'bg-slate-900/[0.04] text-slate-950 dark:bg-transparent dark:text-white'
            : 'text-slate-600/80 hover:bg-slate-900/[0.04] hover:text-slate-950 dark:text-[#ffffffb2] dark:hover:bg-transparent dark:hover:text-white'
        }`}
      >
        <span>{activeSummary ? `${t('assets.filterLabel')} · ${activeSummary}` : t('assets.filterLabel')}</span>
        <ChevronDown className={`h-3.5 w-3.5 opacity-75 transition-transform duration-150 ${open ? 'rotate-180' : ''}`} />
      </button>

      {open && (
        <div
          role="dialog"
          aria-label={t('assets.filterLabel')}
          className="absolute left-0 top-[calc(100%+6px)] z-30 w-64 rounded-xl border border-slate-200/80 bg-white p-3 text-xs text-slate-800 shadow-[0_12px_32px_rgba(15,23,42,0.14)] dark:border-white/[0.08] dark:bg-[#222226] dark:text-[#EDEDED] dark:shadow-[0_14px_36px_rgba(0,0,0,0.48)]"
        >
          <div className="space-y-3">
            <div className="space-y-1.5">
              <div className="flex items-center justify-between">
                <span className="text-[11px] font-medium text-slate-500 dark:text-[#9A9AA0]">{t('assets.statusLabel')}</span>
                {hasActiveFilter && (
                  <button
                    type="button"
                    onClick={() => {
                      onStatusFilterChange('all');
                      onAspectFilterChange('all');
                    }}
                    className="text-[11px] font-medium text-slate-500 hover:text-slate-900 dark:text-[#9A9AA0] dark:hover:text-white cursor-pointer"
                  >
                    {t('common.resetFilters')}
                  </button>
                )}
              </div>
              <div className="flex flex-wrap gap-1.5">
                {([
                  { id: 'all', label: t('assets.all') },
                  { id: 'completed', label: t('generate.completed') },
                  { id: 'in_progress', label: t('generate.generating') },
                ] as const).map(opt => (
                  <button
                    key={opt.id}
                    type="button"
                    aria-pressed={statusFilter === opt.id}
                    onClick={() => onStatusFilterChange(opt.id)}
                    className={`rounded-md px-2.5 py-1 text-[12px] font-medium transition-colors cursor-pointer ${
                      statusFilter === opt.id
                        ? 'bg-slate-900 text-white dark:bg-white/[0.14] dark:text-white'
                        : 'bg-slate-100 text-slate-600 hover:bg-slate-200/70 dark:bg-white/[0.05] dark:text-[#b4b4bc] dark:hover:bg-white/[0.1] dark:hover:text-white'
                    }`}
                  >
                    {opt.label}
                  </button>
                ))}
              </div>
            </div>

            {supportsAspect && (
              <div className="space-y-1.5">
                <span className="block text-[11px] font-medium text-slate-500 dark:text-[#9A9AA0]">{t('assets.aspectRatioLabel')}</span>
                <div className="grid grid-cols-4 gap-1.5">
                  <button
                    type="button"
                    aria-pressed={aspectFilter === 'all'}
                    onClick={() => onAspectFilterChange('all')}
                    className={`rounded-md px-2 py-1 text-[12px] font-medium transition-colors cursor-pointer ${
                      aspectFilter === 'all'
                        ? 'bg-slate-900 text-white dark:bg-white/[0.14] dark:text-white'
                        : 'bg-slate-100 text-slate-600 hover:bg-slate-200/70 dark:bg-white/[0.05] dark:text-[#b4b4bc] dark:hover:bg-white/[0.1] dark:hover:text-white'
                    }`}
                  >
                    {t('assets.all')}
                  </button>
                  {ASPECT_RATIO_OPTIONS.map(ratio => (
                    <button
                      key={ratio}
                      type="button"
                      aria-pressed={aspectFilter === ratio}
                      onClick={() => onAspectFilterChange(aspectFilter === ratio ? 'all' : ratio)}
                      className={`rounded-md px-2 py-1 text-[12px] font-medium tabular-nums transition-colors cursor-pointer ${
                        aspectFilter === ratio
                          ? 'bg-slate-900 text-white dark:bg-white/[0.14] dark:text-white'
                          : 'bg-slate-100 text-slate-600 hover:bg-slate-200/70 dark:bg-white/[0.05] dark:text-[#b4b4bc] dark:hover:bg-white/[0.1] dark:hover:text-white'
                      }`}
                    >
                      {ratio}
                    </button>
                  ))}
                </div>
              </div>
            )}
          </div>
        </div>
      )}
    </div>
  );
}

export interface MaterialLibraryToolbarProps {
  mediaCategory: DedicatedMediaCategory;
  onMediaCategoryChange: (cat: DedicatedMediaCategory) => void;
  statusFilter?: HistoryStatusFilter;
  onStatusFilterChange?: (status: HistoryStatusFilter) => void;
  aspectFilter?: string;
  onAspectFilterChange?: (ratio: string) => void;
  timeFilter: HistoryTimeFilter;
  onTimeFilterChange: (filter: HistoryTimeFilter) => void;
  searchInput: string;
  onSearchInputChange: (query: string) => void;
  sortOrder: 'newest' | 'oldest';
  onSortOrderChange: (order: 'newest' | 'oldest') => void;
  isBatchMode: boolean;
  onEnterBatchMode: () => void;
  onExitBatchMode: () => void;
  selectedCount: number;
  totalCount: number;
  onToggleSelectAll: () => void;
  onBatchDelete: () => Promise<void>;
  onBatchDownload: () => void;
  isDownloading?: boolean;
  isDeleting?: boolean;
}

export function MaterialLibraryToolbar({
  mediaCategory,
  onMediaCategoryChange,
  statusFilter = 'all',
  onStatusFilterChange,
  aspectFilter = 'all',
  onAspectFilterChange,
  timeFilter,
  onTimeFilterChange,
  searchInput,
  onSearchInputChange,
  sortOrder,
  onSortOrderChange,
  isBatchMode,
  onEnterBatchMode,
  onExitBatchMode,
  selectedCount,
  totalCount,
  onToggleSelectAll,
  onBatchDelete,
  onBatchDownload,
  isDownloading = false,
  isDeleting = false,
}: MaterialLibraryToolbarProps) {
  const { t } = useI18n();
  const headerSlot = useContext(AssetHeaderSlotContext);
  const [searchOpen, setSearchOpen] = useState(false);
  const searchInputRef = useRef<HTMLInputElement>(null);
  const isAllSelected = selectedCount > 0 && selectedCount === totalCount;
  const showSearchField = searchOpen || Boolean(searchInput);
  const actionsDisabled = !selectedCount || isDeleting || isDownloading;

  const batchButton = useRef<HTMLButtonElement>(null);
  const previousBatchMode = useRef(isBatchMode);
  useEffect(() => {
    if (previousBatchMode.current === isBatchMode) return;
    previousBatchMode.current = isBatchMode;
    const frame = requestAnimationFrame(() => {
      if (!isBatchMode || document.activeElement === document.body) batchButton.current?.focus({ preventScroll: true });
    });
    return () => cancelAnimationFrame(frame);
  }, [isBatchMode]);

  const timeOptions = [
    { value: 'all', label: t('canvas.allTime') },
    { value: 'today', label: t('assets.timeline.today') },
    { value: 'yesterday', label: t('assets.timeline.yesterday') },
    { value: '7days', label: t('canvas.lastDays', { days: 7 }) },
    { value: '30days', label: t('canvas.lastDays', { days: 30 }) },
  ];

  const sortOptions = [
    { value: 'newest', label: t('assets.sortNewest') },
    { value: 'oldest', label: t('assets.sortOldest') },
  ];

  const operateControls = isBatchMode ? (
    <div role="group" aria-label={t('assets.batchAction')} className="flex max-w-full flex-wrap items-center justify-end gap-x-2 gap-y-1 text-slate-700 dark:text-[#EDEDED]">
      <span role="status" className="whitespace-nowrap text-xs tabular-nums text-slate-500 dark:text-[#a6a6aa]">
        {t('assets.selectedCount', { count: selectedCount })}
      </span>
      <div className="inline-flex max-w-full flex-wrap items-center rounded-lg border border-slate-200 bg-slate-50 p-px dark:border-white/[0.09] dark:bg-[#1c1c1c]">
        <button type="button" onClick={onBatchDelete} disabled={actionsDisabled} className={selectionButton}>
          {isDeleting ? <Loader2 aria-hidden="true" className="size-3.5 animate-spin" /> : <Trash2 aria-hidden="true" className="size-3.5" />}
          {t('common.delete')}
        </button>
        <button type="button" onClick={onBatchDownload} disabled={actionsDisabled} className={selectionButton}>
          {isDownloading ? <Loader2 aria-hidden="true" className="size-3.5 animate-spin" /> : <Download aria-hidden="true" className="size-3.5" />}
          {t('assets.picker.history.download')}
        </button>
        <span aria-hidden="true" className="mx-0.5 h-3.5 w-px bg-slate-200 dark:bg-white/[0.12]" />
        <button type="button" onClick={onToggleSelectAll} disabled={!totalCount || isDeleting || isDownloading} className={selectionButton}>
          {isAllSelected ? t('assets.deselectAll') : t('assets.selectAll')}
        </button>
      </div>
      <button type="button" ref={batchButton} onClick={onExitBatchMode} title={`${t('assets.exitBatch')} (Esc)`} className={selectionButton}>
        <X aria-hidden="true" className="size-4" />
        <span className="sr-only sm:not-sr-only">{t('assets.exitBatch')}</span>
      </button>
    </div>
  ) : (
    <div className="inline-flex h-9 items-center gap-1 rounded-lg border border-slate-200/80 bg-slate-100/90 p-1 dark:border-white/[0.06] dark:bg-[#272727b8]">
      {showSearchField ? (
        <div className="flex items-center gap-1 pl-1.5 pr-0.5">
          <Search className="h-3.5 w-3.5 shrink-0 text-slate-400 dark:text-[#9A9AA0]" />
          <input
            ref={searchInputRef}
            autoFocus={searchOpen}
            type="text"
            value={searchInput}
            onChange={(e) => onSearchInputChange(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === 'Escape') {
                if (searchInput) onSearchInputChange('');
                else setSearchOpen(false);
              }
            }}
            placeholder={t('assets.historySearchPlaceholder')}
            aria-label={t('assets.historySearchPlaceholder')}
            className="h-7 w-32 sm:w-44 bg-transparent text-xs text-slate-800 placeholder-slate-400 outline-none dark:text-[#EDEDED] dark:placeholder-[#787880]"
          />
          <button
            type="button"
            aria-label={searchInput ? t('common.clearSearch') : t('common.close')}
            onClick={() => {
              if (searchInput) {
                onSearchInputChange('');
                searchInputRef.current?.focus();
              } else {
                setSearchOpen(false);
              }
            }}
            className="flex h-6 w-6 items-center justify-center rounded-md text-slate-400 hover:bg-black/[0.05] hover:text-slate-800 dark:text-[#9A9AA0] dark:hover:bg-white/[0.08] dark:hover:text-white cursor-pointer"
          >
            <X className="h-3.5 w-3.5" />
          </button>
        </div>
      ) : (
        <button
          type="button"
          onClick={() => setSearchOpen(true)}
          title={t('assets.historySearchPlaceholder')}
          aria-label={t('assets.historySearchPlaceholder')}
          className="flex h-7 w-7 items-center justify-center rounded-[6px] text-slate-600 transition-colors hover:bg-black/[0.05] hover:text-slate-950 dark:text-[#ffffffb2] dark:hover:bg-white/[0.08] dark:hover:text-white cursor-pointer"
        >
          <Search className="h-[15px] w-[15px]" strokeWidth={1.9} />
        </button>
      )}

      <span className="h-2.5 w-px bg-slate-300/80 dark:bg-white/[0.12]" aria-hidden="true" />

      <button
        type="button"
        ref={batchButton}
        onClick={onEnterBatchMode}
        title={t('assets.batchAction')}
        aria-label={t('assets.batchAction')}
        className="flex h-7 w-7 items-center justify-center rounded-[6px] text-slate-600 transition-colors hover:bg-black/[0.05] hover:text-slate-950 dark:text-[#ffffffb2] dark:hover:bg-white/[0.08] dark:hover:text-white cursor-pointer"
      >
        <ListChecks className="h-[15px] w-[15px]" strokeWidth={1.9} />
      </button>
    </div>
  );

  return (
    <div className="flex flex-wrap items-center justify-between gap-3 pb-2">
      <div className="flex flex-wrap items-center gap-1 min-w-0 max-w-full">
        <div className="inline-flex max-w-full flex-wrap items-center">
          {(
            [
              { id: 'image', label: t('assets.image') },
              { id: 'video', label: t('assets.video') },
              { id: 'audio', label: t('assets.audio') },
              { id: 'document', label: t('assets.document') },
            ] as const
          ).map((tab) => (
            <button
              key={tab.id}
              type="button"
              aria-pressed={mediaCategory === tab.id}
              onClick={() => onMediaCategoryChange(tab.id)}
              className={`h-9 px-4 text-[13px] font-medium leading-[22px] rounded-lg transition-colors cursor-pointer ${
                mediaCategory === tab.id
                  ? 'text-slate-950 dark:text-white'
                  : 'text-slate-500 hover:text-slate-950 dark:text-[#ffffffb2] dark:hover:text-white'
              }`}
            >
              {tab.label}
            </button>
          ))}
        </div>

        <span className="mx-1 hidden sm:inline-block h-2.5 w-px bg-slate-300/80 dark:bg-white/[0.14]" aria-hidden="true" />

        <div className="inline-flex flex-wrap items-center gap-0.5">
          {onStatusFilterChange && onAspectFilterChange && (
            <HistoryFilterPopover
              mediaCategory={mediaCategory}
              statusFilter={statusFilter}
              onStatusFilterChange={onStatusFilterChange}
              aspectFilter={aspectFilter}
              onAspectFilterChange={onAspectFilterChange}
            />
          )}

          <GlideSelect
            ariaLabel={t('canvas.time')}
            align="left"
            size="sm"
            variant="ghost"
            menuWidth={140}
            value={timeFilter}
            active={timeFilter !== 'all'}
            triggerLabel={timeFilter === 'all' ? t('canvas.time') : undefined}
            options={timeOptions}
            onChange={(next) => {
              onTimeFilterChange(next as HistoryTimeFilter);
            }}
          />

          <GlideSelect
            ariaLabel={t('assets.sort')}
            align="left"
            size="sm"
            variant="ghost"
            menuWidth={148}
            value={sortOrder}
            active={sortOrder !== 'newest'}
            triggerLabel={sortOrder === 'newest' ? t('assets.sort') : undefined}
            options={sortOptions}
            onChange={(next) => {
              if (next === 'newest' || next === 'oldest') onSortOrderChange(next);
            }}
          />
        </div>
      </div>

      {/* 右侧操作栏：位于 AssetWorkspace 时挂载至顶部首行右侧；独立渲染/SSR时原地展示 */}
      {headerSlot && typeof document !== 'undefined'
        ? createPortal(operateControls, headerSlot)
        : operateControls}
    </div>
  );
}

export default MaterialLibraryToolbar;
