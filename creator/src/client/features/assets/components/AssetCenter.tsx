import { useState, useEffect, useMemo, useRef, useCallback } from 'react';
import { useShallow } from 'zustand/react/shallow';
import { useI18n } from '@client/shared/i18n';
import { useAppStore } from '@client/store';
import '@client/store/persist/generation';
import '@shared/domain/media/drawing';
import { pageRoot } from '@client/shared/ui/layoutClasses';
import { useSafeTimeout } from '@client/shared/hooks/useSafeTimeout';
import type { AssetHistoryTask } from '@client/shared/api/mapDbTask';
import { agentHistoryTasks } from '../model/agentAssetFilter';
import { mergeAssetTasks } from "../application/mergeAssetTasks";
import { useAssetHistoryQuery } from '../hooks/useAssetHistoryQuery';
import { buildCanvasAssets, type AssetCanvasProject } from '../model/canvasAssets';
import { useAssetActions } from '../hooks/useAssetActions';
import MaterialLibraryView from './material/MaterialLibraryView';

const EMPTY_ASSET_ITEMS: never[] = [];

type AssetCenterProps = {
  canvasProjects: AssetCanvasProject[];
};

export default function AssetCenter({
  canvasProjects,
}: AssetCenterProps) {
  const { t } = useI18n();
  const { currentView, generationTasks, sessions, setPreviewTask } = useAppStore(
    useShallow((s) => ({
      currentView: s.currentView,
      generationTasks: s.currentView === 'assets' ? s.generationTasks : EMPTY_ASSET_ITEMS,
      sessions: s.currentView === 'assets' ? s.sessions : EMPTY_ASSET_ITEMS,
      setPreviewTask: s.setPreviewTask,
    }))
  );


  // 动画帧缓冲确保页面平滑渲染
  const [isGalleryReady, setIsGalleryReady] = useState(false);
  useEffect(() => {
    if (currentView !== 'assets') {
      setIsGalleryReady(false);
      return;
    }
    let secondFrame: number | null = null;
    const firstFrame = window.requestAnimationFrame(() => {
      secondFrame = window.requestAnimationFrame(() => setIsGalleryReady(true));
    });
    return () => {
      window.cancelAnimationFrame(firstFrame);
      if (secondFrame !== null) window.cancelAnimationFrame(secondFrame);
    };
  }, [currentView]);

  const [historyTime, setHistoryTime] = useState(() => new Date());
  useEffect(() => {
    if (currentView !== 'assets') return;
    setHistoryTime(new Date());
    const timer = window.setInterval(() => setHistoryTime(new Date()), 60_000);
    return () => window.clearInterval(timer);
  }, [currentView]);

  const { setSafeTimeout, clearSafeTimeout } = useSafeTimeout();
  const toastTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null);
  const [toastMsg, setToastMsg] = useState<string | null>(null);

  const showToast = useCallback(
    (msg: string) => {
      clearSafeTimeout(toastTimerRef.current);
      setToastMsg(msg);
      toastTimerRef.current = setSafeTimeout(() => setToastMsg(null), 3500);
    },
    [clearSafeTimeout, setSafeTimeout]
  );

  // 查询历史数据库任务
  const historyQuery = useAssetHistoryQuery(currentView === 'assets');
  const { workspace, refetch: refetchAssetTasks } = historyQuery;

  const dbTasks = useMemo(() => {
    const map = new Map<string, AssetHistoryTask>();
    for (const page of historyQuery.data?.pages || []) {
      for (const task of page.tasks) {
        if (!map.has(task.id)) map.set(task.id, task);
      }
    }
    return Array.from(map.values());
  }, [historyQuery.data]);

  const canvasTasks = useMemo(
    () => buildCanvasAssets(isGalleryReady ? canvasProjects : []),
    [canvasProjects, isGalleryReady]
  );

  const serverHistoryComplete = Boolean(
    historyQuery.data && !historyQuery.hasNextPage && !historyQuery.isFetching && !historyQuery.error
  );
  const serverHistoryLoading = !historyQuery.error && (!historyQuery.data || historyQuery.isFetching || Boolean(historyQuery.hasNextPage));
  const activeGenerationTasks = isGalleryReady ? generationTasks : EMPTY_ASSET_ITEMS;
  const activeSessions = isGalleryReady ? sessions : EMPTY_ASSET_ITEMS;
  const activeDbTasks = isGalleryReady ? dbTasks : EMPTY_ASSET_ITEMS;

  // 合并生成任务与数据库任务
  const mergedTasks = useMemo(
    () =>
      agentHistoryTasks(mergeAssetTasks({
        workspace,
        serverHistoryComplete,
        serverHistoryLoading,
        dbTasks: activeDbTasks,
        generationTasks: activeGenerationTasks,
        mediaCategory: 'all',
        searchKeyword: '',
        sessions: activeSessions,
        canvasTasks,
      }), activeSessions, workspace),
    [
      workspace,
      serverHistoryComplete,
      serverHistoryLoading,
      activeDbTasks,
      activeGenerationTasks,
      activeSessions,
      canvasTasks,
    ]
  );

  const {
    isDeleting,
    isDownloadingZip,
    handleBatchDeleteTasks,
    handleBatchDownloadTasks,
  } = useAssetActions({
    mergedTasks,
    showToast,
    refetchAssetTasks,
    canvasProjects,
  });

  return (
    <div className={`${pageRoot} bg-transparent select-none`}>

      <main className="flex-1 min-h-0 overflow-y-auto px-4 sm:px-8 pt-0 pb-12">
        {(historyQuery.isFetching || historyQuery.hasNextPage || historyQuery.error || historyQuery.pollError) && (
          <div role="status" aria-live="polite" className="mb-3 flex items-center gap-3 text-xs text-slate-500 dark:text-slate-400">
            <span>{historyQuery.error || historyQuery.pollError ? t('assets.picker.history.loadPartial')
              : t('assets.picker.history.loadingCount', { count: dbTasks.length })}</span>
            {(historyQuery.error || historyQuery.pollError) && <button type="button" onClick={() => void refetchAssetTasks()} className="font-medium text-blue-600 dark:text-blue-400">{t('common.retry')}</button>}
          </div>
        )}
        <MaterialLibraryView
          mergedTasks={mergedTasks}
          now={historyTime}
          onUnavailableImage={historyQuery.checkUnavailableImage}
          setPreviewTask={(task, queue) => setPreviewTask(task as unknown as Parameters<typeof setPreviewTask>[0], queue as unknown as Parameters<typeof setPreviewTask>[1])}
          onBatchDelete={handleBatchDeleteTasks}
          onBatchDownload={handleBatchDownloadTasks}
          isDownloadingZip={isDownloadingZip}
          isDeleting={isDeleting}
        />
      </main>

      {toastMsg && (
        <div
          role="status"
          aria-live="polite"
          className="pointer-events-none fixed bottom-20 right-4 max-w-[calc(100vw-2rem)] z-50 px-4 py-2.5 rounded-2xl bg-slate-900/90 backdrop-blur-md text-white text-xs font-bold shadow-2xl border border-slate-700/80 animate-fade-in flex items-center gap-2"
        >
          <span>{toastMsg}</span>
        </div>
      )}
    </div>
  );
}
