import { Flex, TreeSelect, type TreeSelectProps } from 'antd';
import React, { useMemo, useState } from 'react';
import {
  BIZ_SCOPE_META,
  BIZ_SCOPE_ORDER,
  type ConcreteGovernanceBiz,
  SUPPLIER_DEPT_META,
  SUPPLIER_DEPT_ORDER,
} from '../components/GovernanceScopeBar';

export interface BizProjectTreeSelectProps {
  value?: ConcreteGovernanceBiz[];
  onChange?: (next: ConcreteGovernanceBiz[]) => void;
  availableProjects: ConcreteGovernanceBiz[];
  disabled?: boolean;
  placeholder?: string;
  popupHint?: string;
  size?: TreeSelectProps['size'];
}

type BizTreeNode = NonNullable<TreeSelectProps['treeData']>[number] & {
  searchText: string;
  selectedLabel?: React.ReactNode;
  children?: BizTreeNode[];
};

function sortProjectsByOrder(
  projects: ConcreteGovernanceBiz[],
): ConcreteGovernanceBiz[] {
  const picked = new Set(projects);
  return BIZ_SCOPE_ORDER.filter((pk) => picked.has(pk));
}

export const BizProjectTreeSelect: React.FC<BizProjectTreeSelectProps> = ({
  value = [],
  onChange,
  availableProjects,
  disabled = false,
  placeholder,
  popupHint,
  size,
}) => {
  const [expandedKeys, setExpandedKeys] = useState<string[]>([]);
  const [searchValue, setSearchValue] = useState('');
  const isSearching = searchValue.trim().length > 0;

  const availableSet = useMemo(
    () => new Set(availableProjects),
    [availableProjects],
  );

  const normalizedValue = useMemo(
    () =>
      sortProjectsByOrder(
        (Array.isArray(value) ? value : []).filter((p) => availableSet.has(p)),
      ),
    [value, availableSet],
  );

  const normalizedSet = useMemo(
    () => new Set(normalizedValue),
    [normalizedValue],
  );

  const treeData = useMemo<BizTreeNode[]>(() => {
    return SUPPLIER_DEPT_ORDER.map((dk) => {
      const dept = SUPPLIER_DEPT_META[dk];
      const children: BizTreeNode[] = dept.projects
        .filter((pk) => availableSet.has(pk))
        .map((pk) => {
          const projMeta = BIZ_SCOPE_META[pk];
          return {
            value: pk,
            key: pk,
            isLeaf: true,
            searchText: `${dept.label} ${projMeta.shortLabel} ${projMeta.label}`,
            title: (
              <Flex align="center" gap={8} style={{ paddingBlock: 2 }}>
                {projMeta.icon}
                <span style={{ fontSize: 13.5 }}>{projMeta.shortLabel}</span>
              </Flex>
            ),
            selectedLabel: (
              <Flex
                align="center"
                gap={5}
                style={{ display: 'inline-flex', verticalAlign: 'middle' }}
              >
                {projMeta.icon}
                <span>{projMeta.shortLabel}</span>
              </Flex>
            ),
          };
        });

      const checkedCount = children.filter((child) =>
        normalizedSet.has(child.value as ConcreteGovernanceBiz),
      ).length;

      return {
        value: `dept:${dept.key}`,
        key: `dept:${dept.key}`,
        selectable: false,
        searchText: dept.label,
        title: (
          <Flex
            align="center"
            justify="space-between"
            gap={8}
            style={{ width: '100%', paddingBlock: 2, paddingRight: 4 }}
          >
            <Flex
              align="center"
              gap={8}
              style={{
                fontWeight: 600,
                color: 'var(--ant-color-text-heading)',
              }}
            >
              {dept.icon}
              <span>{dept.label}</span>
            </Flex>
            {checkedCount > 0 ? (
              <span
                style={{
                  fontSize: 12,
                  fontWeight: 500,
                  color: 'var(--ant-blue-7)',
                  background: 'var(--ant-color-primary-bg)',
                  padding: '1px 8px',
                  borderRadius: 999,
                  lineHeight: '18px',
                }}
              >
                已选 {checkedCount}/{children.length}
              </span>
            ) : (
              <span
                style={{
                  fontSize: 12,
                  fontWeight: 400,
                  color: 'var(--ant-color-text-secondary)',
                }}
              >
                {children.length} 个子项目
              </span>
            )}
          </Flex>
        ),
        children,
      };
    }).filter((node) => (node.children?.length || 0) > 0);
  }, [availableSet, normalizedSet]);

  const allDeptKeys = useMemo(
    () => treeData.map((node) => String(node.key)),
    [treeData],
  );

  const isDisabled = disabled || availableProjects.length === 0;
  const resolvedHint =
    popupHint ??
    '默认按业务部折叠：点击业务线名称展开子项目，勾选业务线可一键全选';

  return (
    <TreeSelect
      size={size}
      value={normalizedValue}
      onChange={(nextVals) => {
        const rawList = Array.isArray(nextVals) ? nextVals : [];
        const picked = rawList.filter((item): item is ConcreteGovernanceBiz =>
          availableSet.has(item as ConcreteGovernanceBiz),
        );
        setSearchValue('');
        onChange?.(sortProjectsByOrder(picked));
      }}
      treeData={treeData}
      treeCheckable
      showCheckedStrategy={TreeSelect.SHOW_CHILD}
      treeExpandAction="click"
      treeExpandedKeys={isSearching ? allDeptKeys : expandedKeys}
      onTreeExpand={(keys) => setExpandedKeys(keys.map(String))}
      onOpenChange={() => {
        // 每次打开或关闭下拉面板均重置为默认收缩状态
        setExpandedKeys([]);
        setSearchValue('');
      }}
      treeNodeLabelProp="selectedLabel"
      showSearch={{
        searchValue,
        treeNodeFilterProp: 'searchText',
        autoClearSearchValue: true,
        onSearch: (val) => setSearchValue(val),
      }}
      allowClear={!isDisabled}
      maxTagCount="responsive"
      listHeight={320}
      style={{ width: '100%' }}
      styles={{
        popup: {
          root: { padding: '8px 10px', borderRadius: 10 },
          item: { paddingBlock: 4, borderRadius: 6 },
          itemTitle: { display: 'block', width: '100%' },
        },
      }}
      disabled={isDisabled}
      placeholder={placeholder || '请选择业务与子项目（可多选）'}
      popupRender={
        treeData.length > 0 && resolvedHint
          ? (originNode) => (
              <>
                {originNode}
                <div
                  style={{
                    padding: '8px 12px 4px',
                    marginTop: 4,
                    borderTop: '1px solid var(--ant-color-border-secondary)',
                    fontSize: 12,
                    color: 'var(--ant-color-text-secondary)',
                  }}
                >
                  {resolvedHint}
                </div>
              </>
            )
          : undefined
      }
    />
  );
};
