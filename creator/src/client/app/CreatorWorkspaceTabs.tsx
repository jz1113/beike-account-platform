import { canonicalManageHref } from '@shared/domain/shell/manageNavigation';
import { restoreWorkspaceTabs, type UnifiedTabIconKey, type UnifiedWorkspaceTab } from '@shared/domain/shell/workspaceTabs';
import {
  useEffect,
  useLayoutEffect,
  useMemo,
  useRef,
  useState,
  type ReactNode,
} from 'react';
import { FileText, X } from 'lucide-react';
import { resolveAigcManageBaseUrl, resolveSessionUserKey } from '@client/shared/api/authClient';
import { useAuthSession } from '@client/shared/hooks/useAuthSession';
import { useAppStore } from '@client/store';
import { isSessionDeleted, loadGenerationTombstones } from '@client/store/persist/generationArchive';
import { subscribeDrawingDeletions } from '@client/store/persist/generation';
import type { AppView } from '@client/store/appView';
import { useDraggableWorkspaceTabs } from './useDraggableWorkspaceTabs';
import {
  AdminShieldIcon,
  AgiCpuIcon,
  ApiPlugIcon,
  AssetsFolderIcon,
  CanvasNodesIcon,
  ChatSessionIcon,
  CreateStarIcon,
  RulesSlidersIcon,
  SkillWandIcon,
  SupplierBuildingIcon,
  WorkplaceGridIcon,
} from './UnifiedSidebarIcons';
import './workspaceChromeTabs.css';

export const UNIFIED_TABS_PREFIX = 'beike_unified_tabs_v1_';
const LEGACY_TABS_PREFIX = 'beike_chrome_tabs_';
export const CLEAR_TABS_EVENT = 'beike:workspace-tabs-clear';

export function clearUnifiedTabsStorage(): void {
  if (typeof window === 'undefined') return;
  for (const store of [window.sessionStorage, window.localStorage]) {
    try {
      const keys: string[] = [];
      for (let i = 0; i < store.length; i += 1) {
        const key = store.key(i);
        if (key?.startsWith(UNIFIED_TABS_PREFIX) || key?.startsWith(LEGACY_TABS_PREFIX)) {
          keys.push(key);
        }
      }
      for (const key of keys) store.removeItem(key);
    } catch {
      /* 忽略隐私模式异常 */
    }
  }
  window.dispatchEvent(new Event(CLEAR_TABS_EVENT));
}

/** 将管理端标签页 href 规范化为带 `/manage` 前缀的可直达 URL（防缺失或重复拼接）。 */
export function resolveManageTabUrl(
  href: string,
  baseUrl = resolveAigcManageBaseUrl(),
): string {
  return `${baseUrl}/manage${canonicalManageHref(href)}`;
}

function readStoredTabs(storageKey: string): UnifiedWorkspaceTab[] {
  if (!storageKey || typeof window === 'undefined') return [];
  try {
    const raw = window.sessionStorage.getItem(storageKey);
    if (!raw) return [];
    return restoreWorkspaceTabs(JSON.parse(raw), window.location.origin);
  } catch {
    return [];
  }
}

function saveStoredTabs(storageKey: string, tabs: UnifiedWorkspaceTab[]): void {
  if (!storageKey || typeof window === 'undefined') return;
  try {
    window.sessionStorage.setItem(storageKey, JSON.stringify(tabs));
  } catch {
    /* 存储受限时继续使用当前标签。 */
  }
}

function removeDeletedSessionTabs(tabs: UnifiedWorkspaceTab[]): UnifiedWorkspaceTab[] {
  // 明确的删除记录与会话水合分开处理，未载入的历史和管理标签不会误删。
  const remaining = tabs.filter((tab) => !isSessionDeleted(tab.sessionId));
  return remaining.length === tabs.length ? tabs : remaining;
}

function renderTabIcon(iconKey?: UnifiedTabIconKey): ReactNode {
  if (iconKey === 'quark') return <img src="/brands/quark.png" alt="" className="h-[16px] w-[16px] rounded-[4px] object-contain" />;
  if (iconKey === 'meituan') return <img src="/brands/meituan.svg" alt="" className="h-[16px] w-[16px] rounded-[4px] object-contain" />;
  if (iconKey === 'jd') return <img src="/brands/jd.png" alt="" className="h-[16px] w-[16px] rounded-[4px] object-contain" />;
  if (iconKey === 'create') return <CreateStarIcon className="h-[16px] w-[16px] shrink-0" />;
  if (iconKey === 'canvas') return <CanvasNodesIcon className="h-[16px] w-[16px] shrink-0" />;
  if (iconKey === 'skills') return <SkillWandIcon className="h-[16px] w-[16px] shrink-0" />;
  if (iconKey === 'assets') return <AssetsFolderIcon className="h-[16px] w-[16px] shrink-0" />;
  if (iconKey === 'chat') return <ChatSessionIcon className="h-[15px] w-[15px] shrink-0" />;
  if (iconKey === 'workplace') return <WorkplaceGridIcon className="h-[16px] w-[16px] shrink-0" />;
  if (iconKey === 'suppliers') return <SupplierBuildingIcon className="h-[16px] w-[16px] shrink-0" />;
  if (iconKey === 'rules') return <RulesSlidersIcon className="h-[16px] w-[16px] shrink-0" />;
  if (iconKey === 'agi') return <AgiCpuIcon className="h-[16px] w-[16px] shrink-0" />;
  if (iconKey === 'api') return <ApiPlugIcon className="h-[16px] w-[16px] shrink-0" />;
  if (iconKey === 'admin') return <AdminShieldIcon className="h-[16px] w-[16px] shrink-0" />;
  return <FileText className="h-[16px] w-[16px] shrink-0 opacity-70" strokeWidth={1.8} />;
}

function deriveCurrentTab(
  currentView: AppView,
  homeMode: 'generate' | 'canvas',
  sessionId: string | null,
  sessionTitle: string | undefined,
  forceCreateTab: boolean,
): UnifiedWorkspaceTab | null {
  if (currentView === 'canvas' || (currentView === 'home' && homeMode === 'canvas')) {
    return { id: 'creator:canvas', surface: 'creator', title: '无限画布', href: '/canvas', creatorView: currentView, homeMode: 'canvas', iconKey: 'canvas' };
  }
  if (currentView === 'skills') {
    return { id: 'creator:skills', surface: 'creator', title: 'Skill 技能', href: '/skills', creatorView: 'skills', iconKey: 'skills' };
  }
  if (currentView === 'assets' || currentView === 'asset_library') {
    return { id: 'creator:assets', surface: 'creator', title: '资产库', href: '/library', creatorView: 'assets', iconKey: 'assets' };
  }
  if (currentView === 'generate' && sessionId) {
    return {
      id: `chat:${sessionId}`,
      surface: 'creator',
      title: sessionTitle?.trim() || '创作对话',
      href: `/generate?session=${encodeURIComponent(sessionId)}`,
      creatorView: 'generate',
      sessionId,
      iconKey: 'chat',
    };
  }
  if (currentView === 'home' && forceCreateTab) {
    return { id: 'creator:create', surface: 'creator', title: 'AI创作', href: '/home?tab=1', creatorView: 'home', homeMode: 'generate', iconKey: 'create' };
  }
  return null;
}

/** 首帧同步判断创作工作台顶部是否需要渲染 Chrome 标签条，避免挂载后透明度与左边距突变。 */
export function hasInitialCreatorTabs(
  currentView: AppView,
  homeMode: 'generate' | 'canvas',
  user: {
    id?: string | number | null;
    userid?: string | number | null;
    aigcUserId?: number | string | null;
  } | null,
  authenticated: boolean,
): boolean {
  if (!authenticated) return false;
  if (currentView !== 'home' || homeMode !== 'generate') return true;
  if (typeof window !== 'undefined' && new URLSearchParams(window.location.search).get('tab') === '1') {
    return true;
  }
  const userKey = resolveSessionUserKey(user);
  if (!userKey) return false;
  return readStoredTabs(`${UNIFIED_TABS_PREFIX}${userKey}`).length > 0;
}

interface CreatorWorkspaceTabsProps {
  currentView: AppView;
  homeMode: 'generate' | 'canvas';
  onNavigateHub: () => void;
  onNavigateCanvas: () => void;
  onNavigateSkills: () => void;
  onNavigateAssets: () => void;
  onOpenSession: (id: string) => void;
  onTabsPresenceChange?: (hasTabs: boolean) => void;
}

export function CreatorWorkspaceTabs({
  currentView,
  homeMode,
  onNavigateHub,
  onNavigateCanvas,
  onNavigateSkills,
  onNavigateAssets,
  onOpenSession,
  onTabsPresenceChange,
}: CreatorWorkspaceTabsProps) {
  const { authenticated, user } = useAuthSession();
  const sessions = useAppStore((s) => s.sessions);
  const currentSessionId = useAppStore((s) => s.currentSessionId);
  const userKey = authenticated ? resolveSessionUserKey(user) : '';
  const storageKey = userKey ? `${UNIFIED_TABS_PREFIX}${userKey}` : '';

  const [tabs, setTabs] = useState<UnifiedWorkspaceTab[]>(() => readStoredTabs(storageKey));
  const loadedKeyRef = useRef(storageKey);
  const activeTabRef = useRef<HTMLDivElement>(null);
  const {
    scrollRef,
    draggingId,
    settlingId,
    handleTabPointerDown,
    consumeSuppressedClick,
  } = useDraggableWorkspaceTabs(tabs, setTabs);

  const activeSession = useMemo(
    () => (currentSessionId ? sessions.find((s) => s.id === currentSessionId) : undefined),
    [sessions, currentSessionId],
  );
  const explicitTabQuery = typeof window !== 'undefined' && new URLSearchParams(window.location.search).get('tab') === '1';

  useEffect(() => subscribeDrawingDeletions(() => {
    loadGenerationTombstones();
    setTabs(removeDeletedSessionTabs);
  }), []);

  useEffect(() => {
    const clear = () => {
      loadedKeyRef.current = '';
      setTabs([]);
    };
    const syncOnPageShow = (event: PageTransitionEvent) => {
      if (!event.persisted || !storageKey) return;
      loadedKeyRef.current = storageKey;
      setTabs(readStoredTabs(storageKey));
    };
    window.addEventListener(CLEAR_TABS_EVENT, clear);
    window.addEventListener('pageshow', syncOnPageShow);
    return () => {
      window.removeEventListener(CLEAR_TABS_EVENT, clear);
      window.removeEventListener('pageshow', syncOnPageShow);
    };
  }, [storageKey]);

  useEffect(() => {
    if (!storageKey) {
      loadedKeyRef.current = '';
      setTabs([]);
      return;
    }
    loadedKeyRef.current = storageKey;
    setTabs(readStoredTabs(storageKey));
  }, [storageKey]);

  useEffect(() => {
    if (!storageKey || loadedKeyRef.current !== storageKey) return;
    setTabs((prev) => {
      const candidate = deriveCurrentTab(
        currentView,
        homeMode,
        currentSessionId,
        activeSession?.title,
        explicitTabQuery || prev.length > 0,
      );
      const remaining = removeDeletedSessionTabs(prev);
      let changed = remaining !== prev;
      const synced = remaining.map((tab) => {
        if (tab.sessionId) {
          const match = sessions.find((s) => s.id === tab.sessionId);
          const nextTitle = match?.title?.trim() || tab.title;
          if (nextTitle !== tab.title) {
            changed = true;
            return { ...tab, title: nextTitle };
          }
        }
        return tab;
      });
      if (!candidate || isSessionDeleted(candidate.sessionId)) return changed ? synced : prev;
      const idx = synced.findIndex((t) => t.id === candidate.id);
      if (idx >= 0) {
        if (synced[idx].title === candidate.title && synced[idx].href === candidate.href) {
          return changed ? synced : prev;
        }
        const next = [...synced];
        next[idx] = { ...next[idx], ...candidate };
        return next;
      }
      return [...synced, candidate];
    });
  }, [storageKey, currentView, homeMode, currentSessionId, activeSession?.title, sessions, explicitTabQuery]);

  useEffect(() => {
    if (loadedKeyRef.current === storageKey) saveStoredTabs(storageKey, tabs);
  }, [tabs, storageKey]);

  const ssrFallbackTab = typeof window === 'undefined'
    ? deriveCurrentTab(currentView, homeMode, currentSessionId, activeSession?.title, false)
    : null;
  const displayTabs = tabs.length > 0 ? tabs.filter((tab) => tab.surface === 'creator') : (ssrFallbackTab ? [ssrFallbackTab] : []);
  const activeTab = deriveCurrentTab(currentView, homeMode, currentSessionId, activeSession?.title, true);
  const activeTabId = currentView === 'home' && homeMode === 'generate' && !displayTabs.some((t) => t.id === 'creator:create')
    ? ''
    : (activeTab?.id || '');
  const hasDisplayTabs = displayTabs.length > 0;

  useLayoutEffect(() => {
    onTabsPresenceChange?.(hasDisplayTabs);
  }, [hasDisplayTabs, onTabsPresenceChange]);

  useLayoutEffect(() => {
    const active = activeTabRef.current;
    const rail = scrollRef.current;
    if (!active || !rail) return;
    const reveal = (tab: Element) => {
      const tabBounds = tab.getBoundingClientRect();
      const railBounds = rail.getBoundingClientRect();
      if (tabBounds.left < railBounds.left) rail.scrollLeft += tabBounds.left - railBounds.left;
      else if (tabBounds.right > railBounds.right) rail.scrollLeft += tabBounds.right - railBounds.right;
    };
    reveal(active);
    const observer = new ResizeObserver(() => {
      const focused = document.activeElement?.closest('[data-workspace-tab-id]');
      reveal(focused && rail.contains(focused) ? focused : active);
    });
    observer.observe(rail);
    return () => observer.disconnect();
  }, [activeTabId, displayTabs.length, scrollRef]);

  const activateTab = (tab: UnifiedWorkspaceTab) => {
    if (tab.id === activeTabId) return;
    if (tab.surface === 'manage') {
      window.location.assign(resolveManageTabUrl(tab.href));
      return;
    }
    if (tab.sessionId) {
      onOpenSession(tab.sessionId);
      return;
    }
    if (tab.id === 'creator:canvas') onNavigateCanvas();
    else if (tab.id === 'creator:skills') onNavigateSkills();
    else if (tab.id === 'creator:assets') onNavigateAssets();
    else onNavigateHub();
  };

  const closeTab = (target: UnifiedWorkspaceTab) => {
    const idx = tabs.findIndex((t) => t.id === target.id);
    if (idx < 0) return;
    const next = tabs.filter((t) => t.id !== target.id);
    // 回退标签可能位于管理端，离开本页前完成关闭状态的写入。
    saveStoredTabs(storageKey, next);
    setTabs(next);
    if (target.id === activeTabId) {
      const fallback = next[idx] || next[idx - 1];
      if (fallback) activateTab(fallback);
      else onNavigateHub();
    }
  };

  return (
    <nav className="beike-chrome-strip flex-1" aria-label="已打开页面标签">
      <div
        ref={scrollRef}
        className={['beike-chrome-scroll', draggingId ? 'is-sorting' : ''].filter(Boolean).join(' ')}
      >
        {displayTabs.map((tab, idx) => {
          const active = tab.id === activeTabId;
          const nextActive = displayTabs[idx + 1]?.id === activeTabId;
          const isDragging = draggingId === tab.id;
          const isSettling = settlingId === tab.id;
          return (
            <div
              key={tab.id}
              ref={active ? activeTabRef : undefined}
              data-workspace-tab-id={tab.id}
              onDragStart={(e) => e.preventDefault()}
              onPointerDown={(e) => handleTabPointerDown(tab.id, e)}
              className={[
                'beike-chrome-tab',
                active ? 'is-active' : '',
                nextActive ? 'is-before-active' : '',
                isDragging ? 'is-dragging' : '',
                isSettling ? 'is-settling' : '',
              ].filter(Boolean).join(' ')}
            >
              <button
                type="button"
                onClick={() => {
                  if (consumeSuppressedClick()) return;
                  activateTab(tab);
                }}
                aria-current={active ? 'page' : undefined}
                className="beike-chrome-tab-main"
              >
                <span className="beike-chrome-tab-icon" aria-hidden="true">
                  {renderTabIcon(tab.iconKey)}
                </span>
                <span className="beike-chrome-tab-title" title={tab.title}>{tab.title}</span>
              </button>
              {tabs.length > 0 && (
                <button
                  type="button"
                  data-tab-close="true"
                  aria-label={`关闭 ${tab.title}`}
                  onClick={(e) => {
                    e.stopPropagation();
                    closeTab(tab);
                  }}
                  className="beike-chrome-tab-close"
                >
                  <X className="h-3 w-3" />
                </button>
              )}
            </div>
          );
        })}
      </div>
    </nav>
  );
}
