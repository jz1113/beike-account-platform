import { useCallback, useEffect, useState, type FormEvent } from 'react';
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
  fetchDeliveryTargets,
  submitProjectDelivery,
  type DeliveryNovelBookOption,
  type DeliveryTargetOption,
  type ProjectDeliveryResult,
} from './deliveryApi';

export default function ProjectDeliveryModal() {
  const [draft, setDraft] = useState<ProjectDeliveryRequestDraft | null>(null);
  const [targets, setTargets] = useState<DeliveryTargetOption[]>([]);
  const [novelBooks, setNovelBooks] = useState<DeliveryNovelBookOption[]>([]);
  const [targetProject, setTargetProject] = useState('');
  const [title, setTitle] = useState('');
  const [bodyText, setBodyText] = useState('');
  const [skuId, setSkuId] = useState('');
  const [productName, setProductName] = useState('');
  const [bookId, setBookId] = useState('');
  const [bookKeyword, setBookKeyword] = useState('');
  const [tags, setTags] = useState('');
  const [loadingTargets, setLoadingTargets] = useState(false);
  const [submitting, setSubmitting] = useState(false);
  const [errorMsg, setErrorMsg] = useState('');
  const [result, setResult] = useState<ProjectDeliveryResult | null>(null);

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
      setSkuId('');
      setProductName('');
      setBookId('');
      setTags('');
      setResult(null);
      setErrorMsg('');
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

  if (!open || !draft || typeof document === 'undefined') return null;

  const isJD = targetProject === 'jd_graphic' || targetProject === 'jd_video';
  const isNovel = targetProject === 'meituan_novel';
  const isDatacenter = targetProject === 'datacenter_material';
  const manageOrigin = resolveAigcManageBaseUrl();

  const handleSubmit = async (e: FormEvent) => {
    e.preventDefault();
    if (!targetProject || submitting) return;
    setErrorMsg('');
    setSubmitting(true);
    try {
      const res = await submitProjectDelivery({
        targetProject,
        title: title.trim(),
        bodyText: bodyText.trim(),
        skuId: skuId.trim(),
        productName: productName.trim(),
        bookId: bookId.trim(),
        tags: tags.trim(),
        mediaUrls: draft.mediaUrls,
      });
      setResult(res);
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
            {draft.mediaUrls.slice(0, 6).map((url, idx) => (
              <img
                key={`${url}-${idx}`}
                src={proxyMediaUrl(url)}
                alt={`待投递素材 ${idx + 1}`}
                className="h-14 w-14 shrink-0 rounded-lg border border-slate-200 object-cover dark:border-white/10"
              />
            ))}
            <span className="text-xs text-slate-500 dark:text-zinc-400">
              共 {draft.mediaUrls.length} 项素材（服务端零拷贝入库）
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

              {isJD && (
                <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
                  <div>
                    <label className="mb-1 block text-xs font-medium text-slate-600 dark:text-zinc-300">京东商品 SKU 编号</label>
                    <input
                      type="text"
                      value={skuId}
                      onChange={(e) => setSkuId(e.target.value)}
                      placeholder="按业务规则选填或必填"
                      className="w-full rounded-xl border border-slate-200 bg-white px-3 py-2 text-xs outline-none focus:border-zinc-900 dark:border-white/10 dark:bg-black/25 dark:focus:border-white"
                    />
                  </div>
                  <div>
                    <label className="mb-1 block text-xs font-medium text-slate-600 dark:text-zinc-300">商品名称</label>
                    <input
                      type="text"
                      value={productName}
                      onChange={(e) => setProductName(e.target.value)}
                      placeholder="关联商品名称"
                      className="w-full rounded-xl border border-slate-200 bg-white px-3 py-2 text-xs outline-none focus:border-zinc-900 dark:border-white/10 dark:bg-black/25 dark:focus:border-white"
                    />
                  </div>
                </div>
              )}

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
                  disabled={submitting || !targetProject}
                  className="inline-flex items-center gap-1.5 rounded-xl bg-zinc-950 px-4 py-2 text-xs font-semibold text-white transition hover:bg-zinc-800 disabled:opacity-45 dark:bg-white dark:text-zinc-950"
                >
                  {submitting && <Loader2 className="h-3.5 w-3.5 animate-spin" />}
                  <span>确认投递至项目</span>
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
