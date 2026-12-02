import React from 'react';
import { describe, expect, it } from 'vitest';
import {
  attachSiderBrandIcons,
  SIDER_NESTED_ICON_MAP,
  VIRTUAL_GROUP_PATHS,
} from './siderMenu';

describe('attachSiderBrandIcons', () => {
  it('将平台业务归位为阿里业务 / 京东业务 / 美团业务 → 子项目三级结构', () => {
    const rawMenus = [
      { path: '/', name: '工作台' },
      {
        path: '/quark',
        name: '夸克引入',
        children: [
          { path: '/quark/accounts', name: '账号提报' },
          { path: '/quark/auth', name: '夸克授权' },
        ],
      },
      {
        path: '/jd',
        name: '京东业务',
        children: [
          { path: '/jd/graphic', name: '京东图文' },
          { path: '/jd/video', name: '京东视频' },
        ],
      },
      {
        path: '/novel',
        name: '美团小说',
        children: [
          { path: '/novel/books', name: '书籍管理' },
          { path: '/novel/chapters', name: '卷与章节' },
        ],
      },
      { path: '/suppliers', name: '供应商管理' },
      { path: '/rules', name: '业务规则' },
    ];

    const result = attachSiderBrandIcons(rawMenus, false);
    const platformBiz = result.find((item) => item.path === '/platform-biz');
    expect(platformBiz?.name).toBe('平台业务');
    expect(platformBiz?.isRootLevel).toBe(true);

    const platforms = platformBiz?.children ?? [];
    expect(platforms.map((item) => item.name)).toEqual([
      '阿里业务',
      '京东业务',
      '美团业务',
    ]);
    expect(platforms.every((item) => item.isRootLevel === false)).toBe(true);
    expect(platforms.every((item) => item.icon === undefined)).toBe(true);

    expect(platforms[0]?.path).toBe('/biz-ali');
    expect(platforms[0]?.children?.map((item) => item.name)).toEqual([
      '夸克引入',
    ]);
    expect(
      platforms[0]?.children?.[0]?.children?.map((item) => item.name),
    ).toEqual(['账号提报', '夸克授权']);

    expect(platforms[1]?.path).toBe('/jd');
    expect(platforms[1]?.children?.map((item) => item.name)).toEqual([
      '京东图文',
      '京东视频',
    ]);

    expect(platforms[2]?.path).toBe('/biz-meituan');
    expect(platforms[2]?.children?.map((item) => item.name)).toEqual([
      '美团小说',
    ]);
    expect(
      platforms[2]?.children?.[0]?.children?.map((item) => item.name),
    ).toEqual(['书籍管理', '卷与章节']);

    for (const path of [
      '/biz-ali',
      '/quark',
      '/jd',
      '/jd/graphic',
      '/jd/video',
      '/biz-meituan',
      '/novel',
    ]) {
      expect(SIDER_NESTED_ICON_MAP[path]).toBeDefined();
    }
    expect(VIRTUAL_GROUP_PATHS.has('/biz-ali')).toBe(true);
    expect(VIRTUAL_GROUP_PATHS.has('/biz-meituan')).toBe(true);
  });

  it('单项目外部供应商仅在阿里业务下展示夸克引入并重命名团队管理', () => {
    const rawMenus = [
      { path: '/', name: '工作台' },
      {
        path: '/quark',
        name: '夸克引入',
        children: [{ path: '/quark/accounts', name: '账号提报' }],
      },
      {
        path: '/suppliers',
        name: '供应商管理',
        children: [
          { path: '/suppliers/orgs', name: '合作机构' },
          { path: '/suppliers/members', name: '人员账号' },
        ],
      },
    ];

    const result = attachSiderBrandIcons(rawMenus, true);
    const platformBiz = result.find((item) => item.path === '/platform-biz');
    expect(platformBiz?.children?.map((item) => item.name)).toEqual([
      '阿里业务',
    ]);
    expect(
      platformBiz?.children?.[0]?.children?.map((item) => item.name),
    ).toEqual(['夸克引入']);

    const teamMenu = result.find((item) => item.path === '/suppliers');
    expect(teamMenu?.name).toBe('团队管理');
    expect(teamMenu?.children?.map((item) => item.name)).toEqual([
      '本机构与小组',
      '成员账号',
    ]);
  });
});
