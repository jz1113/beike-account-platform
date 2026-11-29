import type { LucideIcon } from 'lucide-react';
import { Check, Code2, Copy, Layers, Sparkles, Tags } from 'lucide-react';
import { AdminPlazaMetadataCard } from './AdminPlazaMetadataCard';
import { PricingChannelBreakdown } from './PricingChannelBreakdown';
import { ADMIN_BTN_SM, ADMIN_CARD_CLASS } from './adminUi';
import { useAdminPlazaDetail } from "./useAdminPlazaDetail";

type renderAdminModelFeaturesProps = Pick<ReturnType<typeof useAdminPlazaDetail>,
  "setDetailTab" | "detailTab" | "item" | "breakdownKey" | "setting" | "minMarginPct" | "rate" |
  "setNotice" | "onRefresh" | "onJumpChannels" | "isArchived" | "onBack" | "profile" | "endpoint" |
  "handleCopy" | "copiedTarget" | "setCodeLang" | "codeLang" | "curlExample" | "sampleJson"
> & {
  INPUT_ICON_MAP: { readonly text: LucideIcon; readonly image: LucideIcon; readonly edit: LucideIcon; readonly video: LucideIcon; readonly audio: LucideIcon; };
  OUTPUT_ICON_MAP: { readonly text: LucideIcon; readonly image: LucideIcon; readonly video: LucideIcon; readonly audio: LucideIcon; };
};

export function renderAdminModelFeatures({
  setDetailTab, detailTab, item, breakdownKey, setting, minMarginPct, rate,
  setNotice, onRefresh, onJumpChannels, isArchived, onBack, profile, endpoint,
  handleCopy, copiedTarget, setCodeLang, codeLang, curlExample, sampleJson, INPUT_ICON_MAP,
  OUTPUT_ICON_MAP,
}: renderAdminModelFeaturesProps) {
  return (
    <div className={`${ADMIN_CARD_CLASS} overflow-hidden`}>
      <div className="px-5 py-3 border-b border-zinc-200 flex flex-wrap items-center justify-between gap-3 bg-white">
        <div className="inline-flex items-center rounded-lg bg-zinc-100 p-1 text-xs font-medium">
          <button
            type="button"
            onClick={() => setDetailTab('pricing')}
            className={`inline-flex items-center gap-1.5 rounded-md px-3 py-1.5 transition-colors ${
              detailTab === 'pricing' ? 'bg-white text-zinc-950 shadow-2xs' : 'text-zinc-500 hover:text-zinc-950'
            }`}
          >
            <Layers className="w-3.5 h-3.5" />
            <span>渠道成本与分价 ({item.channelMargins.length})</span>
          </button>
          <button
            type="button"
            onClick={() => setDetailTab('metadata')}
            className={`inline-flex items-center gap-1.5 rounded-md px-3 py-1.5 transition-colors ${
              detailTab === 'metadata' ? 'bg-white text-zinc-950 shadow-2xs' : 'text-zinc-500 hover:text-zinc-950'
            }`}
          >
            <Tags className="w-3.5 h-3.5" />
            <span>目录分类与归档</span>
          </button>
          <button
            type="button"
            onClick={() => setDetailTab('api')}
            className={`inline-flex items-center gap-1.5 rounded-md px-3 py-1.5 transition-colors ${
              detailTab === 'api' ? 'bg-white text-zinc-950 shadow-2xs' : 'text-zinc-500 hover:text-zinc-950'
            }`}
          >
            <Code2 className="w-3.5 h-3.5" />
            <span>能力规格与接口</span>
          </button>
        </div>
      </div>

      {detailTab === 'pricing' ? (
        <PricingChannelBreakdown
          key={breakdownKey}
          item={item}
          averagingMode={setting?.costAveragingMode || 'weighted'}
          minMarginPct={minMarginPct}
          pointsPerYuan={rate}
          onNotice={setNotice}
          onRefresh={onRefresh}
          onJumpChannels={onJumpChannels}
        />
      ) : detailTab === 'metadata' ? (
        <AdminPlazaMetadataCard
          embedded
          item={item}
          isArchived={isArchived}
          onNotice={setNotice}
          onRefresh={onRefresh}
          onDeleted={() => {
            onBack();
            void onRefresh();
          }}
        />
      ) : (
        <div className="p-5 sm:p-6 space-y-5 text-xs">
          {/* 完整输入输出能力与规格矩阵 */}
          <div className="grid grid-cols-1 md:grid-cols-2 gap-4 rounded-xl border border-zinc-200/80 bg-zinc-50/50 p-4">
            <div className="space-y-2">
              <div className="font-medium text-zinc-700">输入能力</div>
              <div className="flex flex-wrap gap-1.5">
                {profile.inputCaps.map((cap) => {
                  const Icon = INPUT_ICON_MAP[cap.id];
                  return (
                    <span
                      key={cap.id}
                      className={`inline-flex items-center gap-1.5 rounded-md border px-2.5 py-1 ${
                        cap.supported
                          ? 'border-zinc-300 bg-white text-zinc-900 font-medium'
                          : 'border-zinc-200/60 bg-zinc-100/50 text-zinc-400'
                      }`}
                    >
                      <Icon className="w-3.5 h-3.5" />
                      <span>{cap.label}</span>
                    </span>
                  );
                })}
              </div>
            </div>

            <div className="space-y-2">
              <div className="font-medium text-zinc-700">输出形态</div>
              <div className="flex flex-wrap gap-1.5">
                {profile.outputCaps.map((cap) => {
                  const Icon = OUTPUT_ICON_MAP[cap.id];
                  return (
                    <span
                      key={cap.id}
                      className={`inline-flex items-center gap-1.5 rounded-md border px-2.5 py-1 ${
                        cap.supported
                          ? 'border-zinc-300 bg-white text-zinc-900 font-medium'
                          : 'border-zinc-200/60 bg-zinc-100/50 text-zinc-400'
                      }`}
                    >
                      <Icon className="w-3.5 h-3.5" />
                      <span>{cap.label}</span>
                    </span>
                  );
                })}
              </div>
            </div>

            {profile.specPairs.length > 0 && (
              <div className="md:col-span-2 pt-2 border-t border-zinc-200/70 flex flex-wrap gap-2">
                {profile.specPairs.map((sp) => (
                  <span
                    key={sp.label}
                    className="inline-flex items-center gap-1.5 rounded-md border border-zinc-200 bg-white px-2.5 py-1 tabular-nums"
                  >
                    <span className="text-zinc-400">{sp.label}：</span>
                    <span className="font-medium text-zinc-900">{sp.value}</span>
                  </span>
                ))}
              </div>
            )}
          </div>

          <div className="flex flex-wrap items-center justify-between gap-3 rounded-lg border border-zinc-200 bg-zinc-50/70 px-4 py-3">
            <div className="flex items-center gap-2.5 min-w-0">
              <span className="px-2 py-0.5 rounded bg-zinc-900 text-white font-mono text-[11px] font-semibold shrink-0">
                {endpoint.method}
              </span>
              <span className="font-mono text-zinc-900 truncate">{endpoint.path}</span>
            </div>
            <button
              type="button"
              onClick={() => void handleCopy('endpoint', endpoint.path)}
              className={ADMIN_BTN_SM}
            >
              {copiedTarget === 'endpoint' ? <Check className="w-3 h-3 text-emerald-600" /> : <Copy className="w-3 h-3" />}
              <span>{copiedTarget === 'endpoint' ? '已复制端点' : '复制路径'}</span>
            </button>
          </div>

          <div className="flex items-center justify-between">
            <span className="text-zinc-600 flex items-center gap-1.5">
              <Sparkles className="w-3.5 h-3.5 text-zinc-500" />
              <span>模型调度参数示例（实际路由将自动匹配优先级与毛利红线达标的渠道）</span>
            </span>
            <div className="inline-flex items-center rounded-md border border-zinc-200 bg-zinc-100 p-0.5">
              <button
                type="button"
                onClick={() => setCodeLang('curl')}
                className={`px-2.5 py-1 rounded-[5px] ${
                  codeLang === 'curl' ? 'bg-white text-zinc-950 font-medium shadow-2xs' : 'text-zinc-500'
                }`}
              >
                cURL
              </button>
              <button
                type="button"
                onClick={() => setCodeLang('json')}
                className={`px-2.5 py-1 rounded-[5px] ${
                  codeLang === 'json' ? 'bg-white text-zinc-950 font-medium shadow-2xs' : 'text-zinc-500'
                }`}
              >
                JSON Body
              </button>
            </div>
          </div>

          <div className="relative rounded-xl border border-zinc-800 bg-zinc-950 text-zinc-100 p-4 overflow-x-auto">
            <button
              type="button"
              onClick={() => void handleCopy('code', codeLang === 'curl' ? curlExample : sampleJson)}
              className="absolute top-3 right-3 inline-flex items-center gap-1 rounded-md border border-zinc-700 bg-zinc-900 px-2.5 py-1 text-[11px] text-zinc-200 hover:bg-zinc-800"
            >
              {copiedTarget === 'code' ? <Check className="w-3 h-3 text-emerald-400" /> : <Copy className="w-3 h-3" />}
              <span>{copiedTarget === 'code' ? '已复制' : '复制代码'}</span>
            </button>
            <pre className="font-mono text-xs leading-relaxed pr-20">
              <code>{codeLang === 'curl' ? curlExample : sampleJson}</code>
            </pre>
          </div>
        </div>
      )}
    </div>
  );
}
