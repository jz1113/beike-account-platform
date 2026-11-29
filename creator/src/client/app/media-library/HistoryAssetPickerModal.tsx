import { useEffect, useMemo, useState } from 'react';
import { createPortal } from 'react-dom';
import { Check, Image as ImageIcon, Music4, Search, Video, X } from 'lucide-react';
import { useAppStore } from '@client/store';
import { useCanvasStore } from '@client/features/canvas/store/useCanvasStore';
import { useAssetHistoryQuery } from '@client/features/assets/hooks/useAssetHistoryQuery';
import { agentHistoryTasks } from '@client/features/assets/model/agentAssetFilter';
import { mergeAssetTasks } from '@client/features/assets/application/mergeAssetTasks';
import { buildCanvasAssets } from '@client/features/assets/model/canvasAssets';
import { proxyMediaUrl } from '@client/shared/api/apiClient';
import { useModalDialog } from '@client/shared/hooks/useModalDialog';
import { useI18n, type TranslationKey } from '@client/shared/i18n';
import { releaseCanvasPlayer } from '@client/features/canvas/components/stage/releaseCanvasMedia';
import { type MediaKind } from './mediaIndex';

export const NAME_MAX_LENGTH = 20;

interface TypeChoice {
  folder: string;
  label: string;
  tags?: string[];
}

export type SelectedMediaSource =
  | { source: 'local'; file: File; previewUrl: string; kind: MediaKind; defaultName: string }
  | { source: 'history'; url: string; kind: MediaKind; defaultName: string };

export function categoryAllowedKinds(root: string): readonly MediaKind[] {
  if (root === '声音') return ['audio'];
  if (root === '动作') return ['image', 'video'];
  return ['image'];
}

export function cleanFileBaseName(filename: string): string {
  return filename.replace(/\.[^.]+$/, '').trim().slice(0, NAME_MAX_LENGTH);
}

function defaultHistoryTitle(title?: string, prompt?: string): string {
  const raw = (title || prompt || '').replace(/\s+/g, ' ').trim();
  return raw.slice(0, NAME_MAX_LENGTH);
}

export function useCategoryTypeChoices(root: string): TypeChoice[] {
  const { t } = useI18n();
  return useMemo(() => {
    if (root === '人物') {
      const genders: Array<{ folder: string; labelKey: TranslationKey }> = [
        { folder: '女', labelKey: 'assets.libraryFolders.female' },
        { folder: '男', labelKey: 'assets.libraryFolders.male' },
      ];
      const ages: Array<{ folder: string; labelKey: TranslationKey }> = [
        { folder: '青年', labelKey: 'assets.libraryFolders.young' },
        { folder: '中年', labelKey: 'assets.libraryFolders.middleAged' },
        { folder: '老年', labelKey: 'assets.libraryFolders.older' },
        { folder: '儿童', labelKey: 'assets.libraryFolders.child' },
      ];
      return genders.flatMap(g =>
        ages.map(a => ({
          folder: `人物/${g.folder}/${a.folder}`,
          label: `${t(g.labelKey)} · ${t(a.labelKey)}`,
          tags: [g.folder, a.folder],
        })),
      );
    }
    if (root === '场景') {
      return [
        { folder: '场景/室内', label: t('assets.libraryFolders.indoor') },
        { folder: '场景/室外', label: t('assets.libraryFolders.outdoor') },
      ];
    }
    if (root === '声音') {
      return [
        { folder: '声音/人声', label: t('assets.libraryFolders.voice'), tags: ['女', '青年'] },
        { folder: '声音/BGM', label: 'BGM', tags: ['BGM'] },
      ];
    }
    if (root === '道具') {
      return [{ folder: '道具', label: t('assets.libraryFolders.prop') }];
    }
    return [{ folder: '动作', label: t('assets.libraryFolders.action') }];
  }, [root, t]);
}

export function DropzoneIllustration() {
  return (
    <div aria-hidden="true" className="relative flex h-24 w-40 items-center justify-center select-none pointer-events-none">
      <div className="flex h-20 w-24 -rotate-6 -translate-x-5 items-center justify-center rounded-xl border border-slate-200/80 bg-white/95 shadow-md dark:border-white/15 dark:bg-[#2f2f35]">
        <ImageIcon className="h-7 w-7 text-sky-500/85 dark:text-sky-300/90" strokeWidth={1.6} />
      </div>
      <div className="flex h-20 w-24 rotate-6 translate-x-5 items-center justify-center rounded-xl border border-slate-200/80 bg-slate-50 shadow-md dark:border-white/15 dark:bg-[#27272c]">
        <div className="grid gap-1.5 text-center">
          <span className="mx-auto flex h-7 w-7 items-center justify-center rounded-lg bg-emerald-500/15 text-emerald-600 dark:text-emerald-300">
            <Video className="h-4 w-4" strokeWidth={1.8} />
          </span>
          <span className="block h-1 w-10 rounded-full bg-slate-300 dark:bg-white/20" />
        </div>
      </div>
    </div>
  );
}

export function HistoryAssetPickerModal({
  open,
  allowedKinds,
  onClose,
  onConfirm,
}: {
  open: boolean;
  allowedKinds: readonly MediaKind[];
  onClose: () => void;
  onConfirm: (selection: { url: string; kind: MediaKind; defaultName: string }) => void;
}) {
  const { t } = useI18n();
  const dialogRef = useModalDialog(open, onClose);
  const [activeKind, setActiveKind] = useState<MediaKind>(allowedKinds[0]);
  const [search, setSearch] = useState('');
  const [selectedUrl, setSelectedUrl] = useState<string>('');

  const generationTasks = useAppStore(s => s.generationTasks);
  const sessions = useAppStore(s => s.sessions);
  const projects = useCanvasStore(s => s.projects);
  const {
    workspace,
    data: historyData,
    hasNextPage: historyHasNextPage,
    isLoading: historyLoading,
    isFetching: historyFetching,
    error: historyError,
  } = useAssetHistoryQuery(open);
  const serverHistoryComplete = Boolean(historyData && !historyHasNextPage && !historyFetching && !historyError);
  const serverHistoryLoading = !historyError && (historyFetching || Boolean(historyHasNextPage));

  useEffect(() => {
    if (!open) return;
    setActiveKind(prev => (allowedKinds.includes(prev) ? prev : allowedKinds[0]));
    setSearch('');
    setSelectedUrl('');
  }, [open, allowedKinds, workspace]);

  const dbTasks = useMemo(() => {
    const map = new Map<string, NonNullable<typeof historyData>['pages'][number]['tasks'][number]>();
    for (const page of historyData?.pages || []) {
      for (const task of page.tasks) {
        if (!map.has(task.id)) map.set(task.id, task);
      }
    }
    return [...map.values()];
  }, [historyData]);

  const canvasTasks = useMemo(
    () => (open ? buildCanvasAssets(projects) : []),
    [open, projects],
  );

  const historyItems = useMemo(() => {
    if (!open) return [];
    const merged = agentHistoryTasks(mergeAssetTasks({
      workspace,
      dbTasks,
      generationTasks,
      sessions,
      canvasTasks,
      mediaCategory: activeKind,
      searchKeyword: search,
      serverHistoryComplete,
      serverHistoryLoading,
    }), sessions, workspace);
    const deduped = new Map<string, { id: string; url: string; coverUrl?: string; title: string }>();
    for (const task of merged) {
      const url = task.resultUrl?.trim();
      if (task.status !== 'SUCCESS' || !url || deduped.has(url)) continue;
      deduped.set(url, {
        id: task.id,
        url,
        coverUrl: task.coverUrl,
        title: defaultHistoryTitle(task.title, task.prompt) || t('assets.aiGenerated'),
      });
    }
    return [...deduped.values()];
  }, [open, workspace, dbTasks, generationTasks, sessions, canvasTasks, activeKind, search, serverHistoryComplete, serverHistoryLoading, t]);

  if (!open || typeof document === 'undefined') return null;

  const activeTabLabel = activeKind === 'video' ? t('assets.video') : activeKind === 'audio' ? t('assets.audio') : t('assets.image');
  const selectedItem = historyItems.find(item => item.url === selectedUrl);

  return createPortal(
    <div
      className="fixed inset-0 z-[120] grid place-items-center bg-black/65 p-4 backdrop-blur-[2px]"
      onMouseDown={(event) => {
        if (event.target === event.currentTarget) onClose();
      }}
    >
      <div
        ref={dialogRef}
        role="dialog"
        aria-modal="true"
        aria-label={t('assets.creator.historyTitle')}
        tabIndex={-1}
        className="flex h-[min(646px,88dvh)] w-[min(896px,94vw)] flex-col overflow-hidden rounded-2xl border border-slate-200/80 bg-white text-slate-900 shadow-2xl outline-none dark:border-white/[0.08] dark:bg-[#1a1a1d] dark:text-[#EDEDED]"
      >
        <div className="flex shrink-0 items-center justify-between gap-4 px-6 pt-5 pb-3">
          <div className="flex items-center gap-5">
            {allowedKinds.length > 1 ? (
              <div className="flex items-center gap-5" role="tablist" aria-label={t('assets.creator.historyTitle')}>
                {allowedKinds.map(kindOption => {
                  const label = kindOption === 'video' ? t('assets.video') : kindOption === 'audio' ? t('assets.audio') : t('assets.image');
                  const active = activeKind === kindOption;
                  return (
                    <button
                      key={kindOption}
                      type="button"
                      role="tab"
                      aria-selected={active}
                      onClick={() => {
                        setActiveKind(kindOption);
                        setSelectedUrl('');
                      }}
                      className={`text-[15px] font-medium transition-colors cursor-pointer ${
                        active ? 'text-slate-950 dark:text-white' : 'text-slate-400 hover:text-slate-800 dark:text-white/45 dark:hover:text-white/80'
                      }`}
                    >
                      {label}
                    </button>
                  );
                })}
              </div>
            ) : (
              <h2 className="text-[15px] font-semibold text-slate-950 dark:text-white">{t('assets.creator.historyTitle')}</h2>
            )}
          </div>
          <div className="flex items-center gap-2">
            <label className="flex h-8 w-44 items-center gap-1.5 rounded-lg bg-slate-100 px-2.5 text-xs dark:bg-[#26262a]">
              <Search className="h-3.5 w-3.5 shrink-0 text-slate-400 dark:text-white/45" />
              <input
                type="search"
                value={search}
                onChange={e => setSearch(e.target.value)}
                placeholder={t('assets.creator.historySearchPlaceholder')}
                aria-label={t('assets.creator.historySearchPlaceholder')}
                className="min-w-0 flex-1 bg-transparent text-xs text-slate-900 placeholder:text-slate-400 outline-none dark:text-white dark:placeholder:text-white/35"
              />
            </label>
            <button
              type="button"
              onClick={onClose}
              aria-label={t('common.close')}
              className="flex h-8 w-8 items-center justify-center rounded-lg text-slate-400 hover:bg-black/5 hover:text-slate-800 dark:text-white/55 dark:hover:bg-white/10 dark:hover:text-white cursor-pointer"
            >
              <X className="h-4 w-4" />
            </button>
          </div>
        </div>

        <div className="flex shrink-0 items-center border-b border-slate-200/80 px-6 dark:border-white/[0.06]">
          <span className="border-b-2 border-slate-900 pb-2.5 text-[13px] font-medium text-slate-950 dark:border-white dark:text-white">
            {t('assets.creator.historyAllTab', { kind: activeTabLabel })}
          </span>
        </div>

        <div className="min-h-0 flex-1 overflow-y-auto px-6 py-4">
          {historyLoading && !historyItems.length ? (
            <p role="status" className="py-16 text-center text-sm text-slate-500 dark:text-white/50">
              {t('assets.creator.historyLoading')}
            </p>
          ) : !historyItems.length ? (
            <p className="py-16 text-center text-sm text-slate-500 dark:text-white/50">
              {t('assets.creator.historyEmpty', { kind: activeTabLabel })}
            </p>
          ) : (
            <div className="grid grid-cols-2 gap-2 sm:grid-cols-3 md:grid-cols-5">
              {historyItems.map(item => {
                const selected = selectedUrl === item.url;
                return (
                  <button
                    key={item.id}
                    type="button"
                    role="checkbox"
                    aria-checked={selected}
                    aria-label={item.title}
                    onClick={() => setSelectedUrl(current => (current === item.url ? '' : item.url))}
                    onDoubleClick={() => onConfirm({ url: item.url, kind: activeKind, defaultName: item.title })}
                    className={`group relative aspect-square overflow-hidden rounded-lg bg-slate-100 text-left transition-all cursor-pointer dark:bg-[#242428] ${
                      selected
                        ? 'ring-2 ring-sky-500 ring-offset-2 ring-offset-white dark:ring-offset-[#1a1a1d]'
                        : 'hover:ring-1 hover:ring-slate-300 dark:hover:ring-white/25'
                    }`}
                  >
                    {activeKind === 'image' ? (
                      <img
                        src={proxyMediaUrl(item.url, { thumb: true, width: 320 })}
                        alt={item.title}
                        loading="lazy"
                        className="h-full w-full object-cover transition-transform duration-200 group-hover:scale-[1.03]"
                      />
                    ) : activeKind === 'video' ? (
                      <>
                        <video
                          ref={releaseCanvasPlayer}
                          src={proxyMediaUrl(item.url, { asVideo: true })}
                          poster={item.coverUrl ? proxyMediaUrl(item.coverUrl, { thumb: true, width: 320 }) : undefined}
                          muted
                          playsInline
                          preload="metadata"
                          className="h-full w-full object-cover"
                        />
                        <span className="absolute right-2 bottom-2 flex h-6 w-6 items-center justify-center rounded-full bg-black/60 text-white">
                          <Video className="h-3.5 w-3.5" />
                        </span>
                      </>
                    ) : (
                      <div className="flex h-full w-full flex-col items-center justify-center gap-2 p-3 text-center">
                        <span className="flex h-10 w-10 items-center justify-center rounded-full bg-slate-200 text-slate-600 dark:bg-white/10 dark:text-white/80">
                          <Music4 className="h-5 w-5" />
                        </span>
                        <span className="line-clamp-2 text-xs text-slate-700 dark:text-white/80">{item.title}</span>
                      </div>
                    )}
                    <span
                      aria-hidden="true"
                      className={`absolute top-2 left-2 flex h-5 w-5 items-center justify-center rounded border transition-colors ${
                        selected
                          ? 'border-sky-500 bg-sky-500 text-white'
                          : 'border-white/70 bg-black/35 text-transparent group-hover:border-white'
                      }`}
                    >
                      <Check className="h-3.5 w-3.5" strokeWidth={2.5} />
                    </span>
                  </button>
                );
              })}
            </div>
          )}
        </div>

        <div className="flex shrink-0 items-center justify-between gap-3 border-t border-slate-200/80 px-6 py-4 dark:border-white/[0.06]">
          <span className="text-xs text-slate-500 dark:text-white/55">
            {selectedItem ? t('assets.creator.historySelected', { count: 1 }) : t('assets.creator.historyHint')}
          </span>
          <div className="flex items-center gap-2">
            <button
              type="button"
              onClick={onClose}
              className="h-9 rounded-lg px-4 text-[13px] font-medium text-slate-600 hover:bg-black/5 dark:text-white/70 dark:hover:bg-white/10 cursor-pointer"
            >
              {t('common.cancel')}
            </button>
            <button
              type="button"
              disabled={!selectedItem}
              onClick={() => {
                if (selectedItem) {
                  onConfirm({ url: selectedItem.url, kind: activeKind, defaultName: selectedItem.title });
                }
              }}
              className="h-9 min-w-[80px] rounded-lg bg-slate-900 px-4 text-[13px] font-medium text-white transition-opacity hover:bg-slate-800 disabled:cursor-not-allowed disabled:opacity-35 dark:bg-white dark:text-slate-950 dark:hover:bg-white/90 cursor-pointer"
            >
              {t('assets.creator.confirmSelection')}
            </button>
          </div>
        </div>
      </div>
    </div>,
    document.body,
  );
}

export interface WorkspaceAssetModalProps {
  open: boolean;
  rootCategory: string;
  categoryLabel: string;
  initialFolder: string;
  accept: string;
  onClose: () => void;
  onSaved: (targetFolder: string, message: string) => void;
}
