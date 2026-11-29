import { extractAssistantDocument, isDocumentFile, LEGACY_OFFICE_EXT_RE } from '@client/shared/api/assistantDocuments';
import { readMediaPreviewUrl, isImageFile, isVideoFile } from '@client/shared/api/mediaUpload';

const TEXT_EXT = /\.(txt|md|csv|json)$/i;
const AUDIO_EXT = /\.(mp3|wav|m4a|aac|ogg|flac)$/i;

export type AgentFileKind = 'audio' | 'ppt' | 'word' | 'text' | 'pdf' | 'sheet' | 'file';

export interface AgentAttachmentMeta {
  name: string;
  kind: AgentFileKind;
  size: number;
  text?: string;
}

const MAX_AGENT_ATTACHMENT_METAS = 64;
const metas = new Map<string, AgentAttachmentMeta>();

function setAgentAttachmentMeta(url: string, meta: AgentAttachmentMeta): void {
  if (metas.has(url)) metas.delete(url);
  metas.set(url, meta);
  while (metas.size > MAX_AGENT_ATTACHMENT_METAS) {
    const oldest = metas.keys().next().value;
    if (!oldest) break;
    metas.delete(oldest);
  }
}

export function isAgentAttachmentFile(file: File): boolean {
  return isDocumentFile(file) || LEGACY_OFFICE_EXT_RE.test(file.name) || file.type.startsWith('audio/') || AUDIO_EXT.test(file.name);
}

export function isAgentAttachmentUrl(url: string): boolean {
  return url.startsWith('agent-file:');
}

export function readAgentAttachment(url: string): AgentAttachmentMeta | undefined {
  const meta = metas.get(url);
  if (meta) {
    metas.delete(url);
    metas.set(url, meta);
  }
  return meta;
}

function kindOf(file: File): AgentFileKind {
  const name = file.name.toLowerCase();
  if (file.type.startsWith('audio/') || AUDIO_EXT.test(name)) return 'audio';
  if (name.endsWith('.ppt') || name.endsWith('.pptx')) return 'ppt';
  if (name.endsWith('.doc') || name.endsWith('.docx')) return 'word';
  if (name.endsWith('.pdf')) return 'pdf';
  if (name.endsWith('.xls') || name.endsWith('.xlsx')) return 'sheet';
  if (file.type.startsWith('text/') || TEXT_EXT.test(name)) return 'text';
  return 'file';
}

export async function loadPromptBarUploads(files: File[], agentMode: boolean, signal?: AbortSignal): Promise<{
  media: Array<{ previewUrl: string; origName: string; file: File }>;
  agentUrls: string[];
  errors: string[];
}> {
  const media: Array<{ previewUrl: string; origName: string; file: File }> = [];
  const agentUrls: string[] = [];
  const errors: string[] = [];
  try {
    for (const file of files) {
      signal?.throwIfAborted();
      try {
        if (agentMode && isAgentAttachmentFile(file) && !isImageFile(file) && !isVideoFile(file)) {
          if (file.type.startsWith('audio/') || AUDIO_EXT.test(file.name)) throw new Error('Agent 暂不支持音频附件，请先转成文字后上传');
          const { text } = await extractAssistantDocument(file, signal);
          signal?.throwIfAborted();
          const url = `agent-file:${globalThis.crypto.randomUUID()}`;
          setAgentAttachmentMeta(url, { name: file.name, kind: kindOf(file), size: file.size, text });
          agentUrls.push(url);
        } else {
          const origName = file.name.replace(/\.[^/.]+$/, '').trim() || file.name;
          const previewUrl = await readMediaPreviewUrl(file);
          media.push({ previewUrl, origName, file });
        }
      } catch (error) {
        signal?.throwIfAborted();
        errors.push(`${file.name}：${error instanceof Error ? error.message : '无法读取参考素材，请重新选择文件'}`);
      }
    }
    signal?.throwIfAborted();
    return { media, agentUrls, errors };
  } finally {
    if (signal?.aborted) {
      agentUrls.forEach(url => metas.delete(url));
      for (const { previewUrl } of media) {
        if (previewUrl.startsWith('blob:')) URL.revokeObjectURL(previewUrl);
      }
    }
  }
}

export function formatAgentAttachmentNote(urls: string[]): string {
  const lines = urls.map((url) => {
    const meta = readAgentAttachment(url);
    if (!meta) return '';
    return `- ${meta.name}（${meta.kind}，${meta.size} 字节）`;
  }).filter(Boolean);
  return lines.length ? `【附件】\n${lines.join('\n')}` : '';
}

export function agentFileLabel(kind: AgentFileKind): string {
  if (kind === 'ppt') return 'PPT';
  if (kind === 'word') return 'Word';
  if (kind === 'pdf') return 'PDF';
  if (kind === 'audio') return '音频';
  if (kind === 'sheet') return 'Excel';
  if (kind === 'text') return '文本';
  return '文件';
}

/** Serializable snapshot: document text must survive reloads and later turns. */
export function snapshotAgentDocuments(urls: string[]) {
  return urls.flatMap(url => {
    const meta = readAgentAttachment(url);
    return meta ? [{ id: url, type: 'document' as const, url: '', name: meta.name, size: meta.size, extractedText: meta.text }] : [];
  });
}
