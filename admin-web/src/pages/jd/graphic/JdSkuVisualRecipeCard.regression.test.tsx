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
    },
    setQueryData(next?: JdPreviewPromptResponse) {
      queryData = next;
    },
    getQueryData() {
      return queryData;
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
  useQuery: (opts: { queryKey: unknown[] }) => {
    const isRecipe = opts.queryKey[0] === 'jd-graphic-content-recipe';
    return {
      data: isRecipe ? null : hookRuntime.getQueryData(),
      isLoading: false,
      isFetched: true,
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
});
