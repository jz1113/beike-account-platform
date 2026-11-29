import { ChevronRight } from 'lucide-react';
import { ModelIcon } from '@client/shared/ui/ModelIcons';
import {
  getPlazaModelProfile,
  type PlazaCatalogEntry,
  unitSuffixLabel,
  vendorCoverGradient,
} from '../model/plazaCatalog';

interface Props {
  entry: PlazaCatalogEntry;
  priceUnit: 'points' | 'cny';
  pointsPerYuan: number;
  onSelect: (modelId: string) => void;
}

function formatCompactPoints(value: number): string {
  const rounded = Math.round(value * 100) / 100;
  return Number.isInteger(rounded) ? String(rounded) : String(rounded);
}

function formatCnyValue(value: number): string {
  return value >= 1 ? value.toFixed(2) : value.toFixed(3);
}

function formatMarginStatusText(entry: PlazaCatalogEntry): string {
  const { item } = entry;
  if (item.avgCostCnyYuan <= 0) {
    return item.minCostCnyYuan > 0 ? `成本 ¥${item.minCostCnyYuan.toFixed(3)}` : '待核算成本';
  }
  const base = `¥${item.avgCostCnyYuan.toFixed(3)} · ${item.avgMarginPercent.toFixed(0)}%`;
  if (item.status === 'loss') return `亏损 · ${base}`;
  if (item.status === 'partial_risk' || item.status === 'low_margin') return `低毛利 · ${base}`;
  return base;
}

/** 模型广场卡片：纯净渐变封面 + 模型名 → 厂商名 → 简介 → 底部价格四段层级排布。 */
export function AdminPlazaModelCard({ entry, priceUnit, pointsPerYuan, onSelect }: Props) {
  const { item, vendorId, vendorName, isArchived } = entry;
  const isToken = item.billing === 'token';
  const unitTag = unitSuffixLabel(item.unit);
  const profile = getPlazaModelProfile(item);

  return (
    <button
      type="button"
      onClick={() => onSelect(item.modelId)}
      className={`group flex h-full w-full flex-col overflow-hidden rounded-2xl border border-zinc-200/80 bg-white text-left shadow-[0_1px_2px_rgba(15,23,42,0.03)] transition-all duration-200 hover:-translate-y-0.5 hover:border-zinc-300 hover:shadow-[0_10px_28px_-10px_rgba(15,23,42,0.10)] active:scale-[0.995] ${
        isArchived ? 'opacity-80' : ''
      }`}
    >
      {/* 1. 顶部视觉封面：保持 144px 比例与纯净居中图标 */}
      <div
        className="flex h-36 w-full shrink-0 items-center justify-center overflow-hidden"
        style={{ background: vendorCoverGradient(vendorId) }}
      >
        <ModelIcon
          modelId={item.modelId}
          forceLight
          className="h-14 w-14 transition-transform duration-300 group-hover:scale-[1.04]"
        />
      </div>

      {/* 2–5. 正文区域：p-5（20px 内边距），匹配约 191px 卡片主体比例 */}
      <div className="flex min-h-[191px] w-full flex-1 flex-col p-5">
        <div className="flex items-start justify-between gap-2">
          <div className="min-w-0">
            <div className="break-words text-[16px] font-semibold leading-6 tracking-tight text-zinc-950">
              {item.modelId}
            </div>
            <div className="mt-1 truncate text-[13.5px] leading-5 text-zinc-500">
              {vendorName}
              {isArchived ? ' · 已归档' : ''}
            </div>
          </div>
          <ChevronRight className="mt-1 h-4 w-4 shrink-0 text-zinc-400 transition-all group-hover:translate-x-0.5 group-hover:text-zinc-950" />
        </div>

        <p className="my-3 min-h-[45px] line-clamp-2 text-[13.5px] leading-[1.65] text-zinc-500">
          {profile.description}
        </p>

        <div className="mt-auto flex w-full flex-wrap items-baseline justify-between gap-x-2 gap-y-1 border-t border-zinc-100 pt-3 tabular-nums">
          {isToken ? (
            <span className="text-[12.5px] leading-snug text-zinc-600">
              {priceUnit === 'points' ? (
                <>
                  入 <strong className="text-[13.5px] font-semibold text-zinc-950">{formatCompactPoints(item.priceInPoints)}</strong> · 出{' '}
                  <strong className="text-[13.5px] font-semibold text-zinc-950">{formatCompactPoints(item.priceOutPoints)}</strong>{' '}
                  <span className="text-zinc-400">积分/1M</span>
                </>
              ) : (
                <>
                  入 <strong className="text-[13.5px] font-semibold text-zinc-950">¥{formatCnyValue(item.priceInPoints / pointsPerYuan)}</strong> · 出{' '}
                  <strong className="text-[13.5px] font-semibold text-zinc-950">¥{formatCnyValue(item.priceOutPoints / pointsPerYuan)}</strong>{' '}
                  <span className="text-zinc-400">/1M</span>
                </>
              )}
            </span>
          ) : (
            <span className="text-[12.5px] leading-snug text-zinc-500">
              {priceUnit === 'points' ? (
                <>
                  <strong className="text-[14px] font-semibold text-zinc-950">{formatCompactPoints(item.pricePoints)}</strong> 积分 / {unitTag}
                </>
              ) : (
                <>
                  <strong className="text-[14px] font-semibold text-zinc-950">¥{formatCnyValue(item.pricePoints / pointsPerYuan)}</strong> / {unitTag}
                </>
              )}
            </span>
          )}

          <span
            className={`shrink-0 whitespace-nowrap text-[12px] ${
              item.status === 'loss'
                ? 'font-medium text-red-600'
                : item.status === 'partial_risk' || item.status === 'low_margin'
                  ? 'font-medium text-amber-600'
                  : item.avgCostCnyYuan > 0
                    ? 'text-emerald-700'
                    : 'text-zinc-400'
            }`}
          >
            {formatMarginStatusText(entry)}
          </span>
        </div>
      </div>
    </button>
  );
}
