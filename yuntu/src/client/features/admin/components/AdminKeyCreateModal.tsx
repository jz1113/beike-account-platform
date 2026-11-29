import { useEffect, useRef, useState } from 'react';
import { ADMIN_BTN_PRIMARY, ADMIN_BTN_SECONDARY, ADMIN_INPUT_CLASS, AdminModal } from './adminUi';
import type { useAdminKeys } from "./useAdminKeys";

type renderAdminKeyCreateModalProps = Pick<ReturnType<typeof useAdminKeys>,
  "createOpen" | "setCreateOpen" | "handleCreate" | "pointsTotal" | "setPointsTotal" | "paidYuan" | "setPaidYuan" |
  "assignedEmail" | "setAssignedEmail" | "expiresDate" | "setExpiresDate" | "note" | "setNote" | "setCreateOpen" |
  "creating"
>;

export function renderAdminKeyCreateModal({
  createOpen, setCreateOpen, handleCreate, pointsTotal, setPointsTotal, paidYuan, setPaidYuan,
  assignedEmail, setAssignedEmail, expiresDate, setExpiresDate, note, setNote, creating,
}: renderAdminKeyCreateModalProps) {
  return (
    <AdminModal open={createOpen} onClose={() => { if (!creating) setCreateOpen(false); }} maxWidth="max-w-lg">
      <div className="p-6">
        <div className="mb-4 border-b border-zinc-100 pb-3">
          <h3 className="text-sm font-semibold text-zinc-950">签发平台专属 API Key</h3>
          <p className="mt-0.5 text-xs text-zinc-500">
            签发成功后，请在弹窗中复制并保存完整密钥。关闭后只能查看脱敏标识。
          </p>
        </div>
        <form onSubmit={(e) => void handleCreate(e)} className="space-y-3 text-xs">
          <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
            <label className="block">
              <span className="mb-1 block font-medium text-zinc-900">初始签发积分 *</span>
              <input
                type="number"
                min={1}
                required
                value={pointsTotal}
                onChange={(e) => setPointsTotal(e.target.value)}
                className={`${ADMIN_INPUT_CLASS} w-full`}
              />
            </label>
            <label className="block">
              <span className="mb-1 block font-medium text-zinc-900">实付金额（人民币元）</span>
              <input
                type="number"
                min={0}
                step="0.01"
                value={paidYuan}
                onChange={(e) => setPaidYuan(e.target.value)}
                className={`${ADMIN_INPUT_CLASS} w-full`}
              />
            </label>
          </div>

          <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
            <label className="block">
              <span className="mb-1 block font-medium text-zinc-900">预绑定/分配邮箱</span>
              <input
                type="email"
                value={assignedEmail}
                onChange={(e) => setAssignedEmail(e.target.value)}
                placeholder="可选，如 customer@company.com"
                className={`${ADMIN_INPUT_CLASS} w-full`}
              />
            </label>
            <label className="block">
              <span className="mb-1 block font-medium text-zinc-900">到期日期（留空长期有效）</span>
              <input
                type="date"
                value={expiresDate}
                onChange={(e) => setExpiresDate(e.target.value)}
                className={`${ADMIN_INPUT_CLASS} w-full`}
              />
            </label>
          </div>

          <label className="block">
            <span className="mb-1 block font-medium text-zinc-900">客户名称或备注</span>
            <input
              type="text"
              value={note}
              onChange={(e) => setNote(e.target.value)}
              placeholder="例如：电商视觉工作室 10月套餐"
              className={`${ADMIN_INPUT_CLASS} w-full`}
            />
          </label>

          <div className="flex justify-end gap-2 pt-2">
            <button
              type="button"
              disabled={creating}
              onClick={() => setCreateOpen(false)}
              className={ADMIN_BTN_SECONDARY}
            >
              取消
            </button>
            <button type="submit" disabled={creating} className={ADMIN_BTN_PRIMARY}>
              {creating ? '签发中...' : '确认签发'}
            </button>
          </div>
        </form>
      </div>
    </AdminModal>
  );
}

export function AdminIssuedKeyDialog({ secret, onClose }: { secret: string; onClose: () => void }) {
  const dialogRef = useRef<HTMLDialogElement>(null);
  const fieldRef = useRef<HTMLTextAreaElement>(null);
  const [copyState, setCopyState] = useState<'ready' | 'copied' | 'manual'>('ready');

  useEffect(() => {
    const dialog = dialogRef.current;
    dialog?.showModal();
    return () => dialog?.close();
  }, []);

  const copySecret = async () => {
    try {
      await navigator.clipboard.writeText(secret);
      setCopyState('copied');
    } catch {
      fieldRef.current?.focus();
      fieldRef.current?.select();
      setCopyState('manual');
    }
  };

  return (
    <dialog ref={dialogRef} aria-labelledby="issued-key-title" aria-describedby="issued-key-description"
      onCancel={event => event.preventDefault()}
      className="fixed inset-0 m-auto w-[calc(100%_-_2rem)] max-w-lg rounded-xl border border-zinc-200 bg-white p-6 text-zinc-950 shadow-xl backdrop:bg-zinc-950/40">
      <h3 id="issued-key-title" className="text-base font-semibold">保存新 API 密钥</h3>
      <p id="issued-key-description" className="mt-2 text-sm text-zinc-600">
        完整密钥只在此处显示一次。请复制并妥善保存，关闭后无法再次查看或复制。
      </p>
      <textarea ref={fieldRef} readOnly value={secret} rows={2} aria-label="完整 API 密钥"
        autoComplete="off" spellCheck={false}
        className="mt-4 block w-full resize-none break-all rounded-lg border border-zinc-200 bg-zinc-50 p-3 font-mono text-sm" />
      {copyState === 'manual' && (
        <p role="status" className="mt-2 text-xs text-amber-800">浏览器未允许写入剪贴板，请手动复制已选中的密钥。</p>
      )}
      <div className="mt-5 flex flex-wrap justify-end gap-2">
        <button type="button" className={ADMIN_BTN_PRIMARY} onClick={() => void copySecret()}>
          {copyState === 'copied' ? '已复制' : '复制 API 密钥'}
        </button>
        <button type="button" className={ADMIN_BTN_SECONDARY} onClick={onClose}>我已保存，关闭</button>
      </div>
    </dialog>
  );
}
