import type {
  Settings as LayoutSettings,
  MenuDataItem,
  ProLayoutProps,
} from '@ant-design/pro-components';
import type { RequestConfig, RunTimeLayoutConfig } from '@umijs/max';
import { history, Link, useModel } from '@umijs/max';
import { theme as antdTheme, ConfigProvider, Tooltip } from 'antd';
import dayjs from 'dayjs';
import 'dayjs/locale/zh-cn';
import relativeTime from 'dayjs/plugin/relativeTime';
import React from 'react';
import {
  AvatarDropdown,
  BrandLogo,
  ErrorBoundary,
  OfflineBanner,
  WorkspaceTabs,
} from '@/components';
import {
  AdminShieldIcon,
  AgiCpuIcon,
  ApiPlugIcon,
  AssetsFolderIcon,
  BizGovernanceIcon,
  BrandShellMark,
  CanvasNodesIcon,
  CreateStarIcon,
  PlatformBizIcon,
  RulesSlidersIcon,
  SkillWandIcon,
  SupplierBuildingIcon,
  SystemHubIcon,
  WorkplaceGridIcon,
} from '@/components/UnifiedNavIcons';
import { getUnifiedIsDark, useUnifiedTheme } from '@/hooks/useUnifiedTheme';
import { currentUser as queryCurrentUser } from '@/services/ant-design-pro/api';
import {
  clearUnifiedSessionSnapshot,
  readManageUserSnapshot,
  saveManageUserSnapshot,
} from '@/utils/sessionSnapshot';
import defaultSettings from '../config/defaultSettings';
import {
  ensureUnifiedDevOrigin,
  errorConfig,
  redirectToUnifiedLogin,
  resolveUnifiedRootUrl,
  setAuthToken,
} from './requestErrorConfig';

dayjs.extend(relativeTime);
dayjs.locale('zh-cn');

const loginPath = '/user/login';

/** 与创作端共享的侧栏折叠本地键（'true' / 'false'；读取兼容 '1'） */
const SIDEBAR_COLLAPSED_STORAGE_KEY = 'beike.sidebar.collapsed';

/**
 * 与 global.less 中 `--shell-sidebar-w` 断点保持一致：
 * 默认 240px，视口 ≥1536 / ≥1920 / ≥2400 时分别为 250 / 266 / 282px。
 */
function resolveShellSidebarWidth(): number {
  if (typeof window === 'undefined') return 240;
  const viewportWidth = window.innerWidth;
  if (viewportWidth >= 2400) return 282;
  if (viewportWidth >= 1920) return 266;
  if (viewportWidth >= 1536) return 250;
  return 240;
}

function readSidebarCollapsed(): boolean {
  if (typeof window === 'undefined') return false;
  try {
    const raw = window.localStorage.getItem(SIDEBAR_COLLAPSED_STORAGE_KEY);
    return raw === 'true' || raw === '1';
  } catch {
    return false;
  }
}

function writeSidebarCollapsed(collapsed: boolean): void {
  if (typeof window === 'undefined') return;
  try {
    window.localStorage.setItem(
      SIDEBAR_COLLAPSED_STORAGE_KEY,
      collapsed ? 'true' : 'false',
    );
  } catch {
    /* 忽略存储写入异常 */
  }
}

/**
 * 主题 → ProLayout navTheme 联动：监听统一主题（含 system 跟随）变化，
 * 将 realDark / light 回写到 initialState.settings，使侧栏、顶栏 token 与深色背景同步。
 */
const ThemeNavSync: React.FC = () => {
  const { isDark } = useUnifiedTheme();
  const { initialState, setInitialState } = useModel('@@initialState');
  const nextNavTheme = isDark ? 'realDark' : 'light';
  const currentNavTheme = initialState?.settings?.navTheme;
  React.useEffect(() => {
    if (currentNavTheme === nextNavTheme) return;
    setInitialState((prev) => ({
      ...prev,
      settings: { ...prev?.settings, navTheme: nextNavTheme },
    }));
  }, [currentNavTheme, nextNavTheme, setInitialState]);
  return null;
};

function buildLayoutThemeSettings(isDark: boolean): Partial<LayoutSettings> {
  const { token: _defaultToken, ...restSettings } =
    defaultSettings as Partial<LayoutSettings> & { token?: unknown };
  return {
    ...restSettings,
    navTheme: isDark ? 'realDark' : 'light',
  };
}

function buildLayoutThemeToken(isDark: boolean): ProLayoutProps['token'] {
  return {
    bgLayout: isDark ? '#121214' : '#f8fafc',
    header: {
      colorBgHeader: isDark ? '#141519' : '#eef2f6',
      heightLayoutHeader: 52,
    },
    sider: {
      colorMenuBackground: isDark ? '#16161a' : '#ffffff',
      colorTextMenu: isDark ? '#e4e4e7' : '#334155',
      colorTextMenuSelected: isDark ? '#ffffff' : '#1d4ed8',
      colorBgMenuItemSelected: isDark ? 'rgba(255, 255, 255, 0.1)' : '#eff6ff',
    },
  };
}

function prefetchCrossOriginUrl(href: string): void {
  if (typeof document === 'undefined' || !href) return;
  const selector = `link[rel="prefetch"][href="${href}"]`;
  if (document.head.querySelector(selector)) return;
  const link = document.createElement('link');
  link.rel = 'prefetch';
  link.href = href;
  document.head.appendChild(link);
}

export async function getInitialState(): Promise<{
  settings?: Partial<LayoutSettings>;
  currentUser?: API.CurrentUser;
  loading?: boolean;
  fetchUserInfo?: () => Promise<API.CurrentUser | undefined>;
  settingDrawerOpen?: boolean;
  hydratedFromSnapshot?: boolean;
}> {
  const initialLayoutSettings = buildLayoutThemeSettings(getUnifiedIsDark());
  if (ensureUnifiedDevOrigin()) {
    return {
      settings: initialLayoutSettings,
      settingDrawerOpen: false,
    };
  }
  const fetchUserInfo = async () => {
    try {
      const msg = await queryCurrentUser({
        skipErrorHandler: true,
      });
      const user = msg.data as
        | (API.CurrentUser & { role?: string })
        | undefined;
      if (user?.role === 'c_user' && typeof window !== 'undefined') {
        clearUnifiedSessionSnapshot();
        window.location.replace(resolveUnifiedRootUrl('/home'));
        return undefined;
      }
      if (msg.data) {
        saveManageUserSnapshot(
          msg.data as API.CurrentUser & Record<string, unknown>,
        );
      }
      return msg.data;
    } catch (_error) {
      setAuthToken('');
      clearUnifiedSessionSnapshot();
      if (history.location.pathname !== loginPath) {
        redirectToUnifiedLogin();
      }
    }
    return undefined;
  };

  const { location } = history;
  if (location.pathname !== loginPath) {
    const cachedUser = readManageUserSnapshot();
    if (cachedUser) {
      return {
        fetchUserInfo,
        currentUser: cachedUser,
        settings: initialLayoutSettings,
        settingDrawerOpen: false,
        hydratedFromSnapshot: true,
      };
    }
    const currentUser = await fetchUserInfo();
    return {
      fetchUserInfo,
      currentUser,
      settings: initialLayoutSettings,
      settingDrawerOpen: false,
    };
  }
  return {
    fetchUserInfo,
    settings: initialLayoutSettings,
    settingDrawerOpen: false,
  };
}

const SIDER_TOP_ICON_MAP: Record<string, React.ReactNode> = {
  '/dashboard/workplace': <WorkplaceGridIcon size={20} />,
  '/ali': <BrandLogo brand="ali" size={20} />,
  '/meituan': <BrandLogo brand="meituan" size={20} />,
  '/jd': <BrandLogo brand="jd" size={20} />,
  '/suppliers': <SupplierBuildingIcon size={19} />,
  '/rules': <RulesSlidersIcon size={19} />,
  '/datacenter': <AgiCpuIcon size={19} />,
  '/tech': <ApiPlugIcon size={19} />,
  '/admin': <AdminShieldIcon size={19} />,
};

const SIDER_NESTED_ICON_MAP: Record<string, React.ReactNode> = {
  '/ali': <BrandLogo brand="ali" size={16} />,
  '/meituan': <BrandLogo brand="meituan" size={16} />,
  '/jd': <BrandLogo brand="jd" size={16} />,
  '/ali/quark': <BrandLogo brand="quark" size={16} />,
  '/meituan/novel': <BrandLogo brand="meituan_novel" size={16} />,
  '/jd/graphic': <BrandLogo brand="jd_graphic" size={16} />,
  '/jd/video': <BrandLogo brand="jd_video" size={16} />,
  '/suppliers': <SupplierBuildingIcon size={16} />,
  '/rules': <RulesSlidersIcon size={16} />,
  '/datacenter': <AgiCpuIcon size={16} />,
  '/tech': <ApiPlugIcon size={16} />,
  '/admin': <AdminShieldIcon size={16} />,
};

type ScopedMenuDataItem = MenuDataItem & { isRootLevel?: boolean };

const PLATFORM_BIZ_ROOT_PATHS = new Set(['/ali', '/meituan', '/jd']);
const GOVERNANCE_ROOT_PATHS = new Set(['/suppliers', '/rules']);
const SYSTEM_HUB_ROOT_PATHS = new Set(['/datacenter', '/tech', '/admin']);
const VIRTUAL_GROUP_PATHS = new Set([
  '/platform-biz',
  '/biz-governance',
  '/system-hub',
]);

function stripNestedMenuIcons(
  items?: MenuDataItem[],
): ScopedMenuDataItem[] | undefined {
  if (!Array.isArray(items) || items.length === 0) return items;
  return items.map((item) => ({
    ...item,
    icon: undefined,
    isRootLevel: false,
    ...(Array.isArray(item.children) && item.children.length > 0
      ? { children: stripNestedMenuIcons(item.children) }
      : {}),
  }));
}

function attachSiderBrandIcons(
  menus?: MenuDataItem[],
  isSupplier?: boolean,
  isRoot = true,
): ScopedMenuDataItem[] {
  if (!Array.isArray(menus)) return [];
  const mapped: ScopedMenuDataItem[] = menus.map((item) => {
    const topIcon =
      isRoot && item.path ? SIDER_TOP_ICON_MAP[item.path] : undefined;
    let nextName = item.name;
    if (isSupplier) {
      if (item.path === '/suppliers') nextName = '团队管理';
      else if (item.path === '/suppliers/orgs') nextName = '本机构与小组';
      else if (item.path === '/suppliers/members') nextName = '成员账号';
    }
    const nextItem: ScopedMenuDataItem = {
      ...item,
      ...(nextName ? { name: nextName } : {}),
      icon: isRoot ? (topIcon ?? item.icon) : undefined,
      isRootLevel: isRoot,
    };
    if (Array.isArray(item.children) && item.children.length > 0) {
      nextItem.children = attachSiderBrandIcons(
        item.children,
        isSupplier,
        false,
      );
    }
    return nextItem;
  });

  if (!isRoot) return mapped;

  const isVisibleRoot = (item: ScopedMenuDataItem, set: Set<string>) =>
    Boolean(item.path && set.has(item.path) && !item.hideInMenu);

  const bizItems = stripNestedMenuIcons(
    mapped.filter((item) => isVisibleRoot(item, PLATFORM_BIZ_ROOT_PATHS)),
  );
  const govItems = stripNestedMenuIcons(
    mapped.filter((item) => isVisibleRoot(item, GOVERNANCE_ROOT_PATHS)),
  );
  const hubItems = stripNestedMenuIcons(
    mapped.filter((item) => isVisibleRoot(item, SYSTEM_HUB_ROOT_PATHS)),
  );

  let insertedBiz = false;
  let insertedGov = false;
  let insertedHub = false;
  const result: ScopedMenuDataItem[] = [];

  for (const item of mapped) {
    if (isVisibleRoot(item, PLATFORM_BIZ_ROOT_PATHS)) {
      if (!insertedBiz) {
        insertedBiz = true;
        result.push({
          key: '/platform-biz',
          path: '/platform-biz',
          name: '平台业务',
          icon: <PlatformBizIcon size={20} />,
          isRootLevel: true,
          children: bizItems,
        });
      }
      continue;
    }
    if (
      isVisibleRoot(item, GOVERNANCE_ROOT_PATHS) &&
      (govItems?.length ?? 0) >= 2
    ) {
      if (!insertedGov) {
        insertedGov = true;
        result.push({
          key: '/biz-governance',
          path: '/biz-governance',
          name: '业务治理',
          icon: <BizGovernanceIcon size={20} />,
          isRootLevel: true,
          children: govItems,
        });
      }
      continue;
    }
    if (
      isVisibleRoot(item, SYSTEM_HUB_ROOT_PATHS) &&
      (hubItems?.length ?? 0) >= 2
    ) {
      if (!insertedHub) {
        insertedHub = true;
        result.push({
          key: '/system-hub',
          path: '/system-hub',
          name: '中台与系统',
          icon: <SystemHubIcon size={20} />,
          isRootLevel: true,
          children: hubItems,
        });
      }
      continue;
    }
    result.push({ ...item, isRootLevel: true });
  }
  return result;
}

const CREATIVE_TOOL_SHORTCUTS = [
  {
    key: 'create',
    label: '创作',
    path: '/home?tab=1',
    icon: <CreateStarIcon size={20} />,
  },
  {
    key: 'canvas',
    label: '画布',
    path: '/canvas',
    icon: <CanvasNodesIcon size={20} />,
  },
  {
    key: 'skills',
    label: '技能',
    path: '/skills',
    icon: <SkillWandIcon size={20} />,
  },
  {
    key: 'library',
    label: '资产',
    path: '/library',
    icon: <AssetsFolderIcon size={20} />,
  },
];

export const layout: RunTimeLayoutConfig = ({ initialState }) => {
  const cu = initialState?.currentUser as
    | (API.CurrentUser & {
        role?: string;
        bizLine?: string;
        orgId?: number;
        yuntuEnabled?: boolean;
        aiAvailablePoints?: number;
      })
    | undefined;
  const isSupplier = Boolean(
    cu &&
      cu.role !== 'admin' &&
      (cu.bizLine === 'quark_supplier' || Number(cu.orgId || 0) > 1),
  );
  const isDarkLayout = initialState?.settings?.navTheme === 'realDark';
  return {
    menu: {
      locale: false,
    },
    token: buildLayoutThemeToken(isDarkLayout),
    breadcrumbRender: () => [],
    postMenuData: (menuData) => attachSiderBrandIcons(menuData, isSupplier),
    menuTextRender: (item, defaultText) => {
      if ((item as ScopedMenuDataItem).isRootLevel) return defaultText;
      const nestedIcon = item.path
        ? SIDER_NESTED_ICON_MAP[item.path]
        : undefined;
      if (!nestedIcon) return defaultText;
      return (
        <span
          style={{
            display: 'inline-flex',
            alignItems: 'center',
            gap: 8,
          }}
        >
          <span
            style={{
              width: 18,
              height: 18,
              display: 'inline-flex',
              alignItems: 'center',
              justifyContent: 'center',
              flexShrink: 0,
            }}
          >
            {nestedIcon}
          </span>
          <span>{defaultText}</span>
        </span>
      );
    },
    menuItemRender: (item, dom) => {
      if (item.path && !VIRTUAL_GROUP_PATHS.has(item.path)) {
        return (
          <Link to={item.path} prefetch={process.env.NODE_ENV === 'production'}>
            {dom}
          </Link>
        );
      }
      return dom;
    },
    menuExtraRender: ({ collapsed }) => {
      if (!cu?.yuntuEnabled) return null;
      const isDark = isDarkLayout;
      const itemColor = isDark ? '#e4e4e7' : '#334155';
      const hoverBg = isDark
        ? 'rgba(255, 255, 255, 0.06)'
        : 'rgba(0, 0, 0, 0.04)';

      return (
        <div
          style={{
            display: 'flex',
            flexDirection: 'column',
            gap: 2,
          }}
        >
          {CREATIVE_TOOL_SHORTCUTS.map((item) => {
            const targetUrl = resolveUnifiedRootUrl(item.path);
            const btn = (
              <button
                key={item.key}
                type="button"
                onMouseEnter={(e) => {
                  e.currentTarget.style.background = hoverBg;
                  prefetchCrossOriginUrl(targetUrl);
                }}
                onMouseLeave={(e) => {
                  e.currentTarget.style.background = 'transparent';
                }}
                onClick={(e) => {
                  if (e.metaKey || e.ctrlKey) {
                    window.open(targetUrl, '_blank', 'noopener,noreferrer');
                    return;
                  }
                  window.location.assign(targetUrl);
                }}
                style={{
                  display: 'flex',
                  alignItems: 'center',
                  justifyContent: collapsed ? 'center' : 'flex-start',
                  gap: 11,
                  width: '100%',
                  height: 'var(--shell-nav-h, 39px)',
                  padding: collapsed ? '0' : '0 12px',
                  borderRadius: 10,
                  border: 'none',
                  background: 'transparent',
                  color: itemColor,
                  fontSize: 'var(--shell-nav-font, 14.5px)',
                  fontWeight: 500,
                  lineHeight: '22px',
                  cursor: 'pointer',
                }}
              >
                <span
                  style={{
                    width: 'var(--shell-nav-icon, 20px)',
                    height: 'var(--shell-nav-icon, 20px)',
                    display: 'inline-flex',
                    alignItems: 'center',
                    justifyContent: 'center',
                    flexShrink: 0,
                  }}
                >
                  {item.icon}
                </span>
                {!collapsed && <span>{item.label}</span>}
              </button>
            );
            return collapsed ? (
              <Tooltip key={item.key} title={item.label} placement="right">
                {btn}
              </Tooltip>
            ) : (
              btn
            );
          })}
        </div>
      );
    },
    actionsRender: () => [],
    headerContentRender: () => (
      <>
        <ThemeNavSync />
        <WorkspaceTabs />
      </>
    ),
    avatarProps: {
      src: initialState?.currentUser?.avatar,
      title: initialState?.currentUser?.name || '运营用户',
      render: (_, avatarChildren) => (
        <AvatarDropdown>{avatarChildren}</AvatarDropdown>
      ),
    },
    footerRender: false,
    onPageChange: () => {
      const { location } = history;
      if (!initialState?.currentUser && location.pathname !== loginPath) {
        redirectToUnifiedLogin();
      }
    },
    bgLayoutImgList: [],
    ErrorBoundary,
    menuHeaderRender: undefined,
    ...initialState?.settings,
    // 侧栏宽度与折叠态：在 settings 展开之后覆写，确保与创作端共享断点与本地键
    siderWidth: resolveShellSidebarWidth(),
    collapsedWidth: 64,
    defaultCollapsed: readSidebarCollapsed(),
    onCollapse: writeSidebarCollapsed,
    logo: <BrandShellMark size={28} />,
  };
};

export const request: RequestConfig = {
  baseURL: '',
  ...errorConfig,
};

// 全局 React Query 平滑缓存策略：窗口切换不强制全量重拉，适度保鲜并降低重复请求抖动
export const reactQuery = {
  queryClient: {
    defaultOptions: {
      queries: {
        staleTime: 20_000,
        gcTime: 5 * 60_000,
        refetchOnWindowFocus: false,
        retry: 1,
      },
    },
  },
};

const UnifiedThemeProvider: React.FC<{ children: React.ReactNode }> = ({
  children,
}) => {
  const { isDark } = useUnifiedTheme();
  return (
    <ConfigProvider
      theme={{
        algorithm: isDark
          ? antdTheme.darkAlgorithm
          : antdTheme.defaultAlgorithm,
        token: {
          fontSize: 14,
          fontFamily:
            '-apple-system, BlinkMacSystemFont, "PingFang SC", "Hiragino Sans GB", "Microsoft YaHei", "Segoe UI", Roboto, sans-serif',
        },
      }}
    >
      {children}
    </ConfigProvider>
  );
};

export function rootContainer(container: React.ReactNode) {
  ensureUnifiedDevOrigin();
  return (
    <UnifiedThemeProvider>
      <OfflineBanner />
      <ErrorBoundary>{container}</ErrorBoundary>
    </UnifiedThemeProvider>
  );
}
