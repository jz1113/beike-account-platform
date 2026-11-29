import type { CostAveragingMode, ModelPricingMatrixItem, PricingSetting, RelayChannelRecord } from '@shared/contracts/admin';
import { type FormEvent, useEffect, useMemo, useState } from 'react';
import { VENDOR_PRIORITY } from '@shared/domain/models/modelSorting';
import { autoRaisePricing, updatePricingSetting } from '../api/adminClient';
import { buildPlazaCatalogEntries, groupPlazaEntriesByVendor } from '../model/plazaCatalog';
import { isMainstreamPricingModel, type PricingModalityId } from '../model/pricingCatalogOrder';

export interface Props {
  setting: PricingSetting | null;
  models: ModelPricingMatrixItem[];
  channels?: RelayChannelRecord[];
  loading: boolean;
  onRefresh: () => Promise<void>;
  onJumpChannels: () => void;
}

export function useAdminPlaza({ setting, models, channels = [], loading, onRefresh, onJumpChannels }: Props) {
  const [modality, setModality] = useState<'all' | PricingModalityId>('all');
  const [vendor, setVendor] = useState<string>('all');
  const [onlyBound, setOnlyBound] = useState(false);
  const [includeArchived, setIncludeArchived] = useState(false);
  const [search, setSearch] = useState('');
  const [priceUnit, setPriceUnit] = useState<'points' | 'cny'>('points');
  const [selectedModelId, setSelectedModelId] = useState<string | null>(null);

  const [showGlobalRules, setShowGlobalRules] = useState(false);
  const [showImportModal, setShowImportModal] = useState(false);
  const [showAddModal, setShowAddModal] = useState(false);
  const [savingGlobal, setSavingGlobal] = useState(false);
  const [autoRaising, setAutoRaising] = useState(false);
  const [notice, setNotice] = useState<{ ok: boolean; text: string } | null>(null);

  const [pointsPerYuanInput, setPointsPerYuanInput] = useState('10');
  const [usdRateInput, setUsdRateInput] = useState('7.2');
  const [minMarginPctInput, setMinMarginPctInput] = useState('20');
  const [strategyInput, setStrategyInput] = useState<'cost_first' | 'priority_first'>('cost_first');
  const [averagingModeInput, setAveragingModeInput] = useState<CostAveragingMode>('weighted');
  const [lowBalanceYuanInput, setLowBalanceYuanInput] = useState('50');

  useEffect(() => {
    if (!setting) return;
    setPointsPerYuanInput(String(setting.pointsPerYuan));
    setUsdRateInput(String(setting.usdToCnyRate));
    setMinMarginPctInput(String(setting.minMarginBp / 100));
    setStrategyInput(setting.strategy === 'priority_first' ? 'priority_first' : 'cost_first');
    setAveragingModeInput((setting.costAveragingMode || 'weighted') as CostAveragingMode);
    setLowBalanceYuanInput(String((setting.lowBalanceCents || 5000) / 100));
  }, [setting]);

  const pointsPerYuan = setting?.pointsPerYuan && setting.pointsPerYuan > 0 ? setting.pointsPerYuan : 10;
  const usdRate = setting?.usdToCnyRate || 7.2;
  const minMarginPct = (setting?.minMarginBp || 2000) / 100;

  const archivedCount = useMemo(
    () => models.filter((m) => !isMainstreamPricingModel(m)).length,
    [models],
  );

  const catalogModels = useMemo(
    () => buildPlazaCatalogEntries(models, includeArchived),
    [models, includeArchived],
  );

  const boundTotalCount = useMemo(
    () => catalogModels.filter((row) => row.item.boundChannelCount > 0).length,
    [catalogModels],
  );

  const modalityCounts = useMemo(() => {
    const c: Record<'all' | PricingModalityId, number> = { all: 0, multimodal: 0, image: 0, video: 0, voice: 0 };
    for (const row of catalogModels) {
      if (onlyBound && row.item.boundChannelCount === 0) continue;
      c.all += 1;
      c[row.modality] += 1;
    }
    return c;
  }, [catalogModels, onlyBound]);

  const vendorCounts = useMemo(() => {
    const map = new Map<string, { vendorId: string; vendorName: string; count: number }>();
    for (const row of catalogModels) {
      if (onlyBound && row.item.boundChannelCount === 0) continue;
      if (modality !== 'all' && row.modality !== modality) continue;
      const prev = map.get(row.vendorId);
      if (prev) prev.count += 1;
      else map.set(row.vendorId, { vendorId: row.vendorId, vendorName: row.vendorName, count: 1 });
    }
    return Array.from(map.values()).sort((a, b) => {
      const ia = VENDOR_PRIORITY.indexOf(a.vendorId);
      const ib = VENDOR_PRIORITY.indexOf(b.vendorId);
      const ea = ia >= 0 ? ia : 999;
      const eb = ib >= 0 ? ib : 999;
      if (ea !== eb) return ea - eb;
      return b.count - a.count;
    });
  }, [catalogModels, onlyBound, modality]);

  const filtered = useMemo(() => {
    const q = search.trim().toLowerCase();
    return catalogModels.filter(({ item, modality: mod, vendorId: vId, vendorName }) => {
      if (onlyBound && item.boundChannelCount === 0) return false;
      if (modality !== 'all' && mod !== modality) return false;
      if (vendor !== 'all' && vId !== vendor) return false;
      if (q) {
        return (
          item.modelId.toLowerCase().includes(q) ||
          item.name.toLowerCase().includes(q) ||
          vendorName.toLowerCase().includes(q) ||
          vId.toLowerCase().includes(q)
        );
      }
      return true;
    });
  }, [catalogModels, onlyBound, modality, vendor, search]);

  const vendorGroups = useMemo(() => groupPlazaEntriesByVendor(filtered), [filtered]);
  const filteredBoundCount = useMemo(
    () => filtered.filter((e) => e.item.boundChannelCount > 0).length,
    [filtered],
  );

  const selected = useMemo(
    () => (selectedModelId ? catalogModels.find((m) => m.item.modelId === selectedModelId) ?? null : null),
    [catalogModels, selectedModelId],
  );

  const handleSaveGlobalRules = async (event: FormEvent) => {
    event.preventDefault();
    const pts = Math.round(Number(pointsPerYuanInput) || 0);
    const usd = Number(usdRateInput) || 0;
    const minBp = Math.round((Number(minMarginPctInput) || 0) * 100);
    const lowCents = Math.round((Number(lowBalanceYuanInput) || 0) * 100);
    if (pts <= 0 || usd <= 0) {
      setNotice({ ok: false, text: '积分折算倍率与 USD 汇率必须大于 0。' });
      return;
    }
    setSavingGlobal(true);
    setNotice(null);
    try {
      await updatePricingSetting({
        pointsPerYuan: pts,
        usdToCnyRate: usd,
        minMarginBp: minBp,
        strategy: strategyInput,
        costAveragingMode: averagingModeInput,
        lowBalanceCents: lowCents,
      });
      setNotice({ ok: true, text: '全局计费倍率与最低毛利规则已更新。' });
      setShowGlobalRules(false);
      await onRefresh();
    } catch (err) {
      setNotice({ ok: false, text: err instanceof Error ? err.message : '保存全局规则失败' });
    } finally {
      setSavingGlobal(false);
    }
  };

  const handleAutoRaise = async () => {
    setAutoRaising(true);
    setNotice(null);
    try {
      const res = await autoRaisePricing();
      setNotice({
        ok: true,
        text: `已按最低毛利红线校准完成，本次共调整 ${res.updatedCount} 个模型售价。`,
      });
      await onRefresh();
    } catch (err) {
      setNotice({ ok: false, text: err instanceof Error ? err.message : '按毛利校准失败' });
    } finally {
      setAutoRaising(false);
    }
  };

  return {
    selected, setting, setSelectedModelId, onJumpChannels, onRefresh, modality, vendor,
    vendorCounts, search, notice, setNotice, showGlobalRules, pointsPerYuan, usdRate,
    minMarginPct, pointsPerYuanInput, usdRateInput, minMarginPctInput, strategyInput, averagingModeInput, lowBalanceYuanInput,
    savingGlobal, setPointsPerYuanInput, setUsdRateInput, setMinMarginPctInput, setStrategyInput, setAveragingModeInput, setLowBalanceYuanInput,
    handleSaveGlobalRules, onlyBound, includeArchived, archivedCount, boundTotalCount, modalityCounts, setModality,
    setVendor, setOnlyBound, setIncludeArchived, filtered, filteredBoundCount, setSearch, setPriceUnit,
    priceUnit, setShowImportModal, loading, setShowAddModal, setShowGlobalRules, handleAutoRaise, autoRaising,
    vendorGroups, showImportModal, channels, showAddModal,
  };
}
