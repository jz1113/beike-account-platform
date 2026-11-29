import { useEffect, useState, type FormEvent } from 'react';
import { Eye, EyeOff } from 'lucide-react';
import type { AdminUserRow } from '@shared/contracts/admin';
import { resetAdminUserPassword } from '../api/adminUsersClient';
import { ADMIN_BTN_PRIMARY, ADMIN_BTN_SECONDARY, ADMIN_INPUT_CLASS, AdminModal } from './adminUi';

const textEncoder = new TextEncoder();

interface AdminUserPasswordModalProps {
  user: AdminUserRow | null;
  onClose: () => void;
  onSuccess: (message: string) => Promise<void> | void;
}

/** 管理员直接为指定创作者重置登录密码并解除登录限制。 */
export function AdminUserPasswordModal({ user, onClose, onSuccess }: AdminUserPasswordModalProps) {
  const [password, setPassword] = useState('');
  const [showPassword, setShowPassword] = useState(false);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    setPassword('');
    setShowPassword(false);
    setError(null);
  }, [user?.id]);

  const handleSubmit = async (e: FormEvent) => {
    e.preventDefault();
    if (!user || saving) return;
    if (password.length < 8) {
      setError(`密码长度至少 8 位（还差 ${8 - password.length} 位）`);
      return;
    }
    if (textEncoder.encode(password).length > 72) {
      setError('密码长度不能超过 72 字节');
      return;
    }
    setSaving(true);
    setError(null);
    try {
      const res = await resetAdminUserPassword(user.id, password);
      await onSuccess(res.message || `已重置「${user.email}」的登录密码并解除登录限制`);
      onClose();
    } catch (err) {
      setError(err instanceof Error ? err.message : '重置密码失败');
    } finally {
      setSaving(false);
    }
  };

  return (
    <AdminModal open={user !== null} onClose={() => { if (!saving) onClose(); }}>
      <div className="p-6">
        <div className="mb-4 border-b border-zinc-100 pb-3">
          <h3 className="text-sm font-semibold text-zinc-950">重置用户登录密码</h3>
          {user && (
            <p className="mt-0.5 text-xs text-zinc-500">
              目标账号：{user.nickname || user.email}（{user.email}）
            </p>
          )}
        </div>
        <form onSubmit={(e) => void handleSubmit(e)} className="space-y-3 text-xs">
          <label className="block">
            <span className="mb-1 block font-medium text-zinc-900">新密码（8～72 字节） *</span>
            <div className="relative flex items-center">
              <input
                type={showPassword ? 'text' : 'password'}
                required
                autoComplete="new-password"
                value={password}
                onChange={(e) => {
                  setPassword(e.target.value);
                  if (error) setError(null);
                }}
                placeholder="请输入不少于 8 位的新密码"
                className={`${ADMIN_INPUT_CLASS} pr-9`}
              />
              <button
                type="button"
                onClick={() => setShowPassword((prev) => !prev)}
                aria-label={showPassword ? '隐藏密码' : '显示密码'}
                className="absolute right-2.5 text-zinc-400 hover:text-zinc-700"
              >
                {showPassword ? <EyeOff className="h-3.5 w-3.5" /> : <Eye className="h-3.5 w-3.5" />}
              </button>
            </div>
          </label>
          <p className="text-[11px] leading-relaxed text-zinc-500">
            提交后将同步吊销该账号的旧会话，并自动解除密码登录失败锁定。
          </p>
          {error && (
            <div className="rounded-md border border-red-200 bg-red-50 px-3 py-2 text-xs text-red-700">
              {error}
            </div>
          )}
          <div className="flex justify-end gap-2 pt-2">
            <button
              type="button"
              disabled={saving}
              onClick={onClose}
              className={ADMIN_BTN_SECONDARY}
            >
              取消
            </button>
            <button type="submit" disabled={saving} className={ADMIN_BTN_PRIMARY}>
              {saving ? '提交中...' : '确认重置并解锁'}
            </button>
          </div>
        </form>
      </div>
    </AdminModal>
  );
}
