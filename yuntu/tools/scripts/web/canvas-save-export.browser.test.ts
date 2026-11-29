import { readFile } from 'node:fs/promises';
import type { Download } from '@playwright/test';
import type { CanvasNode, CanvasProject } from '../../../src/client/features/canvas/model/types';
import { expect, test } from './browser-fixtures';

test('exports linked text and audio as readable files with their real formats', async ({ page }) => {
  const base = { x: 20, y: 60, width: 200, height: 160, createdAt: 1 };
  const audio = Buffer.from('UklGRiYAAABXQVZFZm10IBAAAAABAAEARKwAAIhYAQACABAAZGF0YQIAAAAAAA==', 'base64');
  await page.route('**/storage/local/browser-test/export-tone*', route =>
    route.fulfill({ body: audio, contentType: 'audio/wav' }));
  const nodes: CanvasNode[] = [
    { ...base, type: 'prompt', title: '脚本', id: 'text', content: '第一段，含中文。\n\n第二段 🎬', textPrompt: '模型指令' },
    { ...base, type: 'audio', title: '试音', id: 'audio', audioUrl: '/storage/local/browser-test/export-tone?id=1', originalFileName: '试音.mp3', mediaUpload: true },
    { ...base, type: 'note', title: '旧笔记', id: 'legacy', textHtml: '<p>词组 A &amp; B</p><p>下一行<br>结尾</p>' },
    { ...base, type: 'prompt', title: '空草稿', id: 'empty', textPrompt: '仅有模型指令' },
    { ...base, x: 460, type: 'save', title: '本地保存', id: 'save', savePrefix: '方案', referenceNodeIds: ['text', 'audio', 'legacy', 'empty'] },
  ];
  const project: CanvasProject = { id: 'export-node', title: '素材导出', createdAt: 1, updatedAt: 2, nodes, viewport: { x: 0, y: 0, zoom: 1 } };
  await page.addInitScript(seed => localStorage.setItem('beike_canvas_projects_store', JSON.stringify({ version: 0, state: { projects: [seed] } })), project);
  await page.goto('/?view=canvas&project=' + project.id);
  const card = page.locator('[data-canvas-node-id="save"]');
  await expect(card.getByText('已连入 3 项')).toBeVisible();
  const downloads: Download[] = [];
  page.on('download', download => downloads.push(download));
  await card.getByRole('button', { name: '一键导出全部素材 (3)' }).click();
  await expect.poll(() => downloads.length).toBe(3);
  const files = new Map(await Promise.all(downloads.map(async download =>
    [download.suggestedFilename(), await readFile((await download.path())!)] as const)));
  expect(files.get('方案_1_脚本.txt')?.toString('utf8')).toBe('第一段，含中文。\n\n第二段 🎬');
  expect(files.get('方案_3_旧笔记.txt')?.toString('utf8')).toBe('词组 A & B\n下一行\n结尾');
  expect(files.get('试音.wav')).toEqual(audio);
});
