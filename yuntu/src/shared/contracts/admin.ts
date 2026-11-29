/** 管理员会话身份信息。 */
export interface AdminIdentity {
  username: string;
  expiresAt: string;
}


/** 渠道模型三维能力绑定。 */
export interface ChannelModelBinding {
  id: string;
  channelId: string;
  canonicalModelId: string;
  upstreamModelId: string;
  modality: 'multimodal' | 'image' | 'video' | 'voice' | string;
  protocolOverride: string;
  endpointOverride: string;
  unitCostCurrency: string;
  unitCostOverrideMicros: number;
  unitCostOutOverrideMicros: number;
  verifiedStatus: 'unverified' | 'passed' | 'failed' | 'bypassed' | string;
  lastProbeAt: string;
  lastProbeError: string;
  enabled: boolean;
  createdAt: string;
  updatedAt: string;
}


/** 算力渠道记账与查额方式。 */
type ChannelBalanceMode = 'token_quota' | 'none' | 'usage_only' | 'user_self' | 'auto';


/** 算力渠道脱敏记录。 */
export interface RelayChannelRecord {
  id: string;
  name: string;
  protocol: string;
  billingCurrency: 'CNY' | 'USD' | 'QUOTA' | string;
  quotaPerUsd: number;
  customFxRate: string;
  baseUrl: string;
  keyCount: number;
  maskedKeys: string[];
  costFactor: number;
  balanceRaw: number;
  balanceCnyCents: number;
  balanceQueryMode?: ChannelBalanceMode | string;
  upstreamUserId?: string;
  hasSystemToken?: boolean;
  maskedSystemToken?: string;
  balanceSyncAt?: string;
  balanceSyncError?: string;
  balanceSyncNote?: string;
  spentYuan?: number;
  priority: number;
  weight: number;
  status: 'enabled' | 'disabled' | string;
  successRate: number;
  avgLatencyMs: number;
  createdAt: string;
  updatedAt: string;
  bindings?: ChannelModelBinding[];
}


export interface UpsertChannelInput {
  name: string;
  protocol: string;
  billingCurrency: string;
  quotaPerUsd?: number;
  customFxRate?: string;
  baseUrl: string;
  apiKeys?: string[];
  costFactor?: number;
  balanceRaw?: number;
  balanceCnyCents?: number;
  balanceQueryMode?: ChannelBalanceMode | string;
  upstreamUserId?: string;
  systemToken?: string;
  clearSystemToken?: boolean;
  priority?: number;
  weight?: number;
  status?: 'enabled' | 'disabled';
}


export interface ProbeChannelBalanceInput {
  baseUrl?: string;
  billingCurrency?: string;
  quotaPerUsd?: number;
  customFxRate?: string;
  balanceQueryMode?: ChannelBalanceMode | string;
  apiKeys?: string[];
  upstreamUserId?: string;
  systemToken?: string;
  clearSystemToken?: boolean;
  dryRun?: boolean;
}


export interface SyncChannelBalanceResponse {
  modeUsed?: string;
  endpointUsed?: string;
  unlimitedToken?: boolean;
  usedRaw?: number;
  usedCnyYuan?: number;
  balanceRaw?: number;
  balanceCnyCents?: number;
  message?: string;
  channel: RelayChannelRecord;
}


export interface UpsertBindingInput {
  canonicalModelId: string;
  upstreamModelId: string;
  modality: 'multimodal' | 'image' | 'video' | 'voice' | string;
  protocolOverride?: string;
  endpointOverride?: string;
  unitCostCurrency?: string;
  unitCostOverrideMicros?: number;
  unitCostOutOverrideMicros?: number;
  verifiedStatus?: string;
  enabled?: boolean;
}


export type CostAveragingMode = 'weighted' | 'simple_avg' | 'lowest' | 'worst';


export interface PricingSetting {
  pointsPerYuan: number;
  usdToCnyRate: number;
  minMarginBp: number;
  strategy: 'cost_first' | 'priority_first' | string;
  costAveragingMode: CostAveragingMode | string;
  lowBalanceCents: number;
  updatedAt: string;
}


export interface MarginHealth {
  channelId: string;
  channelName: string;
  upstreamModelId?: string;
  protocolOverride?: string;
  endpointOverride?: string;
  costCnyMicros: number;
  sellCnyMicros: number;
  marginBp: number;
  marginPercent: number;
  isLoss: boolean;
  isLowMargin: boolean;
  suggestedPoints: number;
  suggestedMicros: number;
  suggestedInPoints: number;
  suggestedOutPoints: number;
  effectiveCurrency: string;
  effectiveOutCurrency: string;
  channelBillingCurrency: string;
  unitCostCurrency: string;
  unitCostOverrideMicros: number;
  unitCostOutOverrideMicros: number;
  effectiveFxRate: number;
  costFactor: number;
  priority: number;
  weight: number;
  verifiedStatus: string;
  weightShare: number;
  recentCalls: number;
  rawUnitCost: number;
  rawUnitCostOut: number;
  costInCnyYuan: number;
  costOutCnyYuan: number;
  effectiveCostYuan: number;
  effectiveSellYuan: number;
  isCustomOverride: boolean;
}


export interface ModelPricingMatrixItem {
  modelId: string;
  name: string;
  vendor: string;
  modality: string;
  billing: 'unit' | 'token' | string;
  unit: string;
  officialCostCurrency: string;
  officialCostYuan: number;
  officialCostOutYuan: number;
  pricePoints: number;
  priceInPoints: number;
  priceOutPoints: number;
  priceCnyYuan: number;
  avgCostCnyYuan: number;
  minCostCnyYuan: number;
  maxCostCnyYuan: number;
  avgMarginBp: number;
  avgMarginPercent: number;
  worstMarginBp: number;
  worstMarginPercent: number;
  suggestedPoints: number;
  suggestedInPoints: number;
  suggestedOutPoints: number;
  avgWeightSource: string;
  boundChannelCount: number;
  healthyChannelCount: number;
  lossChannelCount: number;
  status: 'healthy' | 'partial_risk' | 'low_margin' | 'loss' | 'unconfigured' | string;
  enabled: boolean;
  description?: string;
  badge?: string;
  archived?: boolean;
  source?: string;
  channelMargins: MarginHealth[];
}

export interface DiscoveredChannelModel {
  modelId: string;
  name: string;
  vendor: string;
  modality: string;
  billing: string;
  unit: string;
  description?: string;
  badge?: string;
  ownedBy?: string;
  inPlaza: boolean;
  archived: boolean;
  alreadyBound: boolean;
}

export interface ChannelDiscoveryResult {
  channelId: string;
  channelName: string;
  protocol: string;
  baseUrl: string;
  models: DiscoveredChannelModel[];
}

export interface CreateAdminModelInput {
  modelId: string;
  name?: string;
  vendor?: string;
  modality?: string;
  billing?: string;
  unit?: string;
  officialCostCurrency?: string;
  officialCostAmount?: number;
  officialCostOutAmount?: number;
  pricePoints?: number;
  priceInPoints?: number;
  priceOutPoints?: number;
  description?: string;
  badge?: string;
  source?: string;
  enabled?: boolean;
  channelId?: string;
  upstreamModelId?: string;
  verifiedStatus?: string;
}

interface ImportChannelModelItem {
  modelId: string;
  name?: string;
  vendor?: string;
  modality?: string;
  billing?: string;
  unit?: string;
  description?: string;
  badge?: string;
  upstreamModelId?: string;
  verifiedStatus?: string;
}

export interface ImportChannelModelsInput {
  channelId?: string;
  bindChannel?: boolean;
  models: ImportChannelModelItem[];
}


export interface PlatformKeyRecord {
  id: string;
  keyPrefix: string;
  boundUserId: string;
  boundUserEmail?: string;
  boundUserName?: string;
  assignedEmail: string;
  microsTotal: number;
  microsUsed: number;
  microsReserved: number;
  microsAvailable: number;
  pointsTotal: number;
  pointsUsed: number;
  pointsReserved: number;
  pointsAvailable: number;
  paidCents: number;
  realizedYuanPerPoint: number;
  note: string;
  status: 'active' | 'disabled' | 'revoked' | string;
  expired?: boolean;
  expiresAt: string;
  lastUsedAt: string;
  createdAt: string;
  updatedAt: string;
}


export interface AdminUserRow {
  id: string;
  email: string;
  nickname: string;
  role?: string;
  status: 'active' | 'disabled' | string;
  activeKeyId: string;
  keyPrefix: string;
  pointsAvailable: number;
  pointsUsed: number;
  activityTier: 'active' | 'recent' | 'dormant' | string;
  loginLockedUntil?: string;
  loginFailures?: number;
  lastActiveAt: string;
  createdAt: string;
}


export interface AdminUsersStats {
  totalUsers: number;
  activeToday: number;
  active7d: number;
  boundKeys: number;
}


export interface AdminLogRow {
  id: string;
  recordType?: 'log' | 'reservation' | string;
  reservationId?: string;
  settlementIntent?: 'awaiting' | 'success' | 'failure';
  canReconcile?: boolean;
  legacyUnverified?: boolean;
  upstreamTaskId?: string;
  userId: string;
  userEmail: string;
  keyId: string;
  keyPrefix: string;
  keyNote?: string;
  model: string;
  modality: string;
  channelId: string;
  channelName: string;
  endpoint?: string;
  clientIp?: string;
  promptTokens?: number;
  completionTokens?: number;
  totalTokens?: number;
  units?: number;
  usageJson: string;
  rawUpstreamCost: number;
  rawCurrency: string;
  costSource: string;
  reservedPoints?: number;
  points: number;
  revenueYuan: number;
  costYuan: number;
  profitYuan: number;
  status: string;
  errorMessage: string;
  latencyMs: number;
  createdAt: string;
  updatedAt?: string;
}


interface OverviewMetrics {
  requestsTotal: number;
  requestsSuccess: number;
  successRate: number;
  pointsConsumed: number;
  revenueYuan: number;
  costYuan: number;
  profitYuan: number;
  marginPercent: number;
  totalPaidYuan: number;
  remainingPoints: number;
  deferredYuan: number;
  channelBalanceYuan?: number;
  enabledChannels?: number;
  totalChannels?: number;
}


interface OverviewSeriesPoint {
  bucket: string;
  requests: number;
  requestsSuccess: number;
  points: number;
  revenueYuan: number;
  costYuan: number;
}


interface OverviewModalityShare {
  modality: string;
  requests: number;
  points: number;
  revenueYuan: number;
}


interface OverviewTopModel {
  model: string;
  modality: string;
  requests: number;
  points: number;
  revenueYuan: number;
  costYuan: number;
}


interface OverviewAlert {
  level: string;
  kind: string;
  target: string;
  message: string;
}


export interface AdminOverviewData {
  range: '24h' | '7d' | '14d' | '30d' | string;
  metrics: OverviewMetrics;
  series?: OverviewSeriesPoint[];
  modalityBreakdown?: OverviewModalityShare[];
  topModels: OverviewTopModel[];
  alerts: OverviewAlert[];
}


export interface SMTPConfigDTO {
  smtpHost: string;
  smtpPort: number;
  smtpSecure: 'ssl' | 'starttls' | 'none' | string;
  smtpUser: string;
  smtpFrom: string;
  hasPassword: boolean;
  source: 'database' | 'env' | 'unconfigured' | string;
}


export interface AdminAuthPolicyDTO {
  requireEmailCodeOnRegister: boolean;
  smtpConfigured: boolean;
  allowPublicRegister?: boolean;
  requireMembershipForByok?: boolean;
}
