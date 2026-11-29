import { useSyncExternalStore } from 'react';
import { isImageFile } from '@client/shared/api/mediaUpload';
import type { WorkspaceSnapshot } from '@shared/contracts/assistant';

export type CoverBatchExportRatio = '3:4' | '4:3';

export type CoverBatchSheetRow = {
  row: number;
  title: string;
  url: string;
  ratio: CoverBatchExportRatio;
};

export type StagedCanvasBatch =
  | {
      id: string;
      projectId: string;
      sessionId: string;
      name: string;
      sourceKind: 'folder';
      files: File[];
      ratioMode: CoverBatchExportRatio;
    }
  | {
      id: string;
      projectId: string;
      sessionId: string;
      name: string;
      sourceKind: 'spreadsheet';
      rows: CoverBatchSheetRow[];
      ratioMode: 'follow_sheet';
    };

type StagedBatchSnapshot = NonNullable<NonNullable<WorkspaceSnapshot>['workflow']>['stagedBatch'];

export const COVER_BATCH_MAX_ROWS = 500;
const MAX_SHEET_BYTES = 5 * 1024 * 1024;
const MAX_REGISTRY_ITEMS = 8;

const batchRegistry = new Map<string, StagedCanvasBatch>();
const activeBatchBySession = new Map<string, string>();
const stagingListeners = new Set<() => void>();

function emitStagingChange() {
  stagingListeners.forEach((listener) => listener());
}

function rememberBatch(batch: StagedCanvasBatch) {
  const previousForSession = activeBatchBySession.get(batch.sessionId);
  if (previousForSession && previousForSession !== batch.id) {
    batchRegistry.delete(previousForSession);
  }
  if (batchRegistry.size >= MAX_REGISTRY_ITEMS && !batchRegistry.has(batch.id)) {
    const oldestKey = batchRegistry.keys().next().value;
    if (oldestKey) batchRegistry.delete(oldestKey);
  }
  batchRegistry.set(batch.id, batch);
  activeBatchBySession.set(batch.sessionId, batch.id);
  emitStagingChange();
}

function isHttpImageUrl(value: string): boolean {
  try {
    const parsed = new URL(value);
    return (parsed.protocol === 'https:' || parsed.protocol === 'http:') && !parsed.username && !parsed.password;
  } catch {
    return false;
  }
}

function parseBatchRatio(raw: string): CoverBatchExportRatio | undefined {
  const text = raw.trim();
  if (/^(?:横(?:屏|版)?|4[:：]3|960\s*[x×*]\s*720)$/i.test(text)) return '4:3';
  if (/^(?:竖(?:屏|版)?|3[:：]4|720\s*[x×*]\s*960)$/i.test(text)) return '3:4';
  return undefined;
}

function validateSheetCells(cells: string[][]): CoverBatchSheetRow[] {
  const rows: CoverBatchSheetRow[] = [];
  for (let i = 0; i < cells.length; i++) {
    const line = cells[i] ?? [];
    const [a = '', b = '', c = ''] = [line[0]?.trim() ?? '', line[1]?.trim() ?? '', line[2]?.trim() ?? ''];
    if (!a && !b && !c) continue;
    if (
      i === 0 &&
      (/^(?:横竖屏|比例|画幅|方向|ratio|aspect)$/i.test(c) ||
        (/^(?:标题|主标题|文案|title)$/i.test(a) && /^(?:图片|图片链接|商品图|url|image)$/i.test(b)))
    ) {
      continue;
    }
    const ratio = parseBatchRatio(c);
    const aIsUrl = isHttpImageUrl(a);
    const bIsUrl = isHttpImageUrl(b);
    if (aIsUrl === bIsUrl || !a || !b || !ratio) {
      throw new Error(`第 ${i + 1} 行格式有误：请检查「标题」「HTTP(S) 图片链接」与「横竖屏（3:4 或 4:3）」三列`);
    }
    rows.push({
      row: i + 1,
      title: aIsUrl ? b : a,
      url: aIsUrl ? a : b,
      ratio,
    });
  }
  if (!rows.length || rows.length > COVER_BATCH_MAX_ROWS) {
    throw new Error(`表格需包含 1–${COVER_BATCH_MAX_ROWS} 条有效封面数据`);
  }
  return rows;
}

function parseDelimitedText(raw: string, delimiter: ',' | '\t'): string[][] {
  const text = raw.replace(/^\uFEFF/, '');
  const rows: string[][] = [];
  let row: string[] = [];
  let cell = '';
  let inQuotes = false;
  for (let i = 0; i < text.length; i++) {
    const ch = text[i];
    if (inQuotes) {
      if (ch === '"') {
        if (text[i + 1] === '"') {
          cell += '"';
          i += 1;
        } else {
          inQuotes = false;
        }
      } else {
        cell += ch;
      }
      continue;
    }
    if (ch === '"') {
      inQuotes = true;
    } else if (ch === delimiter) {
      row.push(cell);
      cell = '';
    } else if (ch === '\r' || ch === '\n') {
      if (ch === '\r' && text[i + 1] === '\n') i += 1;
      row.push(cell);
      rows.push(row);
      row = [];
      cell = '';
    } else {
      cell += ch;
    }
  }
  if (cell.length > 0 || row.length > 0) {
    row.push(cell);
    rows.push(row);
  }
  return rows;
}

function columnRefToIndex(ref: string): number {
  const letters = /^[A-Z]+/i.exec(ref)?.[0]?.toUpperCase() ?? '';
  let index = 0;
  for (let i = 0; i < letters.length; i++) {
    index = index * 26 + (letters.charCodeAt(i) - 64);
  }
  return Math.max(0, index - 1);
}

function decodeXmlText(raw: string): string {
  return raw.replace(/&(#x[0-9a-fA-F]+|#\d+|quot|apos|lt|gt|amp);/g, (_m, entity: string) => {
    if (entity === 'quot') return '"';
    if (entity === 'apos') return "'";
    if (entity === 'lt') return '<';
    if (entity === 'gt') return '>';
    if (entity === 'amp') return '&';
    const code = entity.startsWith('#x')
      ? Number.parseInt(entity.slice(2), 16)
      : Number.parseInt(entity.slice(1), 10);
    return Number.isFinite(code) ? String.fromCodePoint(code) : '';
  });
}

async function parseXlsxCells(buffer: ArrayBuffer): Promise<string[][]> {
  const { default: JSZip } = await import('jszip');
  const zip = await JSZip.loadAsync(buffer);

  const sharedStrings: string[] = [];
  const sharedFile = zip.file('xl/sharedStrings.xml');
  if (sharedFile) {
    const sharedXml = await sharedFile.async('string');
    if (typeof DOMParser !== 'undefined') {
      const doc = new DOMParser().parseFromString(sharedXml, 'application/xml');
      const items = Array.from(doc.getElementsByTagNameNS('*', 'si'));
      for (const item of items) {
        const texts = Array.from(item.getElementsByTagNameNS('*', 't')).map((node) => node.textContent ?? '');
        sharedStrings.push(texts.join(''));
      }
    } else {
      for (const siMatch of sharedXml.matchAll(/<(?:\w+:)?si\b[^>]*>([\s\S]*?)<\/(?:\w+:)?si>/g)) {
        const parts = Array.from(siMatch[1].matchAll(/<(?:\w+:)?t\b[^>]*>([\s\S]*?)<\/(?:\w+:)?t>/g)).map((m) =>
          decodeXmlText(m[1]),
        );
        sharedStrings.push(parts.join(''));
      }
    }
  }

  let sheetPath = 'xl/worksheets/sheet1.xml';
  if (!zip.file(sheetPath)) {
    const first = Object.keys(zip.files)
      .filter((name) => /^xl\/worksheets\/sheet\d+\.xml$/i.test(name))
      .sort((a, b) => a.localeCompare(b, undefined, { numeric: true }))[0];
    if (first) sheetPath = first;
  }
  const sheetFile = zip.file(sheetPath);
  if (!sheetFile) throw new Error('Excel 文件中未找到工作表（Sheet1）');

  const sheetXml = await sheetFile.async('string');
  if (typeof DOMParser === 'undefined') {
    const rows: string[][] = [];
    for (const rowMatch of sheetXml.matchAll(/<(?:\w+:)?row\b[^>]*>([\s\S]*?)<\/(?:\w+:)?row>/g)) {
      if (rows.length >= COVER_BATCH_MAX_ROWS + 5) break;
      const values: string[] = [];
      let fallbackIdx = 0;
      for (const cellMatch of rowMatch[1].matchAll(/<(?:\w+:)?c\b([^>]*?)(?:\/>|>([\s\S]*?)<\/(?:\w+:)?c>)/g)) {
        const attrs = cellMatch[1] ?? '';
        const inner = cellMatch[2] ?? '';
        const ref = /\br="([^"]+)"/.exec(attrs)?.[1] ?? '';
        const col = ref ? columnRefToIndex(ref) : fallbackIdx;
        fallbackIdx += 1;
        if (col > 8) continue;
        const cellType = /\bt="([^"]+)"/.exec(attrs)?.[1];
        let text = '';
        if (cellType === 'inlineStr') {
          text = Array.from(inner.matchAll(/<(?:\w+:)?t\b[^>]*>([\s\S]*?)<\/(?:\w+:)?t>/g))
            .map((m) => decodeXmlText(m[1]))
            .join('');
        } else {
          const rawVal = decodeXmlText(/<(?:\w+:)?v\b[^>]*>([\s\S]*?)<\/(?:\w+:)?v>/.exec(inner)?.[1] ?? '');
          if (cellType === 's') {
            const idx = Number.parseInt(rawVal, 10);
            text = Number.isFinite(idx) ? (sharedStrings[idx] ?? '') : '';
          } else {
            text = rawVal;
          }
        }
        values[col] = text;
      }
      rows.push(values);
    }
    return rows;
  }

  const sheetDoc = new DOMParser().parseFromString(sheetXml, 'application/xml');
  const rowNodes = Array.from(sheetDoc.getElementsByTagNameNS('*', 'row')).slice(0, COVER_BATCH_MAX_ROWS + 5);
  return rowNodes.map((rowNode) => {
    const values: string[] = [];
    const cells = Array.from(rowNode.getElementsByTagNameNS('*', 'c'));
    cells.forEach((cellNode, fallbackIdx) => {
      const ref = cellNode.getAttribute('r') ?? '';
      const col = ref ? columnRefToIndex(ref) : fallbackIdx;
      if (col > 8) return;
      const cellType = cellNode.getAttribute('t');
      let text = '';
      if (cellType === 'inlineStr') {
        text = Array.from(cellNode.getElementsByTagNameNS('*', 't'))
          .map((node) => node.textContent ?? '')
          .join('');
      } else {
        const rawVal = cellNode.getElementsByTagNameNS('*', 'v')[0]?.textContent ?? '';
        if (cellType === 's') {
          const idx = Number.parseInt(rawVal, 10);
          text = Number.isFinite(idx) ? (sharedStrings[idx] ?? '') : '';
        } else {
          text = rawVal;
        }
      }
      values[col] = text;
    });
    return values;
  });
}

export async function parseCoverBatchSpreadsheet(file: File): Promise<CoverBatchSheetRow[]> {
  if (file.size > MAX_SHEET_BYTES) throw new Error('表格文件不能超过 5 MB');
  const lower = file.name.toLowerCase();
  if (lower.endsWith('.xlsx')) {
    return validateSheetCells(await parseXlsxCells(await file.arrayBuffer()));
  }
  if (lower.endsWith('.csv') || lower.endsWith('.tsv')) {
    const text = await file.text();
    const delimiter: ',' | '\t' = lower.endsWith('.tsv') || (!text.includes(',') && text.includes('\t')) ? '\t' : ',';
    return validateSheetCells(parseDelimitedText(text, delimiter));
  }
  throw new Error('仅支持 .xlsx 或 .csv 批量表格');
}

async function readEntryFiles(entry: FileSystemEntry, out: Array<{ path: string; file: File }>): Promise<void> {
  if (out.length > COVER_BATCH_MAX_ROWS) return;
  if (entry.name.startsWith('.')) return;
  if (entry.isFile) {
    const fileEntry = entry as FileSystemFileEntry;
    const file = await new Promise<File | undefined>((resolve) => fileEntry.file(resolve, () => resolve(undefined)));
    if (file && isImageFile(file)) out.push({ path: entry.fullPath || file.name, file });
    return;
  }
  if (entry.isDirectory) {
    const dirEntry = entry as FileSystemDirectoryEntry;
    const reader = dirEntry.createReader();
    while (out.length <= COVER_BATCH_MAX_ROWS) {
      const chunk = await new Promise<FileSystemEntry[]>((resolve) =>
        reader.readEntries(resolve, () => resolve([])),
      );
      if (!chunk.length) break;
      for (const child of chunk) {
        await readEntryFiles(child, out);
      }
    }
  }
}

/** 检测拖放是否包含文件夹；若是则递归提取其中的图片作为批次素材。 */
export async function extractDroppedFolderImages(
  dataTransfer: DataTransfer | null,
): Promise<{ name: string; files: File[] } | null> {
  const items = Array.from(dataTransfer?.items ?? []);
  const entries = items
    .map((item) => (typeof item.webkitGetAsEntry === 'function' ? item.webkitGetAsEntry() : null))
    .filter((entry): entry is FileSystemEntry => entry !== null);
  const directories = entries.filter((entry) => entry.isDirectory);
  if (!directories.length) return null;
  const collected: Array<{ path: string; file: File }> = [];
  for (const dir of directories) {
    await readEntryFiles(dir, collected);
  }
  collected.sort((a, b) => a.path.localeCompare(b.path, undefined, { numeric: true }));
  const files = collected.map((item) => item.file);
  if (!files.length) throw new Error('拖入的文件夹中没有可用的图片文件');
  if (files.length > COVER_BATCH_MAX_ROWS) throw new Error(`单次批量最多支持 ${COVER_BATCH_MAX_ROWS} 张商品图`);
  const name = directories.length === 1 ? directories[0].name : `${directories[0].name} 等 ${directories.length} 个文件夹`;
  return { name, files };
}

export function stageCanvasFolderBatch(
  projectId: string,
  sessionId: string,
  name: string,
  rawFiles: FileList | File[],
  ratioMode: CoverBatchExportRatio = '3:4',
): StagedCanvasBatch {
  const files = Array.from(rawFiles)
    .filter((file) => !file.name.startsWith('.') && isImageFile(file))
    .sort((a, b) => (a.webkitRelativePath || a.name).localeCompare(b.webkitRelativePath || b.name, undefined, { numeric: true }));
  if (!files.length) throw new Error('所选文件夹中没有可用的图片文件');
  if (files.length > COVER_BATCH_MAX_ROWS) throw new Error(`单次批量最多支持 ${COVER_BATCH_MAX_ROWS} 张商品图`);
  const folderFromPath = files[0]?.webkitRelativePath?.split('/')[0]?.trim();
  const batch: StagedCanvasBatch = {
    id: `batch-folder-${crypto.randomUUID()}`,
    projectId,
    sessionId,
    name: (name.trim() || folderFromPath || '商品图文件夹').slice(0, 200),
    sourceKind: 'folder',
    files,
    ratioMode,
  };
  rememberBatch(batch);
  return batch;
}

export async function stageCanvasSpreadsheetBatch(
  projectId: string,
  sessionId: string,
  file: File,
): Promise<StagedCanvasBatch> {
  const rows = await parseCoverBatchSpreadsheet(file);
  const batch: StagedCanvasBatch = {
    id: `batch-sheet-${crypto.randomUUID()}`,
    projectId,
    sessionId,
    name: (file.name.trim() || '封面清单.xlsx').slice(0, 200),
    sourceKind: 'spreadsheet',
    rows,
    ratioMode: 'follow_sheet',
  };
  rememberBatch(batch);
  return batch;
}

export function setStagedCanvasFolderRatio(sessionId: string, ratioMode: CoverBatchExportRatio) {
  const id = activeBatchBySession.get(sessionId);
  const current = id ? batchRegistry.get(id) : undefined;
  if (!current || current.sourceKind !== 'folder' || current.ratioMode === ratioMode) return;
  batchRegistry.set(id!, { ...current, ratioMode });
  emitStagingChange();
}

export function clearActiveStagedCanvasBatch(sessionId: string, discardPayload = true) {
  const id = activeBatchBySession.get(sessionId);
  if (!id) return;
  activeBatchBySession.delete(sessionId);
  if (discardPayload) batchRegistry.delete(id);
  emitStagingChange();
}

export function getActiveStagedCanvasBatch(sessionId?: string, projectId?: string): StagedCanvasBatch | undefined {
  if (!sessionId) return undefined;
  const id = activeBatchBySession.get(sessionId);
  const batch = id ? batchRegistry.get(id) : undefined;
  if (!batch || (projectId && batch.projectId !== projectId)) return undefined;
  return batch;
}

export function peekStagedCanvasBatch(id: string, projectId: string): StagedCanvasBatch | undefined {
  const batch = batchRegistry.get(id);
  if (!batch || batch.projectId !== projectId) return undefined;
  return batch;
}

export function consumeStagedCanvasBatch(id: string, projectId: string): StagedCanvasBatch | undefined {
  const batch = batchRegistry.get(id);
  if (!batch || batch.projectId !== projectId) return undefined;
  batchRegistry.delete(id);
  if (activeBatchBySession.get(batch.sessionId) === id) {
    activeBatchBySession.delete(batch.sessionId);
    emitStagingChange();
  }
  return batch;
}

export function toStagedBatchSnapshot(batch?: StagedCanvasBatch): StagedBatchSnapshot | undefined {
  if (!batch) return undefined;
  return {
    id: batch.id,
    name: batch.name,
    sourceKind: batch.sourceKind,
    count: batch.sourceKind === 'folder' ? batch.files.length : batch.rows.length,
    ratioMode: batch.ratioMode,
  };
}

function subscribeStagedBatch(listener: () => void) {
  stagingListeners.add(listener);
  return () => {
    stagingListeners.delete(listener);
  };
}

export function useActiveStagedCanvasBatch(sessionId?: string, projectId?: string): StagedCanvasBatch | undefined {
  return useSyncExternalStore(
    subscribeStagedBatch,
    () => getActiveStagedCanvasBatch(sessionId, projectId),
    () => undefined,
  );
}
