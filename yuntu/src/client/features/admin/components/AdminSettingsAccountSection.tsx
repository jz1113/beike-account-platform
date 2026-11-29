import type { AdminIdentity } from '@shared/contracts/admin';
import { useState, type FormEvent } from 'react';
import { Eye, EyeOff, KeyRound, LogOut, ShieldCheck } from 'lucide-react';
import { formatAdminDateTime, updateAdminPassword } from '../api/adminClient';
import {
  ADMIN_BTN_DANGER_SM,
  ADMIN_BTN_PRIMARY,
  ADMIN_CARD_CLASS,
  ADMIN_INPUT_CLASS,
  AdminBadge,
} from './adminUi';

interface Props {
  admin: AdminIdentity;
  onLogout: () => void;
  onNotice: (notice: { ok: boolean; text: string } | null) => void;
}

function evaluatePasswordStrength(pw: string): { width: string; barClass: string; label: string } {
  if (!pw) return { width: '0%', barClass: 'bg-zinc-300', label: '待输入' };
  let score = 0;
  if (pw.length >= 8) score++;
  if (pw.length >= 12) score++;
  if (/[A-Z]/.test(pw) && /[a-z]/.test(pw)) score++;
  if (/[0-9]/.test(pw) && /[^A-Za-z0-9]/.test(pw)) score++;
  const table = [
    { width: '25%', barClass: 'bg-red-500', label: '较弱' },
    { width: '50%', barClass: 'bg-amber-500', label: '中等' },
    { width: '75%', barClass: 'bg-sky-600', label: '良好' },
    { width: '100%', barClass: 'bg-emerald-600', label: '强密码' },
  ];
  return table[Math.max(0, score - 1)];
}

/** 管理员账号资料、会话安全与修改登录密码分栏（集成在统一设置中心内）。 */
export function AdminSettingsAccountSection({ admin, onLogout, onNotice }: Props) {
  const [currentPassword, setCurrentPassword] = useState('');
  const [newPassword, setNewPassword] = useState('');
  const [confirmPassword, setConfirmPassword] = useState('');
  const [showCurrent, setShowCurrent] = useState(false);
  const [showNew, setShowNew] = useState(false);
  const [saving, setSaving] = useState(false);

  const strength = evaluatePasswordStrength(newPassword);
  const passwordMismatch = confirmPassword.length > 0 && newPassword !== confirmPassword;

  const handleSubmit = async (event: FormEvent) => {
    event.preventDefault();
    if (!currentPassword) {
      onNotice({ ok: false, text: '请输入当前登录密码' });
      return;
    }
    if (newPassword.trim().length < 8) {
      onNotice({ ok: false, text: '新管理员密码至少需要 8 个字符' });
      return;
    }
    if (newPassword !== confirmPassword) {
      onNotice({ ok: false, text: '两次输入的新密码不一致' });
      return;
    }
    setSaving(true);
    onNotice(null);
    try {
      const res = await updateAdminPassword(currentPassword, newPassword);
      setCurrentPassword('');
      setNewPassword('');
      setConfirmPassword('');
      onNotice({ ok: true, text: res.message || '管理员密码已更新，其他历史会话已自动失效' });
    } catch (err: unknown) {
      onNotice({ ok: false, text: err instanceof Error ? err.message : '修改管理员密码失败' });
    } finally {
      setSaving(false);
    }
  };

  return (
    <div className="grid grid-cols-1 xl:grid-cols-12 gap-5 items-start">
      {/* 左列：管理员身份与当前会话状态 */}
      <section className={`${ADMIN_CARD_CLASS} xl:col-span-5 p-6 space-y-5`}>
        <div className="flex items-start justify-between gap-3 border-b border-zinc-200/80 pb-4">
          <div className="flex items-center gap-3.5 min-w-0">
            <div className="h-12 w-12 rounded-full bg-zinc-900 text-white text-base font-semibold flex items-center justify-center uppercase shrink-0">
              {admin.username.slice(0, 1) || 'A'}
            </div>
            <div className="min-w-0">
              <div className="text-[15px] font-semibold text-zinc-950 truncate">{admin.username}</div>
              <div className="flex flex-wrap items-center gap-1.5 mt-1">
                <AdminBadge tone="info">
                  <ShieldCheck className="w-3 h-3" />
                  超级管理员
                </AdminBadge>
                <AdminBadge tone="success">安全在线</AdminBadge>
              </div>
            </div>
          </div>

          <button type="button" onClick={onLogout} className={`${ADMIN_BTN_DANGER_SM} h-8 px-3`}>
            <LogOut className="w-3.5 h-3.5" />
            <span>退出登录</span>
          </button>
        </div>

        <dl className="divide-y divide-zinc-100 text-[13px]">
          <div className="py-3 first:pt-0 flex items-baseline justify-between gap-4">
            <dt className="text-zinc-500 shrink-0">管理员账号</dt>
            <dd className="font-mono font-medium text-zinc-950 truncate">{admin.username}</dd>
          </div>
          <div className="py-3 flex items-baseline justify-between gap-4">
            <dt className="text-zinc-500 shrink-0">会话有效期至</dt>
            <dd className="font-medium text-zinc-900 tabular-nums text-right">
              {formatAdminDateTime(admin.expiresAt)}
            </dd>
          </div>
          <div className="py-3 flex flex-col gap-1">
            <dt className="text-zinc-500">管理权限范围</dt>
            <dd className="text-zinc-800 leading-relaxed">
              算力渠道调度、模型广场调价、API 密钥签发、用户额度治理与全站系统配置。
            </dd>
          </div>
          <div className="py-3 last:pb-0 flex flex-col gap-1">
            <dt className="text-zinc-500">会话安全策略</dt>
            <dd className="text-zinc-600 text-xs leading-relaxed">
              已启用登录防暴力破解限流；变更登录密码后，其余终端的历史会话将立即吊销失效。
            </dd>
          </div>
        </dl>
      </section>

      {/* 右列：修改登录密码表单 */}
      <section className={`${ADMIN_CARD_CLASS} xl:col-span-7 p-6 space-y-5`}>
        <div className="border-b border-zinc-200/80 pb-4">
          <div className="flex items-center gap-2">
            <KeyRound className="w-4 h-4 text-zinc-700" />
            <h2 className="text-[15px] font-semibold text-zinc-950">修改登录密码</h2>
          </div>
          <p className="text-xs text-zinc-500 mt-1">
            校验当前密码后更新后台登录口令，建议不少于 10 位并混合大小写字母、数字与符号。
          </p>
        </div>

        <form onSubmit={handleSubmit} autoComplete="off" className="space-y-4 text-[13px]">
          <label className="block space-y-1.5">
            <span className="font-medium text-zinc-900 text-xs">当前登录密码</span>
            <div className="relative">
              <input
                type={showCurrent ? 'text' : 'password'}
                name="admin_current_password"
                autoComplete="current-password"
                required
                value={currentPassword}
                onChange={(e) => setCurrentPassword(e.target.value)}
                placeholder="请输入当前登录密码"
                className={`${ADMIN_INPUT_CLASS} pr-10`}
              />
              <button
                type="button"
                onClick={() => setShowCurrent((prev) => !prev)}
                aria-label={showCurrent ? '隐藏当前密码' : '显示当前密码'}
                className="absolute inset-y-0 right-0 px-3 flex items-center text-zinc-400 hover:text-zinc-700 transition-colors"
              >
                {showCurrent ? <Eye className="w-4 h-4" /> : <EyeOff className="w-4 h-4" />}
              </button>
            </div>
          </label>

          <label className="block space-y-1.5">
            <span className="font-medium text-zinc-900 text-xs">新密码（至少 8 位）</span>
            <div className="relative">
              <input
                type={showNew ? 'text' : 'password'}
                name="admin_new_password"
                autoComplete="new-password"
                required
                minLength={8}
                value={newPassword}
                onChange={(e) => setNewPassword(e.target.value)}
                placeholder="请输入新密码"
                className={`${ADMIN_INPUT_CLASS} pr-10`}
              />
              <button
                type="button"
                onClick={() => setShowNew((prev) => !prev)}
                aria-label={showNew ? '隐藏新密码' : '显示新密码'}
                className="absolute inset-y-0 right-0 px-3 flex items-center text-zinc-400 hover:text-zinc-700 transition-colors"
              >
                {showNew ? <Eye className="w-4 h-4" /> : <EyeOff className="w-4 h-4" />}
              </button>
            </div>
            <div className="flex items-center gap-2.5 pt-1">
              <div className="flex-1 h-1.5 rounded-full bg-zinc-200 overflow-hidden">
                <div className={`h-full transition-all ${strength.barClass}`} style={{ width: strength.width }} />
              </div>
              <span className="text-[11px] text-zinc-500 min-w-[38px] text-right">{strength.label}</span>
            </div>
          </label>

          <label className="block space-y-1.5">
            <span className="font-medium text-zinc-900 text-xs">确认新密码</span>
            <input
              type="password"
              name="admin_confirm_password"
              autoComplete="new-password"
              required
              minLength={8}
              value={confirmPassword}
              onChange={(e) => setConfirmPassword(e.target.value)}
              placeholder="请再次输入新密码"
              className={`${ADMIN_INPUT_CLASS} ${passwordMismatch ? 'border-red-300 focus:border-red-400 focus:ring-red-500/10' : ''}`}
            />
            {passwordMismatch && (
              <span className="block text-[11px] text-red-600">两次输入的新密码不一致</span>
            )}
          </label>

          <div className="pt-2 flex flex-wrap items-center justify-between gap-3 border-t border-zinc-100">
            <span className="text-[11px] text-zinc-400">修改成功后将立即生效并使其他旧会话失效</span>
            <button type="submit" disabled={saving || passwordMismatch} className={ADMIN_BTN_PRIMARY}>
              {saving ? '保存中…' : '保存新密码'}
            </button>
          </div>
        </form>
      </section>
    </div>
  );
}
