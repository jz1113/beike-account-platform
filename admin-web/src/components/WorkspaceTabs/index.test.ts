import { describe, expect, it, vi } from 'vitest';

vi.mock('@umijs/max', () => ({
  history: { push: vi.fn() },
  useLocation: () => ({ pathname: '/dashboard/workplace', search: '' }),
  useModel: () => ({ initialState: { currentUser: { userid: 'ent_1' } } }),
}));

vi.mock('@/components/BrandLogo', () => ({
  BrandLogo: () => null,
}));

vi.mock('@/components/UnifiedNavIcons', () => ({
  AdminShieldIcon: () => null,
  AgiCpuIcon: () => null,
  ApiPlugIcon: () => null,
  AssetsFolderIcon: () => null,
  CanvasNodesIcon: () => null,
  CreateStarIcon: () => null,
  RulesSlidersIcon: () => null,
  SkillWandIcon: () => null,
  SupplierBuildingIcon: () => null,
  WorkplaceGridIcon: () => null,
}));

vi.mock('@/requestErrorConfig', () => ({
  resolveUnifiedRootUrl: (path: string) => path,
}));

import {
  clampDragOffsetX,
  computeDragSwapTarget,
  reorderWorkspaceTabs,
  resolveInternalManageRoute,
} from './index';

describe('WorkspaceTabs reorderWorkspaceTabs', () => {
  it('moves dragged tab to target position while preserving relative order', () => {
    const sample = [
      { id: 'creator:create', title: 'AI创作' },
      { id: 'manage:/ali/quark/accounts', title: '账号提报' },
      { id: 'manage:/tech/ai/keys', title: '算力卡密' },
    ];
    expect(
      reorderWorkspaceTabs(
        sample,
        'creator:create',
        'manage:/tech/ai/keys',
      ).map((item) => item.id),
    ).toEqual([
      'manage:/ali/quark/accounts',
      'manage:/tech/ai/keys',
      'creator:create',
    ]);
    expect(
      reorderWorkspaceTabs(
        sample,
        'manage:/tech/ai/keys',
        'creator:create',
      ).map((item) => item.id),
    ).toEqual([
      'manage:/tech/ai/keys',
      'creator:create',
      'manage:/ali/quark/accounts',
    ]);
    expect(
      reorderWorkspaceTabs(sample, 'creator:create', 'creator:create'),
    ).toBe(sample);
    expect(reorderWorkspaceTabs(sample, 'creator:create', 'unknown')).toBe(
      sample,
    );
  });

  it('strips redundant /manage prefix before internal Umi history navigation', () => {
    expect(resolveInternalManageRoute('/manage/ali/quark/accounts')).toBe(
      '/ali/quark/accounts',
    );
    expect(resolveInternalManageRoute('/ali/quark/accounts?page=2')).toBe(
      '/ali/quark/accounts?page=2',
    );
    expect(resolveInternalManageRoute('/manage')).toBe('/dashboard/workplace');
    expect(resolveInternalManageRoute('')).toBe('/dashboard/workplace');
  });

  it('computes Chrome TabStrip 50%-center swap targets and clamps drag offsets', () => {
    const slots = [
      { id: 't1', offsetLeft: 12, width: 160 },
      { id: 't2', offsetLeft: 172, width: 160 },
    ];
    expect(computeDragSwapTarget(slots, 't1', 90, 250)).toBeNull();
    expect(computeDragSwapTarget(slots, 't1', 96, 256)).toBe('t2');
    expect(computeDragSwapTarget(slots, 't2', 90, 250)).toBe('t1');
    expect(clampDragOffsetX(-50, 12, 160, 12, 332)).toBe(0);
    expect(clampDragOffsetX(220, 12, 160, 12, 332)).toBe(160);
  });
});
