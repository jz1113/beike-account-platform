import { apiFetch } from '@client/shared/api/apiClient';
import { readClientStorageConfig,storageConfigHeaders } from '@client/shared/api/storagePreferences';

export async function uploadStudioFile(file: File, category: string, signal?: AbortSignal): Promise<string> {
  const form = new FormData();
  form.append('file', file);
  form.append('category', category);
  form.append('customConfig', JSON.stringify(readClientStorageConfig()));
  const res = await apiFetch('/api/assets/storage/upload', {
    method: 'POST',
    signal,
    headers: storageConfigHeaders(),
    body: form,
  });
  const data = await res.json().catch(() => ({}));
  if (!res.ok || !data?.success || !data.url) {
    throw Object.assign(new Error(typeof data?.error === 'string' ? data.error : '文件上传失败'), {
      status: res.status,
      code: data?.code,
    });
  }
  return String(data.url);
}
