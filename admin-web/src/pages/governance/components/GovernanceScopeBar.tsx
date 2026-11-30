import { Tag } from 'antd';
import React from 'react';
import { BrandLogo } from '@/components';

export type SupplierDeptKey = 'ali' | 'meituan' | 'jd';

export type ConcreteGovernanceBiz =
  | 'quark_account'
  | 'meituan_novel'
  | 'jd_graphic'
  | 'jd_video';

export interface SupplierDeptMeta {
  key: SupplierDeptKey;
  label: string;
  color: string;
  tagColor: string;
  icon: React.ReactNode;
  projects: ConcreteGovernanceBiz[];
}

export const SUPPLIER_DEPT_META: Record<SupplierDeptKey, SupplierDeptMeta> = {
  ali: {
    key: 'ali',
    label: '阿里业务',
    color: 'var(--ant-orange-8)',
    tagColor: 'orange',
    icon: <BrandLogo brand="ali" size={14} />,
    projects: ['quark_account'],
  },
  meituan: {
    key: 'meituan',
    label: '美团业务',
    color: 'var(--ant-orange-8)',
    tagColor: 'gold',
    icon: <BrandLogo brand="meituan" size={14} />,
    projects: ['meituan_novel'],
  },
  jd: {
    key: 'jd',
    label: '京东业务',
    color: 'var(--ant-red-8)',
    tagColor: 'red',
    icon: <BrandLogo brand="jd" size={14} />,
    projects: ['jd_graphic', 'jd_video'],
  },
};

export const SUPPLIER_DEPT_ORDER: SupplierDeptKey[] = ['ali', 'meituan', 'jd'];

export interface BizScopeMeta {
  key: ConcreteGovernanceBiz;
  deptKey: SupplierDeptKey;
  deptLabel: string;
  shortLabel: string;
  label: string;
  color: string;
  tagColor: string;
  unitLabel: string;
  icon: React.ReactNode;
}

export const BIZ_SCOPE_META: Record<ConcreteGovernanceBiz, BizScopeMeta> = {
  quark_account: {
    key: 'quark_account',
    deptKey: 'ali',
    deptLabel: '阿里业务',
    shortLabel: '夸克引入',
    label: '阿里 · 夸克引入',
    color: 'var(--ant-blue-8)',
    tagColor: 'blue',
    unitLabel: '个',
    icon: <BrandLogo brand="quark" size={14} />,
  },
  meituan_novel: {
    key: 'meituan_novel',
    deptKey: 'meituan',
    deptLabel: '美团业务',
    shortLabel: '美团小说',
    label: '美团 · 美团小说',
    color: 'var(--ant-purple-8)',
    tagColor: 'purple',
    unitLabel: '本',
    icon: <BrandLogo brand="meituan_novel" size={14} />,
  },
  jd_graphic: {
    key: 'jd_graphic',
    deptKey: 'jd',
    deptLabel: '京东业务',
    shortLabel: '京东图文',
    label: '京东 · 京东图文',
    color: 'var(--ant-red-8)',
    tagColor: 'red',
    unitLabel: '篇',
    icon: <BrandLogo brand="jd_graphic" size={14} />,
  },
  jd_video: {
    key: 'jd_video',
    deptKey: 'jd',
    deptLabel: '京东业务',
    shortLabel: '京东视频',
    label: '京东 · 京东视频',
    color: 'var(--ant-volcano-8)',
    tagColor: 'volcano',
    unitLabel: '条',
    icon: <BrandLogo brand="jd_video" size={14} />,
  },
};

export const BIZ_SCOPE_ORDER: ConcreteGovernanceBiz[] = [
  'quark_account',
  'meituan_novel',
  'jd_graphic',
  'jd_video',
];

export function isQuarkOnlyScope(projects?: readonly string[]) {
  return projects?.length === 1 && projects[0] === 'quark_account';
}

export function getBizScopeMeta(bizLine?: string): BizScopeMeta {
  if (bizLine && bizLine in BIZ_SCOPE_META) {
    return BIZ_SCOPE_META[bizLine as ConcreteGovernanceBiz];
  }
  return BIZ_SCOPE_META.quark_account;
}

export function normalizeProjectList(
  allowedProjects?: string[],
  projectScopes?: string,
  fallbackBiz?: string,
): ConcreteGovernanceBiz[] {
  const valid = new Set<string>(BIZ_SCOPE_ORDER);
  const out: ConcreteGovernanceBiz[] = [];
  const push = (raw?: string) => {
    const k = String(raw || '').trim();
    const mapped = k === 'quark_supplier' || k === '' ? 'quark_account' : k;
    if (valid.has(mapped) && !out.includes(mapped as ConcreteGovernanceBiz)) {
      out.push(mapped as ConcreteGovernanceBiz);
    }
  };
  if (Array.isArray(allowedProjects)) {
    for (const p of allowedProjects) push(p);
  }
  if (out.length === 0 && projectScopes && projectScopes !== '*') {
    for (const part of projectScopes.split(',')) push(part);
  }
  if (out.length === 0) {
    push(fallbackBiz || 'quark_account');
  }
  return out;
}

export const BizProjectTag: React.FC<{
  bizLine: ConcreteGovernanceBiz;
  showDept?: boolean;
  onClick?: () => void;
}> = ({ bizLine, showDept = false, onClick }) => {
  const meta = getBizScopeMeta(bizLine);
  return (
    <Tag
      color={meta.tagColor}
      onClick={onClick}
      style={{
        margin: 0,
        display: 'inline-flex',
        alignItems: 'center',
        gap: 5,
        padding: '2px 8px',
        borderRadius: 6,
        fontSize: 12,
        lineHeight: '18px',
        cursor: onClick ? 'pointer' : undefined,
      }}
    >
      {meta.icon}
      <span>{showDept ? meta.label : meta.shortLabel}</span>
    </Tag>
  );
};
