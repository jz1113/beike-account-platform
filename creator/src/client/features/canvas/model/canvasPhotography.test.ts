import { expect, it } from 'vitest';
import { appendPhotographyPrompt, photographyPrompt } from './canvasPhotography';
import { canvasNodeToStudioNode } from './studioNodeExport';
import { studioNodeToCanvasNode } from './studioNodeImport';
import type { CanvasNode, StudioScene } from './types';

it.each(['image', 'video'] as const)('preserves a %s node’s custom palette and legacy camera in a project round trip', generationKind => {
  const node: CanvasNode = {
    id: 'photo', title: '节点', type: 'drawing', generationKind, content: '原始 @图片1 画面',
    x: 0, y: 0, width: 400, height: 240, createdAt: 1,
    drawing: {
      model: '', aspect: '16:9', quality: 'medium', count: 1, references: [],
      photography: { styleId: 'modernChinese', compositionId: 'thirds', palette: {
        custom: { id: 'custom', name: '我的色板', colors: ['#224466', '#EEBB88'] },
      } },
      cinemaConfig: { cameraId: 'arriflex-16sr', lensId: 'cooke-s4', focalLengthId: '85' },
    },
  };
  const scene: StudioScene = { nodes: [canvasNodeToStudioNode(node)], connections: [], groups: [], strokes: [], textBoxes: [], view: { x: 0, y: 0, zoom: 1 } };
  const restored = studioNodeToCanvasNode(scene.nodes[0], scene);
  expect(restored.content).toBe(node.content);
  expect(restored.drawing).toMatchObject({ photography: node.drawing!.photography, cinemaConfig: node.drawing!.cinemaConfig });
  const guide = photographyPrompt(restored.drawing);
  expect(guide).toContain('以 #224466 为主色，辅以 #EEBB88');
  expect(guide).toContain('shot on 16mm Arriflex 16SR');
  expect(guide).toContain('Cooke S4 prime lens');
  expect(guide).toContain('85mm focal length');
  const prompt = appendPhotographyPrompt(restored.content!, guide);
  expect(appendPhotographyPrompt(prompt, guide)).toBe(prompt);
});

it('keeps older camera-only nodes usable and ignores a malformed palette or unknown preset', () => {
  const cameraOnly = { cinemaConfig: { cameraId: 'arri-alexa-35' } };
  expect(photographyPrompt(cameraOnly)).toContain('shot on Arri Alexa 35');
  expect(photographyPrompt({ ...cameraOnly, photography: { styleId: 'unknown', palette: { custom: {
    id: 'bad', name: '坏色板', colors: ['#GG0000'],
  } } } })).toBe(photographyPrompt(cameraOnly));
});
