import { useState, type FormEvent } from 'react';
import type { AdminLogRow } from '@shared/contracts/admin';
import { reconcileAdminReservation, type ReservationReview } from '../api/adminClient';
import { ADMIN_BTN_PRIMARY, ADMIN_BTN_SECONDARY, ADMIN_INPUT_CLASS, AdminModal } from './adminUi';

export function AdminReservationReview({ row, onClose, onReviewed }: {
  row: AdminLogRow;
  onClose: () => void;
  onReviewed: (message: string) => void;
}) {
  const [outcome, setOutcome] = useState<ReservationReview['outcome'] | ''>('');
  const [source, setSource] = useState<ReservationReview['evidenceSource']>('provider_invoice');
  const [number, setNumber] = useState('');
  const [units, setUnits] = useState('');
  const [promptTokens, setPromptTokens] = useState('');
  const [completionTokens, setCompletionTokens] = useState('');
  const needsUsage = row.legacyUnverified && outcome === 'success';
  const hasUsage = Number(units) > 0 || Number(promptTokens) > 0 || Number(completionTokens) > 0;
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState('');
  const id = row.reservationId || row.id;

  const submit = async (event: FormEvent) => {
    event.preventDefault();
    if (!outcome || saving || (needsUsage && !hasUsage)) return;
    setSaving(true);
    setError('');
    try {
      const review: ReservationReview = { outcome, evidenceSource: source, evidenceId: number.trim() };
      if (needsUsage) {
        if (units) review.actualUnits = Number(units);
        if (promptTokens) review.promptTokens = Number(promptTokens);
        if (completionTokens) review.completionTokens = Number(completionTokens);
      }
      const result = await reconcileAdminReservation(id, review);
      onReviewed(result.message);
    } catch (err) {
      setError(err instanceof Error ? err.message : '登记核对结论失败');
      setSaving(false);
    }
  };

  return (
    <AdminModal open onClose={() => { if (!saving) onClose(); }}>
      <form className="p-5 space-y-3 text-sm max-h-[90vh] overflow-y-auto" onSubmit={(event) => void submit(event)}>
        <h3 className="font-semibold">核对上游账单或回执</h3>
        <p className="break-all text-xs text-zinc-600">原预扣 {id} · {row.channelName || row.channelId} · {row.model}</p>
        <label className="block">证据来源
          <select className={ADMIN_INPUT_CLASS} value={source} onChange={(event) => setSource(event.target.value as ReservationReview['evidenceSource'])}>
            <option value="provider_invoice">供应商账单</option>
            <option value="provider_receipt">供应商正式回执</option>
          </select>
        </label>
        <label className="block">账单或回执公开编号
          <input required className={ADMIN_INPUT_CLASS} maxLength={96} pattern="[A-Za-z0-9][A-Za-z0-9_.\x2D]{1,95}"
            value={number} onChange={(event) => setNumber(event.target.value)} />
        </label>
        <label className="block">核对结论
          <select required className={ADMIN_INPUT_CLASS} value={outcome} onChange={(event) => setOutcome(event.target.value as ReservationReview['outcome'] | '')}>
            <option value="">请选择</option>
            <option value="success">供应商已确认成功，结算原预扣</option>
            <option value="failure">供应商已确认失败且未扣费，退回原预扣</option>
          </select>
        </label>
        {needsUsage && (
          <fieldset className="space-y-2">
            <legend>供应商确认的实际用量</legend>
            <p className="text-xs text-zinc-600">按量计费填写单位数，如秒数或张数。按 Token 计费填写账单上的输入和输出 Token 数。</p>
            <label className="block">计费单位数
              <input type="number" min="0" step="any" value={units} className={ADMIN_INPUT_CLASS} onChange={(event) => setUnits(event.target.value)} />
            </label>
            <label className="block">输入 Token 数
              <input type="number" min="0" step="1" value={promptTokens} className={ADMIN_INPUT_CLASS} onChange={(event) => setPromptTokens(event.target.value)} />
            </label>
            <label className="block">输出 Token 数
              <input type="number" min="0" step="1" value={completionTokens} className={ADMIN_INPUT_CLASS} onChange={(event) => setCompletionTokens(event.target.value)} />
            </label>
          </fieldset>
        )}
        <p className="text-xs text-zinc-600">请在供应商后台核对原任务后填写。系统会记录当前管理员和凭据编号。</p>
        {error && <p role="alert" className="text-sm text-red-700">{error}</p>}
        <div className="flex justify-end gap-2">
          <button type="button" disabled={saving} className={ADMIN_BTN_SECONDARY} onClick={onClose}>取消</button>
          <button type="submit" disabled={saving || !outcome || !number.trim() || (needsUsage && !hasUsage)} className={ADMIN_BTN_PRIMARY}>确认并登记</button>
        </div>
      </form>
    </AdminModal>
  );
}
