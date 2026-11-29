import type { MarginHealth, ModelPricingMatrixItem } from '@shared/contracts/admin';
import { useState } from 'react';
import { AlertTriangle, Save } from 'lucide-react';
import { updateModelPricing, upsertChannelBinding } from '../api/adminClient';
import { formatAveragingModeLabel, formatWeightSourceLabel } from '../model/pricingCatalogOrder';
import { ADMIN_BTN_PRIMARY, ADMIN_BTN_SECONDARY, ADMIN_BTN_SM, AdminBadge, AdminSelect } from './adminUi';

const OFFICIAL_CURRENCY_OPTIONS = [
  { value: 'CNY', label: 'CNY (¥)' },
  { value: 'USD', label: 'USD ($)' },
  { value: 'QUOTA', label: 'QUOTA' },
] as const;

const CHANNEL_CURRENCY_OPTIONS = [
  { value: '', label: '沿用渠道' },
  { value: 'CNY', label: 'CNY' },
  { value: 'USD', label: 'USD' },
  { value: 'QUOTA', label: 'QUOTA' },
] as const;

interface Props {
  item: ModelPricingMatrixItem;
  averagingMode: string;
  minMarginPct: number;
  pointsPerYuan: number;
  onNotice: (next: { ok: boolean; text: string } | null) => void;
  onRefresh: () => Promise<void>;
  onJumpChannels?: () => void;
}

interface ChannelDraft {
  currency: string;
  costIn: string;
  costOut: string;
}

function verifiedTag(status: string) {
  switch (status) {
    case 'passed':
      return { text: '探活通过', tone: 'success' as const, dot: 'bg-emerald-500' };
    case 'bypassed':
      return { text: '跳过验证', tone: 'warning' as const, dot: 'bg-amber-500' };
    case 'failed':
      return { text: '探活失败', tone: 'danger' as const, dot: 'bg-red-500' };
    default:
      return { text: '未验证', tone: 'neutral' as const, dot: 'bg-zinc-300' };
  }
}

function toMicros(raw: string, currency: string): number {
  const n = Number(raw);
  if (!Number.isFinite(n) || n <= 0) return 0;
  return currency === 'QUOTA' ? Math.round(n) : Math.round(n * 1_000_000);
}

function buildBaselineChannelDraft(ch: MarginHealth, isToken: boolean): ChannelDraft {
  const divisor = (ch.unitCostCurrency || ch.channelBillingCurrency) === 'QUOTA' ? 1 : 1_000_000;
  return {
    currency: ch.unitCostCurrency || '',
    costIn: ch.unitCostOverrideMicros > 0 ? String(ch.unitCostOverrideMicros / divisor) : '',
    costOut: isToken && ch.unitCostOutOverrideMicros > 0 ? String(ch.unitCostOutOverrideMicros / divisor) : '',
  };
}

/** 单模型成本概览、官方基准底价配置与各绑定渠道单行成本覆写工作台。 */
export function PricingChannelBreakdown({
  item,
  averagingMode,
  minMarginPct,
  pointsPerYuan,
  onNotice,
  onRefresh,
  onJumpChannels,
}: Props) {
  const isToken = item.billing === 'token';
  const [officialCurrency, setOfficialCurrency] = useState(item.officialCostCurrency || 'CNY');
  const [officialCost, setOfficialCost] = useState(
    item.officialCostYuan > 0 ? String(item.officialCostYuan) : '',
  );
  const [officialCostOut, setOfficialCostOut] = useState(
    item.officialCostOutYuan > 0 ? String(item.officialCostOutYuan) : '',
  );
  const [savingOfficial, setSavingOfficial] = useState(false);

  const [channelDrafts, setChannelDrafts] = useState<Record<string, ChannelDraft>>({});
  const [savingChannelId, setSavingChannelId] = useState<string | null>(null);

  const getChannelDraft = (ch: MarginHealth): ChannelDraft =>
    channelDrafts[ch.channelId] ?? buildBaselineChannelDraft(ch, isToken);

  const isRowDirty = (ch: MarginHealth): boolean => {
    const cur = channelDrafts[ch.channelId];
    if (!cur) return false;
    const base = buildBaselineChannelDraft(ch, isToken);
    return cur.currency !== base.currency || cur.costIn !== base.costIn || cur.costOut !== base.costOut;
  };

  const patchChannelDraft = (ch: MarginHealth, patch: Partial<ChannelDraft>) => {
    const cur = getChannelDraft(ch);
    setChannelDrafts({ ...channelDrafts, [ch.channelId]: { ...cur, ...patch } });
  };

  const handleSaveOfficial = async () => {
    setSavingOfficial(true);
    onNotice(null);
    try {
      await updateModelPricing(item.modelId, {
        modality: item.modality,
        billing: item.billing,
        unit: item.unit,
        officialCostCurrency: officialCurrency,
        officialCostAmount: Number(officialCost) || 0,
        ...(isToken ? { officialCostOutAmount: Number(officialCostOut) || 0 } : {}),
      });
      onNotice({ ok: true, text: `已更新「${item.modelId}」官方参考基准成本并重算矩阵` });
      await onRefresh();
    } catch (err: unknown) {
      onNotice({ ok: false, text: err instanceof Error ? err.message : '保存官方参考成本失败' });
    } finally {
      setSavingOfficial(false);
    }
  };

  const handleSaveChannelCost = async (ch: MarginHealth) => {
    const d = getChannelDraft(ch);
    const effectiveCur = d.currency || ch.channelBillingCurrency || 'CNY';
    const inMicros = toMicros(d.costIn, effectiveCur);
    const outMicros = isToken ? toMicros(d.costOut, effectiveCur) : 0;

    setSavingChannelId(ch.channelId);
    onNotice(null);
    try {
      await upsertChannelBinding(ch.channelId, {
        canonicalModelId: item.modelId,
        upstreamModelId: ch.upstreamModelId || item.modelId,
        modality: item.modality,
        protocolOverride: ch.protocolOverride || '',
        endpointOverride: ch.endpointOverride || '',
        unitCostCurrency: inMicros > 0 || outMicros > 0 ? d.currency : '',
        unitCostOverrideMicros: inMicros,
        unitCostOutOverrideMicros: outMicros,
        verifiedStatus: ch.verifiedStatus,
        enabled: true,
      });
      onNotice({
        ok: true,
        text:
          inMicros > 0 || outMicros > 0
            ? `已保存渠道「${ch.channelName}」对「${item.modelId}」的专属成本覆写`
            : `已清空渠道「${ch.channelName}」覆写，恢复沿用官方参考底价`,
      });
      await onRefresh();
    } catch (err: unknown) {
      onNotice({ ok: false, text: err instanceof Error ? err.message : '保存渠道成本失败' });
    } finally {
      setSavingChannelId(null);
    }
  };

  const unitSuffix =
    item.unit === 'image'
      ? '元/张'
      : item.unit === 'second'
        ? '元/秒'
        : item.unit === 'request'
          ? '元/次'
          : '每百万Tokens';

  const marginColor =
    item.avgCostCnyYuan <= 0
      ? 'text-zinc-500'
      : item.avgMarginPercent < 0
        ? 'text-red-600'
        : item.avgMarginPercent < minMarginPct
          ? 'text-amber-600'
          : 'text-emerald-700';

  const suggestedText = isToken
    ? item.suggestedInPoints > 0 || item.suggestedOutPoints > 0
      ? `入 ${item.suggestedInPoints.toFixed(2)} / 出 ${item.suggestedOutPoints.toFixed(2)} 点`
      : '待配置成本'
    : item.suggestedPoints > 0
      ? `${Math.ceil(item.suggestedPoints)} 积分`
      : '待配置成本';

  return (
    <div className="bg-zinc-50/60 p-5 sm:p-6 space-y-5 text-xs">
      {/* 1. 核心成本与毛利指标卡（替代冗余文本横幅与重复概览卡片） */}
      <div className="grid grid-cols-2 lg:grid-cols-4 gap-3 tabular-nums">
        <div className="rounded-xl bg-white border border-zinc-200/90 px-4 py-3 space-y-1">
          <div className="text-[11px] text-zinc-500">最低渠道成本</div>
          <div className="text-base font-semibold text-zinc-950">
            {item.minCostCnyYuan > 0 ? `¥${item.minCostCnyYuan.toFixed(4)}` : '待配置'}
          </div>
          <div className="text-[11px] text-zinc-400">
            {item.boundChannelCount > 0 ? `共绑定 ${item.boundChannelCount} 个算力渠道` : '暂无已启用渠道'}
          </div>
        </div>

        <div className="rounded-xl bg-white border border-zinc-200/90 px-4 py-3 space-y-1">
          <div className="text-[11px] text-zinc-500">加权平均成本</div>
          <div className="text-base font-semibold text-zinc-950">
            {item.avgCostCnyYuan > 0 ? `¥${item.avgCostCnyYuan.toFixed(4)}` : '待配置'}
          </div>
          <div className="text-[11px] text-zinc-400 truncate">
            {formatAveragingModeLabel(averagingMode)} · {formatWeightSourceLabel(item.avgWeightSource)}
          </div>
        </div>

        <div className="rounded-xl bg-white border border-zinc-200/90 px-4 py-3 space-y-1">
          <div className="text-[11px] text-zinc-500">当前综合毛利</div>
          <div className={`text-base font-semibold ${marginColor}`}>
            {item.avgCostCnyYuan > 0 ? `${item.avgMarginPercent.toFixed(1)}%` : '—'}
          </div>
          <div className="text-[11px] text-zinc-400">平台毛利红线 {minMarginPct}%</div>
        </div>

        <div className="rounded-xl bg-white border border-zinc-200/90 px-4 py-3 space-y-1">
          <div className="text-[11px] text-zinc-500">目标毛利建议价</div>
          <div className="text-base font-semibold text-zinc-950 truncate">{suggestedText}</div>
          <div className="text-[11px] text-zinc-400">
            ¥1 = {pointsPerYuan} 积分{isToken ? ' · 3:1 输入输出比' : ''}
          </div>
        </div>
      </div>

      {item.lossChannelCount > 0 && (
        <div className="flex items-center gap-2 rounded-lg border border-amber-200 bg-amber-50/80 px-3.5 py-2 text-xs text-amber-800">
          <AlertTriangle className="w-4 h-4 shrink-0 text-amber-600" />
          <span>
            当前有 {item.lossChannelCount} 个高价备用渠道成本高于平台对外售价，调度器派单时将自动跳过以防亏损。
          </span>
        </div>
      )}

      {/* 2. 模型官方参考基准底价 */}
      <div className="rounded-xl bg-white border border-zinc-200/90 p-4 space-y-3">
        <div className="flex flex-wrap items-center justify-between gap-2 pb-3 border-b border-zinc-100">
          <div>
            <h3 className="text-xs font-semibold text-zinc-950">模型官方基准底价</h3>
            <p className="text-[11px] text-zinc-500 mt-0.5">
              未单独配置专属覆写的绑定渠道将默认沿用此参考成本
            </p>
          </div>
          {isToken && (
            <span className="text-[11px] text-zinc-400">
              折合成本按 3:1 输入输出比展示，防亏损分别校验输入与输出单价
            </span>
          )}
        </div>

        <div className="flex flex-wrap items-end justify-between gap-3">
          <div className="flex flex-wrap items-end gap-3">
            <div className="space-y-1">
              <span className="block text-[11px] text-zinc-500">基准币种</span>
              <AdminSelect
                ariaLabel="基准币种"
                size="md"
                value={officialCurrency}
                options={OFFICIAL_CURRENCY_OPTIONS}
                onChange={setOfficialCurrency}
                className="min-w-[110px]"
              />
            </div>

            <label className="space-y-1">
              <span className="block text-[11px] text-zinc-500">
                {isToken ? '输入参考成本 (/1M)' : `参考成本 (${unitSuffix})`}
              </span>
              <input
                type="number"
                step="any"
                value={officialCost}
                onChange={(e) => setOfficialCost(e.target.value)}
                placeholder="如 0.15"
                className="w-32 h-8 rounded-md border border-zinc-200 bg-white px-2.5 text-xs text-zinc-950 tabular-nums focus:outline-none focus:border-zinc-400"
              />
            </label>

            {isToken && (
              <label className="space-y-1">
                <span className="block text-[11px] text-zinc-500">输出参考成本 (/1M)</span>
                <input
                  type="number"
                  step="any"
                  value={officialCostOut}
                  onChange={(e) => setOfficialCostOut(e.target.value)}
                  placeholder="如 0.60"
                  className="w-32 h-8 rounded-md border border-zinc-200 bg-white px-2.5 text-xs text-zinc-950 tabular-nums focus:outline-none focus:border-zinc-400"
                />
              </label>
            )}
          </div>

          <button
            type="button"
            onClick={() => void handleSaveOfficial()}
            disabled={savingOfficial}
            className={`${ADMIN_BTN_PRIMARY} h-8 px-3.5 text-xs`}
          >
            <Save className="w-3.5 h-3.5" />
            <span>{savingOfficial ? '保存中…' : '更新基准成本'}</span>
          </button>
        </div>
      </div>

      {/* 3. 各绑定渠道成本明细与在线覆写（严格单行） */}
      <div className="space-y-2.5">
        <div className="flex flex-wrap items-center justify-between gap-2 px-0.5">
          <h3 className="text-xs font-semibold text-zinc-950">
            绑定算力渠道成本覆写 ({item.channelMargins.length})
          </h3>
          <span className="text-[11px] text-zinc-500">输入框留空并保存即恢复沿用官方基准底价</span>
        </div>

        {item.channelMargins.length === 0 ? (
          <div className="rounded-xl border border-dashed border-zinc-300 bg-white px-4 py-6 flex flex-col items-center justify-center gap-3 text-center text-zinc-500">
            <span>该模型尚未绑定任何已启用算力渠道，当前按上方官方基准底价测算。</span>
            {onJumpChannels && (
              <button type="button" onClick={onJumpChannels} className={ADMIN_BTN_SECONDARY}>
                前往算力渠道绑定
              </button>
            )}
          </div>
        ) : (
          <div className="overflow-x-auto rounded-xl border border-zinc-200/90 bg-white">
            <table className="w-full border-collapse text-left text-xs">
              <thead>
                <tr className="bg-zinc-50/90 text-[11px] font-medium text-zinc-500 border-b border-zinc-200 divide-x divide-zinc-200/70 whitespace-nowrap">
                  <th className="px-3.5 py-2.5 text-left">渠道名称</th>
                  <th className="px-3 py-2.5 text-left">探活状态</th>
                  <th className="px-3 py-2.5 text-left">计价 · 折扣</th>
                  <th className="px-3 py-2.5 text-left">专属成本覆写</th>
                  <th className="px-3 py-2.5 text-right">折合成本</th>
                  <th className="px-3 py-2.5 text-right">权重占比</th>
                  <th className="px-3 py-2.5 text-right">单渠道毛利</th>
                  <th className="px-3.5 py-2.5 text-right">操作</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-zinc-200/75">
                {item.channelMargins.map((ch) => {
                  const draft = getChannelDraft(ch);
                  const badge = verifiedTag(ch.verifiedStatus);
                  const dirty = isRowDirty(ch);
                  const showUpstreamAlias =
                    Boolean(ch.upstreamModelId) && ch.upstreamModelId !== item.modelId;
                  const fxTip =
                    ch.effectiveCurrency === 'CNY' && ch.effectiveOutCurrency === 'CNY'
                      ? '人民币直算'
                      : `换算汇率 FX ${ch.effectiveFxRate.toFixed(2)}`;
                  const costTip = isToken
                    ? `输入 ¥${ch.costInCnyYuan.toFixed(4)} / 输出 ¥${ch.costOutCnyYuan.toFixed(4)}`
                    : undefined;
                  const routeTip = `优先级 P${ch.priority} · 权重 W${ch.weight}${
                    ch.recentCalls > 0 ? ` · 近7天 ${ch.recentCalls} 次` : ''
                  }`;

                  return (
                    <tr
                      key={ch.channelId}
                      className="divide-x divide-zinc-200/60 hover:bg-zinc-50/75 transition-colors whitespace-nowrap"
                    >
                      <td className="px-3.5 py-3 align-middle">
                        <div className="flex items-center gap-2">
                          <span className={`h-2 w-2 rounded-full shrink-0 ${badge.dot}`} />
                          <span className="font-medium text-zinc-950">{ch.channelName}</span>
                          {showUpstreamAlias && (
                            <span
                              className="font-mono text-[11px] text-zinc-400 truncate max-w-[140px]"
                              title={`上游映射模型：${ch.upstreamModelId}`}
                            >
                              ↦ {ch.upstreamModelId}
                            </span>
                          )}
                          {ch.protocolOverride && (
                            <span className="rounded bg-zinc-100 px-1.5 py-0.5 text-[10px] text-zinc-500">
                              {ch.protocolOverride}
                            </span>
                          )}
                        </div>
                      </td>

                      <td className="px-3 py-3 align-middle">
                        <AdminBadge tone={badge.tone} className="text-[11px]">
                          {badge.text}
                        </AdminBadge>
                      </td>

                      <td className="px-3 py-3 align-middle text-zinc-700 tabular-nums" title={fxTip}>
                        {isToken && ch.effectiveCurrency !== ch.effectiveOutCurrency
                          ? `入 ${ch.effectiveCurrency} / 出 ${ch.effectiveOutCurrency}`
                          : ch.effectiveCurrency}{' '}
                        · ×{ch.costFactor}
                      </td>

                      <td className="px-3 py-2.5 align-middle">
                        <div className="flex flex-nowrap items-center gap-1.5">
                          <AdminSelect
                            ariaLabel={`${ch.channelName} 币种`}
                            size="sm"
                            value={draft.currency}
                            options={CHANNEL_CURRENCY_OPTIONS}
                            onChange={(val) => patchChannelDraft(ch, { currency: val })}
                            className="shrink-0 min-w-[84px]"
                          />
                          <input
                            type="number"
                            step="any"
                            value={draft.costIn}
                            onChange={(e) => patchChannelDraft(ch, { costIn: e.target.value })}
                            placeholder={isToken ? '入成本' : '单价'}
                            className="w-[78px] h-7 rounded-md border border-zinc-200 bg-white px-2 text-xs text-zinc-950 tabular-nums focus:outline-none focus:border-zinc-400"
                          />
                          {isToken && (
                            <input
                              type="number"
                              step="any"
                              value={draft.costOut}
                              onChange={(e) => patchChannelDraft(ch, { costOut: e.target.value })}
                              placeholder="出成本"
                              className="w-[78px] h-7 rounded-md border border-zinc-200 bg-white px-2 text-xs text-zinc-950 tabular-nums focus:outline-none focus:border-zinc-400"
                            />
                          )}
                        </div>
                      </td>

                      <td
                        className="px-3 py-3 align-middle text-right tabular-nums text-zinc-900"
                        title={costTip}
                      >
                        <div className="inline-flex items-center justify-end gap-1.5">
                          <span className="font-semibold">¥{ch.effectiveCostYuan.toFixed(4)}</span>
                          <span
                            className={`rounded px-1.5 py-0.5 text-[10px] ${
                              ch.isCustomOverride
                                ? 'bg-sky-50 text-sky-700'
                                : 'bg-zinc-100 text-zinc-500'
                            }`}
                          >
                            {ch.isCustomOverride ? '覆写' : '基准'}
                          </span>
                        </div>
                      </td>

                      <td
                        className="px-3 py-3 align-middle text-right tabular-nums"
                        title={routeTip}
                      >
                        <span className={ch.weightShare > 0 ? 'font-medium text-zinc-950' : 'text-zinc-400'}>
                          {ch.weightShare.toFixed(1)}%
                        </span>
                      </td>

                      <td className="px-3 py-3 align-middle text-right tabular-nums">
                        <span
                          className={`font-semibold ${
                            ch.isLoss
                              ? 'text-red-600'
                              : ch.isLowMargin
                                ? 'text-amber-600'
                                : 'text-emerald-700'
                          }`}
                        >
                          {ch.marginPercent.toFixed(1)}%
                          {ch.isLoss ? ' · 亏损跳过' : ch.isLowMargin ? ' · 低于红线' : ''}
                        </span>
                      </td>

                      <td className="px-3.5 py-3 align-middle text-right">
                        <button
                          type="button"
                          onClick={() => void handleSaveChannelCost(ch)}
                          disabled={savingChannelId === ch.channelId}
                          className={
                            dirty
                              ? `${ADMIN_BTN_PRIMARY} h-7 px-2.5 text-[11px]`
                              : ADMIN_BTN_SM
                          }
                        >
                          {savingChannelId === ch.channelId ? '保存…' : '保存'}
                        </button>
                      </td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </div>
        )}
      </div>
    </div>
  );
}
