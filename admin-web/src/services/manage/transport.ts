import { expireManageSession, getAuthToken } from '@/requestErrorConfig';
import { feedbackMessage } from '@/utils/antdFeedback';

export interface ApiRes<T> {
  success: boolean;
  code: number;
  msg: string;
  errorMessage?: string;
  data: T;
}

export async function unwrap<T>(promise: Promise<ApiRes<T>>): Promise<T> {
  const res = await promise;
  return res.data;
}

let lastFetchErrorText = '';
let lastFetchErrorTime = 0;

function showFetchErrorOnce(msg: string) {
  const now = Date.now();
  if (msg === lastFetchErrorText && now - lastFetchErrorTime < 450) {
    return;
  }
  lastFetchErrorText = msg;
  lastFetchErrorTime = now;
  feedbackMessage.error(msg);
}

async function parseFetchError(
  res: Response,
  fallbackMsg: string,
): Promise<never> {
  if (res.status === 401) {
    expireManageSession();
    throw new Error('登录状态已失效，请重新登录');
  }
  if (res.status === 502 || res.status === 504) {
    const msg = '服务处理超时或网关繁忙，请缩小单批数据量后重试';
    showFetchErrorOnce(msg);
    throw new Error(msg);
  }
  const text = await res.text().catch(() => '');
  let msg = '';
  if (text) {
    try {
      const parsed = JSON.parse(text) as {
        errorMessage?: string;
        msg?: string;
      };
      msg = parsed.errorMessage || parsed.msg || '';
    } catch {
      // 非 JSON 响应（如网关 HTML 错误页）忽略原始标签
    }
  }
  if (res.status === 413) {
    const final413Msg = msg || '上传文件体积超出限制（最大 128MB）';
    showFetchErrorOnce(final413Msg);
    throw new Error(final413Msg);
  }
  const finalMsg = msg || `${fallbackMsg} (${res.status})`;
  showFetchErrorOnce(finalMsg);
  throw new Error(finalMsg);
}

function authHeaders(): Record<string, string> {
  const token = getAuthToken();
  return token ? { Authorization: `Bearer ${token}` } : {};
}

export const MAX_UPLOAD_FILE_BYTES = 128 * 1024 * 1024;

/** 将磁盘 File 立即固化为内存 File，避免 Windows 下 Excel/WPS 独占锁或选后编辑导致 fetch 报网络异常 */
export async function materializeUploadFile(
  file: File,
  maxBytes = MAX_UPLOAD_FILE_BYTES,
): Promise<File> {
  if (file.size > maxBytes) {
    const msg = `上传文件体积超出限制（最大 ${Math.round(maxBytes / (1024 * 1024))}MB）`;
    showFetchErrorOnce(msg);
    throw new Error(msg);
  }
  try {
    const buf = await file.arrayBuffer();
    return new File([buf], file.name, {
      type: file.type || 'application/octet-stream',
      lastModified: file.lastModified,
    });
  } catch {
    const msg =
      '无法读取本地表格文件（可能正被 Excel / WPS 占用或在选择后被修改），请保存并关闭表格软件后重新选择文件';
    showFetchErrorOnce(msg);
    throw new Error(msg);
  }
}

async function prepareUploadBody(fd: FormData): Promise<FormData> {
  const next = new FormData();
  for (const [key, val] of fd.entries()) {
    if (val instanceof File) {
      next.append(key, await materializeUploadFile(val));
    } else {
      next.append(key, val);
    }
  }
  return next;
}

export async function postFormData<T>(
  path: string,
  fd: FormData,
  method = 'POST',
): Promise<T> {
  const safeBody = await prepareUploadBody(fd);
  let res: Response;
  try {
    res = await fetch(path, {
      method,
      credentials: 'same-origin',
      headers: authHeaders(),
      body: safeBody,
    });
  } catch {
    const msg = '网络请求异常，请检查连接后重试';
    showFetchErrorOnce(msg);
    throw new Error(msg);
  }
  if (!res.ok) {
    return parseFetchError(res, '操作失败');
  }
  const rawText = await res.text().catch(() => '');
  let json: ApiRes<T>;
  try {
    json = JSON.parse(rawText) as ApiRes<T>;
  } catch {
    const msg = '服务端返回格式异常，请稍后重试';
    showFetchErrorOnce(msg);
    throw new Error(msg);
  }
  if (!json.success) {
    const msg = json.errorMessage || json.msg || '操作失败';
    showFetchErrorOnce(msg);
    throw new Error(msg);
  }
  return json.data;
}

export async function downloadPostBlob(
  path: string,
  body: FormData | Record<string, unknown>,
  filename: string,
) {
  const isFd = body instanceof FormData;
  const preparedBody = isFd ? await prepareUploadBody(body) : JSON.stringify(body);
  const doFetch = (targetPath: string) =>
    fetch(targetPath, {
      method: 'POST',
      credentials: 'same-origin',
      headers: {
        ...authHeaders(),
        ...(isFd ? {} : { 'Content-Type': 'application/json' }),
      },
      body: preparedBody,
    });

  let res: Response;
  try {
    res = await doFetch(path);
    if ((res.status === 404 || res.status === 405) && path.endsWith('/dedup-check')) {
      res = await doFetch(`${path}.xlsx`);
    }
  } catch {
    const msg = '网络请求异常，导出文件失败';
    showFetchErrorOnce(msg);
    throw new Error(msg);
  }
  if (!res.ok) {
    return parseFetchError(res, '导出文件失败');
  }
  const blob = await res.blob();
  const url = URL.createObjectURL(blob);
  const a = document.createElement('a');
  a.href = url;
  a.download = filename;
  document.body.appendChild(a);
  a.click();
  a.remove();
  setTimeout(() => URL.revokeObjectURL(url), 1000);
}

export const downloadPostWithAuth = downloadPostBlob;

export async function downloadWithAuth(path: string, filename: string) {
  let res: Response;
  try {
    res = await fetch(path, {
      method: 'GET',
      credentials: 'same-origin',
      headers: authHeaders(),
    });
  } catch {
    const msg = '网络请求异常，下载文件失败';
    showFetchErrorOnce(msg);
    throw new Error(msg);
  }
  if (!res.ok) {
    return parseFetchError(res, '下载文件失败');
  }
  const blob = await res.blob();
  const url = URL.createObjectURL(blob);
  const a = document.createElement('a');
  a.href = url;
  a.download = filename;
  document.body.appendChild(a);
  a.click();
  a.remove();
  setTimeout(() => URL.revokeObjectURL(url), 1000);
}

export function buildAuthedDownloadUrl(path: string): string {
  const token = getAuthToken();
  if (!token || typeof window === 'undefined') return path;
  try {
    const url = new URL(path, window.location.href);
    if (url.origin !== window.location.origin || !url.pathname.startsWith('/api/')) return path;
    url.searchParams.set('token', token);
    return url.href;
  } catch {
    return path;
  }
}
