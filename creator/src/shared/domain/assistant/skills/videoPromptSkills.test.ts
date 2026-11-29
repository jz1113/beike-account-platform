import { describe, expect, it } from 'vitest';
import { resolveVideoPromptSkill, videoPromptMessages, videoPromptProfiles, videoPromptSkill } from './videoPromptSkills';
import { listApprovedModels } from '@shared/domain/model-registry/modelRegistry';

const modelsWithoutPromptSkill = new Set([
  'magi-2', 'kling-4.0', 'kling-4.0-flash', 'kling-video-v2-5-turbo', 'sora-2', 'sora-2-pro', 'viduq4-preview',
]);

describe('verified video prompt skills', () => {
  it.each([
    ['wan3.0-video','wan3-pe'],['wan3.0-video-prime','wan3-pe'],['MiniMax-H3','h3-prompt-writing'],['h3','h3-prompt-writing'],
    ['doubao-seedance-2.0-mini','sd2-pe'],['doubao-seedance-2.5-pro','sd25-pe'],
    ['minimax-h3-max','h3-prompt-writing'],['gemini-omni-1.1-flash','gemini-omni-flash-api'],
    ['veo3.1-components','scenario-veo'],['grok-1.5-video-15s','scenario-grok-imagine-video'],
  ])('matches %s to its versioned upstream package', (model,id) => expect(videoPromptSkill(model)?.id).toBe(id));
  it('does not use similar models or a Wan editing task as an excuse to apply another skill', () => {
    for(const model of ['wan2.2-t2v','MiniMax-Hailuo-02','seedance-1.5-pro','kling-v3','unknown']) expect(videoPromptSkill(model)).toBeUndefined();
    expect(videoPromptSkill('wan3.0-video','edit')).toBeUndefined();
  });
  it('uses the selected Seedance 2.5 mode template and preserves the input reference metadata', () => {
    const prompt='图1的人物说：“保持原话。”，视频1只参考运镜。';
    const messages=videoPromptMessages({model:'doubao-seedance-2.5-pro',prompt,mode:'omni',duration:8,images:1,videos:1})!;
    expect(messages[0].content).toContain('### 带参考素材的生成');
    expect(messages[0].content).not.toContain('## 视频编辑模板');
    expect(messages[0].content).not.toContain('触发前的自升级');
    const edit=videoPromptMessages({model:'doubao-seedance-2.5-pro',prompt,mode:'edit',images:0,videos:1})!;
    expect(edit[0].content).toContain('## 视频编辑模板');
    expect(edit[0].content).not.toContain('### 带参考素材的生成');
    expect(JSON.parse(messages[1].content)).toMatchObject({originalPrompt:prompt,duration:8,references:{images:1,videos:1,audio:0}});
  });
  it.each(['h3','minimax-h3-max'])('loads the correct %s guide for reference versus keyframe generation', (model) => {
    const input={model,prompt:'连续推进',images:2,videos:0};
    const skill=videoPromptSkill(model)!;
    const base=skill.files!.find(file=>file.path==='references/base-en.txt')!.content;
    const ref=skill.files!.find(file=>file.path==='references/ref-en.txt')!.content;
    expect(videoPromptMessages({...input,mode:'first_last_frame'})![0].content).toContain(base);
    expect(videoPromptMessages({...input,mode:'first_last_frame'})![0].content).not.toContain(ref);
    expect(videoPromptMessages({...input,mode:'omni'})![0].content).toContain(ref);
  });
  it('binds other approved video models to explicit, traceable skills', () => {
    for (const model of listApprovedModels('video')) {
      if (modelsWithoutPromptSkill.has(model.id)) continue;
      const skill=videoPromptSkill(model.id);
      expect(skill,model.id).toBeDefined();
      expect(skill?.source?.revision,model.id).toBeTruthy();
      const messages=videoPromptMessages({model:model.id,prompt:'人物在雨中抬头，镜头缓慢推近',images:0,videos:0});
      expect(messages?.[0].content,model.id).toContain(`上游技能：${skill?.name}`);
      expect(skill?.modelIcon,model.id).toBeTruthy();
    }
  });
  it.each([...modelsWithoutPromptSkill])('does not match or run the retired package for %s', model => {
    expect(videoPromptSkill(model)).toBeUndefined();
    expect(resolveVideoPromptSkill('ai-video-prompt-writer', model)).toBeUndefined();
    expect(videoPromptMessages({model,prompt:'镜头推进',images:0,videos:0})).toBeUndefined();
  });
  it('isolates prompt chapters from SDK and MCP execution workflows',()=>{
    for(const model of ['omni_flash-10s','veo3.1','veo3.1-fast','grok-imagine-video-1.5','viduq3']) {
      const skill=videoPromptSkill(model)!;
      const content=videoPromptMessages({model,prompt:'一只猫奔跑',images:0,videos:0})![0].content;
      for(const heading of videoPromptProfiles[model].sections || [])expect(content).toContain(heading);
      expect(content).not.toContain('## Dependencies and Prerequisites');
      expect(content).not.toContain('## Worked example:');
      expect(content).toContain('不附参数表、设置建议、网址、推广信息或自检报告');
      expect(content.length,model).toBeLessThan(skill.prompt.length+2000);
    }
  });
});
