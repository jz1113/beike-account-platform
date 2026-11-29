import { ADMIN_CARD_CLASS } from './adminUi';

export interface ChannelsDistributionSummary {
  all: number;
  enabled: number;
  disabled: number;
  totalBalanceYuan: number;
  autoSyncCount: number;
  totalBindings: number;
  totalPassed: number;
}

interface Props {
  summary: ChannelsDistributionSummary;
}

/** 算力渠道顶部三等分分布概览带：总额度、运行状态与模型映射分布。 */
export function AdminChannelsDistributionBar({ summary }: Props) {
  const enabledPct = summary.all > 0 ? Math.round((summary.enabled / summary.all) * 100) : 0;
  const passPct =
    summary.totalBindings > 0 ? ((summary.totalPassed / summary.totalBindings) * 100).toFixed(1) : '0.0';
  const manualCount = Math.max(0, summary.all - summary.autoSyncCount);

  return (
    <div
      className={`${ADMIN_CARD_CLASS} grid grid-cols-1 md:grid-cols-3 divide-y md:divide-y-0 md:divide-x divide-zinc-200/85 overflow-hidden`}
    >
      <div className="p-4 sm:px-5 flex flex-col justify-between gap-2">
        <div className="flex items-center justify-between text-xs text-zinc-500">
          <span className="font-medium text-zinc-700">渠道总额度</span>
          <span className="tabular-nums">
            {summary.autoSyncCount}/{summary.all} 自动查额
          </span>
        </div>
        <div className="text-[22px] leading-tight font-semibold tracking-tight text-zinc-950 tabular-nums">
          ¥{summary.totalBalanceYuan.toFixed(2)}
        </div>
        <div className="flex items-center justify-between text-[11px] text-zinc-500 tabular-nums">
          <span>自动同步 {summary.autoSyncCount} 个</span>
          <span>本地账本 {manualCount} 个</span>
        </div>
      </div>

      <div className="p-4 sm:px-5 flex flex-col justify-between gap-2">
        <div className="flex items-center justify-between text-xs text-zinc-500">
          <span className="font-medium text-zinc-700">渠道状态分布</span>
          <span className="tabular-nums">启用率 {enabledPct}%</span>
        </div>
        <div className="text-[22px] leading-tight font-semibold tracking-tight text-zinc-950 tabular-nums">
          {summary.enabled} / {summary.all}
        </div>
        <div className="space-y-1.5">
          <div className="h-1.5 w-full rounded-full bg-zinc-100 overflow-hidden">
            <div className="h-full rounded-full bg-emerald-600 transition-all" style={{ width: `${enabledPct}%` }} />
          </div>
          <div className="flex items-center justify-between text-[11px] text-zinc-500 tabular-nums">
            <span>启用中 {summary.enabled}</span>
            <span>已停用 {summary.disabled}</span>
          </div>
        </div>
      </div>

      <div className="p-4 sm:px-5 flex flex-col justify-between gap-2">
        <div className="flex items-center justify-between text-xs text-zinc-500">
          <span className="font-medium text-zinc-700">模型映射分布</span>
          <span className="tabular-nums">通过率 {passPct}%</span>
        </div>
        <div className="text-[22px] leading-tight font-semibold tracking-tight text-zinc-950 tabular-nums">
          {summary.totalBindings} 个
        </div>
        <div className="space-y-1.5">
          <div className="h-1.5 w-full rounded-full bg-zinc-100 overflow-hidden">
            <div className="h-full rounded-full bg-zinc-900 transition-all" style={{ width: `${passPct}%` }} />
          </div>
          <div className="flex items-center justify-between text-[11px] text-zinc-500 tabular-nums">
            <span>探活通过 {summary.totalPassed}</span>
            <span>待检/失败 {Math.max(0, summary.totalBindings - summary.totalPassed)}</span>
          </div>
        </div>
      </div>
    </div>
  );
}
