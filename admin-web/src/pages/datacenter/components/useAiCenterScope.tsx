import {
  DatabaseOutlined,
  FileTextOutlined,
  GlobalOutlined,
  PictureOutlined,
  RobotOutlined,
  VideoCameraOutlined,
} from '@ant-design/icons';
import { useQuery } from '@tanstack/react-query';
import { useAccess, useSearchParams } from '@umijs/max';
import { Select, type SelectProps, Space, Tag, Tooltip } from 'antd';
import React, { useMemo, useState } from 'react';
import {
  BIZ_SCOPE_META,
  BIZ_SCOPE_ORDER,
  BizProjectTag,
  type ConcreteGovernanceBiz,
  normalizeProjectList,
  SUPPLIER_DEPT_META,
  SUPPLIER_DEPT_ORDER,
  type SupplierDeptKey,
} from '@/pages/governance/components/GovernanceScopeBar';
import { aiCenterApi } from '@/services/manage/aiCenter';
import type {
  AiCapabilityKey,
  AiProjectConfigSummary,
} from '@/services/manage/types';

export type AiScopeValue =
  | 'all'
  | 'global'
  | `dept:${SupplierDeptKey}`
  | ConcreteGovernanceBiz;

export interface AiScopedRecord {
  scopeType?: string;
  projectKeys?: string[];
}

export interface AiCapabilityMeta {
  key: AiCapabilityKey;
  label: string;
  shortLabel: string;
  description: string;
  color: string;
  icon: React.ReactNode;
}

export const AI_CAPABILITY_ORDER: AiCapabilityKey[] = [
  'multimodal',
  'image',
  'video',
  'skill_agent',
  'ai_databank',
];

export const AI_CAPABILITY_META: Record<AiCapabilityKey, AiCapabilityMeta> = {
  multimodal: {
    key: 'multimodal',
    label: '多模态理解与文案',
    shortLabel: '多模态理解',
    description: '视觉审图、多模态理解、文案创作改写与合规质检',
    color: 'blue',
    icon: <FileTextOutlined />,
  },
  image: {
    key: 'image',
    label: 'AI 图像生成',
    shortLabel: 'AI 绘图',
    description: '商品配图、小说封面生成与 4K/2K 视觉素材编辑',
    color: 'purple',
    icon: <PictureOutlined />,
  },
  video: {
    key: 'video',
    label: 'AI 视频生成',
    shortLabel: 'AI 视频',
    description: '短视频生成、首尾帧生视频与分镜脚本转成片',
    color: 'magenta',
    icon: <VideoCameraOutlined />,
  },
  skill_agent: {
    key: 'skill_agent',
    label: 'Skill 小 Agent',
    shortLabel: 'Agent 路由',
    description: '自动意图路由、包内隔离脚本执行与业务快照联动',
    color: 'geekblue',
    icon: <RobotOutlined />,
  },
  ai_databank: {
    key: 'ai_databank',
    label: 'AI 知识库',
    shortLabel: 'AI 知识库',
    description: 'SOP 规范、违禁词表与正反例样本全文检索',
    color: 'cyan',
    icon: <DatabaseOutlined />,
  },
};

export const AI_CAPABILITY_OPTIONS = AI_CAPABILITY_ORDER.map((key) => {
  const m = AI_CAPABILITY_META[key];
  return {
    value: key,
    label: m.label,
    shortLabel: m.shortLabel,
    description: m.description,
    color: m.color,
    icon: m.icon,
  };
});

const DISPLAY_CAPABILITY_PRIORITY: AiCapabilityKey[] = [
  'image',
  'video',
  'multimodal',
  'ai_databank',
  'skill_agent',
];

export const AiCapabilityTags: React.FC<{
  capabilities?: string[];
  compact?: boolean;
  maxCount?: number;
  prioritizeCore?: boolean;
}> = ({ capabilities, compact = false, maxCount, prioritizeCore = false }) => {
  const validSet = new Set(
    (capabilities || []).filter(
      (c): c is AiCapabilityKey => c in AI_CAPABILITY_META,
    ),
  );
  if (validSet.size === 0) {
    return (
      <span style={{ color: 'var(--ant-color-text-secondary)', fontSize: 12 }}>
        未配置能力标签
      </span>
    );
  }
  const order = prioritizeCore
    ? DISPLAY_CAPABILITY_PRIORITY
    : AI_CAPABILITY_ORDER;
  const list = order.filter((k) => validSet.has(k));
  const visible =
    typeof maxCount === 'number' && maxCount > 0
      ? list.slice(0, maxCount)
      : list;
  const hidden =
    typeof maxCount === 'number' && maxCount > 0 ? list.slice(maxCount) : [];
  const hiddenTooltip = hidden
    .map((cap) => AI_CAPABILITY_META[cap].shortLabel)
    .join('、');

  return (
    <Space size={[4, 4]} wrap>
      {visible.map((cap) => {
        const meta = AI_CAPABILITY_META[cap];
        return (
          <Tag
            key={cap}
            color={meta.color}
            icon={meta.icon}
            style={{ margin: 0, fontSize: compact ? 11 : 12 }}
          >
            {compact ? meta.shortLabel : meta.label}
          </Tag>
        );
      })}
      {hidden.length > 0 && (
        <Tooltip title={`其余能力：${hiddenTooltip}`}>
          <Tag
            style={{
              margin: 0,
              fontSize: compact ? 11 : 12,
              cursor: 'default',
            }}
          >
            +{hidden.length}
          </Tag>
        </Tooltip>
      )}
    </Space>
  );
};

/**
 * 统一解析「AI效能中心」分组单下拉作用域过滤、项目 AI 开关状态与能力矩阵
 */
export function useAiCenterScope() {
  const access = useAccess();
  const [searchParams] = useSearchParams();
  const isPlatformAdmin = Boolean(access.isPlatformAdmin);

  const authorizedProjectKeys = useMemo<ConcreteGovernanceBiz[]>(() => {
    if (isPlatformAdmin) {
      return [...BIZ_SCOPE_ORDER];
    }
    return normalizeProjectList(
      access.allowedProjects,
      undefined,
      access.bizLine,
    );
  }, [isPlatformAdmin, access.allowedProjects, access.bizLine]);

  const { data: aiProjects = [], isLoading: projectsLoading } = useQuery({
    queryKey: ['datacenter-ai-projects'],
    queryFn: () => aiCenterApi.listAiProjects(),
  });

  const projectConfigMap = useMemo(() => {
    const map: Record<string, AiProjectConfigSummary> = {};
    for (const item of aiProjects) {
      map[item.projectKey] = item;
    }
    return map;
  }, [aiProjects]);

  const accessAiEnabledSet = useMemo(
    () => new Set<string>(access.aiEnabledProjects || []),
    [access.aiEnabledProjects],
  );

  const enabledProjectKeys = useMemo<ConcreteGovernanceBiz[]>(() => {
    if (aiProjects.length === 0) {
      if (isPlatformAdmin) return authorizedProjectKeys;
      return authorizedProjectKeys.filter((pk) => accessAiEnabledSet.has(pk));
    }
    return authorizedProjectKeys.filter((pk) => {
      const cfg = projectConfigMap[pk];
      return cfg ? cfg.aiEnabled : true;
    });
  }, [
    aiProjects.length,
    authorizedProjectKeys,
    projectConfigMap,
    isPlatformAdmin,
    accessAiEnabledSet,
  ]);

  const urlProject = searchParams.get(
    'project',
  ) as ConcreteGovernanceBiz | null;
  const initialScope: AiScopeValue =
    urlProject && authorizedProjectKeys.includes(urlProject)
      ? urlProject
      : 'all';

  const [scopeValue, setScopeValue] = useState<AiScopeValue>(initialScope);

  const allowedDepts = useMemo<SupplierDeptKey[]>(() => {
    const deptSet = new Set(
      authorizedProjectKeys.map((pk) => BIZ_SCOPE_META[pk]?.deptKey),
    );
    return SUPPLIER_DEPT_ORDER.filter((dk) => deptSet.has(dk));
  }, [authorizedProjectKeys]);

  const projectSelectOptions = useMemo(
    () =>
      enabledProjectKeys.map((pk) => ({
        value: pk,
        label: BIZ_SCOPE_META[pk]?.label || pk,
      })),
    [enabledProjectKeys],
  );

  const matchesScopeFilter = (rec: AiScopedRecord): boolean => {
    if (scopeValue === 'all') return true;
    if (scopeValue === 'global') return rec.scopeType === 'global';
    if (scopeValue.startsWith('dept:')) {
      const deptKey = scopeValue.slice(5) as SupplierDeptKey;
      const deptProjects = SUPPLIER_DEPT_META[deptKey]?.projects || [];
      return (
        rec.scopeType === 'project' &&
        Array.isArray(rec.projectKeys) &&
        rec.projectKeys.some((pk) =>
          deptProjects.includes(pk as ConcreteGovernanceBiz),
        )
      );
    }
    return (
      rec.scopeType === 'project' &&
      Array.isArray(rec.projectKeys) &&
      rec.projectKeys.includes(scopeValue)
    );
  };

  const canEditRecord = (rec: AiScopedRecord): boolean => {
    if (isPlatformAdmin) return true;
    if (rec.scopeType !== 'project') return false;
    const keys = rec.projectKeys || [];
    if (keys.length === 0) return false;
    return keys.every((pk) =>
      authorizedProjectKeys.includes(pk as ConcreteGovernanceBiz),
    );
  };

  return {
    isPlatformAdmin,
    canManageGlobal: isPlatformAdmin,
    authorizedProjectKeys,
    enabledProjectKeys,
    projectSelectOptions,
    aiProjects,
    projectsLoading,
    projectConfigMap,
    allowedDepts,
    scopeValue,
    setScopeValue,
    matchesScopeFilter,
    canEditRecord,
  };
}

export const AiScopeSelect: React.FC<{
  isPlatformAdmin: boolean;
  allowedDepts: SupplierDeptKey[];
  authorizedProjectKeys: ConcreteGovernanceBiz[];
  projectConfigMap: Record<string, AiProjectConfigSummary>;
  value: AiScopeValue;
  onChange: (next: AiScopeValue) => void;
}> = ({
  isPlatformAdmin,
  allowedDepts,
  authorizedProjectKeys,
  projectConfigMap,
  value,
  onChange,
}) => {
  const access = useAccess();
  const authorizedSet = useMemo(
    () => new Set(authorizedProjectKeys),
    [authorizedProjectKeys],
  );
  const accessAiEnabledSet = useMemo(
    () => new Set<string>(access.aiEnabledProjects || []),
    [access.aiEnabledProjects],
  );
  const hasLoadedProjectConfigs = Object.keys(projectConfigMap).length > 0;

  const options = useMemo<
    NonNullable<SelectProps<AiScopeValue>['options']>
  >(() => {
    const groups = allowedDepts
      .map((dk) => {
        const deptMeta = SUPPLIER_DEPT_META[dk];
        const projects = deptMeta.projects.filter((pk) => {
          if (!authorizedSet.has(pk)) return false;
          if (!isPlatformAdmin) {
            if (hasLoadedProjectConfigs) {
              if (projectConfigMap[pk]?.aiEnabled === false) return false;
            } else if (!accessAiEnabledSet.has(pk)) {
              return false;
            }
          }
          return true;
        });
        if (projects.length === 0) return null;
        const childOpts = [
          ...(projects.length > 1
            ? [
                {
                  value: `dept:${dk}` as AiScopeValue,
                  label: (
                    <Space size={6} align="center">
                      {deptMeta.icon}
                      <span>全部{deptMeta.label}</span>
                    </Space>
                  ),
                },
              ]
            : []),
          ...projects.map((pk) => {
            const pm = BIZ_SCOPE_META[pk];
            const cfg = projectConfigMap[pk];
            const closed = cfg && !cfg.aiEnabled;
            return {
              value: pk as AiScopeValue,
              label: (
                <Space size={6} align="center">
                  {pm.icon}
                  <span>{pm.shortLabel}</span>
                  {closed && (
                    <span
                      style={{
                        fontSize: 11,
                        color: 'var(--ant-color-text-secondary)',
                      }}
                    >
                      (未开AI)
                    </span>
                  )}
                </Space>
              ),
            };
          }),
        ];
        return {
          label: deptMeta.label,
          options: childOpts,
        };
      })
      .filter((g): g is NonNullable<typeof g> => g !== null);

    return [
      { label: '全部归属范围', value: 'all' },
      {
        value: 'global',
        label: (
          <Space size={6} align="center">
            <GlobalOutlined style={{ color: 'var(--ant-blue-7)' }} />
            <span>全局通用</span>
          </Space>
        ),
      },
      ...groups,
    ];
  }, [
    allowedDepts,
    authorizedSet,
    isPlatformAdmin,
    projectConfigMap,
    hasLoadedProjectConfigs,
    accessAiEnabledSet,
  ]);

  return (
    <Select<AiScopeValue>
      style={{ width: 175 }}
      popupMatchSelectWidth={220}
      value={value}
      onChange={onChange}
      options={options}
    />
  );
};

export const AiScopeTagGroup: React.FC<{
  scopeType?: string;
  projectKeys?: string[];
  globalLabel?: string;
  globalColor?: string;
  globalTooltip?: string;
}> = ({
  scopeType,
  projectKeys,
  globalLabel = '全局通用',
  globalColor = 'geekblue',
  globalTooltip,
}) => {
  if (scopeType === 'global' || !projectKeys?.length) {
    const tag = (
      <Tag color={globalColor} icon={<GlobalOutlined />} style={{ margin: 0 }}>
        {globalLabel}
      </Tag>
    );
    return globalTooltip ? <Tooltip title={globalTooltip}>{tag}</Tooltip> : tag;
  }
  return (
    <Space size={[4, 4]} wrap>
      {projectKeys.map((pk) => (
        <BizProjectTag
          key={pk}
          bizLine={pk as ConcreteGovernanceBiz}
          showDept={false}
        />
      ))}
    </Space>
  );
};
