import {
  ChevronRight,
  Download,
  Plus,
  RefreshCw,
  RotateCcw,
  Search,
  SlidersHorizontal,
  TrendingUp,
  X,
} from 'lucide-react';
import { ModelIcon } from '@client/shared/ui/ModelIcons';
import { formatAveragingModeLabel } from '../model/pricingCatalogOrder';
import { AdminPlazaAddModal } from './AdminPlazaAddModal';
import { AdminPlazaDetailView } from './AdminPlazaDetailView';
import { AdminPlazaImportModal } from './AdminPlazaImportModal';
import { AdminPlazaModelCard } from './AdminPlazaModelCard';
import { AdminPlazaSidebar, PLAZA_MODALITIES } from './AdminPlazaSidebar';
import { PricingGlobalRulesForm } from './PricingGlobalRulesForm';
import { ADMIN_BTN_PRIMARY, ADMIN_BTN_SECONDARY, ADMIN_CARD_CLASS, AdminNoticeBanner } from './adminUi';
import { useAdminPlaza } from "./useAdminPlaza";
import type { Props } from "./useAdminPlaza";

/** 浏览全部厂商且无搜索词时，单厂商默认预览卡片上限（对齐 SoonStudio 模型目录折叠阈值）。 */
const VENDOR_PREVIEW_LIMIT = 9;

/** 模型广场与定价中枢（左侧自然舒展筛选栏 + 右侧厂商卡片流 + 渠道导入/新增 + 详情直调价）。 */
export function AdminPlazaPanel(props: Props) {
  const {
    selected, setting, setSelectedModelId, onJumpChannels, onRefresh, modality, vendor,
    vendorCounts, search, notice, setNotice, showGlobalRules, pointsPerYuan, usdRate,
    minMarginPct, pointsPerYuanInput, usdRateInput, minMarginPctInput, strategyInput, averagingModeInput, lowBalanceYuanInput,
    savingGlobal, setPointsPerYuanInput, setUsdRateInput, setMinMarginPctInput, setStrategyInput, setAveragingModeInput, setLowBalanceYuanInput,
    handleSaveGlobalRules, onlyBound, includeArchived, archivedCount, boundTotalCount, modalityCounts, setModality,
    setVendor, setOnlyBound, setIncludeArchived, filtered, filteredBoundCount, setSearch, setPriceUnit,
    priceUnit, setShowImportModal, loading, setShowAddModal, setShowGlobalRules, handleAutoRaise, autoRaising,
    vendorGroups, showImportModal, channels, showAddModal,
  } = useAdminPlaza(props);

  if (selected) {
    return (
      <AdminPlazaDetailView
        entry={selected}
        setting={setting}
        onBack={() => setSelectedModelId(null)}
        onJumpChannels={onJumpChannels}
        onRefresh={onRefresh}
      />
    );
  }

  const activeModMeta = PLAZA_MODALITIES.find((m) => m.id === modality) ?? PLAZA_MODALITIES[0];
  const activeVendorName =
    vendor === 'all' ? '' : vendorCounts.find((v) => v.vendorId === vendor)?.vendorName || vendor;
  const shouldCollapseVendorPreview = vendor === 'all' && search.trim() === '';

  return (
    <div className="space-y-4">
      <AdminNoticeBanner notice={notice} onClose={() => setNotice(null)} />

      {/* 展开的全局积分倍率、汇率与多渠道加权规则抽屉 */}
      {showGlobalRules && setting && (
        <div className="space-y-3">
          <div className={`${ADMIN_CARD_CLASS} p-4`}>
            <div className="grid grid-cols-2 sm:grid-cols-3 lg:grid-cols-5 gap-4 text-xs tabular-nums">
              <div className="space-y-0.5">
                <div className="text-zinc-500">积分折算倍率</div>
                <div className="text-sm font-semibold text-zinc-950">¥1.00 = {pointsPerYuan} 积分</div>
              </div>
              <div className="space-y-0.5">
                <div className="text-zinc-500">USD 汇率</div>
                <div className="text-sm font-semibold text-zinc-950">1 USD = ¥{usdRate}</div>
              </div>
              <div className="space-y-0.5">
                <div className="text-zinc-500">最低保护毛利</div>
                <div className="text-sm font-semibold text-emerald-700">{minMarginPct.toFixed(1)}%</div>
              </div>
              <div className="space-y-0.5">
                <div className="text-zinc-500">渠道聚合口径</div>
                <div className="text-sm font-medium text-zinc-950 truncate">
                  {formatAveragingModeLabel(setting.costAveragingMode)}
                </div>
              </div>
              <div className="space-y-0.5">
                <div className="text-zinc-500">低余额告警</div>
                <div className="text-sm font-semibold text-zinc-950">
                  ¥{((setting.lowBalanceCents || 5000) / 100).toFixed(0)}
                </div>
              </div>
            </div>
          </div>

          <PricingGlobalRulesForm
            pointsPerYuan={pointsPerYuanInput}
            usdToCnyRate={usdRateInput}
            minMarginPct={minMarginPctInput}
            strategy={strategyInput}
            costAveragingMode={averagingModeInput}
            lowBalanceYuan={lowBalanceYuanInput}
            savingGlobal={savingGlobal}
            onChangePointsPerYuan={setPointsPerYuanInput}
            onChangeUsdToCnyRate={setUsdRateInput}
            onChangeMinMarginPct={setMinMarginPctInput}
            onChangeStrategy={setStrategyInput}
            onChangeCostAveragingMode={setAveragingModeInput}
            onChangeLowBalanceYuan={setLowBalanceYuanInput}
            onSubmit={handleSaveGlobalRules}
          />
        </div>
      )}

      <div className="grid grid-cols-1 lg:grid-cols-[344px_minmax(0,1fr)] xl:grid-cols-[372px_minmax(0,1fr)] gap-6 items-start">
        <AdminPlazaSidebar
          modality={modality}
          vendor={vendor}
          onlyBound={onlyBound}
          includeArchived={includeArchived}
          archivedCount={archivedCount}
          boundTotalCount={boundTotalCount}
          modalityCounts={modalityCounts}
          vendorCounts={vendorCounts}
          onSelectModality={setModality}
          onSelectVendor={setVendor}
          onToggleOnlyBound={() => setOnlyBound((v) => !v)}
          onToggleIncludeArchived={() => setIncludeArchived((v) => !v)}
        />

        {/* 右侧模型目录与在线调价主区域 */}
        <div className="min-w-0 space-y-6">
          {/* 顶栏第一行：目录大标题 + 右侧胶囊搜索框与计价切换；第二行：紧凑管理动作条 */}
          <div className="space-y-3 pb-1">
            <div className="flex flex-col gap-3.5 sm:flex-row sm:items-start sm:justify-between">
              <div className="min-w-0">
                <div className="text-[13px] font-medium text-zinc-500">模型目录与渠道调价</div>
                <div className="mt-1 flex flex-wrap items-baseline gap-2.5">
                  <h1 className="text-[28px] leading-tight font-semibold tracking-[-0.025em] text-zinc-950">
                    {activeModMeta.title}
                  </h1>
                  {activeVendorName && (
                    <span className="text-lg font-medium text-zinc-500">· {activeVendorName}</span>
                  )}
                </div>
                <p className="mt-1.5 text-[13px] text-zinc-500 tabular-nums">
                  找到 {filtered.length} 个模型 · {filteredBoundCount} 个已接渠道 · 点击卡片调整售价与渠道成本
                </p>
              </div>

              <div className="flex flex-wrap sm:flex-nowrap items-center gap-2 shrink-0 sm:pt-1">
                <div className="relative w-full sm:w-64 xl:w-72">
                  <Search className="w-4 h-4 text-zinc-400 absolute left-3.5 top-1/2 -translate-y-1/2 pointer-events-none" />
                  <input
                    value={search}
                    onChange={(e) => setSearch(e.target.value)}
                    placeholder="搜索模型名称、ID 或厂商…"
                    className="w-full h-9 rounded-full border border-zinc-200/90 bg-white pl-10 pr-8 text-[13px] text-zinc-950 placeholder:text-zinc-400 shadow-2xs transition focus:outline-none focus:border-zinc-400 focus:ring-2 focus:ring-zinc-900/10"
                  />
                  {search && (
                    <button
                      type="button"
                      onClick={() => setSearch('')}
                      aria-label="清空搜索"
                      className="absolute right-2.5 top-1/2 -translate-y-1/2 p-1 rounded-full text-zinc-400 hover:text-zinc-900"
                    >
                      <X className="w-3.5 h-3.5" />
                    </button>
                  )}
                </div>

                <div className="inline-flex h-9 items-center rounded-full border border-zinc-200 bg-zinc-100/80 p-1 text-xs font-medium shrink-0">
                  <button
                    type="button"
                    onClick={() => setPriceUnit('points')}
                    className={`h-7 px-3 rounded-full transition-colors ${
                      priceUnit === 'points' ? 'bg-white text-zinc-950 shadow-2xs' : 'text-zinc-500 hover:text-zinc-900'
                    }`}
                  >
                    积分售价
                  </button>
                  <button
                    type="button"
                    onClick={() => setPriceUnit('cny')}
                    className={`h-7 px-3 rounded-full transition-colors ${
                      priceUnit === 'cny' ? 'bg-white text-zinc-950 shadow-2xs' : 'text-zinc-500 hover:text-zinc-900'
                    }`}
                  >
                    折合 ¥
                  </button>
                </div>
              </div>
            </div>

            <div className="flex flex-wrap items-center justify-between gap-2 pt-0.5">
              <div className="flex flex-wrap items-center gap-1.5">
                <button
                  type="button"
                  onClick={() => setShowImportModal(true)}
                  disabled={loading}
                  className="inline-flex h-8 items-center justify-center gap-1.5 rounded-md border border-zinc-200 bg-white px-2.5 text-xs font-medium text-zinc-800 whitespace-nowrap shadow-2xs transition-colors hover:bg-zinc-50 disabled:opacity-50"
                >
                  <Download className="w-3.5 h-3.5" />
                  <span>从渠道导入</span>
                </button>
                <button
                  type="button"
                  onClick={() => setShowAddModal(true)}
                  disabled={loading}
                  className="inline-flex h-8 items-center justify-center gap-1.5 rounded-md border border-zinc-200 bg-white px-2.5 text-xs font-medium text-zinc-800 whitespace-nowrap shadow-2xs transition-colors hover:bg-zinc-50 disabled:opacity-50"
                >
                  <Plus className="w-3.5 h-3.5" />
                  <span>新增模型</span>
                </button>
                <button
                  type="button"
                  onClick={() => void onRefresh()}
                  disabled={loading}
                  className="inline-flex h-8 items-center justify-center gap-1.5 rounded-md border border-zinc-200 bg-white px-2.5 text-xs font-medium text-zinc-800 whitespace-nowrap shadow-2xs transition-colors hover:bg-zinc-50 disabled:opacity-50"
                >
                  <RefreshCw className={`w-3.5 h-3.5 ${loading ? 'animate-spin' : ''}`} />
                  <span>刷新</span>
                </button>
                <button
                  type="button"
                  onClick={() => setShowGlobalRules((v) => !v)}
                  className="inline-flex h-8 items-center justify-center gap-1.5 rounded-md border border-zinc-200 bg-white px-2.5 text-xs font-medium text-zinc-800 whitespace-nowrap shadow-2xs transition-colors hover:bg-zinc-50"
                >
                  <SlidersHorizontal className="w-3.5 h-3.5" />
                  <span>{showGlobalRules ? '收起全局规则' : '全局汇率与规则'}</span>
                </button>
                <button
                  type="button"
                  onClick={() => void handleAutoRaise()}
                  disabled={autoRaising || loading}
                  className={`${ADMIN_BTN_PRIMARY} !h-8 !px-3 !text-xs`}
                >
                  <TrendingUp className="w-3.5 h-3.5" />
                  <span>{autoRaising ? '校准中…' : '按毛利校准'}</span>
                </button>
              </div>

              <span className="hidden lg:inline-flex items-center rounded-full border border-zinc-200/80 bg-white px-3 py-1 text-xs text-zinc-600 tabular-nums shrink-0">
                ¥1 = {pointsPerYuan} 积分 · 保护毛利 {minMarginPct.toFixed(0)}%
              </span>
            </div>
          </div>

          {/* 厂商分组模型卡片流 */}
          {vendorGroups.length === 0 ? (
            <div className={`${ADMIN_CARD_CLASS} p-12 text-center space-y-3`}>
              <div className="text-[13px] text-zinc-500">
                当前筛选条件下暂无匹配模型，可尝试重置筛选条件或关闭“仅看已绑渠道模型”。
              </div>
              {(vendor !== 'all' || onlyBound || modality !== 'all' || search) && (
                <button
                  type="button"
                  onClick={() => {
                    setModality('all');
                    setVendor('all');
                    setOnlyBound(false);
                    setSearch('');
                  }}
                  className={ADMIN_BTN_SECONDARY}
                >
                  查看全部模型
                </button>
              )}
            </div>
          ) : (
            <div className="space-y-9">
              {vendorGroups.map((group) => {
                const isTruncatedPreview = shouldCollapseVendorPreview && group.items.length > VENDOR_PREVIEW_LIMIT;
                const visibleItems = isTruncatedPreview
                  ? group.items.slice(0, VENDOR_PREVIEW_LIMIT)
                  : group.items;

                return (
                  <section key={group.vendorId} className="space-y-4">
                    <div className="flex items-center justify-between gap-2">
                      <div className="flex items-center gap-2.5">
                        <ModelIcon modelId={group.vendorId} forceLight className="w-5 h-5 shrink-0" />
                        <h2 className="text-[15px] font-bold tracking-wider text-zinc-950 uppercase">
                          {group.vendorName}
                        </h2>
                        <span className="text-sm text-zinc-400 tabular-nums">({group.items.length})</span>
                      </div>

                      {isTruncatedPreview ? (
                        <button
                          type="button"
                          onClick={() => setVendor(group.vendorId)}
                          className="inline-flex items-center gap-0.5 text-xs font-medium text-zinc-600 hover:text-zinc-950 transition-colors"
                        >
                          <span>查看全部 ({group.items.length})</span>
                          <ChevronRight className="w-3.5 h-3.5" />
                        </button>
                      ) : vendor !== 'all' ? (
                        <button
                          type="button"
                          onClick={() => setVendor('all')}
                          className="inline-flex items-center gap-1 text-xs font-medium text-zinc-500 hover:text-zinc-950 transition-colors"
                        >
                          <RotateCcw className="w-3 h-3" />
                          <span>查看全部厂商</span>
                        </button>
                      ) : null}
                    </div>

                    <div className="grid grid-cols-1 sm:grid-cols-[repeat(auto-fill,minmax(304px,1fr))] gap-5">
                      {visibleItems.map((entry) => (
                        <AdminPlazaModelCard
                          key={entry.item.modelId}
                          entry={entry}
                          priceUnit={priceUnit}
                          pointsPerYuan={pointsPerYuan}
                          onSelect={setSelectedModelId}
                        />
                      ))}
                    </div>
                  </section>
                );
              })}
            </div>
          )}
        </div>
      </div>

      <AdminPlazaImportModal
        open={showImportModal}
        channels={channels}
        onClose={() => setShowImportModal(false)}
        onImported={async (msg) => {
          setNotice({ ok: true, text: msg });
          await onRefresh();
        }}
      />

      <AdminPlazaAddModal
        open={showAddModal}
        channels={channels}
        onClose={() => setShowAddModal(false)}
        onCreated={async (msg) => {
          setNotice({ ok: true, text: msg });
          await onRefresh();
        }}
      />
    </div>
  );
}
