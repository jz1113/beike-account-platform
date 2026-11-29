import type { ModelPricingMatrixItem } from '@shared/contracts/admin';
import { useEffect, useState } from 'react';
import { Archive, ArchiveRestore, Save, Tags, Trash2 } from 'lucide-react';
import { confirmAction } from '@client/shared/utils/confirmAction';
import { getVendorDisplayName, inferVendorId, VENDOR_PRIORITY } from '@shared/domain/models/modelSorting';
import { deleteAdminModel, updateModelPricing } from '../api/adminClient';
import {
  ADMIN_BTN_DANGER_SM,
  ADMIN_BTN_PRIMARY,
  ADMIN_BTN_SECONDARY,
  ADMIN_CARD_CLASS,
  ADMIN_INPUT_CLASS,
  ADMIN_TEXTAREA_CLASS,
  AdminSelect,
} from './adminUi';

interface Props {
  item: ModelPricingMatrixItem;
  isArchived: boolean;
  embedded?: boolean;
  onNotice: (next: { ok: boolean; text: string } | null) => void;
  onRefresh: () => Promise<void>;
  onDeleted: () => void;
}

const MODALITY_OPTIONS = [
  { value: 'multimodal', label: '对话 / 多模态' },
  { value: 'image', label: '绘图生成' },
  { value: 'video', label: '视频生成' },
  { value: 'voice', label: '音频合成' },
];

const VENDOR_OPTIONS = VENDOR_PRIORITY.map((id) => ({
  value: id,
  label: getVendorDisplayName(id),
}));

/** 模型广场卡片分类、厂商归属、简介标签与归档/删除管理面板。 */
export function AdminPlazaMetadataCard({
  item,
  isArchived,
  embedded = false,
  onNotice,
  onRefresh,
  onDeleted,
}: Props) {
  const resolvedVendor = inferVendorId(item.modelId, item.vendor) || 'other';
  const [name, setName] = useState(item.name || item.modelId);
  const [vendor, setVendor] = useState(resolvedVendor);
  const [modality, setModality] = useState(item.modality || 'multimodal');
  const [badge, setBadge] = useState(item.badge || '');
  const [description, setDescription] = useState(item.description || '');
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    setName(item.name || item.modelId);
    setVendor(inferVendorId(item.modelId, item.vendor) || 'other');
    setModality(item.modality || 'multimodal');
    setBadge(item.badge || '');
    setDescription(item.description || '');
  }, [item.modelId, item.name, item.vendor, item.modality, item.badge, item.description]);

  const isDirty =
    name.trim() !== (item.name || item.modelId).trim() ||
    vendor !== resolvedVendor ||
    modality !== (item.modality || 'multimodal') ||
    badge.trim() !== (item.badge || '').trim() ||
    description.trim() !== (item.description || '').trim();

  const handleSaveMetadata = async () => {
    setBusy(true);
    onNotice(null);
    try {
      await updateModelPricing(item.modelId, {
        name: name.trim() || item.modelId,
        vendor,
        modality,
        badge: badge.trim(),
        description: description.trim(),
      });
      onNotice({ ok: true, text: `已保存「${item.modelId}」分类与展示信息。` });
      await onRefresh();
    } catch (err: unknown) {
      onNotice({ ok: false, text: err instanceof Error ? err.message : '保存分类信息失败' });
    } finally {
      setBusy(false);
    }
  };

  const handleToggleArchive = async () => {
    const nextArchived = !(item.archived ?? isArchived);
    setBusy(true);
    onNotice(null);
    try {
      await updateModelPricing(item.modelId, {
        archived: nextArchived,
        enabled: nextArchived ? false : true,
      });
      onNotice({
        ok: true,
        text: nextArchived
          ? `已归档隐藏「${item.modelId}」，前端云图目录同步下线。`
          : `已恢复上架「${item.modelId}」到模型广场现役目录。`,
      });
      await onRefresh();
    } catch (err: unknown) {
      onNotice({ ok: false, text: err instanceof Error ? err.message : '更新归档状态失败' });
    } finally {
      setBusy(false);
    }
  };

  const handleDelete = async () => {
    const confirmed = await confirmAction({
      title: `确认移除模型「${item.modelId}」？`,
      description: '将同时清理该模型在所有算力渠道下的映射绑定。若为系统内置模型，将转为永久归档隐藏。',
      confirmText: '确认移除',
      cancelText: '取消',
      danger: true,
    });
    if (!confirmed) return;
    setBusy(true);
    onNotice(null);
    try {
      const res = await deleteAdminModel(item.modelId);
      onNotice({
        ok: true,
        text: res.archivedInsteadOfDeleted
          ? `已下线并归档内置模型「${item.modelId}」并清除全部渠道绑定。`
          : `已从模型广场彻底删除「${item.modelId}」。`,
      });
      onDeleted();
    } catch (err: unknown) {
      onNotice({ ok: false, text: err instanceof Error ? err.message : '删除模型失败' });
    } finally {
      setBusy(false);
    }
  };

  const archived = Boolean(item.archived || isArchived);

  return (
    <div className={embedded ? 'p-5 sm:p-6 space-y-5' : `${ADMIN_CARD_CLASS} p-5 space-y-5`}>
      {/* 1. 目录分类与卡片展示信息 */}
      <div className="space-y-4">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div className="flex items-center gap-2">
            <Tags className="w-4 h-4 text-zinc-600" />
            <div>
              <h3 className="text-sm font-semibold text-zinc-950">目录分类与展示信息</h3>
              <p className="text-xs text-zinc-500">控制该模型在广场与前端选择器中的分组、名称、徽章及说明</p>
            </div>
          </div>
          <button
            type="button"
            onClick={() => void handleSaveMetadata()}
            disabled={busy || !isDirty}
            className={ADMIN_BTN_PRIMARY}
          >
            <Save className="w-3.5 h-3.5" />
            <span>{busy ? '保存中…' : '保存分类信息'}</span>
          </button>
        </div>

        <div className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-4 gap-3 text-xs">
          <label className="space-y-1.5">
            <span className="block font-medium text-zinc-700">展示名称</span>
            <input
              value={name}
              onChange={(e) => setName(e.target.value)}
              className={`${ADMIN_INPUT_CLASS} px-3`}
            />
          </label>
          <div className="space-y-1.5">
            <span className="block font-medium text-zinc-700">归属厂商</span>
            <AdminSelect
              value={vendor}
              options={VENDOR_OPTIONS}
              onChange={setVendor}
              className="w-full"
              ariaLabel="归属厂商"
            />
          </div>
          <div className="space-y-1.5">
            <span className="block font-medium text-zinc-700">模态分类</span>
            <AdminSelect
              value={modality}
              options={MODALITY_OPTIONS}
              onChange={setModality}
              className="w-full"
              ariaLabel="模态分类"
            />
          </div>
          <label className="space-y-1.5">
            <span className="block font-medium text-zinc-700">徽章标签</span>
            <input
              value={badge}
              onChange={(e) => setBadge(e.target.value)}
              placeholder="如 Comfly 热门，留空自动识别"
              className={`${ADMIN_INPUT_CLASS} px-3`}
            />
          </label>
        </div>

        <label className="block space-y-1.5 text-xs">
          <span className="block font-medium text-zinc-700">模型卡片简介</span>
          <textarea
            rows={2}
            value={description}
            onChange={(e) => setDescription(e.target.value)}
            placeholder="填写一句话能力介绍，将同步展示于模型广场与前端创作选择器…"
            className={ADMIN_TEXTAREA_CLASS}
          />
        </label>
      </div>

      {/* 2. 上下架归档与危险操作独立分隔 */}
      <div className="pt-4 border-t border-zinc-200/80 flex flex-wrap items-center justify-between gap-3 rounded-xl bg-zinc-50/70 px-4 py-3">
        <div className="text-xs space-y-0.5">
          <div className="font-medium text-zinc-900">目录状态与清理操作</div>
          <div className="text-zinc-500">
            「归档隐藏」会从活跃广场隐藏模型；「移除模型」将清除所有渠道绑定（内置模型转为永久归档）。
          </div>
        </div>
        <div className="flex flex-wrap items-center gap-2">
          <button
            type="button"
            onClick={() => void handleToggleArchive()}
            disabled={busy}
            className={ADMIN_BTN_SECONDARY}
          >
            {archived ? (
              <ArchiveRestore className="w-3.5 h-3.5 text-emerald-600" />
            ) : (
              <Archive className="w-3.5 h-3.5 text-amber-600" />
            )}
            <span>{archived ? '恢复上架' : '归档隐藏'}</span>
          </button>
          <button
            type="button"
            onClick={() => void handleDelete()}
            disabled={busy}
            className={`${ADMIN_BTN_DANGER_SM} h-9 px-3 text-[13px]`}
          >
            <Trash2 className="w-3.5 h-3.5" />
            <span>移除模型</span>
          </button>
        </div>
      </div>
    </div>
  );
}
