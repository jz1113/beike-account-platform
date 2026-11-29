import {
  Building2,
  Check,
  Film,
  Image as ImageIcon,
  Layers,
  LayoutGrid,
  MessageSquare,
  Music,
  RotateCcw,
} from 'lucide-react';
import { ModelIcon } from '@client/shared/ui/ModelIcons';
import type { PricingModalityId } from '../model/pricingCatalogOrder';

export interface PlazaModalityMeta {
  id: 'all' | PricingModalityId;
  label: string;
  title: string;
  icon: typeof LayoutGrid;
}

export const PLAZA_MODALITIES: readonly PlazaModalityMeta[] = [
  { id: 'all', label: '全部', title: '全部模型', icon: LayoutGrid },
  { id: 'multimodal', label: '对话', title: '对话模型', icon: MessageSquare },
  { id: 'image', label: '绘图', title: '绘图模型', icon: ImageIcon },
  { id: 'video', label: '视频', title: '视频模型', icon: Film },
  { id: 'voice', label: '音频', title: '音频模型', icon: Music },
];

export interface PlazaVendorCount {
  vendorId: string;
  vendorName: string;
  count: number;
}

interface Props {
  modality: 'all' | PricingModalityId;
  vendor: string;
  onlyBound: boolean;
  includeArchived: boolean;
  archivedCount: number;
  boundTotalCount: number;
  modalityCounts: Record<'all' | PricingModalityId, number>;
  vendorCounts: readonly PlazaVendorCount[];
  onSelectModality: (modality: 'all' | PricingModalityId) => void;
  onSelectVendor: (vendorId: string) => void;
  onToggleOnlyBound: () => void;
  onToggleIncludeArchived: () => void;
}

interface VendorFilterRowProps {
  active: boolean;
  label: string;
  count: number;
  vendorId?: string;
  fullWidth?: boolean;
  onClick: () => void;
}

function VendorFilterRow({ active, label, count, vendorId, fullWidth = false, onClick }: VendorFilterRowProps) {
  return (
    <button
      type="button"
      aria-pressed={active}
      onClick={onClick}
      className={`group flex min-h-[40px] w-full items-center gap-1.5 rounded-xl border px-2 py-1.5 text-left transition-all ${
        fullWidth ? 'col-span-2 px-3' : ''
      } ${
        active
          ? 'border-zinc-900/20 bg-zinc-900/[0.06] text-zinc-950 font-semibold shadow-[0_1px_2px_rgba(15,23,42,0.04)]'
          : 'border-zinc-200/50 bg-zinc-50/80 text-zinc-700 font-medium hover:border-zinc-300/80 hover:bg-zinc-100/80 hover:text-zinc-950'
      }`}
    >
      <span
        className={`flex h-[15px] w-[15px] shrink-0 items-center justify-center rounded-full border transition-colors ${
          active ? 'border-zinc-900 bg-white' : 'border-zinc-300 bg-white group-hover:border-zinc-400'
        }`}
      >
        {active && <span className="h-[7px] w-[7px] rounded-full bg-zinc-900" />}
      </span>

      {vendorId ? (
        <ModelIcon modelId={vendorId} forceLight className="h-5 w-5 shrink-0" />
      ) : null}

      <span className="min-w-0 flex-1 truncate text-[13px] leading-snug">{label}</span>

      <span
        className={`shrink-0 text-[11.5px] tabular-nums ${
          active ? 'text-zinc-700 font-semibold' : 'text-zinc-400'
        }`}
      >
        {count}
      </span>
    </button>
  );
}

interface ScopeCheckboxRowProps {
  checked: boolean;
  label: string;
  meta: string | number;
  onToggle: () => void;
}

function ScopeCheckboxRow({ checked, label, meta, onToggle }: ScopeCheckboxRowProps) {
  return (
    <button
      type="button"
      role="checkbox"
      aria-checked={checked}
      onClick={onToggle}
      className={`group flex min-h-[40px] w-full items-center gap-2 rounded-xl border px-2.5 py-2 text-left text-[13px] transition-colors ${
        checked
          ? 'border-zinc-900/20 bg-zinc-900/[0.06] text-zinc-950 font-medium'
          : 'border-zinc-200/50 bg-zinc-50/80 text-zinc-700 hover:border-zinc-300/80 hover:bg-zinc-100/80 hover:text-zinc-950'
      }`}
    >
      <span
        className={`flex h-4 w-4 shrink-0 items-center justify-center rounded-[5px] border transition-colors ${
          checked
            ? 'border-zinc-900 bg-zinc-900 text-white'
            : 'border-zinc-300 bg-white group-hover:border-zinc-400'
        }`}
      >
        {checked && <Check className="h-2.5 w-2.5" strokeWidth={3} />}
      </span>
      <span className="min-w-0 flex-1 truncate">{label}</span>
      <span className="shrink-0 text-[11.5px] tabular-nums text-zinc-400">{meta}</span>
    </button>
  );
}

/** 模型广场左侧筛选栏：按模型类型、独立触控卡片式厂商网格与目录范围进行过滤。 */
export function AdminPlazaSidebar({
  modality,
  vendor,
  onlyBound,
  includeArchived,
  archivedCount,
  boundTotalCount,
  modalityCounts,
  vendorCounts,
  onSelectModality,
  onSelectVendor,
  onToggleOnlyBound,
  onToggleIncludeArchived,
}: Props) {
  return (
    <aside
      aria-label="模型筛选"
      className="rounded-2xl border border-zinc-200/85 bg-white p-4 shadow-[0_1px_3px_rgba(15,23,42,0.03)] space-y-4 lg:sticky lg:top-5 lg:max-h-[calc(100dvh-2.5rem)] lg:overflow-y-auto overscroll-contain [scrollbar-width:thin] [scrollbar-color:rgba(161,161,170,0.45)_transparent]"
    >
      {/* 模型类型筛选胶囊 */}
      <section className="space-y-2.5">
        <div className="flex items-center gap-2 text-[13.5px] font-medium text-zinc-500">
          <LayoutGrid className="w-4 h-4 text-zinc-400" strokeWidth={2} />
          <span>模型类型</span>
        </div>

        <div className="flex flex-wrap gap-1.5">
          {PLAZA_MODALITIES.map((tab) => {
            const Icon = tab.icon;
            const active = modality === tab.id;
            return (
              <button
                key={tab.id}
                type="button"
                aria-pressed={active}
                onClick={() => onSelectModality(tab.id)}
                className={`inline-flex min-h-[34px] items-center gap-1.5 rounded-full border px-3 py-1 text-[13px] font-medium transition-colors ${
                  active
                    ? 'border-zinc-900 bg-zinc-900 text-white shadow-2xs'
                    : 'border-zinc-200/75 bg-zinc-50/80 text-zinc-700 hover:border-zinc-300 hover:bg-zinc-100 hover:text-zinc-950'
                }`}
              >
                <Icon className="w-3.5 h-3.5 shrink-0" strokeWidth={2} />
                <span>{tab.label}</span>
                <span className={`tabular-nums text-[11.5px] ${active ? 'text-zinc-300' : 'text-zinc-400'}`}>
                  {modalityCounts[tab.id]}
                </span>
              </button>
            );
          })}
        </div>
      </section>

      {/* 厂商列表：独立卡片式选项、放大图标与合理行距，保障全称完整显示 */}
      <section className="border-t border-zinc-200/75 pt-3.5 space-y-2.5">
        <div className="flex items-center justify-between gap-2">
          <div className="flex items-center gap-2 text-[13.5px] font-medium text-zinc-500">
            <Building2 className="w-4 h-4 text-zinc-400" strokeWidth={2} />
            <span>厂商</span>
          </div>
          {vendor !== 'all' && (
            <button
              type="button"
              onClick={() => onSelectVendor('all')}
              className="inline-flex items-center gap-1 text-xs font-medium text-zinc-500 hover:text-zinc-950 transition-colors"
            >
              <RotateCcw className="w-3 h-3" />
              <span>重置</span>
            </button>
          )}
        </div>

        <div className="grid grid-cols-2 gap-1.5">
          <VendorFilterRow
            active={vendor === 'all'}
            label="全部厂商"
            count={modalityCounts[modality]}
            fullWidth
            onClick={() => onSelectVendor('all')}
          />

          {vendorCounts.map((item) => {
            const active = vendor === item.vendorId;
            return (
              <VendorFilterRow
                key={item.vendorId}
                active={active}
                vendorId={item.vendorId}
                label={item.vendorName}
                count={item.count}
                onClick={() => onSelectVendor(active ? 'all' : item.vendorId)}
              />
            );
          })}
        </div>
      </section>

      {/* 底部目录范围切换：统一高度与卡片质感 */}
      <section className="border-t border-zinc-200/75 pt-3.5 space-y-2">
        <div className="flex items-center gap-2 text-[13.5px] font-medium text-zinc-500">
          <Layers className="w-4 h-4 text-zinc-400" strokeWidth={2} />
          <span>目录范围</span>
        </div>

        <div className="space-y-1.5">
          <ScopeCheckboxRow
            checked={onlyBound}
            label="仅看已绑渠道模型"
            meta={boundTotalCount}
            onToggle={onToggleOnlyBound}
          />
          {archivedCount > 0 && (
            <ScopeCheckboxRow
              checked={includeArchived}
              label="包含已归档模型"
              meta={archivedCount}
              onToggle={onToggleIncludeArchived}
            />
          )}
        </div>
      </section>
    </aside>
  );
}
