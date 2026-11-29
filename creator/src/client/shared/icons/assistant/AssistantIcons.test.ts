import { createElement } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { describe, expect, it } from 'vitest';
import { BUILTIN_ASSISTANT_SKILLS } from '@shared/domain/assistant/skills/builtin';
import { AssistantSkillIcon, resolveAssistantSkillVisual } from './AssistantIcons';

describe('AssistantSkillIcon', () => {
  it('renders unified 2x2 AI tool matrix skill icon with optional size prop', () => {
    const html = renderToStaticMarkup(createElement(AssistantSkillIcon, { size: 16, className: 'shrink-0' }));
    expect(html).toContain('width="16"');
    expect(html).toContain('height="16"');
    expect(html).toContain('cx="7" cy="7" r="3"');
    expect(html).toContain('M17 3.3C17.65 5.45');
  });
});

describe('resolveAssistantSkillVisual', () => {
  it('能为内置与编排模型技能解析出对应的模型 Logo', () => {
    const minimaxByName = resolveAssistantSkillVisual('MiniMax H3 官方提示词');
    expect(minimaxByName.modelId).toBe('MiniMax-H3');

    const seedanceById = resolveAssistantSkillVisual({ id: 'doubao-seedance-2.0', name: 'Seedance 2.0' });
    expect(seedanceById.modelId).toBe('doubao-seedance-2.0');

    const klingByKeyword = resolveAssistantSkillVisual('可灵 3.0 运动提示词');
    expect(klingByKeyword.modelId).toBe('kling-video-v3');

    const wanByName = resolveAssistantSkillVisual('Wan 3.0 视频专家');
    expect(wanByName.modelId).toBe('wan3.0-video');

    const viduByName = resolveAssistantSkillVisual('Vidu Q3 提示词');
    expect(viduByName.modelId).toBe('viduq3');

    const veoByName = resolveAssistantSkillVisual('Veo 3.1 官方指南');
    expect(veoByName.modelId).toBe('veo3.1');
  });

  it('能为通用内置创作技能分配区分度更高的语义图标类型', () => {
    const cover = resolveAssistantSkillVisual('封面提示词撰写');
    expect(cover.modelId).toBeUndefined();
    expect(cover.kind).toBe('image');

    const ugc = BUILTIN_ASSISTANT_SKILLS.find((skill) => /ugc|带货|sales/i.test(`${skill.id} ${skill.name}`));
    if (ugc) {
      expect(resolveAssistantSkillVisual(ugc).kind).toBe('shirt');
    }

    const storyboard = BUILTIN_ASSISTANT_SKILLS.find((skill) => /storyboard|分镜/i.test(`${skill.id} ${skill.name}`));
    if (storyboard) {
      expect(resolveAssistantSkillVisual(storyboard).kind).toBe('film');
    }

    const threeView = BUILTIN_ASSISTANT_SKILLS.find((skill) => /three-view|三视图/i.test(`${skill.id} ${skill.name}`));
    if (threeView) {
      expect(resolveAssistantSkillVisual(threeView).kind).toBe('camera');
    }
  });

  it('支持从用户自定义技能的默认模型元数据解析 Logo', () => {
    const customSkills = [
      {
        id: 'custom-sora-director',
        name: '我的短片导演',
        meta: { defaultVideoModel: 'sora-2', genres: [], tags: [] },
      },
    ];

    const resolved = resolveAssistantSkillVisual('我的短片导演', customSkills);
    expect(resolved.modelId).toBe('sora-2');
  });
});
