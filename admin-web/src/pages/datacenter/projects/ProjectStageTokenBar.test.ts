import { describe, expect, it } from 'vitest';
import type {
  AiModelCatalogItem,
  AiProviderSite,
} from '@/services/manage/types';
import {
  getRecommendedGroupPreset,
  inferModelGroupFamily,
  previewProjectModelRoute,
} from './ProjectStageTokenBar';

const makeSite = (partial: Partial<AiProviderSite>): AiProviderSite => ({
  id: 1,
  name: 'Comfly',
  baseUrl: 'https://ai.comfly.org',
  apiKeyMasked: 'sk-g••••0000',
  hasApiKey: true,
  protocolMode: 'openai_relay',
  region: 'relay',
  supportedModels: [],
  modelMapping: {},
  allowAnyModel: false,
  priority: 100,
  enabled: true,
  source: 'manual',
  lastCheckStatus: 'ok',
  lastCheckMsg: '',
  lastCheckAt: 0,
  remark: '',
  updatedAt: 0,
  ...partial,
});

const makeModel = (modelId: string): AiModelCatalogItem => ({
  id: 1,
  modelId,
  displayName: modelId,
  modality: 'image',
  vendor: 'openai',
  scopeType: 'global',
  projectKeys: [],
  fixedResolution: '',
  fixedQuality: '',
  regionNote: '',
  peEnabled: true,
  aliases: [],
  spec: {},
  enabled: true,
  sortOrder: 1,
  updatedAt: 0,
  routeReady: true,
});

describe('ProjectStageTokenBar helpers', () => {
  it('infers model group family and recommended presets accurately', () => {
    expect(inferModelGroupFamily('gpt-image-2')).toBe('gpt');
    expect(inferModelGroupFamily('gemini-nano-banana-2.1-4k')).toBe('gemini');
    expect(inferModelGroupFamily('glm-5.3-flash')).toBe('glm');

    const gptPreset = getRecommendedGroupPreset('gpt-image-2');
    expect(gptPreset.groupName).toBe('GPT多视图组');
    expect(gptPreset.models).toContain('gpt-image-2');

    const customPreset = getRecommendedGroupPreset('custom-model-v1');
    expect(customPreset.models).toContain('custom-model-v1');
  });

  it('respects project isolation and explicit preferredSiteId', () => {
    const sites: AiProviderSite[] = [
      makeSite({
        id: 10,
        name: 'Comfly',
        scopeType: 'global',
        allowAnyModel: true,
        priority: 100,
      }),
      makeSite({
        id: 20,
        name: 'Comfly · 京东GPT组',
        scopeType: 'project',
        projectKeys: ['jd_graphic'],
        groupName: 'GPT多视图组',
        lockModels: true,
        supportedModels: ['gpt-image-2'],
        priority: 120,
      }),
      makeSite({
        id: 21,
        name: 'Comfly · 京东备用GPT组',
        scopeType: 'project',
        projectKeys: ['jd_graphic'],
        groupName: 'GPT备用组',
        lockModels: true,
        supportedModels: ['gpt-image-2'],
        priority: 110,
      }),
    ];
    const models = [
      makeModel('gpt-image-2'),
      makeModel('gemini-nano-banana-2.1-4k'),
    ];

    // 显式指定 21 优先于高优先级 20
    const explicitHit = previewProjectModelRoute(
      sites,
      models,
      'gpt-image-2',
      'jd_graphic',
      'strict',
      21,
    );
    expect(explicitHit?.site?.id).toBe(21);
    expect(explicitHit?.isDedicated).toBe(true);

    // 严格隔离下未配置专享令牌的模型应返回空站点，不回退全局站 10
    const strictMiss = previewProjectModelRoute(
      sites,
      models,
      'gemini-nano-banana-2.1-4k',
      'jd_graphic',
      'strict',
    );
    expect(strictMiss?.site).toBeUndefined();

    // 非授权项目不得命中京东专享站 20/21
    const otherProjectHit = previewProjectModelRoute(
      sites,
      models,
      'gpt-image-2',
      'meituan_novel',
      '',
    );
    expect(otherProjectHit?.site?.id).toBe(10);
    expect(otherProjectHit?.isDedicated).toBe(false);
  });
});
