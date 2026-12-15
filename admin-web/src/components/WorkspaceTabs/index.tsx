import { CloseOutlined, MessageOutlined } from '@ant-design/icons';
import { canonicalManageHref } from '@shell/manageNavigation';
import {
  ROUTE_TAB_META,
  restoreWorkspaceTabs,
  type UnifiedTabIconKey,
  type UnifiedWorkspaceTab,
} from '@shell/workspaceTabs';
import { history, useLocation, useModel } from '@umijs/max';
import React, { useEffect, useMemo, useRef, useState } from 'react';
import { BrandLogo } from '@/components/BrandLogo';
import {
  AdminShieldIcon,
  AgiCpuIcon,
  ApiPlugIcon,
  AssetsFolderIcon,
  CanvasNodesIcon,
  CreateStarIcon,
  RulesSlidersIcon,
  SkillWandIcon,
  SupplierBuildingIcon,
  WorkplaceGridIcon,
} from '@/components/UnifiedNavIcons';
import { resolveUnifiedRootUrl } from '@/requestErrorConfig';
import { isExternalSupplier } from '@/utils/supplier';
import {
  CLEAR_TABS_EVENT,
  resolveTabUserKey,
  UNIFIED_TABS_PREFIX,
  writeWorkspaceTabs,
} from '@/utils/workspaceTabStorage';
import { useDraggableWorkspaceTabs } from './useDraggableWorkspaceTabs';

export {
  clampDragOffsetX,
  computeDragSwapTarget,
  reorderWorkspaceTabs,
} from './useDraggableWorkspaceTabs';

const WORKPLACE_PATH = '/';
export const resolveInternalManageRoute = canonicalManageHref;

function revealActiveTab(tab: HTMLDivElement | null) {
  const track = tab?.parentElement;
  if (!tab || !track) return;
  const reveal = (target: Element) => {
    const bounds = target.getBoundingClientRect();
    const viewport = track.getBoundingClientRect();
    if (bounds.left < viewport.left)
      track.scrollLeft += bounds.left - viewport.left;
    else if (bounds.right > viewport.right)
      track.scrollLeft += bounds.right - viewport.right;
  };
  reveal(tab);
  const observer = new ResizeObserver(() => {
    const focused = document.activeElement?.closest('[data-workspace-tab-id]');
    reveal(focused && track.contains(focused) ? focused : tab);
  });
  observer.observe(track);
  return () => observer.disconnect();
}

function renderUnifiedTabIcon(iconKey?: UnifiedTabIconKey): React.ReactNode {
  if (iconKey === 'quark') return <BrandLogo brand="quark" size={16} />;
  if (iconKey === 'meituan') return <BrandLogo brand="meituan" size={16} />;
  if (iconKey === 'jd') return <BrandLogo brand="jd" size={16} />;
  if (iconKey === 'create') return <CreateStarIcon size={16} />;
  if (iconKey === 'canvas') return <CanvasNodesIcon size={16} />;
  if (iconKey === 'skills') return <SkillWandIcon size={16} />;
  if (iconKey === 'assets') return <AssetsFolderIcon size={16} />;
  if (iconKey === 'chat') return <MessageOutlined style={{ fontSize: 15 }} />;
  if (iconKey === 'workplace') return <WorkplaceGridIcon size={16} />;
  if (iconKey === 'suppliers') return <SupplierBuildingIcon size={16} />;
  if (iconKey === 'rules') return <RulesSlidersIcon size={16} />;
  if (iconKey === 'agi') return <AgiCpuIcon size={16} />;
  if (iconKey === 'api') return <ApiPlugIcon size={16} />;
  if (iconKey === 'admin') return <AdminShieldIcon size={16} />;
  return null;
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

function resolveTabTitle(
  path: string,
  fallbackTitle: string,
  isSupplier: boolean,
): string {
  if (isSupplier) {
    if (path === '/suppliers/orgs') return '本机构与小组';
    if (path === '/suppliers/members') return '成员账号';
  }
  return fallbackTitle;
}

export const WorkspaceTabs: React.FC = () => {
  const { initialState } = useModel('@@initialState');
  const cu = initialState?.currentUser as
    | (API.CurrentUser & {
        role?: string;
        bizLine?: string;
        orgId?: number;
        aigcUserId?: number | string;
        id?: number | string;
        yuntuEnabled?: boolean;
      })
    | undefined;
  const isSupplier = isExternalSupplier(cu);
  const canUseCreator = cu?.yuntuEnabled !== false;
  const userId = resolveTabUserKey(cu);
  if (!userId) return null;
  return (
    <UserWorkspaceTabs
      key={userId}
      storageKey={`${UNIFIED_TABS_PREFIX}${userId}`}
      isSupplier={isSupplier}
      canUseCreator={canUseCreator}
    />
  );
};

function UserWorkspaceTabs({
  storageKey,
  isSupplier,
  canUseCreator,
}: {
  storageKey: string;
  isSupplier: boolean;
  canUseCreator: boolean;
}) {
  const location = useLocation();
  const [tabs, setTabs] = useState(() => {
    const stored = readStoredTabs(storageKey);
    return canUseCreator
      ? stored
      : stored.filter((tab) => tab.surface !== 'creator');
  });
  const cleared = useRef(false);
  const {
    scrollRef,
    draggingId,
    settlingId,
    handleTabPointerDown,
    consumeSuppressedClick,
  } = useDraggableWorkspaceTabs(tabs, setTabs);

  const normalizedPath = useMemo(() => {
    const p = location.pathname || '/';
    return p.length > 1 && p.endsWith('/') ? p.slice(0, -1) : p;
  }, [location.pathname]);

  useEffect(() => {
    const handleClear = () => {
      cleared.current = true;
      setTabs([]);
    };
    const handlePageShow = (event: PageTransitionEvent) => {
      if (!event.persisted || !storageKey) return;
      const stored = readStoredTabs(storageKey);
      setTabs(
        canUseCreator
          ? stored
          : stored.filter((tab) => tab.surface !== 'creator'),
      );
    };
    window.addEventListener(CLEAR_TABS_EVENT, handleClear);
    window.addEventListener('pageshow', handlePageShow);
    return () => {
      window.removeEventListener(CLEAR_TABS_EVENT, handleClear);
      window.removeEventListener('pageshow', handlePageShow);
    };
  }, [storageKey, canUseCreator]);

  useEffect(() => {
    if (canUseCreator) return;
    setTabs((prev) =>
      prev.some((tab) => tab.surface === 'creator')
        ? prev.filter((tab) => tab.surface !== 'creator')
        : prev,
    );
  }, [canUseCreator]);

  useEffect(() => {
    if (cleared.current) return;
    const meta = ROUTE_TAB_META[normalizedPath];
    if (!meta) return;

    const tabId = `manage:${normalizedPath}`;
    const resolvedTitle = resolveTabTitle(
      normalizedPath,
      meta.title,
      isSupplier,
    );
    const nextHref = `${normalizedPath}${location.search || ''}${location.hash || ''}`;

    setTabs((prev) => {
      const idx = prev.findIndex((t) => t.id === tabId);
      if (idx >= 0) {
        if (prev[idx].href === nextHref && prev[idx].title === resolvedTitle) {
          return prev;
        }
        const copy = [...prev];
        copy[idx] = {
          ...copy[idx],
          title: resolvedTitle,
          href: nextHref,
          iconKey: meta.iconKey,
        };
        return copy;
      }
      return [
        ...prev,
        {
          id: tabId,
          surface: 'manage',
          title: resolvedTitle,
          href: nextHref,
          managePath: normalizedPath,
          iconKey: meta.iconKey,
        },
      ];
    });
  }, [normalizedPath, location.search, location.hash, storageKey, isSupplier]);

  useEffect(() => {
    if (!cleared.current) writeWorkspaceTabs(storageKey, tabs);
  }, [tabs, storageKey]);

  if (normalizedPath.startsWith('/user/')) {
    return null;
  }

  const activeTabId = `manage:${normalizedPath}`;
  const manageTabs = tabs.filter((tab) => tab.surface === 'manage');
  const navigateToTab = (tab: UnifiedWorkspaceTab) => {
    if (tab.id === activeTabId) return;
    if (tab.surface === 'creator') {
      window.location.assign(resolveUnifiedRootUrl(tab.href));
      return;
    }
    history.push(resolveInternalManageRoute(tab.href));
  };

  const handleCloseTab = (target: UnifiedWorkspaceTab) => {
    const idx = tabs.findIndex((t) => t.id === target.id);
    if (idx < 0) return;
    const nextTabs = tabs.filter((t) => t.id !== target.id);
    setTabs(nextTabs);
    writeWorkspaceTabs(storageKey, nextTabs);

    if (target.surface === 'manage' && normalizedPath === target.managePath) {
      const fallback = nextTabs[idx] || nextTabs[idx - 1] || null;
      if (fallback) {
        navigateToTab(fallback);
      } else {
        history.push(WORKPLACE_PATH);
      }
    }
  };

  return (
    <nav className="beike-chrome-strip" aria-label="已打开页面标签">
      <div
        ref={scrollRef}
        className={['beike-chrome-scroll', draggingId ? 'is-sorting' : '']
          .filter(Boolean)
          .join(' ')}
      >
        {manageTabs.map((item, idx) => {
          const active = item.id === activeTabId;
          const nextActive = manageTabs[idx + 1]?.id === activeTabId;
          const isDragging = draggingId === item.id;
          const isSettling = settlingId === item.id;
          const icon = renderUnifiedTabIcon(item.iconKey);

          return (
            <div
              key={item.id}
              ref={active ? revealActiveTab : undefined}
              data-workspace-tab-id={item.id}
              onDragStart={(e) => e.preventDefault()}
              onPointerDown={(e) => handleTabPointerDown(item.id, e)}
              className={[
                'beike-chrome-tab',
                active ? 'is-active' : '',
                nextActive ? 'is-before-active' : '',
                isDragging ? 'is-dragging' : '',
                isSettling ? 'is-settling' : '',
              ]
                .filter(Boolean)
                .join(' ')}
            >
              <button
                type="button"
                className="beike-chrome-tab-main"
                aria-current={active ? 'page' : undefined}
                onClick={() => {
                  if (consumeSuppressedClick()) return;
                  navigateToTab(item);
                }}
              >
                {icon && (
                  <span className="beike-chrome-tab-icon" aria-hidden="true">
                    {icon}
                  </span>
                )}
                <span className="beike-chrome-tab-title" title={item.title}>
                  {item.title}
                </span>
              </button>
              {(manageTabs.length > 1 || item.managePath !== WORKPLACE_PATH) && (
                <button
                  type="button"
                  data-tab-close="true"
                  className="beike-chrome-tab-close"
                  aria-label={`关闭 ${item.title}`}
                  onClick={() => handleCloseTab(item)}
                >
                  <CloseOutlined />
                </button>
              )}
            </div>
          );
        })}
      </div>
    </nav>
  );
}

export default WorkspaceTabs;
