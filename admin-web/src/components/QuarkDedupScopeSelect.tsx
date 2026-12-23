import { Button, Checkbox, Flex, Typography, theme } from 'antd';
import React from 'react';

export const QUARK_DEDUP_SCOPE_OPTIONS = [
  { value: 'submission', label: '在途/已交付提报库' },
  { value: 'history', label: '历史查重底库' },
  { value: 'authorization', label: '夸克授权库' },
  { value: 'customer_authorization', label: '官方客户授权库' },
] as const;

export type QuarkDedupScope = (typeof QUARK_DEDUP_SCOPE_OPTIONS)[number]['value'];

export const DEFAULT_QUARK_DEDUP_SCOPES: QuarkDedupScope[] =
  QUARK_DEDUP_SCOPE_OPTIONS.map((o) => o.value);

export function formatQuarkDedupScopeLabel(scopes: string[]): string {
  if (
    QUARK_DEDUP_SCOPE_OPTIONS.every((o) => scopes.includes(o.value)) &&
    scopes.length >= QUARK_DEDUP_SCOPE_OPTIONS.length
  ) {
    return '全库比对';
  }
  const labels = QUARK_DEDUP_SCOPE_OPTIONS.filter((o) =>
    scopes.includes(o.value),
  ).map((o) => o.label);
  return labels.length > 0 ? labels.join(' + ') : '未选择比对库';
}

interface QuarkDedupScopeSelectProps {
  value: string[];
  onChange: (value: QuarkDedupScope[]) => void;
}

const QuarkDedupScopeSelect: React.FC<QuarkDedupScopeSelectProps> = ({
  value,
  onChange,
}) => {
  const { token } = theme.useToken();
  const allSelected = QUARK_DEDUP_SCOPE_OPTIONS.every((o) =>
    value.includes(o.value),
  );

  return (
    <div
      style={{
        padding: '10px 12px',
        borderRadius: 10,
        border: `1px solid ${token.colorSplit}`,
        background: token.colorFillQuaternary,
      }}
    >
      <Flex justify="space-between" align="center" gap={8} wrap>
        <Typography.Text strong style={{ fontSize: 13 }}>
          比对范围（至少选择 1 个数据库）
        </Typography.Text>
        <Button
          type="link"
          size="small"
          style={{ padding: 0, height: 22 }}
          disabled={allSelected}
          onClick={() => onChange([...DEFAULT_QUARK_DEDUP_SCOPES])}
        >
          全库比对
        </Button>
      </Flex>
      <Checkbox.Group
        style={{ display: 'block', marginTop: 8 }}
        value={value}
        onChange={(vals) => onChange(vals as QuarkDedupScope[])}
      >
        <Flex wrap gap={10}>
          {QUARK_DEDUP_SCOPE_OPTIONS.map((opt) => (
            <Checkbox key={opt.value} value={opt.value}>
              {opt.label}
            </Checkbox>
          ))}
        </Flex>
      </Checkbox.Group>
      <Typography.Text
        type="secondary"
        style={{ display: 'block', marginTop: 6, fontSize: 12 }}
      >
        当前范围：{formatQuarkDedupScopeLabel(value)}
        ；表内自重复检测始终执行，不写入任何底库记录
      </Typography.Text>
    </div>
  );
};

export default QuarkDedupScopeSelect;
