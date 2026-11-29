import { downloadMediaOrOpen } from '@client/shared/media/downloadMedia';
import { saveToDownloadDir } from '@client/shared/media/saveDownload';
import { getMediaDownloadFilename } from '@shared/domain/media/mediaDownload';
import { getNodeOutputPorts } from '../model/canvasGraph';
import type { CanvasNode } from '../model/types';

type Output = { type: 'text'; content: string }
  | { type: 'audio' | 'video'; url: string }
  | { type: 'image'; url: string };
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

function nodeOutput(node: CanvasNode): Output | undefined {
  const port = getNodeOutputPorts(node)[0];
  if (port?.type === 'prompt') {
    const content = readableText(node);
    if (content) return { type: 'text', content };
  }
  if (node.missingMedia) return;
  if (port?.type === 'audio' && node.audioUrl) return { type: 'audio', url: node.audioUrl };
  if (port?.type === 'video') return node.videoUrl ? { type: 'video', url: node.videoUrl } : undefined;
  if (!node.imageUrl) return;
  return { type: 'image', url: node.imageUrl };
}

export function canvasSaveNodeItems(node: CanvasNode, nodes: CanvasNode[]) {
  const byId = new Map(nodes.map(source => [source.id, source]));
  const seen = new Set<string>();
  const items: ExportItem[] = [];
  for (const id of node.referenceNodeIds ?? []) {
    const source = byId.get(id);
    if (!source || seen.has(source.id)) continue;
    seen.add(source.id);
    const output = nodeOutput(source);
    if (output) items.push({ ...output, id: source.id, title: source.title || '导出素材', originalFileName: source.originalFileName });
  }
  return items;
}

export async function downloadCanvasSaveItem(item: ExportItem, prefix: string, index: number) {
  const stem = `${prefix}_${index}_${item.title}`;
  if (item.type === 'text') {
    const name = item.originalFileName ? getMediaDownloadFilename(item.originalFileName, 'text/plain', '')
      : /\.txt$/i.test(stem) ? stem : stem + '.txt';
    return saveToDownloadDir(name, new Blob([item.content], { type: 'text/plain;charset=utf-8' }));
  }
  const defaultName = item.type === 'audio' ? stem : stem + (item.type === 'video' ? '.mp4' : '.png');
  return downloadMediaOrOpen(item.url, item.originalFileName || defaultName);
}
