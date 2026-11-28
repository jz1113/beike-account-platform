import { CloseOutlined } from '@ant-design/icons';
import { history, useLocation, useModel } from '@umijs/max';
import React, { useEffect, useMemo, useRef, useState } from 'react';
import { BrandLogo } from '@/components/BrandLogo';

interface WorkspaceTabItem {
  path: string;
  title: string;
  search: string;
}

interface RouteMeta {
  title: string;
  icon?: React.ReactNode;
}

const WORKPLACE_PATH = '/dashboard/workplace';
const STORAGE_KEY_PREFIX = 'beike_chrome_tabs_';
const STORAGE_PREFIX = 'beike_chrome_tabs_v2_';
const CLEAR_TABS_EVENT = 'beike:workspace-tabs-clear';

export function clearWorkspaceTabsStorage(): void {
  if (typeof window === 'undefined') return;
  for (const store of [window.sessionStorage, window.localStorage]) {
    try {
      const keys: string[] = [];
      for (let i = 0; i < store.length; i += 1) {
        const key = store.key(i);
        if (key?.startsWith(STORAGE_KEY_PREFIX)) {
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
  '/ali/quark/accounts': {
    title: '账号提报',
    icon: <BrandLogo brand="quark" size={14} />,
  },
  '/ali/quark/review': {
    title: '终审工作台',
    icon: <BrandLogo brand="quark" size={14} />,
  },
  '/ali/quark/distribution': {
    title: '客户评级校准',
    icon: <BrandLogo brand="quark" size={14} />,
  },
  '/ali/quark/auth': {
    title: '夸克授权',
    icon: <BrandLogo brand="quark" size={14} />,
  },
  '/ali/quark/highvalue': {
    title: '高价值账号',
    icon: <BrandLogo brand="quark" size={14} />,
  },
  '/meituan/novel/books': {
    title: '书籍管理',
    icon: <BrandLogo brand="meituan" size={14} />,
  },
  '/meituan/novel/chapters': {
    title: '卷与章节',
    icon: <BrandLogo brand="meituan" size={14} />,
  },
  '/meituan/novel/reader': {
    title: '在线阅读',
    icon: <BrandLogo brand="meituan" size={14} />,
  },
  '/jd/graphic': {
    title: '京东图文',
    icon: <BrandLogo brand="jd" size={14} />,
  },
  '/jd/graphic/audit': {
    title: '图文质检',
    icon: <BrandLogo brand="jd" size={14} />,
  },
  '/jd/video': {
    title: '京东视频',
    icon: <BrandLogo brand="jd" size={14} />,
  },
  '/jd/video/audit': {
    title: '视频质检',
    icon: <BrandLogo brand="jd" size={14} />,
  },
  '/suppliers/orgs': {
    title: '合作机构',
  },
  '/suppliers/members': {
    title: '人员账号',
  },
  '/rules/config': {
    title: '规则与模板',
  },
  '/rules/databank': {
    title: '数据底库',
  },
  '/datacenter/skills': {
    title: 'Skill技能',
  },
  '/datacenter/materials': {
    title: 'AI数据库',
  },
  '/datacenter/projects': {
    title: '项目AI配置',
  },
  '/tech/ai': {
    title: 'AI接口',
  },
  '/tech/platform': {
    title: '平台接口',
  },
  '/admin/users': {
    title: '部门与账号',
  },
  '/admin/logs': {
    title: '操作日志',
  },
};

function readStoredTabs(storageKey: string): WorkspaceTabItem[] {
  if (!storageKey) return [];
  try {
    const raw = sessionStorage.getItem(storageKey);
    if (!raw) return [];
    const parsed = JSON.parse(raw);
    if (!Array.isArray(parsed)) return [];
    return parsed.filter(
      (it): it is WorkspaceTabItem =>
        Boolean(it?.path) && Boolean(ROUTE_TAB_META[it.path]),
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
      })
    | undefined;
  const isSupplier = Boolean(
    cu &&
      cu.role !== 'admin' &&
      (cu.bizLine === 'quark_supplier' || Number(cu.orgId || 0) > 1),
  );
  const userId = String(cu?.userid || '');
  const storageKey = userId ? `${STORAGE_PREFIX}${userId}` : '';

  const [tabs, setTabs] = useState<WorkspaceTabItem[]>([]);
  const loadedKeyRef = useRef<string>('');
  const activeTabRef = useRef<HTMLDivElement | null>(null);

  const normalizedPath = useMemo(() => {
    const p = location.pathname || '/';
    return p.length > 1 && p.endsWith('/') ? p.slice(0, -1) : p;
  }, [location.pathname]);

  useEffect(() => {
    const handleClear = () => {
      loadedKeyRef.current = '';
      setTabs([]);
    };
    window.addEventListener(CLEAR_TABS_EVENT, handleClear);
    return () => window.removeEventListener(CLEAR_TABS_EVENT, handleClear);
  }, []);

  // 账号切换或退出登录时，立即重建对应账号的标签列表，严防跨角色残留
  useEffect(() => {
    if (!storageKey) {
      loadedKeyRef.current = '';
      setTabs([]);
      return;
    }
    const stored = readStoredTabs(storageKey);
    loadedKeyRef.current = storageKey;
    const meta = ROUTE_TAB_META[normalizedPath];
    if (meta && !stored.some((t) => t.path === normalizedPath)) {
      stored.push({
        path: normalizedPath,
        title: resolveTabTitle(normalizedPath, meta.title, isSupplier),
        search: location.search || '',
      });
    }
    setTabs(stored);
  }, [storageKey, isSupplier]);

  // 路由变化时自动登记或刷新标签页参数（工作台不在顶栏生成标签）
  useEffect(() => {
    if (!storageKey || loadedKeyRef.current !== storageKey) return;
    const meta = ROUTE_TAB_META[normalizedPath];
    if (!meta) return;

    const resolvedTitle = resolveTabTitle(
      normalizedPath,
      meta.title,
      isSupplier,
    );
    setTabs((prev) => {
      const idx = prev.findIndex((t) => t.path === normalizedPath);
      const nextSearch = location.search || '';
      if (idx >= 0) {
        if (
          prev[idx].search === nextSearch &&
          prev[idx].title === resolvedTitle
        ) {
          return prev;
        }
        const copy = [...prev];
        copy[idx] = { ...copy[idx], title: resolvedTitle, search: nextSearch };
        return copy;
      }
      return [
        ...prev,
        {
          path: normalizedPath,
          title: resolvedTitle,
          search: nextSearch,
        },
      ];
    });
  }, [normalizedPath, location.search, storageKey, isSupplier]);

  // 持久化当前账号标签
  useEffect(() => {
    if (!storageKey || loadedKeyRef.current !== storageKey) return;
    try {
      sessionStorage.setItem(storageKey, JSON.stringify(tabs));
    } catch {
      // 忽略隐私模式配额异常
    }
  }, [tabs, storageKey]);

  // 激活标签自动滚入可视区
  useEffect(() => {
    activeTabRef.current?.scrollIntoView({
      behavior: 'smooth',
      block: 'nearest',
      inline: 'nearest',
    });
  }, [normalizedPath, tabs.length]);

  if (!userId || normalizedPath.startsWith('/user/')) {
    return null;
  }

  const handleCloseTab = (targetPath: string) => {
    const idx = tabs.findIndex((t) => t.path === targetPath);
    if (idx < 0) return;
    const nextTabs = tabs.filter((t) => t.path !== targetPath);
    setTabs(nextTabs);

    if (normalizedPath === targetPath) {
      const fallback = nextTabs[idx] || nextTabs[idx - 1] || null;
      if (fallback) {
        history.push(`${fallback.path}${fallback.search || ''}`);
      } else {
        history.push(WORKPLACE_PATH);
      }
    }
  };

  return (
    <nav className="beike-chrome-strip" aria-label="已打开页面标签">
      <div className="beike-chrome-scroll">
        {tabs.map((item, idx) => {
          const meta = ROUTE_TAB_META[item.path];
          const active = normalizedPath === item.path;
          const nextActive =
            idx + 1 < tabs.length && normalizedPath === tabs[idx + 1].path;

          return (
            <div
              key={item.path}
              ref={active ? activeTabRef : null}
              className={[
                'beike-chrome-tab',
                active ? 'is-active' : '',
                nextActive ? 'is-before-active' : '',
              ]
                .filter(Boolean)
                .join(' ')}
            >
              <button
                type="button"
                className="beike-chrome-tab-main"
                aria-current={active ? 'page' : undefined}
                onClick={() => history.push(`${item.path}${item.search || ''}`)}
              >
                {meta?.icon && (
                  <span className="beike-chrome-tab-icon" aria-hidden="true">
                    {meta.icon}
                  </span>
                )}
                <span className="beike-chrome-tab-title">
                  {resolveTabTitle(item.path, item.title, isSupplier)}
                </span>
              </button>
              <button
                type="button"
                className="beike-chrome-tab-close"
                aria-label={`关闭 ${item.title}`}
                onClick={() => handleCloseTab(item.path)}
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
