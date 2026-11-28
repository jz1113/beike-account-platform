import { GlobalOutlined } from '@ant-design/icons';
import { useAccess, useSearchParams } from '@umijs/max';
import { Space } from 'antd';
import React, { useMemo } from 'react';
import {
  type QuarkPillItem,
  QuarkPillTrack,
} from '@/pages/quark/components/QuarkPillTrack';
import type { GovernanceBizLine } from '@/services/novel/types';
import {
  BIZ_SCOPE_META,
  BIZ_SCOPE_ORDER,
  type ConcreteGovernanceBiz,
} from './GovernanceScopeBar';

export type GovernanceProjectKey = 'all' | ConcreteGovernanceBiz;

const GOV_BIZ_STORAGE_KEY = 'beike_governance_selected_biz';

interface BizMeta {
  key: GovernanceProjectKey;
  label: string;
  icon?: React.ReactNode;
}

const ALL_BIZ_OPTIONS: BizMeta[] = BIZ_SCOPE_ORDER.map((key) => {
  const meta = BIZ_SCOPE_META[key];
  return {
    key,
    label: meta.label,
    icon: meta.icon,
  };
});

function readRememberedBiz(): GovernanceProjectKey | null {
  try {
    const val = sessionStorage.getItem(GOV_BIZ_STORAGE_KEY);
    if (
      val === 'all' ||
      val === 'quark_account' ||
      val === 'meituan_novel' ||
      val === 'jd_graphic' ||
      val === 'jd_video'
    ) {
      return val;
    }
  } catch {
    // 忽略无痕模式或受限存储异常
  }
  return null;
}

function writeRememberedBiz(val: GovernanceProjectKey): void {
  try {
    sessionStorage.setItem(GOV_BIZ_STORAGE_KEY, val);
  } catch {
    // 忽略存储异常
  }
}

export function isConcreteGovernanceBiz(
  biz: GovernanceProjectKey,
): biz is ConcreteGovernanceBiz {
  return biz !== 'all';
}

export function isNonQuarkGovernanceBiz(
  biz: GovernanceProjectKey,
): biz is GovernanceBizLine {
  return biz === 'meituan_novel' || biz === 'jd_graphic' || biz === 'jd_video';
}

/**
 * 统一解析当前账号在「供应商管理 / 业务规则」下可操作的业务域，
 * 支持 URL ?biz= 同步、可选 sessionStorage 上下文记忆及下拉框选项列表。
 */
export function useGovernanceBizContext(
  scope: 'suppliers' | 'rules',
  options?: {
    allowAllOverview?: boolean;
    disableSessionMemory?: boolean;
    countsByBiz?: Partial<Record<GovernanceProjectKey, number>>;
  },
) {
  const access = useAccess();
  const [searchParams, setSearchParams] = useSearchParams();
  const allowAll = Boolean(options?.allowAllOverview && access.isPlatformAdmin);
  const disableSessionMemory = Boolean(options?.disableSessionMemory);

  const availableBizList = useMemo<BizMeta[]>(() => {
    if (access.isPlatformAdmin) {
      return allowAll
        ? [
            {
              key: 'all',
              label: '全平台总览',
              icon: <GlobalOutlined style={{ fontSize: 13 }} />,
            },
            ...ALL_BIZ_OPTIONS,
          ]
        : ALL_BIZ_OPTIONS;
    }
    return ALL_BIZ_OPTIONS.filter((item) => {
      if (item.key === 'quark_account') {
        return scope === 'suppliers'
          ? access.canQuarkManageOrg
          : access.canQuarkInternalAudit;
      }
      if (item.key === 'meituan_novel') return access.canViewMeituan;
      if (item.key === 'jd_graphic') return access.canViewJdGraphic;
      if (item.key === 'jd_video') return access.canViewJdVideo;
      return false;
    });
  }, [access, scope, allowAll]);

  const queryBiz = searchParams.get('biz') as GovernanceProjectKey | null;
  const rememberedBiz = disableSessionMemory ? null : readRememberedBiz();

  const currentBiz: GovernanceProjectKey = useMemo(() => {
    if (queryBiz && availableBizList.some((b) => b.key === queryBiz)) {
      return queryBiz;
    }
    if (
      rememberedBiz &&
      availableBizList.some((b) => b.key === rememberedBiz)
    ) {
      return rememberedBiz;
    }
    return availableBizList[0]?.key || 'quark_account';
  }, [queryBiz, rememberedBiz, availableBizList]);

  const setCurrentBiz = (nextBiz: GovernanceProjectKey) => {
    if (!disableSessionMemory) {
      writeRememberedBiz(nextBiz);
    }
    const nextParams = new URLSearchParams(searchParams);
    if (nextBiz === 'all' && disableSessionMemory) {
      nextParams.delete('biz');
    } else {
      nextParams.set('biz', nextBiz);
    }
    // 切换业务线时清理上一业务线残留的 orgId 筛选
    nextParams.delete('orgId');
    setSearchParams(nextParams, { replace: true });
  };

  const countsByBiz = options?.countsByBiz;
  const pillItems = useMemo<QuarkPillItem<GovernanceProjectKey>[]>(() => {
    return availableBizList.map((b) => ({
      key: b.key,
      label: b.label,
      icon: b.icon,
      count: countsByBiz?.[b.key],
    }));
  }, [availableBizList, countsByBiz]);

  const bizSelectOptions = useMemo(() => {
    return availableBizList.map((b) => {
      const text = b.key === 'all' ? '全部归属业务' : b.label;
      return {
        value: b.key,
        label: b.icon ? (
          <Space size={6} align="center">
            {b.icon}
            <span>{text}</span>
          </Space>
        ) : (
          text
        ),
      };
    });
  }, [availableBizList]);

  const showCounts = Boolean(
    countsByBiz && Object.values(countsByBiz).some((v) => v !== undefined),
  );

  // 外部供应商账号仅锁定在自身机构所属业务，不展示跨业务切换轨道
  const bizSwitcher =
    !access.isSupplier && availableBizList.length > 1 ? (
      <QuarkPillTrack<GovernanceProjectKey>
        nowrap
        value={currentBiz}
        showCounts={showCounts}
        items={pillItems}
        onChange={setCurrentBiz}
      />
    ) : null;

  return {
    availableBizList,
    bizSelectOptions,
    currentBiz,
    setCurrentBiz,
    bizSwitcher,
    searchParams,
  };
}
