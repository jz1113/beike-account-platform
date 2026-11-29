import { coverBatchFileName,coverSizes,type CoverBatchCompletedItem } from '@client/features/canvas/model/coverBatch';
import { fetchMediaBlob } from '@client/shared/media/downloadMedia';
import { saveToDownloadDir } from '@client/shared/media/saveDownload';
type Ratio = keyof typeof coverSizes;


function escapeCsvCell(value: string): string {
  if (/[",\r\n]/.test(value)) return `"${value.replace(/"/g, '""')}"`;
  return value;
}


/** 打包下载当前批次所有已完成封面（3:4 竖版导出 720×960 PNG，4:3 任务导出无白边 1:1 方图 PNG，附 UTF-8 BOM 明细表）。 */
export async function downloadCoverBatchZip(
  batchName: string,
  items: readonly CoverBatchCompletedItem[],
): Promise<void> {
  if (!items.length) throw new Error('当前批次暂无已完成的封面可导出');
  const { default: JSZip } = await import('jszip');
  const zip = new JSZip();
  const usedNames = new Map<string, number>();
  const manifestRows = ['行号,标题,画幅,版式,导出文件名'];

  for (const item of items) {
    const baseKey = coverBatchFileName(item.title);
    const seen = usedNames.get(baseKey) ?? 0;
    usedNames.set(baseKey, seen + 1);
    const fileName = seen === 0 ? baseKey : coverBatchFileName(item.title, ` (${seen + 1})`);
    const exportRatio = item.ratio === '4:3' ? '1:1' : '3:4';
    const png = await renderCoverPng(item.url, exportRatio, { requireSquare: item.ratio === '4:3' }).catch((err: unknown) => {
      throw new Error(`第 ${item.row} 行「${item.title}」导出失败：${err instanceof Error ? err.message : '未知错误'}`, { cause: err });
    });
    zip.file(fileName, png);
    manifestRows.push(
      [String(item.row), item.title, item.ratio, item.layout || '', fileName]
        .map(escapeCsvCell)
        .join(','),
    );
  }

  zip.file('封面明细.csv', `\uFEFF${manifestRows.join('\r\n')}`);
  const archive = await zip.generateAsync({ type: 'blob' });
  const archiveStem = (batchName.trim() || '批量封面').replace(/[\\/:*?"<>|]/g, '_');
  await saveToDownloadDir(`${archiveStem}.zip`, archive);
}


export async function renderCoverPng(url: string, ratio: Ratio | '1:1', options?: { requireSquare?: boolean }) {
  const image = await createImageBitmap(await fetchMediaBlob(url));
  try {
    if (options?.requireSquare && image.width !== image.height) throw new Error('横屏封面生成的图片不是方图，无法无边框保存，请重新生成');
    const squareSize = Math.max(image.width, image.height);
    const [width, height] = ratio === '1:1' ? [squareSize, squareSize] : coverSizes[ratio];
    const canvas = document.createElement('canvas');
    canvas.width = width;
    canvas.height = height;
    const ctx = canvas.getContext('2d');
    if (!ctx) throw new Error('无法创建封面导出画布');
    ctx.fillStyle = '#ffffff';
    ctx.fillRect(0, 0, width, height);
    const scale = Math.min(width / image.width, height / image.height);
    const w = image.width * scale, h = image.height * scale;
    ctx.drawImage(image, (width - w) / 2, (height - h) / 2, w, h);
    return await new Promise<Blob>((resolve, reject) =>
      canvas.toBlob(blob => blob ? resolve(blob) : reject(new Error('封面导出失败')), 'image/png'));
  } finally { image.close(); }
}