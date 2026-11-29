import type { DiscoveredChannelModel, RelayChannelRecord } from '@shared/contracts/admin';
import { useEffect, useId, useMemo, useState } from 'react';
import { CheckCheck, Download, Loader2, RefreshCw, Search, X } from 'lucide-react';
import { ModelIcon } from '@client/shared/ui/ModelIcons';
import { getVendorDisplayName, inferVendorId } from '@shared/domain/models/modelSorting';
import { discoverAdminChannelModels, importAdminChannelModels } from '../api/adminClient';
import {
  ADMIN_BTN_PRIMARY,
  ADMIN_BTN_SECONDARY,
  ADMIN_INPUT_CLASS,
  AdminBadge,
  AdminModal,
  AdminNoticeBanner,
  AdminSelect,
} from './adminUi';

interface Props {
  open: boolean;
  channels: RelayChannelRecord[];
  onClose: () => void;
  onImported: (message: string) => Promise<void>;
}

const MODALITY_OPTIONS = [
  { value: 'multimodal', label: '对话/多模态' },
  { value: 'image', label: '绘图生成' },
  { value: 'video', label: '视频生成' },
  { value: 'voice', label: '音频合成' },
] as const;

function billingAndUnitForModality(modality: string): { billing: string; unit: string } {
  switch (modality) {
    case 'image':
      return { billing: 'unit', unit: 'image' };
    case 'video':
      return { billing: 'unit', unit: 'second' };
    case 'voice':
      return { billing: 'unit', unit: 'request' };
    default:
      return { billing: 'token', unit: 'million_tokens' };
  }
}

/** 从算力渠道实时拉取模型并按模态分类筛选后批量导入「模型广场」。 */
export function AdminPlazaImportModal({ open, channels, onClose, onImported }: Props) {
  const [channelId, setChannelId] = useState('');
  const [loading, setLoading] = useState(false);
  const [importing, setImporting] = useState(false);
  const [notice, setNotice] = useState<{ ok: boolean; text: string } | null>(null);
  const [models, setModels] = useState<DiscoveredChannelModel[]>([]);
  const [modalityMap, setModalityMap] = useState<Record<string, string>>({});
  const [selectedIds, setSelectedIds] = useState<Set<string>>(() => new Set());
  const [modalityFilter, setModalityFilter] = useState<'all' | 'multimodal' | 'image' | 'video' | 'voice'>('all');
  const [onlyNew, setOnlyNew] = useState(true);
  const [bindChannel, setBindChannel] = useState(true);
  const [autoApprove, setAutoApprove] = useState(true);
  const [search, setSearch] = useState('');
  const bindCheckboxId = useId();
  const approveCheckboxId = useId();

  useEffect(() => {
    if (!open) return;
    setNotice(null);
    setModels([]);
    setSelectedIds(new Set());
    setModalityMap({});
    setSearch('');
    setModalityFilter('all');
    setOnlyNew(true);
    setBindChannel(true);
    setAutoApprove(true);
    if (channels.length > 0) {
      const preferred =
        channels.find((c) => c.status === 'enabled' && /comfly/i.test(`${c.name} ${c.baseUrl}`)) ||
        channels.find((c) => c.status === 'enabled') ||
        channels[0];
      setChannelId(preferred.id);
    } else {
      setChannelId('');
    }
  }, [open, channels]);

  const handleDiscover = async (targetId = channelId) => {
    if (!targetId) {
      setNotice({ ok: false, text: '请先在「算力渠道」中添加一个可用渠道后再同步。' });
      return;
    }
    setLoading(true);
    setNotice(null);
    try {
      const res = await discoverAdminChannelModels(targetId);
      setModels(res.models);
      const nextMods: Record<string, string> = {};
      const nextSelected = new Set<string>();
      for (const item of res.models) {
        nextMods[item.modelId] = item.modality || 'multimodal';
        if (!item.inPlaza) {
          nextSelected.add(item.modelId);
        }
      }
      setModalityMap(nextMods);
      setSelectedIds(nextSelected);
      if (res.models.length === 0) {
        setNotice({ ok: false, text: `渠道「${res.channelName}」上游未返回可用模型目录。` });
      } else {
        setNotice({
          ok: true,
          text: `已从「${res.channelName}」拉取 ${res.models.length} 个模型，其中 ${nextSelected.size} 个尚未收录到当前模型广场。`,
        });
      }
    } catch (err: unknown) {
      setNotice({ ok: false, text: err instanceof Error ? err.message : '拉取上游模型目录失败' });
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => {
    if (open && channelId) {
      void handleDiscover(channelId);
    }
    // 弹窗打开或切换渠道时自动拉取一次最新目录
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open, channelId]);

  const modalityCounts = useMemo(() => {
    const counts = { all: 0, multimodal: 0, image: 0, video: 0, voice: 0 };
    for (const item of models) {
      if (onlyNew && item.inPlaza && !item.archived && (!bindChannel || item.alreadyBound)) continue;
      const mod = (modalityMap[item.modelId] || item.modality || 'multimodal') as keyof typeof counts;
      counts.all += 1;
      if (mod in counts) counts[mod] += 1;
    }
    return counts;
  }, [models, onlyNew, bindChannel, modalityMap]);

  const visibleModels = useMemo(() => {
    const q = search.trim().toLowerCase();
    return models.filter((item) => {
      if (onlyNew && item.inPlaza && !item.archived && (!bindChannel || item.alreadyBound)) return false;
      const mod = modalityMap[item.modelId] || item.modality || 'multimodal';
      if (modalityFilter !== 'all' && mod !== modalityFilter) return false;
      if (!q) return true;
      return `${item.modelId} ${item.name} ${item.vendor} ${item.ownedBy || ''}`.toLowerCase().includes(q);
    });
  }, [models, onlyNew, bindChannel, modalityFilter, modalityMap, search]);

  const allVisibleSelected =
    visibleModels.length > 0 && visibleModels.every((item) => selectedIds.has(item.modelId));

  const toggleAllVisible = () => {
    setSelectedIds((prev) => {
      const next = new Set(prev);
      for (const item of visibleModels) {
        if (allVisibleSelected) next.delete(item.modelId);
        else next.add(item.modelId);
      }
      return next;
    });
  };

  const toggleOne = (modelId: string) => {
    setSelectedIds((prev) => {
      const next = new Set(prev);
      if (next.has(modelId)) next.delete(modelId);
      else next.add(modelId);
      return next;
    });
  };

  const handleImport = async () => {
    const targets = models.filter((item) => selectedIds.has(item.modelId));
    if (targets.length === 0) {
      setNotice({ ok: false, text: '请先勾选至少一个需要导入的模型。' });
      return;
    }
    setImporting(true);
    setNotice(null);
    try {
      const res = await importAdminChannelModels({
        channelId,
        bindChannel,
        models: targets.map((item) => {
          const mod = modalityMap[item.modelId] || item.modality || 'multimodal';
          const { billing, unit } = billingAndUnitForModality(mod);
          return {
            modelId: item.modelId,
            name: item.name,
            vendor: item.vendor || inferVendorId(item.modelId, item.ownedBy),
            modality: mod,
            billing,
            unit,
            description: item.description,
            badge: item.badge,
            upstreamModelId: item.modelId,
            verifiedStatus: bindChannel && autoApprove ? 'passed' : 'unverified',
          };
        }),
      });
      await onImported(
        `批量导入完成：新增入库 ${res.createdCount} 个，跳过/激活已有 ${res.skippedCount} 个，关联渠道绑定 ${res.boundCount} 条。`,
      );
      onClose();
    } catch (err: unknown) {
      setNotice({ ok: false, text: err instanceof Error ? err.message : '导入模型失败' });
    } finally {
      setImporting(false);
    }
  };

  return (
    <AdminModal open={open} onClose={onClose} maxWidth="max-w-4xl">
      <div className="flex flex-col max-h-[88vh]">
        <div className="px-5 py-4 border-b border-zinc-200 flex flex-wrap items-center justify-between gap-3">
          <div>
            <h3 className="text-sm font-semibold text-zinc-950">从算力渠道拉取并导入模型广场</h3>
            <p className="text-xs text-zinc-500 mt-0.5">
              自动读取渠道上游 /v1/models 目录，按对话/绘图/视频/音频智能归类，不受静态内置目录限制
            </p>
          </div>
          <button
            type="button"
            onClick={onClose}
            aria-label="关闭弹窗"
            className="p-1.5 rounded-md text-zinc-400 hover:text-zinc-900 hover:bg-zinc-100"
          >
            <X className="w-4 h-4" />
          </button>
        </div>

        <div className="p-4 sm:p-5 space-y-3 border-b border-zinc-200 bg-zinc-50/70">
          <div className="flex flex-wrap items-center gap-2.5">
            <div className="w-64">
              <AdminSelect
                value={channelId}
                options={
                  channels.length > 0
                    ? channels.map((c) => ({
                        value: c.id,
                        label: `${c.name} (${c.protocol})`,
                      }))
                    : [{ value: '', label: '暂无可用算力渠道' }]
                }
                onChange={setChannelId}
                disabled={channels.length === 0}
                ariaLabel="选择算力渠道"
              />
            </div>
            <button
              type="button"
              onClick={() => void handleDiscover()}
              disabled={loading || !channelId}
              className={ADMIN_BTN_SECONDARY}
            >
              <RefreshCw className={`w-3.5 h-3.5 ${loading ? 'animate-spin' : ''}`} />
              <span>{loading ? '拉取中…' : '重新拉取'}</span>
            </button>
            <div className="ml-auto flex flex-wrap items-center gap-3">
              <div className="inline-flex items-center gap-1.5 text-xs text-zinc-700">
                <input
                  id={bindCheckboxId}
                  type="checkbox"
                  checked={bindChannel}
                  onChange={(e) => setBindChannel(e.target.checked)}
                  className="rounded border-zinc-300 accent-zinc-900 cursor-pointer"
                />
                <label htmlFor={bindCheckboxId} className="cursor-pointer">
                  同步创建当前渠道映射绑定
                </label>
              </div>
              {bindChannel && (
                <div className="inline-flex items-center gap-1.5 text-xs text-zinc-700">
                  <input
                    id={approveCheckboxId}
                    type="checkbox"
                    checked={autoApprove}
                    onChange={(e) => setAutoApprove(e.target.checked)}
                    className="rounded border-zinc-300 accent-zinc-900 cursor-pointer"
                  />
                  <label htmlFor={approveCheckboxId} className="cursor-pointer">
                    导入后直接上架（已通过渠道目录鉴权）
                  </label>
                </div>
              )}
            </div>
          </div>

          <div className="flex flex-wrap items-center gap-2">
            {(
              [
                { id: 'all', label: '全部' },
                { id: 'multimodal', label: '对话' },
                { id: 'image', label: '绘图' },
                { id: 'video', label: '视频' },
                { id: 'voice', label: '音频' },
              ] as const
            ).map((tab) => (
              <button
                key={tab.id}
                type="button"
                onClick={() => setModalityFilter(tab.id)}
                className={`rounded-full border px-2.5 py-1 text-xs transition-colors ${
                  modalityFilter === tab.id
                    ? 'border-zinc-950 bg-zinc-950 text-white font-medium'
                    : 'border-zinc-200 bg-white text-zinc-600 hover:bg-zinc-100'
                }`}
              >
                {tab.label} <span className="tabular-nums opacity-75">{modalityCounts[tab.id]}</span>
              </button>
            ))}

            <label className="inline-flex items-center gap-1.5 text-xs text-zinc-600 cursor-pointer ml-1">
              <input
                type="checkbox"
                checked={onlyNew}
                onChange={(e) => setOnlyNew(e.target.checked)}
                className="rounded border-zinc-300 accent-zinc-900"
              />
              <span>仅看未入库/未绑</span>
            </label>

            <div className="relative ml-auto w-56">
              <Search className="w-3.5 h-3.5 text-zinc-400 absolute left-2.5 top-1/2 -translate-y-1/2 pointer-events-none" />
              <input
                value={search}
                onChange={(e) => setSearch(e.target.value)}
                placeholder="筛选模型 ID 或厂商…"
                className={`${ADMIN_INPUT_CLASS} pl-8 text-xs`}
              />
            </div>
          </div>

          <AdminNoticeBanner notice={notice} onClose={() => setNotice(null)} />
        </div>

        <div className="flex-1 min-h-0 overflow-y-auto p-4 sm:p-5">
          {loading && models.length === 0 ? (
            <div className="py-16 flex items-center justify-center gap-2 text-xs text-zinc-500">
              <Loader2 className="w-4 h-4 animate-spin" />
              <span>正在从上游渠道拉取可用模型列表…</span>
            </div>
          ) : visibleModels.length === 0 ? (
            <div className="py-12 text-center text-xs text-zinc-500">
              {models.length === 0 ? '暂无拉取结果，请检查渠道密钥或点击上方「重新拉取」。' : '当前筛选条件下没有需要导入的模型。'}
            </div>
          ) : (
            <div className="rounded-xl border border-zinc-200 overflow-hidden bg-white">
              <table className="w-full text-left text-xs">
                <thead className="bg-zinc-50 border-b border-zinc-200 text-zinc-500">
                  <tr>
                    <th className="w-10 px-3 py-2.5">
                      <button
                        type="button"
                        onClick={toggleAllVisible}
                        title={allVisibleSelected ? '取消全选' : '全选当前列表'}
                        className="inline-flex items-center justify-center text-zinc-600 hover:text-zinc-950"
                      >
                        <CheckCheck className="w-4 h-4" />
                      </button>
                    </th>
                    <th className="px-3 py-2.5 font-medium">模型 ID 与名称</th>
                    <th className="px-3 py-2.5 font-medium w-28">厂商</th>
                    <th className="px-3 py-2.5 font-medium w-36">分类归属</th>
                    <th className="px-3 py-2.5 font-medium w-28">状态</th>
                  </tr>
                </thead>
                <tbody className="divide-y divide-zinc-100">
                  {visibleModels.map((item) => {
                    const checked = selectedIds.has(item.modelId);
                    const mod = modalityMap[item.modelId] || item.modality || 'multimodal';
                    const vendorLabel = getVendorDisplayName(item.vendor || inferVendorId(item.modelId, item.ownedBy));
                    return (
                      <tr key={item.modelId} className={checked ? 'bg-zinc-50/90' : 'hover:bg-zinc-50/50'}>
                        <td className="px-3 py-2.5">
                          <input
                            type="checkbox"
                            checked={checked}
                            onChange={() => toggleOne(item.modelId)}
                            className="rounded border-zinc-300 accent-zinc-900 cursor-pointer"
                          />
                        </td>
                        <td className="px-3 py-2.5">
                          <div className="flex items-center gap-2.5 min-w-0">
                            <ModelIcon modelId={item.modelId} forceLight className="w-5 h-5 shrink-0" />
                            <div className="min-w-0">
                              <div className="font-mono font-medium text-zinc-950 truncate">{item.modelId}</div>
                              {item.name && item.name !== item.modelId && (
                                <div className="text-[11px] text-zinc-500 truncate">{item.name}</div>
                              )}
                            </div>
                          </div>
                        </td>
                        <td className="px-3 py-2.5 text-zinc-600 whitespace-nowrap">{vendorLabel}</td>
                        <td className="px-3 py-2.5">
                          <AdminSelect
                            value={mod}
                            options={MODALITY_OPTIONS.map((o) => ({ value: o.value, label: o.label }))}
                            onChange={(val) => setModalityMap((prev) => ({ ...prev, [item.modelId]: val }))}
                            className="w-full"
                            ariaLabel={`分类 ${item.modelId}`}
                          />
                        </td>
                        <td className="px-3 py-2.5 whitespace-nowrap">
                          {item.alreadyBound ? (
                            <AdminBadge tone="success">已绑本渠道</AdminBadge>
                          ) : item.inPlaza ? (
                            <AdminBadge tone={item.archived ? 'warning' : 'neutral'}>
                              {item.archived ? '已归档' : '广场已有'}
                            </AdminBadge>
                          ) : (
                            <AdminBadge tone="info">待导入</AdminBadge>
                          )}
                        </td>
                      </tr>
                    );
                  })}
                </tbody>
              </table>
            </div>
          )}
        </div>

        <div className="px-5 py-3.5 border-t border-zinc-200 flex items-center justify-between gap-3 bg-white">
          <div className="text-xs text-zinc-500 tabular-nums">
            已选 <strong className="text-zinc-950">{selectedIds.size}</strong> 个模型
          </div>
          <div className="flex items-center gap-2">
            <button type="button" onClick={onClose} className={ADMIN_BTN_SECONDARY}>
              取消
            </button>
            <button
              type="button"
              onClick={() => void handleImport()}
              disabled={importing || selectedIds.size === 0}
              className={ADMIN_BTN_PRIMARY}
            >
              <Download className="w-3.5 h-3.5" />
              <span>{importing ? '导入中…' : '导入并加入模型广场'}</span>
            </button>
          </div>
        </div>
      </div>
    </AdminModal>
  );
}
