import { useEffect, useRef, useState, type FormEvent } from 'react';
import {
  AuthApiError,
  loginWithCode,
  loginWithPassword,
  registerUser,
  resetPassword,
  sendEmailCode,
  type AuthSessionPayload,
} from '@client/shared/api/authClient';
import {
  refreshAuthSession,
  setAuthSessionState,
  updateAuthPolicyState,
  useAuthSession,
} from '@client/shared/hooks/useAuthSession';
import { describeServiceError, type ServiceMessage } from '@client/shared/i18n/serviceError';

export type AuthFormMode = 'login' | 'register' | 'reset';
/** 结构化表单错误码：UI 逻辑据此判断，避免依赖文案字符串匹配 */
export type AuthFormErrorCode = 'TERMS_NOT_AGREED';
type LoginMethod = 'password' | 'code';

export interface AuthFormCardProps {
  mode: AuthFormMode;
  onModeChange: (mode: AuthFormMode) => void;
  onSuccess?: (session: AuthSessionPayload) => void;
}

export const OTP_LENGTH = 6;
const MAX_PASSWORD_BYTES = 72;
const textEncoder = new TextEncoder();

function getPasswordByteLength(value: string): number {
  return textEncoder.encode(value).length;
}

/** @internal 仅供单测使用 */
export function resolveAuthError(
  err: unknown,
  scene: 'auth' | 'sendCode' = 'auth',
): { message: string; issue?: ServiceMessage } {
  if (err instanceof AuthApiError) {
    return {
      message: err.message,
      issue: err.status >= 500 || err.status === 429 ? describeServiceError(err) : undefined,
    };
  }
  const issue = describeServiceError(err);
  if (
    issue.key === 'serviceErrors.timeout' ||
    (err instanceof Error && (err.name === 'TimeoutError' || err.name === 'AbortError'))
  ) {
    return {
      message:
        scene === 'sendCode'
          ? '发送验证码超时，请检查网络连接后重试'
          : '认证请求超时，请检查网络或代理连接后重试',
      issue: { key: 'serviceErrors.timeout' },
    };
  }
  if (issue.key === 'serviceErrors.network') {
    return {
      message: '无法连接服务器，请检查网络连接或代理设置后重试',
      issue: { key: 'serviceErrors.network' },
    };
  }
  return {
    message: scene === 'sendCode' ? '发送验证码失败，请稍后重试' : '认证请求失败，请稍后重试',
  };
}

export function useAuthForm({
  mode,
  onModeChange,
  onSuccess,
}: AuthFormCardProps) {
  const [loginMethod, setLoginMethod] = useState<LoginMethod>('password');
  const [nickname, setNickname] = useState('');
  const [email, setEmail] = useState('');
  const [otpCode, setOtpCode] = useState('');
  const [password, setPassword] = useState('');
  const [showPassword, setShowPassword] = useState(false);
  const [agreedTerms, setAgreedTerms] = useState(false);
  const [termsHighlight, setTermsHighlight] = useState(false);
  const [cooldown, setCooldown] = useState(0);
  const [lockoutSec, setLockoutSec] = useState(0);
  const [sendingCode, setSendingCode] = useState(false);
  const [submitting, setSubmitting] = useState(false);
  const [error, setErrorState] = useState<string | null>(null);
  const [errorIssue, setErrorIssue] = useState<ServiceMessage | undefined>(undefined);
  const [errorCode, setErrorCode] = useState<AuthFormErrorCode | null>(null);
  const [emailConflictLoginReady, setEmailConflictLoginReady] = useState(false);
  const [notice, setNotice] = useState<string | null>(null);

  const emailInputRef = useRef<HTMLInputElement>(null);
  const otpInputRef = useRef<HTMLInputElement>(null);
  const passwordInputRef = useRef<HTMLInputElement>(null);
  const sendCodeRequest = useRef<AbortController | null>(null);
  const pendingSwitchNoticeRef = useRef<string | null>(null);

  const { authPolicy, enterpriseMode, yuntuDisabled, authError } = useAuthSession();

  const updateError = (
    nextError: string | null,
    nextIssue?: ServiceMessage,
    conflictLoginReady = false,
    nextCode: AuthFormErrorCode | null = null,
  ) => {
    setErrorState(nextError);
    setErrorIssue(nextError ? nextIssue : undefined);
    setErrorCode(nextError ? nextCode : null);
    setEmailConflictLoginReady(nextError ? conflictLoginReady : false);
  };
  const setError = (nextError: string | null) => updateError(nextError);

  useEffect(() => {
    setTermsHighlight(false);
    setShowPassword(false);
    setCooldown(0);
    setSendingCode(false);
    if (mode !== 'login') {
      setLoginMethod('password');
    }
    if (mode === 'register' || mode === 'reset') {
      void refreshAuthSession(true, 1500);
    }
    return () => {
      sendCodeRequest.current?.abort();
      sendCodeRequest.current = null;
    };
  }, [mode]);

  useEffect(() => {
    updateError(null);
    setOtpCode('');
    setLockoutSec(0);
    if (pendingSwitchNoticeRef.current) {
      setNotice(pendingSwitchNoticeRef.current);
      pendingSwitchNoticeRef.current = null;
    } else {
      setNotice(null);
    }
    if (mode === 'login' && loginMethod === 'code') {
      void refreshAuthSession(true, 1500);
    }
  }, [mode, loginMethod]);

  useEffect(() => {
    setLockoutSec(0);
  }, [email]);

  useEffect(() => {
    if (cooldown <= 0) return;
    const timer = window.setTimeout(() => setCooldown((s) => Math.max(0, s - 1)), 1000);
    return () => window.clearTimeout(timer);
  }, [cooldown]);

  useEffect(() => {
    if (lockoutSec <= 0) return;
    const timer = window.setTimeout(() => {
      if (lockoutSec <= 1) {
        setLockoutSec(0);
        updateError(null);
        setNotice('登录保护冷却已结束，请核对密码后重试');
        return;
      }
      setLockoutSec((s) => Math.max(0, s - 1));
    }, 1000);
    return () => window.clearTimeout(timer);
  }, [lockoutSec]);

  const allowPublicRegister = authPolicy.allowPublicRegister !== false;
  const isEnterprise = Boolean(enterpriseMode) && !allowPublicRegister;
  const isRegister = !isEnterprise && mode === 'register';
  const isReset = !isEnterprise && mode === 'reset';
  const isCodeLogin = !isEnterprise && mode === 'login' && loginMethod === 'code';
  const allowAccountIdentifier = Boolean(enterpriseMode) && mode === 'login' && !isCodeLogin;
  const needPasswordField = !isCodeLogin;
  const needPasswordSetup = isRegister || isReset;
  const needOtp = isCodeLogin || isReset || (isRegister && authPolicy.requireEmailCodeOnRegister);
  const smtpMissingForOtp = needOtp && !authPolicy.smtpConfigured;
  const requireAgreement = !isEnterprise && (mode === 'login' || mode === 'register');

  const title = isEnterprise
    ? '欢迎使用贝壳AGI'
    : isReset
      ? '重置登录密码'
      : isRegister
        ? '欢迎注册贝壳AGI'
        : '欢迎使用贝壳AGI';

  const subtitle = isEnterprise
    ? '支持内部工号、合作方手机号或授权邮箱登录'
    : isReset
      ? '验证注册邮箱验证码，重新设置登录密码'
      : isRegister
        ? authPolicy.requireEmailCodeOnRegister
          ? '验证邮箱并设置密码，注册后自动进入工作台'
          : '填写邮箱并设置密码，开启多模态视觉创作'
        : isCodeLogin
          ? '输入已注册邮箱，使用 6 位验证码快捷登录'
          : allowAccountIdentifier
            ? '支持内部工号/手机号登录，或通过邮箱注册与验证码登录'
            : authPolicy.smtpConfigured
              ? '支持邮箱密码登录，或用邮箱验证码快捷登录'
              : '使用已注册的邮箱与密码登录工作台';

  const passwordBytes = getPasswordByteLength(password);

  const handleSendCode = async () => {
    if (sendCodeRequest.current || cooldown > 0 || smtpMissingForOtp) return;
    const trimmedEmail = email.trim();
    if (!trimmedEmail || (emailInputRef.current && !emailInputRef.current.checkValidity())) {
      emailInputRef.current?.reportValidity();
      setError('请先输入有效的邮箱地址');
      return;
    }

    const request = new AbortController();
    sendCodeRequest.current = request;
    setSendingCode(true);
    setError(null);
    setNotice(null);
    try {
      const purpose = isReset ? 'reset' : isRegister ? 'register' : 'login';
      const res = await sendEmailCode(trimmedEmail, purpose, request.signal);
      if (request.signal.aborted) return;
      setCooldown(res.cooldownSec || 60);
      setNotice('如邮箱符合条件，你将收到 6 位验证码，10 分钟内有效');
      window.setTimeout(() => {
        if (!request.signal.aborted) otpInputRef.current?.focus();
      }, 40);
    } catch (err) {
      if (!request.signal.aborted) {
        if (err instanceof AuthApiError && err.retryAfterSec) {
          setCooldown(err.retryAfterSec);
        }
        const resolved = resolveAuthError(err, 'sendCode');
        updateError(resolved.message, resolved.issue);
      }
    } finally {
      if (sendCodeRequest.current === request) {
        sendCodeRequest.current = null;
        setSendingCode(false);
      }
    }
  };

  const executeAuthSubmit = async (forceAgreed = false) => {
    if (submitting) return;
    setError(null);
    setNotice(null);

    const trimmedEmail = email.trim();
    if (!trimmedEmail) {
      emailInputRef.current?.focus();
      setError(allowAccountIdentifier ? '请输入内部工号、手机号或邮箱' : '请输入邮箱地址');
      return;
    }
    if (!allowAccountIdentifier && emailInputRef.current && !emailInputRef.current.checkValidity()) {
      emailInputRef.current.focus();
      setError('请输入格式正确的邮箱地址');
      return;
    }
    if (smtpMissingForOtp) {
      setError(
        isCodeLogin
          ? '服务端尚未配置邮件服务，请切换使用账号密码登录'
          : isReset
            ? '当前服务器尚未配置邮件发信服务，请联系管理员在后台「用户管理」中为您重置密码或解除登录限制'
            : '服务端已开启注册邮箱验证，但尚未配置 SMTP 邮件服务器，请联系管理员',
      );
      return;
    }
    if (needOtp && otpCode.length !== OTP_LENGTH) {
      otpInputRef.current?.focus();
      setError('请输入完整的 6 位数字验证码');
      return;
    }
    if (needPasswordSetup && password.length < 8) {
      setError(`密码长度至少 8 位（还差 ${8 - password.length} 位）`);
      return;
    }
    if (needPasswordSetup && passwordBytes > MAX_PASSWORD_BYTES) {
      setError(`密码长度不能超过 ${MAX_PASSWORD_BYTES} 字节`);
      return;
    }
    if (needPasswordField && !needPasswordSetup && !password) {
      setError('请输入登录密码');
      return;
    }
    if (requireAgreement && !agreedTerms && !forceAgreed) {
      setTermsHighlight(true);
      updateError('请先阅读并勾选底部《服务条款》与《隐私政策》', undefined, false, 'TERMS_NOT_AGREED');
      return;
    }

    setTermsHighlight(false);
    setSubmitting(true);
    try {
      const session = isReset
        ? await resetPassword({ email: trimmedEmail, code: otpCode, password })
        : isRegister
          ? await registerUser({
              email: trimmedEmail,
              ...(authPolicy.requireEmailCodeOnRegister ? { code: otpCode } : {}),
              password,
              nickname: nickname.trim() || undefined,
            })
          : isCodeLogin
            ? await loginWithCode(trimmedEmail, otpCode)
            : await loginWithPassword(trimmedEmail, password);
      setAuthSessionState(session);
      onSuccess?.(session);
    } catch (err) {
      if (
        isRegister &&
        !needOtp &&
        err instanceof AuthApiError &&
        (err.code === 'EMAIL_CODE_REQUIRED' || (err.status === 400 && err.message.includes('验证码')))
      ) {
        if (err.authPolicy) {
          updateAuthPolicyState(err.authPolicy);
        }
        const latest = err.authPolicy ? { authPolicy: err.authPolicy } : await refreshAuthSession(true);
        if (latest.authPolicy.requireEmailCodeOnRegister) {
          setError('当前已开启注册邮箱验证，请点击「发送验证码」并填写 6 位验证码');
        } else {
          setError('服务端注册策略未同步，请刷新页面后重试');
        }
        return;
      }
      if (
        isRegister &&
        err instanceof AuthApiError &&
        (err.status === 409 || err.code === 'EMAIL_ALREADY_REGISTERED')
      ) {
        updateError(err.message, undefined, true);
        return;
      }
      if (err instanceof AuthApiError && err.status === 429 && err.retryAfterSec && !isCodeLogin && !isReset) {
        setLockoutSec(err.retryAfterSec);
      }
      const resolved = resolveAuthError(err, 'auth');
      updateError(resolved.message, resolved.issue);
    } finally {
      setSubmitting(false);
    }
  };

  const switchToPasswordLoginAndSubmit = () => {
    updateError(null);
    setLockoutSec(0);
    pendingSwitchNoticeRef.current = '该邮箱已注册，请确认原登录密码后点击登录';
    setLoginMethod('password');
    onModeChange('login');
    window.setTimeout(() => {
      passwordInputRef.current?.focus();
      passwordInputRef.current?.select();
    }, 50);
  };

  const handleSubmit = (e: FormEvent) => {
    e.preventDefault();
    void executeAuthSubmit(false);
  };

  const showAgreementQuickAction =
    requireAgreement && !agreedTerms && errorCode === 'TERMS_NOT_AGREED';

  return {
    title, subtitle, handleSubmit, emailInputRef, email, setEmail, error, errorIssue, errorCode,
    setError, needOtp, otpInputRef, otpCode, setOtpCode, sendingCode, cooldown, lockoutSec,
    smtpMissingForOtp, handleSendCode, isCodeLogin, needPasswordField, passwordInputRef, showPassword, needPasswordSetup, isReset,
    isRegister, password, setPassword, mode, setShowPassword, onModeChange, nickname,
    setNickname, showAgreementQuickAction, emailConflictLoginReady, switchToPasswordLoginAndSubmit,
    setAgreedTerms, setTermsHighlight, executeAuthSubmit, notice, submitting,
    authPolicy, setLoginMethod, requireAgreement, termsHighlight, agreedTerms,
    isEnterprise, allowAccountIdentifier, enterpriseDisabledHint: yuntuDisabled ? authError : undefined,
  };
}
