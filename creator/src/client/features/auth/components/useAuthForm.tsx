import { useEffect, useRef, useState, type FormEvent } from 'react';
import {
  AuthApiError,
  loginWithPassword,
  type AuthSessionPayload,
} from '@client/shared/api/authClient';
import {
  setAuthSessionState,
  useAuthSession,
} from '@client/shared/hooks/useAuthSession';
import { describeServiceError, type ServiceMessage } from '@client/shared/i18n/serviceError';

/** 结构化表单错误码：UI 逻辑据此判断，避免依赖文案字符串匹配 */
type AuthFormErrorCode = 'TERMS_NOT_AGREED';
export interface AuthFormCardProps {
  onSuccess?: (session: AuthSessionPayload) => void;
}

/** @internal 仅供单测使用 */
export function resolveAuthError(
  err: unknown,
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
      message: '认证请求超时，请检查网络或代理连接后重试',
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
    message: '认证请求失败，请稍后重试',
  };
}

export function useAuthForm({
  onSuccess,
}: AuthFormCardProps) {
  const [account, setAccount] = useState('');
  const [password, setPassword] = useState('');
  const [showPassword, setShowPassword] = useState(false);
  const [agreedTerms, setAgreedTerms] = useState(false);
  const [termsHighlight, setTermsHighlight] = useState(false);
  const [lockoutSec, setLockoutSec] = useState(0);
  const [submitting, setSubmitting] = useState(false);
  const [error, setErrorState] = useState<string | null>(null);
  const [errorIssue, setErrorIssue] = useState<ServiceMessage | undefined>(undefined);
  const [errorCode, setErrorCode] = useState<AuthFormErrorCode | null>(null);
  const [notice, setNotice] = useState<string | null>(null);

  const accountInputRef = useRef<HTMLInputElement>(null);

  const { enterpriseMode, yuntuDisabled, authError } = useAuthSession();

  const updateError = (
    nextError: string | null,
    nextIssue?: ServiceMessage,
    nextCode: AuthFormErrorCode | null = null,
  ) => {
    setErrorState(nextError);
    setErrorIssue(nextError ? nextIssue : undefined);
    setErrorCode(nextError ? nextCode : null);
  };
  const setError = (nextError: string | null) => updateError(nextError);

  useEffect(() => {
    setLockoutSec(0);
  }, [account]);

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

  const executeAuthSubmit = async (forceAgreed = false) => {
    if (submitting || lockoutSec > 0) return;
    setError(null);
    setNotice(null);

    const trimmedAccount = account.trim();
    if (!trimmedAccount) {
      accountInputRef.current?.focus();
      setError(enterpriseMode ? '请输入内部工号、手机号或邮箱' : '请输入邮箱地址');
      return;
    }
    if (!enterpriseMode && accountInputRef.current && !accountInputRef.current.checkValidity()) {
      accountInputRef.current.focus();
      setError('请输入格式正确的邮箱地址');
      return;
    }
    if (!password) {
      setError('请输入登录密码');
      return;
    }
    if (!enterpriseMode && !agreedTerms && !forceAgreed) {
      setTermsHighlight(true);
      updateError('请先阅读并勾选底部《服务条款》与《隐私政策》', undefined, 'TERMS_NOT_AGREED');
      return;
    }

    setTermsHighlight(false);
    setSubmitting(true);
    try {
      const session = await loginWithPassword(trimmedAccount, password);
      setAuthSessionState(session);
      onSuccess?.(session);
    } catch (err) {
      if (err instanceof AuthApiError && err.status === 429 && err.retryAfterSec) {
        setLockoutSec(err.retryAfterSec);
      }
      const resolved = resolveAuthError(err);
      updateError(resolved.message, resolved.issue);
    } finally {
      setSubmitting(false);
    }
  };

  const handleSubmit = (e: FormEvent) => {
    e.preventDefault();
    void executeAuthSubmit(false);
  };

  const showAgreementQuickAction =
    !enterpriseMode && !agreedTerms && errorCode === 'TERMS_NOT_AGREED';

  return {
    handleSubmit, accountInputRef, account, setAccount, error, errorIssue, errorCode, setError,
    lockoutSec, showPassword, password, setPassword, setShowPassword, showAgreementQuickAction,
    setAgreedTerms, setTermsHighlight, executeAuthSubmit, notice, submitting,
    termsHighlight, agreedTerms, enterpriseMode, enterpriseDisabledHint: yuntuDisabled ? authError : undefined,
  };
}
