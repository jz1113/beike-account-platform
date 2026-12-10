import { useI18n } from '@client/shared/i18n';
import CanvasMediaLibraryHost from './media-library/CanvasMediaLibraryHost';
import type { PendingMediaInsert } from './media-library/mediaIndex';
import { useCallback, useState, useEffect, useRef, Suspense } from 'react';
import { useShallow } from 'zustand/react/shallow';
import { useAppStore } from '@client/store';
import { OPEN_ECOMMERCE_CANVAS_EVENT } from '@client/store/appView';
import { usePreventBrowserFileOpen } from '@client/shared/hooks/useFileDropZone';
import { useViewportDensity } from '@client/shared/hooks/useMediaQuery';
import { useCompactLayout } from '@client/shared/hooks/useCompactLayout';
import AppSidebar from '@client/app/AppSidebar';
import AppErrorBoundary from '@client/shared/ui/AppErrorBoundary';
import ErrorNotice from '@client/shared/ui/ErrorNotice';
import { describeServiceError, type ServiceMessage } from '@client/shared/i18n/serviceError';
import GlobalContextMenu from '@client/app/context-menu/GlobalContextMenu';
import { ConfirmDialogHost } from '@client/shared/ui/ConfirmDialogHost';
import { GeneratingEffectsProvider } from '@client/shared/ui/AIGeneratingCard';
import { useAuthSession } from '@client/shared/hooks/useAuthSession';
import { resolveAigcManageBaseUrl } from '@client/shared/api/authClient';
import { usePerformanceMode } from '@client/shared/utils/performancePreference';
import { lazyWithRetry, parseAssetLibraryTab, parseViewFromLocation, readRouteSearch, syncViewToHistory } from '@client/app/routes';
import { useCanvasStore } from '@client/features/canvas/store/useCanvasStore';
import { CanvasLoadingSurface } from "@client/features/canvas/components/editor/CanvasLoadingSurface";
import { openCloudDraft } from "@client/features/canvas/application/canvasArchiveStorage";
import AssetWorkspace, { type AssetWorkspaceTab } from './media-library/AssetWorkspace';
import { openEcommerceCanvas, useDesktopShortcuts, applyHydratedRouteView, useWorkspaceBootstrap } from './useAppBootstrap';
import { useAppGlobalModals, useCloseAssistantOutsideCanvas } from './useAppGlobalModals';
import { GenerationEngineHost, ViewKeepAlivePanel, CanvasRecentProjects, AssetCenterWithCanvas, UsageStorageNotice, AgentDocumentHost } from "./appWorkspaceHosts";
import { openAccountCenterModal, WorkspaceTopBar } from './WorkspaceTopBar';
import { queueSettingsSection } from '@client/features/settings/model/settingsNavigation';

import HomePage from '@client/features/home/HomePage';
const SkillsWorkspaceView = lazyWithRetry(() => import('@client/features/skills/SkillsWorkspaceView'));

const SettingsWorkspaceView = lazyWithRetry(() => import('@client/features/settings/SettingsWorkspaceView'));
const AIAssistantDrawer = lazyWithRetry(() => import('@client/features/assistant/components/AIAssistantDrawer'));
const ImageLightboxModal = lazyWithRetry(() => import('@client/app/lightbox/ImageLightboxModal'));
const CanvasWorkspaceView = lazyWithRetry(() => import('@client/features/canvas/CanvasWorkspaceView'));
const GenerateWorkspace = lazyWithRetry(() => import('@client/features/generate/GenerateWorkspace'));
const ProjectDeliveryModal = lazyWithRetry(() => import('@client/features/delivery/ProjectDeliveryModal'));
const AccountCenterModal = lazyWithRetry(async () => ({
  default: (await import('./AccountCenterModal')).AccountCenterModal,
}));
const NOOP = () => {};

function resolveManageAiSettingsUrl(section?: string): string {
  const base = resolveAigcManageBaseUrl();
  if (section === 'chat' || section === 'image' || section === 'video' || section === 'voice') {
    return `${base}/manage/ai/channels?view=models`;
  }
  if (section === 'storage') {
    return `${base}/manage/ai/channels?view=storage`;
  }
  return `${base}/manage/ai/channels`;
}

export function CreatorWorkspaceApp() {
  const { t, locale, setLocale } = useI18n();
  const [pendingMedia, setPendingMedia] = useState<PendingMediaInsert|null>(null);
  const [homeMode, setHomeMode] = useState<'generate' | 'canvas'>('generate');
  const [libraryTab, setLibraryTab] = useState(() => parseAssetLibraryTab(
    typeof window === 'undefined' ? '' : readRouteSearch(window.location, window.history.state),
  ));
  const [assetTab, setAssetTab] = useState<AssetWorkspaceTab>(() => {
    if (typeof window === 'undefined') return 'history';
    const search = readRouteSearch(window.location, window.history.state);
    const resolved = parseViewFromLocation(window.location.pathname, search);
    if (resolved === 'asset_library') return 'media';
    return parseAssetLibraryTab(search) === 'canvas' ? 'canvas' : 'history';
  });
  const [routeRevision, setRouteRevision] = useState(0);
  const [routeReady, setRouteReady] = useState(false);
  const [cloudDraftError, setCloudDraftError] = useState<ServiceMessage | null>(null);
  const [cloudDraftLoading, setCloudDraftLoading] = useState(false);
  const initialRoute = useRef({
    pathname: typeof window === 'undefined' ? '/home' : window.location.pathname,
    search: typeof window === 'undefined' ? '' : readRouteSearch(window.location, window.history.state),
  });
  const replaceRoute = useRef(true);
  const { mountAssistant, mountPreview } = useAppGlobalModals();

  const {
    currentView,
    previousView,
    setCurrentView,
    backFromSettings,
  } = useAppStore(
    useShallow((s) => ({
      currentView: s.currentView,
      previousView: s.previousView,
      setCurrentView: s.setCurrentView,
      backFromSettings: s.backFromSettings,
    })),
  );
  const { authenticated, user, enterpriseMode } = useAuthSession();
  const mustChangePwd = Boolean(authenticated && user?.mustChangePwd);
  useEffect(() => {
    if (enterpriseMode && locale !== 'zh-CN') {
      void setLocale('zh-CN');
    }
  }, [enterpriseMode, locale, setLocale]);
  const canUseCustomSettings = !user || user.canUseCustomApiKey !== false;
  const openAccountUsage = useCallback(() => openAccountCenterModal('usage'), []);
  const handleOpenWorkspaceSettings = useCallback((section?: string) => {
    if (enterpriseMode) {
      if (user?.role === 'admin' && typeof window !== 'undefined') {
        window.location.assign(resolveManageAiSettingsUrl(section));
      } else {
        openAccountCenterModal('usage');
      }
      return;
    }
    if (canUseCustomSettings) {
      queueSettingsSection(section || 'api');
      useAppStore.getState().navigateToSettings();
    } else {
      openAccountCenterModal('usage');
    }
  }, [enterpriseMode, user?.role, canUseCustomSettings]);

  useEffect(() => {
    if (currentView !== 'settings') return;
    if (enterpriseMode) {
      if (user?.role === 'admin' && typeof window !== 'undefined') {
        window.location.replace(resolveManageAiSettingsUrl());
      } else if (user) {
        backFromSettings();
        openAccountCenterModal('usage');
      }
      return;
    }
    if (user && !canUseCustomSettings) {
      backFromSettings();
      openAccountCenterModal('usage');
    }
  }, [currentView, enterpriseMode, user, canUseCustomSettings, backFromSettings]);
  useEffect(() => {
    const open = () => openEcommerceCanvas();
    window.addEventListener(OPEN_ECOMMERCE_CANVAS_EVENT, open);
    return () => window.removeEventListener(OPEN_ECOMMERCE_CANVAS_EVENT, open);
  }, []);
  const navigateAssetTab = useCallback((tab: AssetWorkspaceTab) => {
    const view = tab === 'media' ? 'asset_library' : 'assets';
    setAssetTab(tab);
    setLibraryTab(tab === 'canvas' ? 'canvas' : 'media');
    setCurrentView(view);
  }, [setCurrentView]);
  const openAssetWorkspace = useCallback(() => navigateAssetTab(assetTab), [navigateAssetTab, assetTab]);
  useEffect(() => {
    const restoreRoute = (event: PopStateEvent) => {
      setRouteReady(false);
      replaceRoute.current = true;
      const nextSearch = readRouteSearch(window.location, event.state);
      initialRoute.current = {
        pathname: window.location.pathname,
        search: nextSearch,
      };
      const resolved = parseViewFromLocation(window.location.pathname, nextSearch);
      const nextLibTab = parseAssetLibraryTab(nextSearch);
      setLibraryTab(nextLibTab);
      if (resolved === 'asset_library') setAssetTab('media');
      else if (resolved === 'assets') setAssetTab(nextLibTab === 'canvas' ? 'canvas' : 'history');
      setRouteRevision(value => value + 1);
    };
    window.addEventListener('popstate', restoreRoute);
    return () => window.removeEventListener('popstate', restoreRoute);
  }, []);
  const pageView = currentView === 'settings' ? (previousView && previousView !== 'settings' ? previousView : 'home') : currentView;
  const density = useViewportDensity();
  const { ref: mainContentRef } = useCompactLayout();
  usePerformanceMode();

  usePreventBrowserFileOpen();

  // 桌面原生全局快捷键 (Cmd/Ctrl + 1~4, Cmd/Ctrl + , Cmd/Ctrl + N, Cmd/Ctrl + Enter)
  useDesktopShortcuts({
    onOpenSettings: handleOpenWorkspaceSettings,
    onNavigateAssets: openAssetWorkspace,
  });

  useWorkspaceBootstrap();

  // URL 同步 currentView / currentStep
  useEffect(() => {
    if (typeof window === 'undefined') return;
    const { pathname, search } = initialRoute.current;
    const params = new URLSearchParams(search);
    const rawView = params.get('view');
    const cloudDraft = params.get('cloudDraft');
    const resolvedView = parseViewFromLocation(pathname, search);
    setCloudDraftError(null);
    setCloudDraftLoading(false);
    if ((rawView === 'canvas' || resolvedView === 'canvas') && cloudDraft !== null) {
      const controller = new AbortController();
      setCloudDraftLoading(true);
      const open = () => {
        void openCloudDraft(cloudDraft, controller.signal).then(id => {
          if (controller.signal.aborted) return;
          useCanvasStore.getState().selectProject(id);
          setHomeMode('canvas');
          applyHydratedRouteView('canvas');
          setRouteReady(true);
        }).catch((error: unknown) => {
          if (!controller.signal.aborted) setCloudDraftError(describeServiceError(error, 'app.draftError'));
        }).finally(() => {
          if (!controller.signal.aborted) setCloudDraftLoading(false);
        });
      };
      const unsubscribe = !useCanvasStore.persist.hasHydrated() ? useCanvasStore.persist.onFinishHydration(open) : undefined;
      if (!unsubscribe) open();
      return () => { controller.abort(); unsubscribe?.(); };
    }
    if (rawView === 'video_sales') {
      setHomeMode('canvas');
      setCurrentView('home');
      setRouteReady(true);
      return;
    }
    if (rawView === 'workshop' || rawView === 'buyer_show') {
      const openWorkshop = () => { openEcommerceCanvas(true); setRouteReady(true); };
      if (!useCanvasStore.persist.hasHydrated()) return useCanvasStore.persist.onFinishHydration(openWorkshop);
      openWorkshop();
      return;
    }
    if (resolvedView === 'home') setHomeMode(params.get('mode') === 'canvas' ? 'canvas' : 'generate');
    const project = params.get('project');
    if (resolvedView === 'canvas') {
      const openCanvasRoute = () => {
        const store = useCanvasStore.getState();
        const selected = store.projects.find(item => item.id === project);
        store.selectProject(selected?.id ?? null);
        setHomeMode('canvas');
        applyHydratedRouteView(selected ? 'canvas' : 'home');
        setRouteReady(true);
      };
      if (!useCanvasStore.persist.hasHydrated()) return useCanvasStore.persist.onFinishHydration(openCanvasRoute);
      openCanvasRoute();
      return;
    }
    if (resolvedView === 'generate') {
      const targetSession = params.get('session');
      if (targetSession && useAppStore.getState().sessions.some((s) => s.id === targetSession)) {
        useAppStore.getState().switchSession(targetSession);
      }
    }
    setCurrentView(resolvedView);
    setRouteReady(true);
  }, [setCurrentView, routeRevision]);

  const activeCanvasProjectId = useCanvasStore((s) => s.activeProjectId);
  useEffect(() => {
    if (routeReady && currentView === 'canvas' && !activeCanvasProjectId) {
      setHomeMode('canvas');
      setCurrentView('home');
    }
  }, [routeReady, currentView, activeCanvasProjectId, setCurrentView]);
  useEffect(() => {
    if (pendingMedia && (currentView !== 'canvas' || activeCanvasProjectId !== pendingMedia.projectId)) setPendingMedia(null);
  }, [pendingMedia,currentView,activeCanvasProjectId]);
  const isCanvasFullscreen = currentView === 'canvas' && !!activeCanvasProjectId;
  const isDedicatedFullscreen = isCanvasFullscreen;

  const activeSessionId = useAppStore((s) => s.currentSessionId);
  useEffect(() => {
    if (typeof window === 'undefined' || !routeReady) return;
    const extra: Record<string, string> = {};
    if (currentView === 'assets' && libraryTab === 'canvas') extra.tab = 'canvas';
    else if (currentView === 'canvas' && activeCanvasProjectId) extra.project = activeCanvasProjectId;
    else if (currentView === 'home' && homeMode === 'canvas') extra.mode = 'canvas';
    else if (currentView === 'generate' && activeSessionId) extra.session = activeSessionId;
    syncViewToHistory(currentView, extra, replaceRoute.current);
    replaceRoute.current = false;
  }, [routeReady, currentView, activeCanvasProjectId, libraryTab, homeMode, activeSessionId]);

  useCloseAssistantOutsideCanvas(currentView);

  const returnToCreativeHome = () => {
    setHomeMode('generate');
    setCurrentView('home');
    useCanvasStore.getState().selectProject(null);
  };


  if (cloudDraftLoading) return <CanvasLoadingSurface />;
  if (cloudDraftError) return (
    <ErrorNotice issue={cloudDraftError} size="page" className="min-h-dvh" />
  );

  return (
    <GeneratingEffectsProvider>
    <GenerationEngineHost />
    <div className="h-screen w-screen bg-[#f8fafc] dark:bg-[#121214] text-slate-900 dark:text-[#EDEDED] flex flex-col overflow-hidden selection:bg-blue-100 dark:selection:bg-indigo-900 selection:text-blue-900 dark:selection:text-indigo-200" data-density={density}>
      {/* 仅单机独立模式下使用本地设置面板；融合企业模式已统一整合至管理中台 */}
      {currentView === 'settings' && !enterpriseMode && canUseCustomSettings && (
        <Suspense fallback={null}>
          <AppErrorBoundary title={t('app.settingsError')}>
            <SettingsWorkspaceView onBack={backFromSettings} />
          </AppErrorBoundary>
        </Suspense>
      )}
        <div className="flex-1 min-w-0 flex overflow-hidden relative">
          {!isDedicatedFullscreen && (
            <AppSidebar
              currentView={currentView}
              onNavigateHub={() => { setHomeMode('generate'); setCurrentView('home'); }}
              onNavigateCanvas={() => { setHomeMode('canvas'); setCurrentView('home'); }}
              canvasHomeActive={currentView === 'home' && homeMode === 'canvas'}
              onNavigateAssets={openAssetWorkspace}
              onNavigateSkills={() => setCurrentView('skills')}
              onOpenSettings={openAccountUsage}
              onOpenSession={(id) => {
                useAppStore.getState().setQuickGenMode('agent');
                useAppStore.getState().switchSession(id);
                setCurrentView('generate');
              }}
              onCreateConversation={() => {
                useAppStore.getState().setQuickGenMode('agent');
                useAppStore.getState().createSession();
                setCurrentView('generate');
              }}
            />
          )}

          <div ref={mainContentRef} className="flex-1 min-w-0 flex flex-col h-full overflow-hidden group/main relative z-10 bg-transparent">
            {!isDedicatedFullscreen && (
              <WorkspaceTopBar
                currentView={currentView}
                homeMode={homeMode}
                onOpenSettings={handleOpenWorkspaceSettings}
                onNavigateHub={() => { setHomeMode('generate'); setCurrentView('home'); }}
                onNavigateCanvas={() => { setHomeMode('canvas'); setCurrentView('home'); }}
                onNavigateSkills={() => setCurrentView('skills')}
                onNavigateAssets={openAssetWorkspace}
                onOpenSession={(id) => {
                  useAppStore.getState().setQuickGenMode('agent');
                  useAppStore.getState().switchSession(id);
                  setCurrentView('generate');
                }}
                onCreateConversation={() => {
                  useAppStore.getState().setQuickGenMode('agent');
                  useAppStore.getState().createSession();
                  setCurrentView('generate');
                }}
              />
            )}
            <main className="flex-1 min-w-0 overflow-hidden flex flex-col relative z-10 bg-transparent">
              <Suspense fallback={pageView === 'canvas' ? <CanvasLoadingSurface /> :
                <div className="flex-1 flex flex-col items-center justify-center gap-2 text-slate-400 text-sm">
                  <div className="w-6 h-6 border-2 border-slate-300 border-t-indigo-600 rounded-full animate-spin" />
                  <span>{t('generate.workspaceLoading')}</span>
                </div>
              }>
                <ViewKeepAlivePanel view="home" currentView={pageView}>
                  <AppErrorBoundary title={t('app.homeError')}>
                    <HomePage
                      homeMode={homeMode} setHomeMode={setHomeMode}
                      recentProjects={<CanvasRecentProjects variant="recent" onOpenAll={() => navigateAssetTab('canvas')} onEnterCanvas={() => setCurrentView('canvas')} />}
                    />
                  </AppErrorBoundary>
                </ViewKeepAlivePanel>

                <ViewKeepAlivePanel view="generate" currentView={pageView}>
                  <AppErrorBoundary title={t('app.generationError')}>
                    <GenerateWorkspace
                      onOpenSettings={openAccountUsage}
                    />
                  </AppErrorBoundary>
                </ViewKeepAlivePanel>

                <ViewKeepAlivePanel view="assets" currentView={pageView === 'asset_library' ? 'assets' : pageView}>
                  <AppErrorBoundary title={t(pageView === 'asset_library' ? 'app.assetsError' : 'app.historyError')}>
                    <AssetWorkspace
                      tab={pageView === 'asset_library' ? 'media' : libraryTab === 'canvas' ? 'canvas' : 'history'}
                      onTabChange={navigateAssetTab}
                      onEnterCanvas={() => setCurrentView('canvas')}
                      onOpenHome={returnToCreativeHome}
                    >
                      <AssetCenterWithCanvas />
                    </AssetWorkspace>
                  </AppErrorBoundary>
                </ViewKeepAlivePanel>

                <ViewKeepAlivePanel view="canvas" currentView={pageView}>
                  <AppErrorBoundary title={t('app.canvasError')}>
                    <CanvasWorkspaceView onHome={returnToCreativeHome} onOpenProjects={() => navigateAssetTab('canvas')} />
                  </AppErrorBoundary>
                </ViewKeepAlivePanel>

                <ViewKeepAlivePanel view="skills" currentView={pageView}>
                  <AppErrorBoundary title={t('app.skillsError')}>
                    <SkillsWorkspaceView onApplyWorkshopSkill={(skill, brief, referenceImages) =>
                      openEcommerceCanvas(false, { skill, brief, referenceImages })
                    } />
                  </AppErrorBoundary>
                </ViewKeepAlivePanel>


              </Suspense>
            </main>
          </div>
        </div>

      <Suspense fallback={null}>
        {mountPreview && <ImageLightboxModal />}
      </Suspense>

      <GlobalContextMenu canKeepHomeComposer={currentView === 'home' && homeMode === 'generate'} />
      <Suspense fallback={null}>
        <ProjectDeliveryModal />
      </Suspense>
      <UsageStorageNotice />
      <ConfirmDialogHost />

      {isCanvasFullscreen && activeCanvasProjectId && <CanvasMediaLibraryHost key={activeCanvasProjectId} projectId={activeCanvasProjectId} pending={pendingMedia} onDelivered={setPendingMedia}/>}
      <AgentDocumentHost />
      <Suspense fallback={null}>
        {currentView === 'canvas' && mountAssistant && <AppErrorBoundary
          title={t('app.assistantError')}
          size="inline"
        >
          <AIAssistantDrawer />
        </AppErrorBoundary>}
      </Suspense>
      {mustChangePwd && (
        <Suspense fallback={null}>
          <AccountCenterModal open initialTab="security" onClose={NOOP} />
        </Suspense>
      )}


    </div>
    </GeneratingEffectsProvider>
  );
}
