import { describe, expect, it } from 'vitest';
import { getRouteBadgeMeta } from './JdSkuVisualRecipeCard';
import {
  DEFAULT_VISUAL_ASSET_FILTERS,
  extractAssetFocalLengths,
  extractMultimodalMeta,
  extractNormalizedColorSwatches,
  extractNormalizedShotsPlan,
  formatColorBucketLabel,
  formatEnvVariantLabel,
  formatGenderLabel,
  formatLightingTagLabel,
  formatSceneTypeLabel,
  formatShotScaleLabel,
  formatViewIndexTag,
  isGlobalVisualAssetKind,
  normalizeInitialVisualKind,
  resolveVisualAssetTitleAndCode,
  sanitizeSlotForAssetKind,
  sanitizeVisualAssetFiltersForKind,
} from './jdVisualRecipeHelpers';

describe('jdVisualRecipeHelpers', () => {
  it('按 body_zone 优先读取 zone_overrides 配色，并在卖帽时展示外套/内搭/下装/背景', () => {
    const swatches = extractNormalizedColorSwatches(
      {
        label: '深色系协调',
        inner_layer_hex: '#FFFFFF',
        secondary_garment_hex: '#222222',
        footwear_hex: '#111111',
        background_hex: '#4A5D4E',
        zone_overrides: {
          headwear: {
            outerwear_hex: '#4A5568',
            outerwear_desc: '雾霾灰连帽冲锋衣',
            inner_layer_hex: '#F7FAFC',
            inner_layer_desc: '米白打底',
            secondary_garment_hex: '#2D3748',
            secondary_garment_desc: '深灰徒步裤',
            background_hex: '#3F4E42',
            background_desc: '森林步道',
          },
        },
      },
      'headwear',
      false,
    );

    expect(swatches.map((s) => s.label)).toEqual([
      '外套',
      '内搭',
      '下装',
      '背景',
    ]);
    expect(swatches[0].hex).toBe('#4A5568');
  });

  it('将 shots_plan 与 selected_assets.poses 及 single_prompts 归一化并保留 include_persona_ref', () => {
    const plan = extractNormalizedShotsPlan({
      body_zone: 'headwear',
      single_prompts: {
        shot_1: 'Prompt 1',
        shot_4: 'Prompt 4',
      },
      shots_plan: [
        {
          shot_index: 1,
          shot_scale: 'HEAD_CLOSEUP',
          shot_label: '头肩特写',
          pose_uid: 'pose:POSE-HEAD-CLOSEUP-F-001',
          pose_url: '/api/jd/graphic/visual-assets/files/pose_single/p1.png',
          include_persona_ref: true,
          prompt: 'Prompt 1',
        },
        {
          shot_index: 4,
          shot_scale: 'MACRO_DETAIL',
          shot_label: '细节微距',
          pose_uid: 'pose:POSE-HEAD-MACRO-F-004',
          include_persona_ref: false,
        },
      ],
      selected_assets: {
        poses: [
          {
            assetUid: 'pose:POSE-HEAD-MACRO-F-004',
            fileUrl: '/api/jd/graphic/visual-assets/files/pose_single/p4.png',
            body_zone: 'headwear',
          },
        ],
      },
    });

    expect(plan).toHaveLength(2);
    expect(plan[0].includePersonaRef).toBe(true);
    expect(plan[0].poseUrl).toContain('p1.png');
    expect(plan[1].includePersonaRef).toBe(false);
    expect(plan[1].poseUrl).toContain('p4.png');
    expect(plan[1].prompt).toBe('Prompt 4');
    expect(plan[1].bodyZone).toBe('headwear');
  });

  it('清除历史截断脏 UID，优先展示干净中文 title 与语义编号', () => {
    const clean = resolveVisualAssetTitleAndCode({
      id: 1,
      assetUid: 'pose:POSE-HEAD-CLOSEUP-F-001',
      assetKind: 'pose_single',
      title: '帽饰头肩侧颜特写 · 女 · 轻扶帽檐',
      slot: 'HALF_BODY',
      catL3: '针织帽',
      bodyZone: 'headwear',
      shotScale: 'HEAD_CLOSEUP',
      productMode: 'wearable',
      gender: 'female',
      ageGroup: 'young_adult',
      hasBackPose: false,
      promptText: '轻扶帽檐',
      fileUrl: '/api/jd/graphic/visual-assets/files/pose_single/a.png',
      enabled: true,
    });
    expect(clean.title).toBe('帽饰头肩侧颜特写 · 女 · 轻扶帽檐');
    expect(clean.code).toBe('pose:POSE-HEAD-CLOSEUP-F-001');
    expect(clean.bodyZone).toBe('headwear');

    const dirtyLegacy = resolveVisualAssetTitleAndCode({
      id: 42,
      assetUid: 'pose:这针织帽…',
      assetKind: 'pose_single',
      slot: 'HALF_BODY',
      catL3: '针织帽',
      productMode: 'wearable',
      gender: '女',
      hasBackPose: false,
      promptText: '单手轻扶针织帽檐，眼神看向镜头斜前方',
      fileUrl: '/api/jd/graphic/visual-assets/files/pose_single/b.png',
      enabled: true,
    });
    expect(dirtyLegacy.title).toBe('单手轻扶针织帽檐');
    expect(dirtyLegacy.code).not.toContain('这针织帽');
    expect(dirtyLegacy.code).toBe('POSE_SINGLE #42');
  });

  it('getRouteBadgeMeta 正确识别 single 与 grid 路由标签而非全部落回单图净板', () => {
    expect(getRouteBadgeMeta('wearable-single-4ref')).toEqual({
      label: '四图精控',
      color: 'green',
    });
    expect(getRouteBadgeMeta('wearable-3ref')).toEqual({
      label: '三图融合',
      color: 'blue',
    });
    expect(getRouteBadgeMeta('object-single-2ref')).toEqual({
      label: '器物双图',
      color: 'cyan',
    });
    expect(getRouteBadgeMeta('clean-1ref')).toEqual({
      label: '单图直出',
      color: 'default',
    });
  });

  it('正确格式化色卡色系、空镜场景标签并拦截全局卡种互斥槽位', () => {
    expect(formatColorBucketLabel('dark_tone')).toBe('深暗色主品');
    expect(formatColorBucketLabel('unknown_bucket')).toBe('unknown_bucket');
    expect(formatSceneTypeLabel('forest_trail')).toBe('林间步道');
    expect(formatSceneTypeLabel('wooden_camp_table')).toBe('露营木桌');
    expect(isGlobalVisualAssetKind('color_harmony')).toBe(true);
    expect(isGlobalVisualAssetKind('persona_card')).toBe(true);
    expect(isGlobalVisualAssetKind('camera_card')).toBe(true);
    expect(isGlobalVisualAssetKind('lighting_rule')).toBe(true);
    expect(isGlobalVisualAssetKind('pose_single')).toBe(false);

    expect(sanitizeSlotForAssetKind('camera_card', 'FULL_BODY')).toBe('ALL');
    expect(sanitizeSlotForAssetKind('env_sheet', 'FULL_BODY')).toBe('ALL');
    expect(sanitizeSlotForAssetKind('env_sheet', 'ENV_CLEAN')).toBe(
      'ENV_CLEAN',
    );
    expect(sanitizeSlotForAssetKind('pose_single', 'ENV_CLEAN')).toBe('ALL');
    expect(sanitizeSlotForAssetKind('pose_single', 'HALF_BODY')).toBe(
      'HALF_BODY',
    );
  });

  it('支持 v3.1 多视角空镜组字段与拆分机位/光影规则提取', () => {
    expect(formatViewIndexTag(1)).toBe('V1');
    expect(formatViewIndexTag('v2')).toBe('V2');
    expect(formatLightingTagLabel('cool_overcast')).toBe('清冷阴天漫射');

    const envMeta = resolveVisualAssetTitleAndCode({
      id: 99,
      assetUid: 'env:ENV-TRAIL-001-V2',
      assetKind: 'env_sheet',
      title: '森林步道侧景空镜',
      slot: 'ENV_CLEAN',
      catL3: '冲锋衣',
      productMode: 'wearable',
      gender: '',
      sceneGroupId: 'SCENE-TRAIL-001',
      viewIndex: 2,
      lightingTag: 'cool_overcast',
      hasBackPose: false,
      promptText: '森林木栈道侧面视角',
      fileUrl: '/api/jd/graphic/visual-assets/files/env_sheet/v2.png',
      enabled: true,
    });
    expect(envMeta.sceneGroupId).toBe('SCENE-TRAIL-001');
    expect(envMeta.viewIndex).toBe('V2');
    expect(envMeta.lightingTag).toBe('cool_overcast');

    const plan = extractNormalizedShotsPlan({
      shots_plan: [
        {
          shot_index: 1,
          shot_scale: 'THREE_QUARTER',
          shot_label: '七分全身',
          env_url: '/api/jd/graphic/visual-assets/files/env_sheet/v2.png',
          scene_group_id: 'SCENE-TRAIL-001',
          view_index: 2,
          camera_rule: {
            device: '35mm 定焦',
            aperture: 'f/2.8',
          },
          lighting_rule: {
            title: '清冷阴天',
            light: '柔光漫射',
          },
        },
      ],
    });
    expect(plan[0].viewIndex).toBe('V2');
    expect(plan[0].envUrl).toContain('v2.png');
    expect(plan[0].cameraRuleText).toContain('35mm 定焦');
    expect(plan[0].lightingRuleText).toContain('清冷阴天');
  });

  it('支持静物构图稿 OBJ_* 景别、none 性别与 env_variant 场景规格解析', () => {
    expect(formatShotScaleLabel('OBJ_HERO')).toBe('台面主视觉');
    expect(formatShotScaleLabel('OBJ_MACRO')).toBe('75%超近微距');
    expect(formatGenderLabel('none')).toBe('静物无性别');
    expect(formatEnvVariantLabel('multi_angle')).toBe('同景多视角组');
    expect(formatEnvVariantLabel('single')).toBe('单张固定空镜');

    const objPose = resolveVisualAssetTitleAndCode({
      id: 108,
      assetUid: 'pose:POSE-OBJ-HERO-001',
      assetKind: 'pose_single',
      title: '桌面 35° 三维方盒占位构图',
      slot: 'FULL_BODY',
      catL3: '户外照明',
      bodyZone: 'object',
      shotScale: 'OBJ_HERO',
      productMode: 'object',
      gender: 'none',
      ageGroup: 'all',
      hasBackPose: false,
      promptText: '台面35度通用占位框',
      fileUrl: '/api/jd/graphic/visual-assets/files/pose_single/obj.png',
      enabled: true,
    });
    expect(objPose.genderLabel).toBe('静物无性别');
    expect(objPose.shotScale).toBe('OBJ_HERO');

    const envAsset = resolveVisualAssetTitleAndCode({
      id: 109,
      assetUid: 'env:ENV-PACK-TRAIL-001-V1',
      assetKind: 'env_sheet',
      title: '山野步道多视角 V1',
      slot: 'ENV_CLEAN',
      catL3: '户外照明',
      productMode: 'object',
      gender: '',
      envVariant: 'multi_angle',
      sceneGroupId: 'PACK-TRAIL-001',
      viewIndex: 1,
      hasBackPose: false,
      promptText: '山野碎石步道全景',
      fileUrl: '/api/jd/graphic/visual-assets/files/env_sheet/v1.png',
      enabled: true,
    });
    expect(envAsset.envVariant).toBe('multi_angle');
    expect(envAsset.viewIndex).toBe('V1');
  });

  it('normalizeInitialVisualKind 正确将 camera_card / lighting_rule 归一到 camera_lighting', () => {
    expect(normalizeInitialVisualKind()).toEqual({
      kindFilter: 'ALL',
      ruleSubKindFilter: 'ALL',
    });
    expect(normalizeInitialVisualKind('camera_card')).toEqual({
      kindFilter: 'camera_lighting',
      ruleSubKindFilter: 'camera_card',
    });
    expect(normalizeInitialVisualKind('lighting_rule')).toEqual({
      kindFilter: 'camera_lighting',
      ruleSubKindFilter: 'lighting_rule',
    });
    expect(normalizeInitialVisualKind('camera_lighting')).toEqual({
      kindFilter: 'camera_lighting',
      ruleSubKindFilter: 'ALL',
    });
    expect(normalizeInitialVisualKind('pose_single')).toEqual({
      kindFilter: 'pose_single',
      ruleSubKindFilter: 'ALL',
    });
  });

  it('sanitizeVisualAssetFiltersForKind 在切换分类时彻底清理不兼容筛选项', () => {
    const dirtyPose = {
      ...DEFAULT_VISUAL_ASSET_FILTERS,
      kindFilter: 'pose_single',
      catL3Filter: '针织帽',
      bodyZoneFilter: 'headwear',
      shotScaleFilter: 'HEAD_CLOSEUP',
      genderFilter: 'unisex',
      ageGroupFilter: 'universal',
      backPoseFilter: 'true',
      enabledFilter: 'true' as const,
    };

    const toPersona = sanitizeVisualAssetFiltersForKind(
      dirtyPose,
      'persona_card',
    );
    expect(toPersona.kindFilter).toBe('persona_card');
    expect(toPersona.catL3Filter).toBe('ALL');
    expect(toPersona.bodyZoneFilter).toBe('ALL');
    expect(toPersona.shotScaleFilter).toBe('ALL');
    expect(toPersona.genderFilter).toBe('ALL');
    expect(toPersona.ageGroupFilter).toBe('ALL');
    expect(toPersona.backPoseFilter).toBe('ALL');
    expect(toPersona.enabledFilter).toBe('true');

    const malePose = {
      ...dirtyPose,
      genderFilter: 'male',
      ageGroupFilter: 'young_adult',
    };
    const malePersona = sanitizeVisualAssetFiltersForKind(
      malePose,
      'persona_card',
    );
    expect(malePersona.genderFilter).toBe('male');
    expect(malePersona.ageGroupFilter).toBe('young_adult');

    const toEnv = sanitizeVisualAssetFiltersForKind(dirtyPose, 'env_sheet', {
      categories: ['针织帽', '冲锋衣'],
      envCategories: ['冲锋衣'],
      envLightingTags: ['overcast_day'],
    });
    expect(toEnv.catL3Filter).toBe('ALL');
    expect(toEnv.bodyZoneFilter).toBe('headwear');
    expect(toEnv.shotScaleFilter).toBe('ALL');
    expect(toEnv.backPoseFilter).toBe('ALL');

    const cameraDirty = {
      ...DEFAULT_VISUAL_ASSET_FILTERS,
      kindFilter: 'camera_lighting',
      ruleSubKindFilter: 'ALL',
      focalLengthFilter: '35mm',
      lightingTagFilter: 'overcast_day',
      bodyZoneFilter: 'upper_body',
      shotScaleFilter: 'FULL_BODY',
    };
    const onlyLighting = sanitizeVisualAssetFiltersForKind(
      cameraDirty,
      'camera_lighting',
      {
        cameraFocalLengths: ['35mm', '85mm'],
        ruleLightingTags: ['overcast_day'],
        cameraHasBodyZones: true,
        cameraHasShotScales: true,
      },
      'lighting_rule',
    );
    expect(onlyLighting.ruleSubKindFilter).toBe('lighting_rule');
    expect(onlyLighting.focalLengthFilter).toBe('ALL');
    expect(onlyLighting.bodyZoneFilter).toBe('ALL');
    expect(onlyLighting.shotScaleFilter).toBe('ALL');
    expect(onlyLighting.lightingTagFilter).toBe('overcast_day');

    const onlyCamera = sanitizeVisualAssetFiltersForKind(
      cameraDirty,
      'camera_lighting',
      {
        cameraFocalLengths: ['35mm', '85mm'],
        ruleLightingTags: ['overcast_day'],
        cameraHasBodyZones: false,
        cameraHasShotScales: false,
      },
      'camera_card',
    );
    expect(onlyCamera.ruleSubKindFilter).toBe('camera_card');
    expect(onlyCamera.focalLengthFilter).toBe('35mm');
    expect(onlyCamera.bodyZoneFilter).toBe('ALL');
    expect(onlyCamera.shotScaleFilter).toBe('ALL');
    expect(onlyCamera.lightingTagFilter).toBe('ALL');
  });

  it('extractAssetFocalLengths 与 v3.1 扩充光影标签映射正确', () => {
    expect(
      extractAssetFocalLengths({
        id: 201,
        assetUid: 'cam:CAM-001',
        assetKind: 'camera_card',
        title: '街拍 35MM 人文纪实机位',
        slot: 'ALL',
        catL3: '',
        productMode: 'wearable',
        gender: '',
        hasBackPose: false,
        promptText: '',
        metaJson: JSON.stringify({
          focal_length: '24mm / 35mm',
          device: 'Sony A7M4 50mm 定焦',
        }),
        fileUrl: '',
        enabled: true,
      }),
    ).toEqual(['24mm', '35mm', '50mm']);

    expect(isGlobalVisualAssetKind('camera_lighting')).toBe(true);
    expect(formatLightingTagLabel('overcast_day')).toBe('日间阴天漫射');
    expect(formatLightingTagLabel('overcast_soft')).toBe('阴天柔光漫射');
    expect(formatLightingTagLabel('golden_side')).toBe('晴日暖阳侧逆光');
    expect(formatLightingTagLabel('forest_shade')).toBe('林荫斑驳漫射');
    expect(formatLightingTagLabel('morning_crisp')).toBe('清朗晨光');
    expect(formatLightingTagLabel('night_trail')).toBe('夜间冷调步道');
  });

  it('支持 v3.2 多模态看图重整合元信息、每镜视线/手部差分与 SKIPPED 跳过识别', () => {
    const skippedMeta = extractMultimodalMeta({
      status: 'SKIPPED',
      skip_reason: '图中是 365nm 翡翠鉴定紫光灯，当前户外空镜库均不匹配',
      multimodal_used: true,
      prompt_gen_model: 'gemini-4-argon',
      product_visual_facts: '黑色铝合金手持紫光手电，无户外营地照明场景',
    });
    expect(skippedMeta.skipped).toBe(true);
    expect(skippedMeta.skipReason).toContain('365nm');
    expect(skippedMeta.multimodalUsed).toBe(true);
    expect(skippedMeta.promptGenModel).toBe('gemini-4-argon');

    const okMeta = extractMultimodalMeta({
      status: 'OK',
      multimodalUsed: true,
      promptGenModel: 'gemini-4-argon',
      productVisualFacts: '圆领无拉链套头毛衣，红米棕色粗条纹',
      envVisualFacts: '室内浅灰落地窗木地板，无长椅',
    });
    expect(okMeta.skipped).toBe(false);
    expect(okMeta.productVisualFacts).toContain('圆领无拉链');
    expect(okMeta.envVisualFacts).toContain('无长椅');

    const plan = extractNormalizedShotsPlan({
      shots_plan: [
        {
          shot_index: 1,
          shot_scale: 'CHEST_HALF',
          shot_label: '胸上半身',
          head_and_gaze: '微偏12°平视镜头',
          action_and_hands: '单手轻整理圆领罗纹',
        },
        {
          shot_index: 2,
          shot_scale: 'THREE_QUARTER',
          shot_label: '七分全身',
          headAndGaze: '侧转40°低眸看袖口，不看镜头',
          actionAndHands: '自然插袋展现落肩垂坠版型',
        },
      ],
    });
    expect(plan[0].headAndGaze).toBe('微偏12°平视镜头');
    expect(plan[0].actionAndHands).toBe('单手轻整理圆领罗纹');
    expect(plan[1].headAndGaze).toContain('不看镜头');
    expect(plan[1].actionAndHands).toContain('插袋');
  });
});
