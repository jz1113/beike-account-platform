import { apiFetch } from './apiClient';
import { gatewayFetch } from '@client/shared/api/modelRequests';
import { saveToDownloadDir } from '../media/saveDownload';
import { EXPORT_ZIP_LIMITS } from '@shared/domain/media/mediaDownload';

export interface ExportZipStatistics { total: number; succeeded: number; failed: number; partial: boolean }
export interface ExportZipResult extends ExportZipStatistics { savedVia: 'browser' }

function localExportSources(payload: Record<string, unknown>): Record<string, unknown> {
  if (typeof window === 'undefined' || !Array.isArray(payload.images)) return payload;
  return { ...payload, images: payload.images.map(item => {
    if (!item || typeof item !== 'object' || typeof item.url !== 'string' || !/^https?:\/\//i.test(item.url)) return item;
    try {
      const url = new URL(item.url);
      if (url.origin === window.location.origin && url.pathname.startsWith('/storage/')) {
        return { ...item, url: url.pathname + url.search };
      }
    } catch { /* Leave invalid URLs for the export failure report. */ }
    return item;
  }) };
}

export function readExportZipResult(response: Response): ExportZipStatistics {
  const count = (key: string) => {
    const raw = response.headers.get(key);
    const value = raw && /^\d+$/.test(raw) ? Number(raw) : 0;
    return Number.isSafeInteger(value) ? value : 0;
  };
  const failed = count('X-Export-Failed');
  return { total: count('X-Export-Total'), succeeded: count('X-Export-Succeeded'), failed, partial: failed > 0 || response.headers.get('X-Export-Partial') === 'true' };
}

async function readZipBlob(response: Response): Promise<Blob> {
  if (!response.body) throw new Error('ZIP 文件没有内容，请重新导出');
  const reader = response.body.getReader();
  let downloaded = 0;
  // Let the browser construct its Blob; avoid a second JS array of every received chunk.
  const body = new ReadableStream<Uint8Array>({
    async pull(controller) {
      try {
        const next = await reader.read();
        if (next.done) {
          controller.close();
          return;
        }
        downloaded += next.value.byteLength;
        if (downloaded > EXPORT_ZIP_LIMITS.maxArchiveBytes) throw new Error('ZIP 文件超过 520 MB，请分批导出');
        controller.enqueue(next.value);
      } catch (error) {
        await reader.cancel().catch(() => {});
        controller.error(error);
      }
    },
    cancel(reason) { return reader.cancel(reason); },
  });
  return new Response(body, { headers: { 'Content-Type': 'application/zip' } }).blob();
}

/** Verify the central-directory terminator even when Content-Length is absent. */
async function isCompleteZip(blob: Blob): Promise<boolean> {
  if (blob.size < 26) return false;
  const signature = new Uint8Array(await blob.slice(0, 4).arrayBuffer());
  if (signature[0] !== 80 || signature[1] !== 75 || signature[2] !== 3 || signature[3] !== 4) return false;
  const tailStart = Math.max(0, blob.size - 65557);
  const tail = new Uint8Array(await blob.slice(tailStart).arrayBuffer());
  const view = new DataView(tail.buffer);
  for (let index = tail.length - 22; index >= 0; index--) {
    if (view.getUint32(index, true) !== 0x06054b50) continue;
    if (index + 22 + view.getUint16(index + 20, true) !== tail.length) continue;
    const disk = view.getUint16(index + 4, true);
    const directoryDisk = view.getUint16(index + 6, true);
    const entriesOnDisk = view.getUint16(index + 8, true);
    const entries = view.getUint16(index + 10, true);
    const directorySize = view.getUint32(index + 12, true);
    const directoryStart = view.getUint32(index + 16, true);
    return disk === 0 && directoryDisk === 0 && entries > 0 && entries === entriesOnDisk && directoryStart + directorySize === tailStart + index;
  }
  return false;
}

export async function exportZipDownload(payload: Record<string, unknown>, filename: string): Promise<ExportZipResult> {
  const body = JSON.stringify(localExportSources(payload));
  const request = payload.offlineMatrix === true && Array.isArray(payload.products) && payload.products.length > 0
    ? gatewayFetch : apiFetch;
  const response = await request('/api/generate/export-zip', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body });
  if (!response.ok) {
    const detail = await response.json().catch(() => ({}));
    throw new Error(detail.error || `服务端打包失败: HTTP ${response.status}`);
  }
  if (!response.headers.get('content-type')?.includes('application/zip')) {
    await response.body?.cancel().catch(() => {});
    throw new Error('导出服务未返回 ZIP 文件，请重试');
  }
  const result = readExportZipResult(response);
  if (response.headers.has('X-Export-Succeeded') && result.succeeded === 0) {
    await response.body?.cancel().catch(() => {});
    throw new Error('没有成功导出的媒体文件');
  }
  const rawTotal = response.headers.get('content-length');
  const parsedTotal = rawTotal && /^\d+$/.test(rawTotal) ? Number(rawTotal) : 0;
  const total = Number.isSafeInteger(parsedTotal) && parsedTotal > 0 ? parsedTotal : undefined;
  if (total && total > EXPORT_ZIP_LIMITS.maxArchiveBytes) {
    await response.body?.cancel().catch(() => {});
    throw new Error('ZIP 文件超过 520 MB，请分批导出');
  }
  const blob = await readZipBlob(response);
  if ((total && blob.size !== total) || !await isCompleteZip(blob)) throw new Error('ZIP 文件不完整，请重新导出');
  const savedVia = await saveToDownloadDir(filename, blob);
  return { ...result, savedVia };
}
