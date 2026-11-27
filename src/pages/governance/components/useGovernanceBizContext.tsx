import { GlobalOutlined } from '@ant-design/icons';
import { useAccess, useSearchParams } from '@umijs/max';
import React, { useMemo } from 'react';
import { BrandLogo } from '@/components';
import { QuarkPillTrack } from '@/pages/quark/components/QuarkPillTrack';
import type { GovernanceBizLine } from '@/services/novel/types';

export type GovernanceProjectKey = 'all' | 'quark_account' | GovernanceBizLine;

interface BizMeta {
  key: GovernanceProjectKey;
  label: string;
  icon?: React.ReactNode;
}

const ALL_BIZ_OPTIONS: BizMeta[] = [
  {
    key: 'quark_account',
    label: '阿里 · 夸克引入',
    icon: <BrandLogo brand="quark" size={14} />,
  },
  {
    key: 'meituan_novel',
    label: '美团 · 美团小说',
    icon: <BrandLogo brand="meituan" size={14} />,
  },
  {
    key: 'jd_graphic',
    label: '京东 · 京东图文',
    icon: <BrandLogo brand="jd" size={14} />,
  },
  {
    key: 'jd_video',
    label: '京东 · 京东视频',
    icon: <BrandLogo brand="jd" size={14} />,
  },
];

/**
 * 统一解析当前账号在「供应商管理 / 业务规则」下可操作的业务线，并与 URL ?biz= 双向同步
 */
export function useGovernanceBizContext(
  scope: 'suppliers' | 'rules',
  options?: { allowAllOverview?: boolean },
) {
  const access = useAccess();
  const [searchParams, setSearchParams] = useSearchParams();
  const allowAll = Boolean(options?.allowAllOverview && access.isPlatformAdmin);

  const availableBizList = useMemo<BizMeta[]>(() => {
    if (access.isPlatformAdmin) {
      return allowAll
        ? [
            ...ALL_BIZ_OPTIONS,
            {
              key: 'all',
              label: '全平台汇总',
              icon: <GlobalOutlined style={{ fontSize: 13 }} />,
            },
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
  const currentBiz: GovernanceProjectKey = useMemo(() => {
    if (queryBiz && availableBizList.some((b) => b.key === queryBiz)) {
      return queryBiz;
    }
    return availableBizList[0]?.key || 'quark_account';
  }, [queryBiz, availableBizList]);

  const setCurrentBiz = (nextBiz: GovernanceProjectKey) => {
    const nextParams = new URLSearchParams(searchParams);
    nextParams.set('biz', nextBiz);
    // 切换业务线时清理上一业务线残留的 orgId 筛选
    nextParams.delete('orgId');
    setSearchParams(nextParams, { replace: true });
  };

  const bizSwitcher =
    availableBizList.length > 1 ? (
      <QuarkPillTrack<GovernanceProjectKey>
        nowrap
        value={currentBiz}
        showCounts={false}
        items={availableBizList}
        onChange={setCurrentBiz}
      />
    ) : null;

  return {
    availableBizList,
    currentBiz,
    setCurrentBiz,
    bizSwitcher,
    searchParams,
  };
}
