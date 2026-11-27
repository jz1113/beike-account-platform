import { RightOutlined } from '@ant-design/icons';
import { Card, Flex, Skeleton, Typography } from 'antd';
import React from 'react';

const { Text } = Typography;

export type KpiTone =
  | 'blue'
  | 'amber'
  | 'indigo'
  | 'cyan'
  | 'green'
  | 'red'
  | 'purple';

const TONE_PALETTE: Record<
  KpiTone,
  { accent: string; softBg: string; pillText: string }
> = {
  blue: { accent: '#2563eb', softBg: '#eff6ff', pillText: '#1d4ed8' },
  amber: { accent: '#d97706', softBg: '#fffbeb', pillText: '#b45309' },
  indigo: { accent: '#4f46e5', softBg: '#eef2ff', pillText: '#4338ca' },
  cyan: { accent: '#0891b2', softBg: '#ecfeff', pillText: '#0e7490' },
  green: { accent: '#16a34a', softBg: '#f0fdf4', pillText: '#15803d' },
  red: { accent: '#dc2626', softBg: '#fef2f2', pillText: '#b91c1c' },
  purple: { accent: '#7c3aed', softBg: '#f5f3ff', pillText: '#6d28d9' },
};

const VALUE_COLOR_MAP: Record<
  NonNullable<KpiMetricCardProps['valueHighlight']>,
  string
> = {
  default: '#0f172a',
  positive: '#15803d',
  warning: '#b45309',
  danger: '#b91c1c',
};

export interface KpiMetricCardProps {
  title: React.ReactNode;
  value: string | number;
  suffixText?: string;
  tone?: KpiTone;
  /** 保留可选签名向后兼容，极简 BI 卡片不再渲染装饰性彩色图标底盒 */
  icon?: React.ReactNode;
  /** 0-100 百分比进度，传入后在主数值下方渲染 4px 细进度条 */
  percent?: number;
  /** 主数值强调色，默认冷黑 #0f172a */
  valueHighlight?: 'default' | 'positive' | 'warning' | 'danger';
  loading?: boolean;
  footerText?: React.ReactNode;
  actionLabel?: string;
  onClick?: () => void;
}

export const KpiMetricCard: React.FC<KpiMetricCardProps> = ({
  title,
  value,
  suffixText,
  tone = 'blue',
  percent,
  valueHighlight = 'default',
  loading,
  footerText,
  actionLabel,
  onClick,
}) => {
  const palette = TONE_PALETTE[tone];
  const displayVal = typeof value === 'number' ? value.toLocaleString() : value;
  const clampedPercent =
    typeof percent === 'number' && Number.isFinite(percent)
      ? Math.max(0, Math.min(100, percent))
      : undefined;

  return (
    <Card
      size="small"
      variant="outlined"
      hoverable={Boolean(onClick)}
      onClick={onClick}
      style={{
        borderRadius: 10,
        height: '100%',
        borderColor: '#e2e8f0',
        backgroundColor: '#ffffff',
        boxShadow: 'none',
        cursor: onClick ? 'pointer' : undefined,
      }}
      styles={{
        body: {
          padding: '14px 16px 12px',
          height: '100%',
          display: 'flex',
          flexDirection: 'column',
          justifyContent: 'space-between',
          gap: 10,
        },
      }}
    >
      <div>
        <Flex justify="space-between" align="center" gap={8}>
          <Text
            style={{
              fontSize: 12.5,
              fontWeight: 500,
              color: '#64748b',
              lineHeight: '18px',
            }}
          >
            {title}
          </Text>
          {suffixText && !loading && (
            <span
              style={{
                padding: '1px 7px',
                borderRadius: 6,
                fontSize: 11.5,
                fontWeight: 600,
                backgroundColor: palette.softBg,
                color: palette.pillText,
                fontVariantNumeric: 'tabular-nums',
                whiteSpace: 'nowrap',
                flexShrink: 0,
              }}
            >
              {suffixText}
            </span>
          )}
        </Flex>

        <div style={{ marginTop: 6 }}>
          {loading ? (
            <Skeleton.Input
              active
              size="small"
              style={{ width: 96, height: 32 }}
            />
          ) : (
            <>
              <div
                style={{
                  fontSize: 28,
                  fontWeight: 700,
                  lineHeight: 1.18,
                  letterSpacing: '-0.02em',
                  color: VALUE_COLOR_MAP[valueHighlight],
                  fontVariantNumeric: 'tabular-nums',
                }}
              >
                {displayVal}
              </div>
              {clampedPercent !== undefined && (
                <div
                  role="progressbar"
                  aria-valuenow={Math.round(clampedPercent)}
                  aria-valuemin={0}
                  aria-valuemax={100}
                  style={{
                    marginTop: 8,
                    height: 4,
                    width: '100%',
                    borderRadius: 999,
                    backgroundColor: '#f1f5f9',
                    overflow: 'hidden',
                  }}
                >
                  <div
                    style={{
                      height: '100%',
                      width: `${clampedPercent > 0 ? Math.max(clampedPercent, 2) : 0}%`,
                      borderRadius: 999,
                      backgroundColor: palette.accent,
                      transition: 'width 0.25s ease',
                    }}
                  />
                </div>
              )}
            </>
          )}
        </div>
      </div>

      {(footerText || onClick) && (
        <Flex
          justify="space-between"
          align="center"
          gap={6}
          style={{
            paddingTop: 8,
            borderTop: '1px solid #f1f5f9',
            fontSize: 12,
            color: '#64748b',
          }}
        >
          <span
            style={{
              overflow: 'hidden',
              textOverflow: 'ellipsis',
              whiteSpace: 'nowrap',
            }}
          >
            {footerText || '查看数据明细'}
          </span>
          {onClick && (
            <span
              style={{
                color: '#334155',
                fontWeight: 500,
                flexShrink: 0,
                display: 'inline-flex',
                alignItems: 'center',
                gap: 2,
              }}
            >
              <span>{actionLabel || '明细'}</span>
              <RightOutlined style={{ fontSize: 10, color: '#64748b' }} />
            </span>
          )}
        </Flex>
      )}
    </Card>
  );
};

export default KpiMetricCard;
