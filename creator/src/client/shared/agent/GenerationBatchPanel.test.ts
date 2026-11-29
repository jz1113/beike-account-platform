import { createElement } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { extractGenerationPrompts } from '@shared/domain/assistant/generationPrompts';
import { configureBrowserRuntime } from '@client/shared/config/runtime';
import GenerationBatchPanel from './GenerationBatchPanel';
import { initialBatchDraft } from './generationBatchDraft';
import { resolveBatchModelSummary, resolvePreferredBatchModel } from './GenerationBatchSettings';
import { agentPromptSource, assistantPromptSource, type GenerationPromptSource } from './generationBatchSources';
import { useAppStore } from '@client/store';
import { agentBatchBindings } from '@client/store/agentBatchAdapter';
import { AgentBatchProvider } from './AgentBatchProvider';
import { PromptBarProvider } from '../prompt-bar/PromptBarProvider';

function renderPanel(source: GenerationPromptSource, defaultOpen = false) {
  return renderToStaticMarkup(createElement(AgentBatchProvider, { value: agentBatchBindings },
    createElement(PromptBarProvider, { value: {
      useSelection: useAppStore,
      readState: useAppStore.getState,
      patchDraft: patch => useAppStore.setState(patch),
    } }, createElement(GenerationBatchPanel, { source, defaultOpen })),
  ));
}

const data = new Map<string, string>();
const storage = {
  getItem: (key: string) => data.get(key) ?? null,
  setItem: (key: string, value: string) => { data.set(key, value); },
  removeItem: (key: string) => { data.delete(key); },
};

beforeEach(() => {
  data.clear();
  configureBrowserRuntime({ storage });
  vi.stubGlobal('window', {
    localStorage: storage,
    addEventListener: vi.fn(),
    removeEventListener: vi.fn(),
  });
  vi.stubGlobal('localStorage', storage);
});

afterEach(() => {
  configureBrowserRuntime({ storage: null });
  vi.unstubAllGlobals();
});

const imageSource: GenerationPromptSource = {
  sourceId: 'agent:session-1:task-1:abc',
  kind: 'agent',
  sessionId: 'session-1',
  replyId: 'task-1',
  media: [],
  entries: [
    {
      id: 'prompt-1',
      title: '可直接复制的绘图提示词',
      prompt: '自然柔和光影，3:4 竖版构图',
      mediaType: 'image',
      aspect: '3:4',
    },
  ],
};

describe('GenerationBatchPanel and GenerationBatchSettings', () => {
  it('defaults to collapsed bar showing active model badge and quick generate button, and renders visual controls when expanded', () => {
    useAppStore.setState({ quickModel: 'gpt-image-2', quickQuality: 'high' });
    const collapsedHtml = renderPanel(imageSource);
    expect(collapsedHtml).toContain('共 1 项：1 张图片');
    expect(collapsedHtml).not.toContain('0 条视频');
    expect(collapsedHtml).toContain('GPT-Image-2');
    expect(collapsedHtml).toContain('· 3:4 · 4K');
    expect(collapsedHtml).toContain('并行生成选中的 1 项');
    expect(collapsedHtml).toContain('展开清单');
    expect(collapsedHtml).not.toContain('aria-label="批量图片模型"');

    const expandedHtml = renderPanel(imageSource, true);
    expect(expandedHtml).toContain('收起清单');
    expect(expandedHtml).toContain('aria-label="批量图片模型"');
    expect(expandedHtml).toContain('画面比例');
    expect(expandedHtml).toContain('1K');
    expect(expandedHtml).toContain('2K');
    expect(expandedHtml).toContain('4K');
    expect(expandedHtml).not.toContain('媒体提交并发数');
  });

  it('syncs initial settings aspect ratio and duration from extracted prompt entries when no draft is saved', () => {
    const mixedSource: GenerationPromptSource = {
      ...imageSource,
      entries: [
        { id: 'img-1', title: '海报', prompt: '9:16 竖版海报', mediaType: 'image', aspect: '9:16' },
        { id: 'vid-1', title: '口播', prompt: '镜头推进', mediaType: 'video', aspect: '9:16', duration: 8 },
      ],
    };
    const draft = initialBatchDraft(mixedSource, useAppStore.getState);
    expect(draft.settings.imageAspect).toBe('9:16');
    expect(draft.settings.videoAspect).toBe('9:16');
    expect(draft.settings.videoDuration).toBe(8);
  });

  it('shows the actual UGC aspect and duration instead of the current global defaults', () => {
    const source = { ...imageSource, entries: extractGenerationPrompts('```video-prompt\n制作一条8秒、9:16竖屏的商品展示视频。0–2秒展示，2–5秒佩戴，5–8秒取下。\n```') };
    const draft = initialBatchDraft(source, useAppStore.getState);
    expect(draft.settings).toMatchObject({ videoAspect: '9:16', videoDuration: 8 });
    expect(draft.drafts[0]).toMatchObject({ aspect: '9:16', duration: 8 });
  });

  it('prefers user-saved or custom synced models over the generic gpt-image-2 seed fallback and summarizes display labels', () => {
    const models = [
      { id: 'qwen-image-3.0-pro', name: 'Qwen Image 3.0 Pro', desc: '已同步', upstreamId: 'qwen-image-3.0-pro' },
      { id: 'gpt-image-2', name: 'GPT Image', desc: '默认', upstreamId: 'gpt-image-2' },
    ];
    data.set('beike_modality_models_v1_image', JSON.stringify([
      { id: 'custom-qwen', name: 'Qwen Image 3.0 Pro', modality: 'image', modelId: 'qwen-image-3.0-pro' },
      { id: 'img_openai', name: 'GPT Image', modality: 'image', modelId: 'gpt-image-2', isDefault: true },
    ]));
    expect(resolvePreferredBatchModel('image', 'gpt-image-2', models)).toBe('qwen-image-3.0-pro');
    expect(resolveBatchModelSummary('image', 'qwen-image-3.0-pro', models).label).toBe('Qwen Image 3.0 Pro');

    data.set('ai_image_gen_model', 'gpt-image-2');
    expect(resolvePreferredBatchModel('image', 'gpt-image-2', models)).toBe('gpt-image-2');
  });

  it('locks image aspect to 16:9 across sources, drafts, and UI for beike-character-three-view', () => {
    const agentSource = agentPromptSource([], {
      id: 'three-view-task',
      title: '人物三视图',
      prompt: '生成1x4三视图',
      model: '',
      size: '',
      quality: '',
      useReferenceImage: false,
      status: 'SUCCESS',
      mediaType: 'agent',
      progress: '100%',
      sessionId: 'session-1',
      agentRequest: { skill: { skillId: 'beike-character-three-view', systemPrompt: 'rule', resources: [] }, reasoningEffort: 'low' },
      agentTurn: { reply: '```image-prompt\n16:9 纯白底 1x4 人物三视图\n```' },
    });
    expect(agentSource.lockedImageAspect).toBe('16:9');
    expect(agentSource.entries[0].aspect).toBe('16:9');

    const chatSource = assistantPromptSource([
      {
        id: 'u1',
        role: 'user',
        content: '生成人物三视图',
        timestamp: 1,
        usedSkill: { name: '人物三视图', skillId: 'beike-character-three-view', systemPrompt: 'rule' },
      },
      {
        id: 'a1',
        role: 'assistant',
        content: '```image-prompt\n3:2 旧比例误写提示词\n```',
        timestamp: 2,
      },
    ], {
      id: 'a1',
      role: 'assistant',
      content: '```image-prompt\n3:2 旧比例误写提示词\n```',
      timestamp: 2,
    }, 'assistant-session-1');
    expect(chatSource.lockedImageAspect).toBe('16:9');
    expect(chatSource.entries[0].aspect).toBe('16:9');

    const draft = initialBatchDraft(chatSource, useAppStore.getState);
    expect(draft.settings.imageAspect).toBe('16:9');
    expect(draft.drafts[0].aspect).toBe('16:9');

    useAppStore.setState({ quickModel: 'gpt-image-2', quickQuality: 'high' });
    const expandedHtml = renderPanel(chatSource, true);
    expect(expandedHtml).toContain('· 16:9');
    expect(expandedHtml).not.toContain('跟随面板');
  });
});
