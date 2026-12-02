import { t as currentTranslation } from '@client/shared/i18n';
import { skillDisplayDescription } from '@shared/domain/assistant/skills/skillDisplay';
import threeView from '@client/assets/skill-examples/character-three-view.jpg';
import itemMultiview from '@client/assets/skill-examples/item-multiview.jpg';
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
  'beike-character-three-view': {
    cover: threeView, fit: 'contain',
    example: { referenceImages: [threeView], prompt: '保留参考图中的同一成年男性：黑发高束、灰黑色层叠布衣、黑色靴子，背负圆形编织斗笠。按写实影视角色定妆摄影质感生成固定 16:9 横版、1×4 等宽四格纯白无缝底设定板，从左到右依次为正面全身、左侧90°全身、背面180°全身与正面头肩脸部特写，头顶与鞋底留安全边距。给一条含负面提示词的可执行完整图片提示词。' },
  },
  'beike-item-multiview': {
    cover: itemMultiview, fit: 'contain',
    example: { referenceImages: [itemMultiview], prompt: '基于参考图中的黄黑条纹珊瑚绒小蜜蜂宠物马甲，剥离杂乱背景与模特，还原饱满自然的 3D 隐形支撑净身立体单品；生成固定 16:9 横版纯白底（#FFFFFF）商业多视图展板（全图所有标题与短标签统一使用不加粗常规细宋体并直接排印在纯白背景上，严禁灰色胶囊底框）：上区 58% 为「服装三视图」（正面、侧面、背面），下区 42% 左组「饰品细节」（触角细节、翅膀细节、领口包边）配右组「面料纹理」（翅膀连接、面料纹理）圆角微距框。给一条含负面提示词的可执行完整图片提示词。' },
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
  ['商品设定', 'skills.cards.product'],
  ['通用', 'skills.studio.library.general'],
  ['📱 手机数码 / 电脑办公', 'skills.studio.workshop.categories.digital_3c'],
  ['💎 珠宝首饰', 'skills.studio.workshop.categories.jewelry_luxury'],
  ['🌐 通用生活买家秀', 'skills.studio.workshop.categories.general'],
  ...SKILL_TAG_OPTIONS.filter(tag => tag !== '专业影视' && tag !== '营销广告')
    .map(tag => [tag, `skills.studio.tags.${tag}`] as const),
]);

export function assistantSkillTitle(skill: AssistantSkill, t: Translator = currentTranslation): string {
  if (skill.isBuiltin && skill.id === 'beike-character-three-view') {
    return t('skills.builtin.characterThreeView.title');
  }
  if (skill.isBuiltin && skill.id === 'beike-item-multiview') {
    return t('skills.builtin.itemMultiview.title');
  }
  return skill.displayName || skill.name;
}

export function assistantSkillDescription(skill: AssistantSkill, t: Translator = currentTranslation): string {
  if (skill.isBuiltin && skill.id === 'beike-character-three-view') {
    return t('skills.builtin.characterThreeView.description');
  }
  if (skill.isBuiltin && skill.id === 'beike-item-multiview') {
    return t('skills.builtin.itemMultiview.description');
  }
  return skillDisplayDescription(skill);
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
