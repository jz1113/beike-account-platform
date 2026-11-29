import type { AdminIdentity, AdminOverviewData, RelayChannelRecord, UpsertChannelInput, UpsertBindingInput, ChannelModelBinding, ProbeChannelBalanceInput, SyncChannelBalanceResponse, PricingSetting, ModelPricingMatrixItem, ChannelDiscoveryResult, CreateAdminModelInput, ImportChannelModelsInput, PlatformKeyRecord, AdminLogRow, SMTPConfigDTO, AdminAuthPolicyDTO } from '@shared/contracts/admin';
import { apiRequest } from '@client/shared/api/apiRequest';

/** 将后端 ISO UTC 时间戳安全格式化为本地时区精确时间（YYYY-MM-DD HH:mm:ss）。 */
export function formatAdminDateTime(iso?: string): string {
  const raw = String(iso ?? '').trim();
  if (!raw) return '—';
  const date = new Date(raw);
  if (Number.isNaN(date.getTime())) {
    return raw.replace('T', ' ').slice(0, 19);
  }
  const pad = (n: number) => String(n).padStart(2, '0');
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())} ${pad(date.getHours())}:${pad(date.getMinutes())}:${pad(date.getSeconds())}`;
}

export class AdminApiError extends Error {
  readonly status: number;
  readonly retryAfterSec?: number;
  readonly remainingAttempts?: number;

  constructor(message: string, status: number, extra?: { retryAfterSec?: number; remainingAttempts?: number }) {
    super(message);
    this.status = status;
    this.retryAfterSec = extra?.retryAfterSec;
    this.remainingAttempts = extra?.remainingAttempts;
  }
}

export async function parseAdminJson<T>(res: Response): Promise<T> {
  const data = (await res.json().catch(() => ({}))) as {
    success?: boolean;
    error?: string;
    retryAfterSec?: number;
    remainingAttempts?: number;
  };
  if (!res.ok || data.success === false) {
    throw new AdminApiError(
      data.error || `请求失败 (${res.status})`,
      res.status,
      { retryAfterSec: data.retryAfterSec, remainingAttempts: data.remainingAttempts },
    );
  }
  return data as T;
}

const parseJson = parseAdminJson;

export async function fetchAdminMe(): Promise<{
  authenticated: boolean;
  admin: AdminIdentity | null;
  passwordConfigured?: boolean;
}> {
  const res = await apiRequest('GET', '/api/admin/auth/me', { credentials: 'include' });
  return parseJson<{
    authenticated: boolean;
    admin: AdminIdentity | null;
    passwordConfigured?: boolean;
  }>(res);
}

export async function updateAdminPassword(currentPassword: string, newPassword: string): Promise<{ message: string }> {
  const res = await apiRequest('PUT', '/api/admin/auth/password', {
    credentials: 'include',
    json: { currentPassword, newPassword },
  });
  return parseJson<{ message: string }>(res);
}

export async function loginAdmin(username: string, password: string): Promise<{ admin: AdminIdentity }> {
  const res = await apiRequest('POST', '/api/admin/auth/login', {
    credentials: 'include',
    json: { username, password },
  });
  return parseJson<{ admin: AdminIdentity }>(res);
}

export async function logoutAdmin(): Promise<void> {
  const res = await apiRequest('POST', '/api/admin/auth/logout', { credentials: 'include' });
  await parseJson<{ success: boolean }>(res);
}

export async function fetchAdminOverview(range: '24h' | '7d' | '14d' | '30d'): Promise<AdminOverviewData> {
  const res = await apiRequest('GET', '/api/admin/overview', {
    credentials: 'include',
    search: `?range=${encodeURIComponent(range)}`,
  });
  return parseJson<AdminOverviewData>(res);
}

export async function fetchAdminChannels(): Promise<RelayChannelRecord[]> {
  const res = await apiRequest('GET', '/api/admin/channels', { credentials: 'include' });
  const data = await parseJson<{ channels?: RelayChannelRecord[] }>(res);
  return data.channels ?? [];
}

export async function createAdminChannel(input: UpsertChannelInput): Promise<RelayChannelRecord> {
  const res = await apiRequest('POST', '/api/admin/channels', {
    credentials: 'include',
    json: input,
  });
  const data = await parseJson<{ channel: RelayChannelRecord }>(res);
  return data.channel;
}

export async function updateAdminChannel(id: string, input: UpsertChannelInput): Promise<RelayChannelRecord> {
  const res = await apiRequest('PUT', '/api/admin/channels/{id}', {
    credentials: 'include',
    pathParams: { id },
    json: input,
  });
  const data = await parseJson<{ channel: RelayChannelRecord }>(res);
  return data.channel;
}

export async function deleteAdminChannel(id: string): Promise<void> {
  const res = await apiRequest('DELETE', '/api/admin/channels/{id}', {
    credentials: 'include',
    pathParams: { id },
  });
  await parseJson<{ success: boolean }>(res);
}

export async function rechargeAdminChannel(id: string, amountRaw: number, amountYuan: number): Promise<RelayChannelRecord> {
  const res = await apiRequest('POST', '/api/admin/channels/{id}/recharge', {
    credentials: 'include',
    pathParams: { id },
    json: { amountRaw, amountYuan },
  });
  const data = await parseJson<{ channel: RelayChannelRecord }>(res);
  return data.channel;
}

export async function upsertChannelBinding(channelId: string, input: UpsertBindingInput): Promise<ChannelModelBinding> {
  const res = await apiRequest('POST', '/api/admin/channels/{id}/bindings', {
    credentials: 'include',
    pathParams: { id: channelId },
    json: input,
  });
  const data = await parseJson<{ binding: ChannelModelBinding }>(res);
  return data.binding;
}

export async function verifyChannelBinding(channelId: string, bindingId: string): Promise<ChannelModelBinding> {
  const res = await apiRequest('POST', '/api/admin/channels/{id}/bindings/{bindingId}/verify', {
    credentials: 'include',
    pathParams: { id: channelId, bindingId },
  });
  const data = await parseJson<{ binding: ChannelModelBinding }>(res);
  return data.binding;
}

export async function verifyAllChannelBindings(channelId: string): Promise<{ checked: number; passed: number; results: ChannelModelBinding[] }> {
  const res = await apiRequest('POST', '/api/admin/channels/{id}/verify-all', {
    credentials: 'include',
    pathParams: { id: channelId },
  });
  return parseJson<{ checked: number; passed: number; results: ChannelModelBinding[] }>(res);
}

export async function syncAdminChannelBalance(
  channelId: string,
  input?: ProbeChannelBalanceInput,
): Promise<SyncChannelBalanceResponse> {
  const res = await apiRequest('POST', '/api/admin/channels/{id}/sync-balance', {
    credentials: 'include',
    pathParams: { id: channelId },
    ...(input ? { json: input } : {}),
  });
  return parseJson<SyncChannelBalanceResponse>(res);
}

export async function probeAdminChannelBalance(
  editingId: string | null,
  input: ProbeChannelBalanceInput,
): Promise<SyncChannelBalanceResponse> {
  return syncAdminChannelBalance(editingId || '_probe', { ...input, dryRun: true });
}

export async function syncAllAdminChannelBalances(): Promise<{
  synced: number;
  failed: number;
  skipped: number;
  channels: RelayChannelRecord[];
}> {
  const res = await apiRequest('POST', '/api/admin/channels/sync-balances', {
    credentials: 'include',
  });
  return parseJson<{
    synced: number;
    failed: number;
    skipped: number;
    channels: RelayChannelRecord[];
  }>(res);
}

export async function fetchAdminPricing(): Promise<{ setting: PricingSetting; models: ModelPricingMatrixItem[] }> {
  const res = await apiRequest('GET', '/api/admin/pricing', { credentials: 'include' });
  return parseJson<{ setting: PricingSetting; models: ModelPricingMatrixItem[] }>(res);
}

export async function updatePricingSetting(setting: {
  pointsPerYuan: number;
  usdToCnyRate: number;
  minMarginBp: number;
  strategy: string;
  costAveragingMode?: string;
  lowBalanceCents: number;
}): Promise<PricingSetting> {
  const res = await apiRequest('PUT', '/api/admin/pricing/setting', {
    credentials: 'include',
    json: setting,
  });
  const data = await parseJson<{ setting: PricingSetting }>(res);
  return data.setting;
}

function buildModelPathInit(modelId: string) {
  return modelId.includes('/')
    ? { pathParams: { modelId: '_' }, search: `?modelId=${encodeURIComponent(modelId)}` }
    : { pathParams: { modelId } };
}

export async function updateModelPricing(
  modelId: string,
  payload: {
    name?: string | null;
    vendor?: string | null;
    description?: string | null;
    badge?: string | null;
    archived?: boolean | null;
    source?: string | null;
    modality?: string;
    billing?: string;
    unit?: string;
    officialCostCurrency?: string;
    officialCostAmount?: number;
    officialCostOutAmount?: number;
    pricePoints?: number;
    priceInPoints?: number;
    priceOutPoints?: number;
    enabled?: boolean;
  },
): Promise<void> {
  const res = await apiRequest('PUT', '/api/admin/pricing/models/{modelId}', {
    credentials: 'include',
    ...buildModelPathInit(modelId),
    json: { ...payload, modelId },
  });
  await parseJson<{ success: boolean }>(res);
}

export async function createAdminModel(input: CreateAdminModelInput): Promise<void> {
  const res = await apiRequest('POST', '/api/admin/pricing/models', {
    credentials: 'include',
    json: input,
  });
  await parseJson<{ success: boolean }>(res);
}

export async function deleteAdminModel(modelId: string): Promise<{ deletedModelId: string; archivedInsteadOfDeleted?: boolean }> {
  const res = await apiRequest('DELETE', '/api/admin/pricing/models/{modelId}', {
    credentials: 'include',
    ...buildModelPathInit(modelId),
  });
  return parseJson<{ deletedModelId: string; archivedInsteadOfDeleted?: boolean }>(res);
}

export async function discoverAdminChannelModels(channelId: string): Promise<ChannelDiscoveryResult> {
  const res = await apiRequest('GET', '/api/admin/channels/{id}/models', {
    credentials: 'include',
    pathParams: { id: channelId },
  });
  return parseJson<ChannelDiscoveryResult>(res);
}

export async function importAdminChannelModels(input: ImportChannelModelsInput): Promise<{
  createdCount: number;
  skippedCount: number;
  boundCount: number;
}> {
  const res = await apiRequest('POST', '/api/admin/pricing/import', {
    credentials: 'include',
    json: input,
  });
  return parseJson<{ createdCount: number; skippedCount: number; boundCount: number }>(res);
}

export async function autoRaisePricing(modelIds?: string[]): Promise<{ updatedCount: number }> {
  const res = await apiRequest('POST', '/api/admin/pricing/auto-raise', {
    credentials: 'include',
    ...(modelIds && modelIds.length > 0
      ? { json: { modelIds } }
      : {}),
  });
  return parseJson<{ updatedCount: number }>(res);
}

export async function fetchAdminKeys(): Promise<PlatformKeyRecord[]> {
  const res = await apiRequest('GET', '/api/admin/keys', { credentials: 'include' });
  const data = await parseJson<{ keys?: PlatformKeyRecord[] }>(res);
  return data.keys ?? [];
}

export async function createAdminKey(input: {
  points: number;
  paidCents: number;
  assignedEmail?: string;
  note?: string;
  expiresAt?: string;
}): Promise<{ key: PlatformKeyRecord; rawKey: string; warning?: string }> {
  const res = await apiRequest('POST', '/api/admin/keys', {
    credentials: 'include',
    json: input,
  });
  return parseJson<{ key: PlatformKeyRecord; rawKey: string; warning?: string }>(res);
}

export async function topupAdminKey(id: string, input: { points: number; paidCents: number; note?: string }): Promise<{ key: PlatformKeyRecord; warning?: string }> {
  const res = await apiRequest('POST', '/api/admin/keys/{id}/topup', {
    credentials: 'include',
    pathParams: { id },
    json: input,
  });
  return parseJson<{ key: PlatformKeyRecord; warning?: string }>(res);
}

export async function updateAdminKeyStatus(id: string, status: 'active' | 'disabled' | 'revoked'): Promise<PlatformKeyRecord> {
  const res = await apiRequest('POST', '/api/admin/keys/{id}/status', {
    credentials: 'include',
    pathParams: { id },
    json: { status },
  });
  const data = await parseJson<{ key: PlatformKeyRecord }>(res);
  return data.key;
}

export async function replaceAdminKey(id: string, note: string): Promise<{ newKey: PlatformKeyRecord; newRawKey: string; migratedPoints: number }> {
  const res = await apiRequest('POST', '/api/admin/keys/{id}/replace', {
    credentials: 'include',
    pathParams: { id },
    json: { note },
  });
  return parseJson<{ newKey: PlatformKeyRecord; newRawKey: string; migratedPoints: number }>(res);
}

export interface AdminLogsQueryFilters {
  model?: string;
  channelId?: string;
  status?: string;
  userId?: string;
  tokenName?: string;
  startAt?: string;
  endAt?: string;
  limit?: number;
  offset?: number;
}

export async function fetchAdminLogsPage(filters: AdminLogsQueryFilters): Promise<{ logs: AdminLogRow[]; total: number }> {
  const params = new URLSearchParams();
  if (filters.model?.trim()) params.set('model', filters.model.trim());
  if (filters.channelId?.trim()) params.set('channelId', filters.channelId.trim());
  if (filters.status?.trim()) params.set('status', filters.status.trim());
  if (filters.userId?.trim()) params.set('userId', filters.userId.trim());
  if (filters.tokenName?.trim()) params.set('tokenName', filters.tokenName.trim());
  if (filters.startAt?.trim()) params.set('startAt', filters.startAt.trim());
  if (filters.endAt?.trim()) params.set('endAt', filters.endAt.trim());
  if (filters.offset && filters.offset > 0) params.set('offset', String(filters.offset));
  params.set('limit', String(filters.limit ?? 80));
  const res = await apiRequest('GET', '/api/admin/logs', {
    credentials: 'include',
    search: `?${params.toString()}`,
  });
  const data = await parseJson<{ logs?: AdminLogRow[]; total?: number }>(res);
  const logs = data.logs ?? [];
  return { logs, total: typeof data.total === 'number' ? data.total : logs.length };
}


/** 管理员手动核退超期卡死的预扣冻结订单。 */
export async function refundAdminReservation(reservationId: string): Promise<{ message: string }> {
  const res = await apiRequest('POST', '/api/admin/logs/reservations/{id}/refund', {
    credentials: 'include',
    pathParams: { id: reservationId },
  });
  return parseJson<{ message: string }>(res);
}

export interface ReservationReview {
  outcome: 'success' | 'failure';
  evidenceSource: 'provider_invoice' | 'provider_receipt';
  evidenceId: string;
  actualUnits?: number;
  promptTokens?: number;
  completionTokens?: number;
}

export async function reconcileAdminReservation(reservationId: string, review: ReservationReview): Promise<{ message: string }> {
  const res = await apiRequest('POST', '/api/admin/logs/reservations/{id}/reconcile', {
    credentials: 'include',
    pathParams: { id: reservationId },
    json: review,
  });
  return parseJson<{ message: string }>(res);
}

export async function fetchAdminSMTP(): Promise<SMTPConfigDTO> {
  const res = await apiRequest('GET', '/api/admin/system/smtp', { credentials: 'include' });
  const data = await parseJson<{ smtp: SMTPConfigDTO }>(res);
  return data.smtp;
}

export async function saveAdminSMTP(input: {
  smtpHost: string;
  smtpPort: number;
  smtpSecure: string;
  smtpUser: string;
  smtpPass?: string;
  smtpFrom: string;
  clearPassword?: boolean;
}): Promise<SMTPConfigDTO> {
  const res = await apiRequest('PUT', '/api/admin/system/smtp', {
    credentials: 'include',
    json: input,
  });
  const data = await parseJson<{ smtp: SMTPConfigDTO }>(res);
  return data.smtp;
}

export async function testAdminSMTP(to: string): Promise<{ message: string }> {
  const res = await apiRequest('POST', '/api/admin/system/smtp/test', {
    credentials: 'include',
    json: { to },
  });
  return parseJson<{ message: string }>(res);
}

export async function fetchAdminAuthPolicy(): Promise<AdminAuthPolicyDTO> {
  const res = await apiRequest('GET', '/api/admin/system/auth-policy', { credentials: 'include' });
  const data = await parseJson<{ authPolicy: AdminAuthPolicyDTO }>(res);
  return data.authPolicy;
}

export async function saveAdminAuthPolicy(
  input:
    | boolean
    | {
        requireEmailCodeOnRegister?: boolean;
        allowPublicRegister?: boolean;
        requireMembershipForByok?: boolean;
      },
): Promise<AdminAuthPolicyDTO> {
  const payload =
    typeof input === 'boolean' ? { requireEmailCodeOnRegister: input } : input;
  const res = await apiRequest('PUT', '/api/admin/system/auth-policy', {
    credentials: 'include',
    json: payload,
  });
  const data = await parseJson<{ authPolicy: AdminAuthPolicyDTO }>(res);
  return data.authPolicy;
}
