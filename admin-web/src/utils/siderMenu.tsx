import type { MenuDataItem } from '@ant-design/pro-components';
import React from 'react';
import { BrandLogo } from '@/components';
import {
  AdminShieldIcon,
  AgiCpuIcon,
  ApiPlugIcon,
  BizGovernanceIcon,
  PlatformBizIcon,
  RulesSlidersIcon,
  SupplierBuildingIcon,
  SystemHubIcon,
  WorkplaceGridIcon,
} from '@/components/UnifiedNavIcons';

export type ScopedMenuDataItem = MenuDataItem & { isRootLevel?: boolean };

const SIDER_TOP_ICON_MAP: Record<string, React.ReactNode> = {
  '/': <WorkplaceGridIcon size={20} />,
  '/biz-ali': <BrandLogo brand="ali" size={20} />,
  '/quark': <BrandLogo brand="quark" size={20} />,
  '/jd': <BrandLogo brand="jd" size={20} />,
  '/biz-meituan': <BrandLogo brand="meituan" size={20} />,
  '/novel': <BrandLogo brand="meituan_novel" size={20} />,
  '/suppliers': <SupplierBuildingIcon size={19} />,
  '/rules': <RulesSlidersIcon size={19} />,
  '/datacenter': <AgiCpuIcon size={19} />,
  '/ai': <ApiPlugIcon size={19} />,
  '/tech/platform': <ApiPlugIcon size={19} />,
  '/admin': <AdminShieldIcon size={19} />,
};

export const SIDER_NESTED_ICON_MAP: Record<string, React.ReactNode> = {
  '/biz-ali': <BrandLogo brand="ali" size={16} />,
  '/quark': <BrandLogo brand="quark" size={16} />,
  '/jd': <BrandLogo brand="jd" size={16} />,
  '/jd/graphic': <BrandLogo brand="jd_graphic" size={16} />,
  '/jd/video': <BrandLogo brand="jd_video" size={16} />,
  '/biz-meituan': <BrandLogo brand="meituan" size={16} />,
  '/novel': <BrandLogo brand="meituan_novel" size={16} />,
  '/suppliers': <SupplierBuildingIcon size={16} />,
  '/rules': <RulesSlidersIcon size={16} />,
  '/datacenter': <AgiCpuIcon size={16} />,
  '/ai': <ApiPlugIcon size={16} />,
  '/tech/platform': <ApiPlugIcon size={16} />,
  '/admin': <AdminShieldIcon size={16} />,
};

const PLATFORM_BIZ_ROOT_PATHS = new Set(['/quark', '/jd', '/novel']);
const GOVERNANCE_ROOT_PATHS = new Set(['/suppliers', '/rules']);
const SYSTEM_HUB_ROOT_PATHS = new Set([
  '/datacenter',
  '/ai',
  '/tech/platform',
  '/admin',
]);

export const VIRTUAL_GROUP_PATHS = new Set([
  '/platform-biz',
  '/biz-ali',
  '/biz-meituan',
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

/**
 * 将平台业务归位为「阿里业务 / 京东业务 / 美团业务 → 子项目」层级，
 * 同时保持现有路由路径（/quark、/jd、/novel）不变以兼容顶栏标签与书签。
 */
export function attachSiderBrandIcons(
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

  const rawBizItems =
    stripNestedMenuIcons(
      mapped.filter((item) => isVisibleRoot(item, PLATFORM_BIZ_ROOT_PATHS)),
    ) ?? [];
  const quarkItem = rawBizItems.find((item) => item.path === '/quark');
  const jdItem = rawBizItems.find((item) => item.path === '/jd');
  const novelItem = rawBizItems.find((item) => item.path === '/novel');

  const bizItems: ScopedMenuDataItem[] = [];
  if (quarkItem) {
    bizItems.push({
      key: '/biz-ali',
      path: '/biz-ali',
      name: '阿里业务',
      icon: undefined,
      isRootLevel: false,
      children: [quarkItem],
    });
  }
  if (jdItem) {
    bizItems.push(jdItem);
  }
  if (novelItem) {
    bizItems.push({
      key: '/biz-meituan',
      path: '/biz-meituan',
      name: '美团业务',
      icon: undefined,
      isRootLevel: false,
      children: [novelItem],
    });
  }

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
