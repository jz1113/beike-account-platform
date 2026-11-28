import type {
  Settings as LayoutSettings,
  MenuDataItem,
} from '@ant-design/pro-components';
import type { RequestConfig, RunTimeLayoutConfig } from '@umijs/max';
import { history, Link } from '@umijs/max';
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
import { currentUser as queryCurrentUser } from '@/services/ant-design-pro/api';
import defaultSettings from '../config/defaultSettings';
import { errorConfig, getAuthToken } from './requestErrorConfig';

dayjs.extend(relativeTime);
dayjs.locale('zh-cn');

const loginPath = '/user/login';

export async function getInitialState(): Promise<{
  settings?: Partial<LayoutSettings>;
  currentUser?: API.CurrentUser;
  loading?: boolean;
  fetchUserInfo?: () => Promise<API.CurrentUser | undefined>;
  settingDrawerOpen?: boolean;
}> {
  const fetchUserInfo = async () => {
    try {
      const msg = await queryCurrentUser({
        skipErrorHandler: true,
      });
      return msg.data;
    } catch (_error) {
      const { pathname, search, hash } = history.location;
      if (pathname !== loginPath) {
        history.replace(
          `${loginPath}?redirect=${encodeURIComponent(pathname + search + hash)}`,
        );
      }
    }
    return undefined;
  };

  const { location } = history;
  if (location.pathname !== loginPath) {
    const currentUser = await fetchUserInfo();
    return {
      fetchUserInfo,
      currentUser,
      settings: defaultSettings as Partial<LayoutSettings>,
      settingDrawerOpen: false,
    };
  }
  return {
    fetchUserInfo,
    settings: defaultSettings as Partial<LayoutSettings>,
    settingDrawerOpen: false,
  };
}

const SIDER_TOP_ICON_MAP: Record<string, React.ReactNode> = {
  '/ali': <BrandLogo brand="ali" size={19} />,
  '/meituan': <BrandLogo brand="meituan" size={19} />,
  '/jd': <BrandLogo brand="jd" size={19} />,
};

const SIDER_SUB_BRAND_MAP: Record<string, React.ReactNode> = {
  '/ali/quark': <BrandLogo brand="quark" size={17} />,
};

function attachSiderBrandIcons(
  menus?: MenuDataItem[],
  isSupplier?: boolean,
): MenuDataItem[] {
  if (!Array.isArray(menus)) return [];
  return menus.map((item) => {
    const topIcon = item.path ? SIDER_TOP_ICON_MAP[item.path] : undefined;
    let nextName = item.name;
    if (isSupplier) {
      if (item.path === '/suppliers') nextName = '团队管理';
      else if (item.path === '/suppliers/orgs') nextName = '本机构与小组';
      else if (item.path === '/suppliers/members') nextName = '成员账号';
    }
    const nextItem: MenuDataItem = {
      ...item,
      ...(nextName ? { name: nextName } : {}),
      icon: topIcon,
    };
    if (Array.isArray(item.children) && item.children.length > 0) {
      nextItem.children = attachSiderBrandIcons(item.children, isSupplier);
    }
    return nextItem;
  });
}

export const layout: RunTimeLayoutConfig = ({ initialState }) => {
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
  return {
    menu: {
      locale: false,
    },
    breadcrumbRender: () => [],
    postMenuData: (menuData) => attachSiderBrandIcons(menuData, isSupplier),
    menuTextRender: (item, defaultText) => {
      const subBrand = item.path ? SIDER_SUB_BRAND_MAP[item.path] : undefined;
      if (!subBrand) return defaultText;
      return (
        <span
          style={{
            display: 'inline-flex',
            alignItems: 'center',
            gap: 8,
          }}
        >
          {subBrand}
          <span>{defaultText}</span>
        </span>
      );
    },
    menuItemRender: (item, dom) => {
      if (item.path) {
        return (
          <Link to={item.path} prefetch>
            {dom}
          </Link>
        );
      }
      return dom;
    },
    actionsRender: () => [],
    headerContentRender: () => <WorkspaceTabs />,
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
      if (
        !initialState?.currentUser &&
        !getAuthToken() &&
        location.pathname !== loginPath
      ) {
        history.replace(
          `${loginPath}?redirect=${encodeURIComponent(location.pathname + location.search + location.hash)}`,
        );
      }
    },
    bgLayoutImgList: [],
    ErrorBoundary,
    menuHeaderRender: undefined,
    ...initialState?.settings,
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

export function rootContainer(container: React.ReactNode) {
  return (
    <>
      <OfflineBanner />
      <ErrorBoundary>{container}</ErrorBoundary>
    </>
  );
}
