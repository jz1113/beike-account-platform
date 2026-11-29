import { CloseOutlined, MessageOutlined } from '@ant-design/icons';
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
import { useDraggableWorkspaceTabs } from './useDraggableWorkspaceTabs';

export {
  clampDragOffsetX,
  computeDragSwapTarget,
  reorderWorkspaceTabs,
} from './useDraggableWorkspaceTabs';

type UnifiedTabIconKey =
  | 'create'
  | 'canvas'
  | 'skills'
  | 'assets'
  | 'chat'
  | 'workplace'
  | 'quark'
  | 'meituan'
  | 'jd'
  | 'suppliers'
  | 'rules'
  | 'agi'
  | 'api'
  | 'admin';

interface UnifiedWorkspaceTab {
  id: string;
  surface: 'creator' | 'manage';
  title: string;
  href: string;
  managePath?: string;
  iconKey?: UnifiedTabIconKey;
}

interface RouteMeta {
  title: string;
  iconKey?: UnifiedTabIconKey;
}

const WORKPLACE_PATH = '/dashboard/workplace';

/** 将存储的管理端标签路径归一化为 Umi 内部相对路径（剥离冗余 `/manage` 前缀，防双拼 `/manage/manage`）。 */
export function resolveInternalManageRoute(href: string): string {
  const trimmed = href.trim();
  if (!trimmed) return WORKPLACE_PATH;
  const normalized = trimmed.startsWith('/') ? trimmed : `/${trimmed}`;
  if (normalized === '/manage' || normalized === '/manage/') {
    return WORKPLACE_PATH;
  }
  return normalized.startsWith('/manage/')
    ? normalized.slice('/manage'.length)
    : normalized;
}
const UNIFIED_TABS_PREFIX = 'beike_unified_tabs_v1_';
const LEGACY_TABS_PREFIX = 'beike_chrome_tabs_';
const CLEAR_TABS_EVENT = 'beike:workspace-tabs-clear';

export function clearWorkspaceTabsStorage(): void {
  if (typeof window === 'undefined') return;
  for (const store of [window.sessionStorage, window.localStorage]) {
    try {
      const keys: string[] = [];
      for (let i = 0; i < store.length; i += 1) {
        const key = store.key(i);
        if (
          key?.startsWith(UNIFIED_TABS_PREFIX) ||
          key?.startsWith(LEGACY_TABS_PREFIX)
        ) {
          keys.push(key);
        }
      }
      for (const key of keys) {
        store.removeItem(key);
      }
    } catch {
      // 忽略隐私模式异常
    }
  }
  window.dispatchEvent(new Event(CLEAR_TABS_EVENT));
}

const ROUTE_TAB_META: Record<string, RouteMeta> = {
  '/dashboard/workplace': { title: '工作台', iconKey: 'workplace' },
  '/ali/quark/accounts': { title: '账号提报', iconKey: 'quark' },
  '/ali/quark/review': { title: '终审工作台', iconKey: 'quark' },
  '/ali/quark/distribution': { title: '客户评级校准', iconKey: 'quark' },
  '/ali/quark/auth': { title: '夸克授权', iconKey: 'quark' },
  '/ali/quark/highvalue': { title: '高价值账号', iconKey: 'quark' },
  '/meituan/novel/books': { title: '书籍管理', iconKey: 'meituan' },
  '/meituan/novel/chapters': { title: '卷与章节', iconKey: 'meituan' },
  '/meituan/novel/reader': { title: '在线阅读', iconKey: 'meituan' },
  '/jd/graphic': { title: '京东图文', iconKey: 'jd' },
  '/jd/graphic/audit': { title: '图文质检', iconKey: 'jd' },
  '/jd/video': { title: '京东视频', iconKey: 'jd' },
  '/jd/video/audit': { title: '视频质检', iconKey: 'jd' },
  '/suppliers/orgs': { title: '合作机构', iconKey: 'suppliers' },
  '/suppliers/members': { title: '人员账号', iconKey: 'suppliers' },
  '/rules/config': { title: '规则与模板', iconKey: 'rules' },
  '/rules/databank': { title: '数据底库', iconKey: 'rules' },
  '/datacenter/skills': { title: 'Skill总控', iconKey: 'agi' },
  '/datacenter/materials': { title: 'AI知识库', iconKey: 'agi' },
  '/datacenter/projects': { title: '项目AI配置', iconKey: 'agi' },
  '/tech/ai': { title: '渠道与密钥', iconKey: 'api' },
  '/tech/ai/channels': { title: '渠道与密钥', iconKey: 'api' },
  '/tech/ai/models': { title: '模型与定价', iconKey: 'api' },
  '/tech/ai/projects': { title: '项目AI配置', iconKey: 'api' },
  '/tech/ai/keys': { title: '算力卡密', iconKey: 'api' },
  '/tech/platform': { title: '平台接口', iconKey: 'api' },
  '/admin/users': { title: '部门与账号', iconKey: 'admin' },
  '/admin/logs': { title: '操作日志', iconKey: 'admin' },
  '/admin/settings': { title: '注册与邮件设置', iconKey: 'admin' },
};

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

/**
 * 统一标签页缓存的用户 key 提取（与创作端 CreatorWorkspaceTabs.resolveTabUserKey 保持同一优先级）：
 * aigcUserId(>0) → userid → id，并剥离企业前缀 ent_ / ent_u_，保证同一账号跨端共享标签页缓存。
 */
export function resolveTabUserKey(
  user:
    | {
        aigcUserId?: number | string | null;
        userid?: number | string | null;
        id?: number | string | null;
      }
    | null
    | undefined,
): string {
  if (!user) return '';
  const aigcUserId = Number(user.aigcUserId);
  if (Number.isFinite(aigcUserId) && aigcUserId > 0) return String(aigcUserId);
  const raw = String(user.userid ?? user.id ?? '').trim();
  return raw.replace(/^ent_(?:u_)?/, '');
}

function readStoredTabs(storageKey: string): UnifiedWorkspaceTab[] {
  if (!storageKey || typeof window === 'undefined') return [];
  try {
    const raw = window.sessionStorage.getItem(storageKey);
    if (!raw) return [];
    const parsed = JSON.parse(raw);
    if (!Array.isArray(parsed)) return [];
    return parsed.filter(
      (it): it is UnifiedWorkspaceTab =>
        Boolean(it?.id && it?.title && it?.href) &&
        (it.surface === 'creator' ||
          (Boolean(it.managePath) && Boolean(ROUTE_TAB_META[it.managePath]))),
    );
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
  const location = useLocation();
  const { initialState } = useModel('@@initialState');
  const cu = initialState?.currentUser as
    | (API.CurrentUser & {
        role?: string;
        bizLine?: string;
        orgId?: number;
        aigcUserId?: number | string;
        id?: number | string;
      })
    | undefined;
  const isSupplier = Boolean(
    cu &&
      cu.role !== 'admin' &&
      (cu.bizLine === 'quark_supplier' || Number(cu.orgId || 0) > 1),
  );
  const userId = resolveTabUserKey(cu);
  const storageKey = userId ? `${UNIFIED_TABS_PREFIX}${userId}` : '';

  const [tabs, setTabs] = useState<UnifiedWorkspaceTab[]>([]);
  const loadedKeyRef = useRef<string>('');
  const didInitialScrollRef = useRef(false);
  const activeTabRef = useRef<HTMLDivElement | null>(null);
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
      loadedKeyRef.current = '';
      setTabs([]);
    };
    const handlePageShow = (event: PageTransitionEvent) => {
      if (!event.persisted || !storageKey) return;
      loadedKeyRef.current = storageKey;
      setTabs(readStoredTabs(storageKey));
    };
    window.addEventListener(CLEAR_TABS_EVENT, handleClear);
    window.addEventListener('pageshow', handlePageShow);
    return () => {
      window.removeEventListener(CLEAR_TABS_EVENT, handleClear);
      window.removeEventListener('pageshow', handlePageShow);
    };
  }, [storageKey]);

  useEffect(() => {
    if (!storageKey) {
      loadedKeyRef.current = '';
      setTabs([]);
      return;
    }
    const stored = readStoredTabs(storageKey);
    loadedKeyRef.current = storageKey;
    const meta = ROUTE_TAB_META[normalizedPath];
    const tabId = `manage:${normalizedPath}`;
    if (meta && !stored.some((t) => t.id === tabId)) {
      stored.push({
        id: tabId,
        surface: 'manage',
        title: resolveTabTitle(normalizedPath, meta.title, isSupplier),
        href: `${normalizedPath}${location.search || ''}`,
        managePath: normalizedPath,
        iconKey: meta.iconKey,
      });
    }
    setTabs(stored);
  }, [storageKey, isSupplier]);

  useEffect(() => {
    if (!storageKey || loadedKeyRef.current !== storageKey) return;
    const meta = ROUTE_TAB_META[normalizedPath];
    if (!meta) return;

    const tabId = `manage:${normalizedPath}`;
    const resolvedTitle = resolveTabTitle(
      normalizedPath,
      meta.title,
      isSupplier,
    );
    const nextHref = `${normalizedPath}${location.search || ''}`;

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
  }, [normalizedPath, location.search, storageKey, isSupplier]);

  useEffect(() => {
    if (!storageKey || loadedKeyRef.current !== storageKey) return;
    try {
      sessionStorage.setItem(storageKey, JSON.stringify(tabs));
    } catch {
      // 忽略隐私模式配额异常
    }
  }, [tabs, storageKey]);

  useEffect(() => {
    const el = activeTabRef.current;
    if (!el) return;
    const isInitial = !didInitialScrollRef.current;
    didInitialScrollRef.current = true;
    el.scrollIntoView({
      behavior: isInitial ? 'instant' : 'smooth',
      block: 'nearest',
      inline: 'nearest',
    });
  }, [normalizedPath, tabs.length]);

  if (!userId || normalizedPath.startsWith('/user/')) {
    return null;
  }

  const navigateToTab = (tab: UnifiedWorkspaceTab) => {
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
        {tabs.map((item, idx) => {
          const active =
            item.surface === 'manage' && normalizedPath === item.managePath;
          const nextTab = idx + 1 < tabs.length ? tabs[idx + 1] : undefined;
          const nextActive = Boolean(
            nextTab &&
              nextTab.surface === 'manage' &&
              normalizedPath === nextTab.managePath,
          );
          const isDragging = draggingId === item.id;
          const isSettling = settlingId === item.id;
          const icon = renderUnifiedTabIcon(item.iconKey);

          return (
            <div
              key={item.id}
              ref={active ? activeTabRef : null}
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
                <span className="beike-chrome-tab-title">{item.title}</span>
              </button>
              <button
                type="button"
                data-tab-close="true"
                className="beike-chrome-tab-close"
                aria-label={`关闭 ${item.title}`}
                onClick={() => handleCloseTab(item)}
              >
                <CloseOutlined />
              </button>
            </div>
          );
        })}
      </div>
    </nav>
  );
};

export default WorkspaceTabs;
