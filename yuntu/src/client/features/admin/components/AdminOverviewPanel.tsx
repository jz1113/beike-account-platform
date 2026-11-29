import { renderAdminUsageCharts } from "./AdminUsageCharts";
import {
  AlertTriangle,
  CheckCircle2,
  RefreshCw,
  ShieldCheck,
} from 'lucide-react';
import {
  ADMIN_BTN_SECONDARY,
  ADMIN_CARD_CLASS,
  AdminBadge,
  AdminPageHeader,
} from './adminUi';
import { useAdminOverview, RANGES, fmtYuan } from "./useAdminOverview";
import type { ChartMetric, Props } from "./useAdminOverview";

const MODALITY_SHADES = ['bg-zinc-900', 'bg-zinc-600', 'bg-zinc-400', 'bg-zinc-300'];

function fmtAxisTick(metric: ChartMetric, v: number): string {
  if (v <= 0) return '0';
  if (metric === 'revenueYuan') return `¥${v.toFixed(v >= 10 ? 1 : 3)}`;
  if (metric === 'points') return v >= 10 ? v.toFixed(0) : v.toFixed(2);
  return Math.round(v).toLocaleString();
}

function formatBucketLabel(bucket: string, isHourly: boolean): string {
  if (!bucket) return '';
  if (isHourly) {
    const d = new Date(bucket);
    if (!Number.isNaN(d.getTime())) {
      return `${String(d.getHours()).padStart(2, '0')}:00`;
    }
    return bucket.slice(11, 16) || bucket;
  }
  return bucket.slice(5);
}

function modalityLabel(modality: string): string {
  switch (modality) {
    case 'multimodal':
      return '文本 / 多模态';
    case 'image':
      return '图片生成';
    case 'video':
      return '视频生成';
    case 'voice':
      return '音频合成';
    default:
      return modality || '其他';
  }
}

/** 管理后台首页仪表盘：纯监控视图（铺满工作区且不提供跨页面跳转按钮），展示渠道额度、调用规模、积分消耗与营收分布。 */
export function AdminOverviewPanel(props: Props) {
  const {
    onChangeRange, range, onRefresh, loading, handleSyncChannels, syncingChannels, channelBalanceYuan,
    m, rangeLabel, requestsTotal, successRate, pointsConsumed, avgPointsPerReq, marginPct,
    metricSummaryValue, peakValue, peakLabel, setChartMetric, chartMetric, series, peakIdx,
    totalModalityReqs, modalityRows, topModels, maxModelPoints, totalTopModelPoints, totalTopModelProfit, alerts,
  } = useAdminOverview(props);

  return (
    <div className="flex-1 flex flex-col gap-4">
      <div className="shrink-0">
        <AdminPageHeader
          title="仪表盘"
          description="实时汇总全站中转渠道额度、API 调用规模、算力积分消耗与人民币折合营收"
          actions={
            <>
              <div className="inline-flex h-9 items-center rounded-md border border-zinc-200 bg-zinc-100/80 p-1 text-[13px] tabular-nums">
                {RANGES.map((item) => (
                  <button
                    key={item.id}
                    type="button"
                    onClick={() => onChangeRange(item.id)}
                    className={`h-7 px-2.5 rounded-[5px] transition-colors ${
                      range === item.id
                        ? 'bg-white text-zinc-950 font-medium shadow-2xs border border-zinc-200/80'
                        : 'text-zinc-500 hover:text-zinc-950'
                    }`}
                  >
                    {item.label}
                  </button>
                ))}
              </div>
              <button
                type="button"
                onClick={onRefresh}
                disabled={loading}
                aria-label="刷新概览数据"
                className={ADMIN_BTN_SECONDARY}
              >
                <RefreshCw className={`w-3.5 h-3.5 ${loading ? 'animate-spin' : ''}`} />
                <span>刷新</span>
              </button>
            </>
          }
        />
      </div>

      {/* 顶部四等分联排 KPI 概览卡片 */}
      <div
        className={`${ADMIN_CARD_CLASS} shrink-0 grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-4 divide-y sm:divide-y-0 sm:divide-x divide-zinc-200/90 overflow-hidden`}
      >
        <div className="p-5 sm:px-6 sm:py-5 flex flex-col justify-between">
          <div className="flex items-center justify-between gap-2 text-[13px] font-medium text-zinc-600">
            <span>中转渠道总额度</span>
            <button
              type="button"
              onClick={() => void handleSyncChannels()}
              disabled={syncingChannels}
              className="inline-flex items-center gap-1 rounded px-1.5 py-0.5 text-xs font-medium text-zinc-500 hover:bg-zinc-100 hover:text-zinc-950 disabled:opacity-50 transition-colors"
              title="从上游接口实时同步各启用渠道额度"
            >
              <RefreshCw className={`w-3 h-3 ${syncingChannels ? 'animate-spin' : ''}`} />
              <span>{syncingChannels ? '同步中…' : '同步余额'}</span>
            </button>
          </div>
          <div className="mt-2.5 text-[28px] leading-none font-semibold tracking-[-0.025em] tabular-nums text-zinc-950">
            ¥{channelBalanceYuan.toFixed(2)}
          </div>
          <div className="mt-3.5 pt-3 border-t border-zinc-100 text-xs text-zinc-500 flex items-center justify-between gap-2 tabular-nums">
            <span>
              在线渠道 {m?.enabledChannels ?? 0}/{m?.totalChannels ?? 0}
            </span>
            <span>
              已配余分 {(m?.remainingPoints ?? 0).toLocaleString(undefined, { maximumFractionDigits: 1 })} 点
            </span>
          </div>
        </div>

        <div className="p-5 sm:px-6 sm:py-5 flex flex-col justify-between">
          <div className="flex items-center justify-between gap-2 text-[13px] font-medium text-zinc-600">
            <span>当前调用次数</span>
            <span className="rounded bg-zinc-100 px-2 py-0.5 text-xs font-medium text-zinc-600 tabular-nums">
              近 {rangeLabel}
            </span>
          </div>
          <div className="mt-2.5 text-[28px] leading-none font-semibold tracking-[-0.025em] tabular-nums text-zinc-950">
            {requestsTotal.toLocaleString()}
          </div>
          <div className="mt-3.5 pt-3 border-t border-zinc-100 text-xs flex items-center justify-between gap-2 tabular-nums">
            <span className="text-zinc-500">成功 {(m?.requestsSuccess ?? 0).toLocaleString()} 次</span>
            <span className={successRate >= 95 ? 'text-emerald-700 font-medium' : 'text-amber-600 font-medium'}>
              成功率 {successRate.toFixed(1)}%
            </span>
          </div>
        </div>

        <div className="p-5 sm:px-6 sm:py-5 flex flex-col justify-between">
          <div className="flex items-center justify-between gap-2 text-[13px] font-medium text-zinc-600">
            <span>已消耗积分</span>
            <span className="text-xs text-zinc-400 tabular-nums">按实扣核算</span>
          </div>
          <div className="mt-2.5 text-[28px] leading-none font-semibold tracking-[-0.025em] tabular-nums text-zinc-950">
            {pointsConsumed.toFixed(2)}
            <span className="text-[13px] font-normal text-zinc-500 ml-1">积分</span>
          </div>
          <div className="mt-3.5 pt-3 border-t border-zinc-100 text-xs text-zinc-500 flex items-center justify-between gap-2 tabular-nums">
            <span>单次均耗 {avgPointsPerReq.toFixed(2)} 点</span>
            <span>上游成本 {fmtYuan(m?.costYuan ?? 0)}</span>
          </div>
        </div>

        <div className="p-5 sm:px-6 sm:py-5 flex flex-col justify-between">
          <div className="flex items-center justify-between gap-2 text-[13px] font-medium text-zinc-600">
            <span>折合营收</span>
            <AdminBadge
              tone={
                requestsTotal === 0
                  ? 'neutral'
                  : marginPct < 0
                    ? 'danger'
                    : marginPct < 30
                      ? 'warning'
                      : 'success'
              }
            >
              {requestsTotal === 0 ? '待核算' : `毛利 ${marginPct.toFixed(1)}%`}
            </AdminBadge>
          </div>
          <div className="mt-2.5 text-[28px] leading-none font-semibold tracking-[-0.025em] tabular-nums text-zinc-950">
            {fmtYuan(m?.revenueYuan ?? 0)}
          </div>
          <div className="mt-3.5 pt-3 border-t border-zinc-100 text-xs text-zinc-500 flex items-center justify-between gap-2 tabular-nums">
            <span>
              净毛利 {(m?.profitYuan ?? 0) >= 0 ? '+' : ''}
              {fmtYuan(m?.profitYuan ?? 0)}
            </span>
            <span>待履约 ¥{(m?.deferredYuan ?? 0).toFixed(2)}</span>
          </div>
        </div>
      </div>

      {/* 中部：左侧趋势柱状图 + 右侧模态分布卡片（自适应铺满纵向空间） */}
      {renderAdminUsageCharts({
        metricSummaryValue, rangeLabel, peakValue, peakLabel, setChartMetric, chartMetric, series,
        peakIdx, range, totalModalityReqs, modalityRows, pointsConsumed, requestsTotal, m,
        fmtAxisTick, formatBucketLabel, MODALITY_SHADES, modalityLabel,
      })}

      {/* 底部等高双卡：Top 10 模型排行 + 健康监测（撑满剩余视口高度） */}
      <div className="grid grid-cols-1 lg:grid-cols-12 gap-4 items-stretch lg:flex-1 min-h-[240px]">
        <div className={`lg:col-span-7 ${ADMIN_CARD_CLASS} overflow-hidden flex flex-col`}>
          <div className="px-5 sm:px-6 py-4 border-b border-zinc-200/80 flex items-center justify-between gap-2 shrink-0">
            <div>
              <h2 className="text-sm font-semibold text-zinc-950">高消耗模型排行（Top 10）</h2>
              <p className="text-xs text-zinc-500 mt-0.5">按当前周期实扣积分倒序排列</p>
            </div>
            <span className="text-xs text-zinc-400 tabular-nums">近 {rangeLabel}</span>
          </div>

          {topModels.length === 0 ? (
            <div className="flex-1 px-6 py-10 flex items-center justify-center text-[13px] text-zinc-500">
              当前时间窗暂无模型调用记录。
            </div>
          ) : (
            <>
              <div className="overflow-x-auto flex-1">
                <table className="w-full text-left text-[13px]">
                  <thead className="bg-zinc-50/80 text-xs font-medium text-zinc-500 border-b border-zinc-200/80">
                    <tr>
                      <th className="px-5 sm:px-6 py-2.5">模型</th>
                      <th className="px-3 py-2.5">模态</th>
                      <th className="px-3 py-2.5 text-right">调用</th>
                      <th className="px-3 py-2.5 text-right">消耗积分</th>
                      <th className="px-3 py-2.5 text-right">折合营收</th>
                      <th className="px-5 sm:px-6 py-2.5 text-right">毛利</th>
                    </tr>
                  </thead>
                  <tbody className="divide-y divide-zinc-200/80 tabular-nums">
                    {topModels.map((row, idx) => {
                      const profit = row.revenueYuan - row.costYuan;
                      const ratio = maxModelPoints > 0 ? Math.max(6, Math.round((row.points / maxModelPoints) * 100)) : 0;
                      return (
                        <tr
                          key={`${row.model}-${row.modality}`}
                          className="hover:bg-zinc-50/80 transition-colors"
                        >
                          <td className="px-5 sm:px-6 py-3">
                            <div className="flex items-center gap-2.5 min-w-0">
                              <span
                                className={`inline-flex h-5 w-5 shrink-0 items-center justify-center rounded text-xs font-semibold tabular-nums ${
                                  idx === 0 ? 'bg-zinc-900 text-white' : 'bg-zinc-100 text-zinc-600'
                                }`}
                              >
                                {idx + 1}
                              </span>
                              <span className="font-medium text-zinc-950 truncate" title={row.model}>
                                {row.model}
                              </span>
                            </div>
                          </td>
                          <td className="px-3 py-3">
                            <AdminBadge tone="neutral">{modalityLabel(row.modality)}</AdminBadge>
                          </td>
                          <td className="px-3 py-3 text-right text-zinc-700">
                            {row.requests.toLocaleString()}
                          </td>
                          <td className="px-3 py-3 text-right">
                            <div className="font-medium text-zinc-950">{row.points.toFixed(2)}</div>
                            <div className="mt-1 ml-auto h-1 w-16 rounded-full bg-zinc-100 overflow-hidden">
                              <div className="h-full rounded-full bg-zinc-400" style={{ width: `${ratio}%` }} />
                            </div>
                          </td>
                          <td className="px-3 py-3 text-right text-zinc-600">
                            {fmtYuan(row.revenueYuan)}
                          </td>
                          <td
                            className={`px-5 sm:px-6 py-3 text-right font-semibold ${
                              profit < 0 ? 'text-red-600' : 'text-emerald-700'
                            }`}
                          >
                            {fmtYuan(profit)}
                          </td>
                        </tr>
                      );
                    })}
                  </tbody>
                </table>
              </div>

              <div className="mt-auto shrink-0 px-5 sm:px-6 py-3 border-t border-zinc-100 bg-zinc-50/40 flex flex-wrap items-center justify-between gap-2 text-xs text-zinc-500 tabular-nums">
                <span>上榜活跃模型 {topModels.length} 个</span>
                <span>
                  合计实扣 {totalTopModelPoints.toFixed(2)} 积分 · 合计毛利{' '}
                  <span className={`font-medium ${totalTopModelProfit < 0 ? 'text-red-600' : 'text-emerald-700'}`}>
                    {fmtYuan(totalTopModelProfit)}
                  </span>
                </span>
              </div>
            </>
          )}
        </div>

        <div className={`lg:col-span-5 ${ADMIN_CARD_CLASS} p-5 sm:p-6 flex flex-col justify-between gap-3.5`}>
          <div className="flex items-center justify-between gap-2 shrink-0">
            <div className="flex items-center gap-2">
              {alerts.length > 0 ? (
                <AlertTriangle className="w-4 h-4 text-amber-600" />
              ) : (
                <ShieldCheck className="w-4 h-4 text-zinc-700" />
              )}
              <h2 className="text-sm font-semibold text-zinc-950">
                {alerts.length > 0 ? `渠道与毛利风险 (${alerts.length})` : '渠道与毛利健康监测'}
              </h2>
            </div>
            <AdminBadge tone={alerts.length > 0 ? 'warning' : 'success'}>
              {alerts.length > 0 ? `${alerts.length} 项待关注` : '运行正常'}
            </AdminBadge>
          </div>

          {alerts.length === 0 ? (
            <div className="flex-1 flex flex-col justify-between gap-3">
              <div className="shrink-0 rounded-lg border border-emerald-200/80 bg-emerald-50/50 p-3.5 flex items-start gap-2.5">
                <CheckCircle2 className="w-4 h-4 text-emerald-600 shrink-0 mt-0.5" />
                <div className="space-y-0.5">
                  <div className="text-[13px] font-medium text-zinc-950">全链路运行健康</div>
                  <p className="text-xs text-zinc-600 leading-relaxed">
                    所有已启用渠道余额与毛利均满足平台预设红线。
                  </p>
                </div>
              </div>

              <div className="flex-1 flex flex-col justify-evenly divide-y divide-zinc-100 rounded-lg border border-zinc-200/80 bg-zinc-50/50 px-4 text-xs tabular-nums">
                <div className="py-2.5 flex items-center justify-between gap-2">
                  <span className="text-zinc-600">
                    上游渠道连通 · {m?.enabledChannels ?? 0}/{m?.totalChannels ?? 0} 已启用
                  </span>
                  <span className="font-medium text-zinc-900">总额度 ¥{channelBalanceYuan.toFixed(2)}</span>
                </div>
                <div className="py-2.5 flex items-center justify-between gap-2">
                  <span className="text-zinc-600">
                    周期调用质量 · 成功 {(m?.requestsSuccess ?? 0).toLocaleString()} / {requestsTotal.toLocaleString()} 次
                  </span>
                  <span className="font-medium text-zinc-900">成功率 {successRate.toFixed(1)}%</span>
                </div>
                <div className="py-2.5 flex items-center justify-between gap-2">
                  <span className="text-zinc-600">
                    周期毛利水位 · {requestsTotal > 0 ? `综合 ${marginPct.toFixed(1)}%` : '待核算'}
                  </span>
                  <span className="font-medium text-zinc-900">
                    净毛利 {(m?.profitYuan ?? 0) >= 0 ? '+' : ''}
                    {fmtYuan(m?.profitYuan ?? 0)}
                  </span>
                </div>
                <div className="py-2.5 flex items-center justify-between gap-2">
                  <span className="text-zinc-600">
                    密钥履约储备 · 已配 {(m?.remainingPoints ?? 0).toLocaleString(undefined, { maximumFractionDigits: 1 })} 点
                  </span>
                  <span className="font-medium text-zinc-900">待履约 ¥{(m?.deferredYuan ?? 0).toFixed(2)}</span>
                </div>
              </div>
            </div>
          ) : (
            <div className="divide-y divide-zinc-200/80 border-t border-zinc-200/80 max-h-[260px] overflow-y-auto flex-1">
              {alerts.slice(0, 6).map((alert, idx) => (
                <div
                  key={`${alert.kind}-${alert.target}-${idx}`}
                  className="py-2.5 px-1 flex items-center justify-between gap-3"
                >
                  <div className="min-w-0">
                    <div className="text-[13px] font-medium text-zinc-950 truncate">{alert.target}</div>
                    <div className="text-xs text-zinc-500 truncate mt-0.5">{alert.message}</div>
                  </div>
                  <AdminBadge tone={alert.level === 'loss' ? 'danger' : 'warning'}>
                    {alert.level === 'loss' ? '亏损' : '预警'}
                  </AdminBadge>
                </div>
              ))}
            </div>
          )}
        </div>
      </div>
    </div>
  );
}
