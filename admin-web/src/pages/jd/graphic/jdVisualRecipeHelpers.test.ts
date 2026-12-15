import { describe, expect, it } from 'vitest';
import {
  getNoPosePlaceholderMeta,
  getRouteBadgeMeta,
} from './JdSkuVisualRecipeCard';
import {
  resolvePoseCategory,
  resolveSceneCarrierType,
} from './jdVisualAssetLibraryMeta';
import {
  BODY_ZONE_OPTIONS,
  cleanSceneDisplayTitle,
  DEFAULT_VISUAL_ASSET_FILTERS,
  ENV_VARIANT_FILTER_OPTIONS,
  extractAssetFocalLengths,
  extractMultimodalMeta,
  extractNormalizedColorSwatches,
  extractNormalizedShotsPlan,
  extractSceneGroupQuad,
  formatColorBucketLabel,
  formatEnvVariantLabel,
  formatExpressionVibeLabel,
  formatGazeModeLabel,
  formatGenderLabel,
  formatGreenFoliageRatioLabel,
  formatLightingTagLabel,
  formatPoseFamilyLabel,
  formatPropTagLabel,
  formatSceneGroupShortLabel,
  formatSceneTypeLabel,
  formatShotScaleLabel,
  formatVibeKeywordsText,
  formatViewIndexTag,
  isGlobalVisualAssetKind,
  normalizeInitialVisualKind,
  PERSONA_AGE_GROUP_FILTER_OPTIONS,
  PERSONA_GENDER_FILTER_OPTIONS,
  POSE_AGE_GROUP_FILTER_OPTIONS,
  POSE_GENDER_FILTER_OPTIONS,
  resolveVisualAssetTitleAndCode,
  SHOT_SCALE_FILTER_OPTIONS,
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
    expect(getRouteBadgeMeta('wearable-9ref')).toEqual({
      label: '九图精控',
      color: 'blue',
    });
    expect(getRouteBadgeMeta('wearable-elastic-6ref')).toEqual({
      label: '6图弹性',
      color: 'cyan',
    });
    expect(getRouteBadgeMeta('wearable-elastic-7ref')).toEqual({
      label: '7图弹性（2线稿+1自由+1微距）',
      color: 'cyan',
    });
    expect(getRouteBadgeMeta('wearable-elastic-8ref')).toEqual({
      label: '8图弹性（3线稿+1微距）',
      color: 'cyan',
    });
    expect(getRouteBadgeMeta('wearable-plan_a')).toEqual({
      label: '8图弹性（3线稿+1微距）',
      color: 'cyan',
    });
    expect(getRouteBadgeMeta('wearable-plan_b')).toEqual({
      label: '7图弹性（2线稿+1自由+1微距）',
      color: 'cyan',
    });
    expect(getRouteBadgeMeta('wearable-5ref')).toEqual({
      label: '五图精控',
      color: 'geekblue',
    });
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
    expect(formatColorBucketLabel('dyn_hue_06_muted_upper_body_005')).toBe(
      '冷调户外色',
    );
    expect(formatColorBucketLabel('unknown_bucket')).toBe('unknown_bucket');
    expect(formatSceneTypeLabel('forest_trail')).toBe('林间步道');
    expect(formatSceneTypeLabel('wooden_camp_table')).toBe('露营木桌');
    expect(isGlobalVisualAssetKind('color_harmony')).toBe(false);
    expect(isGlobalVisualAssetKind('persona_card')).toBe(true);
    expect(isGlobalVisualAssetKind('camera_card')).toBe(true);
    expect(isGlobalVisualAssetKind('lighting_rule')).toBe(true);
    expect(isGlobalVisualAssetKind('pose_single')).toBe(false);

    expect(sanitizeSlotForAssetKind('color_harmony', 'FULL_BODY')).toBe('ALL');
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

    const toColor = sanitizeVisualAssetFiltersForKind(
      {
        ...dirtyPose,
        catL3Filter: '冲锋衣裤',
        bodyZoneFilter: 'upper_body',
        colorBucketFilter: 'cool_outdoor',
      },
      'color_harmony',
      {
        categories: ['针织帽'],
        colorCategories: ['冲锋衣裤', '通用基础'],
        colorBuckets: ['cool_outdoor', 'dark_tone'],
      },
    );
    expect(toColor.catL3Filter).toBe('冲锋衣裤');
    expect(toColor.bodyZoneFilter).toBe('upper_body');
    expect(toColor.colorBucketFilter).toBe('cool_outdoor');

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

  it('cleanSceneDisplayTitle 剥离视角与工程编码后缀，仅保留纯净中文场景名', () => {
    expect(cleanSceneDisplayTitle('户外日间柔光空镜 · 视角 01/10')).toBe(
      '户外日间柔光空镜',
    );
    expect(cleanSceneDisplayTitle('户外日间柔光空镜 · 视角V1')).toBe(
      '户外日间柔光空镜',
    );
    expect(
      cleanSceneDisplayTitle('env:山野碎石步道 · ENV-DYN-GRP-0003_V2'),
    ).toBe('山野碎石步道');
    expect(cleanSceneDisplayTitle('env:ENV-DYN-GRP-0003_V1')).toBe('');
    expect(cleanSceneDisplayTitle('pose:POSE-HEAD-001')).toBe('');
    expect(cleanSceneDisplayTitle('')).toBe('');
  });

  it('extractNormalizedShotsPlan 补齐清洗后的 envTitle，且 extractSceneGroupQuad 准确输出 4 张或空数组', () => {
    const plan = extractNormalizedShotsPlan({
      shots_plan: [
        {
          shot_index: 1,
          shot_scale: 'THREE_QUARTER',
          shot_label: '七分全身',
          env_uid: 'env:ENV-001-V1',
          env_url: '/api/jd/graphic/visual-assets/files/env_sheet/v1.png',
          env_title: '户外日间柔光空镜 · 视角 01/10',
        } as never,
        {
          shot_index: 2,
          shot_scale: 'FULL_BODY',
          shot_label: '全身穿搭',
          env_uid: 'env:ENV-001-V2',
          env_url: '/api/jd/graphic/visual-assets/files/env_sheet/v2.png',
          env_title: '户外日间柔光空镜 · 视角 02/10',
        } as never,
      ],
    });
    expect(plan[0].envTitle).toBe('户外日间柔光空镜');
    expect(plan[1].envTitle).toBe('户外日间柔光空镜');

    // 不足 4 张时按序轮换补齐 4 项
    const rotatedQuad = extractSceneGroupQuad({}, plan);
    expect(rotatedQuad).toHaveLength(4);
    expect(rotatedQuad.map((q) => q.label)).toEqual([
      '1. 视角 1',
      '2. 视角 2',
      '3. 视角 3',
      '4. 视角 4',
    ]);
    expect(rotatedQuad.map((q) => q.envUrl)).toEqual([
      '/api/jd/graphic/visual-assets/files/env_sheet/v1.png',
      '/api/jd/graphic/visual-assets/files/env_sheet/v2.png',
      '/api/jd/graphic/visual-assets/files/env_sheet/v1.png',
      '/api/jd/graphic/visual-assets/files/env_sheet/v2.png',
    ]);

    // 优先读取 selected_assets.env_group_views 当 shots_plan 仅含通用兜底 URL 时
    const fromGroupViews = extractSceneGroupQuad({
      selected_assets: {
        env_sheet: {
          title: '城市街头柔光 · 视角 01/04',
          fileUrl: '/api/jd/graphic/visual-assets/files/env_sheet/g1.png',
        },
        env_group_views: [
          {
            title: '城市街头柔光 · 视角 01/04',
            fileUrl: '/api/jd/graphic/visual-assets/files/env_sheet/g1.png',
          },
          {
            title: '城市街头柔光 · 视角 02/04',
            fileUrl: '/api/jd/graphic/visual-assets/files/env_sheet/g2.png',
          },
          {
            title: '城市街头柔光 · 视角 03/04',
            fileUrl: '/api/jd/graphic/visual-assets/files/env_sheet/g3.png',
          },
          {
            title: '城市街头柔光 · 视角 04/04',
            fileUrl: '/api/jd/graphic/visual-assets/files/env_sheet/g4.png',
          },
        ],
      } as never,
    });
    expect(fromGroupViews).toHaveLength(4);
    expect(fromGroupViews[3].envUrl).toContain('g4.png');
    expect(fromGroupViews[0].envTitle).toBe('城市街头柔光');

    // 无场景时返回空数组
    expect(extractSceneGroupQuad({ selected_assets: {} }, [])).toEqual([]);
  });

  it('所有下拉筛选项均为纯中文不含英文，且场景组编号可格式化为纯中文', () => {
    const optionGroups = [
      BODY_ZONE_OPTIONS,
      POSE_GENDER_FILTER_OPTIONS,
      PERSONA_GENDER_FILTER_OPTIONS,
      POSE_AGE_GROUP_FILTER_OPTIONS,
      PERSONA_AGE_GROUP_FILTER_OPTIONS,
      SHOT_SCALE_FILTER_OPTIONS,
      ENV_VARIANT_FILTER_OPTIONS,
    ];
    for (const group of optionGroups) {
      for (const opt of group) {
        expect(opt.label).not.toMatch(/[A-Za-z]/);
      }
    }
    expect(formatSceneGroupShortLabel('ENV-DYN-GRP-0001', 2)).toBe(
      '场景组 01 · 视角 02',
    );
    expect(formatSceneGroupShortLabel('ENV-DYN-GRP-0012')).toBe('场景组 12');
    expect(formatLightingTagLabel('morning_clear')).toBe('清朗晨光');
    expect(formatSceneTypeLabel('outdoor')).toBe('户外实景');
  });

  it('extractNormalizedShotsPlan 保留摄影师焦段倍数与构图预览地址，并在旧数据缺省时按景别推导', () => {
    const plan = extractNormalizedShotsPlan({
      shots_plan: [
        {
          shot_index: 1,
          shot_scale: 'FULL_BODY',
          shot_label: '林荫全身',
          zoom_factor: '1x',
          focal_equiv: '26mm f/2.8',
          composition_rule: '左三分坐姿 + 右侧弯道留白',
          anti_defect_guards: ['剥离几何方盒底座'],
          recomposed_pose_url:
            '/api/jd/graphic/visual-assets/files/composed_preview/sku_1_slot_1/shot_01_pose.png',
          zoomed_env_url:
            '/api/jd/graphic/visual-assets/files/composed_preview/sku_1_slot_1/shot_01_scene.png',
          viewfinder_url:
            '/api/jd/graphic/visual-assets/files/composed_preview/sku_1_slot_1/shot_01_viewfinder.png',
          env_url: '/api/jd/graphic/visual-assets/files/env_sheet/v1.png',
        } as never,
        {
          shot_index: 2,
          shot_scale: 'CHEST_HALF',
          shot_label: '半身近景',
          env_url: '/api/jd/graphic/visual-assets/files/env_sheet/v2.png',
        } as never,
      ],
    });
    expect(plan[0].zoomFactor).toBe('1x');
    expect(plan[0].focalEquiv).toBe('26mm f/2.8');
    expect(plan[0].compositionRule).toBe('左三分坐姿 + 右侧弯道留白');
    expect(plan[0].antiDefectGuards).toEqual(['剥离几何方盒底座']);
    expect(plan[0].viewfinderUrl).toContain('shot_01_viewfinder.png');
    expect(plan[1].zoomFactor).toBe('2x');
    expect(plan[1].focalEquiv).toBe('50mm f/2.2');

    const quad = extractSceneGroupQuad({}, plan);
    expect(quad[0].envUrl).toContain('shot_01_scene.png');
    expect(quad[0].zoomFactor).toBe('1x');
  });

  it('支持动作 4 维种草语义、空间类型、绿植占比与素人气质关键词格式化与提取', () => {
    expect(formatPoseFamilyLabel('step_climb')).toBe('攀登迈阶');
    expect(formatGazeModeLabel('candid_away')).toBe('不看镜头抓拍');
    expect(formatExpressionVibeLabel('gentle_smile')).toBe('松弛浅笑');
    expect(formatPropTagLabel('coffee_cup')).toBe('手持咖啡杯');
    expect(formatPropTagLabel('none')).toBe('');
    expect(formatGreenFoliageRatioLabel(0.42, true)).toBe('绿植 42%');
    expect(formatGreenFoliageRatioLabel(0, false)).toBe('');
    expect(formatVibeKeywordsText(['松弛户外', '清爽自然'])).toBe(
      '松弛户外 · 清爽自然',
    );
    expect(formatSceneTypeLabel('indoor_home')).toBe('居家室内');
    expect(formatSceneTypeLabel('outdoor_waterfront')).toBe('水岸步道');

    const plan = extractNormalizedShotsPlan({
      selected_assets: {
        env_sheet: {
          space_type: 'outdoor_nature',
        } as never,
      },
      shots_plan: [
        {
          shot_index: 1,
          shot_scale: 'FULL_BODY',
          shot_label: '林荫迈步',
          pose_family: 'walk_stride',
          gaze_mode: 'candid_away',
          expression_vibe: 'breezy_calm',
          prop_tag: 'backpack_strap',
        } as never,
      ],
    });
    expect(plan[0].poseFamily).toBe('walk_stride');
    expect(plan[0].gazeMode).toBe('candid_away');
    expect(plan[0].expressionVibe).toBe('breezy_calm');
    expect(plan[0].propTag).toBe('backpack_strap');
    expect(plan[0].spaceType).toBe('outdoor_nature');
  });

  it('sanitizeVisualAssetFiltersForKind 正确保留/清理 7 分类动作、4 载体 3 维空镜与健康状态筛选项', () => {
    const withNewFilters = {
      ...DEFAULT_VISUAL_ASSET_FILTERS,
      kindFilter: 'pose_single',
      posePoolFilter: 'WEAR_FULL',
      poseCategoryFilter: 'human_seated',
      sceneUsageFilter: 'human',
      carrierTypeFilter: 'tabletop',
      spaceEnvFilter: 'outdoor',
      seasonTagFilter: 'all_season',
      assetStatusFilter: 'needs_adjust' as const,
      usageFilter: 'unused' as const,
    };

    const keepPose = sanitizeVisualAssetFiltersForKind(
      withNewFilters,
      'pose_single',
    );
    expect(keepPose.posePoolFilter).toBe('WEAR_FULL');
    expect(keepPose.poseCategoryFilter).toBe('human_seated');
    expect(keepPose.sceneUsageFilter).toBe('ALL');
    expect(keepPose.carrierTypeFilter).toBe('ALL');
    expect(keepPose.spaceEnvFilter).toBe('ALL');
    expect(keepPose.seasonTagFilter).toBe('ALL');
    expect(keepPose.assetStatusFilter).toBe('needs_adjust');
    expect(keepPose.usageFilter).toBe('unused');

    const toEnv = sanitizeVisualAssetFiltersForKind(
      withNewFilters,
      'env_sheet',
    );
    expect(toEnv.posePoolFilter).toBe('ALL');
    expect(toEnv.poseCategoryFilter).toBe('ALL');
    expect(toEnv.sceneUsageFilter).toBe('human');
    expect(toEnv.carrierTypeFilter).toBe('tabletop');
    expect(toEnv.spaceEnvFilter).toBe('outdoor');
    expect(toEnv.seasonTagFilter).toBe('all_season');
    expect(toEnv.assetStatusFilter).toBe('needs_adjust');
    expect(toEnv.usageFilter).toBe('unused');

    const toColor = sanitizeVisualAssetFiltersForKind(
      withNewFilters,
      'color_harmony',
    );
    expect(toColor.poseCategoryFilter).toBe('ALL');
    expect(toColor.carrierTypeFilter).toBe('ALL');
    expect(toColor.usageFilter).toBe('ALL');
    expect(toColor.sortBy).toBe('default');

    const rejectedSorted = sanitizeVisualAssetFiltersForKind(
      {
        ...DEFAULT_VISUAL_ASSET_FILTERS,
        usageFilter: 'rejected',
        sortBy: 'reject_desc',
      },
      'env_sheet',
    );
    expect(rejectedSorted.usageFilter).toBe('rejected');
    expect(rejectedSorted.sortBy).toBe('reject_desc');

    const clearedForPersona = sanitizeVisualAssetFiltersForKind(
      rejectedSorted,
      'persona_card',
    );
    expect(clearedForPersona.usageFilter).toBe('ALL');
    expect(clearedForPersona.sortBy).toBe('default');
  });

  it('resolvePoseCategory 与 resolveSceneCarrierType 兼容直传字段、metaJson 与旧字段回退', () => {
    expect(
      resolvePoseCategory({
        poseCategory: 'human_seated',
        posePool: 'WEAR_FULL',
      }),
    ).toBe('human_seated');
    expect(
      resolvePoseCategory({
        posePool: 'WEAR_FULL',
        shotScale: 'SEATED_FULL',
        metaJson: JSON.stringify({ requires_seating: true }),
      }),
    ).toBe('human_seated');
    expect(
      resolvePoseCategory({
        posePool: 'WEAR_FOOT',
        bodyZone: 'footwear',
      }),
    ).toBe('footwear_legs');
    expect(
      resolvePoseCategory({
        posePool: 'WEAR_UPPER',
        shotScale: 'MACRO_DETAIL',
        productMode: 'wearable',
      }),
    ).toBe('detail_closeup');
    expect(
      resolvePoseCategory({
        posePool: 'STILL_ITEM',
        productMode: 'object',
      }),
    ).toBe('still_layout');

    expect(
      resolveSceneCarrierType({
        carrierType: 'floor_surface',
        sceneUsage: 'still',
      }),
    ).toBe('floor_surface');
    expect(
      resolveSceneCarrierType({
        sceneUsage: 'still',
        productMode: 'object',
        metaJson: JSON.stringify({ placement: 'floor_stand' }),
      }),
    ).toBe('floor_surface');
    expect(
      resolveSceneCarrierType({
        sceneUsage: 'still',
        productMode: 'object',
      }),
    ).toBe('tabletop');
    expect(
      resolveSceneCarrierType({
        sceneUsage: 'human',
        productMode: 'wearable',
      }),
    ).toBe('human_space');
  });

  it('弹性 1/2/3 线稿（use_pose_ref=false 在第 1 格且 selected.pose_urls 为紧凑数组）绝不错位复制第 2/3 格线稿', () => {
    // 场景 1：7图弹性（2线稿+1自由+1微距），第 1 格自由抓拍 use_pose_ref=false，第 4 格微距 use_pose_ref=false
    const plan7ref = extractNormalizedShotsPlan({
      shots_plan: [
        {
          shot_index: 1,
          shot_scale: 'FULL_BODY',
          shot_label: '全身穿搭',
          use_pose_ref: false,
          pose_uid: 'stale-uid-should-clear',
          pose_url: '/api/jd/graphic/visual-assets/files/pose_single/stale.png',
          recomposed_pose_url:
            '/api/jd/graphic/visual-assets/files/composed/stale_recomposed.png',
        },
        {
          shot_index: 2,
          shot_scale: 'THREE_QUARTER',
          shot_label: '七分全身',
          use_pose_ref: true,
          pose_uid: 'pose:P2',
          pose_url: '/api/jd/graphic/visual-assets/files/pose_single/p2.png',
          recomposed_pose_url:
            '/api/jd/graphic/visual-assets/files/composed/p2_recomposed.png',
        },
        {
          shot_index: 3,
          shot_scale: 'LOW_ANGLE_SHOE',
          shot_label: '低机位拍鞋',
          use_pose_ref: true,
          pose_uid: 'pose:P3',
          pose_url: '/api/jd/graphic/visual-assets/files/pose_single/p3.png',
        },
        {
          shot_index: 4,
          shot_scale: 'MACRO_DETAIL',
          shot_label: '细节微距',
          use_pose_ref: false,
        },
      ],
      selected_assets: {
        pose_urls: [
          '/api/jd/graphic/visual-assets/files/pose_single/p2.png',
          '/api/jd/graphic/visual-assets/files/pose_single/p3.png',
        ],
        poses: [
          {
            assetUid: 'pose:P2',
            fileUrl: '/api/jd/graphic/visual-assets/files/pose_single/p2.png',
          },
          {
            assetUid: 'pose:P3',
            fileUrl: '/api/jd/graphic/visual-assets/files/pose_single/p3.png',
          },
        ],
      },
    });

    expect(plan7ref).toHaveLength(4);
    expect(plan7ref[0].usePoseRef).toBe(false);
    expect(plan7ref[0].poseUrl).toBe('');
    expect(plan7ref[0].recomposedPoseUrl).toBe('');
    expect(plan7ref[0].poseUid).toBe('');
    expect(plan7ref[1].usePoseRef).toBe(true);
    expect(plan7ref[1].poseUrl).toContain('p2.png');
    expect(plan7ref[1].recomposedPoseUrl).toContain('p2_recomposed.png');
    expect(plan7ref[2].usePoseRef).toBe(true);
    expect(plan7ref[2].poseUrl).toContain('p3.png');
    expect(plan7ref[3].usePoseRef).toBe(false);
    expect(plan7ref[3].poseUrl).toBe('');
    expect(plan7ref[3].recomposedPoseUrl).toBe('');
    expect(plan7ref[3].poseUid).toBe('');

    // 场景 2：6图弹性（仅 1 线稿），第 1 格无线稿且未传 use_pose_ref（兼容旧数据），compact pose_urls (<4) 绝不按 idx 兜底
    const plan6refLegacy = extractNormalizedShotsPlan({
      shots_plan: [
        { shot_index: 1, shot_scale: 'FULL_BODY', shot_label: '全身穿搭' },
        {
          shot_index: 2,
          shot_scale: 'THREE_QUARTER',
          shot_label: '七分全身',
          pose_uid: 'pose:ONLY_ONE',
          pose_url: '/api/jd/graphic/visual-assets/files/pose_single/only1.png',
        },
        { shot_index: 3, shot_scale: 'CHEST_HALF', shot_label: '胸上半身' },
        { shot_index: 4, shot_scale: 'MACRO_DETAIL', shot_label: '细节微距' },
      ],
      selected_assets: {
        pose_urls: [
          '/api/jd/graphic/visual-assets/files/pose_single/only1.png',
        ],
        poses: [
          {
            assetUid: 'pose:ONLY_ONE',
            fileUrl:
              '/api/jd/graphic/visual-assets/files/pose_single/only1.png',
          },
        ],
      },
    });
    expect(plan6refLegacy[0].usePoseRef).toBeUndefined();
    expect(plan6refLegacy[0].poseUrl).toBe('');
    expect(plan6refLegacy[0].poseUid).toBe('');
    expect(plan6refLegacy[1].poseUrl).toContain('only1.png');
    expect(plan6refLegacy[2].poseUrl).toBe('');
    expect(plan6refLegacy[3].poseUrl).toBe('');

    // 场景 3：老版满 4 线稿数据（use_pose_ref 未定义且 selected.pose_urls.length >= 4）仍兼容按 idx 兜底
    const legacyFull4 = extractNormalizedShotsPlan({
      shots_plan: [
        { shot_index: 1, shot_scale: 'FULL_BODY' },
        { shot_index: 2, shot_scale: 'THREE_QUARTER' },
        { shot_index: 3, shot_scale: 'CHEST_HALF' },
        { shot_index: 4, shot_scale: 'MACRO_DETAIL' },
      ],
      selected_assets: {
        pose_urls: [
          '/api/jd/graphic/visual-assets/files/pose_single/legacy1.png',
          '/api/jd/graphic/visual-assets/files/pose_single/legacy2.png',
          '/api/jd/graphic/visual-assets/files/pose_single/legacy3.png',
          '/api/jd/graphic/visual-assets/files/pose_single/legacy4.png',
        ],
      },
    });
    expect(legacyFull4.map((s) => s.poseUrl)).toEqual([
      '/api/jd/graphic/visual-assets/files/pose_single/legacy1.png',
      '/api/jd/graphic/visual-assets/files/pose_single/legacy2.png',
      '/api/jd/graphic/visual-assets/files/pose_single/legacy3.png',
      '/api/jd/graphic/visual-assets/files/pose_single/legacy4.png',
    ]);
  });

  it('getNoPosePlaceholderMeta 按景别区分细节微距与自由抓拍占位文案', () => {
    for (const scale of [
      'MACRO_DETAIL',
      'HAND_DETAIL',
      'OBJ_MACRO',
      'OBJ_HAND',
    ]) {
      expect(getNoPosePlaceholderMeta(scale)).toEqual({
        title: '细节微距',
        subtitle: '免线稿直拍',
        isDetail: true,
      });
    }
    expect(getNoPosePlaceholderMeta('FULL_BODY')).toEqual({
      title: '自由抓拍',
      subtitle: '无线稿发挥',
      isDetail: false,
    });
    expect(getNoPosePlaceholderMeta('')).toEqual({
      title: '自由抓拍',
      subtitle: '无线稿发挥',
      isDetail: false,
    });
  });
});
