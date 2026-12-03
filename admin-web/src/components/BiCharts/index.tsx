import { Empty, Flex, Typography, theme } from 'antd';
import React, { useMemo, useState } from 'react';

const { Text } = Typography;

interface BiFunnelStage {
  key: string;
  label: string;
  value: number;
  color: string;
  subLabel?: string;
}

interface BiConversionFunnelProps {
  stages: BiFunnelStage[];
  emptyText?: string;
  onStageClick?: (stage: BiFunnelStage) => void;
}

/** 对称梯形 / 阶梯转化漏斗图（纯 DOM + 响应式比例条） */
export const BiConversionFunnel: React.FC<BiConversionFunnelProps> = ({
  stages,
  emptyText = '暂无漏斗统计数据',
  onStageClick,
}) => {
  const { token } = theme.useToken();
  const [hoveredKey, setHoveredKey] = useState<string | null>(null);
  const topVal = stages[0]?.value || 0;
  const maxVal = useMemo(
    () => Math.max(...stages.map((s) => s.value), 0),
    [stages],
  );

  // 找出转化率最低且前一步大于 0 的环节，作为核心卡点提示
  const bottleneckIndex = useMemo(() => {
    let minIdx = -1;
    let minRate = 101;
    for (let i = 1; i < stages.length; i += 1) {
      const prev = stages[i - 1].value;
      if (prev <= 0) continue;
      const rate = (stages[i].value / prev) * 100;
      if (rate < minRate) {
        minRate = rate;
        minIdx = i;
      }
    }
    return minIdx;
  }, [stages]);

  if (stages.length === 0 || maxVal === 0) {
    return (
      <Flex
        justify="center"
        align="center"
        style={{ minHeight: 220, width: '100%' }}
      >
        <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description={emptyText} />
      </Flex>
    );
  }

  return (
    <Flex vertical gap={10} style={{ width: '100%' }}>
      {stages.map((stage, idx) => {
        const prevVal = idx > 0 ? stages[idx - 1].value : stage.value;
        const stepRate =
          idx === 0 ? 100 : prevVal > 0 ? (stage.value / prevVal) * 100 : 0;
        const totalShare = topVal > 0 ? (stage.value / topVal) * 100 : 0;
        const barWidth =
          stage.value > 0 ? Math.max((stage.value / maxVal) * 100, 14) : 0;
        const isBottleneck = idx === bottleneckIndex && stepRate < 99.9;
        const isHovered = hoveredKey === stage.key;

        return (
          <div
            key={stage.key}
            style={{
              padding: '6px 8px',
              borderRadius: 8,
              backgroundColor: isHovered
                ? token.colorFillQuaternary
                : 'transparent',
              cursor: onStageClick ? 'pointer' : 'default',
              transition: 'background-color 0.15s ease',
            }}
            onMouseEnter={() => setHoveredKey(stage.key)}
            onMouseLeave={() => setHoveredKey(null)}
            onClick={() => onStageClick?.(stage)}
          >
            <Flex
              justify="space-between"
              align="center"
              gap={8}
              style={{ marginBottom: 5 }}
            >
              <Flex
                align="center"
                gap={6}
                style={{ minWidth: 0, flexWrap: 'nowrap' }}
              >
                <span
                  style={{
                    width: 8,
                    height: 8,
                    borderRadius: 2,
                    backgroundColor: stage.color,
                    flexShrink: 0,
                  }}
                />
                <Text
                  style={{
                    fontSize: 12.5,
                    fontWeight: 600,
                    color: token.colorText,
                    whiteSpace: 'nowrap',
                  }}
                >
                  {stage.label}
                </Text>
                {stage.subLabel && (
                  <Text
                    style={{
                      fontSize: 11.5,
                      color: token.colorTextSecondary,
                      whiteSpace: 'nowrap',
                      overflow: 'hidden',
                      textOverflow: 'ellipsis',
                    }}
                  >
                    {stage.subLabel}
                  </Text>
                )}
                {isBottleneck && (
                  <span
                    style={{
                      padding: '0 6px',
                      borderRadius: 4,
                      fontSize: 11,
                      fontWeight: 600,
                      backgroundColor: token.gold1,
                      color: token.gold9,
                      whiteSpace: 'nowrap',
                      flexShrink: 0,
                    }}
                  >
                    转化卡点
                  </span>
                )}
              </Flex>

              <Flex align="center" gap={10} style={{ flexShrink: 0 }}>
                <Text
                  style={{
                    fontSize: 13,
                    fontWeight: 700,
                    color: token.colorTextHeading,
                    fontVariantNumeric: 'tabular-nums',
                  }}
                >
                  {stage.value.toLocaleString()}
                </Text>
                <span
                  style={{
                    minWidth: 74,
                    textAlign: 'right',
                    fontSize: 11.5,
                    color: token.colorTextSecondary,
                    fontVariantNumeric: 'tabular-nums',
                  }}
                >
                  {idx === 0 ? '总基准 100%' : `环节 ${stepRate.toFixed(1)}%`}
                </span>
              </Flex>
            </Flex>

            <Flex align="center" gap={10}>
              <div
                style={{
                  flex: 1,
                  height: 16,
                  borderRadius: 4,
                  backgroundColor: token.colorFillSecondary,
                  display: 'flex',
                  justifyContent: 'center',
                  alignItems: 'center',
                  overflow: 'hidden',
                  padding: '2px 0',
                }}
              >
                <div
                  style={{
                    height: '100%',
                    width: `${barWidth}%`,
                    borderRadius: 3,
                    backgroundColor: stage.color,
                    opacity: isHovered ? 0.95 : 0.85,
                    transition: 'width 0.3s ease, opacity 0.15s ease',
                  }}
                />
              </div>
              <Text
                style={{
                  width: 54,
                  textAlign: 'right',
                  fontSize: 11.5,
                  color: token.colorTextSecondary,
                  fontVariantNumeric: 'tabular-nums',
                  flexShrink: 0,
                }}
              >
                {totalShare.toFixed(1)}%
              </Text>
            </Flex>
          </div>
        );
      })}
    </Flex>
  );
};

interface BiDonutSlice {
  key: string;
  label: string;
  value: number;
  color: string;
  extra?: string;
}

interface BiDonutChartProps {
  slices: BiDonutSlice[];
  centerTitle?: string;
  emptyText?: string;
  onSliceClick?: (slice: BiDonutSlice) => void;
}

/** 交互式 SVG 环形分布透视图 + 紧凑比例图例 */
export const BiDonutChart: React.FC<BiDonutChartProps> = ({
  slices,
  centerTitle = '已定级总量',
  emptyText = '暂无结构分布数据',
  onSliceClick,
}) => {
  const { token } = theme.useToken();
  const [activeKey, setActiveKey] = useState<string | null>(null);

  const total = useMemo(
    () => slices.reduce((sum, item) => sum + (item.value || 0), 0),
    [slices],
  );

  const radius = 64;
  const strokeWidth = 22;
  const size = 176;
  const cx = size / 2;
  const cy = size / 2;
  const circumference = 2 * Math.PI * radius;

  const segments = useMemo(() => {
    if (total <= 0) return [];
    let offset = 0;
    return slices.map((slice) => {
      const ratio = slice.value / total;
      const arcLength = ratio * circumference;
      const seg = {
        ...slice,
        ratio,
        percent: ratio * 100,
        arcLength,
        dashOffset: -offset,
      };
      offset += arcLength;
      return seg;
    });
  }, [slices, total, circumference]);

  const activeSlice = useMemo(
    () => segments.find((s) => s.key === activeKey) || null,
    [segments, activeKey],
  );

  if (total <= 0) {
    return (
      <Flex
        justify="center"
        align="center"
        style={{ minHeight: 220, width: '100%' }}
      >
        <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description={emptyText} />
      </Flex>
    );
  }

  return (
    <Flex align="center" gap={20} wrap="wrap" style={{ width: '100%' }}>
      <div
        style={{
          position: 'relative',
          width: size,
          height: size,
          flexShrink: 0,
          margin: '0 auto',
        }}
      >
        <svg
          width={size}
          height={size}
          viewBox={`0 0 ${size} ${size}`}
          role="img"
          aria-label={centerTitle}
        >
          <circle
            cx={cx}
            cy={cy}
            r={radius}
            fill="none"
            stroke={token.colorFillSecondary}
            strokeWidth={strokeWidth}
          />
          <g transform={`rotate(-90 ${cx} ${cy})`}>
            {segments.map((seg) => {
              if (seg.value <= 0) return null;
              const isActive = activeKey === seg.key;
              return (
                <circle
                  key={seg.key}
                  cx={cx}
                  cy={cy}
                  r={radius}
                  fill="none"
                  stroke={seg.color}
                  strokeWidth={isActive ? strokeWidth + 4 : strokeWidth}
                  strokeDasharray={`${Math.max(seg.arcLength - 1.5, 1)} ${circumference}`}
                  strokeDashoffset={seg.dashOffset}
                  style={{
                    cursor: onSliceClick ? 'pointer' : 'default',
                    transition: 'stroke-width 0.15s ease, opacity 0.15s ease',
                    opacity: activeKey && !isActive ? 0.45 : 1,
                  }}
                  onMouseEnter={() => setActiveKey(seg.key)}
                  onMouseLeave={() => setActiveKey(null)}
                  onClick={() => onSliceClick?.(seg)}
                />
              );
            })}
          </g>
        </svg>

        <div
          style={{
            position: 'absolute',
            inset: 0,
            display: 'flex',
            flexDirection: 'column',
            alignItems: 'center',
            justifyContent: 'center',
            pointerEvents: 'none',
            padding: '0 22px',
            textAlign: 'center',
          }}
        >
          <span
            style={{
              fontSize: 11.5,
              color: token.colorTextSecondary,
              lineHeight: '16px',
            }}
          >
            {activeSlice ? activeSlice.label : centerTitle}
          </span>
          <span
            style={{
              fontSize: 20,
              fontWeight: 700,
              color: token.colorTextHeading,
              fontVariantNumeric: 'tabular-nums',
              lineHeight: 1.2,
              marginTop: 2,
            }}
          >
            {activeSlice
              ? activeSlice.value.toLocaleString()
              : total.toLocaleString()}
          </span>
          {activeSlice && (
            <span
              style={{
                fontSize: 11.5,
                fontWeight: 600,
                color: token.colorTextSecondary,
                fontVariantNumeric: 'tabular-nums',
                marginTop: 1,
              }}
            >
              {activeSlice.percent.toFixed(1)}%
            </span>
          )}
        </div>
      </div>

      <Flex vertical gap={8} style={{ flex: 1, minWidth: 200 }}>
        {segments.map((seg) => {
          const isActive = activeKey === seg.key;
          return (
            <div
              key={seg.key}
              style={{
                padding: '5px 8px',
                borderRadius: 6,
                backgroundColor: isActive
                  ? token.colorFillQuaternary
                  : 'transparent',
                cursor: onSliceClick ? 'pointer' : 'default',
                transition: 'background-color 0.15s ease',
              }}
              onMouseEnter={() => setActiveKey(seg.key)}
              onMouseLeave={() => setActiveKey(null)}
              onClick={() => onSliceClick?.(seg)}
            >
              <Flex justify="space-between" align="center" gap={8}>
                <Flex align="center" gap={8}>
                  <span
                    style={{
                      width: 8,
                      height: 8,
                      borderRadius: '50%',
                      backgroundColor: seg.color,
                      flexShrink: 0,
                    }}
                  />
                  <Text
                    style={{
                      fontSize: 12.5,
                      fontWeight: 600,
                      color: token.colorText,
                    }}
                  >
                    {seg.label}
                  </Text>
                  {seg.extra && (
                    <Text
                      style={{ fontSize: 11, color: token.colorTextSecondary }}
                    >
                      {seg.extra}
                    </Text>
                  )}
                </Flex>
                <Flex align="center" gap={8} style={{ flexShrink: 0 }}>
                  <Text
                    style={{
                      fontSize: 12.5,
                      fontWeight: 600,
                      color: token.colorTextHeading,
                      fontVariantNumeric: 'tabular-nums',
                    }}
                  >
                    {seg.value.toLocaleString()}
                  </Text>
                  <Text
                    style={{
                      width: 44,
                      textAlign: 'right',
                      fontSize: 11.5,
                      color: token.colorTextSecondary,
                      fontVariantNumeric: 'tabular-nums',
                    }}
                  >
                    {seg.percent.toFixed(1)}%
                  </Text>
                </Flex>
              </Flex>
              <div
                style={{
                  marginTop: 4,
                  height: 4,
                  width: '100%',
                  borderRadius: 999,
                  backgroundColor: token.colorFillSecondary,
                  overflow: 'hidden',
                }}
              >
                <div
                  style={{
                    height: '100%',
                    width: `${seg.value > 0 ? Math.max(seg.percent, 2) : 0}%`,
                    borderRadius: 999,
                    backgroundColor: seg.color,
                  }}
                />
              </div>
            </div>
          );
        })}
      </Flex>
    </Flex>
  );
};

interface BiOrgCompareItem {
  key: string;
  name: string;
  primaryValue: number;
  secondaryValue: number;
  passRate: number;
  highlightCount?: number;
}

interface BiOrgCompareChartProps {
  items: BiOrgCompareItem[];
  primaryLabel?: string;
  secondaryLabel?: string;
  highlightLabel?: string;
  emptyText?: string;
  onItemClick?: (item: BiOrgCompareItem) => void;
}

/** 机构双指标对比条图：提交量份额 vs 客户通过贡献份额 + 右侧通过率与 S/A 优质数 */
export const BiOrgCompareChart: React.FC<BiOrgCompareChartProps> = ({
  items,
  primaryLabel = '提报总量份额',
  secondaryLabel = '通过贡献份额',
  highlightLabel = 'S/A 优质',
  emptyText = '暂无机构对比数据',
  onItemClick,
}) => {
  const { token } = theme.useToken();
  const [hoveredKey, setHoveredKey] = useState<string | null>(null);

  const primaryTotal = useMemo(
    () => items.reduce((sum, x) => sum + x.primaryValue, 0),
    [items],
  );
  const secondaryTotal = useMemo(
    () => items.reduce((sum, x) => sum + x.secondaryValue, 0),
    [items],
  );
  const maxPrimary = useMemo(
    () => Math.max(...items.map((x) => x.primaryValue), 0),
    [items],
  );
  const maxSecondary = useMemo(
    () => Math.max(...items.map((x) => x.secondaryValue), 0),
    [items],
  );

  if (items.length === 0 || (primaryTotal === 0 && secondaryTotal === 0)) {
    return (
      <Flex
        justify="center"
        align="center"
        style={{ minHeight: 160, width: '100%' }}
      >
        <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description={emptyText} />
      </Flex>
    );
  }

  return (
    <Flex vertical gap={12} style={{ width: '100%' }}>
      <Flex justify="space-between" align="center" wrap="wrap" gap={8}>
        <Flex align="center" gap={16}>
          <Flex align="center" gap={6}>
            <span
              style={{
                width: 10,
                height: 6,
                borderRadius: 2,
                backgroundColor: token.blue6,
              }}
            />
            <Text style={{ fontSize: 12, color: token.colorTextSecondary }}>
              {primaryLabel}
            </Text>
          </Flex>
          <Flex align="center" gap={6}>
            <span
              style={{
                width: 10,
                height: 6,
                borderRadius: 2,
                backgroundColor: token.green6,
              }}
            />
            <Text style={{ fontSize: 12, color: token.colorTextSecondary }}>
              {secondaryLabel}
            </Text>
          </Flex>
        </Flex>
        <Text style={{ fontSize: 11.5, color: token.colorTextSecondary }}>
          单条长度按榜首缩放，右侧展示占总盘比重与客户通过率
        </Text>
      </Flex>

      <Flex vertical gap={8}>
        {items.map((item) => {
          const primaryShare =
            primaryTotal > 0 ? (item.primaryValue / primaryTotal) * 100 : 0;
          const secondaryShare =
            secondaryTotal > 0
              ? (item.secondaryValue / secondaryTotal) * 100
              : 0;
          const primaryBar =
            maxPrimary > 0 && item.primaryValue > 0
              ? Math.max((item.primaryValue / maxPrimary) * 100, 3)
              : 0;
          const secondaryBar =
            maxSecondary > 0 && item.secondaryValue > 0
              ? Math.max((item.secondaryValue / maxSecondary) * 100, 3)
              : 0;
          const isHovered = hoveredKey === item.key;

          return (
            <div
              key={item.key}
              style={{
                padding: '8px 10px',
                borderRadius: 8,
                border: `1px solid ${token.colorBorderSecondary}`,
                backgroundColor: isHovered
                  ? token.colorFillQuaternary
                  : token.colorBgContainer,
                cursor: onItemClick ? 'pointer' : 'default',
                transition: 'background-color 0.15s ease',
              }}
              onMouseEnter={() => setHoveredKey(item.key)}
              onMouseLeave={() => setHoveredKey(null)}
              onClick={() => onItemClick?.(item)}
            >
              <Flex align="center" gap={12} wrap="wrap">
                <Text
                  strong
                  style={{
                    width: 104,
                    fontSize: 13,
                    color: token.colorTextHeading,
                    overflow: 'hidden',
                    textOverflow: 'ellipsis',
                    whiteSpace: 'nowrap',
                    flexShrink: 0,
                  }}
                >
                  {item.name}
                </Text>

                <Flex vertical gap={5} style={{ flex: 1, minWidth: 220 }}>
                  <Flex align="center" gap={8}>
                    <div
                      style={{
                        flex: 1,
                        height: 8,
                        borderRadius: 4,
                        backgroundColor: token.blue1,
                        overflow: 'hidden',
                      }}
                    >
                      <div
                        style={{
                          height: '100%',
                          width: `${primaryBar}%`,
                          borderRadius: 4,
                          backgroundColor: token.blue6,
                        }}
                      />
                    </div>
                    <Text
                      style={{
                        width: 112,
                        textAlign: 'right',
                        fontSize: 11.5,
                        color: token.colorText,
                        fontVariantNumeric: 'tabular-nums',
                        flexShrink: 0,
                      }}
                    >
                      {item.primaryValue.toLocaleString()}（
                      {primaryShare.toFixed(1)}%）
                    </Text>
                  </Flex>

                  <Flex align="center" gap={8}>
                    <div
                      style={{
                        flex: 1,
                        height: 8,
                        borderRadius: 4,
                        backgroundColor: token.green1,
                        overflow: 'hidden',
                      }}
                    >
                      <div
                        style={{
                          height: '100%',
                          width: `${secondaryBar}%`,
                          borderRadius: 4,
                          backgroundColor: token.green6,
                        }}
                      />
                    </div>
                    <Text
                      style={{
                        width: 112,
                        textAlign: 'right',
                        fontSize: 11.5,
                        color: token.green8,
                        fontWeight: 600,
                        fontVariantNumeric: 'tabular-nums',
                        flexShrink: 0,
                      }}
                    >
                      {item.secondaryValue.toLocaleString()}（
                      {secondaryShare.toFixed(1)}%）
                    </Text>
                  </Flex>
                </Flex>

                <Flex
                  align="center"
                  justify="flex-end"
                  gap={14}
                  style={{ width: 176, flexShrink: 0 }}
                >
                  <div style={{ textAlign: 'right' }}>
                    <div
                      style={{ fontSize: 11, color: token.colorTextSecondary }}
                    >
                      客户通过率
                    </div>
                    <div
                      style={{
                        fontSize: 13.5,
                        fontWeight: 700,
                        color:
                          item.passRate >= 30
                            ? token.green8
                            : item.passRate >= 15
                              ? token.blue8
                              : token.colorTextSecondary,
                        fontVariantNumeric: 'tabular-nums',
                      }}
                    >
                      {item.passRate.toFixed(1)}%
                    </div>
                  </div>
                  {item.highlightCount !== undefined && (
                    <div style={{ textAlign: 'right', minWidth: 64 }}>
                      <div
                        style={{
                          fontSize: 11,
                          color: token.colorTextSecondary,
                        }}
                      >
                        {highlightLabel}
                      </div>
                      <div
                        style={{
                          fontSize: 13.5,
                          fontWeight: 700,
                          color: token.colorTextHeading,
                          fontVariantNumeric: 'tabular-nums',
                        }}
                      >
                        {item.highlightCount.toLocaleString()}
                      </div>
                    </div>
                  )}
                </Flex>
              </Flex>
            </div>
          );
        })}
      </Flex>
    </Flex>
  );
};
