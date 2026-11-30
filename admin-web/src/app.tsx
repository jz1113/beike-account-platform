import { warmWorkspaceAssets } from '@shell/warmWorkspaceAssets';
import { isExternalSupplier } from '@/utils/supplier';
import ManageLayout from '@@/plugin-layout/Layout';
import {
  type Settings as LayoutSettings,
  type MenuDataItem,
  ProConfigProvider,
  type ProLayoutProps,
} from '@ant-design/pro-components';
import type { RequestConfig, RunTimeLayoutConfig } from '@umijs/max';
import { history } from '@umijs/max';
import { ManagePageLink } from '@/components/ManagePageLink';
import { Button, ConfigProvider, Result, Tooltip } from 'antd';
import dayjs from 'dayjs';
import 'dayjs/locale/zh-cn';
import relativeTime from 'dayjs/plugin/relativeTime';
import React from 'react';
import {
  AvatarDropdown,
  BrandLogo,
  ErrorBoundary,
  ManageHeaderBrand,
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
import { useUnifiedTheme } from '@/hooks/useUnifiedTheme';
import { fetchManageUser } from '@/services/manageSession';
import { manageThemes } from '@/theme/manageThemes';
import defaultSettings from '../config/defaultSettings';
import {
  ensureUnifiedDevOrigin,
  errorConfig,
  redirectToUnifiedLogin,
  resolveUnifiedRootUrl,
} from './requestErrorConfig';

dayjs.extend(relativeTime);
dayjs.locale('zh-cn');

const loginPath = '/user/login';

/** 公共外壳随入口同步可用，各业务页面仍按路由独立加载。 */
export function patchRoutes({ routeComponents }: {
  routeComponents: Record<string, React.ComponentType>;
}) {
  routeComponents['ant-design-pro-layout'] = ManageLayout;
}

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
  // 窄屏抽屉的自动收起属于临时布局，保留用户桌面侧栏的手动选择。
  if (typeof window === 'undefined' || window.innerWidth < 768) return;
  try {
    window.localStorage.setItem(
      SIDEBAR_COLLAPSED_STORAGE_KEY,
      collapsed ? 'true' : 'false',
    );
  } catch {
    /* 忽略存储写入异常 */
  }
}

const {
  token: _defaultToken,
  navTheme: _defaultNavTheme,
  ...initialLayoutSettings
} = defaultSettings as Partial<LayoutSettings> & Pick<ProLayoutProps, 'token'>;

const shellLayoutToken: ProLayoutProps['token'] = {
  bgLayout: 'var(--shell-page-bg)',
  header: {
    colorBgHeader: 'var(--shell-header-bg)',
    colorTextRightActionsItem: 'var(--shell-nav-text)',
    heightLayoutHeader: 52,
  },
  sider: {
    colorMenuBackground: 'var(--shell-surface-bg)',
    colorTextMenu: 'var(--shell-nav-text)',
    colorTextMenuItemHover: 'var(--shell-nav-hover-text)',
    colorBgMenuItemHover: 'var(--shell-nav-hover-bg)',
    colorTextMenuSelected: 'var(--shell-nav-selected-text)',
    colorBgMenuItemSelected: 'var(--shell-nav-selected-bg)',
  },
};

// ProLayout 只将侧栏配色写入 Menu 的浅色 token，深色菜单另有一组独立 token。
const shellMenuTheme = {
  components: {
    Menu: {
      subMenuItemSelectedColor: 'var(--shell-nav-selected-text)',
      darkItemColor: 'var(--shell-nav-text)',
      darkItemHoverColor: 'var(--shell-nav-hover-text)',
      darkItemHoverBg: 'var(--shell-nav-hover-bg)',
      darkItemSelectedColor: 'var(--shell-nav-selected-text)',
      darkItemSelectedBg: 'var(--shell-nav-selected-bg)',
    },
  },
};

export async function getInitialState(): Promise<{
  settings?: Partial<LayoutSettings>;
  currentUser?: API.CurrentUser;
  loading?: boolean;
  fetchUserInfo?: () => Promise<API.CurrentUser | undefined>;
  sessionUnavailable?: boolean;
  redirectPending?: boolean;
}> {
  if (ensureUnifiedDevOrigin()) {
    return {
      settings: initialLayoutSettings,
    };
  }
  const defaults = {
    fetchUserInfo: fetchManageUser,
    settings: initialLayoutSettings,
  };
  if (history.location.pathname === loginPath) return defaults;
  try {
    const currentUser = await fetchManageUser();
    return { ...defaults, currentUser, redirectPending: !currentUser };
  } catch {
    return { ...defaults, sessionUnavailable: true };
  }
}

const SIDER_TOP_ICON_MAP: Record<string, React.ReactNode> = {
  '/': <WorkplaceGridIcon size={20} />,
  '/quark': <BrandLogo brand="quark" size={20} />,
  '/novel': <BrandLogo brand="meituan" size={20} />,
  '/jd': <BrandLogo brand="jd" size={20} />,
  '/suppliers': <SupplierBuildingIcon size={19} />,
  '/rules': <RulesSlidersIcon size={19} />,
  '/datacenter': <AgiCpuIcon size={19} />,
  '/ai': <ApiPlugIcon size={19} />,
  '/tech/platform': <ApiPlugIcon size={19} />,
  '/admin': <AdminShieldIcon size={19} />,
};

const SIDER_NESTED_ICON_MAP: Record<string, React.ReactNode> = {
  '/quark': <BrandLogo brand="quark" size={16} />,
  '/novel': <BrandLogo brand="meituan" size={16} />,
  '/jd': <BrandLogo brand="jd" size={16} />,
  '/jd/graphic': <BrandLogo brand="jd_graphic" size={16} />,
  '/jd/video': <BrandLogo brand="jd_video" size={16} />,
  '/suppliers': <SupplierBuildingIcon size={16} />,
  '/rules': <RulesSlidersIcon size={16} />,
  '/datacenter': <AgiCpuIcon size={16} />,
  '/ai': <ApiPlugIcon size={16} />,
  '/tech/platform': <ApiPlugIcon size={16} />,
  '/admin': <AdminShieldIcon size={16} />,
};

type ScopedMenuDataItem = MenuDataItem & { isRootLevel?: boolean };

const PLATFORM_BIZ_ROOT_PATHS = new Set(['/quark', '/novel', '/jd']);
const GOVERNANCE_ROOT_PATHS = new Set(['/suppliers', '/rules']);
const SYSTEM_HUB_ROOT_PATHS = new Set(['/datacenter', '/ai', '/tech/platform', '/admin']);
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
    if (isSupplier && item.name) {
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
    Boolean(item.name && item.path && set.has(item.path) && !item.hideInMenu);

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
  const isSupplier = isExternalSupplier(cu);
  return {
    menu: {
      locale: false,
      collapsedWidth: 64,
    },
    token: shellLayoutToken,
    breadcrumbRender: () => [],
    // 分组须参与 ProLayout 的路由匹配，直达子页面时才会自动展开整个祖先链。
    menuDataRender: (menuData) => attachSiderBrandIcons(menuData, isSupplier),
    menuContentRender: (_, menu) => (
      <ConfigProvider theme={shellMenuTheme}>{menu}</ConfigProvider>
    ),
    menuProps: {
      classNames: { popup: { root: 'beike-sider-popup' } },
      styles: { popup: { root: { background: 'transparent' } } },
    },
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
          <ManagePageLink to={item.path}>
            {dom}
          </ManagePageLink>
        );
      }
      return dom;
    },
    menuExtraRender: ({ collapsed }) => {
      if (!cu?.yuntuEnabled) return null;

      return (
        <div
          style={{
            display: 'flex',
            flexDirection: 'column',
            gap: collapsed ? 4 : 3,
          }}
        >
          {!collapsed && <div className="beike-nav-heading">创作空间</div>}
          {CREATIVE_TOOL_SHORTCUTS.map((item) => {
            const targetUrl = resolveUnifiedRootUrl(item.path);
            const btn = (
              <button
                key={item.key}
                type="button"
                className="beike-sider-shortcut"
                aria-label={item.label}
                onMouseEnter={() => warmWorkspaceAssets(targetUrl)}
                onFocus={() => warmWorkspaceAssets(targetUrl)}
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
                  width: collapsed ? 40 : '100%',
                  height: collapsed ? 40 : 'var(--shell-nav-h, 39px)',
                  marginInline: collapsed ? 'auto' : undefined,
                  padding: collapsed ? '0' : '0 12px',
                  borderRadius: collapsed ? 12 : 10,
                  border: 'none',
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
          <div className="beike-nav-section-break">
            {!collapsed && <div className="beike-nav-heading">管理中心</div>}
          </div>
        </div>
      );
    },
    actionsRender: () => [],
    headerContentRender: () => <WorkspaceTabs />,
    avatarProps: {
      src: initialState?.currentUser?.avatar || '/manage/logo.svg',
      title: <span className="beike-nav-account-name">{initialState?.currentUser?.name || '运营用户'}</span>,
      render: (_, avatarChildren) => (
        <AvatarDropdown>{avatarChildren}</AvatarDropdown>
      ),
    },
    footerRender: false,
    childrenRender: (children) =>
      initialState?.redirectPending ? null : initialState?.sessionUnavailable ? (
        <Result
          status="warning"
          title="暂时无法连接管理服务"
          subTitle="请检查网络连接后重试。"
          extra={<Button type="primary" onClick={() => window.location.reload()}>重新连接</Button>}
        />
      ) : children,
    onPageChange: () => {
      const { location } = history;
      if (!initialState?.currentUser && !initialState?.redirectPending && !initialState?.sessionUnavailable && location.pathname !== loginPath) {
        redirectToUnifiedLogin();
      }
    },
    bgLayoutImgList: [],
    ErrorBoundary,
    menuHeaderRender: undefined,
    headerTitleRender: (_logo, _title, headerProps) => (
      <ManageHeaderBrand
        title="贝壳AGI"
        onCollapse={headerProps?.onCollapse}
        onNavigateHome={() => history.push('/')}
      />
    ),
    collapsedButtonRender: false,
    ...initialState?.settings,
    // 覆盖 Umi 插件的固定 navTheme，ProLayout 与页面在同一次渲染继承统一主题。
    navTheme: undefined,
    // 侧栏宽度与折叠态：在 settings 展开之后覆写，确保与创作端共享断点与本地键
    siderWidth: resolveShellSidebarWidth(),
    collapsedWidth: 64,
    breakpoint: false,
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
      theme={{ token: manageThemes[isDark ? 'dark' : 'light'].token }}
    >
      <ProConfigProvider dark={isDark}>{children}</ProConfigProvider>
    </ConfigProvider>
  );
};

// Ant 的静态确认框、消息和通知使用独立 React 根，也要订阅当前主题。
ConfigProvider.config({
  holderRender: (children) => (
    <UnifiedThemeProvider>{children}</UnifiedThemeProvider>
  ),
});

export function rootContainer(container: React.ReactNode) {
  ensureUnifiedDevOrigin();
  return (
    <UnifiedThemeProvider>
      <OfflineBanner />
      <ErrorBoundary>{container}</ErrorBoundary>
    </UnifiedThemeProvider>
  );
}
