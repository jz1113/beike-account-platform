import { describe, beforeEach, it, expect, vi } from 'vitest';
import { studioChannels } from './studioGeneration';
import { assertStudioPromptPreparation, studioPromptPreparationKey } from './studioVideoInput';
import { compilerSettings } from '../model/studioConnections';
import type { StudioScene } from '../model/types';

vi.mock('./studioGeneration', () => ({ studioChannels: vi.fn() }));

describe('视频提交前校验输入', () => {
  const prepChannels = [
    { id: 'wan-route', kind: 'video' as const, route: 'wan-route', modelId: 'wan3.0-video', name: 'wan', metasoH3: false, preferred: false },
    { id: 'h3-route', kind: 'video' as const, route: 'h3-route', modelId: 'minimax-h3', name: 'h3', metasoH3: false, preferred: false },
  ];
  const scene = (): StudioScene => ({ nodes: [{ id: 'video', type: 'gen-video', prompt: '猫奔跑', settings: { model: 'wan-route', ratio: '16:9' }, isGenerating: true, beikeTaskId: 'task' }], connections: [], groups: [], textBoxes: [], strokes: [], view: { x: 0, y: 0, zoom: 1 } });

  beforeEach(() => {
    vi.mocked(studioChannels).mockImplementation(() => prepChannels);
  });

  it('ignores draft metadata and geometry but invalidates model, prompt, parameters and upstream inputs', () => {
    const current = scene(), key = studioPromptPreparationKey(current, 'video');
    current.nodes[0] = { ...current.nodes[0], x: 400, beikePromptOptimization: { draft: '修改稿' } };
    expect(() => assertStudioPromptPreparation(current, 'video', 'task', key)).not.toThrow();
    for (const patch of [{ settings: { model: 'h3-route', ratio: '16:9' } }, { prompt: '新的要求' }, { settings: { model: 'wan-route', ratio: '9:16' } }, { settings: { model: 'wan-route', ratio: '16:9', beikeVideoMode: 'omni' } }]) {
      const changed = scene(); Object.assign(changed.nodes[0], patch);
      expect(() => assertStudioPromptPreparation(changed, 'video', 'task', key)).toThrow('已修改');
    }
    current.nodes.push({ id: 'text', type: 'text-node', content: '新增上游要求' });
    current.connections.push({ id: 'edge', from: 'text', to: 'video' });
    expect(() => assertStudioPromptPreparation(current, 'video', 'task', key)).toThrow('已修改');
  });
  it('invalidates an in-flight native submission when its photography settings change', () => {
    const current = scene(), key = studioPromptPreparationKey(current, 'video');
    current.nodes[0].settings = { ...compilerSettings(current.nodes[0]), beikeDrawingExtras: { photography: { styleId: 'wuxia' } } };
    expect(() => assertStudioPromptPreparation(current, 'video', 'task', key)).toThrow('已修改');
  });
  it('invalidates the draft if a route is remapped to another actual model', () => {
    const current = scene(), key = studioPromptPreparationKey(current, 'video'), previous = prepChannels[0].modelId;
    try { prepChannels[0].modelId = 'doubao-seedance-2.5-pro'; expect(() => assertStudioPromptPreparation(current, 'video', 'task', key)).toThrow('已修改'); }
    finally { prepChannels[0].modelId = previous; }
  });
});
