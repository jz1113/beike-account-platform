import ErrorNotice from '@client/shared/ui/ErrorNotice';
import { Check, Eye, EyeOff, KeyRound, Loader2, Mail } from 'lucide-react';
import { useAuthForm, OTP_LENGTH } from "./useAuthForm";
import type { AuthFormCardProps } from "./useAuthForm";
export type { AuthFormMode } from "./useAuthForm";

const INPUT_BASE_CLASS =
  'h-[44px] w-full rounded-[12px] border border-transparent bg-[#F4F5F7] px-4 text-[13.5px] text-zinc-950 placeholder:text-zinc-400 transition-all focus:border-zinc-900/20 focus:bg-white focus:outline-none focus:ring-[3px] focus:ring-zinc-900/[0.06] dark:bg-white/[0.06] dark:text-zinc-50 dark:placeholder:text-zinc-500 dark:focus:border-white/20 dark:focus:bg-white/[0.09] dark:focus:ring-white/10';

/**
 * 弹窗右侧认证表单面板：
 * 支持邮箱密码登录、邮箱验证码免密登录、账号注册与内联密码重置，以及协议阅读确认。
 */
export default function AuthFormCard(props: AuthFormCardProps) {
  const {
    title, subtitle, handleSubmit, emailInputRef, email, setEmail, error, errorIssue, errorCode,
    setError, needOtp, otpInputRef, otpCode, setOtpCode, sendingCode, cooldown, lockoutSec,
    smtpMissingForOtp, handleSendCode, isCodeLogin, needPasswordField, passwordInputRef, showPassword, needPasswordSetup, isReset,
    isRegister, password, setPassword, mode, setShowPassword, onModeChange, nickname,
    setNickname, showAgreementQuickAction, emailConflictLoginReady, switchToPasswordLoginAndSubmit,
    setAgreedTerms, setTermsHighlight, executeAuthSubmit, notice, submitting,
    authPolicy, setLoginMethod, requireAgreement, termsHighlight, agreedTerms,
    isEnterprise, allowAccountIdentifier, enterpriseDisabledHint,
  } = useAuthForm(props);
  const isPasswordLocked = mode === 'login' && !isCodeLogin && lockoutSec > 0;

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
          {title}
        </h2>
        <p
          style={{ textWrap: 'pretty' }}
          className="mt-1.5 text-[0.8125rem] leading-[1.6] text-zinc-500 dark:text-zinc-400"
        >
          {subtitle}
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
            ref={emailInputRef}
            id="auth-email"
            type={allowAccountIdentifier ? 'text' : 'email'}
            required
            autoComplete={allowAccountIdentifier ? 'username' : 'email'}
            aria-label={allowAccountIdentifier ? '内部工号、手机号或邮箱' : '邮箱地址'}
            value={email}
            onChange={(e) => {
              setEmail(e.target.value);
              if (error) setError(null);
            }}
            placeholder={allowAccountIdentifier ? '请输入内部工号、手机号或邮箱' : '请输入邮箱地址'}
            className={INPUT_BASE_CLASS}
          />
        </div>

        {/* 一体化验证码输入框（内嵌右侧竖线分隔「发送验证码」） */}
        {needOtp && (
          <div className="space-y-1.5">
            <div className="relative flex items-center">
              <input
                ref={otpInputRef}
                id="auth-otp"
                type="text"
                inputMode="numeric"
                autoComplete="one-time-code"
                maxLength={OTP_LENGTH}
                aria-label="6 位邮箱验证码"
                value={otpCode}
                onChange={(e) => {
                  const digits = e.target.value.replace(/\D/g, '').slice(0, OTP_LENGTH);
                  setOtpCode(digits);
                  if (error) setError(null);
                }}
                placeholder="请输入验证码"
                className={`${INPUT_BASE_CLASS} pr-28 tracking-[0.08em]`}
              />
              <div className="absolute right-3.5 top-1/2 flex -translate-y-1/2 items-center gap-2.5">
                <span aria-hidden="true" className="h-3.5 w-px bg-zinc-300/90 dark:bg-white/15" />
                <button
                  type="button"
                  disabled={sendingCode || cooldown > 0 || smtpMissingForOtp}
                  onClick={handleSendCode}
                  className="text-[12.5px] font-medium whitespace-nowrap text-[#5B5BD6] transition-opacity hover:text-[#4343B8] disabled:cursor-not-allowed disabled:opacity-45 dark:text-indigo-400 dark:hover:text-indigo-300"
                >
                  {sendingCode ? '发送中…' : cooldown > 0 ? `${cooldown}s 后重发` : '发送验证码'}
                </button>
              </div>
            </div>

            {smtpMissingForOtp && (
              <p className="px-1 text-[11.5px] leading-relaxed text-amber-600 dark:text-amber-400">
                {isCodeLogin
                  ? '当前环境尚未配置邮件发信服务，请点击下方按钮切换「密码登录」。'
                  : isReset
                    ? '当前服务器尚未配置邮件发信服务，请联系管理员在后台「用户管理」中为您重置密码或解除登录限制。'
                    : '服务端尚未配置 SMTP 邮件服务器，请联系管理员在后台完成配置。'}
              </p>
            )}
          </div>
        )}

        {/* 密码输入框（含可见性切换与登录态内联忘记密码） */}
        {needPasswordField && (
          <div>
            <div className="relative flex items-center">
              <input
                ref={passwordInputRef}
                id="auth-password"
                type={showPassword ? 'text' : 'password'}
                required
                autoComplete={needPasswordSetup ? 'new-password' : 'current-password'}
                aria-label={isReset ? '新密码' : isRegister ? '设置密码' : '登录密码'}
                value={password}
                onChange={(e) => {
                  setPassword(e.target.value);
                  if (error) setError(null);
                }}
                placeholder={
                  isReset
                    ? '请输入新密码（至少 8 位）'
                    : isRegister
                      ? '设置登录密码（至少 8 位）'
                      : '请输入登录密码'
                }
                className={`${INPUT_BASE_CLASS} ${!isEnterprise && mode === 'login' ? 'pr-28' : 'pr-11'}`}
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
                {!isEnterprise && mode === 'login' && (
                  <>
                    <span aria-hidden="true" className="h-3.5 w-px bg-zinc-300/90 dark:bg-white/15" />
                    <button
                      type="button"
                      onClick={() => onModeChange('reset')}
                      className="pr-0.5 text-[12px] font-medium whitespace-nowrap text-zinc-500 transition-colors hover:text-zinc-900 dark:text-zinc-400 dark:hover:text-zinc-100"
                    >
                      忘记密码
                    </button>
                  </>
                )}
              </div>
            </div>
          </div>
        )}

        {/* 注册可选昵称 */}
        {isRegister && (
          <div>
            <input
              id="auth-nickname"
              type="text"
              value={nickname}
              onChange={(e) => setNickname(e.target.value)}
              maxLength={40}
              aria-label="创作者昵称（选填）"
              placeholder="创作者昵称（选填，默认取邮箱前缀）"
              className={INPUT_BASE_CLASS}
            />
          </div>
        )}

        {/* 错误与状态反馈条 */}
        {error && (
          <div className="space-y-2">
            <ErrorNotice issue={errorIssue} reason={error} />
            {emailConflictLoginReady && isRegister && (
              <button
                type="button"
                onClick={switchToPasswordLoginAndSubmit}
                className="inline-flex h-9 w-full items-center justify-center rounded-[11px] border border-zinc-300/90 bg-zinc-50 px-3 text-[12.5px] font-medium text-zinc-900 transition hover:bg-zinc-100 dark:border-white/15 dark:bg-white/[0.06] dark:text-zinc-100 dark:hover:bg-white/[0.12]"
              >
                该邮箱已注册，直接登录 →
              </button>
            )}
            {isPasswordLocked && authPolicy.smtpConfigured && (
              <button
                type="button"
                onClick={() => setLoginMethod('code')}
                className="inline-flex h-9 w-full items-center justify-center rounded-[11px] border border-zinc-300/90 bg-zinc-50 px-3 text-[12.5px] font-medium text-zinc-900 transition hover:bg-zinc-100 dark:border-white/15 dark:bg-white/[0.06] dark:text-zinc-100 dark:hover:bg-white/[0.12]"
              >
                改用邮箱验证码免密登录 →
              </button>
            )}
          </div>
        )}
        {notice && (
          <div className="rounded-[11px] border border-emerald-500/25 bg-emerald-500/[0.08] px-3.5 py-2 text-[12px] text-emerald-700 dark:text-emerald-300">
            {notice}
          </div>
        )}

        {/* 主操作胶囊按钮 */}
        <div className="pt-1">
          <button
            type="submit"
            disabled={submitting || smtpMissingForOtp || isPasswordLocked}
            className="inline-flex min-h-[2.75rem] w-full items-center justify-center gap-2 rounded-full bg-zinc-950 px-4 py-2.5 text-[0.875rem] font-semibold leading-[1.2] text-white shadow-[0_10px_24px_-10px_rgba(0,0,0,0.45)] transition hover:bg-zinc-800 disabled:cursor-not-allowed disabled:opacity-50 dark:bg-white dark:text-zinc-950 dark:hover:bg-zinc-200"
          >
            {submitting && <Loader2 className="h-4 w-4 animate-spin" />}
            <span>
              {isPasswordLocked
                ? `请等待 ${lockoutSec}s 后重试`
                : isReset
                  ? '确认重置并登录'
                  : isRegister
                    ? '注册并进入工作台'
                    : '登录'}
            </span>
          </button>
        </div>
      </form>

      {isEnterprise && (
        <p
          data-testid="enterprise-forgot-password-hint"
          className="mt-4 rounded-[11px] bg-zinc-100/80 px-3.5 py-2.5 text-center text-[12px] leading-relaxed text-zinc-500 dark:bg-white/[0.05] dark:text-zinc-400"
        >
          内部员工 / 合作供应商忘记密码，请联系管理员重置
        </p>
      )}

      {!isEnterprise && (
        <>
          <div className="my-3.5 flex items-center gap-3 text-[11.5px] text-zinc-300 dark:text-zinc-600">
            <span className="h-px flex-1 bg-zinc-200/80 dark:bg-white/[0.08]" />
            <span>或</span>
            <span className="h-px flex-1 bg-zinc-200/80 dark:bg-white/[0.08]" />
          </div>

          {mode === 'login' ? (
        <div className="space-y-3">
          {authPolicy.smtpConfigured || isCodeLogin ? (
            <button
              type="button"
              onClick={() => setLoginMethod(isCodeLogin ? 'password' : 'code')}
              className="inline-flex min-h-[2.625rem] w-full items-center justify-center gap-2 rounded-full border border-zinc-200/90 bg-white px-4 py-2 text-[0.84375rem] font-medium leading-[1.2] text-zinc-800 transition hover:border-zinc-300 hover:bg-zinc-50 dark:border-white/12 dark:bg-white/[0.03] dark:text-zinc-200 dark:hover:bg-white/[0.07]"
            >
              {isCodeLogin ? (
                <>
                  <KeyRound className="h-3.5 w-3.5 text-zinc-500 dark:text-zinc-400" />
                  <span>通过账号密码登录</span>
                </>
              ) : (
                <>
                  <Mail className="h-3.5 w-3.5 text-zinc-500 dark:text-zinc-400" />
                  <span>通过邮箱验证码登录</span>
                </>
              )}
            </button>
          ) : (
            <button
              type="button"
              onClick={() => onModeChange('register')}
              className="inline-flex min-h-[2.625rem] w-full items-center justify-center rounded-full border border-zinc-200/90 bg-white px-4 py-2 text-[0.84375rem] font-medium leading-[1.2] text-zinc-800 transition hover:border-zinc-300 hover:bg-zinc-50 dark:border-white/12 dark:bg-white/[0.03] dark:text-zinc-200 dark:hover:bg-white/[0.07]"
            >
              <span>免费注册贝壳AGI账号</span>
            </button>
          )}

          {(authPolicy.smtpConfigured || isCodeLogin) && (
            <div className="text-center text-[12px] text-zinc-400 dark:text-zinc-500">
              <span>还没有贝壳AGI账号？</span>
              <button
                type="button"
                onClick={() => onModeChange('register')}
                className="ml-1 font-medium text-zinc-800 underline-offset-2 hover:underline dark:text-zinc-200"
              >
                立即免费注册
              </button>
            </div>
          )}
        </div>
      ) : (
        <button
          type="button"
          onClick={() => onModeChange('login')}
          className="inline-flex min-h-[2.625rem] w-full items-center justify-center gap-2 rounded-full border border-zinc-200/90 bg-white px-4 py-2 text-[0.84375rem] font-medium leading-[1.2] text-zinc-800 transition hover:border-zinc-300 hover:bg-zinc-50 dark:border-white/12 dark:bg-white/[0.03] dark:text-zinc-200 dark:hover:bg-white/[0.07]"
        >
          <span>{isReset ? '← 返回账号登录' : '已有账号？直接登录'}</span>
        </button>
      )}

      {/* 底部服务条款与隐私政策勾选栏 */}
      {requireAgreement && (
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
        </>
      )}
    </div>
  );
}
