import { apiFetch } from '@client/shared/api/apiClient';
import { mapDbTaskToGenerationTask, type AssetHistoryTask } from '@client/shared/api/mapDbTask';
import { AssetTasksListResponseSchema } from '@shared/contracts/generate';

export async function fetchAssetTasks(page = 1, pageSize = 40, signal?: AbortSignal): Promise<{
  tasks: AssetHistoryTask[];
  total: number;
}> {
  const res = await apiFetch(`/api/assets/tasks?page=${page}&pageSize=${pageSize}&detail=true`, { signal });
  if (!res.ok) {
    throw new Error(`资产任务列表请求失败 (${res.status})`);
  }
  const json = await res.json();
  if (json.success === false) throw new Error(json.error || '资产任务列表加载失败');
  const parsed = AssetTasksListResponseSchema.safeParse(json);
  const rawTasks = parsed.success
    ? (parsed.data.tasks || parsed.data.items || [])
    : (json.tasks || json.items || []);

  const tasks = (rawTasks as Record<string, unknown>[]).map(mapDbTaskToGenerationTask);

  return {
    tasks,
    total: parsed.success ? (parsed.data.total ?? tasks.length) : (typeof json.total === 'number' ? json.total : tasks.length),
  };
}
