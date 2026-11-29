import { fetchSalesScriptRecords } from '@client/shared/api/assetLibraryCache';
import { apiRequest } from '@client/shared/api/apiRequest';
import { normalizeScriptTemplate, type SalesScriptDomain, type SalesScriptStatus } from '@shared/domain/sales';

export interface StoredSalesScript {
  id: string;
  title: string;
  videoUrl: string;
  videoHash: string;
  depthVideoUrl?: string;
  depthTaskId?: string;
  depthOperationId?: string;
  status: SalesScriptStatus;
  script: SalesScriptDomain;
  model: string;
  promptVersion: string;
  version: number;
  useCount: number;
  updatedAt: string;
}

type Json = Record<string, unknown>;
const record = (value: unknown): Json =>
  value && typeof value === 'object' && !Array.isArray(value) ? (value as Json) : {};
const text = (value: unknown) => (typeof value === 'string' ? value : '');

async function readJSON(response: Response, fallback: string): Promise<Json> {
  const data = record(await response.json().catch(() => null));
  if (response.status === 404 && !data.error) {
    throw new Error('当前服务尚未启用参考脚本接口，请重新启动贝壳服务后重试。');
  }
  if (!response.ok || data.success !== true) {
    throw Object.assign(new Error(text(data.error) || `${fallback}（HTTP ${response.status}）`), {
      status: response.status, code: data.code, gatewayStatus: data.gatewayStatus,
    });
  }
  return data;
}

/** Legacy rows stay readable: the shared normalizer upgrades missing template fields. */
export function storedScriptFrom(value: unknown): StoredSalesScript | null {
  const item = record(value);
  const script = normalizeScriptTemplate(item.script);
  if (!script || !text(item.id)) return null;
  const status = ['draft', 'verified', 'archived'].includes(text(item.status))
    ? (item.status as SalesScriptStatus)
    : 'draft';
  return {
    id: text(item.id),
    title: text(item.title) || script.title,
    videoUrl: text(item.videoUrl),
    videoHash: text(item.videoHash),
    status,
    script,
    depthVideoUrl: text(item.depthVideoUrl),
    depthTaskId: text(item.depthTaskId),
    depthOperationId: text(item.depthOperationId),
    model: text(item.model),
    promptVersion: text(item.promptVersion),
    version: Number(item.version) || 1,
    useCount: Number(item.useCount) || 0,
    updatedAt: text(item.updatedAt),
  };
}

export async function listSalesScripts(signal?: AbortSignal): Promise<StoredSalesScript[]> {
  return (await fetchSalesScriptRecords(signal))
    .map(storedScriptFrom)
    .filter((item): item is StoredSalesScript => Boolean(item));
}

export async function deleteSalesScript(id: string) {
  await readJSON(await apiRequest('DELETE', '/api/sales/scripts/{id}', { pathParams: { id } }), '删除参考脚本失败');
}
