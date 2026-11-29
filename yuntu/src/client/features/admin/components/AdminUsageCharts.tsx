import { ADMIN_CARD_CLASS } from './adminUi';
import { useAdminOverview, fmtYuan, fmtMetricVal } from "./useAdminOverview";
import type { ChartMetric } from "./useAdminOverview";

type renderAdminUsageChartsProps = Pick<ReturnType<typeof useAdminOverview>,
  "metricSummaryValue" | "rangeLabel" | "peakValue" | "peakLabel" | "setChartMetric" | "chartMetric" | "series" |
  "peakIdx" | "range" | "totalModalityReqs" | "modalityRows" | "pointsConsumed" | "requestsTotal" | "m"
> & {
  fmtAxisTick: (metric: ChartMetric, v: number) => string;
  formatBucketLabel: (bucket: string, isHourly: boolean) => string;
  MODALITY_SHADES: string[];
  modalityLabel: (modality: string) => string;
};

export function renderAdminUsageCharts({
  metricSummaryValue, rangeLabel, peakValue, peakLabel, setChartMetric, chartMetric, series,
  peakIdx, range, totalModalityReqs, modalityRows, pointsConsumed, requestsTotal, m,
  fmtAxisTick, formatBucketLabel, MODALITY_SHADES, modalityLabel,
}: renderAdminUsageChartsProps) {
  return (
    <div className="grid grid-cols-1 lg:grid-cols-12 gap-4 items-stretch lg:flex-[1.18] min-h-[290px]">
      <div className={`lg:col-span-8 ${ADMIN_CARD_CLASS} p-5 sm:p-6 flex flex-col justify-between gap-4`}>
        <div className="flex flex-wrap items-start justify-between gap-3 shrink-0">
          <div>
            <div className="text-sm font-semibold text-zinc-900">中转营收与消耗趋势</div>
            <div className="mt-1.5 flex flex-wrap items-center gap-2.5">
              <span className="text-[26px] leading-tight font-semibold tracking-[-0.02em] tabular-nums text-zinc-950">
                {metricSummaryValue}
              </span>
              <span className="text-xs text-zinc-500 tabular-nums">{rangeLabel}累计实扣汇总</span>
              {peakValue > 0 && (
                <span className="inline-flex items-center rounded-full border border-zinc-200/80 bg-zinc-100 px-2.5 py-0.5 text-xs font-medium text-zinc-700 tabular-nums">
                  单日峰值 {peakLabel}
                </span>
              )}
            </div>
          </div>

          <div className="inline-flex items-center rounded-md border border-zinc-200 bg-zinc-100/80 p-1 text-xs font-medium">
            {[
              { id: 'revenueYuan' as const, label: '折合营收' },
              { id: 'points' as const, label: '消耗积分' },
              { id: 'requests' as const, label: '调用次数' },
            ].map((opt) => (
              <button
                key={opt.id}
                type="button"
                onClick={() => setChartMetric(opt.id)}
                className={`px-2.5 py-1 rounded-[5px] transition-colors ${
                  chartMetric === opt.id
                    ? 'bg-white text-zinc-950 shadow-2xs border border-zinc-200/80'
                    : 'text-zinc-500 hover:text-zinc-950'
                }`}
              >
                {opt.label}
              </button>
            ))}
          </div>
        </div>

        {/* 坐标网格化柱状图（使用绝对定位层撑满 flex-1 容器高度，确保百分比柱高不塌陷） */}
        <div className="flex-1 min-h-[195px] flex items-stretch gap-3 pt-2">
          {/* Y 轴参考刻度 */}
          <div className="w-12 sm:w-14 shrink-0 flex flex-col justify-between text-right text-xs text-zinc-400 tabular-nums pt-5 pb-6 select-none">
            <span>{peakValue > 0 ? fmtAxisTick(chartMetric, peakValue) : '—'}</span>
            <span>{peakValue > 0 ? fmtAxisTick(chartMetric, peakValue / 2) : '—'}</span>
            <span>0</span>
          </div>

          <div className="relative flex-1 min-w-0">
            {/* 水平参考线 */}
            <div className="pointer-events-none absolute inset-x-0 top-5 bottom-6 flex flex-col justify-between">
              <div className="border-t border-dashed border-zinc-200/80" />
              <div className="border-t border-dashed border-zinc-200/80" />
              <div className="border-t border-zinc-200" />
            </div>

            <div className="absolute inset-x-0 top-5 bottom-0 flex items-end gap-1.5 sm:gap-2">
              {series.length === 0 ? (
                <div className="w-full h-full flex items-center justify-center text-[13px] text-zinc-400 pb-6">
                  暂无趋势数据
                </div>
              ) : (
                series.map((pt, idx) => {
                  const val = Number(pt[chartMetric] || 0);
                  const pct = peakValue > 0 ? Math.max(val > 0 ? 8 : 3, Math.round((val / peakValue) * 100)) : 3;
                  const isPeak = idx === peakIdx && val > 0;
                  const label = formatBucketLabel(pt.bucket, range === '24h');
                  const showTick =
                    series.length <= 14 || idx % (range === '24h' ? 4 : 5) === 0 || idx === series.length - 1;
                  return (
                    <div
                      key={pt.bucket}
                      className="flex-1 min-w-0 h-full flex flex-col justify-end items-center group"
                      title={`${label}: 营收 ¥${pt.revenueYuan.toFixed(3)} · 积分 ${pt.points.toFixed(2)} · 调用 ${pt.requests} 次`}
                    >
                      <div className="w-full flex-1 min-h-0 flex items-end justify-center">
                        <div
                          className={`relative w-full max-w-[28px] transition-all ${
                            isPeak
                              ? 'bg-zinc-900 group-hover:bg-zinc-800 rounded-t-md'
                              : val > 0
                                ? 'bg-zinc-400/75 group-hover:bg-zinc-700 rounded-t-md'
                                : 'bg-zinc-200/70 rounded-t-sm'
                          }`}
                          style={{ height: val > 0 ? `${pct}%` : '6px' }}
                        >
                          {isPeak && series.length <= 14 && (
                            <span className="absolute -top-5 left-1/2 -translate-x-1/2 text-[11px] font-medium text-zinc-700 tabular-nums whitespace-nowrap pointer-events-none">
                              {fmtMetricVal(chartMetric, val)}
                            </span>
                          )}
                        </div>
                      </div>
                      <span className="h-6 pt-1.5 text-xs text-zinc-500 tabular-nums truncate shrink-0">
                        {showTick ? label : ''}
                      </span>
                    </div>
                  );
                })
              )}
            </div>
          </div>
        </div>
      </div>

      {/* 右侧 4 列：模态调用分布 */}
      <div className={`lg:col-span-4 ${ADMIN_CARD_CLASS} p-5 sm:p-6 flex flex-col justify-between gap-4`}>
        <div className="shrink-0">
          <div className="flex items-center justify-between gap-2">
            <div className="text-sm font-semibold text-zinc-900">各模态调用分布</div>
            <span className="text-xs text-zinc-400 tabular-nums">近 {rangeLabel}</span>
          </div>
          <div className="mt-1.5 flex items-baseline gap-2">
            <span className="text-[26px] leading-tight font-semibold tracking-[-0.02em] tabular-nums text-zinc-950">
              {totalModalityReqs.toLocaleString()}
            </span>
            <span className="text-xs text-zinc-500">次成功结算</span>
          </div>
        </div>

        {/* 总体构成比例条 */}
        <div className="h-2 w-full rounded-full bg-zinc-100 overflow-hidden flex shrink-0">
          {totalModalityReqs > 0 &&
            modalityRows
              .filter((r) => r.requests > 0)
              .map((item, i) => {
                const share = (item.requests / totalModalityReqs) * 100;
                return (
                  <div
                    key={item.modality}
                    className={MODALITY_SHADES[i % MODALITY_SHADES.length]}
                    style={{ width: `${Math.max(4, share)}%` }}
                  />
                );
              })}
        </div>

        {/* 四类模态逐行分布 */}
        <div className="flex-1 flex flex-col justify-evenly gap-2">
          {modalityRows.map((item, i) => {
            const shareNum = totalModalityReqs > 0 ? (item.requests / totalModalityReqs) * 100 : 0;
            const active = item.requests > 0;
            return (
              <div key={item.modality} className="space-y-1.5">
                <div className="flex items-center justify-between text-[13px] tabular-nums">
                  <span className="inline-flex items-center gap-2 text-zinc-700">
                    <span
                      className={`h-2 w-2 rounded-full ${
                        active ? MODALITY_SHADES[i % MODALITY_SHADES.length] : 'bg-zinc-200'
                      }`}
                    />
                    <span className={active ? 'font-medium text-zinc-900' : 'text-zinc-500'}>
                      {modalityLabel(item.modality)}
                    </span>
                  </span>
                  <span className={active ? 'font-medium text-zinc-950' : 'text-zinc-400'}>
                    {item.requests.toLocaleString()} 次
                    <span className="text-xs text-zinc-400 ml-1.5">({shareNum.toFixed(1)}%)</span>
                  </span>
                </div>
                <div className="h-1.5 w-full rounded-full bg-zinc-100 overflow-hidden">
                  {active && (
                    <div
                      className={`h-full rounded-full ${MODALITY_SHADES[i % MODALITY_SHADES.length]}`}
                      style={{ width: `${Math.max(4, Math.round(shareNum))}%` }}
                    />
                  )}
                </div>
              </div>
            );
          })}
        </div>

        <div className="shrink-0 pt-3 border-t border-zinc-100 flex items-center justify-between text-xs text-zinc-500 tabular-nums">
          <span>周期实扣 {pointsConsumed.toFixed(2)} 积分</span>
          <span>
            单次均收 {requestsTotal > 0 ? fmtYuan((m?.revenueYuan ?? 0) / requestsTotal) : '¥0.000'}
          </span>
        </div>
      </div>
    </div>
  );
}
