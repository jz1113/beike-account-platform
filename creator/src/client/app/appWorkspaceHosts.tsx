import { useI18n } from '@client/shared/i18n';
import { useState, useEffect, useRef, Suspense, type ReactNode } from 'react';
import { useAppStore } from '@client/store';
import { type AppView } from '@client/store/appView';
import { isImageTaskActive } from '@shared/domain/core/taskStatus';
import { ViewVisibilityContext } from '@client/shared/hooks/useSafeTimeout';
import { hasPendingUsageStorage, retryUsageStorage, USAGE_STORAGE_EVENT } from '@client/shared/utils/usageStorage';
import { subscribeAgentDocument, type AgentDocumentPayload } from '@client/shared/ui/AppErrorBoundary';
import { lazyWithRetry } from '@client/app/routes';
import { useCanvasStore } from '@client/features/canvas/store/useCanvasStore';
import { useMountedAfterFirstOpen } from "./useAppBootstrap";

const LazyGenerationEngine = lazyWithRetry(async () => ({
  default: (await import('@client/features/generate/hooks/useGenerationEngine')).GenerationEngineHost,
}));
const DocumentViewerModal = lazyWithRetry(() => import('@client/features/assistant/components/document/DocumentViewerModal'));
const AssetCenter = lazyWithRetry(() => import('@client/features/assets/components/AssetCenter'));

const KEEP_ALIVE_VIEWS: AppView[] = ['home', 'generate', 'assets', 'skills'];

interface ViewKeepAlivePanelProps {
  view: AppView;
  currentView: AppView;
  children: ReactNode;
}

/** 缓存已访问视图 DOM，切换时隐藏而非卸载；隐藏期间冻结 children，避免父级重绘。 */
export function ViewKeepAlivePanel({ view, currentView, children }: ViewKeepAlivePanelProps) {
  const active = view === currentView;
  const [hasRendered, setHasRendered] = useState(active);
  const frozenChildren = useRef(children);
  if (active) frozenChildren.current = children;

  useEffect(() => {
    if (active) setHasRendered(true);
  }, [active]);

  if (!KEEP_ALIVE_VIEWS.includes(view)) {
    return active ? <ViewVisibilityContext.Provider value={active}>{children}</ViewVisibilityContext.Provider> : null;
  }

  if (!active && !hasRendered) return null;

  return (
    <ViewVisibilityContext.Provider value={active}>
      <div
        className={active ? 'flex flex-1 min-h-0 min-w-0 flex-col overflow-hidden' : 'hidden'}
        aria-hidden={!active}
        inert={!active}
        data-view-panel={view}
      >
        {active ? children : frozenChildren.current}
      </div>
    </ViewVisibilityContext.Provider>
  );
}

export function AgentDocumentHost() {
  const [document, setDocument] = useState<AgentDocumentPayload | null>(null);
  useEffect(() => subscribeAgentDocument(setDocument), []);
  if (!document) return null;
  return (
    <Suspense fallback={null}>
      <DocumentViewerModal {...document} onClose={() => setDocument(null)} />
    </Suspense>
  );
}

export function GenerationEngineHost() {
  const hasWork = useAppStore(state => state.generationHistoryReady && state.generationTasks.some(task =>
    isImageTaskActive(task.status) || (task.status === 'FAILURE' && Boolean(task.taskId) && !task.resultUrl?.trim()),
  ));
  const mounted = useMountedAfterFirstOpen(hasWork);
  return mounted ? <Suspense fallback={null}><LazyGenerationEngine /></Suspense> : null;
}

export function UsageStorageNotice() {
  const { t } = useI18n();
  const [pending, setPending] = useState(hasPendingUsageStorage);
  useEffect(() => {
    const refresh = () => setPending(hasPendingUsageStorage());
    window.addEventListener(USAGE_STORAGE_EVENT, refresh);
    refresh();
    return () => window.removeEventListener(USAGE_STORAGE_EVENT, refresh);
  }, []);
  if (!pending) return null;
  return <div role="alert" className="fixed bottom-4 left-1/2 z-[100] flex max-w-xl -translate-x-1/2 items-center gap-3 rounded-xl border border-amber-400/40 bg-slate-900 px-4 py-3 text-sm text-white shadow-xl">
    <span>{t('app.usageSaveFailed')}</span>
    <button type="button" onClick={retryUsageStorage} className="shrink-0 underline">{t('app.retrySave')}</button>
  </div>;
}

export function AssetCenterWithCanvas() {
  const canvasProjects = useCanvasStore((state) => state.projects);
  return <AssetCenter canvasProjects={canvasProjects} />;
}
export const CanvasRecentProjects = lazyWithRetry(() => import('@client/features/canvas/components/projects/CanvasRecentProjects'));
