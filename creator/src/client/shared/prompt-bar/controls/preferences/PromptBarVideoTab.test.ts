import { createElement } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { describe, expect, it } from 'vitest';
import { imageCapabilities } from '@shared/domain/media/imageCapabilities';
import { getVideoModelById } from '@shared/domain/media/video';
import { imageQualityLabel, PromptBarImageTab, promptRewriteStrengthLabel } from './PromptBarImageTab';
import { PromptBarVideoTab } from './PromptBarVideoTab';

function render(baseUrl: string, resolution: string, duration: number, contextIrEnabled?: boolean) {
  const profile = getVideoModelById('MiniMax-H3', baseUrl)!;
  return renderToStaticMarkup(createElement(PromptBarVideoTab, {
    modelId: 'MiniMax-H3', baseUrl, supportedResolutions: profile.supportedResolutions,
    mode: 'text', aspect: '16:9', resolution, duration,
    contextIrEnabled, onContextIrEnabled: () => {},
    onMode: () => {}, onAspect: () => {}, onResolution: () => {}, onDuration: () => {},
  }));
}

describe('H3 video parameter controls', () => {
  it('shows Metaso distinct tiers and caps even a saved 30-second duration at fifteen seconds', () => {
    const html = render('https://metaso.cn/api', '1080P', 30);
    for (const tier of ['480P', '768P', '1080P', '2K']) expect(html).toContain(`title="${tier}"`);
    expect(html).toContain('aria-valuemax="15"');
    expect(html).toContain('aria-valuenow="15"');
    expect(html).toContain('已超过本应用 15 秒上限');
  });

  it('limits 2K to 15 seconds without applying Metaso tiers to official channels', () => {
    expect(render('https://metaso.cn', '2K', 15)).toContain('aria-valuemax="15"');
    const html = render('https://api.minimax.cn', '1080P', 15);
    expect(html).toContain('aria-valuemax="15"');
    expect(html).not.toContain('title="480P"');
    expect(html).not.toContain('title="1080P"');
    expect(html).not.toContain('2 倍计费');
  });

  it('defaults the Metaso Context IR checkbox on and keeps explicit false off', () => {
    const enabled = render('https://metaso.cn', '1080P', 15);
    expect(enabled.match(/<input[^>]+type="checkbox"[^>]*>/)?.[0]).toContain('checked=""');
    expect(enabled).toContain('IR Context 优化素材理解与提示词表达');
    const disabled = render('https://metaso.cn', '1080P', 15, false);
    expect(disabled.match(/<input[^>]+type="checkbox"[^>]*>/)?.[0]).not.toContain('checked');
    expect(disabled).toContain('本次不收取该项费用');
    expect(render('https://ai.comfly.org', '1080P', 15)).not.toContain('type="checkbox"');
  });
});

describe('image tier labels', () => {
  it('labels gpt quality and qwen prompt rewriting', () => {
    expect(imageQualityLabel('low')).toBe('Low');
    expect(imageQualityLabel('medium')).toBe('Medium');
    expect(imageQualityLabel('high')).toBe('High');
    expect(imageQualityLabel('')).toBe('High');
    expect(promptRewriteStrengthLabel('low')).toBe('不改写');
    expect(promptRewriteStrengthLabel('medium')).toBe('改写');
    expect(promptRewriteStrengthLabel('high')).toBe('改写+思考');
    expect(promptRewriteStrengthLabel('xhigh')).toBe('改写+思考');
    expect(promptRewriteStrengthLabel('max')).toBe('改写+思考');
  });
});

describe('model parameter visibility', () => {
  const noop = () => {};
  function video(modelId: string, mode: string, resolution: string, baseUrl?: string) {
    return renderToStaticMarkup(createElement(PromptBarVideoTab, {
      modelId, baseUrl, mode, aspect: '16:9', resolution, duration: 8,
      onMode: noop, onAspect: noop, onResolution: noop, onDuration: noop,
    }));
  }

  it('omits unsupported Seedance Mini ratios, resolutions, and explicit modes on Ark and Comfly', () => {
    for (const baseUrl of ['https://ark.cn-beijing.volces.com/api/v3', 'https://ai.comfly.org']) {
      const html = video('doubao-seedance-2-0-mini-260615', 'omni', '480P', baseUrl);
      for (const label of ['3:2', '2:3', '5:2', '1080P', '4K', '视频编辑', '视频延长']) {
        expect(html).not.toContain(`title="${label}"`);
      }
      for (const label of ['21:9', '16:9', '480P', '720P', '全能参考', '首尾帧']) {
        expect(html).toContain(`title="${label}"`);
      }
    }
  });

  it('shows concrete MAGI-2 parameters for text and frame generation in the conversation composer', () => {
    for (const mode of ['text', 'first_last_frame']) {
      const html = video('magi-2', mode, '1080P', 'https://api.sand.ai');
      for (const ratio of ['21:9', '16:9', '4:3', '1:1', '3:4', '9:16']) expect(html).toContain(`title="${ratio}"`);
      expect(html).not.toContain('title="智能"');
      expect(html).toContain('aria-valuemin="4"');
      expect(html).toContain('aria-valuemax="30"');
    }
  });

  it('omits fixed resolution and duration, and omits a source-locked ratio', () => {
    const fixed = video('omni_flash-10s', 'text', '720P');
    expect(fixed).not.toContain('视频分辨率');
    expect(fixed).not.toContain('视频生成时长');
    const locked = video('doubao-seedance-2.5', 'edit', '720P');
    expect(locked).not.toContain('画面比例');
    expect(locked).not.toContain('视频生成时长');
    expect(locked).toContain('视频分辨率');
  });

  it('omits fixed image tiers and limits rewrite controls to the implemented behavior', () => {
    const image = (model: string) => {
      const caps = imageCapabilities(model);
      return renderToStaticMarkup(createElement(PromptBarImageTab, {
        aspect: '3:4', resolution: '1K', strength: 'high', quality: 'high',
        allowedResolutions: caps.resolutions, allowedQualities: caps.qualities,
        allowedAspectRatios: caps.aspectRatios, strengthMode: caps.strength, rewrite: caps.rewrite,
        onAspect: noop, onResolution: noop, onStrength: noop, onQuality: noop,
      }));
    };
    expect(image('gpt-image-2')).toContain('图片分辨率');
    expect(image('gpt-image-2')).toContain('>High</button>');
    const fixed = image('gpt-image-2-4k');
    expect(fixed).not.toContain('图片分辨率');
    expect(fixed).not.toContain('>High</button>');
    expect(image('wan2.7-image')).toContain('提示词思考');
    expect(image('wan2.7-image')).not.toContain('改写+思考');
    expect(image('qwen-image-2.1-turbo')).toContain('>改写</button>');
    expect(image('qwen-image-2.1-turbo')).not.toContain('改写+思考');
    expect(image('qwen-image-2.1-pro')).toContain('改写+思考');
    expect(imageCapabilities('qwen-image-3.0', 'dashscope', 'https://open-api-create.qianwen.com').rewrite).toBe('toggle');
    expect(imageCapabilities('qwen-image-3.0-pro', 'dashscope', 'https://open-api-create.qianwen.com').rewrite).toBe('toggle');
    expect(imageCapabilities('qwen-image-3.0', 'dashscope', 'https://maas.qianwenaiapi.com').rewrite).toBe('rewrite-and-thinking');
  });
});
