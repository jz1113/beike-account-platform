import { beforeEach, expect, it, vi } from 'vitest';
import { apiFetch } from '@client/shared/api/apiClient';
import { fetchAssetTasks } from './generationApi';

vi.mock('@client/shared/api/apiClient', () => ({ apiFetch: vi.fn() }));

beforeEach(() => vi.resetAllMocks());

it('loads the requested history page and passes along cancellation', async () => {
  const signal = new AbortController().signal;
  vi.mocked(apiFetch).mockResolvedValueOnce(Response.json({
    items: [{ id: 'archive', prompt: '已保存', status: 'SUCCESS', resultUrl: '/storage/result.png' }],
    total: 81,
  }));
  const result = await fetchAssetTasks(2, 40, signal);
  expect(apiFetch).toHaveBeenCalledExactlyOnceWith('/api/assets/tasks?page=2&pageSize=40&detail=true', { signal });
  expect(result).toEqual({
    tasks: [expect.objectContaining({ id: 'archive', prompt: '已保存', status: 'SUCCESS', resultUrl: '/storage/result.png' })],
    total: 81,
  });
});

it('reports a history request failure to the query caller', async () => {
  vi.mocked(apiFetch).mockResolvedValueOnce(Response.json({ success: false, error: '历史记录暂不可用' }));
  await expect(fetchAssetTasks()).rejects.toThrow('历史记录暂不可用');
});
