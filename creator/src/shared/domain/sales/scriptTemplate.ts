/** Product collection and reference script domain types for the ecommerce video workspace. */
type VideoSalesCategory = 'beauty' | 'food' | 'home' | 'fashion' | 'tech' | 'other';

type SalesProductImageView = 'front' | 'back' | 'detail' | 'worn' | 'flat';

const SALES_PRODUCT_IMAGE_VIEWS: readonly SalesProductImageView[] = ['front', 'back', 'detail', 'worn', 'flat'];

function isSalesProductImageView(value: unknown): value is SalesProductImageView {
  return typeof value === 'string' && (SALES_PRODUCT_IMAGE_VIEWS as readonly string[]).includes(value);
}

type SalesScriptStyleCategory =
  | 'street_onetake'
  | 'lifestyle_vlog'
  | 'talking_head'
  | 'detail_proof'
  | 'studio_lookbook'
  | 'home_cozy';

interface SalesScriptTaxonomy {
  categoryId?: string;
  styleId?: string;
  productCategory: VideoSalesCategory;
  subCategory: string;
  styleCategory: SalesScriptStyleCategory;
}

const VALID_PRODUCT_CATEGORIES = new Set<string>(['fashion', 'beauty', 'food', 'home', 'tech', 'other']);
const VALID_STYLE_CATEGORIES = new Set<string>([
  'street_onetake', 'lifestyle_vlog', 'talking_head', 'detail_proof', 'studio_lookbook', 'home_cozy',
]);

function isSalesScriptStyleCategory(v: unknown): v is SalesScriptStyleCategory {
  return typeof v === 'string' && VALID_STYLE_CATEGORIES.has(v);
}

function inferScriptProductCategory(
  explicit: unknown,
  reusableCategories: readonly string[],
  corpus: string,
): VideoSalesCategory {
  if (typeof explicit === 'string' && VALID_PRODUCT_CATEGORIES.has(explicit)) {
    return explicit as VideoSalesCategory;
  }
  for (const cat of reusableCategories) {
    if (VALID_PRODUCT_CATEGORIES.has(cat)) return cat as VideoSalesCategory;
  }
  if (/冲锋衣|开衫|连衣裙|针织|外套|衬衫|裤|裙|穿搭|衣|鞋|包|模特上身/.test(corpus)) return 'fashion';
  if (/护肤|精华|面霜|口红|粉底|面膜|洗发|美妆|彩妆/.test(corpus)) return 'beauty';
  if (/零食|茶|咖啡|饮|奶|食品|冲泡|试吃|口感/.test(corpus)) return 'food';
  if (/数码|手机|耳机|充电|家电|科技|电脑|音箱/.test(corpus)) return 'tech';
  if (/家居|客厅|桌面|收纳|床品|厨房|纸巾|清洁/.test(corpus)) return 'home';
  return 'other';
}

function inferScriptStyleCategory(input: {
  explicit?: unknown;
  oneTake: boolean;
  format: string;
  voiceMode: string;
  spatialType: string;
  corpus: string;
}): SalesScriptStyleCategory {
  if (isSalesScriptStyleCategory(input.explicit)) return input.explicit;
  const text = input.corpus.toLowerCase();
  if (input.format === 'hands' || input.format === 'product' || /微距|细节测评|手部演示|材质实测/.test(text)) {
    return 'detail_proof';
  }
  if (input.spatialType === 'studio' || /影棚|纯底|大片|lookbook/.test(text)) {
    return 'studio_lookbook';
  }
  if ((input.oneTake && input.spatialType === 'outdoor') || /街拍|一镜到底/.test(text)) {
    return 'street_onetake';
  }
  if (/vlog|法式|松弛|度假|回眸/.test(text) || (input.voiceMode === 'none' && input.format === 'presenter')) {
    return 'lifestyle_vlog';
  }
  if (/治愈|居家|温暖|清晨|原木/.test(text) && input.voiceMode !== 'speech') {
    return 'home_cozy';
  }
  if (input.voiceMode === 'speech') {
    return 'talking_head';
  }
  return 'lifestyle_vlog';
}

type SalesScriptFormat = 'presenter' | 'hands' | 'product' | 'mixed';
type SalesScriptVoiceMode = 'speech' | 'voiceover' | 'mixed' | 'none';
type SalesBeatVoiceMode = 'speech' | 'voiceover' | 'none';
type SalesBeatPurpose = 'hook' | 'showcase' | 'proof' | 'usage' | 'closing' | 'other';
export type SalesScriptStatus = 'draft' | 'verified' | 'archived';
type SalesBeatRequiredView = SalesProductImageView | 'any';
type SalesExclusionType = 'product' | 'brand_signage' | 'person_appearance' | 'accessory' | 'copy_claim' | 'scene';

interface SalesBeatVoice {
  mode: SalesBeatVoiceMode;
  speaker: string;
  text: string;
  linePattern: string;
  uncertain: boolean;
}

export interface SalesScriptBeat {
  start: number;
  end: number;
  estimated: boolean;
  previewFrameUrl: string;
  purpose: SalesBeatPurpose;
  shotSize: string;
  camera: string;
  subject: string;
  action: string;
  actionTemplate: string;
  referenceActionRaw: string;
  productVisible?: boolean;
  expression: string;
  scene: string;
  transition: string;
  requiredView: SalesBeatRequiredView;
  voice: SalesBeatVoice;
  subtitle: string;
  shows: string;
  sectionLabel?: string;
  cameraLabel?: string;
  inferred: string[];
}

interface SalesScriptShot {
  start: number;
  end: number;
  estimated: boolean;
  summary: string;
  analysis?: Partial<Record<'style' | 'subject' | 'action' | 'camera' | 'expression', string>>;
  beats: SalesScriptBeat[];
}

interface SalesVisualSpec {
  aspectRatio: '9:16' | '16:9' | '3:4' | '1:1';
  oneTake: boolean;
  styleSummary: string;
  lighting: string;
  cameraFeel: string;
  moodTags: string[];
  pacing: 'fast' | 'medium' | 'slow';
}

interface SalesAssetSlots {
  productViews: SalesProductImageView[];
  persona: {
    required: boolean;
    presence: 'full_presenter' | 'silent_model' | 'hands_only' | 'none';
    anchorsNeeded: Array<'full_body' | 'face' | 'hands'>;
    styleTags: string[];
  };
  scene: {
    spatialType: 'indoor' | 'outdoor' | 'studio';
    categoryTags: string[];
    requiredZones: string[];
  };
  audio: {
    voiceMode: SalesBeatVoiceMode;
    targetCps: number;
    voiceTags: string[];
    bgmRequired: boolean;
    bgmMoodTags: string[];
    bgmBpmRange?: [number, number];
  };
}

interface SalesSourceExclusion {
  type: SalesExclusionType;
  term: string;
  replacementRule: string;
}

export interface SalesScriptDomain {
  title: string;
  durationSec: number;
  format: SalesScriptFormat;
  voiceMode: SalesScriptVoiceMode;
  audioAvailable: boolean;
  sampleTimesSec?: number[];
  overview: string;
  taxonomy: SalesScriptTaxonomy;
  visualSpec: SalesVisualSpec;
  structure: { hook: string; showcase: string; proof: string; closing: string };
  assetSlots: SalesAssetSlots;
  shots: SalesScriptShot[];
  sourceExclusions: SalesSourceExclusion[];
  reusable: {
    categories: string[];
    requiredViews: string[];
    requirements: string[];
    replaceable: string[];
    nonTransferable: string[];
  };
  review: string[];
}

const asRecord = (v: unknown): Record<string, unknown> =>
  v && typeof v === 'object' && !Array.isArray(v) ? (v as Record<string, unknown>) : {};
const asText = (v: unknown, fallback = ''): string => (typeof v === 'string' ? v.trim() : fallback);
const asNum = (v: unknown, fallback = 0): number =>
  typeof v === 'number' && Number.isFinite(v) ? Math.round(v * 10) / 10 : fallback;
const asList = (v: unknown): string[] =>
  Array.isArray(v) ? v.filter((item): item is string => typeof item === 'string' && Boolean(item.trim())).map((s) => s.trim()) : [];

function pickEnum<T extends string>(v: unknown, allowed: readonly T[], fallback: T): T {
  return typeof v === 'string' && (allowed as readonly string[]).includes(v) ? (v as T) : fallback;
}

export function normalizeScriptTemplate(input: unknown): SalesScriptDomain | null {
  const raw = asRecord(input);
  const rawShots = Array.isArray(raw.shots) ? raw.shots : [];
  if (!rawShots.length) return null;
  const format = pickEnum(raw.format, ['presenter', 'hands', 'product', 'mixed'] as const, 'presenter');
  const silent = raw.audioAvailable === false;
  const voiceMode = silent ? 'none' : pickEnum(raw.voiceMode, ['speech', 'voiceover', 'mixed', 'none'] as const, 'speech');
  const shots: SalesScriptShot[] = [];
  for (const rawShot of rawShots) {
    const s = asRecord(rawShot);
    const rawBeats = Array.isArray(s.beats) ? s.beats : [];
    const beats: SalesScriptBeat[] = rawBeats.map((rawBeat) => {
      const b = asRecord(rawBeat);
      const actionRaw = asText(b.action);
      const templateRaw = asText(b.actionTemplate);
      const actionTemplate = templateRaw || actionRaw;
      const action = actionRaw || templateRaw;
      const vObj = silent ? {} : asRecord(b.voice);
      const rawText = asText(vObj.text);
      return {
        start: asNum(b.start, asNum(s.start, 0)),
        end: asNum(b.end, asNum(s.end, 0)),
        estimated: Boolean(b.estimated),
        previewFrameUrl: asText(b.previewFrameUrl),
        purpose: pickEnum(b.purpose, ['hook', 'showcase', 'proof', 'usage', 'closing', 'other'] as const, 'showcase'),
        shotSize: asText(b.shotSize, '中景') || '中景',
        camera: asText(b.camera),
        subject: asText(b.subject),
        action,
        actionTemplate,
        referenceActionRaw: asText(b.referenceActionRaw) || actionRaw,
        ...(typeof b.productVisible === 'boolean' ? { productVisible: b.productVisible } : {}),
        expression: asText(b.expression),
        scene: asText(b.scene),
        transition: asText(b.transition),
        requiredView: pickEnum(b.requiredView, ['front', 'back', 'detail', 'worn', 'flat', 'any'] as const, 'any'),
        voice: {
          mode: pickEnum(vObj.mode, ['speech', 'voiceover', 'none'] as const, voiceMode === 'voiceover' ? 'voiceover' : voiceMode === 'speech' ? 'speech' : 'none'),
          speaker: asText(vObj.speaker),
          text: rawText,
          linePattern: asText(vObj.linePattern) || (rawText ? '沿用原段台词节奏改写当前商品买点' : ''),
          uncertain: Boolean(vObj.uncertain),
        },
        subtitle: asText(b.subtitle),
        shows: asText(b.shows),
        ...(asText(b.sectionLabel) ? { sectionLabel: asText(b.sectionLabel) } : {}),
        ...(asText(b.cameraLabel) ? { cameraLabel: asText(b.cameraLabel) } : {}),
        inferred: asList(b.inferred),
      };
    });
    if (!beats.length) continue;
    const analysis = asRecord(s.analysis);
    shots.push({
      start: asNum(s.start, beats[0].start),
      end: asNum(s.end, beats[beats.length - 1].end),
      estimated: Boolean(s.estimated),
      summary: asText(s.summary),
      ...(s.analysis ? { analysis: {
        style: asText(analysis.style), subject: asText(analysis.subject), action: asText(analysis.action),
        camera: asText(analysis.camera), expression: asText(analysis.expression),
      } } : {}),
      beats,
    });
  }
  if (!shots.length) return null;
  const maxEnd = shots[shots.length - 1].end;
  const durationSec = asNum(raw.durationSec, maxEnd) || maxEnd;
  const vis = asRecord(raw.visualSpec);
  const inferredOneTake = shots.length === 1 && shots[0].beats.length > 1;
  const reusable = asRecord(raw.reusable);
  const slots = asRecord(raw.assetSlots);
  const slotViews = asList(slots.productViews).filter(isSalesProductImageView);
  const beatViews = shots.flatMap((sh) => sh.beats.map((b) => b.requiredView)).filter(isSalesProductImageView);
  const reusableViews = asList(reusable.requiredViews).filter(isSalesProductImageView);
  const productViews = [...new Set([...slotViews, ...beatViews, ...reusableViews])];
  const pSlot = asRecord(slots.persona);
  const defaultPresence = format === 'product' ? 'none' : format === 'hands' ? 'hands_only' : voiceMode === 'speech' ? 'full_presenter' : 'silent_model';
  const presence = pickEnum(pSlot.presence, ['full_presenter', 'silent_model', 'hands_only', 'none'] as const, defaultPresence);
  const personaRequired = typeof pSlot.required === 'boolean' ? pSlot.required : presence !== 'none';
  const rawAnchors = asList(pSlot.anchorsNeeded).filter((x): x is 'full_body' | 'face' | 'hands' => ['full_body', 'face', 'hands'].includes(x));
  const anchorsNeeded: Array<'full_body' | 'face' | 'hands'> = rawAnchors.length
    ? rawAnchors
    : presence === 'hands_only' ? ['hands'] : presence === 'none' ? [] : ['full_body', 'face'];
  const scSlot = asRecord(slots.scene);
  const auSlot = asRecord(slots.audio);
  const nonTransferable = asList(reusable.nonTransferable);
  const rawExclusions = Array.isArray(raw.sourceExclusions) ? raw.sourceExclusions : [];
  const sourceExclusions: SalesSourceExclusion[] = rawExclusions
    .map((item) => {
      const ex = asRecord(item);
      const term = asText(ex.term);
      if (!term) return null;
      return {
        type: pickEnum(ex.type, ['product', 'brand_signage', 'person_appearance', 'accessory', 'copy_claim', 'scene'] as const, 'copy_claim'),
        term,
        replacementRule: asText(ex.replacementRule, '迁移新商品时剔除或替换为当前资产'),
      };
    })
    .filter((item): item is SalesSourceExclusion => Boolean(item));
  if (!sourceExclusions.length && nonTransferable.length) {
    for (const term of nonTransferable) {
      sourceExclusions.push({ type: 'product', term, replacementRule: '原片专属元素，生成新商品时剔除' });
    }
  }
  const struct = asRecord(raw.structure);
  const tax = asRecord(raw.taxonomy);
  const styleSummaryText = asText(vis.styleSummary);
  const oneTakeVal = typeof vis.oneTake === 'boolean' ? vis.oneTake : inferredOneTake;
  const spatialVal = pickEnum(scSlot.spatialType, ['indoor', 'outdoor', 'studio'] as const, 'indoor');
  const reusableCats = asList(reusable.categories);
  const corpus = [asText(raw.title), asText(raw.overview), styleSummaryText, ...asList(vis.moodTags)].join(' ');
  const productCategory = inferScriptProductCategory(tax.productCategory, reusableCats, corpus);
  const styleCategory = inferScriptStyleCategory({
    explicit: tax.styleCategory,
    oneTake: oneTakeVal,
    format,
    voiceMode,
    spatialType: spatialVal,
    corpus,
  });
  const mergedCategories = reusableCats.includes(productCategory) ? reusableCats : [productCategory, ...reusableCats];
  return {
    title: asText(raw.title, '未命名参考脚本') || '未命名参考脚本',
    durationSec,
    format,
    voiceMode,
    ...(Array.isArray(raw.sampleTimesSec) ? { sampleTimesSec: raw.sampleTimesSec.filter((s): s is number => typeof s === 'number' && Number.isFinite(s) && s >= 0).slice(0, 24) } : {}),
    audioAvailable: !silent,
    overview: asText(raw.overview),
    taxonomy: {
      categoryId: asText(tax.categoryId),
      styleId: asText(tax.styleId),
      productCategory,
      subCategory: asText(tax.subCategory).slice(0, 40),
      styleCategory,
    },
    visualSpec: {
      aspectRatio: pickEnum(vis.aspectRatio, ['9:16', '16:9', '3:4', '1:1'] as const, '9:16'),
      oneTake: typeof vis.oneTake === 'boolean' ? vis.oneTake : inferredOneTake,
      styleSummary: styleSummaryText,
      lighting: asText(vis.lighting),
      cameraFeel: asText(vis.cameraFeel),
      moodTags: asList(vis.moodTags),
      pacing: pickEnum(vis.pacing, ['fast', 'medium', 'slow'] as const, 'medium'),
    },
    structure: {
      hook: asText(struct.hook),
      showcase: asText(struct.showcase),
      proof: asText(struct.proof),
      closing: asText(struct.closing),
    },
    assetSlots: {
      productViews,
      persona: { required: personaRequired, presence, anchorsNeeded, styleTags: asList(pSlot.styleTags) },
      scene: {
        spatialType: pickEnum(scSlot.spatialType, ['indoor', 'outdoor', 'studio'] as const, 'indoor'),
        categoryTags: asList(scSlot.categoryTags),
        requiredZones: asList(scSlot.requiredZones),
      },
      audio: {
        voiceMode: pickEnum(auSlot.voiceMode, ['speech', 'voiceover', 'none'] as const, voiceMode === 'voiceover' ? 'voiceover' : voiceMode === 'speech' ? 'speech' : 'none'),
        targetCps: asNum(auSlot.targetCps, voiceMode === 'none' ? 0 : 3.8),
        voiceTags: asList(auSlot.voiceTags),
        bgmRequired: typeof auSlot.bgmRequired === 'boolean' ? auSlot.bgmRequired : true,
        bgmMoodTags: asList(auSlot.bgmMoodTags),
      },
    },
    shots: shots.map((shot) => ({
      ...shot,
      beats: shot.beats.map((beat) => ({ ...beat, action: beat.actionTemplate || beat.action })),
    })),
    sourceExclusions,
    reusable: {
      categories: mergedCategories,
      requiredViews: productViews,
      requirements: asList(reusable.requirements),
      replaceable: asList(reusable.replaceable),
      nonTransferable,
    },
    review: asList(raw.review),
  };
}
