import { useState, useEffect, useRef, useCallback, Suspense } from 'react';
import { useAppStore } from '@client/store';
import { subscribeAuthModalRequests, useAuthSession, type AuthDialogMode } from '@client/shared/hooks/useAuthSession';
import { resolveAigcManageBaseUrl, resolveAigcManageEntryPath, type AuthSessionPayload } from '@client/shared/api/authClient';
import AppErrorBoundary from '@client/shared/ui/AppErrorBoundary';
import ErrorNotice from '@client/shared/ui/ErrorNotice';
import { ConfirmDialogHost } from '@client/shared/ui/ConfirmDialogHost';
import { useI18n } from '@client/shared/i18n';
import {
  authModeFromPathname,
  isAuthPathname,
  isLegacyManagePathname,
  isWorkspacePathname,
  lazyWithRetry,
  legalDocFromPathname,
  normalizePathname,
} from '@client/app/routes';
import { CreatorWorkspaceApp } from "./CreatorWorkspaceApp";
import { openAccountCenterModal } from './WorkspaceTopBar';

const AdminWorkspaceView = lazyWithRetry(() => import('@client/features/admin/AdminWorkspaceView'));
const PortalLandingView = lazyWithRetry(() => import('@client/features/auth/components/PortalLandingView'));
const AuthDialog = lazyWithRetry(() => import('@client/features/auth/components/AuthDialog'));
const LegalDocumentView = lazyWithRetry(() => import('@client/features/auth/components/LegalDocumentView'));

function isAdminPathname(): boolean {
  if (typeof window === 'undefined') return false;
  return window.location.pathname === '/admin' || window.location.pathname.startsWith('/admin/');
}

function resolveEnterpriseAdminRedirect(pathname: string): string {
  if (pathname === '/admin' || pathname === '/admin/' || pathname === '/admin/overview' || pathname.startsWith('/admin/overview/') || pathname === '/admin/channels' || pathname.startsWith('/admin/channels/')) {
    return '/manage/tech/ai/channels';
  }
  if (pathname === '/admin/plaza' || pathname.startsWith('/admin/plaza/')) {
    return '/manage/tech/ai/models';
  }
  if (pathname === '/admin/keys' || pathname.startsWith('/admin/keys/')) {
    return '/manage/tech/ai/keys';
  }
  if (pathname === '/admin/logs' || pathname.startsWith('/admin/logs/')) {
    return '/manage/admin/logs';
  }
  if (pathname === '/admin/settings' || pathname.startsWith('/admin/settings/')) {
    return '/manage/admin/settings';
  }
  return `/manage${pathname}`;
}

function AdminRouteShell({ onExitToApp }: { onExitToApp: () => void }) {
  const authSession = useAuthSession();

  useEffect(() => {
    if (!authSession.ready || !authSession.enterpriseMode || typeof window === 'undefined') return;
    const manageOrigin = resolveAigcManageBaseUrl();
    const targetPath = resolveEnterpriseAdminRedirect(window.location.pathname);
    window.location.replace(`${manageOrigin}${targetPath}${window.location.search}${window.location.hash}`);
  }, [authSession.ready, authSession.enterpriseMode]);

  if (!authSession.ready || authSession.enterpriseMode) {
    return <div className="min-h-screen w-full bg-[#FAFAFB] dark:bg-[#0B0C0E]" />;
  }

  return (
    <Suspense fallback={<div className="min-h-screen w-full bg-[#FAFAFB] dark:bg-[#0B0C0E]" />}>
      <AppErrorBoundary className="min-h-dvh">
        <AdminWorkspaceView onExitToApp={onExitToApp} />
        <ConfirmDialogHost />
      </AppErrorBoundary>
    </Suspense>
  );
}

function isPortalPathname(): boolean {
  if (typeof window === 'undefined') return false;
  return normalizePathname(window.location.pathname) === '/portal';
}

function isUnknownPublicPath(): boolean {
  if (typeof window === 'undefined') return false;
  const { pathname, search } = window.location;
  return normalizePathname(pathname) !== '/' && !isPortalPathname() && !isAuthPathname(pathname)
    && legalDocFromPathname(pathname) === null
    && !isWorkspacePathname(pathname) && !new URLSearchParams(search).has('view');
}

const MANAGE_REDIRECT_STORAGE_KEY = '__beike_manage_redirect';

function readSafeManageRedirect(search: string, allowSessionFallback = false): string | null {
  const raw = new URLSearchParams(search).get('redirect');
  if (raw && raw.startsWith('/manage') && !raw.startsWith('//')) {
    try {
      sessionStorage.setItem(MANAGE_REDIRECT_STORAGE_KEY, raw);
    } catch {
      /* ignore */
    }
    return raw;
  }
  if (!allowSessionFallback || typeof window === 'undefined') return null;
  try {
    const saved = sessionStorage.getItem(MANAGE_REDIRECT_STORAGE_KEY);
    if (saved && saved.startsWith('/manage') && !saved.startsWith('//')) {
      return saved;
    }
  } catch {
    /* ignore */
  }
  return null;
}

function clearSavedManageRedirect(): void {
  if (typeof window === 'undefined') return;
  try {
    sessionStorage.removeItem(MANAGE_REDIRECT_STORAGE_KEY);
  } catch {
    /* ignore */
  }
}

const MANAGE_BOUNCE_STORAGE_KEY = '__beike_manage_bounce_ts';

/** 滑动窗口跨端跳转熔断器：5 秒内连续重定向超过 2 次则终止自动跳转，彻底兜底防死循环闪烁。 */
function allowManageBounce(): boolean {
  if (typeof window === 'undefined') return false;
  try {
    const now = Date.now();
    const raw = sessionStorage.getItem(MANAGE_BOUNCE_STORAGE_KEY);
    const parsed = raw ? (JSON.parse(raw) as unknown) : [];
    const recent = Array.isArray(parsed)
      ? parsed.filter((t): t is number => typeof t === 'number' && now - t < 5000)
      : [];
    if (recent.length >= 2) {
      sessionStorage.removeItem(MANAGE_BOUNCE_STORAGE_KEY);
      return false;
    }
    recent.push(now);
    sessionStorage.setItem(MANAGE_BOUNCE_STORAGE_KEY, JSON.stringify(recent));
    return true;
  } catch {
    return true;
  }
}

function readRequestedAuthMode(search: string): AuthDialogMode | null {
  const mode = new URLSearchParams(search).get('auth');
  if (mode === 'login' || mode === 'register' || mode === 'reset') return mode;
  return null;
}

export default function App() {
  const [adminRoute, setAdminRoute] = useState(isAdminPathname);
  const [legacyManageRoute] = useState(() =>
    typeof window !== 'undefined' && isLegacyManagePathname(window.location.pathname),
  );
  const [unknownRoute, setUnknownRoute] = useState(
    () => isUnknownPublicPath() && !isLegacyManagePathname(typeof window !== 'undefined' ? window.location.pathname : ''),
  );
  const { t } = useI18n();

  useEffect(() => {
    if (legacyManageRoute && typeof window !== 'undefined') {
      window.location.replace(`/manage${window.location.pathname}${window.location.search}${window.location.hash}`);
      return;
    }
    const sync = () => {
      setAdminRoute(isAdminPathname());
      setUnknownRoute(isUnknownPublicPath() && !isLegacyManagePathname(window.location.pathname));
    };
    window.addEventListener('popstate', sync);
    return () => window.removeEventListener('popstate', sync);
  }, [legacyManageRoute]);

  if (legacyManageRoute) {
    return <div className="min-h-screen w-full bg-[#FAFAFA] dark:bg-[#050507]" />;
  }

  if (adminRoute) {
    return (
      <AdminRouteShell
        onExitToApp={() => {
          window.history.pushState({}, '', '/');
          setAdminRoute(false);
          setUnknownRoute(false);
        }}
      />
    );
  }

  if (unknownRoute) return <ErrorNotice
    issue={{ key: 'serviceErrors.pageNotFoundReason', status: 404 }}
    title={t('serviceErrors.pageNotFoundTitle')}
    size="page"
    className="min-h-dvh"
  />;
  return <PublicAppShell />;
}

function PublicAppShell() {
  const [portalRoute, setPortalRoute] = useState(isPortalPathname);
  const [legalDoc, setLegalDoc] = useState<'terms' | 'privacy' | null>(() =>
    typeof window !== 'undefined' ? legalDocFromPathname(window.location.pathname) : null,
  );
  const [authDialogOpen, setAuthDialogOpen] = useState(false);
  const [authDialogMode, setAuthDialogMode] = useState<AuthDialogMode>('login');
  const pendingDraftPromptRef = useRef('');
  const pendingManageRedirectRef = useRef<string | null>(
    typeof window !== 'undefined' ? readSafeManageRedirect(window.location.search, true) : null,
  );
  const mustChangePwdHandledRef = useRef(false);
  const pendingWorkspaceUrlRef = useRef<string | null>(
    typeof window !== 'undefined' && isWorkspacePathname(window.location.pathname)
      ? `${window.location.pathname}${window.location.search}${window.location.hash}`
      : null,
  );
  const authSession = useAuthSession();

  useEffect(() => {
    const sync = () => {
      setPortalRoute(isPortalPathname());
      setLegalDoc(legalDocFromPathname(window.location.pathname));
      if (!authSession.ready || authSession.authenticated) return;
      const requestedAuth = readRequestedAuthMode(window.location.search);
      const safeManageRedirect = readSafeManageRedirect(window.location.search);
      if (safeManageRedirect) {
        pendingManageRedirectRef.current = safeManageRedirect;
      }
      if (requestedAuth) {
        const allowReg = authSession.authPolicy.allowPublicRegister !== false;
        const effectiveMode = !allowReg && authSession.enterpriseMode ? 'login' : requestedAuth;
        window.history.replaceState({ ...window.history.state, portalAuthMode: effectiveMode }, '', '/');
      }
      if (isWorkspacePathname(window.location.pathname)) {
        pendingWorkspaceUrlRef.current = `${window.location.pathname}${window.location.search}${window.location.hash}`;
        window.history.replaceState({ ...window.history.state, portalAuthMode: 'login' }, '', '/');
      }
      const entryMode = authModeFromPathname(window.location.pathname);
      if (entryMode) {
        const allowReg = authSession.authPolicy.allowPublicRegister !== false;
        const effectiveMode = !allowReg && authSession.enterpriseMode ? 'login' : entryMode;
        window.history.replaceState({ ...window.history.state, portalAuthMode: effectiveMode }, '', '/');
      }
      const mode = window.history.state?.portalAuthMode;
      const open = mode === 'login' || mode === 'register' || mode === 'reset';
      if (open) setAuthDialogMode(mode);
      setAuthDialogOpen(open);
    };
    sync();
    window.addEventListener('popstate', sync);
    return () => window.removeEventListener('popstate', sync);
  }, [authSession.authenticated, authSession.ready, authSession.enterpriseMode, authSession.authPolicy.allowPublicRegister]);

  useEffect(() => {
    return subscribeAuthModalRequests((mode) => {
      setAuthDialogMode(mode);
      setAuthDialogOpen(true);
    });
  }, []);

  const redirectUserAfterAuth = useCallback((user = authSession.user, yuntuDisabled = authSession.yuntuDisabled) => {
    if (typeof window === 'undefined' || !user) return false;
    const manageOrigin = resolveAigcManageBaseUrl();
    if (pendingManageRedirectRef.current && user.canAccessManage) {
      const next = `${manageOrigin}${pendingManageRedirectRef.current}`;
      pendingManageRedirectRef.current = null;
      clearSavedManageRedirect();
      if (!allowManageBounce()) {
        return false;
      }
      window.location.replace(next);
      return true;
    }
    if ((yuntuDisabled || user.yuntuEnabled === false) && user.canAccessManage) {
      if (!allowManageBounce()) {
        return false;
      }
      window.location.replace(`${manageOrigin}${resolveAigcManageEntryPath(user)}`);
      return true;
    }
    return false;
  }, [authSession.user, authSession.yuntuDisabled]);

  // 已登录状态自动分流：优先处理 /manage 回跳或无创作空间权限直达管理中心，其余进入创作空间
  useEffect(() => {
    if (!authSession.ready || !authSession.authenticated || typeof window === 'undefined') return;
    if (!portalRoute && redirectUserAfterAuth(authSession.user, authSession.yuntuDisabled)) {
      return;
    }
    if (authSession.user?.mustChangePwd && !mustChangePwdHandledRef.current && !portalRoute) {
      mustChangePwdHandledRef.current = true;
      openAccountCenterModal('security');
    }
    if (portalRoute) return;
    const currentPath = normalizePathname(window.location.pathname);
    const hasLegacyViewParam = new URLSearchParams(window.location.search).has('view');
    const onEntryOrAuthRoute =
      (currentPath === '/' && !hasLegacyViewParam) ||
      currentPath === '/portal' ||
      isAuthPathname(currentPath);
    if (onEntryOrAuthRoute) {
      const target = pendingWorkspaceUrlRef.current || '/home';
      pendingWorkspaceUrlRef.current = null;
      window.history.replaceState(window.history.state, '', target);
    }
  }, [authSession.ready, authSession.authenticated, authSession.user, authSession.yuntuDisabled, portalRoute, redirectUserAfterAuth]);

  const openPortalAuthDialog = (mode: 'login' | 'register', draftPrompt?: string) => {
    if (draftPrompt) {
      pendingDraftPromptRef.current = draftPrompt;
    }
    window.history.pushState({ ...window.history.state, portalAuthMode: mode }, '');
    setAuthDialogMode(mode);
    setAuthDialogOpen(true);
  };

  const closeAuthDialog = () => {
    pendingManageRedirectRef.current = null;
    clearSavedManageRedirect();
    if (window.history.state?.portalAuthMode) {
      window.history.pushState({ ...window.history.state, portalAuthMode: null }, '');
    }
    setAuthDialogOpen(false);
  };

  const leavePortalToWorkspace = (draftPrompt?: string, signedInSession?: AuthSessionPayload) => {
    if (typeof window === 'undefined') return;
    const activeUser = signedInSession?.user ?? authSession.user;
    const isYuntuOff = signedInSession ? signedInSession.yuntuDisabled : authSession.yuntuDisabled;
    if (redirectUserAfterAuth(activeUser, isYuntuOff)) {
      return;
    }
    const target = pendingWorkspaceUrlRef.current || '/home';
    pendingWorkspaceUrlRef.current = null;
    const nextPrompt = draftPrompt || pendingDraftPromptRef.current;
    if (nextPrompt) {
      useAppStore.getState().setQuickPrompt(nextPrompt);
      pendingDraftPromptRef.current = '';
    }
    if (isPortalPathname() || legalDocFromPathname(window.location.pathname) !== null) {
      window.history.pushState({}, '', target);
      setPortalRoute(false);
      setLegalDoc(null);
    } else if (normalizePathname(window.location.pathname) === '/' || isAuthPathname(window.location.pathname)) {
      window.history.replaceState({}, '', target);
      setPortalRoute(false);
    }
  };

  if (legalDoc !== null) {
    return (
      <>
        <Suspense fallback={<div className="min-h-screen w-full bg-white" />}>
          <LegalDocumentView
            docKey={legalDoc}
            authenticated={authSession.authenticated}
            user={authSession.user}
            onSwitchDoc={(next) => {
              window.history.pushState({}, '', `/${next}`);
              setLegalDoc(next);
            }}
            onGoHome={() => {
              window.history.pushState({}, '', '/');
              setLegalDoc(null);
              setPortalRoute(false);
            }}
            onOpenAuth={() => openPortalAuthDialog('login')}
            onEnterWorkspace={() => leavePortalToWorkspace()}
          />
        </Suspense>
        {authDialogOpen && (
          <Suspense fallback={null}>
            <AuthDialog
              open={authDialogOpen}
              initialMode={authDialogMode}
              onClose={closeAuthDialog}
              onSuccess={(session) => leavePortalToWorkspace(undefined, session)}
            />
          </Suspense>
        )}
      </>
    );
  }

  if (!portalRoute && !authSession.ready) {
    return <div className="min-h-screen w-full bg-[#FAFAFA] dark:bg-[#050507]" />;
  }

  const shouldShowPortal = portalRoute || !authSession.authenticated;

  return (
    <>
      {shouldShowPortal ? (
        <Suspense fallback={<div className="min-h-screen w-full bg-[#FAFAFA] dark:bg-[#050507]" />}>
          <PortalLandingView
            authenticated={authSession.authenticated}
            user={authSession.user}
            enterpriseMode={authSession.enterpriseMode}
            mediaPaused={authDialogOpen}
            onOpenAuth={openPortalAuthDialog}
            onEnterWorkspace={leavePortalToWorkspace}
          />
        </Suspense>
      ) : (
        <CreatorWorkspaceApp />
      )}
      {authDialogOpen && (
        <Suspense fallback={null}>
          <AuthDialog
            open={authDialogOpen}
            initialMode={authDialogMode}
            onClose={closeAuthDialog}
            onSuccess={(session) => leavePortalToWorkspace(undefined, session)}
          />
        </Suspense>
      )}
    </>
  );
}
