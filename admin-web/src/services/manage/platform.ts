import { request } from '@umijs/max';
import { type ApiRes, unwrap, downloadWithAuth } from './transport';
import type {
  AiModelCatalogItem,
  AiProviderSite,
  CloudGpuOverviewResponse,
  DailyReportConfig,
  DailyReportPreview,
  DailyReportsOverview,
  PlatformDocPreview,
  PlatformPullConfig,
  ProbeSiteResponse,
  TechApiKey,
} from './types';

export type TechStorageProviderKind = 'tos' | 'oss' | 'qiniu';

export interface TechStorageConfigPayload {
  enabled: boolean;
  persistResults?: boolean;
  provider: TechStorageProviderKind;
  region?: string;
  endpoint?: string;
  bucketName: string;
  publicDomain?: string;
  accessKeyId: string;
  secretAccessKey?: string;
  apiPrefix?: string;
  materialsPrefix?: string;
  jdPrefix?: string;
  jdAssetsPrefix?: string;
  zone?: string;
}

export interface TechStorageConfigView {
  enabled: boolean;
  persistResults: boolean;
  provider: TechStorageProviderKind;
  region: string;
  endpoint: string;
  bucketName: string;
  publicDomain: string;
  accessKeyId: string;
  hasSecret: boolean;
  maskedSecret: string;
  apiPrefix: string;
  materialsPrefix: string;
  jdPrefix: string;
  jdAssetsPrefix: string;
  zone: string;
  configured: boolean;
  source: 'server_config' | 'env' | 'none';
  updatedBy: string;
  updatedAt: number;
}

export interface TechStorageProbeResult {
  ok: boolean;
  provider: string;
  region: string;
  endpoint: string;
  testUrl: string;
  message: string;
}

export interface TechStorageSlimSyncResult {
  dryRun: boolean;
  multiviewConverted: number;
  visualAssetsConverted: number;
  envStatsBackfilled: number;
  redundantDirsRemoved: number;
  backupsArchivedAndClean: number;
  cloudSyncedAssets: number;
  cloudSyncedMultiviews: number;
  cloudSyncedPosts?: number;
  lruBytesFreed: number;
  freedBytes: number;
  freedMB: number;
  cloudConfigured: boolean;
  cloudProvider?: string;
  errors?: string[];
}

export const platformApi = {
  // 4. API 管理与多模态模型网关
  listTechKeys: () => unwrap(request<ApiRes<TechApiKey[]>>('/api/tech/keys')),
  saveTechKey: (payload: Partial<TechApiKey>) =>
    unwrap(
      request<ApiRes<TechApiKey>>(
        payload.id ? `/api/tech/keys/${payload.id}` : '/api/tech/keys',
        { method: payload.id ? 'PUT' : 'POST', data: payload },
      ),
    ),
  deleteTechKey: (id: number) =>
    unwrap(request<ApiRes<null>>(`/api/tech/keys/${id}`, { method: 'DELETE' })),

  listPlatformPullConfigs: () =>
    unwrap(request<ApiRes<PlatformPullConfig[]>>('/api/tech/platform/configs')),
  savePlatformPullConfig: (
    bizLine: string,
    payload: Partial<PlatformPullConfig>,
  ) =>
    unwrap(
      request<ApiRes<PlatformPullConfig>>(
        `/api/tech/platform/configs/${encodeURIComponent(bizLine)}`,
        {
          method: 'PUT',
          data: payload,
        },
      ),
    ),
  getPlatformPullDoc: (bizLine: string, masked = false) =>
    unwrap(
      request<ApiRes<PlatformDocPreview>>(
        `/api/tech/platform/configs/${encodeURIComponent(bizLine)}/doc?masked=${masked ? '1' : '0'}`,
      ),
    ),
  downloadPlatformPullDoc: (
    bizLine: string,
    filename: string,
    masked = false,
  ) =>
    downloadWithAuth(
      `/api/tech/platform/configs/${encodeURIComponent(bizLine)}/doc.md?masked=${masked ? '1' : '0'}`,
      filename,
    ),

  listAiSites: () =>
    unwrap(request<ApiRes<AiProviderSite[]>>('/api/tech/ai/sites')),
  saveAiSite: (payload: Partial<AiProviderSite>) =>
    unwrap(
      request<ApiRes<AiProviderSite>>(
        payload.id
          ? `/api/tech/ai/sites/${payload.id}`
          : '/api/tech/ai/sites',
        { method: payload.id ? 'PUT' : 'POST', data: payload },
      ),
    ),
  deleteAiSite: (id: number) =>
    unwrap(
      request<ApiRes<null>>(`/api/tech/ai/sites/${id}`, { method: 'DELETE' }),
    ),
  probeAiSite: (id: number) =>
    unwrap(
      request<ApiRes<ProbeSiteResponse>>(`/api/tech/ai/sites/${id}/probe`, {
        method: 'POST',
      }),
    ),

  listAiModels: () =>
    unwrap(request<ApiRes<AiModelCatalogItem[]>>('/api/tech/ai/models')),
  saveAiModel: (payload: Partial<AiModelCatalogItem>) =>
    unwrap(
      request<ApiRes<AiModelCatalogItem>>(
        payload.id
          ? `/api/tech/ai/models/${payload.id}`
          : '/api/tech/ai/models',
        { method: payload.id ? 'PUT' : 'POST', data: payload },
      ),
    ),
  deleteAiModel: (id: number) =>
    unwrap(
      request<ApiRes<null>>(`/api/tech/ai/models/${id}`, { method: 'DELETE' }),
    ),

  clearLogs: () =>
    unwrap(request<ApiRes<null>>('/api/logs', { method: 'DELETE' })),

  listDailyReports: () =>
    unwrap(request<ApiRes<DailyReportsOverview>>('/api/tech/daily-reports')),
  saveDailyReportConfig: (
    bizLine: string,
    payload: Partial<DailyReportConfig>,
  ) =>
    unwrap(
      request<ApiRes<DailyReportConfig>>(
        `/api/tech/daily-reports/${encodeURIComponent(bizLine)}`,
        {
          method: 'PUT',
          data: payload,
        },
      ),
    ),
  previewDailyReport: (
    bizLine: string,
    mode: 'realtime' | 'deadline' = 'realtime',
  ) =>
    unwrap(
      request<ApiRes<DailyReportPreview>>(
        `/api/tech/daily-reports/${encodeURIComponent(bizLine)}/preview?mode=${mode}`,
      ),
    ),
  sendDailyReport: (
    bizLine: string,
    payload: {
      triggerType: 'test' | 'manual';
      channelType?: string;
      webhookUrl?: string;
      deadline?: string;
    },
  ) =>
    unwrap(
      request<ApiRes<DailyReportPreview>>(
        `/api/tech/daily-reports/${encodeURIComponent(bizLine)}/send`,
        {
          method: 'POST',
          data: payload,
        },
      ),
    ),

  getStorageConfig: () =>
    unwrap(request<ApiRes<TechStorageConfigView>>('/api/tech/storage/config')),
  saveStorageConfig: (payload: TechStorageConfigPayload) =>
    unwrap(
      request<ApiRes<TechStorageConfigView>>('/api/tech/storage/config', {
        method: 'PUT',
        data: payload,
      }),
    ),
  testStorageConfig: (payload: TechStorageConfigPayload) =>
    unwrap(
      request<ApiRes<TechStorageProbeResult>>('/api/tech/storage/test', {
        method: 'POST',
        data: payload,
      }),
    ),
  slimAndSyncStorage: (payload?: {
    dryRun?: boolean;
    cleanBackups?: boolean;
    syncCloud?: boolean;
    enforceQuota?: boolean;
  }) =>
    unwrap(
      request<ApiRes<TechStorageSlimSyncResult>>(
        '/api/tech/storage/slim-and-sync',
        {
          method: 'POST',
          data: payload ?? {
            syncCloud: true,
            enforceQuota: true,
          },
        },
      ),
    ),

  getCloudGpuOverview: (params?: {
    afterLogId?: number;
    jobId?: string;
    nodeId?: string;
    source?: string;
    level?: string;
    limit?: number;
    probe?: boolean;
  }) => {
    const qs = new URLSearchParams();
    if (params?.afterLogId && params.afterLogId > 0) {
      qs.set('afterLogId', String(params.afterLogId));
    }
    if (params?.jobId) qs.set('jobId', params.jobId);
    if (params?.nodeId) qs.set('nodeId', params.nodeId);
    if (params?.source && params.source !== 'ALL') {
      qs.set('source', params.source);
    }
    if (params?.level && params.level !== 'ALL') qs.set('level', params.level);
    if (params?.limit) qs.set('limit', String(params.limit));
    if (params?.probe === false) qs.set('probe', '0');
    const query = qs.toString();
    return unwrap(
      request<ApiRes<CloudGpuOverviewResponse>>(
        `/api/tech/ai/cloud-gpu/overview${query ? `?${query}` : ''}`,
      ),
    );
  },
  clearCloudGpuLogs: (clearJobs = false) =>
    unwrap(
      request<ApiRes<{ cleared: boolean; clearJobs: boolean }>>(
        `/api/tech/ai/cloud-gpu/logs${clearJobs ? '?clearJobs=1' : ''}`,
        { method: 'DELETE' },
      ),
    ),
};
