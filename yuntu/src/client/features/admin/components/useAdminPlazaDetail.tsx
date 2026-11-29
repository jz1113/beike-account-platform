import type { ModelPricingMatrixItem, PricingSetting } from '@shared/contracts/admin';
import { useEffect, useState } from 'react';
import { updateModelPricing } from '../api/adminClient';
import { getPlazaModelProfile, modalityEndpointHint, type PlazaCatalogEntry, unitSuffixLabel } from '../model/plazaCatalog';
import { computeDraftSellCny, computeLiveMarginPct } from '../model/pricingCatalogOrder';

export interface Props {
  entry: PlazaCatalogEntry;
  setting: PricingSetting | null;
  onBack: () => void;
  onJumpChannels: () => void;
  onRefresh: () => Promise<void>;
}

interface ModelPriceDraft {
  enabled: boolean;
  billing: 'token' | 'unit';
  unit: string;
  pricePoints: string;
  priceInPoints: string;
  priceOutPoints: string;
}

function buildPriceDraft(
  item: Pick<
    ModelPricingMatrixItem,
    'enabled' | 'billing' | 'unit' | 'pricePoints' | 'priceInPoints' | 'priceOutPoints'
  >,
): ModelPriceDraft {
  return {
    enabled: item.enabled,
    billing: item.billing === 'token' ? 'token' : 'unit',
    unit: item.unit || 'request',
    pricePoints: item.pricePoints > 0 ? String(item.pricePoints) : '',
    priceInPoints: item.priceInPoints > 0 ? String(item.priceInPoints) : '',
    priceOutPoints: item.priceOutPoints > 0 ? String(item.priceOutPoints) : '',
  };
}

export function useAdminPlazaDetail({ entry, setting, onBack, onJumpChannels, onRefresh }: Props) {
  const [detailTab, setDetailTab] = useState<'pricing' | 'metadata' | 'api'>('pricing');
  const [codeLang, setCodeLang] = useState<'curl' | 'json'>('curl');
  const [copiedTarget, setCopiedTarget] = useState<'id' | 'endpoint' | 'code' | null>(null);
  const [notice, setNotice] = useState<{ ok: boolean; text: string } | null>(null);
  const [savingPrice, setSavingPrice] = useState(false);

  const { item, vendorId, vendorName, isArchived } = entry;
  const {
    modelId: itemModelId,
    enabled: itemEnabled,
    billing: itemBilling,
    unit: itemUnit,
    pricePoints: itemPricePoints,
    priceInPoints: itemPriceInPoints,
    priceOutPoints: itemPriceOutPoints,
  } = item;
  const [draft, setDraft] = useState<ModelPriceDraft>(() =>
    buildPriceDraft({
      enabled: itemEnabled,
      billing: itemBilling,
      unit: itemUnit,
      pricePoints: itemPricePoints,
      priceInPoints: itemPriceInPoints,
      priceOutPoints: itemPriceOutPoints,
    }),
  );

  useEffect(() => {
    setDraft(
      buildPriceDraft({
        enabled: itemEnabled,
        billing: itemBilling,
        unit: itemUnit,
        pricePoints: itemPricePoints,
        priceInPoints: itemPriceInPoints,
        priceOutPoints: itemPriceOutPoints,
      }),
    );
  }, [
    itemModelId,
    itemEnabled,
    itemBilling,
    itemUnit,
    itemPricePoints,
    itemPriceInPoints,
    itemPriceOutPoints,
  ]);

  const rate = setting?.pointsPerYuan && setting.pointsPerYuan > 0 ? setting.pointsPerYuan : 10;
  const minMarginPct = (setting?.minMarginBp || 2000) / 100;
  const isToken = draft.billing === 'token';
  const unitTag = unitSuffixLabel(draft.unit || item.unit);
  const profile = getPlazaModelProfile(item);
  const supportedInputs = profile.inputCaps.filter((cap) => cap.supported);
  const supportedOutputs = profile.outputCaps.filter((cap) => cap.supported);
  const endpoint = modalityEndpointHint(item);

  const baseline = buildPriceDraft(item);
  const isPriceDirty =
    draft.enabled !== baseline.enabled ||
    draft.billing !== baseline.billing ||
    draft.unit !== baseline.unit ||
    draft.pricePoints !== baseline.pricePoints ||
    draft.priceInPoints !== baseline.priceInPoints ||
    draft.priceOutPoints !== baseline.priceOutPoints;

  const previewItem: ModelPricingMatrixItem = { ...item, billing: draft.billing };
  const previewSellCny = computeDraftSellCny(previewItem, draft, rate);
  const previewMarginPct = computeLiveMarginPct(previewSellCny, item.avgCostCnyYuan);

  const handleCopy = async (target: 'id' | 'endpoint' | 'code', text: string) => {
    try {
      await navigator.clipboard.writeText(text);
      setCopiedTarget(target);
      window.setTimeout(() => setCopiedTarget((cur) => (cur === target ? null : cur)), 1800);
    } catch {
      /* 浏览器剪贴板受限时静默忽略 */
    }
  };

  const handleToggleVideoBilling = (target: 'token' | 'unit') => {
    if (draft.billing === target) return;
    if (target === 'token') {
      const fallbackPts = Number(draft.pricePoints) > 0 ? draft.pricePoints : '';
      setDraft((prev) => ({
        ...prev,
        billing: 'token',
        unit: 'million_tokens',
        priceInPoints: prev.priceInPoints || fallbackPts,
        priceOutPoints: prev.priceOutPoints || fallbackPts,
      }));
      return;
    }
    setDraft((prev) => ({
      ...prev,
      billing: 'unit',
      unit: 'second',
      pricePoints: prev.pricePoints || prev.priceOutPoints || prev.priceInPoints || '',
    }));
  };

  const handleApplySuggested = () => {
    if (isToken) {
      if (item.suggestedInPoints <= 0 && item.suggestedOutPoints <= 0) return;
      setDraft((prev) => ({
        ...prev,
        priceInPoints: item.suggestedInPoints > 0 ? item.suggestedInPoints.toFixed(2) : prev.priceInPoints,
        priceOutPoints: item.suggestedOutPoints > 0 ? item.suggestedOutPoints.toFixed(2) : prev.priceOutPoints,
      }));
      return;
    }
    if (item.suggestedPoints <= 0) return;
    setDraft((prev) => ({
      ...prev,
      pricePoints: String(Math.ceil(item.suggestedPoints)),
    }));
  };

  const handleSaveModelPricing = async () => {
    const pIn = Number(draft.priceInPoints) || 0;
    const pOut = Number(draft.priceOutPoints) || 0;
    const pUnit = Math.round(Number(draft.pricePoints) || 0);
    if ((isToken && (pIn < 0 || pOut < 0)) || (!isToken && pUnit < 0)) {
      setNotice({ ok: false, text: '平台售价积分不能为负数。' });
      return;
    }

    setSavingPrice(true);
    setNotice(null);
    try {
      await updateModelPricing(item.modelId, {
        modality: item.modality,
        billing: draft.billing,
        unit: draft.unit,
        pricePoints: isToken ? pOut || pIn : pUnit,
        priceInPoints: isToken ? pIn : 0,
        priceOutPoints: isToken ? pOut : 0,
        enabled: draft.enabled,
      });
      setNotice({ ok: true, text: `已保存「${item.modelId}」平台对外售价与计费配置。` });
      await onRefresh();
    } catch (err: unknown) {
      setNotice({
        ok: false,
        text: err instanceof Error ? err.message : `保存「${item.modelId}」售价失败`,
      });
    } finally {
      setSavingPrice(false);
    }
  };

  const breakdownKey = [
    item.modelId,
    item.billing,
    item.officialCostCurrency,
    item.officialCostYuan,
    item.officialCostOutYuan,
    item.pricePoints,
    item.priceInPoints,
    item.priceOutPoints,
    ...item.channelMargins.map(
      (c) => `${c.channelId}:${c.unitCostCurrency}:${c.unitCostOverrideMicros}:${c.unitCostOutOverrideMicros}`,
    ),
  ].join('|');

  const sampleJson = JSON.stringify(endpoint.sampleBody, null, 2);
  const streamFlags = endpoint.streamsEvents ? ' --no-buffer --cookie "beike_user_session=${BEIKE_USER_SESSION}"' : '';
  const curlExample = `curl${streamFlags} -X ${endpoint.method} "\${BASE_URL}${endpoint.path}" \\\n  -H "Content-Type: application/json" \\\n  -d '${JSON.stringify(endpoint.sampleBody)}'`;

  const hasSuggestedPrice = isToken
    ? item.suggestedInPoints > 0 || item.suggestedOutPoints > 0
    : item.suggestedPoints > 0;

  return {
    onBack, vendorName, item, handleCopy, copiedTarget, onJumpChannels, notice,
    setNotice, vendorId, profile, isArchived, draft, supportedInputs, supportedOutputs,
    rate, handleToggleVideoBilling, isToken, setDraft, unitTag, previewMarginPct, minMarginPct,
    hasSuggestedPrice, handleApplySuggested, handleSaveModelPricing, isPriceDirty, savingPrice, setDetailTab, detailTab,
    breakdownKey, setting, onRefresh, endpoint, setCodeLang, codeLang, curlExample,
    sampleJson,
  };
}
