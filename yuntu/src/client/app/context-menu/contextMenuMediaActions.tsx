import { homeGenerationSettings, isMediaPublishedOnHome, publishMediaResult, unpublishMediaFromHome } from '@client/shared/home-publish/homePublish';
import { fetchMediaBlob } from '@client/shared/media/downloadMedia';
import { uploadStudioFile } from '@client/shared/api/uploadStudioFile';
import { useAppStore } from '@client/store';
import { useCanvasStore } from '@client/features/canvas/store/useCanvasStore';
import { cleanOriginalMediaUrl } from './contextMenuActions';

/**
 * 将图像写入系统剪贴板（必要时通过 Canvas 转为 PNG），失败时降级复制图片直链。
 */
export async function copyImageToClipboard(imageUrl: string): Promise<'image' | 'link' | false> {
  try {
    const blob = await fetchMediaBlob(imageUrl);
    let pngBlob = blob;

    // 浏览器与操作系统剪贴板对非 PNG 格式兼容性较差，统一转为标准 PNG Blob
    if (blob.type !== 'image/png') {
      const canvas = document.createElement('canvas');
      if (typeof createImageBitmap === 'function') {
        const bitmap = await createImageBitmap(blob);
        try {
          canvas.width = bitmap.width;
          canvas.height = bitmap.height;
          const ctx = canvas.getContext('2d');
          if (!ctx) throw new Error('无法初始化 Canvas 2D 绘图上下文');
          ctx.drawImage(bitmap, 0, 0);
        } finally {
          bitmap.close();
        }
      } else {
        const img = new Image();
        img.crossOrigin = 'anonymous';
        const objUrl = URL.createObjectURL(blob);
        try {
          await new Promise<void>((resolve, reject) => {
            img.onload = () => resolve();
            img.onerror = reject;
            img.src = objUrl;
          });
          canvas.width = img.naturalWidth;
          canvas.height = img.naturalHeight;
          const ctx = canvas.getContext('2d');
          if (!ctx) throw new Error('无法初始化 Canvas 2D 绘图上下文');
          ctx.drawImage(img, 0, 0);
        } finally {
          URL.revokeObjectURL(objUrl);
        }
      }

      pngBlob = await new Promise<Blob>((resolve, reject) => {
        canvas.toBlob(
          (b) => (b ? resolve(b) : reject(new Error('Canvas 转换 PNG 失败'))),
          'image/png',
        );
      });
    }

    if (navigator.clipboard && typeof navigator.clipboard.write === 'function') {
      await navigator.clipboard.write([
        new ClipboardItem({
          'image/png': pngBlob,
        }),
      ]);
      return 'image';
    }
  } catch (err) {
    console.warn('[GlobalContextMenu] 写入系统图像剪贴板失败，自动回退至复制链接:', err);
  }

  try {
    await navigator.clipboard.writeText(imageUrl);
    return 'link';
  } catch {
    return false;
  }
}

function showcaseId(url: string): string {
  let hash = 0;
  for (const char of url) hash = (Math.imul(hash, 31) + char.charCodeAt(0)) | 0;
  return `url-${(hash >>> 0).toString(36)}`;
}

export async function toggleHomeShowcase(
  rawUrl: string,
  kind: 'image' | 'video',
  uploaded: Map<string, string>,
  fallbackMeta?: { prompt?: string; title?: string },
): Promise<'published' | 'removed'> {
  const source = cleanOriginalMediaUrl(rawUrl);
  let url = uploaded.get(source) ?? source;
  if (isMediaPublishedOnHome(url)) {
    unpublishMediaFromHome(url);
    return 'removed';
  }
  if (/^blob:/i.test(url)) {
    const blob = await fetchMediaBlob(url);
    const extension =
      blob.type.split('/')[1]?.split(';')[0]?.replace(/^jpeg$/, 'jpg') ||
      (kind === 'video' ? 'mp4' : 'png');
    url = await uploadStudioFile(
      new File([blob], `home-showcase.${extension}`, { type: blob.type }),
      'canvas-showcase',
    );
    if (/^(blob:|data:|local-asset:\/\/)/i.test(url)) {
      throw new Error('素材未保存为可持久访问的地址');
    }
    uploaded.set(source, url);
  }

  const store = useAppStore.getState();
  const task = [...store.generationTasks, ...store.sessions.flatMap((session) => session.tasks)].find(
    (item) => item.resultUrl && cleanOriginalMediaUrl(item.resultUrl) === source,
  );
  if (task) {
    publishMediaResult({
      id: task.id || task.taskId || showcaseId(url),
      prompt: task.prompt || fallbackMeta?.prompt || '',
      title: task.title || fallbackMeta?.title,
      url,
      mediaType: kind,
      settings: homeGenerationSettings(task),
    });
    return 'published';
  }

  for (const project of useCanvasStore.getState().projects) {
    const node = project.nodes.find(
      (item) =>
        (item.imageUrl && cleanOriginalMediaUrl(item.imageUrl) === source) ||
        (item.videoUrl && cleanOriginalMediaUrl(item.videoUrl) === source),
    );
    if (!node) continue;
    publishMediaResult({
      id: `canvas-${node.id}`,
      prompt: node.content || fallbackMeta?.prompt || '',
      title: node.title || project.title || fallbackMeta?.title,
      url,
      mediaType: kind,
      settings: node.drawing
        ? {
            model: node.drawing.model,
            quality: node.drawing.quality,
            aspectRatio: node.drawing.aspect,
            imageQuality: node.drawing.generationQuality,
            videoDuration: node.drawing.duration,
            videoRefMode: node.drawing.refMode,
            referenceImages: node.drawing.references,
            generateAudio: node.drawing.audio,
            videoContextIrEnabled: node.drawing.contextIrEnabled,
          }
        : undefined,
    });
    return 'published';
  }

  publishMediaResult({
    id: showcaseId(url),
    prompt: fallbackMeta?.prompt || '',
    title: fallbackMeta?.title,
    url,
    mediaType: kind,
  });
  return 'published';
}
