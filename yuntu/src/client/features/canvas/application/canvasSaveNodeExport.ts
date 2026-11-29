import { downloadMediaOrOpen } from '@client/shared/media/downloadMedia';
import { saveToDownloadDir } from '@client/shared/media/saveDownload';
import { getMediaDownloadFilename } from '@shared/domain/media/mediaDownload';
import { getNodeOutputPorts } from '../model/canvasGraph';
import { coverBatchFileName, coverReviewSource, coverReviewState, coverWorkflowRole } from '../model/coverBatch';
import { asRecord } from '../model/studioNodeValues';
import type { CanvasNode } from '../model/types';
import { renderCoverPng } from './coverExport';

type Output = { type: 'text'; content: string }
  | { type: 'audio' | 'video'; url: string }
  | { type: 'image'; url: string; coverRatio?: '3:4' | '4:3' | '1:1'; coverTitle?: string };
type ExportItem = Output & { id: string; title: string; originalFileName?: string };

function readableText(node: CanvasNode) {
  if (node.content?.trim()) return node.content;
  if (!node.textHtml?.trim()) return '';
  // Early rich-text drafts can have only HTML. Read their paragraphs without executing embedded markup.
  const template = document.createElement('template');
  template.innerHTML = node.textHtml;
  for (const hidden of template.content.querySelectorAll('script,style,iframe,object,template')) hidden.remove();
  for (const br of template.content.querySelectorAll('br,hr')) br.replaceWith('\n');
  for (const block of template.content.querySelectorAll('p,div,h1,h2,h3,li,blockquote,pre')) block.append('\n');
  return template.content.textContent?.trim() || '';
}

function nodeOutput(node: CanvasNode, posterImageId?: string): Output | undefined {
  const port = getNodeOutputPorts(node)[0];
  if (port?.type === 'prompt') {
    const content = readableText(node);
    if (content) return { type: 'text', content };
  }
  if (node.missingMedia) return;
  if (port?.type === 'audio' && node.audioUrl) return { type: 'audio', url: node.audioUrl };
  if (port?.type === 'video') return node.videoUrl ? { type: 'video', url: node.videoUrl } : undefined;
  if (!node.imageUrl) return;
  const settings = asRecord(node.studioRaw?.settings);
  const ratio = settings.beikeCoverOutputRatio ?? settings.beikeCoverExportRatio ??
    (node.id === posterImageId ? node.drawing?.aspect : undefined);
  const coverRatio = ratio === '3:4' || ratio === '4:3' || (ratio === '1:1' && settings.beikeCoverOutputRatio === '1:1') ? ratio : undefined;
  return { type: 'image', url: node.imageUrl, coverRatio,
    coverTitle: typeof settings.beikeCoverTitle === 'string' ? settings.beikeCoverTitle : undefined };
}

export function canvasSaveNodeItems(node: CanvasNode, nodes: CanvasNode[], posterImageId?: string) {
  const byId = new Map(nodes.map(source => [source.id, source]));
  const seen = new Set<string>();
  let waitingForReview = false;
  const items: ExportItem[] = [];
  for (const id of node.referenceNodeIds ?? []) {
    let source = byId.get(id);
    if (source && coverWorkflowRole(source) === 'review') {
      source = coverReviewSource(source, nodes);
      if (source?.status !== 'success' || source.missingMedia) continue;
    }
    if (!source || seen.has(source.id)) continue;
    seen.add(source.id);
    const review = coverReviewState(asRecord(source.studioRaw?.settings), source.taskId, source.imageUrl || '');
    if (review === 'pending' || review === 'rejected') { waitingForReview = true; continue; }
    const output = nodeOutput(source, posterImageId);
    if (output) items.push({ ...output, id: source.id, title: source.title || '导出素材', originalFileName: getExportSourceName(source, nodes) });
  }
  return { items, waitingForReview };
}

export async function downloadCanvasSaveItem(item: ExportItem, prefix: string, index: number) {
  const stem = `${prefix}_${index}_${item.title}`;
  if (item.type === 'text') {
    const name = item.originalFileName ? getMediaDownloadFilename(item.originalFileName, 'text/plain', '')
      : /\.txt$/i.test(stem) ? stem : stem + '.txt';
    return saveToDownloadDir(name, new Blob([item.content], { type: 'text/plain;charset=utf-8' }));
  }
  if (item.type === 'image' && item.coverRatio) {
    const name = item.coverTitle !== undefined ? coverBatchFileName(item.coverTitle)
      : (item.originalFileName || item.title).replace(/\.[^.]+$/, '') + '.png';
    return saveToDownloadDir(name, await renderCoverPng(item.url, item.coverRatio));
  }
  const defaultName = item.type === 'audio' ? stem : stem + (item.type === 'video' ? '.mp4' : '.png');
  return downloadMediaOrOpen(item.url, item.originalFileName || defaultName);
}

function getExportSourceName(result: CanvasNode, nodes: CanvasNode[]): string | undefined {
  if (result.originalFileName) return result.originalFileName;
  if (result.type !== 'drawing' || !result.imageUrl) return undefined;

  const inputs = (result.referenceNodeIds || [])
    .map(id => nodes.find(node => node.id === id));
  if (!inputs.some(input => input?.studioSubType === 'cover-prompt-writer')) return undefined;

  // Older cover results lack filename metadata. Use the sole direct product
  // image, without following the writer's separate style reference input.
  const products = inputs.filter(input => input?.type === 'image' && input.imageUrl);
  if (products.length !== 1) return undefined;
  const product = products[0];
  // Legacy uploads stored the filename stem in the node title.
  return product?.originalFileName || (product?.title ? `${product.title}.png` : undefined);
}
