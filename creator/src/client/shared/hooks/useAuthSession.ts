import { syncSignedInWorkspace } from '@client/shared/api/workspaceClient';
import { useCallback, useEffect, useState } from 'react';
import {
  DEFAULT_AUTH_POLICY,
  fetchAuthMe,
  fetchRelayCatalog,
  logoutUser,
  type AuthKeyQuotaSummary,
  type AuthPolicy,
  type AuthSessionPayload,
  type AuthUserSummary,
} from '@client/shared/api/authClient';
import { syncPlatformRelaySession } from '@client/shared/api/gatewayClient';
import { setPlatformRelayCatalog } from '@client/shared/models/platformCatalog';

export type AuthDialogMode = 'login' | 'register' | 'reset';

interface AuthSessionState {
  ready: boolean;
  authenticated: boolean;
  user: AuthUserSummary | null;
  quota: AuthKeyQuotaSummary | null;
  authPolicy: AuthPolicy;
  enterpriseMode: boolean;
  yuntuDisabled?: boolean;
  authError?: string;
}

const DEFAULT_STATE: AuthSessionState = {
  ready: false,
  authenticated: false,
  user: null,
  quota: null,
  authPolicy: DEFAULT_AUTH_POLICY,
  enterpriseMode: false,
};

const CATALOG_CACHE_TTL_MS = 15_000;
const SESSION_CACHE_KEY = 'beike_agi_session_cache_v1';
const SESSION_CACHE_TTL_MS = 5 * 60 * 1000;
const listeners = new Set<(state: AuthSessionState) => void>();
const modalListeners = new Set<(mode: AuthDialogMode) => void>();

interface SharedSessionCache {
  ts: number;
  yuntuPayload?: AuthSessionPayload;
  manageUser?: {
    userid?: string;
    name?: string;
    username?: string;
    avatar?: string;
    role?: string;
    bizLine?: string;
    deptCode?: string;
    allowedProjects?: string[];
    orgId?: number;
    orgName?: string;
    group?: string;
    title?: string;
    email?: string;
    phone?: string;
    yuntuEnabled?: boolean;
    aiAvailablePoints?: number;
  };
}

function hydrateInitialStateFromCache(): AuthSessionState {
  if (typeof window === 'undefined') return DEFAULT_STATE;
  try {
    const search = new URLSearchParams(window.location.search);
    if (search.get('sso_ticket') || search.get('ssoTicket')) return DEFAULT_STATE;
    const raw = window.sessionStorage.getItem(SESSION_CACHE_KEY);
    if (!raw) return DEFAULT_STATE;
    const parsed = JSON.parse(raw) as SharedSessionCache;
    if (!parsed || typeof parsed.ts !== 'number' || Date.now() - parsed.ts > SESSION_CACHE_TTL_MS) {
      return DEFAULT_STATE;
    }
    if (parsed.yuntuPayload?.authenticated && parsed.yuntuPayload.user) {
      return {
        ready: true,
        authenticated: true,
        user: parsed.yuntuPayload.user,
        quota: parsed.yuntuPayload.quota,
        authPolicy: parsed.yuntuPayload.authPolicy ?? DEFAULT_AUTH_POLICY,
        enterpriseMode: Boolean(parsed.yuntuPayload.enterpriseMode),
        yuntuDisabled: parsed.yuntuPayload.yuntuDisabled,
      };
    }
    const mu = parsed.manageUser;
    if (mu && mu.userid && mu.yuntuEnabled) {
      const role = mu.role || 'biz_lead';
      const points = Number(mu.aiAvailablePoints || 0);
      return {
        ready: true,
        authenticated: true,
        enterpriseMode: true,
        authPolicy: DEFAULT_AUTH_POLICY,
        user: {
          id: String(mu.userid),
          email: mu.email || '',
          nickname: mu.name || mu.username || '创作者',
          username: mu.username,
          avatar: mu.avatar,
          role,
          status: 'active',
          workspaceId: `ent_ws_${mu.userid}`,
          activeKeyId: `ent_key_${mu.userid}`,
          lastActiveAt: new Date(parsed.ts).toISOString(),
          createdAt: new Date(parsed.ts).toISOString(),
          canAccessManage: role !== 'c_user',
          accountType: role === 'admin' ? 'admin' : 'internal',
          yuntuEnabled: true,
          canUseCustomApiKey: true,
          allowedProjects: mu.allowedProjects ?? [],
          bizLine: mu.bizLine ?? '',
          deptCode: mu.deptCode ?? '',
          orgId: mu.orgId ?? 0,
          orgName: mu.orgName ?? '',
          isSupplier: Boolean(mu.orgId && mu.orgId > 1),
          department: mu.group ?? '',
          title: mu.title ?? '',
          phone: mu.phone ?? '',
        },
        quota: {
          hasActiveKey: true,
          keyId: `ent_key_${mu.userid}`,
          keyPrefix: 'ent-pool',
          status: 'active',
          microsTotal: Math.round(points * 1000),
          microsUsed: 0,
          microsReserved: 0,
          microsAvailable: Math.round(points * 1000),
          pointsAvailable: points,
          pointsReserved: 0,
          pointsUsed: 0,
          pointsTotal: points,
        },
      };
    }
  } catch {
    /* ignore */
  }
  return DEFAULT_STATE;
}

function saveYuntuSessionCache(payload: AuthSessionPayload): void {
  if (typeof window === 'undefined') return;
  try {
    if (!payload.authenticated || !payload.user) {
      window.sessionStorage.removeItem(SESSION_CACHE_KEY);
      return;
    }
    const prevRaw = window.sessionStorage.getItem(SESSION_CACHE_KEY);
    const prev = prevRaw ? (JSON.parse(prevRaw) as SharedSessionCache) : undefined;
    window.sessionStorage.setItem(
      SESSION_CACHE_KEY,
      JSON.stringify({
        ...prev,
        ts: Date.now(),
        yuntuPayload: payload,
      }),
    );
  } catch {
    /* ignore */
  }
}

let currentState: AuthSessionState = hydrateInitialStateFromCache();
let inFlightFetch: Promise<AuthSessionState> | null = null;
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
  for (const listener of listeners) {
    listener(next);
  }
}

export function updateAuthPolicyState(authPolicy: AuthPolicy): void {
  publish({
    ...currentState,
    authPolicy,
  });
}

export function setAuthSessionState(payload: AuthSessionPayload): void {
  sessionRevision++;
  saveYuntuSessionCache(payload);
  publish({
    ready: true,
    authenticated: payload.authenticated,
    user: payload.user,
    quota: payload.quota,
    authPolicy: payload.authPolicy ?? currentState.authPolicy,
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

export async function refreshAuthSession(force = true, minAgeMs = 0): Promise<AuthSessionState> {
  if (!force && currentState.ready) return currentState;
  if (force && minAgeMs > 0 && currentState.ready && Date.now() - lastFetchedAt < minAgeMs) {
    return currentState;
  }
  if (force) {
    void refreshPlatformRelayCatalog(true);
  }
  if (inFlightFetch) return inFlightFetch;
  const revision = sessionRevision;
  const ticket = consumeUrlSSOTicket();
  inFlightFetch = fetchAuthMe(ticket)
    .then((res): AuthSessionState => {
      if (revision !== sessionRevision) return currentState;
      lastFetchedAt = Date.now();
      saveYuntuSessionCache(res);
      const next: AuthSessionState = {
        ready: true,
        authenticated: res.authenticated,
        user: res.user,
        quota: res.quota,
        authPolicy: res.authPolicy ?? currentState.authPolicy,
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
      inFlightFetch = null;
    });
  return inFlightFetch;
}

export async function signOutAuthSession(): Promise<void> {
  const revision = sessionRevision;
  await logoutUser();
  if (sessionRevision !== revision) return;
  setAuthSessionState({
    authenticated: false,
    user: null,
    quota: null,
    authPolicy: currentState.authPolicy,
  });
}

export function requestOpenAuthModal(mode: AuthDialogMode = 'login'): void {
  for (const listener of modalListeners) {
    listener(mode);
  }
}

export function subscribeAuthModalRequests(listener: (mode: AuthDialogMode) => void): () => void {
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
