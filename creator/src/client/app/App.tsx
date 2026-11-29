import { useState, useEffect, useRef, useCallback, Suspense } from 'react';
import { useAppStore } from '@client/store';
import { subscribeAuthModalRequests, useAuthSession } from '@client/shared/hooks/useAuthSession';
import { resolveAigcManageBaseUrl, resolveAigcManageEntryPath, type AuthSessionPayload } from '@client/shared/api/authClient';
import ErrorNotice from '@client/shared/ui/ErrorNotice';
import { useI18n } from '@client/shared/i18n';
import { canonicalManageHref } from '@shared/domain/shell/manageNavigation';
import {
  isAuthPathname,
  isLegacyManagePathname,
  isWorkspacePathname,
  lazyWithRetry,
  legalDocFromPathname,
  normalizePathname,
} from '@client/app/routes';
import { CreatorWorkspaceApp } from "./CreatorWorkspaceApp";
import { openAccountCenterModal } from './WorkspaceTopBar';

const PortalLandingView = lazyWithRetry(() => import('@client/features/auth/components/PortalLandingView'));
const AuthDialog = lazyWithRetry(() => import('@client/features/auth/components/AuthDialog'));
const LegalDocumentView = lazyWithRetry(() => import('@client/features/auth/components/LegalDocumentView'));

function isAdminPathname(): boolean {
  if (typeof window === 'undefined') return false;
  return window.location.pathname === '/admin' || window.location.pathname.startsWith('/admin/');
}

function legacyAdminManagePath(pathname: string): string {
  switch (pathname.split('/')[2] || '') {
    case '':
    case 'overview':
    case 'channels':
      return '/ai/channels';
    case 'plaza':
      return '/ai/models';
    case 'keys':
      return '/ai/keys';
    case 'logs':
      return '/ai/billing-logs';
    default:
      return pathname;
  }
}

/** 一体化融合部署下，访问旧 /admin* 路径时统一跳转至管理中台 /manage/*，已永久退役旧独立管理端壳页。 */
function AdminRouteShell() {
  useEffect(() => {
    if (typeof window === 'undefined') return;
    const manageOrigin = resolveAigcManageBaseUrl();
    const { pathname, search, hash } = window.location;
    const href = canonicalManageHref(legacyAdminManagePath(pathname) + search + hash);
    window.location.replace(`${manageOrigin}/manage${href}`);
  }, []);

  return <div className="min-h-screen w-full bg-[#f8fafc] dark:bg-[#121214]" />;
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
  if (raw && /^\/manage(?:[/?#]|$)/.test(raw)) {
    const target = '/manage' + canonicalManageHref(raw);
    try {
      sessionStorage.setItem(MANAGE_REDIRECT_STORAGE_KEY, target);
    } catch {
      /* ignore */
    }
    return target;
  }
  if (!allowSessionFallback || typeof window === 'undefined') return null;
  try {
    const saved = sessionStorage.getItem(MANAGE_REDIRECT_STORAGE_KEY);
    if (saved && /^\/manage(?:[/?#]|$)/.test(saved)) {
      return '/manage' + canonicalManageHref(saved);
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
      const { pathname, search, hash } = window.location;
      window.location.replace(resolveAigcManageBaseUrl() + '/manage' + canonicalManageHref(pathname + search + hash));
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
    return <div className="min-h-screen w-full bg-[#f8fafc] dark:bg-[#121214]" />;
  }

  if (adminRoute) {
    return <AdminRouteShell />;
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
      const loginRequested = new URLSearchParams(window.location.search).get('auth') === 'login';
      const safeManageRedirect = readSafeManageRedirect(window.location.search);
      if (safeManageRedirect) {
        pendingManageRedirectRef.current = safeManageRedirect;
      }
      if (loginRequested || isAuthPathname(window.location.pathname)) {
        window.history.replaceState({ ...window.history.state, portalAuthMode: 'login' }, '', '/');
      }
      if (isWorkspacePathname(window.location.pathname)) {
        pendingWorkspaceUrlRef.current = `${window.location.pathname}${window.location.search}${window.location.hash}`;
        window.history.replaceState({ ...window.history.state, portalAuthMode: 'login' }, '', '/');
      }
      setAuthDialogOpen(window.history.state?.portalAuthMode === 'login');
    };
    sync();
    window.addEventListener('popstate', sync);
    return () => window.removeEventListener('popstate', sync);
  }, [authSession.authenticated, authSession.ready]);

  useEffect(() => {
    return subscribeAuthModalRequests(() => {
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

  const openPortalAuthDialog = (draftPrompt?: string) => {
    if (draftPrompt) {
      pendingDraftPromptRef.current = draftPrompt;
    }
    window.history.pushState({ ...window.history.state, portalAuthMode: 'login' }, '');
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
            onOpenAuth={() => openPortalAuthDialog()}
            onEnterWorkspace={() => leavePortalToWorkspace()}
          />
        </Suspense>
        {authDialogOpen && (
          <Suspense fallback={null}>
            <AuthDialog
              open={authDialogOpen}
              onClose={closeAuthDialog}
              onSuccess={(session) => leavePortalToWorkspace(undefined, session)}
            />
          </Suspense>
        )}
      </>
    );
  }

  if (!portalRoute && !authSession.ready) {
    return <div className="min-h-screen w-full bg-[#f8fafc] dark:bg-[#121214]" />;
  }

  const shouldShowPortal = portalRoute || !authSession.authenticated;

  return (
    <>
      {shouldShowPortal ? (
        <Suspense fallback={<div className="min-h-screen w-full bg-[#f8fafc] dark:bg-[#121214]" />}>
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
            onClose={closeAuthDialog}
            onSuccess={(session) => leavePortalToWorkspace(undefined, session)}
          />
        </Suspense>
      )}
    </>
  );
}
