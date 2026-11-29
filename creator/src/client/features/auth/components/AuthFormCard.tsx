import ErrorNotice from '@client/shared/ui/ErrorNotice';
import { Check, Eye, EyeOff, Loader2 } from 'lucide-react';
import { useAuthForm } from "./useAuthForm";
import type { AuthFormCardProps } from "./useAuthForm";

const INPUT_BASE_CLASS =
  'h-[44px] w-full rounded-[12px] border border-transparent bg-[#F4F5F7] px-4 text-[13.5px] text-zinc-950 placeholder:text-zinc-400 transition-all focus:border-zinc-900/20 focus:bg-white focus:outline-none focus:ring-[3px] focus:ring-zinc-900/[0.06] dark:bg-white/[0.06] dark:text-zinc-50 dark:placeholder:text-zinc-500 dark:focus:border-white/20 dark:focus:bg-white/[0.09] dark:focus:ring-white/10';

/** 现有账号通过密码登录创作工作台。 */
export default function AuthFormCard(props: AuthFormCardProps) {
  const {
    handleSubmit, accountInputRef, account, setAccount, error, errorIssue, errorCode, setError,
    lockoutSec, showPassword, password, setPassword, setShowPassword, showAgreementQuickAction,
    setAgreedTerms, setTermsHighlight, executeAuthSubmit, notice, submitting, termsHighlight,
    agreedTerms, enterpriseMode, enterpriseDisabledHint,
  } = useAuthForm(props);

  return (
    <div className="flex h-full w-full flex-col justify-center px-6 pt-10 pb-7 sm:px-9 sm:pt-10 sm:pb-8">
      {/* 居中品牌徽标与主副标题 */}
      <div className="mb-6 flex flex-col items-center text-center">
        <img
          src="/app_logo.png"
          alt="贝壳AGI"
          className="h-11 w-11 object-contain drop-shadow-[0_4px_12px_rgba(239,68,68,0.18)]"
        />
        <h2
          style={{ textWrap: 'balance' }}
          className="mt-3 text-[1.375rem] font-semibold leading-[1.25] tracking-[-0.03em] text-zinc-950 dark:text-zinc-50"
        >
          欢迎使用贝壳AGI
        </h2>
        <p
          style={{ textWrap: 'pretty' }}
          className="mt-1.5 text-[0.8125rem] leading-[1.6] text-zinc-500 dark:text-zinc-400"
        >
          {enterpriseMode ? '支持内部工号、合作方手机号或授权邮箱登录' : '使用已有账号的邮箱与密码登录工作台'}
        </p>
      </div>

      <form onSubmit={handleSubmit} noValidate className="space-y-3">
        {enterpriseDisabledHint && !error && (
          <div className="rounded-[11px] border border-amber-500/25 bg-amber-500/[0.08] px-3.5 py-2 text-[12px] leading-relaxed text-amber-700 dark:text-amber-300">
            {enterpriseDisabledHint}
          </div>
        )}
        {/* 账号/邮箱输入框 */}
        <div>
          <input
            ref={accountInputRef}
            id="auth-email"
            type={enterpriseMode ? 'text' : 'email'}
            required
            autoComplete={enterpriseMode ? 'username' : 'email'}
            aria-label={enterpriseMode ? '内部工号、手机号或邮箱' : '邮箱地址'}
            value={account}
            onChange={(e) => {
              setAccount(e.target.value);
              if (error) setError(null);
            }}
            placeholder={enterpriseMode ? '请输入内部工号、手机号或邮箱' : '请输入邮箱地址'}
            className={INPUT_BASE_CLASS}
          />
        </div>

        <div className="relative flex items-center">
          <input
            id="auth-password"
            type={showPassword ? 'text' : 'password'}
            required
            autoComplete="current-password"
            aria-label="登录密码"
            value={password}
            onChange={(e) => {
              setPassword(e.target.value);
              if (error) setError(null);
            }}
            placeholder="请输入登录密码"
            className={`${INPUT_BASE_CLASS} pr-11`}
          />
          <div className="absolute right-3 top-1/2 flex -translate-y-1/2 items-center gap-1.5">
            <button
              type="button"
              onClick={() => setShowPassword((prev) => !prev)}
              aria-label={showPassword ? '隐藏密码' : '显示密码'}
              className="inline-flex h-7 w-7 items-center justify-center rounded-full text-zinc-400 transition-colors hover:bg-zinc-200/70 hover:text-zinc-800 dark:text-zinc-400 dark:hover:bg-white/10 dark:hover:text-zinc-100"
            >
              {showPassword ? <EyeOff className="h-3.5 w-3.5" /> : <Eye className="h-3.5 w-3.5" />}
            </button>
          </div>
        </div>
        {error && <ErrorNotice issue={errorIssue} reason={error} />}
        {notice && (
          <div className="rounded-[11px] border border-emerald-500/25 bg-emerald-500/[0.08] px-3.5 py-2 text-[12px] text-emerald-700 dark:text-emerald-300">
            {notice}
          </div>
        )}

        {/* 主操作胶囊按钮 */}
        <div className="pt-1">
          <button
            type="submit"
            disabled={submitting || lockoutSec > 0}
            className="inline-flex min-h-[2.75rem] w-full items-center justify-center gap-2 rounded-full bg-zinc-950 px-4 py-2.5 text-[0.875rem] font-semibold leading-[1.2] text-white shadow-[0_10px_24px_-10px_rgba(0,0,0,0.45)] transition hover:bg-zinc-800 disabled:cursor-not-allowed disabled:opacity-50 dark:bg-white dark:text-zinc-950 dark:hover:bg-zinc-200"
          >
            {submitting && <Loader2 className="h-4 w-4 animate-spin" />}
            <span>
              {lockoutSec > 0 ? `请等待 ${lockoutSec}s 后重试` : '登录'}
            </span>
          </button>
        </div>
      </form>

      {/* 底部服务条款与隐私政策勾选栏 */}
      {!enterpriseMode && (
        <div
          className={`mt-4 flex items-start gap-2 rounded-lg px-1 py-0.5 text-[11.5px] leading-relaxed transition-colors ${
            termsHighlight
              ? 'bg-rose-500/[0.06] text-rose-600 dark:text-rose-300'
              : 'text-zinc-400 dark:text-zinc-500'
          }`}
        >
          <button
            type="button"
            role="checkbox"
            aria-checked={agreedTerms}
            aria-label="同意服务条款与隐私政策"
            onClick={() => {
              setAgreedTerms((prev) => !prev);
              setTermsHighlight(false);
              if (errorCode === 'TERMS_NOT_AGREED') setError(null);
            }}
            className={`mt-0.5 inline-flex h-[15px] w-[15px] shrink-0 items-center justify-center rounded-[4px] border transition-colors ${
              agreedTerms
                ? 'border-zinc-950 bg-zinc-950 text-white dark:border-white dark:bg-white dark:text-zinc-950'
                : termsHighlight
                  ? 'border-rose-500 bg-white dark:bg-transparent'
                  : 'border-zinc-300 bg-white hover:border-zinc-500 dark:border-zinc-700 dark:bg-transparent dark:hover:border-zinc-500'
            }`}
          >
            {agreedTerms && <Check className="h-2.5 w-2.5" strokeWidth={3} />}
          </button>
          <span className="select-none">
            已阅读并同意
            <a
              href="/terms"
              target="_blank"
              rel="noopener noreferrer"
              className="mx-0.5 text-zinc-600 underline-offset-2 transition-colors hover:text-zinc-950 hover:underline dark:text-zinc-300 dark:hover:text-white"
            >
              《服务条款》
            </a>
            和
            <a
              href="/privacy"
              target="_blank"
              rel="noopener noreferrer"
              className="mx-0.5 text-zinc-600 underline-offset-2 transition-colors hover:text-zinc-950 hover:underline dark:text-zinc-300 dark:hover:text-white"
            >
              《隐私政策》
            </a>
            {showAgreementQuickAction && (
              <button
                type="button"
                onClick={() => {
                  setAgreedTerms(true);
                  setTermsHighlight(false);
                  void executeAuthSubmit(true);
                }}
                className="shrink-0 rounded-full bg-rose-600 px-2.5 py-0.5 text-[11px] font-semibold text-white transition hover:bg-rose-700"
              >
                同意并继续
              </button>
            )}
          </span>
        </div>
      )}
    </div>
  );
}
