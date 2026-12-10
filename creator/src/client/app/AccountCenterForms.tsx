import { useRef, useState, type FormEvent } from 'react';
import { KeyRound, ShieldAlert, Upload, UserCheck } from 'lucide-react';
import {
  changeUserPassword,
  updateUserProfile,
  type AuthUserSummary,
} from '@client/shared/api/authClient';
import {
  CREATOR_NAME_LIMIT,
  CREATOR_SIGNATURE_LIMIT,
  useCreatorProfile,
} from '@client/features/settings/hooks/useCreatorProfile';
import { AvatarBadge, resolveAccountDisplayName } from './AccountCenterTabs';

const FIELD_CLASS =
  'w-full h-9 rounded-lg border border-slate-200 bg-white px-3 text-sm text-slate-900 outline-none transition focus:border-slate-900 disabled:bg-slate-100 disabled:text-slate-500 dark:border-white/15 dark:bg-[#1b1b20] dark:text-white dark:focus:border-white/40 dark:disabled:bg-white/[0.04] dark:disabled:text-zinc-500';

async function compressAvatarFile(file: File): Promise<string> {
  const bitmap = await createImageBitmap(file);
  const size = 128;
  const canvas = document.createElement('canvas');
  canvas.width = size;
  canvas.height = size;
  const ctx = canvas.getContext('2d');
  if (!ctx) {
    bitmap.close();
    throw new Error('无法读取头像画布');
  }
  const scale = Math.max(size / bitmap.width, size / bitmap.height);
  const width = bitmap.width * scale;
  const height = bitmap.height * scale;
  ctx.drawImage(bitmap, (size - width) / 2, (size - height) / 2, width, height);
  bitmap.close();
  return canvas.toDataURL('image/jpeg', 0.82);
}

export function AccountProfileFormTab({
  user,
  onSaved,
  onCancel,
  showToast,
}: {
  user: AuthUserSummary;
  onSaved: () => Promise<void>;
  onCancel: () => void;
  showToast: (msg: string) => void;
}) {
  const { profile, saveProfile } = useCreatorProfile();
  const isAdmin = user.role === 'admin';
  const isCUser = user.accountType === 'c_user';
  const fileInputRef = useRef<HTMLInputElement>(null);

  const [avatar, setAvatar] = useState(user.avatar || profile.avatar || '');
  const [nickname, setNickname] = useState(resolveAccountDisplayName(user, profile.name));
  const [phone, setPhone] = useState(user.phone || '');
  const [email, setEmail] = useState(user.email || '');
  const [department, setDepartment] = useState(user.department || '');
  const [title, setTitle] = useState(user.title || '');
  const [bio, setBio] = useState(user.signature ?? profile.signature ?? '');
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState('');

  const handleSubmit = async (e: FormEvent) => {
    e.preventDefault();
    setError('');
    const trimmedName = nickname.trim().slice(0, CREATOR_NAME_LIMIT);
    if (!trimmedName) {
      setError('请输入姓名或昵称');
      return;
    }
    const trimmedEmail = email.trim();
    if (trimmedEmail && !/^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(trimmedEmail)) {
      setError('邮箱格式不正确');
      return;
    }
    setSaving(true);
    try {
      await updateUserProfile({
        nickname: trimmedName,
        email: trimmedEmail,
        phone: phone.trim(),
        department: department.trim(),
        title: title.trim(),
        signature: bio.trim().slice(0, CREATOR_SIGNATURE_LIMIT),
        ...(avatar ? { avatar } : {}),
      });
      saveProfile({
        name: trimmedName,
        signature: bio.trim().slice(0, CREATOR_SIGNATURE_LIMIT),
        ...(avatar ? { avatar } : {}),
      });
      await onSaved();
      showToast('个人资料已保存');
    } catch (err) {
      setError(err instanceof Error ? err.message : '保存资料失败');
    } finally {
      setSaving(false);
    }
  };

  return (
    <form onSubmit={handleSubmit} className="space-y-4">
      <div className="flex flex-col items-center gap-2.5 rounded-xl border border-slate-200 bg-slate-50/80 py-3.5 dark:border-white/10 dark:bg-white/[0.03]">
        <AvatarBadge src={avatar} name={nickname || '用'} size={72} />
        <input
          ref={fileInputRef}
          type="file"
          accept="image/*"
          className="sr-only"
          onChange={(event) => {
            const file = event.target.files?.[0];
            event.target.value = '';
            if (!file) return;
            if (file.size > 2 * 1024 * 1024) {
              setError('头像图片不能超过 2MB');
              return;
            }
            void compressAvatarFile(file)
              .then((dataUrl) => {
                setAvatar(dataUrl);
                showToast('头像已预览，点击「保存基本资料」生效');
              })
              .catch(() => setError('读取头像图片失败'));
          }}
        />
        <button
          type="button"
          onClick={() => fileInputRef.current?.click()}
          className="inline-flex h-7 items-center gap-1.5 rounded-md border border-slate-200 bg-white px-3 text-xs font-medium text-slate-700 hover:bg-slate-50 dark:border-white/15 dark:bg-white/5 dark:text-zinc-200 dark:hover:bg-white/10"
        >
          <Upload className="h-3.5 w-3.5" />
          <span>更换头像</span>
        </button>
      </div>

      <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
        <label className="block space-y-1 text-xs font-medium text-slate-700 dark:text-zinc-300">
          <span>登录账号（不可修改）</span>
          <input type="text" value={user.username || user.email || ''} disabled className={FIELD_CLASS} />
        </label>
        <label className="block space-y-1 text-xs font-medium text-slate-700 dark:text-zinc-300">
          <span>姓名 / 昵称</span>
          <input type="text" value={nickname} maxLength={CREATOR_NAME_LIMIT} onChange={(e) => setNickname(e.target.value)} className={FIELD_CLASS} />
        </label>
        <label className="block space-y-1 text-xs font-medium text-slate-700 dark:text-zinc-300">
          <span>联系电话</span>
          <input type="text" value={phone} onChange={(e) => setPhone(e.target.value)} className={FIELD_CLASS} />
        </label>
        <label className="block space-y-1 text-xs font-medium text-slate-700 dark:text-zinc-300">
          <span>工作邮箱</span>
          <input type="email" value={email} onChange={(e) => setEmail(e.target.value)} className={FIELD_CLASS} />
        </label>
        {!isCUser && (
          <>
            <label className="block space-y-1 text-xs font-medium text-slate-700 dark:text-zinc-300">
              <span>所属部门</span>
              <input type="text" value={department} disabled={!isAdmin} onChange={(e) => setDepartment(e.target.value)} className={FIELD_CLASS} />
            </label>
            <label className="block space-y-1 text-xs font-medium text-slate-700 dark:text-zinc-300">
              <span>岗位职务</span>
              <input type="text" value={title} disabled={!isAdmin} onChange={(e) => setTitle(e.target.value)} className={FIELD_CLASS} />
            </label>
          </>
        )}
      </div>

      <label className="block space-y-1 text-xs font-medium text-slate-700 dark:text-zinc-300">
        <span>个人职责简介</span>
        <textarea
          rows={2}
          maxLength={CREATOR_SIGNATURE_LIMIT}
          value={bio}
          onChange={(e) => setBio(e.target.value)}
          className="w-full rounded-lg border border-slate-200 bg-white px-3 py-2 text-sm text-slate-900 outline-none transition focus:border-slate-900 dark:border-white/15 dark:bg-[#1b1b20] dark:text-white dark:focus:border-white/40"
        />
      </label>

      {error && <p role="alert" className="text-xs text-rose-600 dark:text-rose-400">{error}</p>}

      <div className="flex justify-center gap-3 pt-1">
        <button
          type="button"
          onClick={onCancel}
          className="inline-flex h-8 items-center rounded-lg border border-slate-200 bg-white px-4 text-xs font-medium text-slate-700 hover:bg-slate-50 dark:border-white/15 dark:bg-white/5 dark:text-zinc-200"
        >
          取消
        </button>
        <button
          type="submit"
          disabled={saving}
          className="inline-flex h-8 items-center gap-1.5 rounded-lg bg-[#1677ff] px-4 text-xs font-medium text-white hover:bg-[#1668dc] disabled:opacity-50"
        >
          <UserCheck className="h-3.5 w-3.5" />
          <span>{saving ? '保存中…' : '保存基本资料'}</span>
        </button>
      </div>
    </form>
  );
}

export function AccountSecurityTab({
  user,
  onPasswordChanged,
  onCancel,
}: {
  user: AuthUserSummary;
  onPasswordChanged: () => Promise<void>;
  onCancel?: () => void;
}) {
  const [oldPassword, setOldPassword] = useState('');
  const [newPassword, setNewPassword] = useState('');
  const [confirmPassword, setConfirmPassword] = useState('');
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState('');

  const handleSubmit = async (e: FormEvent) => {
    e.preventDefault();
    setError('');
    if (!oldPassword || !newPassword) {
      setError('请输入当前密码与新登录密码');
      return;
    }
    if (newPassword !== confirmPassword) {
      setError('两次输入的新密码不一致');
      return;
    }
    const minLen = user.accountType === 'c_user' ? 8 : 6;
    if (newPassword.length < minLen) {
      setError(`新密码长度不少于 ${minLen} 位`);
      return;
    }
    setSaving(true);
    try {
      await changeUserPassword(oldPassword, newPassword);
      setOldPassword('');
      setNewPassword('');
      setConfirmPassword('');
      await onPasswordChanged();
    } catch (err) {
      setError(err instanceof Error ? err.message : '修改密码失败');
    } finally {
      setSaving(false);
    }
  };

  return (
    <div className="mx-auto max-w-[420px] space-y-4 py-1">
      {user.mustChangePwd ? (
        <div className="flex items-start gap-2 rounded-lg border border-amber-300/80 bg-amber-50 px-3.5 py-2.5 text-xs text-amber-900 dark:border-amber-400/30 dark:bg-amber-500/15 dark:text-amber-200">
          <ShieldAlert className="mt-0.5 h-4 w-4 shrink-0" />
          <span>当前账号仍在使用系统初始密码，请立即修改密码以保障数据安全</span>
        </div>
      ) : (
        <div className="flex items-start gap-2 rounded-lg border border-blue-200/80 bg-blue-50 px-3.5 py-2.5 text-xs text-blue-800 dark:border-blue-400/25 dark:bg-blue-500/15 dark:text-blue-200">
          <KeyRound className="mt-0.5 h-4 w-4 shrink-0" />
          <span>建议定期更换高强度密码，修改成功后需重新登录</span>
        </div>
      )}

      <form onSubmit={handleSubmit} className="space-y-3">
        <label className="block space-y-1 text-xs font-medium text-slate-700 dark:text-zinc-300">
          <span>当前登录密码</span>
          <input type="password" value={oldPassword} onChange={(e) => setOldPassword(e.target.value)} className={FIELD_CLASS} autoComplete="current-password" />
        </label>
        <label className="block space-y-1 text-xs font-medium text-slate-700 dark:text-zinc-300">
          <span>新登录密码</span>
          <input type="password" value={newPassword} onChange={(e) => setNewPassword(e.target.value)} className={FIELD_CLASS} autoComplete="new-password" />
        </label>
        <label className="block space-y-1 text-xs font-medium text-slate-700 dark:text-zinc-300">
          <span>确认新密码</span>
          <input type="password" value={confirmPassword} onChange={(e) => setConfirmPassword(e.target.value)} className={FIELD_CLASS} autoComplete="new-password" />
        </label>
        {error && <p role="alert" className="text-xs text-rose-600 dark:text-rose-400">{error}</p>}
        <div className="flex justify-center gap-3 pt-2">
          {onCancel && !user.mustChangePwd && (
            <button
              type="button"
              onClick={onCancel}
              className="inline-flex h-8 items-center rounded-lg border border-slate-200 bg-white px-4 text-xs font-medium text-slate-700 hover:bg-slate-50 dark:border-white/15 dark:bg-white/5 dark:text-zinc-200"
            >
              取消
            </button>
          )}
          <button
            type="submit"
            disabled={saving}
            className="inline-flex h-8 items-center rounded-lg bg-[#1677ff] px-4 text-xs font-medium text-white hover:bg-[#1668dc] disabled:opacity-50"
          >
            {saving ? '保存中…' : '确认修改密码'}
          </button>
        </div>
      </form>
    </div>
  );
}
