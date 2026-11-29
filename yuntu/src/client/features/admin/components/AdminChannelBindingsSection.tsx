import type { ChannelModelBinding, ModelPricingMatrixItem, RelayChannelRecord, UpsertBindingInput } from '@shared/contracts/admin';
import { useMemo, useState, type FormEvent } from 'react';
import { Activity } from 'lucide-react';
import { APPROVED_MODELS } from '@shared/domain/models/modelCatalog';
import { DEFAULT_MODALITY_MODELS } from '@shared/domain/models/modalityDefaults';
import { formatAdminDateTime, upsertChannelBinding, verifyChannelBinding } from '../api/adminClient';
import {
  ADMIN_BTN_PRIMARY,
  ADMIN_BTN_SM,
  ADMIN_INPUT_CLASS,
  AdminBadge,
  AdminSelect,
} from './adminUi';

const BINDABLE_MODELS: Array<{ id: string; name: string; capability: 'multimodal' | 'image' | 'video' | 'voice' }> = [
  ...APPROVED_MODELS.map((m) => ({ id: m.id, name: m.name, capability: m.capability })),
  ...DEFAULT_MODALITY_MODELS.voice.map((m) => ({ id: m.modelId, name: m.name, capability: 'voice' as const })),
];

export const RELAY_PROTOCOLS = [
  'openai',
  'openai-responses',
  'anthropic',
  'gemini',
  'fal',
  'sandai',
  'kling',
  'vidu',
  'seedance',
  'veo',
  'dashscope',
  'minimax',
];

const MODALITIES: Array<{ id: 'multimodal' | 'image' | 'video' | 'voice'; label: string }> = [
  { id: 'multimodal', label: '对话/多模态' },
  { id: 'image', label: '图像生成' },
  { id: 'video', label: '视频生成' },
  { id: 'voice', label: '语音合成' },
];

function verifiedBadge(status: string) {
  switch (status) {
    case 'passed':
      return { text: '探活通过', tone: 'success' as const };
    case 'failed':
      return { text: '探活失败', tone: 'danger' as const };
    case 'bypassed':
      return { text: '跳过验证', tone: 'warning' as const };
    default:
      return { text: '未验证', tone: 'neutral' as const };
  }
}

interface Props {
  channel: RelayChannelRecord;
  catalogModels?: ModelPricingMatrixItem[];
  onNotice: (next: { ok: boolean; text: string } | null) => void;
  onRefresh: () => Promise<void>;
}

/** 渠道内部三维能力绑定（规范模型 × 模态 → 上游模型/协议覆写/端点覆写/单价覆写）与单条探活视图。 */
export function AdminChannelBindingsSection({ channel, catalogModels = [], onNotice, onRefresh }: Props) {
  const bindings = channel.bindings ?? [];
  const bindableModels = useMemo(() => {
    const map = new Map<string, { id: string; name: string; capability: 'multimodal' | 'image' | 'video' | 'voice' }>();
    for (const m of catalogModels) {
      if (m.archived) continue;
      const cap =
        m.modality === 'image' || m.modality === 'video' || m.modality === 'voice' ? m.modality : 'multimodal';
      map.set(m.modelId.toLowerCase(), { id: m.modelId, name: m.name || m.modelId, capability: cap });
    }
    for (const m of BINDABLE_MODELS) {
      if (!map.has(m.id.toLowerCase())) {
        map.set(m.id.toLowerCase(), m);
      }
    }
    return Array.from(map.values());
  }, [catalogModels]);
  const [bindingForm, setBindingForm] = useState<{
    canonicalModelId: string;
    upstreamModelId: string;
    modality: 'multimodal' | 'image' | 'video' | 'voice';
    protocolOverride: string;
    endpointOverride: string;
    unitCostCurrency: string;
    unitCostYuan: string;
    unitCostOutYuan: string;
  }>({
    canonicalModelId: APPROVED_MODELS[0]?.id ?? 'gpt-6-luna',
    upstreamModelId: '',
    modality: 'multimodal',
    protocolOverride: '',
    endpointOverride: '',
    unitCostCurrency: '',
    unitCostYuan: '',
    unitCostOutYuan: '',
  });
  const [bindingBusy, setBindingBusy] = useState(false);
  const [verifyingBindingId, setVerifyingBindingId] = useState<string | null>(null);
  const [togglingBypassId, setTogglingBypassId] = useState<string | null>(null);

  const toMicros = (raw: string, currency: string) => {
    const val = Number(raw);
    if (!Number.isFinite(val) || val <= 0) return 0;
    return currency === 'QUOTA' ? Math.round(val) : Math.round(val * 1_000_000);
  };

  const handleAddBinding = async (event: FormEvent) => {
    event.preventDefault();
    setBindingBusy(true);
    onNotice(null);
    const effectiveCur = bindingForm.unitCostCurrency.trim() || channel.billingCurrency || 'CNY';
    const inMicros = toMicros(bindingForm.unitCostYuan, effectiveCur);
    const isDualCost = bindingForm.modality === 'multimodal' || bindingForm.modality === 'video';
    const outMicros = isDualCost ? toMicros(bindingForm.unitCostOutYuan, effectiveCur) : 0;
    const input: UpsertBindingInput = {
      canonicalModelId: bindingForm.canonicalModelId.trim(),
      upstreamModelId: bindingForm.upstreamModelId.trim() || bindingForm.canonicalModelId.trim(),
      modality: bindingForm.modality,
      protocolOverride: bindingForm.protocolOverride.trim(),
      endpointOverride: bindingForm.endpointOverride.trim(),
      unitCostCurrency: inMicros > 0 || outMicros > 0 ? bindingForm.unitCostCurrency.trim() : '',
      unitCostOverrideMicros: inMicros,
      unitCostOutOverrideMicros: outMicros,
    };
    try {
      const saved = await upsertChannelBinding(channel.id, input);
      onNotice({
        ok: true,
        text: `已绑定 ${saved.canonicalModelId} (${saved.modality}) → 上游 ${saved.upstreamModelId}，建议点击探活验证`,
      });
      await onRefresh();
    } catch (err: unknown) {
      onNotice({ ok: false, text: err instanceof Error ? err.message : '保存模型绑定失败' });
    } finally {
      setBindingBusy(false);
    }
  };

  const handleToggleBinding = async (b: ChannelModelBinding) => {
    try {
      await upsertChannelBinding(channel.id, {
        canonicalModelId: b.canonicalModelId,
        upstreamModelId: b.upstreamModelId,
        modality: b.modality,
        protocolOverride: b.protocolOverride,
        endpointOverride: b.endpointOverride,
        unitCostCurrency: b.unitCostCurrency,
        unitCostOverrideMicros: b.unitCostOverrideMicros,
        unitCostOutOverrideMicros: b.unitCostOutOverrideMicros,
        verifiedStatus: b.verifiedStatus,
        enabled: !b.enabled,
      });
      await onRefresh();
    } catch (err: unknown) {
      onNotice({ ok: false, text: err instanceof Error ? err.message : '切换绑定状态失败' });
    }
  };

  const loadBindingIntoForm = (b: ChannelModelBinding) => {
    const effectiveCur = b.unitCostCurrency || channel.billingCurrency || 'CNY';
    const formatRaw = (micros: number) => {
      if (!micros || micros <= 0) return '';
      return effectiveCur === 'QUOTA' ? String(micros) : String(micros / 1_000_000);
    };
    setBindingForm({
      canonicalModelId: b.canonicalModelId,
      upstreamModelId: b.upstreamModelId,
      modality:
        b.modality === 'image' || b.modality === 'video' || b.modality === 'voice'
          ? b.modality
          : 'multimodal',
      protocolOverride: b.protocolOverride || '',
      endpointOverride: b.endpointOverride || '',
      unitCostCurrency: b.unitCostCurrency || '',
      unitCostYuan: formatRaw(b.unitCostOverrideMicros),
      unitCostOutYuan: formatRaw(b.unitCostOutOverrideMicros),
    });
  };

  const handleVerifyOne = async (bindingId: string) => {
    setVerifyingBindingId(bindingId);
    onNotice(null);
    try {
      const updated = await verifyChannelBinding(channel.id, bindingId);
      onNotice({
        ok: true,
        text: `模型 ${updated.canonicalModelId} 探活成功（状态：${updated.verifiedStatus}）`,
      });
      await onRefresh();
    } catch (err: unknown) {
      onNotice({ ok: false, text: `探活未通过：${err instanceof Error ? err.message : '请求异常'}` });
      await onRefresh();
    } finally {
      setVerifyingBindingId(null);
    }
  };

  const handleToggleBypass = async (b: ChannelModelBinding) => {
    const nextStatus = b.verifiedStatus === 'bypassed' ? 'unverified' : 'bypassed';
    setTogglingBypassId(b.id);
    onNotice(null);
    try {
      await upsertChannelBinding(channel.id, {
        canonicalModelId: b.canonicalModelId,
        upstreamModelId: b.upstreamModelId,
        modality: b.modality,
        protocolOverride: b.protocolOverride,
        endpointOverride: b.endpointOverride,
        unitCostCurrency: b.unitCostCurrency,
        unitCostOverrideMicros: b.unitCostOverrideMicros,
        unitCostOutOverrideMicros: b.unitCostOutOverrideMicros,
        verifiedStatus: nextStatus,
        enabled: b.enabled,
      });
      onNotice({
        ok: true,
        text:
          nextStatus === 'bypassed'
            ? `已跳过「${b.canonicalModelId}」探活校验并同步上架至前台目录`
            : `已取消「${b.canonicalModelId}」验证豁免，需探活通过后才会对用户开放`,
      });
      await onRefresh();
    } catch (err: unknown) {
      onNotice({ ok: false, text: err instanceof Error ? err.message : '更新放行状态失败' });
    } finally {
      setTogglingBypassId(null);
    }
  };

  return (
    <div className="border-t border-zinc-200 bg-zinc-50/60 p-4 sm:p-5 space-y-4">
      <form
        onSubmit={(e) => void handleAddBinding(e)}
        className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-8 gap-2.5 items-end text-xs"
      >
        <label className="space-y-1">
          <span className="text-zinc-700 font-medium">规范模型 ID *</span>
          <input
            list="approved-canonical-models"
            required
            value={bindingForm.canonicalModelId}
            onChange={(e) => {
              const nextId = e.target.value;
              const match = bindableModels.find((m) => m.id === nextId);
              setBindingForm({
                ...bindingForm,
                canonicalModelId: nextId,
                modality: match?.capability ?? bindingForm.modality,
              });
            }}
            placeholder="如 gpt-image-2"
            className={`${ADMIN_INPUT_CLASS} px-2.5 font-mono`}
          />
        </label>
        <div className="space-y-1">
          <span className="block text-zinc-700 font-medium">模态 *</span>
          <AdminSelect
            value={bindingForm.modality}
            options={MODALITIES.map((m) => ({ value: m.id, label: `${m.label} (${m.id})` }))}
            onChange={(v) =>
              setBindingForm({
                ...bindingForm,
                modality: v as 'multimodal' | 'image' | 'video' | 'voice',
              })
            }
            className="w-full"
            ariaLabel="模态"
          />
        </div>
        <label className="space-y-1">
          <span className="text-zinc-700 font-medium">上游实际模型名</span>
          <input
            value={bindingForm.upstreamModelId}
            onChange={(e) => setBindingForm({ ...bindingForm, upstreamModelId: e.target.value })}
            placeholder="留空同规范模型"
            className={`${ADMIN_INPUT_CLASS} px-2.5 font-mono`}
          />
        </label>
        <div className="space-y-1">
          <span className="block text-zinc-700 font-medium">协议覆写 (可选)</span>
          <AdminSelect
            value={bindingForm.protocolOverride}
            options={[
              { value: '', label: `沿用渠道默认 (${channel.protocol})` },
              ...RELAY_PROTOCOLS.map((p) => ({ value: p, label: p })),
            ]}
            onChange={(v) => setBindingForm({ ...bindingForm, protocolOverride: v })}
            className="w-full"
            ariaLabel="协议覆写"
          />
        </div>
        <label className="space-y-1">
          <span className="text-zinc-700 font-medium">端点覆写 (可选)</span>
          <input
            value={bindingForm.endpointOverride}
            onChange={(e) => setBindingForm({ ...bindingForm, endpointOverride: e.target.value })}
            placeholder="如 /v1/images/generations"
            className={`${ADMIN_INPUT_CLASS} px-2.5 font-mono`}
          />
        </label>
        <div className="space-y-1">
          <span className="block text-zinc-700 font-medium">覆写币种</span>
          <AdminSelect
            value={bindingForm.unitCostCurrency}
            options={[
              { value: '', label: `沿用渠道 (${channel.billingCurrency})` },
              { value: 'CNY', label: 'CNY (¥)' },
              { value: 'USD', label: 'USD ($)' },
              { value: 'QUOTA', label: 'QUOTA' },
            ]}
            onChange={(v) => setBindingForm({ ...bindingForm, unitCostCurrency: v })}
            className="w-full"
            ariaLabel="覆写币种"
          />
        </div>
        <label className="space-y-1">
          <span className="text-zinc-700 font-medium">
            {bindingForm.modality === 'multimodal' || bindingForm.modality === 'video'
              ? '输入/输出成本 (选填)'
              : '单价覆写 (/单位)'}
          </span>
          <div className="flex items-center gap-1">
            <input
              value={bindingForm.unitCostYuan}
              onChange={(e) => setBindingForm({ ...bindingForm, unitCostYuan: e.target.value })}
              placeholder={bindingForm.modality === 'multimodal' || bindingForm.modality === 'video' ? '入 如2.5' : '如 0.12'}
              className={`${ADMIN_INPUT_CLASS} px-2 tabular-nums`}
            />
            {(bindingForm.modality === 'multimodal' || bindingForm.modality === 'video') && (
              <input
                value={bindingForm.unitCostOutYuan}
                onChange={(e) => setBindingForm({ ...bindingForm, unitCostOutYuan: e.target.value })}
                placeholder="出 如10"
                className={`${ADMIN_INPUT_CLASS} px-2 tabular-nums`}
              />
            )}
          </div>
        </label>
        <button type="submit" disabled={bindingBusy} className={`${ADMIN_BTN_PRIMARY} w-full`}>
          {bindingBusy ? '绑定中…' : '添加 / 更新'}
        </button>
      </form>

      <datalist id="approved-canonical-models">
        {bindableModels.map((m) => (
          <option key={m.id} value={m.id}>
            {m.name} ({m.capability})
          </option>
        ))}
      </datalist>

      {bindings.length === 0 ? (
        <div className="text-xs text-zinc-500 py-3">
          当前渠道尚未绑定任何模型，请在上方添加三维模型映射（规范模型 × 模态 → 上游模型/协议）。
        </div>
      ) : (
        <div className="overflow-x-auto rounded-lg border border-zinc-200 bg-white">
          <table className="w-full text-left text-xs">
            <thead className="bg-zinc-50/80 text-zinc-500 border-b border-zinc-200">
              <tr>
                <th className="px-3.5 py-2.5 font-medium">规范模型</th>
                <th className="px-3 py-2.5 font-medium">模态</th>
                <th className="px-3 py-2.5 font-medium">上游实际模型</th>
                <th className="px-3 py-2.5 font-medium">协议 / 端点覆写</th>
                <th className="px-3 py-2.5 font-medium">渠道成本覆写</th>
                <th className="px-3 py-2.5 font-medium">探活与核对时间</th>
                <th className="px-3 py-2.5 font-medium">启用</th>
                <th className="px-3.5 py-2.5 font-medium text-right">操作</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-zinc-200/80">
              {bindings.map((b) => {
                const badge = verifiedBadge(b.verifiedStatus);
                const effCur = b.unitCostCurrency || channel.billingCurrency || 'CNY';
                const fmtCost = (mic: number) =>
                  effCur === 'QUOTA' ? `${mic} Q` : `${effCur} ${(mic / 1_000_000).toFixed(4)}`;
                return (
                  <tr key={b.id} className="hover:bg-zinc-50/80 transition-colors">
                    <td className="px-3.5 py-2.5 font-medium text-zinc-950">{b.canonicalModelId}</td>
                    <td className="px-3 py-2.5 text-zinc-700">{b.modality}</td>
                    <td className="px-3 py-2.5 text-zinc-600">{b.upstreamModelId}</td>
                    <td className="px-3 py-2.5 text-zinc-600">
                      <div>{b.protocolOverride || `默认(${channel.protocol})`}</div>
                      {b.endpointOverride && (
                        <div className="font-mono text-[11px] text-zinc-500 truncate max-w-[160px]" title={b.endpointOverride}>
                          {b.endpointOverride}
                        </div>
                      )}
                    </td>
                    <td className="px-3 py-2.5 text-zinc-700 tabular-nums">
                      {b.unitCostOverrideMicros > 0 || b.unitCostOutOverrideMicros > 0 ? (
                        <div>
                          <div>
                            {b.modality === 'multimodal' || b.unitCostOutOverrideMicros > 0
                              ? `入 ${fmtCost(b.unitCostOverrideMicros)}`
                              : fmtCost(b.unitCostOverrideMicros)}
                          </div>
                          {(b.modality === 'multimodal' || b.unitCostOutOverrideMicros > 0) &&
                            b.unitCostOutOverrideMicros > 0 && (
                              <div className="text-[10px] text-zinc-500">
                                出 {fmtCost(b.unitCostOutOverrideMicros)}
                              </div>
                            )}
                        </div>
                      ) : (
                        <span className="text-zinc-400">沿用基准</span>
                      )}
                    </td>
                    <td className="px-3 py-2.5">
                      <AdminBadge
                        tone={badge.tone}
                        title={b.lastProbeError || formatAdminDateTime(b.lastProbeAt)}
                      >
                        {badge.text}
                      </AdminBadge>
                      {b.lastProbeAt && (
                        <div className="text-[11px] text-zinc-400 tabular-nums mt-0.5">
                          {formatAdminDateTime(b.lastProbeAt)}
                        </div>
                      )}
                      {b.lastProbeError && (
                        <p className="text-[10px] text-red-600 mt-0.5 max-w-[220px] truncate" title={b.lastProbeError}>
                          {b.lastProbeError}
                        </p>
                      )}
                    </td>
                    <td className="px-3 py-2.5">
                      <button type="button" onClick={() => void handleToggleBinding(b)}>
                        <AdminBadge tone={b.enabled ? 'success' : 'neutral'}>
                          {b.enabled ? '已启用' : '已停用'}
                        </AdminBadge>
                      </button>
                    </td>
                    <td className="px-3.5 py-2.5 text-right space-x-1.5 whitespace-nowrap">
                      <button type="button" onClick={() => loadBindingIntoForm(b)} className={ADMIN_BTN_SM}>
                        编辑
                      </button>
                      {b.verifiedStatus !== 'passed' && (
                        <button
                          type="button"
                          onClick={() => void handleToggleBypass(b)}
                          disabled={togglingBypassId === b.id}
                          className={ADMIN_BTN_SM}
                        >
                          {togglingBypassId === b.id
                            ? '更新中…'
                            : b.verifiedStatus === 'bypassed'
                              ? '取消豁免'
                              : '跳过验证'}
                        </button>
                      )}
                      <button
                        type="button"
                        onClick={() => void handleVerifyOne(b.id)}
                        disabled={verifyingBindingId === b.id}
                        className={ADMIN_BTN_SM}
                      >
                        <Activity aria-hidden="true" className="w-3 h-3 text-zinc-700" />
                        {verifyingBindingId === b.id ? '探活中…' : '真实探活'}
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
  );
}
