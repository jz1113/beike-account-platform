import type { CostAveragingMode } from '@shared/contracts/admin';
import { type FormEvent } from 'react';
import { Save, ShieldCheck } from 'lucide-react';
import { ADMIN_BTN_PRIMARY, ADMIN_CARD_CLASS, ADMIN_INPUT_CLASS, AdminSelect } from './adminUi';

const STRATEGY_OPTIONS = [
  { value: 'cost_first', label: '成本最优优先' },
  { value: 'priority_first', label: '渠道优先级优先' },
] as const;

const AVERAGING_OPTIONS = [
  { value: 'weighted', label: '流量加权均价（推荐）' },
  { value: 'simple_avg', label: '全渠道权重均价' },
  { value: 'lowest', label: '最低成本渠道基准' },
  { value: 'worst', label: '最贵渠道红线保底' },
] as const;

interface Props {
  pointsPerYuan: string;
  usdToCnyRate: string;
  minMarginPct: string;
  strategy: 'cost_first' | 'priority_first';
  costAveragingMode: CostAveragingMode;
  lowBalanceYuan: string;
  savingGlobal: boolean;
  onChangePointsPerYuan: (value: string) => void;
  onChangeUsdToCnyRate: (value: string) => void;
  onChangeMinMarginPct: (value: string) => void;
  onChangeStrategy: (value: 'cost_first' | 'priority_first') => void;
  onChangeCostAveragingMode: (value: CostAveragingMode) => void;
  onChangeLowBalanceYuan: (value: string) => void;
  onSubmit: (event: FormEvent) => void;
}

/** 全局积分倍率、多渠道加权换算口径与防亏损毛利红线配置卡片。 */
export function PricingGlobalRulesForm({
  pointsPerYuan,
  usdToCnyRate,
  minMarginPct,
  strategy,
  costAveragingMode,
  lowBalanceYuan,
  savingGlobal,
  onChangePointsPerYuan,
  onChangeUsdToCnyRate,
  onChangeMinMarginPct,
  onChangeStrategy,
  onChangeCostAveragingMode,
  onChangeLowBalanceYuan,
  onSubmit,
}: Props) {
  return (
    <form onSubmit={onSubmit} className={`${ADMIN_CARD_CLASS} p-5 space-y-4`}>
      <div className="flex flex-wrap items-center justify-between gap-2 border-b border-zinc-200 pb-3">
        <div className="flex items-center gap-2 text-sm font-semibold text-zinc-950">
          <ShieldCheck className="w-4 h-4 text-zinc-700" />
          <span>全局积分倍率与多渠道加权规则</span>
        </div>
        <span className="text-[11px] text-zinc-500">
          单位模型（图/视/音）建议价自动向上取整为整数积分；对话模型保留 0.01 积分精度。
        </span>
      </div>

      <div className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-3 gap-4 text-xs">
        <label className="space-y-1.5">
          <span className="font-medium text-zinc-900">1 元人民币 = 多少积分</span>
          <input
            type="number"
            min="1"
            value={pointsPerYuan}
            onChange={(e) => onChangePointsPerYuan(e.target.value)}
            className={`${ADMIN_INPUT_CLASS} tabular-nums`}
          />
        </label>
        <label className="space-y-1.5">
          <span className="font-medium text-zinc-900">全局 USD → CNY 汇率</span>
          <input
            type="number"
            step="0.01"
            value={usdToCnyRate}
            onChange={(e) => onChangeUsdToCnyRate(e.target.value)}
            className={`${ADMIN_INPUT_CLASS} tabular-nums`}
          />
        </label>
        <label className="space-y-1.5">
          <span className="font-medium text-zinc-900">最低保护毛利率 (%)</span>
          <input
            type="number"
            step="0.5"
            value={minMarginPct}
            onChange={(e) => onChangeMinMarginPct(e.target.value)}
            className={`${ADMIN_INPUT_CLASS} tabular-nums`}
          />
        </label>
        <div className="space-y-1.5">
          <span className="block font-medium text-zinc-900">多渠道路由调度策略</span>
          <AdminSelect
            ariaLabel="多渠道路由调度策略"
            value={strategy}
            options={STRATEGY_OPTIONS}
            onChange={(val) => onChangeStrategy(val === 'priority_first' ? 'priority_first' : 'cost_first')}
            className="w-full"
          />
        </div>
        <div className="space-y-1.5">
          <span className="block font-medium text-zinc-900">多渠道成本平均口径</span>
          <AdminSelect
            ariaLabel="多渠道成本平均口径"
            value={costAveragingMode}
            options={AVERAGING_OPTIONS}
            onChange={(val) => onChangeCostAveragingMode(val as CostAveragingMode)}
            className="w-full"
          />
        </div>
        <label className="space-y-1.5">
          <span className="font-medium text-zinc-900">渠道余额告警阈值 (CNY元)</span>
          <input
            type="number"
            value={lowBalanceYuan}
            onChange={(e) => onChangeLowBalanceYuan(e.target.value)}
            className={`${ADMIN_INPUT_CLASS} tabular-nums`}
          />
        </label>
      </div>

      <div className="flex justify-end">
        <button type="submit" disabled={savingGlobal} className={ADMIN_BTN_PRIMARY}>
          <Save className="w-3.5 h-3.5" />
          <span>{savingGlobal ? '保存中…' : '保存全局规则'}</span>
        </button>
      </div>
    </form>
  );
}
