import ErrorNotice from '@client/shared/ui/ErrorNotice';
import { describeServiceError, type ServiceMessage } from '@client/shared/i18n/serviceError';
import type { AdminIdentity } from '@shared/contracts/admin';
import { useState, type FormEvent } from 'react';
import { Eye, EyeOff } from 'lucide-react';
import { AdminApiError, loginAdmin } from '../api/adminClient';

interface Props {
  passwordConfigured?: boolean;
  onSuccess: (admin: AdminIdentity) => void;
  onExitToApp: () => void;
}

/** 独立管理后台登录界面（仅面向 jinzhuo 管理员，与普通用户工作区严格隔离）。 */
export function AdminLoginScreen({ passwordConfigured = true, onSuccess, onExitToApp }: Props) {
  const [username, setUsername] = useState('jinzhuo');
  const [password, setPassword] = useState('');
  const [showPassword, setShowPassword] = useState(false);
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState('');
  const [issue, setIssue] = useState<ServiceMessage>();
  const [missingPasswordConfig, setMissingPasswordConfig] = useState(false);

  const handleSubmit = async (event: FormEvent) => {
    event.preventDefault();
    if (!username.trim() || !password) {
      setIssue(undefined);
      setError('请输入管理员账号与密码');
      return;
    }
    setSubmitting(true);
    setError('');
    setIssue(undefined);
    setMissingPasswordConfig(false);
    try {
      const res = await loginAdmin(username.trim(), password);
      onSuccess(res.admin);
    } catch (err: unknown) {
      const described = describeServiceError(err);
      setIssue(described);
      if (err instanceof AdminApiError) {
        if (err.status === 503) setMissingPasswordConfig(true);
        const extra = err.remainingAttempts !== undefined ? `（还可尝试 ${err.remainingAttempts} 次）` : '';
        setError(`${err.message}${extra}`);
      } else if (described.key === 'serviceErrors.network') {
        setError('无法连接服务器，请检查网络连接或代理设置后重试');
      } else if (described.key === 'serviceErrors.timeout') {
        setError('登录请求超时，请检查网络连接后重试');
      } else {
        setError(err instanceof Error ? err.message : '登录失败，请稍后重试');
      }
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <div className="admin-console-root min-h-screen w-full bg-[#FAFAFB] text-zinc-950 flex flex-col items-center justify-center px-4 py-10">
      <div className="w-full max-w-[380px] flex flex-col items-center">
        {/* 顶部独立品牌标识 */}
        <div className="mb-6 flex items-center gap-2">
          <span
            aria-hidden="true"
            className="size-6 shrink-0 bg-zinc-950 [mask:url('/app_logo.png')_center/contain_no-repeat]"
          />
          <span className="text-[15px] font-semibold tracking-tight text-zinc-950">云图后台</span>
        </div>

        {/* 居中极简登录卡片 */}
        <div className="w-full rounded-xl border border-zinc-200/90 bg-white p-6 sm:p-7 shadow-xs">
          <div className="mb-5">
            <h1 className="text-xl font-semibold tracking-tight text-zinc-950">登录</h1>
            <p className="mt-1.5 text-[13px] leading-relaxed text-zinc-500">
              请输入管理员账号与密钥以进入控制台
            </p>
          </div>

          <form onSubmit={handleSubmit} className="space-y-4">
            <div className="space-y-1.5">
              <label htmlFor="admin-username" className="block text-[13px] font-medium text-zinc-900">
                管理员账号
              </label>
              <input
                id="admin-username"
                type="text"
                autoComplete="username"
                value={username}
                onChange={(e) => setUsername(e.target.value)}
                placeholder="jinzhuo"
                className="w-full h-9 rounded-md border border-zinc-200 bg-white px-3 text-sm text-zinc-950 placeholder:text-zinc-400 shadow-2xs transition focus:outline-none focus:border-zinc-400 focus:ring-2 focus:ring-zinc-900/10"
              />
            </div>

            <div className="space-y-1.5">
              <label htmlFor="admin-password" className="block text-[13px] font-medium text-zinc-900">
                密码
              </label>
              <div className="relative">
                <input
                  id="admin-password"
                  type={showPassword ? 'text' : 'password'}
                  autoComplete="current-password"
                  value={password}
                  onChange={(e) => setPassword(e.target.value)}
                  placeholder="••••••••"
                  className="w-full h-9 rounded-md border border-zinc-200 bg-white pl-3 pr-9 text-sm text-zinc-950 placeholder:text-zinc-400 shadow-2xs transition focus:outline-none focus:border-zinc-400 focus:ring-2 focus:ring-zinc-900/10"
                />
                <button
                  type="button"
                  onClick={() => setShowPassword((prev) => !prev)}
                  aria-label={showPassword ? '隐藏密码' : '显示密码'}
                  className="absolute inset-y-0 right-0 flex items-center px-2.5 text-zinc-400 hover:text-zinc-700 transition-colors"
                >
                  {showPassword ? <Eye className="h-4 w-4" /> : <EyeOff className="h-4 w-4" />}
                </button>
              </div>
            </div>

            {(error || !passwordConfigured) && (
              <div className="space-y-2">
                <ErrorNotice issue={issue} reason={error || '管理后台尚未配置初始密钥。'} />
                {(missingPasswordConfig || !passwordConfigured) && (
                  <div className="rounded-md border border-red-200 bg-white p-2.5 text-[11px] leading-relaxed text-zinc-700">
                    <div className="font-semibold text-zinc-900">首次初始化管理员密钥：</div>
                    <div className="mt-1">1. 在项目根目录执行：</div>
                    <code className="mt-1 block break-all rounded bg-zinc-900 px-2.5 py-1.5 font-mono text-[10px] text-emerald-300">
                      go run ./src/backend/cmd/api hash-password &apos;你的管理员密码&apos;
                    </code>
                    <div className="mt-1.5">
                      2. 将输出的 <code className="text-zinc-900 font-semibold">BEIKE_ADMIN_PASSWORD_HASH=...</code> 写入 <code className="text-zinc-900 font-semibold">.env</code> 后重启服务即可登录。
                    </div>
                  </div>
                )}
              </div>
            )}

            <button
              type="submit"
              disabled={submitting}
              className="w-full h-9 rounded-md bg-zinc-900 text-white font-medium text-sm hover:bg-zinc-800 transition-colors disabled:opacity-50 shadow-2xs"
            >
              {submitting ? '正在校验权限…' : '登录'}
            </button>
          </form>

          <div className="mt-5 text-center text-xs leading-relaxed text-zinc-500">
            <p>仅限授权管理员登录，与创作端完全隔离</p>
            <button
              type="button"
              onClick={onExitToApp}
              className="mt-1.5 inline-block underline underline-offset-4 text-zinc-600 hover:text-zinc-950 transition-colors"
            >
              返回官网首页
            </button>
          </div>
        </div>
      </div>
    </div>
  );
}
