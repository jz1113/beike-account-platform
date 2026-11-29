import { beforeEach, expect, it, vi } from 'vitest';
import type { CanvasNode } from '../model/types';
import { canvasSaveNodeItems, downloadCanvasSaveItem } from './canvasSaveNodeExport';
import { getMediaDownloadFilename } from '@shared/domain/media/mediaDownload';

const { download, save, coverPng } = vi.hoisted(() => ({ download: vi.fn(), save: vi.fn(), coverPng: vi.fn() }));
vi.mock('@client/shared/media/downloadMedia', () => ({ downloadMediaOrOpen: download }));
vi.mock('@client/shared/media/saveDownload', () => ({ saveToDownloadDir: save }));
vi.mock('./coverExport', () => ({ renderCoverPng: coverPng }));

function node(id: string, type: CanvasNode['type'], patch: Partial<CanvasNode> = {}): CanvasNode {
  return { id, type, title: id, createdAt: 1, x: 0, y: 0, width: 200, height: 160, ...patch };
}
function outputs(sources: CanvasNode[], refs = sources.map(source => source.id)) {
  return canvasSaveNodeItems(node('export', 'save', { referenceNodeIds: refs }), sources);
}
beforeEach(() => vi.resetAllMocks());

it('exports only produced content, retains text spacing, and sends audio through the media downloader', async () => {
  const text = node('文本', 'prompt', { content: '  第一行\n下一行  ', textPrompt: '未导出的指令', originalFileName: '合同.md' });
  const audio = node('音轨', 'audio', { audioUrl: '/voice', content: '朗读指令' });
  const { items } = outputs([text, audio, node('草稿', 'prompt', { textPrompt: '仅输入' })], ['文本', '音轨', '草稿', '文本']);
  expect(items.map(item => item.type)).toEqual(['text', 'audio']);
  await downloadCanvasSaveItem(items[0], '导出', 1);
  const [filename, blob] = save.mock.calls[0];
  expect(filename).toBe('合同.txt');
  expect(blob.type).toBe('text/plain;charset=utf-8');
  expect(await blob.text()).toBe(text.content);
  await downloadCanvasSaveItem(items[1], '导出', 2);
  expect(download).toHaveBeenCalledWith('/voice', '导出_2_音轨');
  expect(getMediaDownloadFilename('导出_2_音轨', 'audio/webm;codecs=opus', '/voice')).toBe('导出_2_音轨.webm');
  expect(getMediaDownloadFilename('上传.m4a', 'audio/opus', '/voice')).toBe('上传.opus');
});

it('preserves the media file paths and the PNG conversion for approved covers', async () => {
  const sources = [
    node('图片', 'image', { imageUrl: '/image', originalFileName: '商品.jpeg' }),
    node('镜头', 'drawing', { generationKind: 'video', videoUrl: '/video', imageUrl: '/thumbnail' }),
    node('封面', 'drawing', { generationKind: 'image', imageUrl: '/cover',
      studioRaw: { id: '封面', type: 'gen-image', settings: { beikeCoverExportRatio: '3:4' } } }),
    node('待审核', 'drawing', { generationKind: 'image', taskId: 'review', imageUrl: '/pending',
      studioRaw: { id: '待审核', type: 'gen-image', settings: { beikeCoverReviewTaskId: 'review', beikeCoverReviewUrl: '/pending' } } }),
  ];
  const { items, waitingForReview } = outputs(sources);
  expect(waitingForReview).toBe(true);
  expect(items.map(item => item.type)).toEqual(['image', 'video', 'image']);
  const png = new Blob(['cover'], { type: 'image/png' });
  coverPng.mockResolvedValue(png);
  for (const [index, item] of items.entries()) await downloadCanvasSaveItem(item, '项目', index + 1);
  expect(download.mock.calls).toEqual([['/image', '商品.jpeg'], ['/video', '项目_2_镜头.mp4']]);
  expect(coverPng).toHaveBeenCalledWith('/cover', '3:4');
  expect(save).toHaveBeenCalledWith('封面.png', png);
});
