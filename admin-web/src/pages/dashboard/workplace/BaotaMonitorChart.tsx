import React, { useMemo, useState } from 'react';
import type { SystemMetricPoint } from '@/services/manage/types';

interface BaotaMonitorChartProps {
  data: SystemMetricPoint[];
  mode: 'net' | 'sys';
}

function buildSmoothPath(points: { x: number; y: number }[]): string {
  if (points.length === 0) return '';
  if (points.length === 1) return `M ${points[0].x} ${points[0].y}`;
  let d = `M ${points[0].x.toFixed(1)} ${points[0].y.toFixed(1)}`;
  for (let i = 0; i < points.length - 1; i++) {
    const p0 = points[Math.max(0, i - 1)];
    const p1 = points[i];
    const p2 = points[i + 1];
    const p3 = points[Math.min(points.length - 1, i + 2)];
    const cp1x = p1.x + (p2.x - p0.x) / 6;
    const cp1y = p1.y + (p2.y - p0.y) / 6;
    const cp2x = p2.x - (p3.x - p1.x) / 6;
    const cp2y = p2.y - (p3.y - p1.y) / 6;
    d += ` C ${cp1x.toFixed(1)} ${cp1y.toFixed(1)}, ${cp2x.toFixed(1)} ${cp2y.toFixed(1)}, ${p2.x.toFixed(1)} ${p2.y.toFixed(1)}`;
  }
  return d;
}

export function formatKBps(kbps: number): string {
  if (!Number.isFinite(kbps) || kbps <= 0) return '0 KB/s';
  if (kbps >= 1024) return `${(kbps / 1024).toFixed(2)} MB/s`;
  return `${kbps.toFixed(1)} KB/s`;
}

/**
 * 宝塔面板风格双序列实时面积折线图（纯 SVG 响应式渲染 + 悬浮准星提示）
 */
export const BaotaMonitorChart: React.FC<BaotaMonitorChartProps> = ({
  data,
  mode,
}) => {
  const [hoverIdx, setHoverIdx] = useState<number | null>(null);

  const series = useMemo(() => {
    const raw =
      data.length >= 2
        ? data
        : data.length === 1
          ? [data[0], data[0]]
          : [
              {
                time: '--:--:--',
                cpuPct: 0,
                memPct: 0,
                loadPct: 0,
                netRxKBps: 0,
                netTxKBps: 0,
              },
              {
                time: '--:--:--',
                cpuPct: 0,
                memPct: 0,
                loadPct: 0,
                netRxKBps: 0,
                netTxKBps: 0,
              },
            ];

    return raw;
  }, [data]);

  const width = 680;
  const height = 228;
  const padL = 52;
  const padR = 16;
  const padT = 16;
  const padB = 28;
  const plotW = width - padL - padR;
  const plotH = height - padT - padB;

  const isNet = mode === 'net';
  const sanitize = (v: number) => (Number.isFinite(v) ? v : 0);
  const primaryVals = series.map((p) =>
    sanitize(isNet ? p.netTxKBps : p.cpuPct),
  );
  const secondaryVals = series.map((p) =>
    sanitize(isNet ? p.netRxKBps : p.memPct),
  );

  const maxVal = useMemo(() => {
    if (!isNet) return 100;
    const peak = Math.max(...primaryVals, ...secondaryVals, 8);
    if (!Number.isFinite(peak) || peak <= 10) return 10;
    if (peak <= 50) return Math.ceil(peak / 10) * 10;
    if (peak <= 500) return Math.ceil(peak / 50) * 50;
    return Math.ceil(peak / 200) * 200;
  }, [isNet, primaryVals, secondaryVals]);

  const toCoords = (vals: number[]) =>
    vals.map((raw, i) => {
      const v = Number.isFinite(raw) ? raw : 0;
      const ratioX = series.length > 1 ? i / (series.length - 1) : 0;
      const ratioY = maxVal > 0 ? Math.max(0, Math.min(1, v / maxVal)) : 0;
      return {
        x: padL + ratioX * plotW,
        y: padT + plotH - ratioY * plotH,
      };
    });

  const ptsA = toCoords(primaryVals);
  const ptsB = toCoords(secondaryVals);
  const lineA = buildSmoothPath(ptsA);
  const lineB = buildSmoothPath(ptsB);

  const areaA =
    ptsA.length > 0
      ? `${lineA} L ${ptsA[ptsA.length - 1].x.toFixed(1)} ${(padT + plotH).toFixed(1)} L ${ptsA[0].x.toFixed(1)} ${(padT + plotH).toFixed(1)} Z`
      : '';
  const areaB =
    ptsB.length > 0
      ? `${lineB} L ${ptsB[ptsB.length - 1].x.toFixed(1)} ${(padT + plotH).toFixed(1)} L ${ptsB[0].x.toFixed(1)} ${(padT + plotH).toFixed(1)} Z`
      : '';

  const gridRatios = [0, 0.25, 0.5, 0.75, 1];
  const tickIndices = useMemo(() => {
    const n = series.length;
    if (n <= 4) return series.map((_, i) => i);
    return [0, Math.floor((n - 1) / 3), Math.floor(((n - 1) * 2) / 3), n - 1];
  }, [series]);

  const activePoint = hoverIdx !== null ? series[hoverIdx] : undefined;
  const ptA = hoverIdx !== null ? ptsA[hoverIdx] : undefined;
  const ptB = hoverIdx !== null ? ptsB[hoverIdx] : undefined;

  const colorA = 'var(--ant-blue-7)';
  const colorB = 'var(--ant-green-8)';
  const labelA = isNet ? '上行' : 'CPU';
  const labelB = isNet ? '下行' : '内存';

  return (
    <div style={{ position: 'relative', width: '100%', minHeight: 228 }}>
      <svg
        role="img"
        aria-label={
          isNet ? '实时网络流量监控曲线' : '实时 CPU 与内存趋势监控曲线'
        }
        viewBox={`0 0 ${width} ${height}`}
        style={{ width: '100%', height: 'auto', display: 'block' }}
        onMouseLeave={() => setHoverIdx(null)}
        onMouseMove={(e) => {
          const rect = e.currentTarget.getBoundingClientRect();
          if (rect.width <= 0) return;
          const relX = ((e.clientX - rect.left) / rect.width) * width;
          const clamped = Math.max(padL, Math.min(padL + plotW, relX));
          const idx = Math.round(
            ((clamped - padL) / plotW) * (series.length - 1),
          );
          setHoverIdx(Math.max(0, Math.min(series.length - 1, idx)));
        }}
      >
        <defs>
          <linearGradient id={`btGradA-${mode}`} x1="0" y1="0" x2="0" y2="1">
            <stop offset="0%" stopColor={colorA} stopOpacity={0.22} />
            <stop offset="100%" stopColor={colorA} stopOpacity={0.01} />
          </linearGradient>
          <linearGradient id={`btGradB-${mode}`} x1="0" y1="0" x2="0" y2="1">
            <stop offset="0%" stopColor={colorB} stopOpacity={0.2} />
            <stop offset="100%" stopColor={colorB} stopOpacity={0.01} />
          </linearGradient>
        </defs>

        {/* 水平参考网格与 Y 轴刻度 */}
        {gridRatios.map((r) => {
          const y = padT + plotH - r * plotH;
          const val = maxVal * r;
          const text = isNet
            ? val >= 1024
              ? `${(val / 1024).toFixed(1)}M`
              : `${Math.round(val)}K`
            : `${Math.round(val)}%`;
          return (
            <g key={r}>
              <line
                x1={padL}
                y1={y}
                x2={width - padR}
                y2={y}
                stroke={
                  r === 0
                    ? 'var(--ant-color-border)'
                    : 'var(--ant-color-border-secondary)'
                }
                strokeDasharray={r === 0 ? undefined : '4 3'}
                strokeWidth={1}
              />
              <text
                x={padL - 8}
                y={y + 3.5}
                textAnchor="end"
                fontSize={10.5}
                fill="var(--ant-color-text-secondary)"
              >
                {text}
              </text>
            </g>
          );
        })}

        {/* 面积填充 + 折线 */}
        {areaB && <path d={areaB} fill={`url(#btGradB-${mode})`} />}
        {areaA && <path d={areaA} fill={`url(#btGradA-${mode})`} />}
        {lineB && (
          <path
            d={lineB}
            fill="none"
            stroke={colorB}
            strokeWidth={2}
            strokeLinecap="round"
          />
        )}
        {lineA && (
          <path
            d={lineA}
            fill="none"
            stroke={colorA}
            strokeWidth={2}
            strokeLinecap="round"
          />
        )}

        {/* 悬停准星竖线与圆点 */}
        {ptA && ptB && (
          <g>
            <line
              x1={ptA.x}
              y1={padT}
              x2={ptA.x}
              y2={padT + plotH}
              stroke="var(--ant-color-text-secondary)"
              strokeDasharray="3 3"
              strokeWidth={1}
            />
            <circle
              cx={ptA.x}
              cy={ptA.y}
              r={4}
              fill="var(--ant-color-bg-container)"
              stroke={colorA}
              strokeWidth={2}
            />
            <circle
              cx={ptB.x}
              cy={ptB.y}
              r={4}
              fill="var(--ant-color-bg-container)"
              stroke={colorB}
              strokeWidth={2}
            />
          </g>
        )}

        {/* X 轴时间刻度 */}
        {tickIndices.map((idx) => (
          <text
            key={`${idx}-${series[idx]?.time}`}
            x={ptsA[idx]?.x ?? padL}
            y={height - 6}
            textAnchor={
              idx === 0 ? 'start' : idx === series.length - 1 ? 'end' : 'middle'
            }
            fontSize={10.5}
            fill="var(--ant-color-text-secondary)"
          >
            {series[idx]?.time || ''}
          </text>
        ))}
      </svg>

      {/* 悬浮浮层卡片 */}
      {activePoint && ptA && ptB && (
        <div
          style={{
            position: 'absolute',
            top: 8,
            right: 12,
            background: 'var(--ant-color-bg-elevated)',
            color: 'var(--ant-color-text)',
            padding: '6px 10px',
            borderRadius: 8,
            fontSize: 12,
            lineHeight: '18px',
            pointerEvents: 'none',
            boxShadow: 'var(--ant-box-shadow-secondary)',
          }}
        >
          <div
            style={{
              color: 'var(--ant-color-text-secondary)',
              marginBottom: 2,
            }}
          >
            采样 {activePoint.time}
          </div>
          <div>
            <span style={{ color: 'var(--ant-blue-7)' }}>● {labelA}：</span>
            <b>
              {isNet
                ? formatKBps(activePoint.netTxKBps)
                : `${sanitize(activePoint.cpuPct)}%`}
            </b>
          </div>
          <div>
            <span style={{ color: 'var(--ant-green-8)' }}>● {labelB}：</span>
            <b>
              {isNet
                ? formatKBps(activePoint.netRxKBps)
                : `${sanitize(activePoint.memPct)}%`}
            </b>
          </div>
        </div>
      )}
    </div>
  );
};
