import type { ModelPricingMatrixItem, RelayChannelRecord } from '@shared/contracts/admin';
import { useEffect, useState, type FormEvent } from 'react';
import {
  ChevronDown,
  KeyRound,
  Server,
  SlidersHorizontal,
  Sparkles,
  X,
} from 'lucide-react';
import { SAND_AI_BASE_URL, isSandAIBase } from '@shared/domain/media/videoChannels';
import { APPROVED_MODELS, type ModelCapability } from '@shared/domain/models/modelCatalog';
import { DEFAULT_MODALITY_MODELS } from '@shared/domain/models/modalityDefaults';
import {
  AdminChannelAccountingSection,
  type ChannelFormBalanceMode,
  type ChannelFormState,
} from './AdminChannelAccountingSection';
import { RELAY_PROTOCOLS } from './AdminChannelBindingsSection';
import {
  ADMIN_BTN_PRIMARY,
  ADMIN_BTN_SECONDARY,
  ADMIN_INPUT_CLASS,
  ADMIN_SUBCARD_CLASS,
  ADMIN_TEXTAREA_CLASS,
  AdminModal,
  AdminSelect,
} from './adminUi';

const PROTOCOL_LABELS: Record<string, string> = {
  openai: 'OpenAI 兼容 (/v1)',
  'openai-responses': 'OpenAI Responses',
  anthropic: 'Anthropic 原生',
  gemini: 'Google Gemini',
  fal: 'Fal 队列协议',
  sandai: 'Sand AI 视频生成',
  kling: '可灵 Kling',
  vidu: '生数 Vidu',
  seedance: '即梦 Seedance',
  veo: 'Google Veo',
  dashscope: '百炼 DashScope',
  minimax: 'MiniMax 原生',
};

const PROTOCOL_OPTIONS = RELAY_PROTOCOLS.map((p) => ({
  value: p,
  label: PROTOCOL_LABELS[p] ?? p,
}));

const CURRENCY_OPTIONS = [
  { value: 'CNY', label: 'CNY · 人民币' },
  { value: 'USD', label: 'USD · 美元' },
  { value: 'QUOTA', label: 'QUOTA · 点数' },
] as const;

const CHANNEL_PRESETS: ReadonlyArray<{
  label: string;
  name: string;
  baseUrl: string;
  protocol: string;
  billingCurrency: string;
  balanceQueryMode: ChannelFormBalanceMode;
}> = [
  {
    label: 'OpenAI 官方',
    name: 'OpenAI',
    baseUrl: 'https://api.openai.com',
    protocol: 'openai',
    billingCurrency: 'USD',
    balanceQueryMode: 'none',
  },
  {
    label: 'Comfly',
    name: 'Comfly',
    baseUrl: 'https://ai.comfly.org',
    protocol: 'openai',
    billingCurrency: 'CNY',
    balanceQueryMode: 'user_self',
  },
  {
    label: 'SoonStudio',
    name: 'SoonStudio',
    baseUrl: 'https://api.soonstudio.ai',
    protocol: 'openai',
    billingCurrency: 'CNY',
    balanceQueryMode: 'user_self',
  },
  {
    label: 'Sand AI',
    name: 'Sand AI',
    baseUrl: SAND_AI_BASE_URL,
    protocol: 'sandai',
    billingCurrency: 'USD',
    balanceQueryMode: 'none',
  },
  {
    label: 'Fal 官方',
    name: 'Fal',
    baseUrl: 'https://fal.run',
    protocol: 'fal',
    billingCurrency: 'USD',
    balanceQueryMode: 'none',
  },
];

interface Props {
  open: boolean;
  editingChannel: RelayChannelRecord | null;
  form: ChannelFormState;
  saving: boolean;
  originChanged: boolean;
  missingReplacement: boolean;
  usdToCnyRate?: number;
  quickBindCaps: Record<ModelCapability | 'voice', boolean>;
  quickBindNativeProto: boolean;
  catalogModels?: ModelPricingMatrixItem[];
  onChangeForm: (next: ChannelFormState) => void;
  onChangeQuickBindCaps: (next: Record<ModelCapability | 'voice', boolean>) => void;
  onChangeQuickBindNativeProto: (next: boolean) => void;
  onRecharged?: (updated: RelayChannelRecord) => void;
  onClose: () => void;
  onSubmit: (event: FormEvent) => void;
}

/** 算力渠道新增/编辑弹窗：右上角集成启停状态，按「基础接入 → 双模式记账管理 → 一体式高级参数」紧凑排布。 */
export function AdminChannelFormModal({
  open,
  editingChannel,
  form,
  saving,
  originChanged,
  missingReplacement,
  usdToCnyRate = 7.25,
  quickBindCaps,
  quickBindNativeProto,
  catalogModels = [],
  onChangeForm,
  onChangeQuickBindCaps,
  onChangeQuickBindNativeProto,
  onRecharged,
  onClose,
  onSubmit,
}: Props) {
  const [showAdvanced, setShowAdvanced] = useState(false);
  const editingId = editingChannel?.id ?? null;

  useEffect(() => {
    if (open) {
      setShowAdvanced(false);
    }
  }, [open, editingId]);

  const isEnabled = form.status === 'enabled';
  const isSoonStudioLike = /soonstudio\./i.test(form.baseUrl);
  const parsedQuota = Number(form.quotaPerUsd.trim());
  const effectiveQuota = Number.isFinite(parsedQuota) && parsedQuota > 0 ? Math.round(parsedQuota) : 500000;
  const isCustomQuota = !isSoonStudioLike && effectiveQuota !== 500000;

  const applyPreset = (preset: (typeof CHANNEL_PRESETS)[number]) => {
    if (preset.protocol === 'sandai') onChangeQuickBindCaps({ video: true, image: false, multimodal: false, voice: false });
    onChangeForm({
      ...form,
      name: form.name.trim() ? form.name : preset.name,
      baseUrl: preset.baseUrl,
      protocol: preset.protocol,
      billingCurrency: preset.billingCurrency,
      balanceQueryMode: preset.balanceQueryMode,
      quotaPerUsd: '500000',
    });
  };

  return (
    <AdminModal open={open} onClose={onClose} maxWidth="max-w-[620px]">
      <form onSubmit={onSubmit} className="flex flex-col max-h-[88vh]">
        {/* 顶部标题栏 + 右上角启用状态胶囊 */}
        <div className="px-5 py-3.5 border-b border-zinc-200 flex items-center justify-between gap-3 shrink-0 bg-white">
          <div className="min-w-0">
            <h2 className="text-sm font-semibold text-zinc-950">
              {editingId ? '编辑算力渠道' : '新增上游算力渠道'}
            </h2>
            <p className="text-xs text-zinc-500 mt-0.5 truncate">
              配置渠道接入端点、密钥池与记账结算方式
            </p>
          </div>
          <div className="flex items-center gap-2 shrink-0">
            <button
              type="button"
              role="switch"
              aria-checked={isEnabled}
              onClick={() =>
                onChangeForm({ ...form, status: isEnabled ? 'disabled' : 'enabled' })
              }
              className={`inline-flex items-center gap-1.5 h-7 px-2.5 rounded-full border text-xs font-medium transition-colors ${
                isEnabled
                  ? 'border-emerald-200 bg-emerald-50/80 text-emerald-700 hover:bg-emerald-100/80'
                  : 'border-zinc-200 bg-zinc-100 text-zinc-600 hover:bg-zinc-200/70'
              }`}
            >
              <span
                className={`h-1.5 w-1.5 rounded-full ${
                  isEnabled ? 'bg-emerald-500' : 'bg-zinc-400'
                }`}
              />
              <span>{isEnabled ? '启用中' : '已停用'}</span>
            </button>
            <button
              type="button"
              onClick={onClose}
              aria-label="关闭弹窗"
              className="p-1.5 rounded-md text-zinc-400 hover:text-zinc-900 hover:bg-zinc-100 transition-colors"
            >
              <X className="w-4 h-4" />
            </button>
          </div>
        </div>

        {/* 可滚动表单内容 */}
        <div className="flex-1 min-h-0 overflow-y-auto px-5 py-4 space-y-4 text-xs">
          {/* 分区 1：基础接入与密钥 */}
          <section className="space-y-3">
            <div className="flex items-center gap-1.5 font-semibold text-zinc-900">
              <Server className="w-3.5 h-3.5 text-zinc-500" />
              <span>基础接入与密钥</span>
            </div>

            <div className="grid grid-cols-1 sm:grid-cols-12 gap-3">
              <label className="space-y-1.5 sm:col-span-5">
                <span className="font-medium text-zinc-700">渠道名称 *</span>
                <input
                  required
                  value={form.name}
                  onChange={(e) => onChangeForm({ ...form, name: e.target.value })}
                  placeholder="如 Comfly / OpenAI"
                  className={ADMIN_INPUT_CLASS}
                />
              </label>

              <div className="space-y-1.5 sm:col-span-4">
                <span className="block font-medium text-zinc-700">默认协议</span>
                <AdminSelect
                  value={form.protocol}
                  options={PROTOCOL_OPTIONS}
                  onChange={(v) => onChangeForm({ ...form, protocol: v })}
                  className="w-full"
                  ariaLabel="默认协议"
                />
              </div>

              <div className="space-y-1.5 sm:col-span-3">
                <span className="block font-medium text-zinc-700">结算币种</span>
                <AdminSelect
                  value={form.billingCurrency}
                  options={CURRENCY_OPTIONS}
                  onChange={(v) => onChangeForm({ ...form, billingCurrency: v })}
                  className="w-full"
                  ariaLabel="结算币种"
                />
              </div>
            </div>

            <div className="space-y-1.5">
              <div className="flex flex-wrap items-center justify-between gap-2">
                <span className="font-medium text-zinc-700">接入地址 (Base URL) *</span>
                <div className="flex items-center gap-1">
                  {CHANNEL_PRESETS.map((preset) => (
                    <button
                      key={preset.label}
                      type="button"
                      onClick={() => applyPreset(preset)}
                      className="rounded-md border border-zinc-200/90 bg-zinc-50 hover:bg-zinc-100 px-2 py-0.5 text-[11px] text-zinc-600 hover:text-zinc-950 transition-colors"
                    >
                      {preset.label}
                    </button>
                  ))}
                </div>
              </div>
              <input
                type="url" required
                value={form.baseUrl}
                onChange={(e) => onChangeForm({ ...form, baseUrl: e.target.value })}
                placeholder="https://ai.comfly.org"
                className={`${ADMIN_INPUT_CLASS} font-mono`}
              />
              {originChanged && <p className="text-xs text-amber-800">更换协议、主机或端口后，请粘贴新地址的 API Key。已有系统令牌也需更换或清除。</p>}
              {originChanged && editingChannel?.hasSystemToken && form.balanceQueryMode === 'none' && (
                <label className="flex items-center gap-2">
                  <input type="checkbox" checked={form.clearSystemToken}
                    onChange={e => onChangeForm({ ...form, clearSystemToken: e.target.checked, systemToken: '' })} />
                  保存时清除旧地址的系统令牌
                </label>
              )}
            </div>

            <label className="block space-y-1.5">
              <div className="flex flex-wrap items-center justify-between gap-2">
                <span className="font-medium text-zinc-700 inline-flex items-center gap-1">
                  <KeyRound className="w-3.5 h-3.5 text-zinc-400" />
                  <span>上游 API Key 池{editingId ? '' : ' *'}</span>
                </span>
                <span className="text-[11px] text-zinc-400">
                  {editingId && editingChannel && editingChannel.keyCount > 0
                    ? `独立加密凭据库已保存 ${editingChannel.keyCount} 把（${editingChannel.maskedKeys[0] || '已脱敏'}）`
                    : '保存到独立加密凭据库，多把可按行或逗号分隔'}
                </span>
              </div>
              <textarea
                rows={2}
                autoComplete="off" spellCheck={false}
                value={form.apiKeysText}
                onChange={(e) => onChangeForm({ ...form, apiKeysText: e.target.value })}
                placeholder={originChanged ? '粘贴新地址的 API Key' : editingId ? '留空保留已有 Key，粘贴新 Key 将整体更新密钥池' : '输入上游 API Key（sk-...）'}
                className={`${ADMIN_TEXTAREA_CLASS} font-mono py-2`}
              />
            </label>
          </section>

          {/* 分区 2：记账与额度管理 */}
          <AdminChannelAccountingSection
            open={open}
            originChanged={originChanged}
            editingChannel={editingChannel}
            form={form}
            usdToCnyRate={usdToCnyRate}
            onChangeForm={onChangeForm}
            onRecharged={onRecharged}
          />

          {/* 分区 3：高级结算与调度参数（一体式折叠卡片） */}
          <section className="rounded-lg border border-zinc-200/85 bg-white overflow-hidden">
            <button
              type="button"
              onClick={() => setShowAdvanced((v) => !v)}
              aria-expanded={showAdvanced}
              className="w-full flex items-center justify-between gap-3 bg-zinc-50/70 hover:bg-zinc-100/70 px-3.5 py-2.5 text-left transition-colors"
            >
              <span className="inline-flex items-center gap-1.5 font-semibold text-zinc-800 shrink-0">
                <SlidersHorizontal className="w-3.5 h-3.5 text-zinc-500" />
                <span>高级结算与调度参数</span>
              </span>
              <span className="inline-flex items-center gap-2 text-[11px] text-zinc-500 tabular-nums min-w-0">
                <span className="truncate">
                  折扣 ×{form.costFactor || '1'} · {form.customFxRate.trim() ? `汇率 ${form.customFxRate}` : '全局汇率'} · 优先级 {form.priority || '100'} · 权重 {form.weight || '100'}
                  {isCustomQuota && (
                    <span className="text-amber-700 font-medium"> · 配额基数 {effectiveQuota}</span>
                  )}
                </span>
                <ChevronDown className={`w-3.5 h-3.5 shrink-0 transition-transform ${showAdvanced ? 'rotate-180' : ''}`} />
              </span>
            </button>

            {showAdvanced && (
              <div className="border-t border-zinc-200/75 p-3.5 bg-white grid grid-cols-2 sm:grid-cols-3 gap-3">
                <label className="space-y-1.5">
                  <span className="flex h-4 items-center font-medium text-zinc-700">成本折扣系数</span>
                  <input
                    value={form.costFactor}
                    onChange={(e) => onChangeForm({ ...form, costFactor: e.target.value })}
                    placeholder="1.0"
                    className={`${ADMIN_INPUT_CLASS} tabular-nums`}
                  />
                </label>

                <label className="space-y-1.5">
                  <span className="flex h-4 items-center font-medium text-zinc-700">USD→CNY 汇率</span>
                  <input
                    value={form.customFxRate}
                    onChange={(e) => onChangeForm({ ...form, customFxRate: e.target.value })}
                    placeholder="留空沿用全局"
                    className={`${ADMIN_INPUT_CLASS} tabular-nums`}
                  />
                </label>

                <label className="space-y-1.5">
                  <div className="flex h-4 items-center justify-between gap-1.5 min-w-0">
                    <span className="font-medium text-zinc-700 whitespace-nowrap">配额换算基数</span>
                    {isCustomQuota && (
                      <button
                        type="button"
                        onClick={() => onChangeForm({ ...form, quotaPerUsd: '500000' })}
                        className="text-[11px] font-medium leading-4 text-amber-700 hover:underline whitespace-nowrap shrink-0"
                      >
                        恢复 500000
                      </button>
                    )}
                  </div>
                  <input
                    type="number"
                    min="1"
                    step="1"
                    disabled={isSoonStudioLike}
                    value={isSoonStudioLike ? '1' : form.quotaPerUsd}
                    onChange={(e) => onChangeForm({ ...form, quotaPerUsd: e.target.value })}
                    placeholder="500000"
                    className={`${ADMIN_INPUT_CLASS} tabular-nums disabled:bg-zinc-50 disabled:text-zinc-500`}
                  />
                  <span className="block text-[10px] text-zinc-400">
                    {isSoonStudioLike ? 'SoonStudio 使用 credits 1:1 计价' : '默认 500000 点 = 1 单位，非魔改站勿改'}
                  </span>
                </label>

                <label className="space-y-1.5">
                  <span className="flex h-4 items-center font-medium text-zinc-700">调度优先级</span>
                  <input
                    value={form.priority}
                    onChange={(e) => onChangeForm({ ...form, priority: e.target.value })}
                    placeholder="100"
                    className={`${ADMIN_INPUT_CLASS} tabular-nums`}
                  />
                </label>

                <label className="space-y-1.5">
                  <span className="flex h-4 items-center font-medium text-zinc-700">负载权重</span>
                  <input
                    value={form.weight}
                    onChange={(e) => onChangeForm({ ...form, weight: e.target.value })}
                    placeholder="100"
                    className={`${ADMIN_INPUT_CLASS} tabular-nums`}
                  />
                </label>
              </div>
            )}
          </section>

          {/* 仅新建时显示快捷模型绑定 */}
          {!editingId && (
            <section className={`${ADMIN_SUBCARD_CLASS} p-3.5 space-y-2.5`}>
              <div className="flex flex-wrap items-center justify-between gap-2">
                <span className="inline-flex items-center gap-1.5 font-medium text-zinc-900">
                  <Sparkles className="w-3.5 h-3.5 text-zinc-600" />
                  <span>创建后自动绑定广场模型</span>
                </span>
                <label className="inline-flex items-center gap-1.5 text-zinc-600 cursor-pointer">
                  <input
                    type="checkbox"
                    checked={quickBindNativeProto}
                    onChange={(e) => onChangeQuickBindNativeProto(e.target.checked)}
                    className="rounded border-zinc-300 accent-zinc-900"
                  />
                  <span>自动匹配原生协议</span>
                </label>
              </div>
              <div className="grid grid-cols-2 sm:grid-cols-4 gap-2">
                {(['image', 'video', 'multimodal', 'voice'] as const).map((cap) => {
                  const sand = isSandAIBase(form.baseUrl);
                  if (sand && cap !== 'video') return null;
                  const activeCatalog = catalogModels.filter((m) => !m.archived && m.enabled !== false);
                  const count =
                    activeCatalog.length > 0
                      ? activeCatalog.filter((m) => m.modality === cap && (m.modelId === 'magi-2') === sand).length
                      : cap === 'voice'
                        ? DEFAULT_MODALITY_MODELS.voice.length
                        : APPROVED_MODELS.filter((m) => m.capability === cap && (m.id === 'magi-2') === sand).length;
                  const label =
                    cap === 'image'
                      ? '图片生成'
                      : cap === 'video'
                        ? '视频生成'
                        : cap === 'voice'
                          ? '音频合成'
                          : '多模态/对话';
                  return (
                    <label
                      key={cap}
                      className="inline-flex items-center justify-between gap-2 px-3 py-1.5 rounded-md bg-white border border-zinc-200 cursor-pointer hover:bg-zinc-50"
                    >
                      <span className="inline-flex items-center gap-2 min-w-0">
                        <input
                          type="checkbox"
                          checked={quickBindCaps[cap]}
                          onChange={(e) => onChangeQuickBindCaps({ ...quickBindCaps, [cap]: e.target.checked })}
                          className="rounded border-zinc-300 accent-zinc-900"
                        />
                        <span className="font-medium text-zinc-800 truncate">{label}</span>
                      </span>
                      <span className="text-[11px] text-zinc-400 tabular-nums shrink-0">{count}</span>
                    </label>
                  );
                })}
              </div>
            </section>
          )}
        </div>

        {/* 固定底部操作栏 */}
        <div className="px-5 py-3.5 border-t border-zinc-200 bg-zinc-50/50 flex items-center justify-end gap-2 shrink-0">
          <button type="button" onClick={onClose} className={ADMIN_BTN_SECONDARY}>
            取消
          </button>
          <button type="submit" disabled={saving || missingReplacement} className={ADMIN_BTN_PRIMARY}>
            {saving ? '保存中…' : editingId ? '保存修改' : '创建渠道'}
          </button>
        </div>
      </form>
    </AdminModal>
  );
}
