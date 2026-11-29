import { apiFetch } from './apiClient';
import { LocalizedServiceError } from '@client/shared/i18n/serviceError';

const DOC_EXT_RE = /\.(pdf|docx|pptx|xlsx|xls|md|txt|csv|json)$/i;
export const LEGACY_OFFICE_EXT_RE = /\.(doc|ppt)$/i;
const PLAIN_TEXT_EXT_RE = /\.(txt|md|csv|json)$/i;
const MAX_DOC_CHARS = 80000;
export const SUPPORTED_DOC_FORMATS = ['PDF', 'DOCX', 'PPTX', 'XLSX', 'XLS', 'TXT', 'MD', 'CSV', 'JSON'];
export const FILE_ACCEPT =
  'image/*,video/*,.pdf,.docx,.pptx,.xlsx,.xls,.md,.txt,.csv,.json,application/pdf,application/vnd.openxmlformats-officedocument.wordprocessingml.document,application/vnd.openxmlformats-officedocument.presentationml.presentation,application/vnd.openxmlformats-officedocument.spreadsheetml.sheet,application/vnd.ms-excel,text/plain,text/markdown,text/csv,application/json';

function truncateDocText(text: string): { text: string; truncated: boolean } {
  // eslint-disable-next-line no-control-regex
  const cleaned = (text || '').replace(/\u0000/g, '').trim();
  if (cleaned.length <= MAX_DOC_CHARS) return { text: cleaned, truncated: false };
  return {
    text: `【已截断：原文约 ${cleaned.length} 字，仅保留前 ${MAX_DOC_CHARS} 字】\n\n` + cleaned.slice(0, MAX_DOC_CHARS),
    truncated: true,
  };
}

export function isDocumentFile(file: File): boolean {
  if (DOC_EXT_RE.test(file.name)) return true;
  const t = (file.type || '').toLowerCase();
  return (
    t === 'application/pdf'
    || t.includes('wordprocessingml')
    || t.includes('presentationml')
    || t.includes('spreadsheetml')
    || t === 'application/vnd.ms-excel'
    || t === 'text/plain'
    || t === 'text/markdown'
    || t === 'text/csv'
    || t === 'application/json'
  );
}

/** Extract only supported document formats; callers retain the returned text with the conversation. */
export async function extractAssistantDocument(file: File, signal?: AbortSignal): Promise<{ text: string; truncated: boolean }> {
  if (LEGACY_OFFICE_EXT_RE.test(file.name)) throw new LocalizedServiceError({ key: 'assistant.messageUi.oldDocument' });
  if (!isDocumentFile(file)) {
    throw new LocalizedServiceError({ key: 'assistant.messageUi.unsupportedFile', params: { name: file.name, formats: SUPPORTED_DOC_FORMATS.join(', ') } });
  }
  if (file.size > 15 * 1024 * 1024) throw new LocalizedServiceError({ key: 'assistant.messageUi.documentTooLarge' });
  let result: { text: string; truncated: boolean };
  if (PLAIN_TEXT_EXT_RE.test(file.name) || file.type.startsWith('text/') || file.type === 'application/json') {
    result = truncateDocText(await file.text());
  } else {
    const form = new FormData();
    form.append('file', file);
    const response = await apiFetch('/api/assistant/extract-document', { method: 'POST', body: form, signal });
    const data = await response.json().catch(() => null);
    if (!response.ok || !data?.success || typeof data.text !== 'string') {
      if (!response.ok) {
        const error = typeof data?.error === 'string' ? data.error : '文档解析失败';
        throw Object.assign(new Error(error), { status: response.status, code: data?.code });
      }
      throw new LocalizedServiceError({ key: 'assistant.messageUi.documentParseFailed' });
    }
    const normalized = truncateDocText(data.text);
    result = { text: normalized.text, truncated: Boolean(data.truncated) || normalized.truncated };
  }
  if (!result.text.trim()) throw new LocalizedServiceError({ key: 'assistant.messageUi.emptyDocument' });
  return result;
}
