import type { JdVisualAssetItem } from '@/services/manage/types';

export const DEFAULT_LOCAL_ASSET_DIR = '/Volumes/H/种草摄影剧本库';

export const KIND_LABEL_MAP: Record<string, { label: string; color: string }> =
  {
    pose_single: { label: '动作线稿', color: 'blue' },
    env_sheet: { label: '实景空镜组', color: 'green' },
    color_harmony: { label: '穿搭色卡', color: 'purple' },
    persona_card: { label: '素人骨相卡', color: 'cyan' },
    camera_card: { label: '机位规则', color: 'gold' },
    lighting_rule: { label: '光影规则', color: 'orange' },
    scene_recipe: { label: '摄影剧本库', color: 'magenta' },
  };

export const RECIPE_DOMAIN_LABEL_MAP: Record<string, string> = {
  apparel_outerwear: '外套/羽绒服',
  apparel_tops: '上装/卫衣',
  apparel_bottoms: '裤装/裙装',
  footwear: '鞋靴',
  bags_accessories: '箱包配饰',
  electronics_3c: '3C数码',
  home_living: '家居日用',
  beauty: '美妆个护',
};

export const RECIPE_DOMAIN_OPTIONS = [
  { label: '全部品类域', value: 'ALL' },
  ...Object.entries(RECIPE_DOMAIN_LABEL_MAP).map(([value, label]) => ({
    label,
    value,
  })),
];

export const RECIPE_SENSOR_PRESET_LABEL_MAP: Record<
  string,
  { label: string; color: string }
> = {
  iphone_overcast: { label: 'iPhone 阴天自然', color: 'blue' },
  sunset_portra: { label: '落日 Portra 微暖', color: 'orange' },
  clean_fuji: { label: '清透富士感', color: 'cyan' },
  cool_ccd: { label: '冷调 CCD 微颗粒', color: 'geekblue' },
};

export const RECIPE_SENSOR_PRESET_OPTIONS = [
  { label: '全部传感器预设', value: 'ALL' },
  ...Object.entries(RECIPE_SENSOR_PRESET_LABEL_MAP).map(([value, meta]) => ({
    label: meta.label,
    value,
  })),
];

export const RECIPE_TONE_KEY_LABEL_MAP: Record<
  string,
  { label: string; color: string; swatch: string }
> = {
  high_key_bright: { label: '高调通透', color: 'cyan', swatch: '#e0f2fe' },
  warm_vivid: { label: '暖调实色', color: 'orange', swatch: '#ffedd5' },
  cool_clean: { label: '清冷空气感', color: 'geekblue', swatch: '#dbeafe' },
  punchy_flash: { label: '夜景直闪', color: 'purple', swatch: '#f3e8ff' },
  soft_overcast: { label: '自然柔和', color: 'blue', swatch: '#f1f5f9' },
};

const RECIPE_TONE_KEY_ALIAS_MAP: Record<string, string> = {
  warm_earthy: 'warm_vivid',
  cool_crisp: 'cool_clean',
  neutral_daily: 'soft_overcast',
};

export function resolveRecipeToneMeta(rawToneKey?: string): {
  key: string;
  label: string;
  color: string;
  swatch: string;
} {
  const low = (rawToneKey || '').trim().toLowerCase();
  const canonical = RECIPE_TONE_KEY_ALIAS_MAP[low] || low || 'soft_overcast';
  const hit = RECIPE_TONE_KEY_LABEL_MAP[canonical];
  if (hit) {
    return { key: canonical, ...hit };
  }
  return {
    key: canonical,
    label: rawToneKey || '自然柔和',
    color: 'blue',
    swatch: '#f1f5f9',
  };
}

export const RECIPE_SEASON_LABEL_MAP: Record<
  string,
  { label: string; color: string }
> = {
  winter: { label: '冬季', color: 'geekblue' },
  spring_autumn: { label: '春秋', color: 'cyan' },
  summer: { label: '夏季', color: 'gold' },
  all_season: { label: '四季通用', color: 'default' },
};

const RECIPE_SEASON_ALIAS_MAP: Record<string, string> = {
  冬季: 'winter',
  autumn_winter: 'winter',
  春秋: 'spring_autumn',
  夏季: 'summer',
  spring_summer: 'summer',
  四季通用: 'all_season',
};

export function resolveRecipeSeasonMeta(rawSeason?: string): {
  key: string;
  label: string;
  color: string;
} {
  const low = (rawSeason || '').trim().toLowerCase();
  const canonical =
    RECIPE_SEASON_ALIAS_MAP[low] ||
    RECIPE_SEASON_ALIAS_MAP[rawSeason || ''] ||
    low ||
    'all_season';
  const hit = RECIPE_SEASON_LABEL_MAP[canonical];
  if (hit) {
    return { key: canonical, ...hit };
  }
  return { key: canonical, label: rawSeason || '四季通用', color: 'default' };
}

export const RECIPE_SEASON_OPTIONS = [
  { label: '全部季节', value: 'ALL' },
  { label: '冬季', value: 'winter' },
  { label: '春秋', value: 'spring_autumn' },
  { label: '夏季', value: 'summer' },
  { label: '四季通用', value: 'all_season' },
];

export const RECIPE_SCENE_CATEGORY_PRESETS = [
  '纯色背景',
  '街道',
  '咖啡馆',
  '停车场',
  '商场店铺',
  '水边',
  '红墙古建',
  '看台',
  '公园',
  '室内家居',
  '商品平铺',
  '车内',
];

export const RECIPE_TONE_KEY_OPTIONS = [
  { label: '全部原片影调', value: 'ALL' },
  ...Object.entries(RECIPE_TONE_KEY_LABEL_MAP).map(([value, meta]) => ({
    label: meta.label,
    value,
  })),
];

export const RECIPE_PRESENCE_MODE_OPTIONS = [
  { label: '有人/无人全部', value: 'ALL' },
  { label: '有人（真人出镜）', value: 'with_person' },
  { label: '无人（纯商品静物）', value: 'no_person' },
];

export const RECIPE_COLLAR_HOOD_OPTIONS = [
  { label: '全部领帽要求', value: 'ALL' },
  { label: '通用无限制', value: 'none' },
  { label: '需连帽款', value: 'hooded' },
  { label: '需大毛领', value: 'fur_collar' },
];

export const SLOT_SHORT_MAP: Record<string, string> = {
  FULL_BODY: '全身穿搭',
  HALF_BODY: '半身特写',
  DYNAMIC_SEATED: '动态/坐姿',
  DETAIL_POV: '局部/微距',
  ENV_CLEAN: '纯净空镜',
};

export const POSE_POOL_LABEL_MAP: Record<
  string,
  { label: string; color: string }
> = {
  WEAR_FULL: { label: '全身穿搭池', color: 'blue' },
  WEAR_UPPER: { label: '上装半身池', color: 'cyan' },
  WEAR_FOOT: { label: '穿戴看鞋池', color: 'geekblue' },
  STILL_PAIR: { label: '静物鞋履摆拍', color: 'purple' },
  STILL_ITEM: { label: '静物器物摆拍', color: 'gold' },
};

export const POSE_POOL_OPTIONS = [
  { label: '全部动作池', value: 'ALL' },
  { label: '全身穿搭池', value: 'WEAR_FULL' },
  { label: '上装半身池', value: 'WEAR_UPPER' },
  { label: '穿戴看鞋池', value: 'WEAR_FOOT' },
  { label: '静物鞋履摆拍', value: 'STILL_PAIR' },
  { label: '静物器物摆拍', value: 'STILL_ITEM' },
];

export const POSE_CATEGORY_LABEL_MAP: Record<
  string,
  { label: string; color: string }
> = {
  human_full: { label: '人物全身', color: 'blue' },
  human_seated: { label: '人物坐姿', color: 'geekblue' },
  human_upper: { label: '人物上半身', color: 'cyan' },
  footwear_legs: { label: '人物下半身', color: 'purple' },
  detail_closeup: { label: '细节展示', color: 'magenta' },
  still_layout: { label: '静物平铺', color: 'gold' },
  handheld_closeup: { label: '手部特写', color: 'orange' },
  floor_layout: { label: '地面落地', color: 'volcano' },
};

export const POSE_CATEGORY_OPTIONS = [
  { label: '全部动作分类', value: 'ALL' },
  { label: '人物全身', value: 'human_full' },
  { label: '人物坐姿', value: 'human_seated' },
  { label: '人物上半身', value: 'human_upper' },
  { label: '人物下半身', value: 'footwear_legs' },
  { label: '细节展示', value: 'detail_closeup' },
  { label: '静物平铺', value: 'still_layout' },
  { label: '手部特写', value: 'handheld_closeup' },
  { label: '地面落地', value: 'floor_layout' },
];

export const SCENE_CARRIER_LABEL_MAP: Record<
  string,
  { label: string; color: string }
> = {
  human_space: { label: '人物空间', color: 'blue' },
  tabletop: { label: '桌面台面', color: 'gold' },
  handheld_bg: { label: '手持近景', color: 'orange' },
  floor_surface: { label: '地面落地', color: 'purple' },
};

export const SCENE_CARRIER_OPTIONS = [
  { label: '全部载体', value: 'ALL' },
  { label: '人物空间', value: 'human_space' },
  { label: '桌面台面', value: 'tabletop' },
  { label: '手持近景', value: 'handheld_bg' },
  { label: '地面落地', value: 'floor_surface' },
];

export const CLEAN_POSE_GENDER_OPTIONS = [
  { label: '全部性别', value: 'ALL' },
  { label: '男模特', value: 'male' },
  { label: '女模特', value: 'female' },
  { label: '静物无性别', value: 'none' },
];

export const COLOR_MODE_OPTIONS = [
  { label: '全部形态', value: 'ALL' },
  { label: '穿戴穿搭', value: 'wearable' },
  { label: '静物器物', value: 'object' },
];

export const SCENE_USAGE_OPTIONS = [
  { label: '全部用途', value: 'ALL' },
  { label: '适合穿搭', value: 'human' },
  { label: '静物摆拍', value: 'still' },
];

export const AESTHETIC_TIER_OPTIONS = [
  { label: '全部美学级', value: 'ALL' },
  { label: 'S 级精选', value: 'S' },
  { label: 'A 级优质', value: 'A' },
  { label: 'B 级基础', value: 'B' },
];

export const SPACE_ENV_OPTIONS = [
  { label: '全部空间', value: 'ALL' },
  { label: '室外实景', value: 'outdoor' },
  { label: '室内实景', value: 'indoor' },
];

export const SEASON_TAG_OPTIONS = [
  { label: '全部季节温感', value: 'ALL' },
  { label: '四季通用', value: 'all_season' },
  { label: '秋冬冷感', value: 'autumn_winter' },
  { label: '春夏绿意', value: 'spring_summer' },
];

export type UnifiedAssetStatusValue =
  | 'ALL'
  | 'enabled'
  | 'needs_adjust'
  | 'disabled';

export const UNIFIED_STATUS_OPTIONS: Array<{
  label: string;
  value: UnifiedAssetStatusValue;
}> = [
  { label: '全部状态', value: 'ALL' },
  { label: '启用中', value: 'enabled' },
  { label: '待调整池', value: 'needs_adjust' },
  { label: '已停用', value: 'disabled' },
];

export type VisualUsageFilterValue =
  | 'ALL'
  | 'unused'
  | 'used'
  | 'hot'
  | 'rejected';

export const USAGE_FILTER_OPTIONS: Array<{
  label: string;
  value: VisualUsageFilterValue;
}> = [
  { label: '全部使用', value: 'ALL' },
  { label: '零使用（闲置）', value: 'unused' },
  { label: '已使用', value: 'used' },
  { label: '高频复用', value: 'hot' },
  { label: '有驳回记录', value: 'rejected' },
];

export type VisualAssetSortValue =
  | 'default'
  | 'reject_desc'
  | 'usage_desc'
  | 'usage_asc'
  | 'qa_pass_rate_desc'
  | 'qa_pass_rate_asc';

export const VISUAL_ASSET_SORT_OPTIONS: Array<{
  label: string;
  value: VisualAssetSortValue;
}> = [
  { label: '默认排序', value: 'default' },
  { label: 'QA过审率高优先', value: 'qa_pass_rate_desc' },
  { label: 'QA过审率低优先', value: 'qa_pass_rate_asc' },
  { label: '驳回最多优先', value: 'reject_desc' },
  { label: '使用最多优先', value: 'usage_desc' },
  { label: '使用最少优先', value: 'usage_asc' },
];

export interface EnvSceneGroupEntry {
  entryType: 'env_group';
  key: string;
  sceneGroupId: string;
  views: JdVisualAssetItem[];
}

export interface SingleVisualAssetEntry {
  entryType: 'single';
  key: string;
  item: JdVisualAssetItem;
}

export type VisualAssetDisplayEntry =
  | EnvSceneGroupEntry
  | SingleVisualAssetEntry;

export interface EditTagModalState {
  mode: 'pose' | 'env_group';
  id?: number;
  sceneGroupId?: string;
  title: string;
  posePool: string;
  poseCategory: string;
  sceneUsage: string;
  carrierType: string;
  spaceEnv: string;
  seasonTag: string;
  assetStatus: string;
  adjustNote: string;
  saving: boolean;
}

export interface PersonaModalData {
  title: string;
  genderLabel?: string;
  ageLabel?: string;
  hair?: string;
  faceBone?: string;
  skinTexture?: string;
  vibeKeywords?: string | string[];
  promptOnly?: boolean;
  multiviewPromptCn?: string;
  multiviewPromptFile?: string;
  distilledAppearanceCn?: string;
  expressionManagement?: string;
  microActionRules?: string;
}

export function stripCategoryTitlePrefix(
  title: string,
  catL3?: string,
): string {
  const cleanTitle = title.trim();
  const cat = (catL3 || '').trim();
  if (cat && cleanTitle.startsWith(cat)) {
    const rest = cleanTitle
      .slice(cat.length)
      .replace(/^[\s·•\-—/｜|]+/, '')
      .trim();
    if (rest) return rest;
  }
  const idx = cleanTitle.indexOf('·');
  if (idx > 0 && idx <= 8) {
    const rest = cleanTitle.slice(idx + 1).trim();
    if (rest) return rest;
  }
  return cleanTitle;
}

export function formatSeasonTagLabel(seasonTag?: string): {
  label: string;
  color: string;
} {
  const s = (seasonTag || '').trim().toLowerCase();
  if (s === 'autumn_winter') return { label: '秋冬冷感', color: 'orange' };
  if (s === 'spring_summer') return { label: '春夏绿意', color: 'green' };
  return { label: '四季通用', color: 'geekblue' };
}

export function buildAssetVersionedUrl(item: JdVisualAssetItem): string {
  const raw = (item.fileUrl || '').trim();
  if (!raw) return '';
  return item.updatedAt
    ? `${raw}${raw.includes('?') ? '&' : '?'}v=${item.updatedAt}`
    : raw;
}

export function stripEnvViewSuffix(title: string): string {
  return title
    .replace(
      /[·•\-—|/]*\s*[（(]?\s*(?:第\s*)?(?:视角|机位)\s*\d+(?:\s*\/\s*\d+)?\s*[）)]?\s*$/i,
      '',
    )
    .replace(/[·•\-—|/]*\s*V\d+\s*$/i, '')
    .replace(/[·•\-—|/]+$/g, '')
    .trim();
}

export function parseViewIndexNumber(
  item: JdVisualAssetItem,
  rawViewIdx: string,
): number {
  if (typeof item.viewIndex === 'number' && item.viewIndex > 0) {
    return item.viewIndex;
  }
  const m = rawViewIdx.match(/(\d+)/);
  return m ? Number(m[1]) : 1;
}

export function resolvePoseCategory(
  item: Partial<
    Pick<
      JdVisualAssetItem,
      | 'poseCategory'
      | 'posePool'
      | 'shotScale'
      | 'slot'
      | 'bodyZone'
      | 'productMode'
      | 'metaJson'
    >
  >,
): string {
  const raw = (item.poseCategory || '').trim().toLowerCase();
  if (raw && POSE_CATEGORY_LABEL_MAP[raw]) return raw;
  if (item.metaJson) {
    try {
      const meta = JSON.parse(item.metaJson) as Record<string, unknown>;
      const metaCat = String(meta.pose_category || '')
        .trim()
        .toLowerCase();
      if (metaCat && POSE_CATEGORY_LABEL_MAP[metaCat]) return metaCat;
      if (meta.placement === 'floor_stand') return 'floor_layout';
      if (
        meta.requires_seating === true ||
        item.shotScale === 'SEATED_FULL' ||
        item.slot === 'DYNAMIC_SEATED'
      ) {
        return 'human_seated';
      }
    } catch {
      // 忽略异常 metaJson
    }
  }
  const pool = (item.posePool || '').trim().toUpperCase();
  if (
    item.productMode === 'object' ||
    item.bodyZone === 'object' ||
    pool === 'STILL_PAIR' ||
    pool === 'STILL_ITEM'
  ) {
    return 'still_layout';
  }
  if (item.shotScale === 'SEATED_FULL' || item.slot === 'DYNAMIC_SEATED') {
    return 'human_seated';
  }
  if (
    pool === 'WEAR_FOOT' ||
    item.bodyZone === 'footwear' ||
    item.shotScale === 'LOW_ANGLE_SHOE'
  ) {
    return 'footwear_legs';
  }
  if (item.shotScale === 'MACRO_DETAIL') {
    return 'detail_closeup';
  }
  if (pool === 'WEAR_UPPER' || item.slot === 'HALF_BODY') {
    return 'human_upper';
  }
  return 'human_full';
}

export function resolveSceneCarrierType(
  item: Partial<
    Pick<
      JdVisualAssetItem,
      'carrierType' | 'sceneUsage' | 'productMode' | 'metaJson'
    >
  >,
): string {
  const raw = (item.carrierType || '').trim().toLowerCase();
  if (raw && SCENE_CARRIER_LABEL_MAP[raw]) return raw;
  if (item.metaJson) {
    try {
      const meta = JSON.parse(item.metaJson) as Record<string, unknown>;
      const metaCar = String(meta.carrier_type || '')
        .trim()
        .toLowerCase();
      if (metaCar && SCENE_CARRIER_LABEL_MAP[metaCar]) return metaCar;
      if (meta.placement === 'floor_stand') return 'floor_surface';
    } catch {
      // 忽略异常 metaJson
    }
  }
  if (item.sceneUsage === 'still' || item.productMode === 'object') {
    return 'tabletop';
  }
  return 'human_space';
}
