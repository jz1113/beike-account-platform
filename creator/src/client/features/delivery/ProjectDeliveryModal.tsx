import { useCallback, useEffect, useRef, useState, type FormEvent } from 'react';
import { createPortal } from 'react-dom';
import { CheckCircle2, ExternalLink, Loader2, Search, Send, X } from 'lucide-react';
import { resolveAigcManageBaseUrl } from '@client/shared/api/authClient';
import { proxyMediaUrl } from '@client/shared/api/apiClient';
import {
  subscribeProjectDelivery,
  type ProjectDeliveryRequestDraft,
} from '@client/shared/workspace/projectDeliveryBus';
import { useModalDialog } from '@client/shared/hooks/useModalDialog';
import { useScrollLock } from '@client/shared/hooks/useSafeTimeout';
import {
  createIdempotencyKey,
  deliverBatchToProject,
  fetchDeliveryTargets,
  fetchWorkspaceWorkOrders,
  submitProjectDelivery,
  type DeliveryNovelBookOption,
  type DeliveryTargetOption,
  type ProjectDeliveryRequest,
  type ProjectDeliveryResult,
  type WorkspaceWorkOrder,
} from './deliveryApi';
import DeliveryExtraFields, { EMPTY_DELIVERY_EXTRA, type DeliveryExtraValues } from './DeliveryExtraFields';

export default function ProjectDeliveryModal() {
  const [draft, setDraft] = useState<ProjectDeliveryRequestDraft | null>(null);
  const [targets, setTargets] = useState<DeliveryTargetOption[]>([]);
  const [novelBooks, setNovelBooks] = useState<DeliveryNovelBookOption[]>([]);
  const [targetProject, setTargetProject] = useState('');
  const [title, setTitle] = useState('');
  const [bodyText, setBodyText] = useState('');
  const [extra, setExtra] = useState<DeliveryExtraValues>(EMPTY_DELIVERY_EXTRA);
  const [workOrders, setWorkOrders] = useState<WorkspaceWorkOrder[]>([]);
  const [loadingWorkOrders, setLoadingWorkOrders] = useState(false);
  const [selectedIdx, setSelectedIdx] = useState<number[]>([]);
  const [batchMode, setBatchMode] = useState(false);
  const [showErrors, setShowErrors] = useState(false);
  const [bookId, setBookId] = useState('');
  const [bookKeyword, setBookKeyword] = useState('');
  const [tags, setTags] = useState('');
  const [loadingTargets, setLoadingTargets] = useState(false);
  const [submitting, setSubmitting] = useState(false);
  const [errorMsg, setErrorMsg] = useState('');
  const [result, setResult] = useState<ProjectDeliveryResult | null>(null);
  /** 单次投递会话的幂等键：失败重试复用，成功或重新打开后重置，防止重复入库。 */
  const idempotencyKeyRef = useRef('');

  const open = draft !== null;
  const closeModal = useCallback(() => {
    setDraft(null);
    setResult(null);
    setErrorMsg('');
  }, []);

  const dialogRef = useModalDialog(open, closeModal);
  useScrollLock(open, 'body');

  useEffect(() => {
    return subscribeProjectDelivery((nextDraft) => {
      setDraft(nextDraft);
      setTitle(nextDraft.defaultTitle || '');
      setBodyText(nextDraft.defaultBodyText || '');
      setExtra(EMPTY_DELIVERY_EXTRA);
      setWorkOrders([]);
      setSelectedIdx(nextDraft.mediaUrls.map((_, i) => i));
      setBatchMode(false);
      setShowErrors(false);
      setBookId('');
      setTags('');
      setResult(null);
      setErrorMsg('');
      idempotencyKeyRef.current = createIdempotencyKey();
    });
  }, []);

  const loadTargets = useCallback(async (keyword?: string) => {
    setLoadingTargets(true);
    try {
      const data = await fetchDeliveryTargets(keyword);
      setTargets(data.targets);
      setNovelBooks(data.novelBooks);
      setTargetProject((prev) => {
        if (prev && data.targets.some((t) => t.key === prev)) return prev;
        if (draft?.suggestedProject && data.targets.some((t) => t.key === draft.suggestedProject)) {
          return draft.suggestedProject;
        }
        return data.targets[0]?.key || '';
      });
    } catch (err) {
      setErrorMsg(err instanceof Error ? err.message : '加载可投递项目失败');
    } finally {
      setLoadingTargets(false);
    }
  }, [draft?.suggestedProject]);

  useEffect(() => {
    if (open) {
      void loadTargets();
    }
  }, [open, loadTargets]);

  // 目标项目变化时拉取对应待办工单（失败静默降级为手动填写，不阻断投递）
  useEffect(() => {
    if (!open || !targetProject) return;
    let cancelled = false;
    setLoadingWorkOrders(true);
    setExtra((prev) => ({ ...prev, workOrderId: '' }));
    fetchWorkspaceWorkOrders(targetProject)
      .then((list) => {
        if (!cancelled) setWorkOrders(list.filter((o) => !o.targetProject || o.targetProject === targetProject));
      })
      .catch(() => {
        if (!cancelled) setWorkOrders([]);
      })
      .finally(() => {
        if (!cancelled) setLoadingWorkOrders(false);
      });
    return () => {
      cancelled = true;
    };
  }, [open, targetProject]);

  if (!open || !draft || typeof document === 'undefined') return null;

  const isJD = targetProject === 'jd_graphic' || targetProject === 'jd_video';
  const isNovel = targetProject === 'meituan_novel';
  const isDatacenter = targetProject === 'datacenter_material';
  const manageOrigin = resolveAigcManageBaseUrl();
  /** 多选素材且目标支持“一素材一稿件”时，允许批量工单回填 */
  const canBatch = (isJD || isDatacenter) && selectedIdx.length > 1;

  const patchExtra = (patch: Partial<DeliveryExtraValues>) => setExtra((prev) => ({ ...prev, ...patch }));
  const toggleMedia = (idx: number) =>
    setSelectedIdx((prev) => (prev.includes(idx) ? prev.filter((i) => i !== idx) : [...prev, idx].sort((a, b) => a - b)));

  /** 选择工单后自动回填书目 / SKU / 商品链接等字段，已有的手填值不会被空值覆盖。 */
  const handlePickWorkOrder = (order: WorkspaceWorkOrder | null) => {
    if (!order) return;
    setExtra((prev) => ({
      ...prev,
      skuId: order.skuId || prev.skuId,
      productName: order.productName || prev.productName,
      productUrl: order.productUrl || prev.productUrl,
      category: order.category || prev.category,
      durationSec: order.durationSec ? String(order.durationSec) : prev.durationSec,
      aspectRatio: order.aspectRatio || prev.aspectRatio,
    }));
    if (order.bookId) {
      setBookId(order.bookId);
      if (order.bookTitle && !novelBooks.some((b) => b.bookId === order.bookId)) {
        setNovelBooks((prev) => [...prev, { bookId: order.bookId!, bookName: order.bookTitle!, authorName: '' } as DeliveryNovelBookOption]);
      }
    }
    if (!title.trim()) setTitle(order.title || order.bookTitle || order.productName || '');
  };

  const handleSubmit = async (e: FormEvent) => {
    e.preventDefault();
    if (!targetProject || submitting) return;
    setShowErrors(true);
    if (isJD && !extra.skuId.trim()) {
      setErrorMsg('京东图文/视频投递必须填写 SKU 编号');
      return;
    }
    if (isNovel && !bookId.trim()) {
      setErrorMsg('请选择要更新封面的美团小说书籍');
      return;
    }
    const picked = selectedIdx.map((i) => draft.mediaUrls[i]).filter(Boolean);
    if (picked.length === 0) {
      setErrorMsg('请至少选择一项待投递素材');
      return;
    }
    setErrorMsg('');
    setSubmitting(true);
    try {
      const duration = Number(extra.durationSec);
      const base: ProjectDeliveryRequest = {
        targetProject,
        title: title.trim(),
        bodyText: bodyText.trim(),
        skuId: extra.skuId.trim(),
        productName: extra.productName.trim(),
        bookId: bookId.trim(),
        tags: tags.trim(),
        mediaUrls: picked,
        productUrl: extra.productUrl.trim(),
        category: extra.category.trim(),
        aspectRatio: extra.aspectRatio.trim(),
        ...(Number.isFinite(duration) && duration > 0 ? { durationSec: duration } : {}),
        ...(extra.workOrderId ? { workOrderId: extra.workOrderId } : {}),
        idempotencyKey: idempotencyKeyRef.current,
      };
      if (batchMode && canBatch) {
        const items = picked.map((url, i) => ({
          ...base,
          title: base.title ? `${base.title}-${i + 1}` : '',
          mediaUrls: [url],
          idempotencyKey: `${idempotencyKeyRef.current}#${i}`,
        }));
        const batch = await deliverBatchToProject({
          targetProject,
          workOrderId: extra.workOrderId || undefined,
          idempotencyKey: idempotencyKeyRef.current,
          items,
        });
        const firstOk = batch.results.find((r) => r.success && r.result)?.result;
        if (!firstOk) {
          throw new Error(batch.results.find((r) => r.error)?.error || '批量回填全部失败，请检查表单内容');
        }
        if (batch.failed > 0) {
          setErrorMsg(`有 ${batch.failed} 条回填失败：${batch.results.find((r) => !r.success)?.error || '未知原因'}`);
        }
        setResult({ ...firstOk, message: `批量回填完成：成功 ${batch.succeeded} 条，失败 ${batch.failed} 条` });
      } else {
        setResult(await submitProjectDelivery(base));
      }
      idempotencyKeyRef.current = createIdempotencyKey();
    } catch (err) {
      setErrorMsg(err instanceof Error ? err.message : '投递失败，请检查表单内容');
    } finally {
      setSubmitting(false);
    }
  };

  return createPortal(
    <div
      className="fixed inset-0 z-[120] flex items-center justify-center bg-black/60 p-4 backdrop-blur-sm"
      onClick={(e) => {
        if (e.target === e.currentTarget) closeModal();
      }}
    >
      <div
        ref={dialogRef}
        role="dialog"
        aria-modal="true"
        aria-label="投递作品至 AIGC 管理项目"
        tabIndex={-1}
        className="flex max-h-[88vh] w-full max-w-[560px] flex-col overflow-hidden rounded-2xl border border-slate-200/80 bg-white text-slate-900 shadow-2xl outline-none dark:border-white/10 dark:bg-[#1E1F23] dark:text-zinc-100"
      >
        <div className="flex items-center justify-between border-b border-slate-100 px-6 py-4 dark:border-white/10">
          <div className="flex items-center gap-2">
            <Send className="h-4 w-4 text-indigo-600 dark:text-indigo-400" />
            <h2 className="text-base font-semibold">投递创作成果至业务项目</h2>
          </div>
          <button
            type="button"
            onClick={closeModal}
            aria-label="关闭投递弹窗"
            className="rounded-full p-1 text-slate-400 hover:bg-slate-100 hover:text-slate-800 dark:hover:bg-white/10 dark:hover:text-white"
          >
            <X className="h-4 w-4" />
          </button>
        </div>

        <div className="flex-1 overflow-y-auto px-6 py-5 space-y-4">
          <div className="flex items-center gap-2 overflow-x-auto pb-1">
            {draft.mediaUrls.slice(0, 12).map((url, idx) => {
              const checked = selectedIdx.includes(idx);
              return (
                <button
                  key={`${url}-${idx}`}
                  type="button"
                  aria-pressed={checked}
                  aria-label={`${checked ? '取消选择' : '选择'}待投递素材 ${idx + 1}`}
                  onClick={() => toggleMedia(idx)}
                  className={`relative shrink-0 rounded-lg border-2 ${checked ? 'border-indigo-500' : 'border-transparent opacity-50'}`}
                >
                  <img
                    src={proxyMediaUrl(url)}
                    alt={`待投递素材 ${idx + 1}`}
                    className="h-14 w-14 rounded-md object-cover"
                  />
                </button>
              );
            })}
            <span className="text-xs text-slate-500 dark:text-zinc-400">
              已选 {selectedIdx.length} / {draft.mediaUrls.length} 项素材（服务端零拷贝入库）
            </span>
          </div>

          {result ? (
            <div className="space-y-4 rounded-xl border border-emerald-500/30 bg-emerald-500/[0.06] p-4">
              <div className="flex items-start gap-2.5">
                <CheckCircle2 className="mt-0.5 h-5 w-5 shrink-0 text-emerald-600 dark:text-emerald-400" />
                <div className="space-y-1 text-sm">
                  <div className="font-semibold text-emerald-800 dark:text-emerald-300">{result.message}</div>
                  <div className="text-xs text-slate-600 dark:text-zinc-400">
                    目标模块：{result.targetLabel} · 记录编号：{result.recordId}
                  </div>
                  {errorMsg && <div role="alert" className="text-xs text-rose-600 dark:text-rose-400">{errorMsg}</div>}
                </div>
              </div>
              <div className="flex items-center justify-end gap-2">
                <button
                  type="button"
                  onClick={closeModal}
                  className="rounded-lg border border-slate-200 px-3.5 py-1.5 text-xs font-medium hover:bg-slate-50 dark:border-white/15 dark:hover:bg-white/5"
                >
                  留在云图继续创作
                </button>
                <a
                  href={`${manageOrigin}${result.managePath}`}
                  onClick={(e) => {
                    if (e.metaKey || e.ctrlKey) return;
                    e.preventDefault();
                    window.location.assign(`${manageOrigin}${result.managePath}`);
                  }}
                  className="inline-flex items-center gap-1.5 rounded-lg bg-zinc-950 px-3.5 py-1.5 text-xs font-medium text-white hover:bg-zinc-800 dark:bg-white dark:text-zinc-950"
                >
                  <span>前往贝壳AGI查看</span>
                  <ExternalLink className="h-3.5 w-3.5" />
                </a>
              </div>
            </div>
          ) : (
            <form onSubmit={handleSubmit} className="space-y-3.5">
              <div>
                <label className="mb-1.5 block text-xs font-medium text-slate-600 dark:text-zinc-300">选择投递项目</label>
                {loadingTargets ? (
                  <div className="flex items-center gap-2 text-xs text-slate-400 py-2">
                    <Loader2 className="h-3.5 w-3.5 animate-spin" />
                    <span>正在加载您有权限投递的业务项目…</span>
                  </div>
                ) : targets.length === 0 ? (
                  <div className="rounded-lg border border-amber-500/30 bg-amber-500/10 px-3 py-2 text-xs text-amber-700 dark:text-amber-300">
                    当前账号名下暂无可投递的内容项目，请联系管理员在内容管理平台分配项目权限。
                  </div>
                ) : (
                  <div className="grid grid-cols-1 gap-2 sm:grid-cols-2">
                    {targets.map((t) => {
                      const active = targetProject === t.key;
                      return (
                        <button
                          key={t.key}
                          type="button"
                          onClick={() => setTargetProject(t.key)}
                          className={`rounded-xl border p-2.5 text-left transition ${
                            active
                              ? 'border-zinc-950 bg-zinc-950/5 dark:border-white dark:bg-white/10'
                              : 'border-slate-200 hover:border-slate-300 dark:border-white/10 dark:hover:border-white/25'
                          }`}
                        >
                          <div className="text-xs font-semibold">{t.label}</div>
                          <div className="mt-0.5 text-[11px] text-slate-500 dark:text-zinc-400 line-clamp-1">{t.description}</div>
                        </button>
                      );
                    })}
                  </div>
                )}
              </div>

              {(isJD || isDatacenter) && (
                <div>
                  <label className="mb-1 block text-xs font-medium text-slate-600 dark:text-zinc-300">内容 / 素材标题</label>
                  <input
                    type="text"
                    value={title}
                    onChange={(e) => setTitle(e.target.value)}
                    placeholder="填写稿件标题或素材名称"
                    className="w-full rounded-xl border border-slate-200 bg-white px-3 py-2 text-xs outline-none focus:border-zinc-900 dark:border-white/10 dark:bg-black/25 dark:focus:border-white"
                  />
                </div>
              )}

              <DeliveryExtraFields
                values={extra}
                onChange={patchExtra}
                workOrders={workOrders}
                loadingWorkOrders={loadingWorkOrders}
                isJD={isJD}
                isJDVideo={targetProject === 'jd_video'}
                showErrors={showErrors}
                onPickWorkOrder={handlePickWorkOrder}
              />

              {(isJD || isDatacenter) && (
                <div>
                  <label className="mb-1 block text-xs font-medium text-slate-600 dark:text-zinc-300">
                    {isJD ? '种草文案 / 脚本说明' : '资产备注与标签说明'}
                  </label>
                  <textarea
                    rows={3}
                    value={bodyText}
                    onChange={(e) => setBodyText(e.target.value)}
                    placeholder={isJD ? '输入配套图文正文或短视频口播脚本' : '描述视觉风格、用途及适用业务场景'}
                    className="w-full rounded-xl border border-slate-200 bg-white px-3 py-2 text-xs outline-none focus:border-zinc-900 dark:border-white/10 dark:bg-black/25 dark:focus:border-white"
                  />
                </div>
              )}

              {isDatacenter && (
                <div>
                  <label className="mb-1 block text-xs font-medium text-slate-600 dark:text-zinc-300">标签（逗号分隔）</label>
                  <input
                    type="text"
                    value={tags}
                    onChange={(e) => setTags(e.target.value)}
                    placeholder="如：主图参考, 节日促销"
                    className="w-full rounded-xl border border-slate-200 bg-white px-3 py-2 text-xs outline-none focus:border-zinc-900 dark:border-white/10 dark:bg-black/25 dark:focus:border-white"
                  />
                </div>
              )}

              {isNovel && (
                <div className="space-y-2">
                  <label className="block text-xs font-medium text-slate-600 dark:text-zinc-300">选择美团小说书目</label>
                  <div className="flex gap-2">
                    <input
                      type="text"
                      value={bookKeyword}
                      onChange={(e) => setBookKeyword(e.target.value)}
                      placeholder="输入书名、BookID 或作者名搜索"
                      className="flex-1 rounded-xl border border-slate-200 bg-white px-3 py-1.5 text-xs outline-none focus:border-zinc-900 dark:border-white/10 dark:bg-black/25"
                    />
                    <button
                      type="button"
                      onClick={() => void loadTargets(bookKeyword)}
                      className="inline-flex items-center gap-1 rounded-xl border border-slate-200 px-3 py-1.5 text-xs hover:bg-slate-50 dark:border-white/10 dark:hover:bg-white/5"
                    >
                      <Search className="h-3.5 w-3.5" />
                      <span>搜索</span>
                    </button>
                  </div>
                  <select
                    value={bookId}
                    onChange={(e) => setBookId(e.target.value)}
                    className="w-full rounded-xl border border-slate-200 bg-white px-3 py-2 text-xs outline-none focus:border-zinc-900 dark:border-white/10 dark:bg-[#141518]"
                  >
                    <option value="">请选择目标书籍…</option>
                    {novelBooks.map((b) => (
                      <option key={b.bookId} value={b.bookId}>
                        {b.bookName} ({b.bookId}) {b.authorName ? `- ${b.authorName}` : ''}
                      </option>
                    ))}
                  </select>
                </div>
              )}

              {canBatch && (
                <label className="flex cursor-pointer items-start gap-2 rounded-xl border border-indigo-500/25 bg-indigo-500/[0.05] px-3 py-2 text-xs text-slate-700 dark:text-zinc-200">
                  <input
                    type="checkbox"
                    checked={batchMode}
                    onChange={(e) => setBatchMode(e.target.checked)}
                    className="mt-0.5"
                  />
                  <span>
                    批量工单回填：将已选 {selectedIdx.length} 项素材拆分为独立稿件，共用上方商品/工单信息一次性回填
                  </span>
                </label>
              )}

              {errorMsg && (
                <p role="alert" className="rounded-lg bg-rose-500/10 px-3 py-2 text-xs text-rose-600 dark:text-rose-400">
                  {errorMsg}
                </p>
              )}

              <div className="flex justify-end gap-2 pt-2">
                <button
                  type="button"
                  onClick={closeModal}
                  className="rounded-xl border border-slate-200 px-4 py-2 text-xs font-medium hover:bg-slate-50 dark:border-white/15 dark:hover:bg-white/5"
                >
                  取消
                </button>
                <button
                  type="submit"
                  disabled={submitting || !targetProject || selectedIdx.length === 0}
                  className="inline-flex items-center gap-1.5 rounded-xl bg-zinc-950 px-4 py-2 text-xs font-semibold text-white transition hover:bg-zinc-800 disabled:opacity-45 dark:bg-white dark:text-zinc-950"
                >
                  {submitting && <Loader2 className="h-3.5 w-3.5 animate-spin" />}
                  <span>{batchMode && canBatch ? `批量回填 ${selectedIdx.length} 条` : '确认投递至项目'}</span>
                </button>
              </div>
            </form>
          )}
        </div>
      </div>
    </div>,
    document.body,
  );
}
