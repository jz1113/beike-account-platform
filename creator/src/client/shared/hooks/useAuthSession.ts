import { saveCreatorSessionSnapshot } from '@client/shared/api/sessionSnapshot';
import { syncSignedInWorkspace } from '@client/shared/api/workspaceClient';
import { useCallback, useEffect, useState } from 'react';
import {
  fetchAuthMe,
  fetchRelayCatalog,
  logoutUser,
  type AuthKeyQuotaSummary,
  type AuthSessionPayload,
  type AuthUserSummary,
} from '@client/shared/api/authClient';
import { syncPlatformRelaySession } from '@client/shared/api/gatewayClient';
import { setPlatformEnterpriseMode, setPlatformRelayCatalog } from '@client/shared/models/platformCatalog';


interface AuthSessionState {
  ready: boolean;
  authenticated: boolean;
  user: AuthUserSummary | null;
  quota: AuthKeyQuotaSummary | null;
  enterpriseMode: boolean;
  yuntuDisabled?: boolean;
  authError?: string;
}

const DEFAULT_STATE: AuthSessionState = {
  ready: false,
  authenticated: false,
  user: null,
  quota: null,
  enterpriseMode: false,
};

const CATALOG_CACHE_TTL_MS = 15_000;
const listeners = new Set<(state: AuthSessionState) => void>();
const modalListeners = new Set<() => void>();

// 首次身份、权限和工作区只以当前 Cookie 对应的服务端响应为准。
let currentState: AuthSessionState = DEFAULT_STATE;
let inFlightFetch: Promise<AuthSessionState> | null = null;
let inFlightRevision = -1;
let lastFetchedAt = 0;
let sessionRevision = 0;
let inFlightCatalogFetch: Promise<void> | null = null;
let lastCatalogFetchedAt = 0;

/** 刷新后端开放的「云图」可用模型目录并同步至前端选择器。 */
export async function refreshPlatformRelayCatalog(force = false): Promise<void> {
  if (!force && lastCatalogFetchedAt > 0 && Date.now() - lastCatalogFetchedAt < CATALOG_CACHE_TTL_MS) {
    return;
  }
  if (inFlightCatalogFetch) return inFlightCatalogFetch;
  inFlightCatalogFetch = fetchRelayCatalog()
    .then((res) => {
      lastCatalogFetchedAt = Date.now();
      setPlatformRelayCatalog(res.items);
      if (typeof window !== 'undefined' && typeof window.dispatchEvent === 'function') {
        window.dispatchEvent(new Event('modality_models_updated'));
      }
    })
    .catch(() => {
      // 目录拉取失败时保留当前内存快照，不阻塞冷启动。
    })
    .finally(() => {
      inFlightCatalogFetch = null;
    });
  return inFlightCatalogFetch;
}

function publish(next: AuthSessionState) {
  currentState = next;
  syncSignedInWorkspace(next.authenticated ? next.user?.workspaceId : undefined);
  syncPlatformRelaySession(Boolean(next.authenticated && next.quota?.hasActiveKey));
  const modeChanged = setPlatformEnterpriseMode(Boolean(next.enterpriseMode));
  if (modeChanged && typeof window !== 'undefined' && typeof window.dispatchEvent === 'function') {
    window.dispatchEvent(new Event('modality_models_updated'));
  }
  for (const listener of listeners) {
    listener(next);
  }
}

export function setAuthSessionState(payload: AuthSessionPayload): void {
  sessionRevision++;
  inFlightFetch = null;
  inFlightRevision = -1;
  saveCreatorSessionSnapshot(payload);
  publish({
    ready: true,
    authenticated: payload.authenticated,
    user: payload.user,
    quota: payload.quota,
    enterpriseMode: payload.enterpriseMode ?? currentState.enterpriseMode,
    yuntuDisabled: payload.yuntuDisabled,
    authError: payload.error,
  });
}

function consumeUrlSSOTicket(): string | undefined {
  if (typeof window === 'undefined') return undefined;
  try {
    const url = new URL(window.location.href);
    const ticket = url.searchParams.get('sso_ticket') || url.searchParams.get('ssoTicket');
    if (ticket) {
      url.searchParams.delete('sso_ticket');
      url.searchParams.delete('ssoTicket');
      const cleaned = `${url.pathname}${url.search}${url.hash}` || '/';
      window.history.replaceState(window.history.state, '', cleaned);
      return ticket;
    }
  } catch {
    /* ignore invalid URL */
  }
  return undefined;
}

export async function refreshAuthSession(force = true): Promise<AuthSessionState> {
  if (!force && currentState.ready) return currentState;
  if (force) {
    void refreshPlatformRelayCatalog(true);
  }
  if (inFlightFetch && inFlightRevision === sessionRevision) return inFlightFetch;
  const revision = sessionRevision;
  const ticket = consumeUrlSSOTicket();
  const pending = fetchAuthMe(ticket)
    .then((res): AuthSessionState => {
      if (revision !== sessionRevision) return currentState;
      lastFetchedAt = Date.now();
      saveCreatorSessionSnapshot(res);
      const next: AuthSessionState = {
        ready: true,
        authenticated: res.authenticated,
        user: res.user,
        quota: res.quota,
        enterpriseMode: Boolean(res.enterpriseMode),
        yuntuDisabled: res.yuntuDisabled,
        authError: res.error,
      };
      publish(next);
      return next;
    })
    .catch((): AuthSessionState => {
      if (revision !== sessionRevision) return currentState;
      const next: AuthSessionState = { ...currentState, ready: true };
      publish(next);
      return next;
    })
    .finally(() => {
      if (inFlightFetch === pending) {
        inFlightFetch = null;
        inFlightRevision = -1;
      }
    });
  inFlightFetch = pending;
  inFlightRevision = revision;
  return pending;
}

export async function signOutAuthSession(): Promise<void> {
  const revision = sessionRevision;
  await logoutUser();
  if (sessionRevision !== revision) return;
  setAuthSessionState({
    authenticated: false,
    user: null,
    quota: null,
  });
}

export function requestOpenAuthModal(): void {
  for (const listener of modalListeners) {
    listener();
  }
}

export function subscribeAuthModalRequests(listener: () => void): () => void {
  modalListeners.add(listener);
  return () => {
    modalListeners.delete(listener);
  };
}

/** 共享用户登录会话与绑定 Key 积分余额 Hook（避免多处重复请求 /api/auth/me）。 */
export function useAuthSession() {
  const [state, setState] = useState<AuthSessionState>(currentState);

  useEffect(() => {
    listeners.add(setState);
    if (!inFlightFetch && (!currentState.ready || lastFetchedAt === 0)) {
      void refreshAuthSession(lastFetchedAt === 0 && currentState.ready);
    } else {
      setState(currentState);
    }
    void refreshPlatformRelayCatalog(false);
    return () => {
      listeners.delete(setState);
    };
  }, []);

  const refresh = useCallback(() => refreshAuthSession(true), []);

  return {
    ...state,
    refresh,
    signOut: signOutAuthSession,
    openAuthModal: requestOpenAuthModal,
  };
}
