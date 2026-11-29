import { apiRequest } from '@client/shared/api/apiRequest';
import type { components, operations } from '@client/shared/api/openapi-types';

/** 已登录用户的脱敏基础资料（兼容 C 端公众账号、合作供应商与内部员工统一账号字段）。 */
export type AuthUserSummary = components['schemas']['AuthSignedIn']['user'] & {
  avatar?: string;
  signature?: string;
  phone?: string;
  department?: string;
  title?: string;
  mustChangePwd?: boolean;
  accountType?: 'admin' | 'internal' | 'supplier' | 'c_user' | string;
  aigcUserId?: number;
  username?: string;
  role?: string;
  bizLine?: string;
  deptCode?: string;
  deptAllProjects?: boolean;
  orgId?: number;
  orgName?: string;
  groupName?: string;
  isSupplier?: boolean;
  allowedProjects?: string[];
  enterpriseMode?: boolean;
  yuntuEnabled?: boolean;
  canAccessManage?: boolean;
  manageEntryPath?: string;
  canUseCustomApiKey?: boolean;
};

/** 当前用户绑定专属 Key 的积分摘要。 */
export type AuthKeyQuotaSummary = components['schemas']['AuthKeyQuota'];

export type AuthPolicy = components['schemas']['AuthRegistrationPolicy'] & {
  allowPublicRegister?: boolean;
  requireMembershipForByok?: boolean;
};

export const DEFAULT_AUTH_POLICY: AuthPolicy = {
  requireEmailCodeOnRegister: false,
  smtpConfigured: false,
};

export interface AuthSessionPayload {
  authenticated: boolean;
  user: AuthUserSummary | null;
  quota: AuthKeyQuotaSummary | null;
  authPolicy?: AuthPolicy;
  enterpriseMode?: boolean;
  yuntuDisabled?: boolean;
  error?: string;
}

/** 获取内部员工/管理员/供应商对应的「贝壳AGI」默认落地路径。 */
export function resolveAigcManageEntryPath(user?: AuthUserSummary | null): string {
  const explicit = user?.manageEntryPath?.trim();
  if (explicit) return explicit;
  return '/manage/dashboard/workplace';
}

/** 推导宿主「贝壳AGI」入口 Origin（同源单入口下返回空串；双子域兼容模式返回对应子域 Origin）。 */
export function resolveAigcManageBaseUrl(): string {
  if (typeof window === 'undefined') return '';
  const { protocol, hostname, port } = window.location;
  if (hostname.startsWith('yuntu.')) {
    const portPart = port ? `:${port}` : '';
    return `${protocol}//aigc.${hostname.slice(6)}${portPart}`;
  }
  return '';
}

export interface UserBoundKeyRecord {
  id: string;
  keyPrefix: string;
  boundUserId: string;
  assignedEmail: string;
  microsTotal: number;
  microsUsed: number;
  microsReserved: number;
  microsAvailable: number;
  grantPoints?: number;
  purchasedPoints?: number;
  pointsTotal: number;
  pointsUsed: number;
  pointsReserved: number;
  pointsAvailable: number;
  status: string;
  expiresAt: string;
  lastUsedAt: string;
  createdAt: string;
  updatedAt: string;
}

export interface RelayUsageLogItem {
  id: string;
  model: string;
  modality: string;
  points: number;
  pointsMicros: number;
  status: string;
  createdAt: string;
}

export interface RelayAccountResponse {
  hasActiveKey: boolean;
  activeKey: UserBoundKeyRecord | null;
  canReplaceKey: boolean;
  enterpriseMode?: boolean;
  recentLogs: RelayUsageLogItem[];
}

export interface RelayCatalogItemResponse {
  modelId: string;
  name: string;
  vendor: string;
  modality: 'multimodal' | 'image' | 'video' | 'voice';
  adapter?: string;
  isThinking?: boolean;
  billing: 'unit' | 'token';
  unit: string;
  points: number;
  priceInPoints: number;
  priceOutPoints: number;
  protocols: string[];
}

export interface RelayCatalogResponse {
  pointsPerYuan: number;
  items: RelayCatalogItemResponse[];
}

export class AuthApiError extends Error {
  readonly status: number;
  readonly code?: string;
  readonly retryAfterSec?: number;
  readonly remainingAttempts?: number;
  readonly authPolicy?: AuthPolicy;

  constructor(
    message: string,
    status: number,
    extra?: { code?: string; retryAfterSec?: number; remainingAttempts?: number; authPolicy?: AuthPolicy },
  ) {
    super(message);
    this.status = status;
    this.code = extra?.code;
    this.retryAfterSec = extra?.retryAfterSec;
    this.remainingAttempts = extra?.remainingAttempts;
    this.authPolicy = extra?.authPolicy;
  }
}

function normalizeAuthPolicy(raw?: Partial<AuthPolicy>): AuthPolicy | undefined {
  if (!raw || typeof raw !== 'object') return undefined;
  return {
    requireEmailCodeOnRegister: Boolean(raw.requireEmailCodeOnRegister),
    smtpConfigured: Boolean(raw.smtpConfigured),
    ...(typeof raw.allowPublicRegister === 'boolean'
      ? { allowPublicRegister: raw.allowPublicRegister }
      : {}),
    ...(typeof raw.requireMembershipForByok === 'boolean'
      ? { requireMembershipForByok: raw.requireMembershipForByok }
      : {}),
  };
}

async function parseJson<T>(res: Response): Promise<T> {
  const data = (await res.json().catch(() => ({}))) as {
    success?: boolean;
    error?: string;
    code?: string;
    retryAfterSec?: number;
    remainingAttempts?: number;
    authPolicy?: Partial<AuthPolicy>;
  };
  if (!res.ok || data.success !== true) {
    throw new AuthApiError(
      data.error || (res.ok ? '服务端响应格式异常，请刷新页面后重试' : `请求失败 (${res.status})`),
      res.status,
      {
        code: data.code,
        retryAfterSec: data.retryAfterSec,
        remainingAttempts: data.remainingAttempts,
        authPolicy: normalizeAuthPolicy(data.authPolicy),
      },
    );
  }
  return data as T;
}

const LEGACY_MANAGE_TOKEN_STORAGE_KEY = 'meituan_novel_auth_token';

/** 清理浏览器历史遗留的管理端 Bearer Token，防止与最新 HttpOnly SSO Cookie 冲突触发跳转闪烁。 */
function clearLegacyManageTokenStorage(): void {
  if (typeof window === 'undefined') return;
  try {
    window.localStorage.removeItem(LEGACY_MANAGE_TOKEN_STORAGE_KEY);
    window.sessionStorage.removeItem(LEGACY_MANAGE_TOKEN_STORAGE_KEY);
  } catch {
    /* ignore storage errors */
  }
}

function requireSignedInUser(user?: AuthUserSummary | null, status = 200): AuthUserSummary {
  if (!user || typeof user !== 'object' || typeof user.id !== 'string' || !user.id.trim()) {
    throw new AuthApiError('登录会话响应不完整，请刷新重试', status);
  }
  return user;
}

export async function fetchAuthMe(ssoTicket?: string): Promise<AuthSessionPayload> {
  const search = ssoTicket ? `ssoTicket=${encodeURIComponent(ssoTicket)}` : undefined;
  const res = await apiRequest('GET', '/api/auth/me', {
    credentials: 'include',
    search,
  });
  const data = await parseJson<{
    authenticated?: boolean;
    user?: AuthUserSummary | null;
    quota?: AuthKeyQuotaSummary | null;
    authPolicy?: Partial<AuthPolicy>;
    enterpriseMode?: boolean;
    yuntuDisabled?: boolean;
    error?: string;
  }>(res);
  return {
    authenticated: Boolean(data.authenticated && data.user),
    user: data.user ?? null,
    quota: data.quota ?? null,
    authPolicy: normalizeAuthPolicy(data.authPolicy) ?? DEFAULT_AUTH_POLICY,
    enterpriseMode: Boolean(data.enterpriseMode),
    yuntuDisabled: Boolean(data.yuntuDisabled),
    error: typeof data.error === 'string' ? data.error : undefined,
  };
}

export async function sendEmailCode(
  email: string,
  purpose: components['schemas']['AuthEmailCodeRequest']['purpose'],
  signal?: AbortSignal,
): Promise<{
  cooldownSec: number;
  expiresInSec: number;
}> {
  const res = await apiRequest('POST', '/api/auth/email/send-code', {
    credentials: 'include',
    signal,
    json: { email, purpose },
  });
  return parseJson<{ cooldownSec: number; expiresInSec: number }>(res);
}

export async function registerUser(
  input: operations['post_api_auth_register']['requestBody']['content']['application/json'],
): Promise<AuthSessionPayload> {
  const res = await apiRequest('POST', '/api/auth/register', {
    credentials: 'include',
    json: input,
  });
  const data = await parseJson<{
    authenticated?: boolean;
    user?: AuthUserSummary | null;
    quota?: AuthKeyQuotaSummary | null;
    authPolicy?: Partial<AuthPolicy>;
  }>(res);
  clearLegacyManageTokenStorage();
  return {
    authenticated: true,
    user: requireSignedInUser(data.user, res.status),
    quota: data.quota ?? null,
    authPolicy: normalizeAuthPolicy(data.authPolicy),
  };
}

export async function loginWithPassword(account: string, password: string): Promise<AuthSessionPayload> {
  const res = await apiRequest('POST', '/api/auth/login/password', {
    credentials: 'include',
    json: {
      account,
      username: account,
      email: account,
      password,
    } as unknown as { email: string; password: string },
  });
  const data = await parseJson<{
    user?: AuthUserSummary | null;
    quota?: AuthKeyQuotaSummary | null;
    authPolicy?: Partial<AuthPolicy>;
    enterpriseMode?: boolean;
    yuntuDisabled?: boolean;
  }>(res);
  clearLegacyManageTokenStorage();
  return {
    authenticated: true,
    user: requireSignedInUser(data.user, res.status),
    quota: data.quota ?? null,
    authPolicy: normalizeAuthPolicy(data.authPolicy),
    enterpriseMode: Boolean(data.enterpriseMode),
    yuntuDisabled: Boolean(data.yuntuDisabled),
  };
}

export async function updateUserProfile(input: {
  nickname?: string;
  signature?: string;
  avatar?: string;
  email?: string;
  phone?: string;
  department?: string;
  title?: string;
}): Promise<AuthUserSummary> {
  const res = await apiRequest('PUT', '/api/auth/user/profile', {
    credentials: 'include',
    json: input,
  });
  const data = await parseJson<{ user?: AuthUserSummary }>(res);
  return requireSignedInUser(data.user, res.status);
}

export async function changeUserPassword(oldPassword: string, newPassword: string): Promise<void> {
  const res = await apiRequest('PUT', '/api/auth/user/password', {
    credentials: 'include',
    json: { oldPassword, newPassword },
  });
  await parseJson<{ success: boolean }>(res);
}

export async function loginWithCode(email: string, code: string): Promise<AuthSessionPayload> {
  const res = await apiRequest('POST', '/api/auth/login/code', {
    credentials: 'include',
    json: { email, code },
  });
  const data = await parseJson<{
    user?: AuthUserSummary | null;
    quota?: AuthKeyQuotaSummary | null;
    authPolicy?: Partial<AuthPolicy>;
  }>(res);
  clearLegacyManageTokenStorage();
  return {
    authenticated: true,
    user: requireSignedInUser(data.user, res.status),
    quota: data.quota ?? null,
    authPolicy: normalizeAuthPolicy(data.authPolicy),
  };
}

export async function resetPassword(input: {
  email: string;
  code: string;
  password: string;
}): Promise<AuthSessionPayload> {
  const res = await apiRequest('POST', '/api/auth/password/reset', {
    credentials: 'include',
    json: input,
  });
  const data = await parseJson<{
    user?: AuthUserSummary | null;
    quota?: AuthKeyQuotaSummary | null;
  }>(res);
  clearLegacyManageTokenStorage();
  return {
    authenticated: true,
    user: requireSignedInUser(data.user, res.status),
    quota: data.quota ?? null,
  };
}

export async function logoutUser(): Promise<void> {
  clearLegacyManageTokenStorage();
  const res = await apiRequest('POST', '/api/auth/logout', { credentials: 'include' });
  await parseJson<{ success: boolean }>(res);
}

export async function fetchRelayAccount(): Promise<RelayAccountResponse> {
  const res = await apiRequest('GET', '/api/relay/account', { credentials: 'include' });
  const data = await parseJson<{
    hasActiveKey?: boolean;
    activeKey?: UserBoundKeyRecord | null;
    canReplaceKey?: boolean;
    recentLogs?: RelayUsageLogItem[];
  }>(res);
  return {
    hasActiveKey: Boolean(data.hasActiveKey),
    activeKey: data.activeKey ?? null,
    canReplaceKey: data.canReplaceKey ?? true,
    recentLogs: data.recentLogs ?? [],
  };
}

export async function bindRelayKey(key: string): Promise<{ activeKey: UserBoundKeyRecord }> {
  const res = await apiRequest('POST', '/api/relay/keys/bind', {
    credentials: 'include',
    json: { key },
  });
  return parseJson<{ activeKey: UserBoundKeyRecord }>(res);
}

export interface RedeemRelayCodeResponse {
  success: true;
  points: number;
  activeKey: UserBoundKeyRecord;
}

export async function redeemRelayCode(code: string): Promise<RedeemRelayCodeResponse> {
  const res = await apiRequest('POST', '/api/relay/redeem', {
    credentials: 'include',
    json: { code },
  });
  return parseJson<RedeemRelayCodeResponse>(res);
}

export async function fetchRelayCatalog(): Promise<RelayCatalogResponse> {
  const res = await apiRequest('GET', '/api/relay/catalog', { credentials: 'include' });
  const data = await parseJson<{
    pointsPerYuan?: number;
    items?: RelayCatalogItemResponse[];
  }>(res);
  return {
    pointsPerYuan: Number(data.pointsPerYuan) > 0 ? Number(data.pointsPerYuan) : 10,
    items: Array.isArray(data.items) ? data.items : [],
  };
}
