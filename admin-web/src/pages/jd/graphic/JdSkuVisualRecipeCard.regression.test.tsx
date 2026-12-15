import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { JdPreviewPromptResponse } from '@/services/manage/types';

type EffectCleanup = (() => void) | undefined;

type EffectEntry = {
  deps?: unknown[];
  cleanup?: EffectCleanup;
};

const hookRuntime = vi.hoisted(() => {
  let cursor = 0;
  const slots: unknown[] = [];
  const pendingEffects: Array<{ slotIdx: number; fn: () => EffectCleanup }> =
    [];
  let queryData: JdPreviewPromptResponse | undefined;
  let lastPreviewQueryEnabled: boolean | undefined;

  const depsChanged = (prev?: unknown[], next?: unknown[]) => {
    if (!prev || !next) return true;
    if (prev.length !== next.length) return true;
    for (let i = 0; i < prev.length; i += 1) {
      if (!Object.is(prev[i], next[i])) return true;
    }
    return false;
  };

  return {
    reset(initialQueryData?: JdPreviewPromptResponse) {
      cursor = 0;
      slots.length = 0;
      pendingEffects.length = 0;
      queryData = initialQueryData;
      lastPreviewQueryEnabled = undefined;
    },
    setQueryData(next?: JdPreviewPromptResponse) {
      queryData = next;
    },
    getQueryData() {
      return queryData;
    },
    setPreviewQueryEnabled(enabled?: boolean) {
      lastPreviewQueryEnabled = enabled;
    },
    getLastPreviewQueryEnabled() {
      return lastPreviewQueryEnabled;
    },
    getHookSlotCount() {
      return cursor;
    },
    beginRender() {
      cursor = 0;
      pendingEffects.length = 0;
    },
    flushEffects() {
      for (const item of pendingEffects) {
        const entry = slots[item.slotIdx] as EffectEntry;
        if (typeof entry.cleanup === 'function') {
          entry.cleanup();
        }
        entry.cleanup = item.fn();
      }
      pendingEffects.length = 0;
    },
    useState<T>(
      initial: T | (() => T),
    ): [T, (next: T | ((p: T) => T)) => void] {
      const idx = cursor++;
      if (!(idx in slots)) {
        slots[idx] =
          typeof initial === 'function' ? (initial as () => T)() : initial;
      }
      const setState = (next: T | ((p: T) => T)) => {
        const prev = slots[idx] as T;
        slots[idx] =
          typeof next === 'function' ? (next as (p: T) => T)(prev) : next;
      };
      return [slots[idx] as T, setState];
    },
    useRef<T>(initial: T): { current: T } {
      const idx = cursor++;
      if (!(idx in slots)) {
        slots[idx] = { current: initial };
      }
      return slots[idx] as { current: T };
    },
    useCallback<T extends (...args: never[]) => unknown>(
      fn: T,
      deps: unknown[],
    ): T {
      const idx = cursor++;
      const prev = slots[idx] as { fn: T; deps: unknown[] } | undefined;
      if (!prev || depsChanged(prev.deps, deps)) {
        slots[idx] = { fn, deps };
      }
      return (slots[idx] as { fn: T }).fn;
    },
    useMemo<T>(factory: () => T, deps: unknown[]): T {
      const idx = cursor++;
      const prev = slots[idx] as { val: T; deps: unknown[] } | undefined;
      if (!prev || depsChanged(prev.deps, deps)) {
        slots[idx] = { val: factory(), deps };
      }
      return (slots[idx] as { val: T }).val;
    },
    useEffect(fn: () => EffectCleanup, deps?: unknown[]) {
      const idx = cursor++;
      const prev = slots[idx] as EffectEntry | undefined;
      if (!prev || depsChanged(prev.deps, deps)) {
        slots[idx] = { deps, cleanup: prev?.cleanup };
        pendingEffects.push({ slotIdx: idx, fn });
      }
    },
  };
});

vi.mock('react', async () => {
  const actual = await vi.importActual<typeof import('react')>('react');
  return {
    ...actual,
    default: {
      ...actual,
      useState: hookRuntime.useState,
      useRef: hookRuntime.useRef,
      useCallback: hookRuntime.useCallback,
      useMemo: hookRuntime.useMemo,
      useEffect: hookRuntime.useEffect,
    },
    useState: hookRuntime.useState,
    useRef: hookRuntime.useRef,
    useCallback: hookRuntime.useCallback,
    useMemo: hookRuntime.useMemo,
    useEffect: hookRuntime.useEffect,
  };
});

vi.mock('@tanstack/react-query', () => ({
  useQuery: (opts: { queryKey: unknown[]; enabled?: boolean }) => {
    const isRecipe = opts.queryKey[0] === 'jd-graphic-content-recipe';
    if (!isRecipe) {
      hookRuntime.setPreviewQueryEnabled(opts.enabled);
    }
    return {
      data: isRecipe
        ? null
        : opts.enabled === false
          ? undefined
          : hookRuntime.getQueryData(),
      isLoading: false,
      isFetching: false,
      isFetched: true,
      refetch: vi.fn(),
    };
  },
  useQueryClient: () => ({
    invalidateQueries: vi.fn(),
  }),
}));

vi.mock('@umijs/max', () => ({
  history: { push: vi.fn(), replace: vi.fn() },
  useAccess: () => ({ canAuditData: true, canDeleteData: true }),
}));

vi.mock('antd', async () => {
  const actual = await vi.importActual<typeof import('antd')>('antd');
  return {
    ...actual,
    theme: {
      ...actual.theme,
      useToken: () => ({
        token: {
          colorBorderSecondary: '#e5e7eb',
          colorBgContainer: '#ffffff',
          colorText: '#111827',
          colorTextSecondary: '#4b5563',
          colorTextTertiary: '#9ca3af',
          colorFillQuaternary: '#f9fafb',
          colorPrimary: '#1677ff',
          colorPrimaryBg: '#e6f4ff',
          colorPrimaryBorder: '#91caff',
          colorSuccess: '#52c41a',
          colorWarning: '#faad14',
          colorBorder: '#d9d9d9',
          colorSplit: '#f0f0f0',
          green4: '#95de64',
        },
      }),
    },
  };
});

import {
  type JdRecipeSkipState,
  reduceRecipeSkipState,
} from './JdGraphicSplitView';
import {
  JdSkuVisualRecipeCard,
  type JdSkuVisualRecipeCardProps,
} from './JdSkuVisualRecipeCard';

function invokeCard(props: JdSkuVisualRecipeCardProps) {
  return (JdSkuVisualRecipeCard as (p: JdSkuVisualRecipeCardProps) => unknown)(
    props,
  );
}

describe('JdSkuVisualRecipeCard 与 JdGraphicSplitView 防死循环回归', () => {
  beforeEach(() => {
    hookRuntime.reset({
      status: 'SKIPPED',
      skipped: true,
      skipReason: '当前商品缺少匹配户外场景空镜',
    });
  });

  it('父组件每次渲染传入新内联 onSkipStateChange 引用时，useEffect 不重复触发导致死循环', () => {
    const calls: Array<{ round: number; skipped: boolean; reason?: string }> =
      [];

    // 模拟 JdGraphicSplitView 连续 8 次渲染并每次生成全新箭头函数
    for (let round = 1; round <= 8; round += 1) {
      const inlineCallback = (skipped: boolean, reason?: string) => {
        calls.push({ round, skipped, reason });
      };
      hookRuntime.beginRender();
      invokeCard({
        skuId: 3992,
        slotIndex: 1,
        onSkipStateChange: inlineCallback,
        onOpenAssetLibrary: () => {},
      });
      hookRuntime.flushEffects();
    }

    // 仅在首次挂载触发 1 次，后续 7 次父组件重渲染绝不再次触发
    expect(calls).toHaveLength(1);
    expect(calls[0]).toEqual({
      round: 1,
      skipped: true,
      reason: '当前商品缺少匹配户外场景空镜',
    });

    // 切换到槽位 2 时，即使 skipped/reason 文案相同，也能通过最新 ref 通知父组件更新对应槽位 key
    const latestCalls: Array<{ skipped: boolean; reason?: string }> = [];
    hookRuntime.beginRender();
    invokeCard({
      skuId: 3992,
      slotIndex: 2,
      onSkipStateChange: (skipped: boolean, reason?: string) => {
        latestCalls.push({ skipped, reason });
      },
      onOpenAssetLibrary: () => {},
    });
    hookRuntime.flushEffects();

    expect(latestCalls).toEqual([
      { skipped: true, reason: '当前商品缺少匹配户外场景空镜' },
    ]);

    // 后端返回不再 skipped 时，触发一次更新并同步最新状态
    hookRuntime.setQueryData({ status: 'OK', skipped: false, skipReason: '' });
    hookRuntime.beginRender();
    invokeCard({
      skuId: 3992,
      slotIndex: 2,
      onSkipStateChange: (skipped: boolean, reason?: string) => {
        latestCalls.push({ skipped, reason });
      },
      onOpenAssetLibrary: () => {},
    });
    hookRuntime.flushEffects();

    expect(latestCalls).toEqual([
      { skipped: true, reason: '当前商品缺少匹配户外场景空镜' },
      { skipped: false, reason: '' },
    ]);
  });

  it('reduceRecipeSkipState 在 key/skipped/reason 值相同时保持引用不变（短路避免无效重渲染）', () => {
    const initial: JdRecipeSkipState = {
      key: '3992-1',
      skipped: true,
      reason: '缺场景',
    };

    const sameRef = reduceRecipeSkipState(initial, '3992-1', true, '缺场景');
    expect(sameRef).toBe(initial);

    const changedReason = reduceRecipeSkipState(
      initial,
      '3992-1',
      true,
      '缺人设',
    );
    expect(changedReason).not.toBe(initial);
    expect(changedReason).toEqual({
      key: '3992-1',
      skipped: true,
      reason: '缺人设',
    });

    const changedSlot = reduceRecipeSkipState(
      initial,
      '3992-2',
      true,
      '缺场景',
    );
    expect(changedSlot).not.toBe(initial);
    expect(changedSlot).toEqual({
      key: '3992-2',
      skipped: true,
      reason: '缺场景',
    });

    const emptyKey = reduceRecipeSkipState(initial, '', false, '');
    expect(emptyKey).toBe(initial);
  });

  it('orchestrateTriggered=false 时不触发 preview 请求，渲染待编排引导且切换后 Hooks 顺序完全稳定', () => {
    hookRuntime.reset(undefined);
    const triggerSpy = vi.fn();

    const collectElements = (
      node: unknown,
      out: Array<{ type: unknown; props: Record<string, unknown> }> = [],
    ) => {
      if (!node || typeof node !== 'object') return out;
      if (Array.isArray(node)) {
        for (const item of node) collectElements(item, out);
        return out;
      }
      const el = node as { type?: unknown; props?: Record<string, unknown> };
      if ('props' in el && el.props) {
        out.push({ type: el.type, props: el.props });
        if (el.props.children !== undefined) {
          collectElements(el.props.children, out);
        }
      }
      return out;
    };

    const collectText = (node: unknown): string => {
      if (typeof node === 'string' || typeof node === 'number') {
        return String(node);
      }
      if (!node || typeof node !== 'object') return '';
      if (Array.isArray(node)) return node.map(collectText).join('');
      const el = node as { props?: { children?: unknown } };
      return el.props?.children !== undefined
        ? collectText(el.props.children)
        : '';
    };

    // 第 1 轮：orchestrateTriggered=false，不发请求且展示引导与触发按钮
    hookRuntime.beginRender();
    const pendingTree = invokeCard({
      skuId: 555,
      slotIndex: 1,
      orchestrateTriggered: false,
      onTriggerOrchestrate: triggerSpy,
      onOpenAssetLibrary: () => {},
    });
    hookRuntime.flushEffects();
    const hookCountBefore = hookRuntime.getHookSlotCount();

    expect(hookRuntime.getLastPreviewQueryEnabled()).toBe(false);
    const pendingText = collectText(pendingTree);
    expect(pendingText).toContain('待执行 Prompt 编排');
    expect(pendingText).toContain('按商品执行 Prompt 编排');

    const elements = collectElements(pendingTree);
    const triggerBtn = elements.find(
      (el) =>
        typeof el.props.onClick === 'function' &&
        collectText(el.props.children).includes('按商品执行 Prompt 编排'),
    );
    expect(triggerBtn).toBeDefined();
    (triggerBtn?.props.onClick as (() => void) | undefined)?.();
    expect(triggerSpy).toHaveBeenCalledTimes(1);

    // 第 2 轮：切换 orchestrateTriggered=true 并加载完整穿戴数据，Hooks 数量与顺序保持完全一致
    hookRuntime.setQueryData({
      status: 'OK',
      productMode: 'wearable',
      body_zone: 'upper_body',
      selected_assets: {
        persona_card: {
          title: '24岁东亚男性素人',
          gender: 'male',
          age_group: 'young_adult',
          fileUrl: '/api/jd/graphic/visual-assets/files/persona_card/m1.png',
        },
        env_sheet: {
          title: '户外日间柔光空镜 · 视角 01/10',
          fileUrl: '/api/jd/graphic/visual-assets/files/env_sheet/v1.png',
        },
      },
      shots_plan: [
        {
          shot_index: 1,
          shot_scale: 'CHEST_HALF',
          shot_label: '胸上半身',
          pose_url: '/api/jd/graphic/visual-assets/files/pose_single/p1.png',
          env_url: '/api/jd/graphic/visual-assets/files/env_sheet/v1.png',
          head_and_gaze: '微偏12°平视镜头',
        },
      ],
    });
    hookRuntime.beginRender();
    const activeTree = invokeCard({
      skuId: 555,
      slotIndex: 1,
      orchestrateTriggered: true,
      onTriggerOrchestrate: triggerSpy,
      onOpenAssetLibrary: () => {},
    });
    hookRuntime.flushEffects();

    expect(hookRuntime.getHookSlotCount()).toBe(hookCountBefore);
    expect(hookRuntime.getLastPreviewQueryEnabled()).toBe(true);
    const activeText = collectText(activeTree);
    expect(activeText).toContain('② 出镜素人骨相与神态档案');
    expect(activeText).toContain('素人骨相档案');
    expect(activeText).not.toContain('人物三视图');
    expect(activeText).not.toContain('人物骨相与提示词');
    expect(activeText).toContain('③ 苹果相机取景与四镜参考配方');
    expect(activeText).toContain('户外日间柔光空镜');
    expect(activeText).not.toContain('③ 场景空镜');
    expect(activeText).not.toContain('④ 人物动作');
    expect(activeText).not.toContain('⑤ 最终相机构图规划');
    expect(activeText).not.toContain('槽位 #');
    expect(activeText).not.toContain('多模态看图重整合');
    expect(activeText).not.toContain('锁脸出镜');

    // 第 3 轮：切换到器物模式，人物多视图收敛为单行紧凑条且 Hooks 数量保持一致
    hookRuntime.setQueryData({
      status: 'OK',
      productMode: 'object',
      body_zone: 'object',
      selected_assets: {
        env_sheet: {
          title: '露营木桌自然光 · 视角 01/04',
          fileUrl: '/api/jd/graphic/visual-assets/files/env_sheet/obj1.png',
        },
      },
      shots_plan: [
        {
          shot_index: 1,
          shot_scale: 'OBJ_HERO',
          shot_label: '台面主视觉',
          pose_url:
            '/api/jd/graphic/visual-assets/files/pose_single/obj_p1.png',
          env_url: '/api/jd/graphic/visual-assets/files/env_sheet/obj1.png',
        },
      ],
    });
    hookRuntime.beginRender();
    const objectTree = invokeCard({
      skuId: 1,
      slotIndex: 1,
      orchestrateTriggered: true,
      onTriggerOrchestrate: triggerSpy,
      onOpenAssetLibrary: () => {},
    });
    hookRuntime.flushEffects();

    expect(hookRuntime.getHookSlotCount()).toBe(hookCountBefore);
    const objectText = collectText(objectTree);
    expect(objectText).toContain('② 出镜素人骨相与神态档案');
    expect(objectText).toContain('器物模式 · 免人物出镜');
    expect(objectText).not.toContain('素人骨相档案');
    expect(objectText).not.toContain('人物骨相与提示词');
    expect(objectText).toContain('露营木桌自然光');

    // 第 4 轮：包含摄影师取景预览图与焦段倍数的配方，Hooks 数量仍保持一致且渲染切换器与倍数标签
    hookRuntime.setQueryData({
      status: 'OK',
      productMode: 'wearable',
      body_zone: 'upper_body',
      selected_assets: {
        persona_card: {
          title: '24岁东亚男性素人',
          gender: 'male',
          age_group: 'young_adult',
          prompt_only: true,
          face_bone: '清晰下颌线，鼻梁自然立体',
          skin_texture: '原生暖黄肤质保留毛孔',
          hair: '自然微碎短发',
          vibe_keywords: ['松弛户外', '干净阳光'],
          distilled_appearance_cn: '24岁东亚男性素人，骨相干净清爽',
          expression_management: '嘴角微扬松弛浅笑，不盯镜头',
          micro_action_rules: '抬手轻拉衣领拉链',
        },
        env_sheet: {
          title: '老小区林荫坡道',
          space_type: 'outdoor_street',
          fileUrl: '/api/jd/graphic/visual-assets/files/env_sheet/e1.png',
        },
      },
      shots_plan: [
        {
          shot_index: 1,
          shot_scale: 'FULL_BODY',
          shot_label: '林荫石阶全身',
          zoom_factor: '1x',
          focal_equiv: '26mm f/2.8',
          composition_rule: '左三分坐姿 + 右侧留白',
          pose_family: 'walk_stride',
          gaze_mode: 'candid_away',
          expression_vibe: 'breezy_calm',
          prop_tag: 'backpack_strap',
          pose_url: '/api/jd/graphic/visual-assets/files/pose_single/p1.png',
          recomposed_pose_url:
            '/api/jd/graphic/visual-assets/files/composed_preview/sku_1_slot_1/shot_01_pose.png',
          viewfinder_url:
            '/api/jd/graphic/visual-assets/files/composed_preview/sku_1_slot_1/shot_01_viewfinder.png',
          env_url: '/api/jd/graphic/visual-assets/files/env_sheet/e1.png',
        },
      ],
    });
    hookRuntime.beginRender();
    const photoTree = invokeCard({
      skuId: 1,
      slotIndex: 1,
      orchestrateTriggered: true,
      onTriggerOrchestrate: triggerSpy,
      onOpenAssetLibrary: () => {},
    });
    hookRuntime.flushEffects();

    expect(hookRuntime.getHookSlotCount()).toBe(hookCountBefore);
    const photoText = collectText(photoTree);
    const photoTreeJson = JSON.stringify(photoTree);
    expect(photoTreeJson).toContain('相机取景');
    expect(photoTreeJson).toContain('动作线稿');
    expect(photoTreeJson).toContain('场景空镜');
    expect(photoTreeJson).toContain('shot_01_viewfinder.png');
    expect(photoText).toContain('1x');
    expect(photoText).toContain('26mm f/2.8');
    expect(photoText).toContain('左三分坐姿 + 右侧留白');
    expect(photoText).toContain('24岁东亚男性素人');
    expect(photoText).toContain('素人骨相档案');
  });

  it('动作线稿视图对无线稿格展示柔和占位卡（区分细节微距与自由抓拍）并展示弹性路由徽章', () => {
    const collectText = (node: unknown): string => {
      if (typeof node === 'string' || typeof node === 'number') {
        return String(node);
      }
      if (!node || typeof node !== 'object') return '';
      if (Array.isArray(node)) return node.map(collectText).join('');
      const el = node as { props?: { children?: unknown } };
      return el.props?.children !== undefined
        ? collectText(el.props.children)
        : '';
    };

    hookRuntime.reset({
      status: 'OK',
      productMode: 'wearable',
      body_zone: 'footwear',
      route_mode: 'wearable-elastic-7ref',
      selected_assets: {
        env_sheet: {
          title: '公园石板步道',
          fileUrl: '/api/jd/graphic/visual-assets/files/env_sheet/e1.png',
        },
        pose_urls: [
          '/api/jd/graphic/visual-assets/files/pose_single/p2.png',
          '/api/jd/graphic/visual-assets/files/pose_single/p3.png',
        ],
      },
      shots_plan: [
        {
          shot_index: 1,
          shot_scale: 'FULL_BODY',
          shot_label: '全身穿搭',
          use_pose_ref: false,
          env_url: '/api/jd/graphic/visual-assets/files/env_sheet/e1.png',
        },
        {
          shot_index: 2,
          shot_scale: 'THREE_QUARTER',
          shot_label: '七分全身',
          use_pose_ref: true,
          pose_uid: 'pose:P2',
          pose_url: '/api/jd/graphic/visual-assets/files/pose_single/p2.png',
          env_url: '/api/jd/graphic/visual-assets/files/env_sheet/e2.png',
        },
        {
          shot_index: 3,
          shot_scale: 'LOW_ANGLE_SHOE',
          shot_label: '低机位拍鞋',
          use_pose_ref: true,
          pose_uid: 'pose:P3',
          pose_url: '/api/jd/graphic/visual-assets/files/pose_single/p3.png',
          env_url: '/api/jd/graphic/visual-assets/files/env_sheet/e3.png',
        },
        {
          shot_index: 4,
          shot_scale: 'MACRO_DETAIL',
          shot_label: '细节微距',
          use_pose_ref: false,
          env_url: '/api/jd/graphic/visual-assets/files/env_sheet/e4.png',
        },
      ],
    });

    // 非 compactAudit 模式默认 viewfinder，但因无 viewfinderUrl 会自动回落到 recomposed（动作线稿）
    hookRuntime.beginRender();
    const tree = invokeCard({
      skuId: 4331,
      slotIndex: 1,
      orchestrateTriggered: true,
      onOpenAssetLibrary: () => {},
    });
    hookRuntime.flushEffects();

    const text = collectText(tree);
    expect(text).toContain('7图弹性（2线稿+1自由+1微距）');
    expect(text).toContain('自由抓拍');
    expect(text).toContain('无线稿发挥');
    expect(text).toContain('细节微距');
    expect(text).toContain('免线稿直拍');

    // 验证 preview 组中仅包含 2 张实际存在的线稿 URL，不含空项也不含重复项
    const json = JSON.stringify(tree);
    expect(json).toContain('p2.png');
    expect(json).toContain('p3.png');
    const p2Matches = json.match(/pose_single\/p2\.png/g) || [];
    // 1 次在 JdImagePreviewGroup rawUrls + 1 次在第 2 格 JdGridPreviewImage，不会错贴到第 1 格
    expect(p2Matches.length).toBe(2);
  });

  it('recipe-grid-1ref 摄影剧本四宫格模式渲染 4 格分镜蓝图与唯一多视图锚点（0 原图）', () => {
    const collectText = (node: unknown): string => {
      if (typeof node === 'string' || typeof node === 'number') {
        return String(node);
      }
      if (!node || typeof node !== 'object') return '';
      if (Array.isArray(node)) return node.map(collectText).join('');
      const el = node as { props?: { children?: unknown } };
      return el.props?.children !== undefined
        ? collectText(el.props.children)
        : '';
    };

    hookRuntime.reset({
      status: 'OK',
      productMode: 'wearable',
      body_zone: 'upper_body',
      route_mode: 'recipe-grid-1ref',
      recipe_uid: 'recipe:rcp_outerwear_10',
      recipe_title: '夜色石墙直闪少年实拍',
      style_cluster: '夜景闪光街拍',
      tone_key: 'punchy_flash',
      sensor_preset: 'cool_ccd',
      shots_plan: [
        {
          shot_index: 1,
          shot_scale: 'FULL_BODY',
          shot_label: '街头全身',
          action_and_hands: '夜晚路灯下自然侧身站立，双手微插兜',
        },
        {
          shot_index: 2,
          shot_scale: 'CHEST_HALF',
          shot_label: '胸上近景',
          action_and_hands: '微偏头看向街侧，展示前胸徽标与拉链质感',
        },
        {
          shot_index: 3,
          shot_scale: 'THREE_QUARTER',
          shot_label: '石阶动态',
          action_and_hands: '单脚轻踩石阶边缘转身前行抓拍',
        },
        {
          shot_index: 4,
          shot_scale: 'MACRO_DETAIL',
          shot_label: '细节特写',
          action_and_hands: '无头胸前面料压线与防风立领特写',
        },
      ],
    });

    hookRuntime.beginRender();
    const firstTree = invokeCard({
      skuId: 7788,
      slotIndex: 1,
      orchestrateTriggered: true,
      onOpenAssetLibrary: () => {},
    });
    hookRuntime.flushEffects();
    const hooksCount = hookRuntime.getHookSlotCount();

    const text = collectText(firstTree);
    expect(text).toContain('剧本四宫格（1参考图）');
    expect(text).toContain('夜色石墙直闪少年实拍');
    expect(text).toContain('夜景闪光街拍');
    expect(text).toContain('影调:夜景直闪');
    expect(text).toContain('微柔化:cool_ccd');
    expect(text).toContain('严格仅传 @图1 商品多视图（0原图）');
    expect(text).toContain('街头全身');
    expect(text).toContain('胸上近景');
    expect(text).not.toContain('动作线稿');
    expect(text).not.toContain('场景空镜');

    // 切换 compactAudit 模式时 Hooks 数量同样保持严格一致
    hookRuntime.beginRender();
    const compactTree = invokeCard({
      skuId: 7788,
      slotIndex: 1,
      compactAudit: true,
      orchestrateTriggered: true,
      onOpenAssetLibrary: () => {},
    });
    hookRuntime.flushEffects();
    expect(hookRuntime.getHookSlotCount()).toBe(hooksCount);
    expect(collectText(compactTree)).toContain('剧本四宫格（1参考图）');
  });
});
