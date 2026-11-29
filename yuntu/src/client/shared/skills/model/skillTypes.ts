import { t as currentTranslation } from '@client/shared/i18n';
import { skillDisplayDescription } from '@shared/domain/assistant/skills/skillDisplay';
import extraction from '@client/assets/skill-examples/prompt-extraction.jpg';
import storyboard from '@client/assets/skill-examples/cinematic-storyboard.mp4';
import storyboardReference from '@client/assets/skill-examples/cinematic-storyboard.jpg';
import threeView from '@client/assets/skill-examples/character-three-view.jpg';
import sales from '@client/assets/skill-examples/ugc-product-sales.mp4';
import salesPoster from '@client/assets/skill-examples/ugc-product-sales.jpg';
import productReference from '@client/assets/creative-tools/product-angles.jpg';
import type { AssistantSkill } from '@shared/domain/assistant/skills/types';
import type { TranslationKey, Translator } from '@client/shared/i18n/types';

export interface SkillExampleInput {
  prompt: string;
  referenceImages: string[];
}

/** Bundled examples remain usable after local generation history or signed URLs expire. */
export const BUILTIN_SKILL_PREVIEWS: Record<string, {
  cover: string; poster?: string; fit?: 'contain'; example: SkillExampleInput;
}> = {
  'beike-prompt-extraction': {
    cover: extraction,
    example: { referenceImages: [productReference], prompt: '分析附图，提取主体外观、构图、光线、材质，分别列出可见事实与推测。请给一条横向16:9的完整图片提示词，保留耳机蓝白配色。' },
  },
  'beike-cinematic-storyboard': {
    cover: storyboard, poster: storyboardReference,
    example: { referenceImages: [storyboardReference], prompt: '参考图中的人物与雨后车站，一位成年摄影师拾起旧照片，抬头看向空站台。10秒、16:9，只需一个连续镜头。先给分镜表，再给一条可独立生成的完整视频提示词。' },
  },
  'beike-character-three-view': {
    cover: threeView, fit: 'contain',
    example: { referenceImages: [threeView], prompt: '保留参考图中的同一成年男性：黑发高束、灰黑色层叠布衣、黑色靴子，背负圆形编织斗笠。按写实影视角色定妆摄影质感生成固定 16:9 横版、1×4 等宽四格纯白无缝底设定板，从左到右依次为正面全身、左侧90°全身、背面180°全身与正面头肩脸部特写，头顶与鞋底留安全边距。给一条含负面提示词的可执行完整图片提示词。' },
  },
  'beike-ugc-product-sales': {
    cover: sales, poster: salesPoster,
    example: { referenceImages: [productReference], prompt: '商品为附图的米白与深蓝色头戴式耳机，仅展示外观和佩戴动作，不编造性能参数。面向成年年轻通勤人群，10秒9:16。先给简短口播及镜头安排，再给一条完整视频提示词。' },
  },
};

export type SkillPresentation = 'agent' | 'creation';

export type SkillMainTab = 'all' | 'my' | 'favorite';

export const SKILL_GENRES = ['视频', '图片', '音频', '文本'] as const;
export type SkillOutputGenre = typeof SKILL_GENRES[number];
export const SKILL_GENRE_LABELS = {
  视频: 'assets.video',
  图片: 'assets.image',
  音频: 'assets.audio',
  文本: 'skills.cards.text',
} as const satisfies Record<SkillOutputGenre, TranslationKey>;

export const SKILL_CATEGORIES = [
  '全部',
  '专业影视',
  '营销广告',
  '短剧漫剧',
  '独家画风',
  '独家超创',
  'Skill大赛',
  '创意发散',
  '特效玩法',
  '社媒热点',
  '音乐MV',
  '一镜到底',
  '爆款复刻',
] as const;

export const SKILL_TAG_OPTIONS = SKILL_CATEGORIES.filter((category) => category !== '全部');

const skillCategoryKeys = new Map<string, TranslationKey>([
  ['全部', 'assets.all'],
  ['专业影视', 'skills.cards.film'],
  ['营销广告', 'skills.cards.marketing'],
  ['素材分析', 'skills.cards.analysis'],
  ['人物设定', 'skills.cards.character'],
  ['通用', 'skills.studio.library.general'],
  ['官方视频提示词', 'skills.studio.runtime.officialVideo'],
  ['社区视频提示词', 'skills.studio.runtime.communityVideo'],
  ['📱 手机数码 / 电脑办公', 'skills.studio.workshop.categories.digital_3c'],
  ['💎 珠宝首饰', 'skills.studio.workshop.categories.jewelry_luxury'],
  ['🌐 通用生活买家秀', 'skills.studio.workshop.categories.general'],
  ...SKILL_TAG_OPTIONS.filter(tag => tag !== '专业影视' && tag !== '营销广告')
    .map(tag => [tag, `skills.studio.tags.${tag}`] as const),
]);

const BUILTIN_DISPLAY_KEYS = {
  'beike-prompt-extraction': 'promptExtraction',
  'beike-cinematic-storyboard': 'cinematicStoryboard',
  'beike-character-three-view': 'characterThreeView',
  'beike-ugc-product-sales': 'ugcProductSales',
} as const;

function builtinDisplayKey(skill: AssistantSkill) {
  if (!skill.isBuiltin || !Object.hasOwn(BUILTIN_DISPLAY_KEYS, skill.id)) return;
  return BUILTIN_DISPLAY_KEYS[skill.id as keyof typeof BUILTIN_DISPLAY_KEYS];
}

export function assistantSkillTitle(skill: AssistantSkill, t: Translator = currentTranslation): string {
  const key = builtinDisplayKey(skill);
  return key ? t(`skills.builtin.${key}.title`) : skill.displayName || skill.name;
}

export function assistantSkillDescription(skill: AssistantSkill, t: Translator = currentTranslation): string {
  const key = builtinDisplayKey(skill);
  return key ? t(`skills.builtin.${key}.description`) : skillDisplayDescription(skill);
}

export function skillCategoryLabel(category: string, t: Translator): string {
  const key = skillCategoryKeys.get(category);
  return key ? t(key) : category;
}

export function skillAuthorLabel(author: string, isBuiltin: boolean | undefined, t: Translator): string {
  return !isBuiltin && author === '自定义' ? t('skills.studio.library.customAuthor') : author;
}

export type SkillCategory = typeof SKILL_CATEGORIES[number];

export interface SkillItem {
  id: string;
  runtime?: 'assistant' | 'workshop';
  presentation?: SkillPresentation;
  libraryVersion?: string;
  isOfficial?: boolean;
  isBuiltin?: boolean;
  source?: AssistantSkill['source'];
  title: string;
  description: string;
  models: string;
  category: SkillCategory | string;
  badge?: string;
  coverUrl?: string;
  coverPosterUrl?: string;
  modelIcon?: string;
  example?: SkillExampleInput;
  coverFit?: 'cover' | 'contain';
  showcaseUrls?: string[];
  tags?: string[];
  genres?: SkillOutputGenre[];
  prompt?: string;
  author?: string;
  usageCount?: number;
  favoriteCount?: number;
  files?: Array<{ path: string; content: string }>;
  isFavorite?: boolean;
  defaultVideoModel?: string;
  defaultImageModel?: string;
  promptGuide?: string;
  assetGuide?: string;
  isPublic?: boolean;
  createdAt?: number;
}

export interface SkillDraftData {
  kind?: SkillPresentation;
  title: string;
  description: string;
  genres: SkillOutputGenre[];
  tags: string[];
  defaultVideoModel: string;
  defaultImageModel: string;
  coverUrl: string;
  showcaseUrls: string[];
  promptGuide: string;
  assetGuide: string;
  isPublic: boolean;
}

export const SKILLS_FAVORITES_STORAGE_KEY = 'beike.skills.favorites';

export function loadSkillFavorites(): Set<string> {
  if (typeof window === 'undefined') return new Set();
  try {
    const raw = localStorage.getItem(SKILLS_FAVORITES_STORAGE_KEY);
    if (!raw) return new Set();
    const list = JSON.parse(raw);
    return new Set(Array.isArray(list) ? list : []);
  } catch {
    return new Set();
  }
}

export function saveSkillFavorites(favorites: Set<string>): void {
  if (typeof window === 'undefined') return;
  try {
    localStorage.setItem(SKILLS_FAVORITES_STORAGE_KEY, JSON.stringify(Array.from(favorites)));
  } catch {
    /* 忽略存储异常 */
  }
}
