import { createElement } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { afterEach, describe, expect, it, vi } from 'vitest';

const authState = vi.hoisted(() => ({
  ready: true,
  authenticated: true,
  user: {
    id: 'user_1',
    email: '2363950185@qq.com',
    nickname: '金金金',
    role: 'user',
    status: 'active',
    workspaceId: 'ws_1',
    activeKeyId: 'key_1',
    lastActiveAt: '2026-11-28T00:00:00Z',
    createdAt: '2026-11-01T00:00:00Z',
    canAccessManage: false,
    accountType: 'c_user',
    yuntuEnabled: true,
    canUseCustomApiKey: true,
    allowedProjects: [] as string[],
    bizLine: '',
    orgId: 0,
    isSupplier: false,
  },
  quota: {
    hasActiveKey: true,
    keyId: 'key_1',
    keyPrefix: 'sk-bk-82b0...a95a',
    keyName: '默认算力 Key',
    pointsAvailable: 199.7,
    pointsReserved: 0,
    pointsUsed: 0.3,
    pointsTotal: 200,
    expiresAt: '2026-12-31T23:59:59Z',
    billingPreference: 'relay_first' as const,
  },
  refresh: vi.fn(async () => {}),
  signOut: vi.fn(async () => {}),
  openAuthModal: vi.fn(),
}));

vi.mock('@client/shared/hooks/useAuthSession', () => ({
  useAuthSession: () => authState,
  refreshAuthSession: vi.fn(async () => authState),
}));

vi.mock('@client/shared/i18n', () => ({
  useI18n: () => ({ t: (key: string) => key }),
}));

vi.mock('@client/shared/hooks/useAppTheme', () => ({
  useAppTheme: () => ({
    theme: 'light',
    setTheme: vi.fn(),
    toggleTheme: vi.fn(),
    backgroundStyle: 'clean',
    setBackgroundStyle: vi.fn(),
    isDark: false,
  }),
}));

vi.mock('@client/features/settings/hooks/useCreatorProfile', () => ({
  CREATOR_NAME_LIMIT: 24,
  CREATOR_SIGNATURE_LIMIT: 48,
  useCreatorProfile: () => ({
    profile: { name: '创作者', avatar: '', signature: '' },
    saveProfile: vi.fn(),
  }),
}));

import { WorkspaceTopBar } from './WorkspaceTopBar';
import AppSidebar, { buildManageShortcuts } from './AppSidebar';
import { ManageSidebarSection } from './ManageSidebarSection';
import { CreatorWorkspaceTabs, resolveManageTabUrl } from './CreatorWorkspaceTabs';
import {
  clampDragOffsetX,
  computeDragSwapTarget,
  reorderWorkspaceTabs,
} from './useDraggableWorkspaceTabs';
import { QuotaOverviewCard } from '@client/features/settings/tabs/UsageTab';

afterEach(() => {
  authState.authenticated = true;
  authState.user.role = 'user';
  authState.user.canAccessManage = false;
  authState.user.accountType = 'c_user';
  authState.user.allowedProjects = [];
  authState.user.bizLine = '';
  authState.user.orgId = 0;
  authState.user.isSupplier = false;
  authState.quota.hasActiveKey = true;
  authState.quota.pointsAvailable = 199.7;
});

describe('WorkspaceTopBar', () => {
  it('renders streamlined user popover card with UID, quota card, theme toggle, and logout', () => {
    const html = renderToStaticMarkup(
      createElement(WorkspaceTopBar, {
        currentView: 'home',
        homeMode: 'generate',
        onOpenSettings: vi.fn(),
        defaultMenuOpen: true,
      }),
    );
    expect(html).not.toContain('创作工具');
    expect(html).toContain('UID user_1');
    expect(html).toContain('个人中心');
    expect(html).not.toContain('个人主页');
    expect(html).not.toContain('>概览<');
    expect(html).toContain('创作算力');
    expect(html).toContain('199.7 积分');
    expect(html).toContain('更换算力卡');
    expect(html).toContain('aria-label="切换为深色模式"');
    expect(html).toContain('退出登录');
    expect(html).not.toContain('算力流水明细');
    expect(html).not.toContain('API 与模型接入');
    expect(html).not.toContain('管理工作台');
    expect(html).not.toContain('创作资产与历史');
    expect(html).not.toContain('账号与安全');
    expect(html).not.toContain('快捷键指南');
    expect(html).not.toContain('模型设置');
    expect(html).not.toContain('AI接口与模型目录');
  });

  it('keeps enterprise admin popover streamlined and hides internal ent_ prefix', () => {
    const prevQuotaPrefix = authState.quota.keyPrefix;
    const prevEnterpriseMode = (authState.user as { enterpriseMode?: boolean }).enterpriseMode;
    authState.user.role = 'admin';
    authState.user.canAccessManage = true;
    authState.user.accountType = 'admin';
    (authState.user as { enterpriseMode?: boolean }).enterpriseMode = true;
    authState.quota.keyPrefix = 'ent_2';
    const html = renderToStaticMarkup(
      createElement(WorkspaceTopBar, {
        currentView: 'home',
        homeMode: 'generate',
        onOpenSettings: vi.fn(),
        defaultMenuOpen: true,
      }),
    );
    authState.quota.keyPrefix = prevQuotaPrefix;
    (authState.user as { enterpriseMode?: boolean }).enterpriseMode = prevEnterpriseMode;
    expect(html).toContain('超级管理员');
    expect(html).toContain('创作算力');
    expect(html).toContain('企业统配算力 · 实时结算');
    expect(html).toContain('调用明细');
    expect(html).not.toContain('ent_2');
    expect(html).not.toContain('管理工作台');
    expect(html).not.toContain('账号与安全');
    expect(html).not.toContain('AI接口与模型目录');
  });

  it('shows login button when unauthenticated', () => {
    authState.authenticated = false;
    const html = renderToStaticMarkup(
      createElement(WorkspaceTopBar, {
        currentView: 'skills',
        homeMode: 'generate',
        onOpenSettings: vi.fn(),
      }),
    );
    expect(html).toContain('Skill 技能');
    expect(html).toContain('>登录<');
    expect(html).not.toContain('199.7 积分');
  });
});

describe('buildManageShortcuts', () => {
  it('returns empty for C-end creator accounts', () => {
    const items = buildManageShortcuts(authState.user);
    expect(items).toEqual([]);
  });

  it('returns full management shortcuts for platform super admins', () => {
    const items = buildManageShortcuts({
      ...authState.user,
      role: 'admin',
      accountType: 'admin',
      canAccessManage: true,
    });
    const labels = items.map((item) => item.label);
    expect(labels).toEqual([
      '工作台',
      '阿里业务',
      '京东业务',
      '美团业务',
      '供应商管理',
      '业务规则',
      'AGI中心',
      'AI接口',
      '平台接口',
      '系统管理',
    ]);
    expect(items.find((item) => item.key === 'ali')?.children?.map((child) => child.label)).toEqual(['夸克引入']);
    expect(items.find((item) => item.key === 'jd')?.children?.map((child) => child.label)).toEqual(['京东图文', '京东视频']);
    expect(items.find((item) => item.key === 'meituan')?.children?.map((child) => child.label)).toEqual(['美团小说']);
  });

  it('scopes supplier shortcuts to authorized project and team management', () => {
    const items = buildManageShortcuts({
      ...authState.user,
      role: 'biz_lead',
      accountType: 'supplier',
      canAccessManage: true,
      isSupplier: true,
      bizLine: 'quark_supplier',
      orgId: 3,
      allowedProjects: ['quark_account'],
    });
    expect(items.map((item) => item.label)).toEqual([
      '工作台',
      '阿里业务',
      '团队管理',
    ]);
    expect(items.find((item) => item.key === 'ali')?.children?.map((child) => child.label)).toEqual(['夸克引入']);
  });
});

describe('unified sidebar presentation', () => {
  it('separates creative tools from permitted management sections and keeps responsive navigation icons', () => {
    authState.user.role = 'admin';
    authState.user.accountType = 'admin';
    authState.user.canAccessManage = true;
    const items = buildManageShortcuts(authState.user);

    const manageHtml = renderToStaticMarkup(
      createElement(ManageSidebarSection, {
        items,
        collapsed: false,
        showLabel: true,
      }),
    );
    expect(manageHtml).toContain('管理中心');
    expect(manageHtml).toContain('border-t');
    expect(manageHtml).toContain('工作台');
    const collapsed = renderToStaticMarkup(createElement(ManageSidebarSection, { items, collapsed: true, showLabel: false }));
    expect(collapsed).toContain('<select aria-label="平台业务"');
    expect(collapsed).toContain('<optgroup label="阿里业务">');
    expect(collapsed).toContain('夸克引入</option>');
    expect(collapsed).toContain('京东图文</option>');
    expect(collapsed).toContain('京东视频</option>');
    expect(collapsed).toContain('美团小说</option>');
    expect(collapsed).toContain('平台接口</option>');
    expect(manageHtml).toContain('平台业务');
    expect(manageHtml).toContain('业务治理');
    expect(manageHtml).toContain('中台与系统');
    expect(manageHtml).toContain('var(--shell-nav-font');

    const sidebarHtml = renderToStaticMarkup(
      createElement(AppSidebar, {
        currentView: 'home',
        onNavigateHub: vi.fn(),
        onNavigateAssets: vi.fn(),
        onNavigateCanvas: vi.fn(),
        canvasHomeActive: false,
        onNavigateSkills: vi.fn(),
        onOpenSettings: vi.fn(),
        onOpenSession: vi.fn(),
        onCreateConversation: vi.fn(),
      }),
    );
    expect(sidebarHtml).toContain('创作空间');
    expect(sidebarHtml).toContain('管理中心');
    expect(sidebarHtml).toContain('border-t');
    expect(sidebarHtml).toContain('var(--shell-nav-font');
    expect(sidebarHtml).toContain('M7.1 5.3h9.8');
    expect(sidebarHtml).toContain('cx="7" cy="7" r="3"');
    expect(sidebarHtml).toContain('sidebar.history.heading');
    expect(sidebarHtml).toContain('sidebar.history.noHistory');
  });
});

describe('CreatorWorkspaceTabs & drag reorder', () => {
  it('renders Chrome-style bottom-docked tabs with draggable attributes and no overlaid history button', () => {
    const html = renderToStaticMarkup(
      createElement(CreatorWorkspaceTabs, {
        currentView: 'canvas',
        homeMode: 'canvas',
        onNavigateHub: vi.fn(),
        onNavigateCanvas: vi.fn(),
        onNavigateSkills: vi.fn(),
        onNavigateAssets: vi.fn(),
        onOpenSession: vi.fn(),
      }),
    );
    expect(html).toContain('beike-chrome-strip');
    expect(html).toContain('beike-chrome-tab is-active');
    expect(html).toContain('data-workspace-tab-id="creator:canvas"');
    expect(html).toContain('无限画布');
    expect(html).not.toContain('历史对话');
  });

  it('reorders tabs cleanly across left/right and boundary drags while preserving items', () => {
    const sample = [
      { id: 't1', title: 'AI创作' },
      { id: 't2', title: '无限画布' },
      { id: 't3', title: '账号提报' },
    ];
    expect(reorderWorkspaceTabs(sample, 't1', 't3').map((t) => t.id)).toEqual(['t2', 't3', 't1']);
    expect(reorderWorkspaceTabs(sample, 't3', 't1').map((t) => t.id)).toEqual(['t3', 't1', 't2']);
    expect(reorderWorkspaceTabs(sample, 't2', 't2')).toBe(sample);
    expect(reorderWorkspaceTabs(sample, 't2', 'missing')).toBe(sample);
  });

  it('computes Chrome TabStrip 50%-center swap thresholds and track boundary clamping', () => {
    const slots = [
      { id: 't1', offsetLeft: 12, width: 160 },
      { id: 't2', offsetLeft: 172, width: 160 },
      { id: 't3', offsetLeft: 332, width: 160 },
    ];
    // 向右拖动 t1：右边缘未过 t2 中线 (172+80=252) 不换位；越过则交换
    expect(computeDragSwapTarget(slots, 't1', 90, 250)).toBeNull();
    expect(computeDragSwapTarget(slots, 't1', 94, 254)).toBe('t2');
    // 快速跨越多标签：右边缘越过 t3 中线 (332+80=412) 直接返回 t3
    expect(computeDragSwapTarget(slots, 't1', 260, 420)).toBe('t3');
    // 向左拖动 t3：左边缘越过 t2 中线 (252) 或 t1 中线 (92)
    expect(computeDragSwapTarget(slots, 't3', 253, 413)).toBeNull();
    expect(computeDragSwapTarget(slots, 't3', 250, 410)).toBe('t2');
    expect(computeDragSwapTarget(slots, 't3', 88, 248)).toBe('t1');
    // 轨道边界限制：防止滑出左右边距
    expect(clampDragOffsetX(-200, 172, 160, 12, 492)).toBe(-160);
    expect(clampDragOffsetX(300, 172, 160, 12, 492)).toBe(160);
  });

  it('normalizes manage tab hrefs with single /manage prefix when jumping from creator surface', () => {
    expect(resolveManageTabUrl('/ali/quark/accounts', '')).toBe('/manage/quark/accounts');
    expect(resolveManageTabUrl('/ali/quark/accounts?page=2', '')).toBe('/manage/quark/accounts?page=2');
    expect(resolveManageTabUrl('/manage/tech/ai/channels', '')).toBe('/manage/ai/channels');
    expect(resolveManageTabUrl('', 'https://aigc.example.com')).toBe(
      'https://aigc.example.com/manage/',
    );
    expect(resolveManageTabUrl('meituan/novel/books', 'https://aigc.example.com')).toBe(
      'https://aigc.example.com/manage/novel/books',
    );
  });
});

describe('QuotaOverviewCard layout', () => {
  it('removes redundant 算力配额 status header while preserving metrics and usage logs button', () => {
    const html = renderToStaticMarkup(createElement(QuotaOverviewCard));
    expect(html).not.toContain('算力配额');
    expect(html).not.toContain('正常可用');
    expect(html).not.toContain('待分配');
    expect(html).toContain('可用积分');
    expect(html).toContain('已消耗积分');
    expect(html).toContain('总额度配额');
    expect(html).toContain('调用明细');
  });
});
