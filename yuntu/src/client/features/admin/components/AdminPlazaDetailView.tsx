import { renderAdminModelFeatures } from "./AdminModelFeatures";
import { ArrowLeft, ArrowUpRight, AudioLines, Check, Copy, Film, Image as ImageIcon, MessageSquare, Power, Save, Wand2 } from 'lucide-react';
import { ModelIcon } from '@client/shared/ui/ModelIcons';
import { vendorCoverGradient } from '../model/plazaCatalog';
import { ADMIN_BTN_PRIMARY, ADMIN_BTN_SECONDARY, ADMIN_CARD_CLASS, AdminBadge, AdminNoticeBanner } from './adminUi';
import { useAdminPlazaDetail } from "./useAdminPlazaDetail";
import type { Props } from "./useAdminPlazaDetail";

const INPUT_ICON_MAP = {
  text: MessageSquare,
  image: ImageIcon,
  edit: Wand2,
  video: Film,
  audio: AudioLines,
} as const;

const OUTPUT_ICON_MAP = {
  text: MessageSquare,
  image: ImageIcon,
  video: Film,
  audio: AudioLines,
} as const;

function badgeToneClass(tone?: 'lime' | 'info' | 'warning' | 'neutral'): string {
  switch (tone) {
    case 'lime':
      return 'bg-[#D9F99D] text-zinc-950 border-lime-300';
    case 'warning':
      return 'bg-amber-50 text-amber-700 border-amber-200';
    case 'info':
      return 'bg-sky-50 text-sky-700 border-sky-200';
    default:
      return 'bg-zinc-100 text-zinc-700 border-zinc-200';
  }
}

function marginColorClass(marginPct: number, minMarginPct: number): string {
  if (marginPct < 0) return 'text-red-600';
  if (marginPct < minMarginPct) return 'text-amber-600';
  return 'text-emerald-700';
}

/** 模型广场单模型详情与在线调价视图（Hero 售价设置 + 三标签配置工作台）。 */
export function AdminPlazaDetailView(props: Props) {
  const {
    onBack, vendorName, item, handleCopy, copiedTarget, onJumpChannels, notice,
    setNotice, vendorId, profile, isArchived, draft, supportedInputs, supportedOutputs,
    rate, handleToggleVideoBilling, isToken, setDraft, unitTag, previewMarginPct, minMarginPct,
    hasSuggestedPrice, handleApplySuggested, handleSaveModelPricing, isPriceDirty, savingPrice, setDetailTab, detailTab,
    breakdownKey, setting, onRefresh, endpoint, setCodeLang, codeLang, curlExample,
    sampleJson,
  } = useAdminPlazaDetail(props);

  return (
    <div className="space-y-5 min-w-0">
      {/* 顶部面包屑与快捷操作 */}
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex items-center gap-3 min-w-0">
          <button type="button" onClick={onBack} className={ADMIN_BTN_SECONDARY}>
            <ArrowLeft className="w-3.5 h-3.5" />
            <span>返回模型广场</span>
          </button>
          <div className="hidden sm:flex items-center gap-1.5 text-xs text-zinc-500 truncate">
            <span>模型广场</span>
            <span className="text-zinc-300">/</span>
            <span>{vendorName}</span>
            <span className="text-zinc-300">/</span>
            <span className="font-medium text-zinc-900 truncate">{item.modelId}</span>
          </div>
        </div>

        <div className="flex flex-wrap items-center gap-2">
          <button
            type="button"
            onClick={() => void handleCopy('id', item.modelId)}
            className={ADMIN_BTN_SECONDARY}
          >
            {copiedTarget === 'id' ? (
              <Check className="w-3.5 h-3.5 text-emerald-600" />
            ) : (
              <Copy className="w-3.5 h-3.5" />
            )}
            <span>{copiedTarget === 'id' ? '已复制 ID' : '复制模型 ID'}</span>
          </button>
          <button type="button" onClick={onJumpChannels} className={ADMIN_BTN_PRIMARY}>
            <span>管理渠道绑定</span>
            <ArrowUpRight className="w-3.5 h-3.5" />
          </button>
        </div>
      </div>

      <AdminNoticeBanner notice={notice} onClose={() => setNotice(null)} />

      {/* Hero 头部卡片 + 平台对外售价直编区 */}
      <div className={`${ADMIN_CARD_CLASS} p-5 sm:p-6`}>
        <div className="flex flex-col xl:flex-row xl:items-start xl:justify-between gap-5">
          <div className="flex items-start gap-4 min-w-0">
            <div
              className="h-16 w-16 rounded-2xl border border-zinc-200/90 flex items-center justify-center shrink-0"
              style={{ background: vendorCoverGradient(vendorId) }}
            >
              <ModelIcon modelId={item.modelId} forceLight className="w-9 h-9" />
            </div>

            <div className="min-w-0 space-y-1.5">
              <div className="flex flex-wrap items-center gap-2">
                {profile.badgeText && (
                  <span
                    className={`inline-flex items-center rounded-md border px-2 py-0.5 text-[11px] font-semibold ${badgeToneClass(
                      profile.badgeTone,
                    )}`}
                  >
                    {profile.badgeText}
                  </span>
                )}
                {isArchived && <AdminBadge tone="warning">已归档兼容模型</AdminBadge>}
                <AdminBadge tone={draft.enabled ? 'success' : 'neutral'}>
                  {draft.enabled ? '平台已启用' : '已下架'}
                </AdminBadge>
                <AdminBadge tone={item.boundChannelCount > 0 ? 'info' : 'neutral'}>
                  {item.boundChannelCount > 0 ? `${item.boundChannelCount} 个渠道在线` : '待绑定渠道'}
                </AdminBadge>
              </div>

              <h1 className="text-2xl font-semibold tracking-tight text-zinc-950 break-all">{item.modelId}</h1>

              <div className="flex flex-wrap items-center gap-2 text-xs text-zinc-500">
                <span className="font-medium text-zinc-800">{item.name}</span>
                <span className="text-zinc-300">·</span>
                <span>{vendorName}</span>
                <span className="text-zinc-300">·</span>
                <span>{profile.billingSummary}</span>
              </div>

              <p className="text-[13px] text-zinc-600 leading-relaxed pt-0.5 max-w-3xl">{profile.description}</p>

              {/* 仅展示当前模型真实支持的输入/输出能力与关键规格，去掉灰显冗余方块 */}
              <div className="flex flex-wrap items-center gap-1.5 pt-1 text-[11px]">
                {supportedInputs.map((cap) => {
                  const Icon = INPUT_ICON_MAP[cap.id];
                  return (
                    <span
                      key={`in-${cap.id}`}
                      className="inline-flex items-center gap-1 rounded-md border border-zinc-200/80 bg-zinc-50 px-2 py-0.5 text-zinc-700"
                    >
                      <Icon className="w-3 h-3 text-zinc-500" />
                      <span>{cap.label}</span>
                    </span>
                  );
                })}
                {supportedOutputs.map((cap) => {
                  const Icon = OUTPUT_ICON_MAP[cap.id];
                  return (
                    <span
                      key={`out-${cap.id}`}
                      className="inline-flex items-center gap-1 rounded-md border border-zinc-200/80 bg-white px-2 py-0.5 text-zinc-700"
                    >
                      <Icon className="w-3 h-3 text-zinc-500" />
                      <span>输出：{cap.label}</span>
                    </span>
                  );
                })}
                {profile.specPairs.slice(0, 3).map((sp) => (
                  <span
                    key={sp.label}
                    className="inline-flex items-center gap-1 rounded-md border border-zinc-200/70 bg-zinc-50/70 px-2 py-0.5 text-zinc-600 tabular-nums"
                  >
                    <span className="text-zinc-400">{sp.label}</span>
                    <span className="font-medium text-zinc-800">{sp.value}</span>
                  </span>
                ))}
              </div>
            </div>
          </div>

          {/* 右侧平台对外售价直接编辑面板 */}
          <div className="shrink-0 rounded-xl border border-zinc-200/90 bg-zinc-50/75 p-4 space-y-3 xl:w-[396px] tabular-nums">
            <div className="flex items-center justify-between gap-2">
              <div>
                <div className="text-xs font-semibold text-zinc-950">平台对外售价</div>
                <div className="text-[11px] text-zinc-500">¥1.00 = {rate} 积分</div>
              </div>
              <div className="flex items-center gap-1.5">
                {item.modality === 'video' && (
                  <div className="inline-flex rounded-md border border-zinc-200 bg-white p-0.5 text-[11px]">
                    <button
                      type="button"
                      onClick={() => handleToggleVideoBilling('unit')}
                      className={`px-2 py-0.5 rounded-[4px] transition-colors ${
                        !isToken ? 'bg-zinc-900 text-white font-medium' : 'text-zinc-600 hover:text-zinc-950'
                      }`}
                    >
                      按秒
                    </button>
                    <button
                      type="button"
                      onClick={() => handleToggleVideoBilling('token')}
                      className={`px-2 py-0.5 rounded-[4px] transition-colors ${
                        isToken ? 'bg-zinc-900 text-white font-medium' : 'text-zinc-600 hover:text-zinc-950'
                      }`}
                    >
                      Tokens
                    </button>
                  </div>
                )}
                <button
                  type="button"
                  onClick={() => setDraft((prev) => ({ ...prev, enabled: !prev.enabled }))}
                  className={`inline-flex items-center gap-1 rounded-md border px-2 py-1 text-[11px] font-medium transition-colors ${
                    draft.enabled
                      ? 'border-emerald-200 bg-emerald-50 text-emerald-700 hover:bg-emerald-100/70'
                      : 'border-zinc-200 bg-white text-zinc-600 hover:bg-zinc-100'
                  }`}
                >
                  <Power className="w-3 h-3" />
                  <span>{draft.enabled ? '启用中' : '已停用'}</span>
                </button>
              </div>
            </div>

            {isToken ? (
              <div className="grid grid-cols-2 gap-2.5 text-xs">
                <label className="space-y-1">
                  <span className="block text-[11px] text-zinc-600">输入售价 (积分/1M)</span>
                  <input
                    type="number"
                    step="0.01"
                    min="0"
                    value={draft.priceInPoints}
                    onChange={(e) => setDraft((prev) => ({ ...prev, priceInPoints: e.target.value }))}
                    placeholder="输入积分"
                    className="w-full h-8 rounded-md border border-zinc-200 bg-white px-2.5 text-xs font-medium text-zinc-950 tabular-nums focus:outline-none focus:border-zinc-400"
                  />
                  <span className="block text-[11px] text-zinc-400">
                    折合 ¥{((Number(draft.priceInPoints) || 0) / rate).toFixed(4)}
                  </span>
                </label>
                <label className="space-y-1">
                  <span className="block text-[11px] text-zinc-600">输出售价 (积分/1M)</span>
                  <input
                    type="number"
                    step="0.01"
                    min="0"
                    value={draft.priceOutPoints}
                    onChange={(e) => setDraft((prev) => ({ ...prev, priceOutPoints: e.target.value }))}
                    placeholder="输出积分"
                    className="w-full h-8 rounded-md border border-zinc-200 bg-white px-2.5 text-xs font-medium text-zinc-950 tabular-nums focus:outline-none focus:border-zinc-400"
                  />
                  <span className="block text-[11px] text-zinc-400">
                    折合 ¥{((Number(draft.priceOutPoints) || 0) / rate).toFixed(4)}
                  </span>
                </label>
              </div>
            ) : (
              <div className="space-y-1 text-xs">
                <div className="flex items-center justify-between gap-2">
                  <label htmlFor="plaza-model-unit-price" className="text-[11px] text-zinc-600">
                    单价售价（整数积分 / {unitTag}）
                  </label>
                  <span className="text-[11px] text-zinc-400">
                    折合 ¥{((Number(draft.pricePoints) || 0) / rate).toFixed(4)} / {unitTag}
                  </span>
                </div>
                <div className="flex items-center gap-2">
                  <input
                    id="plaza-model-unit-price"
                    type="number"
                    step="1"
                    min="0"
                    value={draft.pricePoints}
                    onChange={(e) => setDraft((prev) => ({ ...prev, pricePoints: e.target.value }))}
                    placeholder="输入整数积分"
                    className="w-full h-8 rounded-md border border-zinc-200 bg-white px-2.5 text-xs font-semibold text-zinc-950 tabular-nums focus:outline-none focus:border-zinc-400"
                  />
                  <span className="text-xs text-zinc-500 shrink-0">积分 / {unitTag}</span>
                </div>
              </div>
            )}

            <div className="pt-2 border-t border-zinc-200/80 flex flex-wrap items-center justify-between gap-2 text-xs">
              <div className="flex flex-wrap items-center gap-2">
                {item.avgCostCnyYuan > 0 ? (
                  <span>
                    实时毛利{' '}
                    <strong className={marginColorClass(previewMarginPct, minMarginPct)}>
                      {previewMarginPct.toFixed(1)}%
                    </strong>
                  </span>
                ) : (
                  <span className="text-zinc-400">暂无成本基准</span>
                )}
                {hasSuggestedPrice && (
                  <button
                    type="button"
                    onClick={handleApplySuggested}
                    className="text-[11px] text-zinc-600 hover:text-zinc-950 underline underline-offset-2"
                  >
                    {isToken
                      ? `填入建议(${item.suggestedInPoints.toFixed(1)}/${item.suggestedOutPoints.toFixed(1)})`
                      : `填入建议 ${Math.ceil(item.suggestedPoints)} 点`}
                  </button>
                )}
              </div>

              <button
                type="button"
                onClick={() => void handleSaveModelPricing()}
                disabled={!isPriceDirty || savingPrice}
                className={`${ADMIN_BTN_PRIMARY} h-8 px-3 text-xs`}
              >
                <Save className="w-3.5 h-3.5" />
                <span>{savingPrice ? '保存中…' : '保存售价'}</span>
              </button>
            </div>
          </div>
        </div>
      </div>

      {/* 统一三标签工作台：渠道成本与分价 | 目录分类与归档 | 能力规格与接口 */}
      {renderAdminModelFeatures({
        setDetailTab, detailTab, item, breakdownKey, setting, minMarginPct, rate,
        setNotice, onRefresh, onJumpChannels, isArchived, onBack, profile, endpoint,
        handleCopy, copiedTarget, setCodeLang, codeLang, curlExample, sampleJson, INPUT_ICON_MAP,
        OUTPUT_ICON_MAP,
      })}
    </div>
  );
}
