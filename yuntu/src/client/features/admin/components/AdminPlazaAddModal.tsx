import type { RelayChannelRecord } from '@shared/contracts/admin';
import { type FormEvent, useEffect, useId, useState } from 'react';
import { Plus, X } from 'lucide-react';
import { getVendorDisplayName, inferVendorId, VENDOR_PRIORITY } from '@shared/domain/models/modelSorting';
import { createAdminModel } from '../api/adminClient';
import {
  ADMIN_BTN_PRIMARY,
  ADMIN_BTN_SECONDARY,
  ADMIN_INPUT_CLASS,
  ADMIN_TEXTAREA_CLASS,
  AdminModal,
  AdminNoticeBanner,
  AdminSelect,
} from './adminUi';

interface Props {
  open: boolean;
  channels: RelayChannelRecord[];
  onClose: () => void;
  onCreated: (message: string) => Promise<void>;
}

const MODALITY_OPTIONS = [
  { value: 'multimodal', label: '对话 / 多模态 (multimodal)' },
  { value: 'image', label: '图像生成 (image)' },
  { value: 'video', label: '视频生成 (video)' },
  { value: 'voice', label: '音频 / 音乐合成 (voice)' },
] as const;

const VENDOR_OPTIONS = VENDOR_PRIORITY.map((id) => ({
  value: id,
  label: getVendorDisplayName(id),
}));

function guessModalityFromId(id: string): 'multimodal' | 'image' | 'video' | 'voice' {
  const lower = id.toLowerCase();
  if (/(tts|whisper|suno|chirp|cosyvoice|sambert|speech-|music-|eleven)/.test(lower)) return 'voice';
  if (/(video|sora|veo|kling|vidu|runway|luma|pika|hailuo|seedance|wan2|wanx|cogvideo|gen-3|gen-4|ray-2)/.test(lower)) {
    return 'video';
  }
  if (/(image|dall|flux|midjourney|mj_|niji|ideogram|recraft|imagen|seedream|jimeng|kolors|cogview|sd3|sdxl|nano-banana|z-image)/.test(lower)) {
    return 'image';
  }
  return 'multimodal';
}

/** 在管理后台「模型广场」手动添加任意新模型并可选绑定算力渠道。 */
export function AdminPlazaAddModal({ open, channels, onClose, onCreated }: Props) {
  const [modelId, setModelId] = useState('');
  const [name, setName] = useState('');
  const [vendor, setVendor] = useState('openai');
  const [vendorManual, setVendorManual] = useState(false);
  const [modality, setModality] = useState<'multimodal' | 'image' | 'video' | 'voice'>('multimodal');
  const [modalityManual, setModalityManual] = useState(false);
  const [badge, setBadge] = useState('');
  const [description, setDescription] = useState('');
  const [pricePoints, setPricePoints] = useState('5');
  const [priceInPoints, setPriceInPoints] = useState('40');
  const [priceOutPoints, setPriceOutPoints] = useState('120');
  const [channelId, setChannelId] = useState('');
  const [upstreamModelId, setUpstreamModelId] = useState('');
  const [bypassVerify, setBypassVerify] = useState(true);
  const [saving, setSaving] = useState(false);
  const [notice, setNotice] = useState<{ ok: boolean; text: string } | null>(null);
  const bypassCheckboxId = useId();

  useEffect(() => {
    if (!open) return;
    setModelId('');
    setName('');
    setVendor('openai');
    setVendorManual(false);
    setModality('multimodal');
    setModalityManual(false);
    setBadge('');
    setDescription('');
    setPricePoints('5');
    setPriceInPoints('40');
    setPriceOutPoints('120');
    setChannelId('');
    setUpstreamModelId('');
    setBypassVerify(true);
    setNotice(null);
  }, [open]);

  const handleModelIdChange = (nextId: string) => {
    setModelId(nextId);
    if (!vendorManual && nextId.trim()) {
      setVendor(inferVendorId(nextId));
    }
    if (!modalityManual && nextId.trim()) {
      const guessed = guessModalityFromId(nextId);
      setModality(guessed);
      if (guessed === 'video') setPricePoints('10');
      else if (guessed === 'image') setPricePoints('4');
      else if (guessed === 'voice') setPricePoints('2');
    }
  };

  const handleSubmit = async (e: FormEvent) => {
    e.preventDefault();
    const cleanId = modelId.trim();
    if (!cleanId) {
      setNotice({ ok: false, text: '请输入模型 ID。' });
      return;
    }
    setSaving(true);
    setNotice(null);
    const isToken = modality === 'multimodal';
    const billing = isToken ? 'token' : 'unit';
    const unit = isToken ? 'million_tokens' : modality === 'image' ? 'image' : modality === 'video' ? 'second' : 'request';
    try {
      await createAdminModel({
        modelId: cleanId,
        name: name.trim() || cleanId,
        vendor,
        modality,
        billing,
        unit,
        pricePoints: isToken ? Number(priceOutPoints) || Number(priceInPoints) || 0 : Number(pricePoints) || 0,
        priceInPoints: isToken ? Number(priceInPoints) || 0 : 0,
        priceOutPoints: isToken ? Number(priceOutPoints) || 0 : 0,
        badge: badge.trim(),
        description: description.trim(),
        source: 'custom',
        enabled: true,
        ...(channelId
          ? {
              channelId,
              upstreamModelId: upstreamModelId.trim() || cleanId,
              verifiedStatus: bypassVerify ? 'bypassed' : 'unverified',
            }
          : {}),
      });
      await onCreated(`已新增平台模型「${cleanId}」${channelId ? '并完成渠道映射' : ''}。`);
      onClose();
    } catch (err: unknown) {
      setNotice({ ok: false, text: err instanceof Error ? err.message : '新增模型失败' });
    } finally {
      setSaving(false);
    }
  };

  return (
    <AdminModal open={open} onClose={onClose} maxWidth="max-w-xl">
      <div className="px-5 py-4 border-b border-zinc-200 flex items-center justify-between gap-3">
        <div>
          <h3 className="text-sm font-semibold text-zinc-950">新增模型广场条目</h3>
          <p className="text-xs text-zinc-500 mt-0.5">添加任意平台可调度模型、设置分类与对外售价</p>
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

      <form onSubmit={(e) => void handleSubmit(e)} className="p-5 space-y-4 text-xs max-h-[82vh] overflow-y-auto">
        <AdminNoticeBanner notice={notice} onClose={() => setNotice(null)} />

        <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
          <label className="space-y-1">
            <span className="font-medium text-zinc-700">模型 ID *</span>
            <input
              required
              value={modelId}
              onChange={(e) => handleModelIdChange(e.target.value)}
              placeholder="如 ideogram-v3 或 gpt-4o"
              className={`${ADMIN_INPUT_CLASS} px-3 font-mono`}
            />
          </label>
          <label className="space-y-1">
            <span className="font-medium text-zinc-700">展示名称</span>
            <input
              value={name}
              onChange={(e) => setName(e.target.value)}
              placeholder="留空默认同模型 ID"
              className={`${ADMIN_INPUT_CLASS} px-3`}
            />
          </label>
          <div className="space-y-1">
            <span className="block font-medium text-zinc-700">归属厂商</span>
            <AdminSelect
              value={vendor}
              options={VENDOR_OPTIONS}
              onChange={(val) => {
                setVendor(val);
                setVendorManual(true);
              }}
              className="w-full"
              ariaLabel="归属厂商"
            />
          </div>
          <div className="space-y-1">
            <span className="block font-medium text-zinc-700">模态分类</span>
            <AdminSelect
              value={modality}
              options={MODALITY_OPTIONS.map((o) => ({ value: o.value, label: o.label }))}
              onChange={(val) => {
                setModality(val as 'multimodal' | 'image' | 'video' | 'voice');
                setModalityManual(true);
              }}
              className="w-full"
              ariaLabel="模态分类"
            />
          </div>
        </div>

        <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
          <label className="space-y-1">
            <span className="font-medium text-zinc-700">角标徽章（选填）</span>
            <input
              value={badge}
              onChange={(e) => setBadge(e.target.value)}
              placeholder="如 Comfly 热门 / 新上架"
              className={`${ADMIN_INPUT_CLASS} px-3`}
            />
          </label>
          {modality === 'multimodal' ? (
            <div className="grid grid-cols-2 gap-2">
              <label className="space-y-1">
                <span className="font-medium text-zinc-700">输入积分/1M</span>
                <input
                  type="number"
                  step="0.1"
                  min="0"
                  value={priceInPoints}
                  onChange={(e) => setPriceInPoints(e.target.value)}
                  className={`${ADMIN_INPUT_CLASS} px-2.5 tabular-nums`}
                />
              </label>
              <label className="space-y-1">
                <span className="font-medium text-zinc-700">输出积分/1M</span>
                <input
                  type="number"
                  step="0.1"
                  min="0"
                  value={priceOutPoints}
                  onChange={(e) => setPriceOutPoints(e.target.value)}
                  className={`${ADMIN_INPUT_CLASS} px-2.5 tabular-nums`}
                />
              </label>
            </div>
          ) : (
            <label className="space-y-1">
              <span className="font-medium text-zinc-700">
                固定售价（积分/{modality === 'image' ? '张' : modality === 'video' ? '秒' : '次'}）
              </span>
              <input
                type="number"
                step="1"
                min="0"
                value={pricePoints}
                onChange={(e) => setPricePoints(e.target.value)}
                className={`${ADMIN_INPUT_CLASS} px-3 tabular-nums`}
              />
            </label>
          )}
        </div>

        <label className="block space-y-1">
          <span className="font-medium text-zinc-700">模型介绍（选填）</span>
          <textarea
            rows={2}
            value={description}
            onChange={(e) => setDescription(e.target.value)}
            placeholder="简要描述模型适用场景或能力特色…"
            className={ADMIN_TEXTAREA_CLASS}
          />
        </label>

        <div className="rounded-xl border border-zinc-200 bg-zinc-50/70 p-3.5 space-y-2.5">
          <div className="font-medium text-zinc-800">可选：立即绑定到算力渠道</div>
          <div className="grid grid-cols-1 sm:grid-cols-2 gap-2.5">
            <AdminSelect
              value={channelId}
              options={[
                { value: '', label: '暂不绑定渠道（稍后再配）' },
                ...channels.map((c) => ({ value: c.id, label: `${c.name} (${c.protocol})` })),
              ]}
              onChange={setChannelId}
              className="w-full"
              ariaLabel="绑定算力渠道"
            />
            <input
              disabled={!channelId}
              value={upstreamModelId}
              onChange={(e) => setUpstreamModelId(e.target.value)}
              placeholder="上游实际模型 ID（留空同上）"
              className={`${ADMIN_INPUT_CLASS} px-3 font-mono disabled:opacity-50`}
            />
          </div>
          {channelId && (
            <div className="inline-flex items-center gap-1.5 text-xs text-zinc-700">
              <input
                id={bypassCheckboxId}
                type="checkbox"
                checked={bypassVerify}
                onChange={(e) => setBypassVerify(e.target.checked)}
                className="rounded border-zinc-300 accent-zinc-900 cursor-pointer"
              />
              <label htmlFor={bypassCheckboxId} className="cursor-pointer">
                绑定后立即放行上架（跳过探活验证）
              </label>
            </div>
          )}
        </div>

        <div className="pt-2 flex items-center justify-end gap-2">
          <button type="button" onClick={onClose} className={ADMIN_BTN_SECONDARY}>
            取消
          </button>
          <button type="submit" disabled={saving} className={ADMIN_BTN_PRIMARY}>
            <Plus className="w-3.5 h-3.5" />
            <span>{saving ? '创建中…' : '新增模型'}</span>
          </button>
        </div>
      </form>
    </AdminModal>
  );
}
