import type { AdminOverviewData } from '@shared/contracts/admin';
import { useState } from 'react';
import { syncAllAdminChannelBalances } from '../api/adminClient';

export interface Props {
  overview: AdminOverviewData | null;
  loading: boolean;
  range: '24h' | '7d' | '14d' | '30d';
  onChangeRange: (next: '24h' | '7d' | '14d' | '30d') => void;
  onRefresh: () => void;
}

export const RANGES: Array<{ id: '24h' | '7d' | '14d' | '30d'; label: string }> = [
  { id: '24h', label: '24h' },
  { id: '7d', label: '7天' },
  { id: '14d', label: '14天' },
  { id: '30d', label: '30天' },
];

const STANDARD_MODALITIES = ['multimodal', 'image', 'video', 'voice'] as const;

export type ChartMetric = 'revenueYuan' | 'points' | 'requests';

export function fmtYuan(v: number): string {
  return `¥${v.toFixed(Math.abs(v) >= 100 ? 2 : 3)}`;
}

export function fmtMetricVal(metric: ChartMetric, v: number): string {
  if (metric === 'revenueYuan') return fmtYuan(v);
  if (metric === 'points') return `${v.toFixed(v >= 100 ? 1 : 2)} 点`;
  return `${Math.round(v).toLocaleString()} 次`;
}

export function useAdminOverview({ overview, loading, range, onChangeRange, onRefresh }: Props) {
  const [chartMetric, setChartMetric] = useState<ChartMetric>('revenueYuan');
  const [syncingChannels, setSyncingChannels] = useState(false);

  const handleSyncChannels = async () => {
    setSyncingChannels(true);
    try {
      await syncAllAdminChannelBalances();
      onRefresh();
    } catch {
      onRefresh();
    } finally {
      setSyncingChannels(false);
    }
  };

  const m = overview?.metrics;
  const series = overview?.series ?? [];
  const modalityBreakdown = overview?.modalityBreakdown ?? [];
  const alerts = overview?.alerts ?? [];
  const topModels = overview?.topModels ?? [];

  const marginPct = m?.marginPercent ?? 0;
  const requestsTotal = m?.requestsTotal ?? 0;
  const pointsConsumed = m?.pointsConsumed ?? 0;
  const successRate = m?.successRate ?? 100;
  const channelBalanceYuan = m?.channelBalanceYuan ?? 0;
  const avgPointsPerReq = requestsTotal > 0 ? pointsConsumed / requestsTotal : 0;
  const maxModelPoints = topModels.reduce((max, item) => Math.max(max, item.points), 0);
  const totalTopModelPoints = topModels.reduce((sum, item) => sum + item.points, 0);
  const totalTopModelProfit = topModels.reduce((sum, item) => sum + (item.revenueYuan - item.costYuan), 0);

  const rangeLabel = RANGES.find((r) => r.id === range)?.label ?? range;
  const chartValues = series.map((pt) => Number(pt[chartMetric] || 0));
  const peakValue = chartValues.reduce((max, v) => Math.max(max, v), 0);
  const peakIdx = peakValue > 0 ? chartValues.indexOf(peakValue) : -1;
  const totalModalityReqs = modalityBreakdown.reduce((acc, row) => acc + row.requests, 0);

  const modalityRows = (() => {
    const byModality = new Map(modalityBreakdown.map((item) => [item.modality, item]));
    const orderedKeys = [...STANDARD_MODALITIES] as string[];
    for (const item of modalityBreakdown) {
      if (!orderedKeys.includes(item.modality)) orderedKeys.push(item.modality);
    }
    return orderedKeys.map((mod) => ({
      modality: mod,
      requests: byModality.get(mod)?.requests ?? 0,
      points: byModality.get(mod)?.points ?? 0,
    }));
  })();

  const metricSummaryValue =
    chartMetric === 'revenueYuan'
      ? fmtYuan(m?.revenueYuan ?? 0)
      : chartMetric === 'points'
        ? `${pointsConsumed.toFixed(2)} 积分`
        : `${requestsTotal.toLocaleString()} 次`;

  const peakLabel = fmtMetricVal(chartMetric, peakValue);

  return {
    onChangeRange, range, onRefresh, loading, handleSyncChannels, syncingChannels, channelBalanceYuan,
    m, rangeLabel, requestsTotal, successRate, pointsConsumed, avgPointsPerReq, marginPct,
    metricSummaryValue, peakValue, peakLabel, setChartMetric, chartMetric, series, peakIdx,
    totalModalityReqs, modalityRows, topModels, maxModelPoints, totalTopModelPoints, totalTopModelProfit, alerts,
  };
}
