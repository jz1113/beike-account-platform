import { apiFetch, proxyMediaUrl } from '@client/shared/api/apiClient';
import { compressImageForSubmission } from '@client/shared/media/image-utils';
import { dataUrlToBlob } from '@client/shared/media/downloadMedia';
import { resolveRefMediaFile } from '@client/shared/media/refMediaRegistry';
import type { MediaAttachment } from '@client/shared/media/creationTypes';

/** Persist conversation media before sending URLs to the backend or saving history. */
export async function persistAssistantMedia(attachments: MediaAttachment[], signal?: AbortSignal, onSaved?: (attachment: MediaAttachment, index: number) => void,
  session?: { id: string; check: () => Promise<void>; onDeleted: () => void },
): Promise<MediaAttachment[]> {
  const saved = new Map<string, string>();
  const result: MediaAttachment[] = [];
  const upload = async (body: Blob, contentType?: string) => {
    await session?.check();
    signal?.throwIfAborted();
    const headers: Record<string, string> = {};
    if (contentType) headers['Content-Type'] = contentType;
    if (session) headers['X-Assistant-Thread-Id'] = encodeURIComponent(session.id);
    const response = await apiFetch('/api/assistant/media', { method: 'POST', body, signal,
      headers: contentType || session ? headers : undefined,
    }).catch((error: unknown) => {
      signal?.throwIfAborted();
      if (!contentType) throw new Error('参考图上传失败：无法连接本地服务。附件已保留，请稍后重试');
      throw error;
    });
    if (session && response.status === 410) {
      session.onDeleted();
      signal?.throwIfAborted();
    }
    return response;
  };
  const remember = async (attachment: MediaAttachment, uploaded = false) => {
    if (uploaded) await session?.check();
    signal?.throwIfAborted();
    onSaved?.(attachment, result.length);
    result.push(attachment);
  };
  for (const attachment of attachments) {
    signal?.throwIfAborted();
    if (attachment.type === 'video' && !attachment.url.startsWith('/storage/')) {
      const source = resolveRefMediaFile(attachment.url) || (attachment.url.startsWith('data:') ? dataUrlToBlob(attachment.url) : await fetch(proxyMediaUrl(attachment.url), { signal }).then((response) => {
        if (!response.ok) throw new Error('无法读取原视频，请重新上传');
        return response.blob();
      }));
      if (!source) throw new Error('无法读取原视频，请重新上传');
      if (source.size > 100_000_000) throw new Error('视频超过 100 MB，请压缩或截取片段后上传');
      const response = await upload(source, attachment.mime || (source.type.startsWith('video/') ? source.type : /\.mov$/i.test(attachment.name || '') ? 'video/quicktime' : /\.webm$/i.test(attachment.name || '') ? 'video/webm' : 'video/mp4'));
      const body = await response.json();
      if (!response.ok || !body.success || !body.url) throw new Error(body.error || '对话视频保存失败，附件已保留');
      await remember({ ...attachment, url: body.url }, true);
      continue;
    }
    if (attachment.type !== 'image' || /^\/storage\/(?:[^/]+\/)?assistant-attachments\//.test(attachment.url || '')) {
      await remember(attachment);
      continue;
    }
    let url = saved.get(attachment.url);
    const uploaded = !url;
    if (!url) {
      if (!attachment.url) throw new Error('原参考图已丢失，请重新载入');
      let input: File | string = attachment.url;
      if (!/^(data:|blob:)/.test(attachment.url)) {
        const original = await fetch(proxyMediaUrl(attachment.url), { signal });
        if (!original.ok) throw new Error('无法读取参考图，请重新载入');
        input = new File([await original.blob()], attachment.name || 'reference');
      }
      const data = await compressImageForSubmission(input, 4_000_000);
      // Decode in memory: desktop CSP blocks fetch(data:) even though img-src allows it.
      const blob = dataUrlToBlob(data);
      const response = await upload(blob);
      const body = await response.json().catch(() => {
        throw new Error(`参考图上传失败：服务返回异常（HTTP ${response.status}），附件已保留`);
      });
      if (!response.ok || !body.success || !body.url) throw new Error(body.error || '对话图片保存失败');
      url = body.url as string;
      saved.set(attachment.url, url);
    }
    await remember({ ...attachment, url, thumbnailUrl: url }, uploaded);
  }
  return result;
}
