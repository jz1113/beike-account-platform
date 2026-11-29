import { useEffect, useMemo, useState } from 'react';
import type { PlatformKeyRecord } from '@shared/contracts/admin';
import { confirmAction } from '@client/shared/utils/confirmAction';
import { createAdminKey, replaceAdminKey, topupAdminKey, updateAdminKeyStatus } from '../api/adminClient';

export interface AdminKeysPanelProps {
  keys: PlatformKeyRecord[];
  loading: boolean;
  onRefresh: () => Promise<void>;
}

export type KeyStatusTab = 'all' | 'active' | 'expired' | 'disabled' | 'revoked';

export function resolveEffectiveState(item: PlatformKeyRecord): Exclude<KeyStatusTab, 'all'> {
  if (item.status === 'revoked') return 'revoked';
  if (item.status === 'disabled') return 'disabled';
  if (item.expired) return 'expired';
  if (item.expiresAt) {
    const parsed = new Date(item.expiresAt);
    if (!Number.isNaN(parsed.getTime()) && parsed.getTime() <= Date.now()) {
      return 'expired';
    }
  }
  return 'active';
}

export function formatDateShort(raw?: string | null): string {
  if (!raw) return '永久有效';
  const d = new Date(raw);
  if (Number.isNaN(d.getTime())) return raw.slice(0, 10);
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(
    d.getDate(),
  ).padStart(2, '0')}`;
}

export function useAdminKeys({ keys, loading, onRefresh }: AdminKeysPanelProps) {
  const [notice, setNotice] = useState<{ ok: boolean; text: string } | null>(null);
  const [issuedSecret, setIssuedSecret] = useState('');
  useEffect(() => {
    const forgetSecret = () => setIssuedSecret('');
    window.addEventListener('pagehide', forgetSecret);
    return () => window.removeEventListener('pagehide', forgetSecret);
  }, []);

  const [statusTab, setStatusTab] = useState<KeyStatusTab>('all');
  const [keyword, setKeyword] = useState('');

  // 签发弹窗表单
  const [createOpen, setCreateOpen] = useState(false);
  const [creating, setCreating] = useState(false);
  const [pointsTotal, setPointsTotal] = useState('10000');
  const [paidYuan, setPaidYuan] = useState('100');
  const [assignedEmail, setAssignedEmail] = useState('');
  const [expiresDate, setExpiresDate] = useState('');
  const [note, setNote] = useState('');

  // 追加续费弹窗表单
  const [topupTarget, setTopupTarget] = useState<PlatformKeyRecord | null>(null);
  const [topupPoints, setTopupPoints] = useState('5000');
  const [topupYuan, setTopupYuan] = useState('50');
  const [topupNote, setTopupNote] = useState('管理员续费追加');
  const [toppingUp, setToppingUp] = useState(false);

  const [busyKeyId, setBusyKeyId] = useState<string | null>(null);

  const counts = useMemo(() => {
    const res = { all: keys.length, active: 0, expired: 0, disabled: 0, revoked: 0 };
    for (const item of keys) {
      res[resolveEffectiveState(item)] += 1;
    }
    return res;
  }, [keys]);

  const filtered = useMemo(() => {
    const q = keyword.trim().toLowerCase();
    return keys.filter((item) => {
      const state = resolveEffectiveState(item);
      if (statusTab !== 'all' && state !== statusTab) return false;
      if (q) {
        const text = `${item.boundUserName || ''} ${item.boundUserEmail || ''} ${
          item.assignedEmail || ''
        } ${item.keyPrefix} ${item.note || ''}`.toLowerCase();
        if (!text.includes(q)) return false;
      }
      return true;
    });
  }, [keys, statusTab, keyword]);

  const refreshAfterIssue = async () => {
    try {
      await onRefresh();
    } catch {
      setNotice({ ok: false, text: '新密钥已签发。列表加载失败，请点击“刷新列表”查看最新状态。' });
    }
  };

  const handleCreate = async (e: React.FormEvent) => {
    e.preventDefault();
    const pts = Math.round(Number(pointsTotal) || 0);
    const paidCents = Math.round((Number(paidYuan) || 0) * 100);
    if (pts <= 0) {
      setNotice({ ok: false, text: '签发积分总额必须大于 0。' });
      return;
    }
    setCreating(true);
    setNotice(null);
    try {
      const expiresAt = expiresDate.trim() ? `${expiresDate.trim()}T23:59:59Z` : undefined;
      const res = await createAdminKey({
        points: pts,
        paidCents,
        assignedEmail: assignedEmail.trim() || undefined,
        expiresAt,
        note: note.trim() || undefined,
      });
      setIssuedSecret(res.rawKey);
      setNotice({
        ok: true,
        text: `已签发 API 密钥 ${res.key.keyPrefix}。`,
      });
      setCreateOpen(false);
      setAssignedEmail('');
      setExpiresDate('');
      setNote('');
      await refreshAfterIssue();
    } catch (err) {
      setNotice({ ok: false, text: err instanceof Error ? err.message : '签发 Key 失败' });
    } finally {
      setCreating(false);
    }
  };

  const handleTopup = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!topupTarget) return;
    const pts = Math.round(Number(topupPoints) || 0);
    const paidCents = Math.round((Number(topupYuan) || 0) * 100);
    if (pts <= 0) {
      setNotice({ ok: false, text: '追加积分必须大于 0。' });
      return;
    }
    setToppingUp(true);
    setNotice(null);
    try {
      await topupAdminKey(topupTarget.id, {
        points: pts,
        paidCents,
        note: topupNote.trim() || undefined,
      });
      setNotice({
        ok: true,
        text: `已为 ${topupTarget.keyPrefix} 追加 ${pts.toLocaleString()} 积分。`,
      });
      setTopupTarget(null);
      await onRefresh();
    } catch (err) {
      setNotice({ ok: false, text: err instanceof Error ? err.message : '追加续费失败' });
    } finally {
      setToppingUp(false);
    }
  };

  const handleStatusChange = async (
    item: PlatformKeyRecord,
    nextStatus: 'active' | 'disabled' | 'revoked',
  ) => {
    if (nextStatus === 'revoked') {
      const confirmed = await confirmAction({
        title: `永久作废密钥 ${item.keyPrefix}？`,
        description: '作废后该密钥将立即无法发起任何模型调用，且不可恢复。',
        confirmText: '确认作废',
        cancelText: '取消',
        danger: true,
      });
      if (!confirmed) return;
    }
    setBusyKeyId(item.id);
    setNotice(null);
    try {
      await updateAdminKeyStatus(item.id, nextStatus);
      setNotice({ ok: true, text: `密钥 ${item.keyPrefix} 状态已更新。` });
      await onRefresh();
    } catch (err) {
      setNotice({ ok: false, text: err instanceof Error ? err.message : '更新状态失败' });
    } finally {
      setBusyKeyId(null);
    }
  };

  const handleReplace = async (item: PlatformKeyRecord) => {
    const confirmed = await confirmAction({
      title: `换发新密钥并作废 ${item.keyPrefix}？`,
      description: '确认后旧密钥立即作废，剩余可用积分转入新密钥。请在接下来的弹窗中复制新密钥。',
      confirmText: '确认换发',
      cancelText: '取消',
      danger: true,
    });
    if (!confirmed) return;
    setBusyKeyId(item.id);
    setNotice(null);
    try {
      const res = await replaceAdminKey(item.id, `换发继承自 ${item.keyPrefix}`);
      setIssuedSecret(res.newRawKey);
      setNotice({
        ok: true,
        text: `已换发新密钥（前缀 ${res.newKey.keyPrefix}，继承 ${res.migratedPoints.toLocaleString()} 积分），旧密钥已作废。`,
      });
      await refreshAfterIssue();
    } catch (err) {
      setNotice({ ok: false, text: err instanceof Error ? err.message : '换发密钥失败' });
    } finally {
      setBusyKeyId(null);
    }
  };

  const handleExportCsv = () => {
    const header = [
      '用户名称',
      '绑定邮箱',
      'Key前缀',
      '总额度',
      '可用额度',
      '已用积分',
      '实付(元)',
      '状态',
      '到期日',
    ];
    const rows = filtered.map((k) => {
      const st = resolveEffectiveState(k);
      const userName = k.boundUserName || k.boundUserEmail || k.assignedEmail || '未绑定用户';
      const email = k.boundUserEmail || k.assignedEmail || '';
      return [
        userName,
        email,
        k.keyPrefix,
        String(k.pointsTotal),
        String(k.pointsAvailable),
        String(k.pointsUsed),
        (k.paidCents / 100).toFixed(2),
        st,
        formatDateShort(k.expiresAt),
      ]
        .map((c) => `"${String(c).replace(/"/g, '""')}"`)
        .join(',');
    });
    const csv = '\uFEFF' + [header.join(','), ...rows].join('\n');
    const blob = new Blob([csv], { type: 'text/csv;charset=utf-8;' });
    const url = URL.createObjectURL(blob);
    const a = document.createElement('a');
    a.href = url;
    a.download = `beike-api-keys-${new Date().toISOString().slice(0, 10)}.csv`;
    a.click();
    URL.revokeObjectURL(url);
  };

  return {
    onRefresh, loading, setCreateOpen, notice, setNotice, issuedSecret,
    setIssuedSecret, counts, statusTab, setStatusTab, keyword, setKeyword,
    handleExportCsv, filtered, keys, busyKeyId, setTopupTarget, handleReplace, handleStatusChange,
    createOpen, handleCreate, pointsTotal, setPointsTotal, paidYuan, setPaidYuan, assignedEmail,
    setAssignedEmail, expiresDate, setExpiresDate, note, setNote, creating, topupTarget,
    handleTopup, topupPoints, setTopupPoints, topupYuan, setTopupYuan, topupNote, setTopupNote,
    toppingUp,
  };
}
