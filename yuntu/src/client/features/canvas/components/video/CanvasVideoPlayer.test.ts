import { createElement } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { describe, expect, it } from 'vitest';
import {
  CanvasUnifiedVideoControls,
  formatVideoResolutionPill,
  resolveImageModelCapabilities,
  resolveVideoModelCapabilities,
} from './CanvasVideoPlayer';

describe('canvas H3 channel settings', () => {
  it('shows the Metaso four resolution tiers and limits every tier to fifteen seconds', () => {
    const caps = resolveVideoModelCapabilities('MiniMax-H3', 'text', '1080P', 'https://metaso.cn/api');
    expect(caps.resolutions).toEqual(['480P', '768P', '1080P', '2K']);
    expect(caps.durations.at(-1)).toBe(15);
  });

  it('caps 2K at 15 seconds and labels saved official tiers as 768p and 2K', () => {
    expect(resolveVideoModelCapabilities('MiniMax-H3', 'text', '2K', 'https://metaso.cn').durations.at(-1)).toBe(15);
    const official = resolveVideoModelCapabilities('MiniMax-H3', 'text', '1080P', 'https://api.minimax.cn');
    expect(official.durations.at(-1)).toBeLessThanOrEqual(15);
    expect(official.resolutions).toEqual(['720P', '1080P']);
    expect(official.resolutions.map(resolution => formatVideoResolutionPill('MiniMax-H3', resolution, 'https://api.minimax.cn')))
      .toEqual(['768p', '2K']);
  });

  it('renders the current unified control with the channel duration limit', () => {
    const html = renderToStaticMarkup(createElement(CanvasUnifiedVideoControls, {
      model: 'MiniMax-H3',
      config: { model: 'MiniMax-H3', quality: '1080P', aspect: '16:9', count: 1, references: [], duration: 30, refMode: 'text', contextIrEnabled: false },
      onChange: () => {},
    }));
    expect(html).toContain('15s');
    expect(html).not.toContain('30s');
  });
});

describe('model-specific capabilities for video and image nodes', () => {
  it('renders MAGI-2 with a fixed ratio and integer duration in the canvas controls', () => {
    const caps = resolveVideoModelCapabilities('magi-2', 'first_last_frame');
    expect(caps.ratios).toEqual(['16:9', '9:16', '1:1', '4:3', '3:4', '21:9']);
    expect(caps.durations).toEqual(Array.from({ length: 27 }, (_, index) => index + 4));
    const html = renderToStaticMarkup(createElement(CanvasUnifiedVideoControls, {
      model: 'magi-2',
      config: { model: 'magi-2', quality: '720P', aspect: 'adaptive', count: 1, references: [], duration: -1, refMode: 'text' },
      onChange: () => {},
    }));
    expect(html).toContain('16:9 · 1080p · 5s');
  });
  it('distinguishes Seedance 2.0 Mini and Seedance 2.5 video capabilities (ratios, resolutions, durations, audio)', () => {
    const mini = resolveVideoModelCapabilities('doubao-seedance-2.0-mini', 'omni', '480P');
    expect(mini.modes.map((m) => m.label)).toEqual(['全能参考', '首帧生视频', '首尾帧', '文生视频', '视频编辑', '视频延长']);
    expect(mini.ratios).toEqual(['16:9', '9:16', '1:1', '4:3', '3:4', '21:9', 'adaptive']);
    expect(mini.resolutions).toEqual(['480P', '720P']);
    expect(mini.durations).toEqual(Array.from({ length: 12 }, (_, i) => i + 4));
    expect(mini.customDurationBounds).toBeUndefined();
    expect(mini.supportsAudio).toBe(true);

    const v25 = resolveVideoModelCapabilities('doubao-seedance-2.5', 'omni', '480P');
    expect(v25.modes.map((m) => m.label)).toEqual(['全能参考', '首帧生视频', '首尾帧', '文生视频', '视频编辑', '视频延长']);
    expect(v25.ratios).toEqual(['16:9', '9:16', '1:1', '4:3', '3:4', '21:9', 'adaptive']);
    expect(v25.resolutions).toEqual(['480P', '720P', '1080P']);
    expect(v25.durations.at(0)).toBe(4);
    expect(v25.durations.at(-1)).toBe(30);
    expect(v25.customDurationBounds).toEqual({ min: 4, max: 30 });
    expect(v25.supportsAudio).toBe(true);
  });

  it('renders unified video parameter summary button with audio indicator when supported', () => {
    const miniMarkup = renderToStaticMarkup(
      createElement(CanvasUnifiedVideoControls, {
        model: 'doubao-seedance-2.0-mini',
        config: { model: 'doubao-seedance-2.0-mini', quality: '480P', aspect: '9:16', count: 1, references: [], duration: 15, refMode: 'omni', audio: true },
        onChange: () => {},
      }),
    );
    expect(miniMarkup).toContain('全能参考');
    expect(miniMarkup).toContain('9:16 · 480p · 15s');
    expect(miniMarkup).toContain('已开启生成音频');

    const v25Markup = renderToStaticMarkup(
      createElement(CanvasUnifiedVideoControls, {
        model: 'doubao-seedance-2.5',
        config: { model: 'doubao-seedance-2.5', quality: '480P', aspect: '9:16', count: 1, references: [], duration: 30, refMode: 'omni', audio: true },
        onChange: () => {},
      }),
    );
    expect(v25Markup).toContain('全能参考');
    expect(v25Markup).toContain('9:16 · 480p · 30s');
    expect(v25Markup).toContain('已开启生成音频');
  });

  it('filters image model capabilities (resolutions, generation quality tiers, background, ratios) by model family', () => {
    const gpt2 = resolveImageModelCapabilities('gpt-image-2');
    expect(gpt2.resolutions.map((r) => r.short)).toEqual(['1K', '2K', '4K', '自定义']);
    expect(gpt2.qualities.map((q) => q.label)).toEqual(['高', '中', '低']);
    expect(gpt2.supportsBackground).toBe(true);

    const gpt25 = resolveImageModelCapabilities('gpt-image-2.5-pro');
    expect(gpt25.qualities.map((q) => q.label)).toEqual(['最高', '极高', '高', '中', '低']);
    expect(gpt25.supportsBackground).toBe(true);

    const banana2 = resolveImageModelCapabilities('nano-banana-2');
    expect(banana2.resolutions.map((r) => r.short)).toEqual(['512px', '1K', '2K', '4K']);
    expect(banana2.qualities).toEqual([]);
    expect(banana2.supportsBackground).toBe(false);

    const seedream45 = resolveImageModelCapabilities('doubao-seedream-4-5-251128');
    expect(seedream45.resolutions.map((r) => r.short)).toEqual(['2K', '4K']);
    expect(seedream45.qualities).toEqual([]);
    expect(seedream45.supportsBackground).toBe(false);

    const mj = resolveImageModelCapabilities('midjourney');
    expect(mj.resolutions).toEqual([]);
    expect(mj.qualities).toEqual([]);
    expect(mj.supportsBackground).toBe(false);
  });
});
