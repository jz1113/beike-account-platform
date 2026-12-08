import type { JdVisualAssetItem } from '@/services/manage/types';

export const DEFAULT_LOCAL_ASSET_DIR = '/Volumes/H/种草图文资产库';

export const KIND_LABEL_MAP: Record<string, { label: string; color: string }> =
  {
    pose_single: { label: '动作线稿', color: 'blue' },
    env_sheet: { label: '实景空镜组', color: 'green' },
    color_harmony: { label: '穿搭色卡', color: 'purple' },
    persona_card: { label: '素人骨相卡', color: 'cyan' },
    camera_card: { label: '机位规则', color: 'gold' },
    lighting_rule: { label: '光影规则', color: 'orange' },
  };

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
  { label: '人物实景', value: 'human' },
  { label: '静物微景', value: 'still' },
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

export type VisualUsageFilterValue = 'ALL' | 'unused' | 'used' | 'hot';

export const USAGE_FILTER_OPTIONS: Array<{
  label: string;
  value: VisualUsageFilterValue;
}> = [
  { label: '全部使用', value: 'ALL' },
  { label: '零使用（闲置）', value: 'unused' },
  { label: '已使用', value: 'used' },
  { label: '高频复用', value: 'hot' },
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
  sceneUsage: string;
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
