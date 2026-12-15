import type {
  JdPreviewPromptResponse,
  JdPromptColorRule,
  JdPromptColorZonePalette,
  JdPromptSelectedAssets,
  JdPromptSelectedEnv,
  JdPromptSelectedPose,
  JdPromptShotPlanItem,
  JdVisualAssetItem,
  JdVisualAssetStats,
} from '@/services/manage/types';

export const BODY_ZONE_META: Record<string, { label: string; color: string }> =
  {
    headwear: { label: '帽饰头戴', color: 'magenta' },
    handwear: { label: '手部穿戴', color: 'orange' },
    upper_body: { label: '上装外套', color: 'blue' },
    lower_body: { label: '裤装下装', color: 'geekblue' },
    footwear: { label: '运动鞋靴', color: 'cyan' },
    object: { label: '户外器物', color: 'gold' },
  };

export const BODY_ZONE_OPTIONS = [
  { label: '全部适用部位', value: 'ALL' },
  { label: '帽饰头戴', value: 'headwear' },
  { label: '手部穿戴', value: 'handwear' },
  { label: '上装外套', value: 'upper_body' },
  { label: '裤装下装', value: 'lower_body' },
  { label: '运动鞋靴', value: 'footwear' },
  { label: '户外器物', value: 'object' },
];

export const AGE_GROUP_LABEL_MAP: Record<string, string> = {
  young_adult: '青年成人',
  middle_aged: '中老年',
  youth: '青少年/大童',
  all: '全年龄段',
};

export const SHOT_SCALE_LABEL_MAP: Record<string, string> = {
  HEAD_CLOSEUP: '头肩特写',
  CHEST_HALF: '胸上半身',
  THREE_QUARTER: '七分全身',
  FULL_BODY: '全身穿搭',
  SEATED_FULL: '坐姿全身',
  LOW_ANGLE_SHOE: '低机位拍鞋',
  HAND_DETAIL: '手部互动',
  MACRO_DETAIL: '细节微距',
  OBJ_HERO: '台面主视觉',
  OBJ_HAND: '手持尺度',
  OBJ_SIDE45: '45°斜侧立面',
  OBJ_MACRO: '75%超近微距',
  HALF_BODY: '半身特写',
  DYNAMIC_SEATED: '动态/坐姿',
  DETAIL_POV: '细节微距',
};

export const GLOBAL_VISUAL_ASSET_KINDS = new Set([
  'persona_card',
  'camera_card',
  'lighting_rule',
  'camera_lighting',
]);

export const POSE_GENDER_FILTER_OPTIONS = [
  { label: '全部性别', value: 'ALL' },
  { label: '男', value: 'male' },
  { label: '女', value: 'female' },
  { label: '男女通用', value: 'unisex' },
  { label: '无性别 · 静物', value: 'none' },
];

export const PERSONA_GENDER_FILTER_OPTIONS = [
  { label: '全部性别', value: 'ALL' },
  { label: '男', value: 'male' },
  { label: '女', value: 'female' },
];

export const POSE_AGE_GROUP_FILTER_OPTIONS = [
  { label: '全部年龄段', value: 'ALL' },
  { label: '青年', value: 'young_adult' },
  { label: '中老年', value: 'middle_aged' },
  { label: '青少年/大童', value: 'youth' },
  { label: '全年龄段通用', value: 'universal' },
];

export const PERSONA_AGE_GROUP_FILTER_OPTIONS = [
  { label: '全部年龄段', value: 'ALL' },
  { label: '青年', value: 'young_adult' },
  { label: '中老年', value: 'middle_aged' },
  { label: '青少年/大童', value: 'youth' },
];

export const POSE_BACK_FILTER_OPTIONS = [
  { label: '全部朝向', value: 'ALL' },
  { label: '仅正侧', value: 'false' },
  { label: '含背影动作', value: 'true' },
];

export const CAMERA_RULE_SUBKIND_OPTIONS = [
  { label: '全部规则类型', value: 'ALL' },
  { label: '相机机位规则', value: 'camera_card' },
  { label: '光学光影规则', value: 'lighting_rule' },
];

export const SHOT_SCALE_FILTER_OPTIONS = [
  { label: '全部景别', value: 'ALL' },
  { label: '头肩特写', value: 'HEAD_CLOSEUP' },
  { label: '胸上半身', value: 'CHEST_HALF' },
  { label: '七分全身', value: 'THREE_QUARTER' },
  { label: '全身穿搭', value: 'FULL_BODY' },
  { label: '坐姿全身', value: 'SEATED_FULL' },
  { label: '低机位拍鞋', value: 'LOW_ANGLE_SHOE' },
  { label: '手部互动', value: 'HAND_DETAIL' },
  { label: '细节微距', value: 'MACRO_DETAIL' },
  { label: '静物台面主视觉', value: 'OBJ_HERO' },
  { label: '静物手持尺度', value: 'OBJ_HAND' },
  { label: '静物45°斜侧立面', value: 'OBJ_SIDE45' },
  { label: '静物75%超近微距', value: 'OBJ_MACRO' },
];

export const ENV_VARIANT_FILTER_OPTIONS = [
  { label: '全部场景规格', value: 'ALL' },
  { label: '同景多视角组', value: 'multi_angle' },
  { label: '单张固定空镜', value: 'single' },
];

export function formatEnvVariantLabel(variant?: string): string {
  const key = (variant || '').trim().toLowerCase();
  if (!key) return '';
  if (key === 'multi_angle') return '同景多视角组';
  if (key === 'single') return '单张固定空镜';
  return variant?.trim() || '';
}

export const LIGHTING_TAG_LABEL_MAP: Record<string, string> = {
  natural_daylight: '自然日光',
  soft_overcast: '阴天柔光漫射',
  cool_overcast: '清冷阴天漫射',
  warm_sunlight: '晴日暖阳侧逆光',
  golden_hour: '黄金时段暖光',
  shaded_forest: '林荫斑驳自然光',
  indoor_window: '室内窗边柔光',
  night_cool: '夜间冷调暗光',
  urban_ambient: '城市街头环境光',
  overcast_day: '日间阴天漫射',
  overcast_soft: '阴天柔光漫射',
  golden_side: '晴日暖阳侧逆光',
  forest_shade: '林荫斑驳漫射',
  morning_crisp: '清朗晨光',
  morning_clear: '清朗晨光',
  blue_hour: '蓝调时刻微光',
  night_dark: '夜间暗调光',
  night_trail: '夜间冷调步道',
};

export function formatViewIndexTag(viewIndex?: string | number | null): string {
  if (viewIndex === undefined || viewIndex === null) return '';
  const raw = String(viewIndex).trim().toUpperCase();
  if (!raw) return '';
  if (/^V\d+$/.test(raw)) return raw;
  if (/^\d+$/.test(raw)) return `V${raw}`;
  return raw;
}

/**
 * 将场景组编码与视角序号转换为纯中文标签（如：场景组 01 · 视角 01）。
 */
export function formatSceneGroupShortLabel(
  sceneGroupId?: string,
  viewIndex?: string | number | null,
): string {
  const sg = (sceneGroupId || '').trim();
  let grpPart = '';
  if (sg) {
    const m = sg.match(/(\d+)\s*$/);
    if (m) {
      grpPart = `场景组 ${String(Number(m[1])).padStart(2, '0')}`;
    } else {
      grpPart = sg;
    }
  }
  const rawV =
    viewIndex !== undefined && viewIndex !== null
      ? String(viewIndex).trim().replace(/^[Vv]/, '')
      : '';
  const viewPart =
    rawV && /^\d+$/.test(rawV)
      ? `视角 ${String(Number(rawV)).padStart(2, '0')}`
      : '';
  return [grpPart, viewPart].filter(Boolean).join(' · ');
}

export function formatLightingTagLabel(tag?: string): string {
  const key = (tag || '').trim().toLowerCase();
  if (!key) return '';
  return LIGHTING_TAG_LABEL_MAP[key] || tag?.trim() || '';
}

/**
 * 清洗场景标题，剥离 `· 视角 01/10`、`env:`/`pose:` 前缀及 `ENV-xxx` 工程编码后缀，仅保留纯净中文场景名。
 */
export function cleanSceneDisplayTitle(raw?: string): string {
  let text = (raw || '').trim();
  if (!text) return '';
  text = text.replace(/^(?:env|pose)\s*:\s*/i, '');
  text = text.replace(/\s*[·•\-|]\s*视角\s*V?\d+(?:\s*[/／]\s*\d+)?/gi, '');
  text = text.replace(/\s+视角\s*V?\d+(?:\s*[/／]\s*\d+)?/gi, '');
  text = text.replace(/\s*[·•\-|_]?\s*(?:ENV|POSE)-[A-Z0-9_-]+/gi, '');
  text = text.replace(/\s*[·•\-|_]?\s*\bV\d+\b\s*$/i, '');
  text = text
    .replace(/^[\s·•\-|_/／]+|[\s·•\-|_/／]+$/g, '')
    .replace(/\s{2,}/g, ' ')
    .trim();
  return text;
}

export const COLOR_BUCKET_LABEL_MAP: Record<string, string> = {
  dark_tone: '深暗色主品',
  light_white: '浅白系主品',
  earth_neutral: '大地中性色',
  vivid_accent: '高饱和亮色',
  cool_outdoor: '冷调户外色',
};

export const SCENE_TYPE_LABEL_MAP: Record<string, string> = {
  city_street: '城市街景',
  forest_trail: '林间步道',
  mountain_gravel: '山野碎石',
  indoor_window: '室内落地窗',
  wooden_camp_table: '露营木桌',
  night_trail: '夜跑步道',
  park_steps: '公园台阶',
  running_track: '运动跑道',
  indoor_home: '居家室内',
  indoor_venue: '室内场馆',
  indoor_commercial: '室内商业空间',
  outdoor_nature: '户外自然',
  outdoor_waterfront: '水岸步道',
  outdoor_street: '城市街景',
  outdoor_camp: '户外露营地',
  outdoor_track_court: '运动跑道球场',
  park_trail: '公园步道',
  outdoor: '户外实景',
  indoor: '室内空间',
  daily_scene: '日常实景',
};

export const POSE_FAMILY_LABEL_MAP: Record<string, string> = {
  walk_stride: '行进跨步',
  walking_stride: '行进跨步',
  lean_rest: '倚靠休息',
  step_climb: '攀登迈阶',
  touch_garment: '轻整理衣物',
  garment_adjust: '整理衣领袖口',
  pocket_casual: '插兜松弛',
  seated_chill: '随性坐姿',
  seated_casual: '随性坐姿',
  stand_casual: '站立松弛',
  standing_casual: '站立松弛',
  env_interact: '场景互动',
  upper_detail_interact: '上半身细节',
  dynamic_angle: '动态仰俯角',
};

export const GAZE_MODE_LABEL_MAP: Record<string, string> = {
  candid_away: '不看镜头抓拍',
  focus_detail: '垂眸聚焦细节',
  look_down_focus: '垂眸聚焦细节',
  natural_glance: '朋友视角浅看',
  side_or_back: '侧脸/背影',
  back_turn: '背影转身',
  camera_eye_contact: '自然平视镜头',
};

export const EXPRESSION_VIBE_LABEL_MAP: Record<string, string> = {
  gentle_smile: '松弛浅笑',
  breezy_calm: '微风舒展',
  focused_down: '垂眸专注',
  cool_candid: '松弛随性',
};

export const PROP_TAG_LABEL_MAP: Record<string, string> = {
  none: '',
  coffee_cup: '手持咖啡杯',
  drink: '手持饮品',
  backpack_strap: '单肩扶背包带',
  bag: '随身背包',
  canvas_tote: '帆布托特包',
  rail_or_rock_touch: '轻搭栏杆/石台',
  phone: '手持手机',
  trekking_pole: '手持登山杖',
};

export function formatPoseFamilyLabel(family?: string): string {
  const key = (family || '').trim().toLowerCase();
  if (!key) return '';
  return POSE_FAMILY_LABEL_MAP[key] || family?.trim() || '';
}

export function formatGazeModeLabel(gazeMode?: string): string {
  const key = (gazeMode || '').trim().toLowerCase();
  if (!key) return '';
  return GAZE_MODE_LABEL_MAP[key] || gazeMode?.trim() || '';
}

export function formatExpressionVibeLabel(vibe?: string): string {
  const raw = (vibe || '').trim();
  if (!raw) return '';
  const key = raw.toLowerCase();
  return EXPRESSION_VIBE_LABEL_MAP[key] || raw;
}

export function formatPropTagLabel(propTag?: string): string {
  const key = (propTag || '').trim().toLowerCase();
  if (!key || key === 'none') return '';
  return PROP_TAG_LABEL_MAP[key] || propTag?.trim() || '';
}

export function formatGreenFoliageRatioLabel(
  ratio?: unknown,
  hasStat?: unknown,
): string {
  if (ratio === undefined || ratio === null || ratio === '') return '';
  const num = typeof ratio === 'number' ? ratio : Number(ratio);
  if (!Number.isFinite(num) || num < 0) return '';
  // 未明确存在统计标志且数值为 0 时仍兼容显示，但需确保为有效数字
  if (hasStat === false && num === 0) return '';
  const pct = num <= 1 ? Math.round(num * 100) : Math.round(num);
  return `绿植 ${Math.min(100, Math.max(0, pct))}%`;
}

export function formatVibeKeywordsText(raw?: unknown): string {
  if (Array.isArray(raw)) {
    return raw
      .map((item) => String(item || '').trim())
      .filter(Boolean)
      .join(' · ');
  }
  if (typeof raw === 'string') {
    return raw.trim();
  }
  return '';
}

export function isGlobalVisualAssetKind(kind?: string): boolean {
  return GLOBAL_VISUAL_ASSET_KINDS.has((kind || '').trim());
}

export function formatColorBucketLabel(bucket?: string): string {
  const key = normalizeColorBucketKey(bucket);
  if (!key) return '';
  if (COLOR_BUCKET_LABEL_MAP[key]) return COLOR_BUCKET_LABEL_MAP[key];
  if (key.startsWith('dyn_')) {
    const base = normalizeDynamicColorBucketToBase(key);
    return COLOR_BUCKET_LABEL_MAP[base] || bucket?.trim() || '';
  }
  return bucket?.trim() || '';
}

export function formatSceneTypeLabel(sceneType?: string): string {
  const key = (sceneType || '').trim().toLowerCase();
  if (!key) return '';
  return SCENE_TYPE_LABEL_MAP[key] || sceneType?.trim() || '';
}

export function sanitizeSlotForAssetKind(kind: string, slot: string): string {
  const k = (kind || '').trim();
  const s = (slot || '').trim() || 'ALL';
  if (isGlobalVisualAssetKind(k) || k === 'color_harmony') return 'ALL';
  if (k === 'env_sheet' && s !== 'ALL' && s !== 'ENV_CLEAN') return 'ALL';
  if (k === 'pose_single' && s === 'ENV_CLEAN') return 'ALL';
  return s;
}

export function getBodyZoneMeta(
  zone?: string,
): { label: string; color: string } | null {
  const key = (zone || '').trim().toLowerCase();
  if (!key) return null;
  return BODY_ZONE_META[key] || { label: key, color: 'default' };
}

export function formatGenderLabel(gender?: string): string {
  const g = (gender || '').trim().toLowerCase();
  if (!g) return '';
  if (g === 'none' || g === '静物无性别') return '静物无性别';
  if (g === 'female' || g === 'f' || g === '女') return '女';
  if (g === 'male' || g === 'm' || g === '男') return '男';
  if (g === 'unisex' || g === 'all' || g === '通用') return '男女通用';
  return gender?.trim() || '';
}

export function formatAgeGroupLabel(
  ageGroup?: string,
  rawAge?: string,
): string {
  const key = (ageGroup || '').trim().toLowerCase();
  if (key && AGE_GROUP_LABEL_MAP[key]) {
    return rawAge?.trim()
      ? `${AGE_GROUP_LABEL_MAP[key]} (${rawAge.trim()})`
      : AGE_GROUP_LABEL_MAP[key];
  }
  return rawAge?.trim() || ageGroup?.trim() || '';
}

export function formatShotScaleLabel(
  scale?: string,
  fallbackIdx?: number,
): string {
  const key = (scale || '').trim().toUpperCase();
  if (key && SHOT_SCALE_LABEL_MAP[key]) {
    return SHOT_SCALE_LABEL_MAP[key];
  }
  if (scale?.trim()) return scale.trim();
  return fallbackIdx ? `镜头 ${fallbackIdx}` : '标准镜头';
}

export function parseMetaJsonRecord(
  metaJson?: string,
): Record<string, unknown> | null {
  if (!metaJson) return null;
  try {
    const parsed = JSON.parse(metaJson);
    if (parsed && typeof parsed === 'object' && !Array.isArray(parsed)) {
      return parsed as Record<string, unknown>;
    }
  } catch {
    // 忽略非 JSON 元数据
  }
  return null;
}

export function readStringField(
  obj: Record<string, unknown> | null | undefined,
  ...keys: string[]
): string {
  if (!obj) return '';
  for (const key of keys) {
    const v = obj[key];
    if (typeof v === 'string' && v.trim()) {
      return v.trim();
    }
  }
  return '';
}

export interface NormalizedColorSwatch {
  key: string;
  label: string;
  hex: string;
  desc?: string;
}

export function extractNormalizedColorSwatches(
  colorRule?: JdPromptColorRule | null,
  bodyZone?: string,
  isObjectMode?: boolean,
): NormalizedColorSwatch[] {
  if (!colorRule) return [];
  const zoneKey = (bodyZone || '').trim().toLowerCase();
  const zonePalette: JdPromptColorZonePalette | undefined =
    zoneKey && colorRule.zone_overrides
      ? colorRule.zone_overrides[zoneKey]
      : undefined;
  const hasZonePalette = Boolean(
    zonePalette &&
      Object.keys(zonePalette).some(
        (k) =>
          k.endsWith('_hex') &&
          Boolean((zonePalette as Record<string, string | undefined>)[k]),
      ),
  );

  const pickHex = (k: keyof JdPromptColorZonePalette) => {
    if (hasZonePalette && zonePalette) {
      const zv = (zonePalette[k] || '').trim();
      if (zv) return zv;
      if (k === 'background_hex' || k === 'background_desc') {
        return (colorRule[k] || '').trim();
      }
      return '';
    }
    return (colorRule[k] || '').trim();
  };

  if (isObjectMode || zoneKey === 'object') {
    const bgHex = pickHex('background_hex');
    return bgHex
      ? [
          {
            key: 'background',
            label: '环境',
            hex: bgHex,
            desc: pickHex('background_desc'),
          },
        ]
      : [];
  }

  const candidates: Array<{
    key: string;
    label: string;
    hexKey: keyof JdPromptColorZonePalette;
    descKey: keyof JdPromptColorZonePalette;
  }> = [
    {
      key: 'outerwear',
      label: '外套',
      hexKey: 'outerwear_hex',
      descKey: 'outerwear_desc',
    },
    {
      key: 'inner_layer',
      label: '内搭',
      hexKey: 'inner_layer_hex',
      descKey: 'inner_layer_desc',
    },
    {
      key: 'secondary_garment',
      label: '下装',
      hexKey: 'secondary_garment_hex',
      descKey: 'secondary_garment_desc',
    },
    {
      key: 'footwear',
      label: '鞋履',
      hexKey: 'footwear_hex',
      descKey: 'footwear_desc',
    },
    {
      key: 'background',
      label: '背景',
      hexKey: 'background_hex',
      descKey: 'background_desc',
    },
  ];

  const out: NormalizedColorSwatch[] = [];
  for (const c of candidates) {
    // 若无 zone_overrides，避免将主品自身所在部位误标为陪衬色
    if (!hasZonePalette) {
      if (c.key === 'outerwear' && zoneKey === 'upper_body') continue;
      if (c.key === 'secondary_garment' && zoneKey === 'lower_body') continue;
      if (
        c.key === 'footwear' &&
        (zoneKey === 'footwear' ||
          zoneKey === 'headwear' ||
          zoneKey === 'handwear')
      )
        continue;
    }
    const hex = pickHex(c.hexKey);
    if (!hex) continue;
    out.push({
      key: c.key,
      label: c.label,
      hex,
      desc: pickHex(c.descKey),
    });
  }
  return out;
}

export interface NormalizedMultimodalMeta {
  skipped: boolean;
  skipReason: string;
  multimodalUsed: boolean;
  promptGenModel: string;
  productVisualFacts: string;
  envVisualFacts: string;
}

export function extractMultimodalMeta(
  data?: JdPreviewPromptResponse | null,
): NormalizedMultimodalMeta {
  if (!data) {
    return {
      skipped: false,
      skipReason: '',
      multimodalUsed: false,
      promptGenModel: '',
      productVisualFacts: '',
      envVisualFacts: '',
    };
  }
  const skipped = Boolean(
    data.skipped || (data.status || '').trim().toUpperCase() === 'SKIPPED',
  );
  const skipReason = (data.skipReason || data.skip_reason || '').trim();
  const multimodalUsed = Boolean(
    data.multimodalUsed ?? data.multimodal_used ?? false,
  );
  const promptGenModel = (
    data.promptGenModel ||
    data.prompt_gen_model ||
    ''
  ).trim();
  const productVisualFacts = (
    data.productVisualFacts ||
    data.product_visual_facts ||
    ''
  ).trim();
  const envVisualFacts = (
    data.envVisualFacts ||
    data.env_visual_facts ||
    ''
  ).trim();
  return {
    skipped,
    skipReason,
    multimodalUsed,
    promptGenModel,
    productVisualFacts,
    envVisualFacts,
  };
}

export interface NormalizedShotItem {
  shotIndex: number;
  shotScale: string;
  shotScaleLabel: string;
  shotLabel: string;
  cameraPitch: string;
  cameraPitchLabel: string;
  zoomFactor: string;
  focalEquiv: string;
  compositionRule: string;
  antiDefectGuards: string[];
  bodyZone: string;
  usePoseRef?: boolean;
  poseUid: string;
  poseUrl: string;
  recomposedPoseUrl: string;
  envUid: string;
  envUrl: string;
  zoomedEnvUrl: string;
  viewfinderUrl: string;
  envTitle: string;
  envVariant: string;
  sceneGroupId: string;
  viewIndex: string;
  lightingTag: string;
  cameraRuleText: string;
  lightingRuleText: string;
  headAndGaze: string;
  actionAndHands: string;
  poseFamily?: string;
  gazeMode?: string;
  expressionVibe?: string;
  propTag?: string;
  spaceType?: string;
  includePersonaRef: boolean;
  personaRefSource?: string;
  prompt: string;
  actionCue: string;
  expressionCue: string;
  refs: string[];
  hasBackPose?: boolean;
}

function defaultZoomByShotScale(shotScale: string): {
  zoomFactor: string;
  focalEquiv: string;
  compositionRule: string;
} {
  const sc = (shotScale || '').trim().toUpperCase();
  if (sc === 'LOW_ANGLE_SHOE') {
    return {
      zoomFactor: '0.7x',
      focalEquiv: '18mm f/2.8',
      compositionRule: '贴地微仰三分鞋型',
    };
  }
  if (sc === 'FULL_BODY') {
    return {
      zoomFactor: '1x',
      focalEquiv: '26mm f/4.0',
      compositionRule: '三分全身 + 30%顶留白',
    };
  }
  if (sc === 'SEATED_FULL') {
    return {
      zoomFactor: '1.2x',
      focalEquiv: '30mm f/2.8',
      compositionRule: '三分坐姿 + 对角线显腿长',
    };
  }
  if (sc === 'THREE_QUARTER') {
    return {
      zoomFactor: '1.5x',
      focalEquiv: '35mm f/2.2',
      compositionRule: '三分站位 + 视线侧留白',
    };
  }
  if (sc === 'CHEST_HALF' || sc === 'HEAD_CLOSEUP') {
    return {
      zoomFactor: '2x',
      focalEquiv: '50mm f/2.2',
      compositionRule: '黄金人像半身 + 柔和虚化',
    };
  }
  if (sc === 'HAND_DETAIL') {
    return {
      zoomFactor: '2.5x',
      focalEquiv: '60mm f/2.0',
      compositionRule: '手部交互微距斜构图',
    };
  }
  if (sc === 'MACRO_DETAIL' || sc === 'OBJ_MACRO') {
    return {
      zoomFactor: '3x',
      focalEquiv: '75mm f/2.0',
      compositionRule: '局部质感微距压缩',
    };
  }
  return {
    zoomFactor: '1.5x',
    focalEquiv: '35mm f/2.4',
    compositionRule: '三分法自然呼吸留白',
  };
}

function summarizeCameraRule(cam?: Record<string, unknown> | null): string {
  if (!cam) return '';
  const ruleText = readStringField(cam, 'rule_text', 'title');
  const parts = [
    readStringField(cam, 'device'),
    readStringField(cam, 'focal_length'),
    readStringField(cam, 'aperture'),
    readStringField(cam, 'dof'),
  ].filter(Boolean);
  if (parts.length > 0) return parts.join(' · ');
  return ruleText;
}

function summarizeLightingRule(
  light?: Record<string, unknown> | null,
  camFallback?: Record<string, unknown> | null,
): string {
  if (light) {
    const parts = [
      readStringField(light, 'title'),
      readStringField(light, 'light', 'rule_text'),
      readStringField(light, 'color_temp', 'colorTemp'),
      readStringField(light, 'mood'),
    ].filter(Boolean);
    if (parts.length > 0) return parts.join(' · ');
  }
  if (camFallback) {
    return readStringField(camFallback, 'light');
  }
  return '';
}

export function extractNormalizedShotsPlan(
  data?: JdPreviewPromptResponse | null,
): NormalizedShotItem[] {
  if (!data) return [];
  const selected = data.selected_assets || data.selectedAssets;
  const poses: JdPromptSelectedPose[] = selected?.poses || [];
  const rawPlan: JdPromptShotPlanItem[] =
    data.shots_plan || data.shotsPlan || [];
  const singlePrompts = data.single_prompts || data.singlePrompts || {};
  const fallbackZone = (data.body_zone || data.bodyZone || '').trim();
  const isObjectMode =
    (data.productMode || data.product_mode || '').trim() === 'object';

  const globalEnv = selected?.env_sheet || null;
  const globalEnvUrl = (
    globalEnv?.fileUrl ||
    globalEnv?.file_url ||
    selected?.env_url ||
    ''
  ).trim();
  const globalEnvUid = (globalEnv?.assetUid || selected?.env_uid || '').trim();
  const globalEnvTitle =
    cleanSceneDisplayTitle(globalEnv?.title) ||
    formatSceneTypeLabel(globalEnv?.scene_type) ||
    cleanSceneDisplayTitle(globalEnv?.catL3 || globalEnv?.cate3 || '');
  const globalSceneGroupId = (
    globalEnv?.scene_group_id ||
    globalEnv?.sceneGroupId ||
    ''
  ).trim();
  const globalViewIndex = formatViewIndexTag(
    globalEnv?.view_index ?? globalEnv?.viewIndex,
  );
  const globalLightingTag = (
    globalEnv?.lighting_tag ||
    globalEnv?.lightingTag ||
    ''
  ).trim();
  const globalEnvVariant = (
    globalEnv?.env_variant ||
    globalEnv?.envVariant ||
    ''
  ).trim();
  const globalCam = (data.camera_rule ||
    data.cameraRule ||
    selected?.camera_rule ||
    selected?.camera_card ||
    null) as Record<string, unknown> | null;
  const globalLight = (data.lighting_rule ||
    data.lightingRule ||
    selected?.lighting_rule ||
    null) as Record<string, unknown> | null;

  const poseByUid = new Map<string, JdPromptSelectedPose>();
  for (const p of poses) {
    const uid = (p.assetUid || p.pose_uid || p.pose_id || '').trim();
    if (uid) poseByUid.set(uid, p);
  }

  if (rawPlan.length > 0) {
    return rawPlan.slice(0, 4).map((item, idx) => {
      const shotIndex = item.shot_index ?? item.shotIndex ?? idx + 1;
      const rawUsePoseRef = item.use_pose_ref ?? item.usePoseRef;
      const usePoseRef =
        typeof rawUsePoseRef === 'boolean' ? rawUsePoseRef : undefined;
      const isNoPoseRef = usePoseRef === false;
      const rawPoseUid = (item.pose_uid || item.poseUid || '').trim();
      const matchedPose = isNoPoseRef
        ? undefined
        : (rawPoseUid ? poseByUid.get(rawPoseUid) : undefined) ||
          (poses.length >= 4 ? poses[idx] : undefined);
      const shotScale = (
        item.shot_scale ||
        item.shotScale ||
        matchedPose?.shot_scale ||
        matchedPose?.shotScale ||
        matchedPose?.slot ||
        ''
      ).trim();
      const shotScaleLabel = formatShotScaleLabel(shotScale, shotIndex);
      const shotLabel =
        (item.shot_label || item.shotLabel || '').trim() || shotScaleLabel;
      const bodyZone = (
        item.body_zone ||
        item.bodyZone ||
        matchedPose?.body_zone ||
        matchedPose?.bodyZone ||
        fallbackZone
      ).trim();
      const poseUrls = selected?.pose_urls;
      const legacyPoseUrlFallback =
        !isNoPoseRef && Array.isArray(poseUrls) && poseUrls.length >= 4
          ? poseUrls[idx] || ''
          : '';
      const poseUrl = isNoPoseRef
        ? ''
        : (
            item.pose_url ||
            item.poseUrl ||
            matchedPose?.fileUrl ||
            matchedPose?.file_url ||
            legacyPoseUrlFallback
          ).trim();
      const recomposedPoseUrl = isNoPoseRef
        ? ''
        : (item.recomposed_pose_url || item.recomposedPoseUrl || '').trim();
      const poseUid = isNoPoseRef
        ? ''
        : rawPoseUid || matchedPose?.assetUid || matchedPose?.pose_id || '';
      const envUrl = (item.env_url || item.envUrl || globalEnvUrl).trim();
      const envUid = (item.env_uid || item.envUid || globalEnvUid).trim();
      const rawItemEnvTitle = readStringField(
        item as Record<string, unknown>,
        'env_title',
        'envTitle',
      );
      const envTitle =
        cleanSceneDisplayTitle(rawItemEnvTitle) || globalEnvTitle;
      const sceneGroupId = (
        item.scene_group_id ||
        item.sceneGroupId ||
        globalSceneGroupId
      ).trim();
      const viewIndex =
        formatViewIndexTag(item.view_index ?? item.viewIndex) ||
        globalViewIndex;
      const lightingTag = (
        item.lighting_tag ||
        item.lightingTag ||
        globalLightingTag
      ).trim();
      const envVariant = (
        item.env_variant ||
        item.envVariant ||
        globalEnvVariant
      ).trim();
      const shotCam = (item.camera_rule ||
        item.cameraRule ||
        globalCam) as Record<string, unknown> | null;
      const shotLight = (item.lighting_rule ||
        item.lightingRule ||
        globalLight) as Record<string, unknown> | null;
      const includePersonaRef =
        item.include_persona_ref ?? item.includePersonaRef ?? !isObjectMode;
      const prompt = (
        item.prompt ||
        item.shot_prompt ||
        singlePrompts[`shot_${shotIndex}`] ||
        singlePrompts[String(shotIndex)] ||
        ''
      ).trim();
      const zoomFallback = defaultZoomByShotScale(shotScale);
      const zoomFactor = (
        item.zoom_factor ||
        item.zoomFactor ||
        zoomFallback.zoomFactor
      ).trim();
      const focalEquiv = (
        item.focal_equiv ||
        item.focalEquiv ||
        zoomFallback.focalEquiv
      ).trim();
      const compositionRule = (
        item.composition_rule ||
        item.compositionRule ||
        zoomFallback.compositionRule
      ).trim();
      const rawGuards = item.anti_defect_guards ?? item.antiDefectGuards;
      const antiDefectGuards = Array.isArray(rawGuards)
        ? rawGuards.map((g) => String(g || '').trim()).filter(Boolean)
        : [];
      return {
        shotIndex,
        shotScale,
        shotScaleLabel,
        shotLabel,
        cameraPitch: (item.camera_pitch || item.cameraPitch || '').trim(),
        cameraPitchLabel: (
          item.camera_pitch_label ||
          item.cameraPitchLabel ||
          ''
        ).trim(),
        zoomFactor,
        focalEquiv,
        compositionRule,
        antiDefectGuards,
        bodyZone,
        usePoseRef,
        poseUid,
        poseUrl,
        recomposedPoseUrl,
        envUid,
        envUrl,
        zoomedEnvUrl: (item.zoomed_env_url || item.zoomedEnvUrl || '').trim(),
        viewfinderUrl: (item.viewfinder_url || item.viewfinderUrl || '').trim(),
        envTitle,
        envVariant,
        sceneGroupId,
        viewIndex,
        lightingTag,
        cameraRuleText: summarizeCameraRule(shotCam),
        lightingRuleText: summarizeLightingRule(shotLight, shotCam),
        headAndGaze: (item.headAndGaze || item.head_and_gaze || '').trim(),
        actionAndHands: (
          item.actionAndHands ||
          item.action_and_hands ||
          ''
        ).trim(),
        poseFamily: (
          item.poseFamily ||
          item.pose_family ||
          readStringField(
            matchedPose as Record<string, unknown> | undefined,
            'pose_family',
            'poseFamily',
          )
        ).trim(),
        gazeMode: (
          item.gazeMode ||
          item.gaze_mode ||
          readStringField(
            matchedPose as Record<string, unknown> | undefined,
            'gaze_mode',
            'gazeMode',
          )
        ).trim(),
        expressionVibe: (
          item.expressionVibe ||
          item.expression_vibe ||
          readStringField(
            matchedPose as Record<string, unknown> | undefined,
            'expression_vibe',
            'expressionVibe',
          )
        ).trim(),
        propTag: (
          item.propTag ||
          item.prop_tag ||
          readStringField(
            matchedPose as Record<string, unknown> | undefined,
            'prop_tag',
            'propTag',
          )
        ).trim(),
        spaceType: (
          item.spaceType ||
          item.space_type ||
          readStringField(
            globalEnv as Record<string, unknown> | null,
            'space_type',
            'spaceType',
          )
        ).trim(),
        includePersonaRef,
        personaRefSource:
          (
            (item as Record<string, unknown>).persona_ref_source as
              | string
              | undefined
          )?.trim() ||
          (
            (item as Record<string, unknown>).personaRefSource as
              | string
              | undefined
          )?.trim() ||
          '',
        prompt,
        actionCue: (
          matchedPose?.micro_action_cue ||
          matchedPose?.action_prompt_cn ||
          matchedPose?.promptText ||
          ''
        ).trim(),
        expressionCue: (matchedPose?.expression_cue || '').trim(),
        refs: Array.isArray(item.refs) ? item.refs : [],
        hasBackPose: matchedPose?.hasBackPose ?? matchedPose?.has_back_pose,
      };
    });
  }

  // 回退：若后端尚未返回 shots_plan，则由 poses + single_prompts 拼装 4 镜头
  const count = Math.max(
    poses.length,
    Object.keys(singlePrompts).length > 0 ? 4 : 0,
  );
  const result: NormalizedShotItem[] = [];
  for (let i = 0; i < Math.min(4, count); i += 1) {
    const shotIndex = i + 1;
    const p = poses[i];
    const shotScale = (p?.shot_scale || p?.shotScale || p?.slot || '').trim();
    const shotScaleLabel = formatShotScaleLabel(shotScale, shotIndex);
    const zoomFallback = defaultZoomByShotScale(shotScale);
    const bodyZone = (p?.body_zone || p?.bodyZone || fallbackZone).trim();
    const prompt = (
      singlePrompts[`shot_${shotIndex}`] ||
      singlePrompts[String(shotIndex)] ||
      ''
    ).trim();
    result.push({
      shotIndex,
      shotScale,
      shotScaleLabel,
      shotLabel: shotScaleLabel,
      cameraPitch: '',
      cameraPitchLabel: '',
      zoomFactor: zoomFallback.zoomFactor,
      focalEquiv: zoomFallback.focalEquiv,
      compositionRule: zoomFallback.compositionRule,
      antiDefectGuards: [],
      bodyZone,
      poseUid: (p?.assetUid || p?.pose_uid || p?.pose_id || '').trim(),
      poseUrl: (
        p?.fileUrl ||
        p?.file_url ||
        ((selected?.pose_urls?.length ?? 0) >= 4
          ? selected?.pose_urls?.[i]
          : '') ||
        ''
      ).trim(),
      recomposedPoseUrl: '',
      envUid: globalEnvUid,
      envUrl: globalEnvUrl,
      zoomedEnvUrl: '',
      viewfinderUrl: '',
      envTitle: globalEnvTitle,
      envVariant: globalEnvVariant,
      sceneGroupId: globalSceneGroupId,
      viewIndex: globalViewIndex,
      lightingTag: globalLightingTag,
      cameraRuleText: summarizeCameraRule(globalCam),
      lightingRuleText: summarizeLightingRule(globalLight, globalCam),
      headAndGaze: '',
      actionAndHands: '',
      poseFamily: readStringField(
        p as Record<string, unknown> | undefined,
        'pose_family',
        'poseFamily',
      ),
      gazeMode: readStringField(
        p as Record<string, unknown> | undefined,
        'gaze_mode',
        'gazeMode',
      ),
      expressionVibe: readStringField(
        p as Record<string, unknown> | undefined,
        'expression_vibe',
        'expressionVibe',
      ),
      propTag: readStringField(
        p as Record<string, unknown> | undefined,
        'prop_tag',
        'propTag',
      ),
      spaceType: readStringField(
        globalEnv as Record<string, unknown> | null,
        'space_type',
        'spaceType',
      ),
      includePersonaRef:
        !isObjectMode && shotScale.toUpperCase() !== 'MACRO_DETAIL',
      prompt,
      actionCue: (
        p?.micro_action_cue ||
        p?.action_prompt_cn ||
        p?.promptText ||
        ''
      ).trim(),
      expressionCue: (p?.expression_cue || '').trim(),
      refs: [],
      hasBackPose: p?.hasBackPose ?? p?.has_back_pose,
    });
  }
  return result;
}

export interface NormalizedSceneQuadItem {
  shotIndex: number;
  label: string;
  envUid: string;
  envUrl: string;
  rawEnvUrl?: string;
  zoomedEnvUrl?: string;
  envTitle: string;
  viewIndex: string;
  sceneGroupId: string;
  zoomFactor?: string;
  focalEquiv?: string;
}

/**
 * 按镜头 1~4 提取一组 4 张纯净场景空镜图：
 * 优先读取 `shotsPlan[0..3]` 的 `envUrl` 或 `selected_assets.env_group_views` / `env_sheets`，
 * 不足 4 张时若存在有效 `envUrl` 则按序轮换补齐为 4 项对应 4 个镜头；无场景时返回空数组。
 */
export function extractSceneGroupQuad(
  data?: JdPreviewPromptResponse | null,
  shotsPlan?: NormalizedShotItem[],
): NormalizedSceneQuadItem[] {
  const plan = shotsPlan ?? extractNormalizedShotsPlan(data);
  const selected = (data?.selected_assets || data?.selectedAssets) as
    | (JdPromptSelectedAssets & Record<string, unknown>)
    | undefined;
  const globalEnv = selected?.env_sheet || null;
  const globalEnvUrl = (
    globalEnv?.fileUrl ||
    globalEnv?.file_url ||
    selected?.env_url ||
    ''
  ).trim();
  const globalEnvUid = (globalEnv?.assetUid || selected?.env_uid || '').trim();
  const globalSceneGroupId = (
    globalEnv?.scene_group_id ||
    globalEnv?.sceneGroupId ||
    ''
  ).trim();
  const globalViewIndex = formatViewIndexTag(
    globalEnv?.view_index ?? globalEnv?.viewIndex,
  );
  const globalEnvTitle =
    cleanSceneDisplayTitle(globalEnv?.title) ||
    formatSceneTypeLabel(globalEnv?.scene_type) ||
    cleanSceneDisplayTitle(globalEnv?.catL3 || globalEnv?.cate3 || '');

  const rawGroupViews =
    selected?.env_group_views ??
    selected?.envGroupViews ??
    selected?.env_sheets ??
    selected?.envSheets;
  const groupViews: JdPromptSelectedEnv[] = Array.isArray(rawGroupViews)
    ? (rawGroupViews as JdPromptSelectedEnv[])
    : [];

  type RawSceneEntry = {
    envUid: string;
    envUrl: string;
    rawEnvUrl: string;
    zoomedEnvUrl: string;
    envTitle: string;
    viewIndex: string;
    sceneGroupId: string;
  };

  const planEntries: RawSceneEntry[] = plan
    .slice(0, 4)
    .filter((s) => Boolean((s.zoomedEnvUrl || s.envUrl)?.trim()))
    .map((s) => ({
      envUid: (s.envUid || globalEnvUid).trim(),
      envUrl: (s.zoomedEnvUrl || s.envUrl).trim(),
      rawEnvUrl: (s.envUrl || s.zoomedEnvUrl).trim(),
      zoomedEnvUrl: (s.zoomedEnvUrl || '').trim(),
      envTitle: cleanSceneDisplayTitle(s.envTitle) || globalEnvTitle,
      viewIndex: (s.viewIndex || globalViewIndex).trim(),
      sceneGroupId: (s.sceneGroupId || globalSceneGroupId).trim(),
    }));

  const groupEntries: RawSceneEntry[] = groupViews
    .map((v) => {
      const url = (v?.fileUrl || v?.file_url || '').trim();
      if (!url) return null;
      return {
        envUid: (v?.assetUid || globalEnvUid).trim(),
        envUrl: url,
        rawEnvUrl: url,
        zoomedEnvUrl: '',
        envTitle:
          cleanSceneDisplayTitle(v?.title) ||
          formatSceneTypeLabel(v?.scene_type) ||
          cleanSceneDisplayTitle(v?.catL3 || v?.cate3 || '') ||
          globalEnvTitle,
        viewIndex:
          formatViewIndexTag(v?.view_index ?? v?.viewIndex) || globalViewIndex,
        sceneGroupId: (
          v?.scene_group_id ||
          v?.sceneGroupId ||
          globalSceneGroupId
        ).trim(),
      };
    })
    .filter((item): item is RawSceneEntry => Boolean(item));

  const envMode = (data?.env_mode || data?.envMode || '').trim().toLowerCase();
  const distinctPlanUrls = new Set(planEntries.map((e) => e.envUrl)).size;
  const distinctGroupUrls = new Set(groupEntries.map((e) => e.envUrl)).size;

  let pool: RawSceneEntry[] = [];
  if (envMode === 'single' && planEntries.length > 0) {
    pool = planEntries;
  } else if (
    distinctPlanUrls > 1 ||
    (planEntries.length > 0 && groupEntries.length === 0)
  ) {
    pool = planEntries;
  } else if (
    distinctGroupUrls > 1 ||
    (planEntries.length === 0 && groupEntries.length > 0)
  ) {
    pool = groupEntries;
  } else if (planEntries.length > 0) {
    pool = planEntries;
  } else if (groupEntries.length > 0) {
    pool = groupEntries;
  } else if (globalEnvUrl) {
    pool = [
      {
        envUid: globalEnvUid,
        envUrl: globalEnvUrl,
        rawEnvUrl: globalEnvUrl,
        zoomedEnvUrl: '',
        envTitle: globalEnvTitle,
        viewIndex: globalViewIndex,
        sceneGroupId: globalSceneGroupId,
      },
    ];
  }

  if (pool.length === 0) {
    return [];
  }

  return [0, 1, 2, 3].map((idx) => {
    const src = pool[idx % pool.length];
    const shotPlan = plan[idx];
    const shotIndex = idx + 1;
    return {
      shotIndex,
      label: `${shotIndex}. 视角 ${shotIndex}`,
      envUid: src.envUid,
      envUrl: src.envUrl,
      rawEnvUrl: src.rawEnvUrl || src.envUrl,
      zoomedEnvUrl: src.zoomedEnvUrl || shotPlan?.zoomedEnvUrl || '',
      envTitle: src.envTitle || globalEnvTitle,
      viewIndex: src.viewIndex || `V${shotIndex}`,
      sceneGroupId: src.sceneGroupId || globalSceneGroupId,
      zoomFactor: shotPlan?.zoomFactor || '',
      focalEquiv: shotPlan?.focalEquiv || '',
    };
  });
}

export function resolveVisualAssetTitleAndCode(item: JdVisualAssetItem): {
  title: string;
  code: string;
  bodyZone: string;
  shotScale: string;
  ageGroup: string;
  genderLabel: string;
  sceneGroupId: string;
  viewIndex: string;
  lightingTag: string;
  envVariant: string;
  meta: Record<string, unknown> | null;
} {
  const meta = parseMetaJsonRecord(item.metaJson);
  const bodyZone = (
    item.bodyZone ||
    item.body_zone ||
    readStringField(meta, 'body_zone', 'bodyZone') ||
    (item.productMode === 'object' ? 'object' : '')
  ).trim();
  const shotScale = (
    item.shotScale ||
    item.shot_scale ||
    readStringField(meta, 'shot_scale', 'shotScale')
  ).trim();
  const ageGroup = (
    item.ageGroup ||
    item.age_group ||
    readStringField(meta, 'age_group', 'ageGroup', 'age')
  ).trim();
  const genderLabel = formatGenderLabel(
    item.gender || readStringField(meta, 'gender'),
  );
  const sceneGroupId = (
    item.sceneGroupId ||
    item.scene_group_id ||
    readStringField(meta, 'scene_group_id', 'sceneGroupId')
  ).trim();
  const rawViewIdx =
    item.viewIndex ?? item.view_index ?? meta?.view_index ?? meta?.viewIndex;
  const viewIndex = formatViewIndexTag(
    typeof rawViewIdx === 'string' || typeof rawViewIdx === 'number'
      ? rawViewIdx
      : undefined,
  );
  const lightingTag = (
    item.lightingTag ||
    item.lighting_tag ||
    readStringField(meta, 'lighting_tag', 'lightingTag')
  ).trim();
  const envVariant = (
    item.envVariant ||
    item.env_variant ||
    readStringField(meta, 'env_variant', 'envVariant')
  ).trim();

  const explicitTitle = (
    item.title || readStringField(meta, 'title', 'label', 'name', 'scene_type')
  ).trim();

  const uid = (item.assetUid || '').trim();
  const isDirtyLegacyUid =
    /^(pose|env):[\u4e00-\u9fa5]/.test(uid) || /…|\.\.\./.test(uid);

  let title = explicitTitle;
  if (!title) {
    if (uid && !isDirtyLegacyUid) {
      title = uid;
    } else {
      const promptLine = (
        item.promptText ||
        readStringField(meta, 'action_prompt_cn', 'env_prompt_cn')
      )
        .split(/[，。；\n]/)[0]
        .trim();
      title =
        promptLine.slice(0, 22) ||
        `${item.catL3 || '视觉资产'}${shotScale ? ` · ${formatShotScaleLabel(shotScale)}` : ''}`;
    }
  }

  let code = uid;
  if (isDirtyLegacyUid) {
    const zoneTag = bodyZone
      ? bodyZone.toUpperCase()
      : item.assetKind.toUpperCase();
    code = `${zoneTag} #${item.id}`;
  } else if (code === title) {
    code = '';
  }

  return {
    title,
    code,
    bodyZone,
    shotScale,
    ageGroup,
    genderLabel,
    sceneGroupId,
    viewIndex,
    lightingTag,
    envVariant,
    meta,
  };
}

export function normalizeColorBucketKey(bucket?: string): string {
  const raw = (bucket || '').trim().toLowerCase();
  if (!raw) return '';
  return raw.replace(/^color[-_]?/, '').replace(/-/g, '_');
}

function normalizeDynamicColorBucketToBase(rawBucketKey: string): string {
  if (COLOR_BUCKET_LABEL_MAP[rawBucketKey]) return rawBucketKey;
  if (rawBucketKey.includes('dark_neutral')) return 'dark_tone';
  if (rawBucketKey.includes('light_neutral')) return 'light_white';
  if (rawBucketKey.includes('vivid')) return 'vivid_accent';
  if (
    ['hue_05_', 'hue_06_', 'hue_07_', 'hue_08_', 'hue_09_'].some((t) =>
      rawBucketKey.includes(t),
    )
  ) {
    return 'cool_outdoor';
  }
  return 'earth_neutral';
}

/**
 * 提取穿搭色卡所属的 5 大标准主品色系（优先读取 base_bucket，否则将 dyn_* 簇映射回标准色系）。
 */
export function resolveColorBaseBucket(
  meta: Record<string, unknown> | null,
  fallbackSlot?: string,
): string {
  const ruleObj =
    meta &&
    typeof meta.rule === 'object' &&
    meta.rule !== null &&
    !Array.isArray(meta.rule)
      ? (meta.rule as Record<string, unknown>)
      : null;
  const direct = normalizeColorBucketKey(
    readStringField(meta, 'base_bucket', 'baseBucket') ||
      readStringField(ruleObj, 'base_bucket', 'baseBucket'),
  );
  if (direct && COLOR_BUCKET_LABEL_MAP[direct]) {
    return direct;
  }
  const raw = normalizeColorBucketKey(
    readStringField(meta, 'bucket') ||
      readStringField(ruleObj, 'bucket') ||
      fallbackSlot,
  );
  if (!raw) return '';
  if (COLOR_BUCKET_LABEL_MAP[raw]) return raw;
  if (raw.startsWith('dyn_')) {
    return normalizeDynamicColorBucketToBase(raw);
  }
  return raw;
}

/**
 * 提取动态色卡的中文细分色调名称（如“青蓝柔调”、“深炭黑调”）。
 */
export function resolveColorFamilyLabel(
  meta: Record<string, unknown> | null,
): string {
  const ruleObj =
    meta &&
    typeof meta.rule === 'object' &&
    meta.rule !== null &&
    !Array.isArray(meta.rule)
      ? (meta.rule as Record<string, unknown>)
      : null;
  const direct = (
    readStringField(meta, 'color_family', 'colorFamily') ||
    readStringField(ruleObj, 'color_family', 'colorFamily')
  ).trim();
  if (direct) return direct;
  const lbl = (
    readStringField(meta, 'label') || readStringField(ruleObj, 'label')
  ).trim();
  if (lbl.includes('·')) {
    const head = lbl.split('·')[0].trim();
    if (head && !head.includes('主品')) return head;
  }
  return '';
}

const FOCAL_LENGTH_RE = /\b\d{2,3}mm\b/gi;

/**
 * 从机位规则资产的 meta.focal_length / meta.device / title 中提取焦段标识（如 24mm、35mm、50mm）。
 */
export function extractAssetFocalLengths(item: JdVisualAssetItem): string[] {
  const meta = parseMetaJsonRecord(item.metaJson);
  const sources = [
    readStringField(meta, 'focal_length', 'focalLength'),
    readStringField(meta, 'device'),
    item.title || '',
    readStringField(meta, 'title'),
  ].filter(Boolean);

  const seen = new Set<string>();
  const result: string[] = [];
  for (const src of sources) {
    const matches = src.match(FOCAL_LENGTH_RE);
    if (!matches) continue;
    for (const m of matches) {
      const normalized = m.toLowerCase();
      if (!seen.has(normalized)) {
        seen.add(normalized);
        result.push(normalized);
      }
    }
  }
  return result;
}

/**
 * 将外部传入的 initialKind 归一化为资产库视图的 kindFilter + ruleSubKindFilter。
 */
export function normalizeInitialVisualKind(initialKind?: string): {
  kindFilter: string;
  ruleSubKindFilter: string;
} {
  const raw = (initialKind || '').trim();
  if (!raw || raw === 'ALL') {
    return { kindFilter: 'ALL', ruleSubKindFilter: 'ALL' };
  }
  if (raw === 'camera_card' || raw === 'lighting_rule') {
    return { kindFilter: 'camera_lighting', ruleSubKindFilter: raw };
  }
  if (raw === 'camera_lighting') {
    return { kindFilter: 'camera_lighting', ruleSubKindFilter: 'ALL' };
  }
  return { kindFilter: raw, ruleSubKindFilter: 'ALL' };
}

export interface VisualAssetFilterState {
  kindFilter: string;
  ruleSubKindFilter: string;
  catL1Filter: string;
  catL2Filter: string;
  catL3Filter: string;
  bodyZoneFilter: string;
  shotScaleFilter: string;
  genderFilter: string;
  ageGroupFilter: string;
  backPoseFilter: string;
  sceneTypeFilter: string;
  envVariantFilter: string;
  lightingTagFilter: string;
  colorBucketFilter: string;
  focalLengthFilter: string;
  productModeFilter: string;
  posePoolFilter: string;
  poseCategoryFilter: string;
  sceneUsageFilter: string;
  carrierTypeFilter: string;
  spaceEnvFilter: string;
  seasonTagFilter: string;
  aestheticTierFilter: string;
  categoryDomainFilter?: string;
  presenceModeFilter?: string;
  styleClusterFilter?: string;
  sensorPresetFilter?: string;
  toneKeyFilter?: string;
  collarHoodFilter?: string;
  sceneCategoryFilter?: string;
  assetStatusFilter: 'ALL' | 'active' | 'needs_adjust';
  enabledFilter: 'ALL' | 'true' | 'false';
  usageFilter: 'ALL' | 'unused' | 'used' | 'hot' | 'rejected';
  sortBy:
    | 'default'
    | 'reject_desc'
    | 'usage_desc'
    | 'usage_asc'
    | 'qa_pass_rate_desc'
    | 'qa_pass_rate_asc';
}

export const DEFAULT_VISUAL_ASSET_FILTERS: VisualAssetFilterState = {
  kindFilter: 'ALL',
  ruleSubKindFilter: 'ALL',
  catL1Filter: 'ALL',
  catL2Filter: 'ALL',
  catL3Filter: 'ALL',
  bodyZoneFilter: 'ALL',
  shotScaleFilter: 'ALL',
  genderFilter: 'ALL',
  ageGroupFilter: 'ALL',
  backPoseFilter: 'ALL',
  sceneTypeFilter: 'ALL',
  envVariantFilter: 'ALL',
  lightingTagFilter: 'ALL',
  colorBucketFilter: 'ALL',
  focalLengthFilter: 'ALL',
  productModeFilter: 'ALL',
  posePoolFilter: 'ALL',
  poseCategoryFilter: 'ALL',
  sceneUsageFilter: 'ALL',
  carrierTypeFilter: 'ALL',
  spaceEnvFilter: 'ALL',
  seasonTagFilter: 'ALL',
  aestheticTierFilter: 'ALL',
  categoryDomainFilter: 'ALL',
  presenceModeFilter: 'ALL',
  styleClusterFilter: 'ALL',
  sensorPresetFilter: 'ALL',
  toneKeyFilter: 'ALL',
  collarHoodFilter: 'ALL',
  sceneCategoryFilter: 'ALL',
  assetStatusFilter: 'ALL',
  enabledFilter: 'ALL',
  usageFilter: 'ALL',
  sortBy: 'default',
};

const POSE_ALLOWED_GENDERS = new Set([
  'ALL',
  'male',
  'female',
  'unisex',
  'none',
]);
const PERSONA_ALLOWED_GENDERS = new Set(['ALL', 'male', 'female']);
const POSE_ALLOWED_AGE_GROUPS = new Set([
  'ALL',
  'young_adult',
  'middle_aged',
  'youth',
  'universal',
]);
const PERSONA_ALLOWED_AGE_GROUPS = new Set([
  'ALL',
  'young_adult',
  'middle_aged',
  'youth',
]);

/**
 * 切换视觉资产分类或子规则类型时，彻底清理当前分类不支持的筛选条件。
 */
export function sanitizeVisualAssetFiltersForKind(
  prev: VisualAssetFilterState,
  nextKind: string,
  stats?: Partial<JdVisualAssetStats> | null,
  nextRuleSubKind?: string,
): VisualAssetFilterState {
  const kindFilter = (nextKind || 'ALL').trim() || 'ALL';
  const ruleSubKindFilter =
    kindFilter === 'camera_lighting'
      ? nextRuleSubKind !== undefined
        ? nextRuleSubKind
        : prev.kindFilter === 'camera_lighting'
          ? prev.ruleSubKindFilter
          : 'ALL'
      : 'ALL';

  let catL3Filter = 'ALL';
  if (
    kindFilter === 'ALL' ||
    kindFilter === 'pose_single' ||
    kindFilter === 'env_sheet' ||
    kindFilter === 'color_harmony'
  ) {
    const candidateCat = prev.catL3Filter || 'ALL';
    if (candidateCat !== 'ALL') {
      const validCats =
        kindFilter === 'pose_single'
          ? stats?.poseCategories?.length
            ? stats.poseCategories
            : stats?.categories
          : kindFilter === 'env_sheet'
            ? stats?.envCategories?.length
              ? stats.envCategories
              : stats?.categories
            : kindFilter === 'color_harmony'
              ? stats?.colorCategories?.length
                ? stats.colorCategories
                : stats?.categories
              : stats?.categories;
      catL3Filter =
        validCats && validCats.length > 0 && !validCats.includes(candidateCat)
          ? 'ALL'
          : candidateCat;
    }
  }

  let bodyZoneFilter = 'ALL';
  if (
    kindFilter === 'ALL' ||
    kindFilter === 'pose_single' ||
    kindFilter === 'env_sheet' ||
    kindFilter === 'color_harmony'
  ) {
    bodyZoneFilter = prev.bodyZoneFilter || 'ALL';
  } else if (
    kindFilter === 'camera_lighting' &&
    ruleSubKindFilter !== 'lighting_rule' &&
    stats?.cameraHasBodyZones
  ) {
    bodyZoneFilter = prev.bodyZoneFilter || 'ALL';
  }

  let shotScaleFilter = 'ALL';
  if (kindFilter === 'pose_single') {
    shotScaleFilter = prev.shotScaleFilter || 'ALL';
  } else if (
    kindFilter === 'camera_lighting' &&
    ruleSubKindFilter !== 'lighting_rule' &&
    stats?.cameraHasShotScales
  ) {
    shotScaleFilter = prev.shotScaleFilter || 'ALL';
  }

  let genderFilter = 'ALL';
  if (kindFilter === 'pose_single' || kindFilter === 'scene_recipe') {
    genderFilter = POSE_ALLOWED_GENDERS.has(prev.genderFilter)
      ? prev.genderFilter
      : 'ALL';
  } else if (kindFilter === 'persona_card') {
    genderFilter = PERSONA_ALLOWED_GENDERS.has(prev.genderFilter)
      ? prev.genderFilter
      : 'ALL';
  }

  let ageGroupFilter = 'ALL';
  if (kindFilter === 'pose_single') {
    ageGroupFilter = POSE_ALLOWED_AGE_GROUPS.has(prev.ageGroupFilter)
      ? prev.ageGroupFilter
      : 'ALL';
  } else if (kindFilter === 'persona_card') {
    ageGroupFilter = PERSONA_ALLOWED_AGE_GROUPS.has(prev.ageGroupFilter)
      ? prev.ageGroupFilter
      : 'ALL';
  }

  const backPoseFilter =
    kindFilter === 'pose_single' ? prev.backPoseFilter || 'ALL' : 'ALL';

  let sceneTypeFilter = 'ALL';
  if (kindFilter === 'env_sheet') {
    const candidateScene = prev.sceneTypeFilter || 'ALL';
    if (candidateScene !== 'ALL') {
      const validScenes = stats?.sceneTypes;
      sceneTypeFilter =
        validScenes &&
        validScenes.length > 0 &&
        !validScenes.includes(candidateScene)
          ? 'ALL'
          : candidateScene;
    }
  }

  const envVariantFilter =
    kindFilter === 'env_sheet' ? prev.envVariantFilter || 'ALL' : 'ALL';

  let lightingTagFilter = 'ALL';
  if (kindFilter === 'env_sheet') {
    const candidateTag = prev.lightingTagFilter || 'ALL';
    if (stats) {
      lightingTagFilter =
        stats.envLightingTags?.length &&
        (candidateTag === 'ALL' || stats.envLightingTags.includes(candidateTag))
          ? candidateTag
          : 'ALL';
    } else if (prev.kindFilter === 'env_sheet') {
      lightingTagFilter = candidateTag;
    }
  } else if (
    kindFilter === 'camera_lighting' &&
    ruleSubKindFilter !== 'camera_card'
  ) {
    const candidateTag = prev.lightingTagFilter || 'ALL';
    if (stats) {
      lightingTagFilter =
        stats.ruleLightingTags?.length &&
        (candidateTag === 'ALL' ||
          stats.ruleLightingTags.includes(candidateTag))
          ? candidateTag
          : 'ALL';
    } else if (prev.kindFilter === 'camera_lighting') {
      lightingTagFilter = candidateTag;
    }
  }

  let colorBucketFilter = 'ALL';
  if (kindFilter === 'color_harmony') {
    const candidateBucket = prev.colorBucketFilter || 'ALL';
    if (candidateBucket !== 'ALL') {
      const validBuckets = stats?.colorBuckets;
      colorBucketFilter =
        validBuckets &&
        validBuckets.length > 0 &&
        !validBuckets.includes(candidateBucket)
          ? 'ALL'
          : candidateBucket;
    }
  }

  let focalLengthFilter = 'ALL';
  if (
    kindFilter === 'camera_lighting' &&
    ruleSubKindFilter !== 'lighting_rule'
  ) {
    const candidateFocal = prev.focalLengthFilter || 'ALL';
    if (stats) {
      focalLengthFilter =
        stats.cameraFocalLengths?.length &&
        (candidateFocal === 'ALL' ||
          stats.cameraFocalLengths.includes(candidateFocal))
          ? candidateFocal
          : 'ALL';
    } else if (prev.kindFilter === 'camera_lighting') {
      focalLengthFilter = candidateFocal;
    }
  }

  const productModeFilter =
    kindFilter === 'ALL' || kindFilter === 'env_sheet'
      ? prev.productModeFilter || 'ALL'
      : 'ALL';

  const posePoolFilter =
    kindFilter === 'pose_single' ? prev.posePoolFilter || 'ALL' : 'ALL';
  const poseCategoryFilter =
    kindFilter === 'pose_single' ? prev.poseCategoryFilter || 'ALL' : 'ALL';
  const sceneUsageFilter =
    kindFilter === 'env_sheet' ? prev.sceneUsageFilter || 'ALL' : 'ALL';
  const carrierTypeFilter =
    kindFilter === 'env_sheet' ? prev.carrierTypeFilter || 'ALL' : 'ALL';
  const spaceEnvFilter =
    kindFilter === 'env_sheet' ? prev.spaceEnvFilter || 'ALL' : 'ALL';
  const seasonTagFilter =
    kindFilter === 'env_sheet' || kindFilter === 'scene_recipe'
      ? prev.seasonTagFilter || 'ALL'
      : 'ALL';
  let catL1Filter = 'ALL';
  let catL2Filter = 'ALL';
  if (kindFilter === 'pose_single' || kindFilter === 'env_sheet') {
    const validL1s =
      kindFilter === 'pose_single'
        ? stats?.poseCatL1Options || stats?.catL1Options
        : stats?.envCatL1Options || stats?.catL1Options;
    const validL2Map =
      kindFilter === 'pose_single'
        ? stats?.poseCatL2ByL1 || stats?.catL2ByL1
        : stats?.envCatL2ByL1 || stats?.catL2ByL1;
    const candL1 = prev.catL1Filter || 'ALL';
    if (candL1 !== 'ALL') {
      catL1Filter =
        validL1s && validL1s.length > 0 && !validL1s.includes(candL1)
          ? 'ALL'
          : candL1;
    }
    const candL2 = prev.catL2Filter || 'ALL';
    if (candL2 !== 'ALL') {
      const allowedL2s =
        catL1Filter !== 'ALL'
          ? validL2Map?.[catL1Filter]
          : validL2Map
            ? Array.from(new Set(Object.values(validL2Map).flat()))
            : undefined;
      catL2Filter =
        allowedL2s && allowedL2s.length > 0 && !allowedL2s.includes(candL2)
          ? 'ALL'
          : candL2;
    }
  }

  const aestheticTierFilter =
    kindFilter === 'env_sheet' ? prev.aestheticTierFilter || 'ALL' : 'ALL';
  const categoryDomainFilter =
    kindFilter === 'scene_recipe' ? prev.categoryDomainFilter || 'ALL' : 'ALL';
  const presenceModeFilter =
    kindFilter === 'scene_recipe' ? prev.presenceModeFilter || 'ALL' : 'ALL';
  const styleClusterFilter =
    kindFilter === 'scene_recipe' ? prev.styleClusterFilter || 'ALL' : 'ALL';
  const sensorPresetFilter =
    kindFilter === 'scene_recipe' ? prev.sensorPresetFilter || 'ALL' : 'ALL';
  const toneKeyFilter =
    kindFilter === 'scene_recipe' ? prev.toneKeyFilter || 'ALL' : 'ALL';
  const collarHoodFilter =
    kindFilter === 'scene_recipe' ? prev.collarHoodFilter || 'ALL' : 'ALL';
  const sceneCategoryFilter =
    kindFilter === 'scene_recipe' ? prev.sceneCategoryFilter || 'ALL' : 'ALL';

  const usageFilter =
    kindFilter === 'pose_single' ||
    kindFilter === 'env_sheet' ||
    kindFilter === 'scene_recipe'
      ? prev.usageFilter || 'ALL'
      : 'ALL';
  const sortBy =
    kindFilter === 'pose_single' ||
    kindFilter === 'env_sheet' ||
    kindFilter === 'scene_recipe'
      ? prev.sortBy || 'default'
      : 'default';

  return {
    kindFilter,
    ruleSubKindFilter,
    catL1Filter,
    catL2Filter,
    catL3Filter,
    bodyZoneFilter,
    shotScaleFilter,
    genderFilter,
    ageGroupFilter,
    backPoseFilter,
    sceneTypeFilter,
    envVariantFilter,
    lightingTagFilter,
    colorBucketFilter,
    focalLengthFilter,
    productModeFilter,
    posePoolFilter,
    poseCategoryFilter,
    sceneUsageFilter,
    carrierTypeFilter,
    spaceEnvFilter,
    seasonTagFilter,
    aestheticTierFilter,
    categoryDomainFilter,
    presenceModeFilter,
    styleClusterFilter,
    sensorPresetFilter,
    toneKeyFilter,
    collarHoodFilter,
    sceneCategoryFilter,
    assetStatusFilter: prev.assetStatusFilter || 'ALL',
    enabledFilter: prev.enabledFilter || 'ALL',
    usageFilter,
    sortBy,
  };
}
