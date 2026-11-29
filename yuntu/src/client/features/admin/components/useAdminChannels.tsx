import type { ModelPricingMatrixItem, RelayChannelRecord, UpsertChannelInput } from '@shared/contracts/admin';
import { useMemo, useRef, useState, type FormEvent } from 'react';
import { isSandAIBase } from '@shared/domain/media/videoChannels';
import { APPROVED_MODELS, type ModelCapability } from '@shared/domain/models/modelCatalog';
import { DEFAULT_MODALITY_MODELS } from '@shared/domain/models/modalityDefaults';
import {
  createAdminChannel,
  syncAdminChannelBalance,
  updateAdminChannel,
  upsertChannelBinding,
  verifyAllChannelBindings,
} from '../api/adminClient';
import type { ChannelFormBalanceMode, ChannelFormState } from './AdminChannelAccountingSection';
import { type ChannelsDistributionSummary } from './AdminChannelsDistributionBar';

export interface Props {
  channels: RelayChannelRecord[];
  catalogModels?: ModelPricingMatrixItem[];
  usdToCnyRate?: number;
  loading: boolean;
  onRefresh: () => Promise<void>;
}

function inferNativeProtocol(modelId: string): string {
  const id = modelId.trim().toLowerCase();
  if (id.startsWith('claude-')) return 'anthropic';
  if (id.startsWith('gemini-')) return 'gemini';
  if (id.startsWith('veo')) return 'veo';
  if (id.startsWith('kling-')) return 'kling';
  if (id.startsWith('vidu')) return 'vidu';
  if (id.includes('seedance')) return 'seedance';
  if (id === 'magi-2') return 'sandai';
  if (id.startsWith('minimax')) return 'minimax';
  return '';
}

function emptyChannelForm(): ChannelFormState {
  return {
    name: '',
    protocol: 'openai',
    billingCurrency: 'CNY',
    quotaPerUsd: '500000',
    customFxRate: '',
    baseUrl: '',
    apiKeysText: '',
    costFactor: '1',
    priority: '100',
    weight: '100',
    status: 'enabled',
    balanceQueryMode: 'none',
    balanceInput: '',
    balanceDirty: false,
    upstreamUserId: '',
    systemToken: '',
    clearSystemToken: false,
  };
}

function normalizeChannelBalanceMode(ch: RelayChannelRecord): ChannelFormBalanceMode {
  const mode = ch.balanceQueryMode;
  if (mode === 'user_self' || mode === 'token_quota' || mode === 'auto') {
    return 'user_self';
  }
  return 'none';
}

function channelOrigin(address: string) {
  try {
    return new URL(address).origin;
  } catch {
    return '';
  }
}

export function useAdminChannels({ channels, catalogModels = [], usdToCnyRate = 7.25, loading, onRefresh }: Props) {
  const [notice, setNotice] = useState<{ ok: boolean; text: string } | null>(null);
  const [editingChannel, setEditingChannel] = useState<RelayChannelRecord | null>(null);
  const [showForm, setShowForm] = useState(false);
  const [form, setForm] = useState<ChannelFormState>(emptyChannelForm);
  const [saving, setSaving] = useState(false);
  const formSession = useRef(0);
  const visibleSession = formSession.current;
  const originChanged = Boolean(editingChannel && channelOrigin(editingChannel.baseUrl) !== channelOrigin(form.baseUrl));
  const missingReplacement = originChanged && (!form.apiKeysText.split(/[\n,]+/).some(key => key.trim())
    || Boolean(editingChannel?.hasSystemToken && !form.systemToken.trim() && !form.clearSystemToken));

  const closeForm = () => {
    formSession.current++;
    setShowForm(false);
    setForm(emptyChannelForm());
    setEditingChannel(null);
  };

  const changeForm = (next: ChannelFormState) => {
    const previousOrigin = channelOrigin(form.baseUrl);
    if (previousOrigin && previousOrigin !== channelOrigin(next.baseUrl)) {
      setForm({ ...next, apiKeysText: '', systemToken: '', clearSystemToken: false });
      return;
    }
    setForm(next);
  };

  const handleRecharged = (updated: RelayChannelRecord) => {
    if (formSession.current === visibleSession) {
      setEditingChannel(updated);
      setForm(current => ({
        ...current, balanceDirty: false,
        balanceInput: current.billingCurrency === 'CNY' ? (updated.balanceCnyCents / 100).toFixed(2) : String(updated.balanceRaw),
      }));
    }
    void onRefresh();
  };

  const [quickBindCaps, setQuickBindCaps] = useState<Record<ModelCapability | 'voice', boolean>>({
    multimodal: true,
    image: false,
    video: false,
    voice: false,
  });
  const [quickBindNativeProto, setQuickBindNativeProto] = useState(false);

  const [bindingsModalChannelId, setBindingsModalChannelId] = useState<string | null>(null);
  const [verifyingChannelId, setVerifyingChannelId] = useState<string | null>(null);
  const [syncingChannelId, setSyncingChannelId] = useState<string | null>(null);
  const [togglingChannelId, setTogglingChannelId] = useState<string | null>(null);
  const [copiedUrlId, setCopiedUrlId] = useState<string | null>(null);
  const [syncingAll, setSyncingAll] = useState(false);

  const [statusTab, setStatusTab] = useState<'all' | 'enabled' | 'disabled'>('all');
  const [search, setSearch] = useState('');
  const [page, setPage] = useState(1);
  const [pageSize, setPageSize] = useState(25);

  const bindingsModalChannel = useMemo(
    () => channels.find((c) => c.id === bindingsModalChannelId) ?? null,
    [channels, bindingsModalChannelId],
  );

  const summary = useMemo<ChannelsDistributionSummary>(() => {
    let enabled = 0;
    let disabled = 0;
    let totalBalanceCents = 0;
    let autoSyncCount = 0;
    let totalBindings = 0;
    let totalPassed = 0;

    for (const ch of channels) {
      if (ch.status === 'enabled') enabled += 1;
      else disabled += 1;
      if (ch.balanceQueryMode !== 'usage_only') {
        totalBalanceCents += ch.balanceCnyCents || 0;
      }
      if (
        ch.balanceQueryMode === 'token_quota' ||
        ch.balanceQueryMode === 'user_self' ||
        ch.balanceQueryMode === 'auto'
      ) {
        autoSyncCount += 1;
      }
      const bindings = ch.bindings ?? [];
      totalBindings += bindings.length;
      totalPassed += bindings.filter((b) => b.verifiedStatus === 'passed' || b.verifiedStatus === 'bypassed').length;
    }

    return {
      all: channels.length,
      enabled,
      disabled,
      totalBalanceYuan: totalBalanceCents / 100,
      autoSyncCount,
      totalBindings,
      totalPassed,
    };
  }, [channels]);

  const filtered = useMemo(() => {
    const q = search.trim().toLowerCase();
    return channels.filter((c) => {
      if (statusTab !== 'all' && c.status !== statusTab) return false;
      if (q) {
        return c.name.toLowerCase().includes(q) || c.baseUrl.toLowerCase().includes(q);
      }
      return true;
    });
  }, [channels, statusTab, search]);

  const hasActiveFilter = statusTab !== 'all' || search.trim() !== '';
  const totalPages = Math.max(1, Math.ceil(filtered.length / pageSize));
  const safePage = Math.min(page, totalPages);
  const paged = filtered.slice((safePage - 1) * pageSize, safePage * pageSize);

  const openCreate = () => {
    setEditingChannel(null);
    setForm(emptyChannelForm());
    setQuickBindCaps({ multimodal: true, image: false, video: false, voice: false });
    setQuickBindNativeProto(false);
    setShowForm(true);
    setNotice(null);
  };

  const openEdit = (ch: RelayChannelRecord) => {
    setEditingChannel(ch);
    const currency = (ch.billingCurrency || 'CNY').toUpperCase();
    const rate =
      Number(ch.customFxRate) > 0 ? Number(ch.customFxRate) : usdToCnyRate > 0 ? usdToCnyRate : 7.25;
    const initialBalanceInput =
      currency === 'CNY'
        ? (ch.balanceCnyCents / 100).toFixed(2)
        : ch.balanceRaw > 0
          ? String(ch.balanceRaw)
          : ch.balanceCnyCents > 0
            ? (ch.balanceCnyCents / 100 / rate).toFixed(4)
            : '0';
    setForm({
      name: ch.name,
      protocol: ch.protocol || 'openai',
      billingCurrency: ch.billingCurrency || 'CNY',
      quotaPerUsd: String(ch.quotaPerUsd || 500000),
      customFxRate: ch.customFxRate || '',
      baseUrl: ch.baseUrl,
      apiKeysText: '',
      costFactor: String(ch.costFactor || 1),
      priority: String(ch.priority || 100),
      weight: String(ch.weight || 100),
      status: ch.status === 'disabled' ? 'disabled' : 'enabled',
      balanceQueryMode: normalizeChannelBalanceMode(ch),
      balanceInput: initialBalanceInput,
      balanceDirty: false,
      upstreamUserId: ch.upstreamUserId || '',
      systemToken: '',
      clearSystemToken: false,
    });
    setShowForm(true);
    setNotice(null);
  };

  const handleSaveChannel = async (event: FormEvent) => {
    event.preventDefault();
    if (saving || missingReplacement) return;
    const session = formSession.current;
    const keys = form.apiKeysText
      .split(/[\n,]+/)
      .map((item) => item.trim())
      .filter(Boolean);
    if (!editingChannel && keys.length === 0) {
      setNotice({ ok: false, text: '新增渠道至少填写 1 把上游 API Key' });
      return;
    }
    const parsedQuota = Math.round(Number(form.quotaPerUsd.trim()));
    const payload: UpsertChannelInput = {
      name: form.name.trim(),
      protocol: form.protocol,
      billingCurrency: form.billingCurrency,
      quotaPerUsd: Number.isFinite(parsedQuota) && parsedQuota > 0 ? parsedQuota : 500000,
      customFxRate: form.customFxRate.trim(),
      baseUrl: form.baseUrl.trim(),
      ...(keys.length > 0 ? { apiKeys: keys } : {}),
      costFactor: Number(form.costFactor) || 1,
      balanceQueryMode: form.balanceQueryMode,
      upstreamUserId: form.upstreamUserId.trim(),
      ...(form.systemToken.trim() ? { systemToken: form.systemToken.trim() } : {}),
      ...(form.clearSystemToken ? { clearSystemToken: true } : {}),
      priority: Number(form.priority) || 100,
      weight: Number(form.weight) || 100,
      status: form.status,
    };

    if (
      form.balanceQueryMode === 'none' &&
      ((!editingChannel && form.balanceInput.trim() !== '') || (editingChannel && form.balanceDirty))
    ) {
      const rawStr = form.balanceInput.trim();
      const parsedBalance = rawStr === '' ? 0 : Number(rawStr);
      if (!Number.isFinite(parsedBalance) || parsedBalance < 0) {
        setNotice({ ok: false, text: '请输入大于等于 0 的有效余额数值' });
        return;
      }
      const effectiveRate =
        Number(form.customFxRate.trim()) > 0
          ? Number(form.customFxRate.trim())
          : usdToCnyRate > 0
            ? usdToCnyRate
            : 7.25;
      payload.balanceRaw = Number(parsedBalance.toFixed(4));
      payload.balanceCnyCents =
        form.billingCurrency === 'CNY'
          ? Math.round(parsedBalance * 100)
          : Math.round(parsedBalance * effectiveRate * 100);
    }

    setSaving(true);
    setNotice(null);
    try {
      const saved = editingChannel
        ? await updateAdminChannel(editingChannel.id, payload)
        : await createAdminChannel(payload);
      if (formSession.current === session) closeForm();
      let baseText = `渠道「${saved.name}」参数与记账方式已保存更新`;
      if (!editingChannel) {
        const activeCatalog = catalogModels.filter((m) => !m.archived && m.enabled !== false);
        const targets =
          activeCatalog.length > 0
            ? activeCatalog
                .filter((m) => {
                  const cap = (
                    m.modality === 'image' || m.modality === 'video' || m.modality === 'voice'
                      ? m.modality
                      : 'multimodal'
                  ) as ModelCapability | 'voice';
                  return quickBindCaps[cap];
                })
                .map((m) => ({
                  id: m.modelId,
                  modality:
                    m.modality === 'image' || m.modality === 'video' || m.modality === 'voice'
                      ? m.modality
                      : 'multimodal',
                }))
            : [
                ...APPROVED_MODELS.filter((m) => quickBindCaps[m.capability]).map((m) => ({
                  id: m.id,
                  modality: m.capability as string,
                })),
                ...(quickBindCaps.voice
                  ? DEFAULT_MODALITY_MODELS.voice.map((m) => ({ id: m.modelId, modality: 'voice' }))
                  : []),
              ];
        let boundCount = 0;
        const sand = isSandAIBase(saved.baseUrl);
        for (const model of targets.filter(item => (item.id === 'magi-2') === sand)) {
          try {
            await upsertChannelBinding(saved.id, {
              canonicalModelId: model.id,
              upstreamModelId: model.id,
              modality: model.modality,
              protocolOverride: quickBindNativeProto ? inferNativeProtocol(model.id) : '',
              enabled: true,
            });
            boundCount += 1;
          } catch {
            /* 单条绑定异常不阻塞渠道创建 */
          }
        }
        let probeSummary = '';
        if (boundCount > 0) {
          try {
            const probeRes = await verifyAllChannelBindings(saved.id);
            probeSummary =
              probeRes.passed < boundCount
                ? `并探活通过 ${probeRes.passed} 个（其余可在「绑定模型」中跳过验证放行）`
                : `并全部探活通过`;
          } catch {
            probeSummary = '（请点击「绑定模型」完成探活或跳过验证放行）';
          }
        }
        baseText =
          boundCount > 0
            ? `渠道「${saved.name}」已创建，自动绑定 ${boundCount} 个模型${probeSummary}`
            : `渠道「${saved.name}」已创建`;
      }

      if (saved.balanceQueryMode === 'user_self') {
        try {
          const syncRes = await syncAdminChannelBalance(saved.id);
          if (syncRes.unlimitedToken) {
            baseText += '（已识别为无限额度令牌）';
          } else if (syncRes.message) {
            baseText += ` · ${syncRes.message}`;
          }
        } catch (syncErr: unknown) {
          baseText += `（自动查额暂未通：${syncErr instanceof Error ? syncErr.message : '请检查密钥或地址'}）`;
        }
      }

      setNotice({ ok: true, text: baseText });
      await onRefresh();
    } catch (err: unknown) {
      setNotice({ ok: false, text: err instanceof Error ? err.message : '保存算力渠道失败' });
    } finally {
      setSaving(false);
    }
  };

  const handleSyncOne = async (ch: RelayChannelRecord) => {
    setSyncingChannelId(ch.id);
    setNotice(null);
    try {
      const res = await syncAdminChannelBalance(ch.id);
      if (res.unlimitedToken) {
        const usedTip =
          res.usedCnyYuan && res.usedCnyYuan > 0 ? `，上游累计已用约 ¥${res.usedCnyYuan.toFixed(2)}` : '';
        setNotice({
          ok: true,
          text: `渠道「${ch.name}」为无限额度令牌${usedTip}（已保留现有账面余额）。`,
        });
      } else {
        setNotice({
          ok: true,
          text: `已同步渠道「${ch.name}」上游剩余额度：¥${(res.channel.balanceCnyCents / 100).toFixed(2)}`,
        });
      }
      await onRefresh();
    } catch (err: unknown) {
      setNotice({ ok: false, text: err instanceof Error ? err.message : '同步上游额度失败' });
      await onRefresh();
    } finally {
      setSyncingChannelId(null);
    }
  };

  return {
    setSyncingAll, setNotice, onRefresh, setVerifyingChannelId, setTogglingChannelId, setCopiedUrlId, syncingAll,
    loading, openCreate, summary, statusTab, setStatusTab, setPage, search,
    setSearch, hasActiveFilter, filtered, notice, paged, safePage, pageSize,
    totalPages, syncingChannelId, togglingChannelId, copiedUrlId, handleSyncOne, openEdit, setBindingsModalChannelId,
    setPageSize, showForm, editingChannel, form, saving, usdToCnyRate, quickBindCaps,
    quickBindNativeProto, catalogModels, changeForm, setQuickBindCaps, setQuickBindNativeProto, handleRecharged, closeForm,
    originChanged, missingReplacement,
    handleSaveChannel, bindingsModalChannel, verifyingChannelId,
  };
}
