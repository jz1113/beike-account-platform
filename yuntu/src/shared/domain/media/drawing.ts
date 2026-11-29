/**
 * AI 种草生图模型与参数适配引擎
 */

import { IMAGE_GEN_MODELS } from '@shared/domain/model-registry/modelRegistry';

export { IMAGE_GEN_MODELS };

export { normalizeImageUrlToStandardJpg, normalizeImageSource } from './imageUrls';

/**
 * 比例与真实超清像素分辨率对应表 (确保全通道直通 4K/2K 对应长宽比)
 */
const RATIO_TO_RESOLUTION_MAP: Record<string, string> = {
  '3:4': '3072x4096',
  '4:3': '4096x3072',
  '9:16': '2160x3840',
  '16:9': '3840x2160',
  '1:1': '3072x3072',
  '2:3': '2160x3240',
  '3:2': '3240x2160',
  '4:5': '2048x2560',
  '5:4': '2560x2048',
  '21:9': '3840x1620',
  '1:4': '1024x4096',
  '4:1': '4096x1024',
  '1:8': '768x6144',
  '8:1': '6144x768',
  'auto': '3072x4096'
};

/**
 * 智能从任何比例或像素分辨率字符串中提取标准宽高比 (如 '2448x3264' => '3:4')
 */
export function getAspectRatioFromSize(sizeStr?: string): string {
  if (!sizeStr) return '3:4';
  const clean = sizeStr.trim();
  if (clean === 'auto') return '3:4';
  if (RATIO_TO_RESOLUTION_MAP[clean]) return clean; // 传入的就是 '3:4', '1:1' 等

  if (clean.includes('x')) {
    const [w, h] = clean.split('x').map(Number);
    if (w && h && !isNaN(w) && !isNaN(h)) {
      const r = w / h;
      if (w === 792 && h === 168) return '21:9';
      if (Math.abs(r - 0.125) < 0.05) return '1:8';
      if (Math.abs(r - 0.25) < 0.06) return '1:4';
      if (Math.abs(r - 4) < 0.4) return '4:1';
      if (Math.abs(r - 8) < 0.8) return '8:1';
      if (Math.abs(r - 1) < 0.08) return '1:1';
      if (Math.abs(r - 0.75) < 0.08) return '3:4';
      if (Math.abs(r - 1.333) < 0.08) return '4:3';
      if (Math.abs(r - 0.5625) < 0.08) return '9:16';
      if (Math.abs(r - 1.777) < 0.08) return '16:9';
      if (Math.abs(r - 0.666) < 0.08) return '2:3';
      if (Math.abs(r - 1.5) < 0.08) return '3:2';
      if (Math.abs(r - 0.8) < 0.08) return '4:5';
      if (Math.abs(r - 1.25) < 0.08) return '5:4';
      if (Math.abs(r - 2.37) < 0.1) return '21:9';
    }
  }
  return '3:4';
}

export {
  PROMPT_MENTION_REGEX,
  parseSubjectMention,
  mentionTokenToName,
  extractPromptMentions,
  isStandardImageMention,
  isGenericSubjectMention,
  normalizeReferenceMentions,
  findUnresolvedMentions,
} from '../prompts/prompt-engine/mentions';
export {
  cleanPromptText,
  stripWorkshopPromptGuards,
  buildMultiAnglePrompt,
  buildSmartEditPrompt,
} from '../prompts/prompt-engine/multiAngle';

/**
 * 统一画质标签：API 枚举 low/medium/high → 1K/2K/4K
 */
export function formatImageQualityLabel(quality?: string): string {
  if (quality === 'low') return '1K';
  if (quality === 'medium') return '2K';
  if (quality === 'high' || quality === 'xhigh' || quality === 'max') return '4K';
  if (quality === '1K' || quality === '2K' || quality === '4K') return quality;
  return '2K';
}

/**
 * 深度生成清晰度标签：fast/standard/high → 快速/标准/高清
 */
export function formatDepthQualityLabel(quality?: string): string {
  if (quality === 'fast') return '快速';
  if (quality === 'standard') return '标准';
  if (quality === 'high') return '高清';
  return '标准';
}

export function isDepthMediaType(mediaType?: string): boolean {
  return mediaType === 'depth-image' || mediaType === 'depth-video';
}

/**
 * 统一友好的模型名称格式化工具
 */
export function formatDisplayModel(model?: string, isVideo?: boolean): string {
  if (!model) return isVideo ? 'Seedance' : 'GPT-Image-2';
  const m = model.toLowerCase().trim();
  const builtin = IMAGE_GEN_MODELS.find((x) => x.id.toLowerCase() === m);
  if (builtin) return builtin.shortName;
  const labels: Record<string, string> = {
    'minimax-h3': 'MiniMax-H3', 'doubao-seedance-2.5': 'Seedance 2.5',
    'doubao-seedance-2.0-mini': 'Seedance 2.0 mini', 'veo3.1': 'Veo 3.1',
    'veo3': 'Veo 3.0', 'veo2': 'Veo 2.0', 'sora-2': 'Sora 2.0',
    'image2-4k': 'GPT Image 2 4K',
  };
  if (labels[m]) return labels[m];
  // Unknown catalogue variants retain their complete ID, including version/tier.

  return model;
}

const MODEL_VENDOR_PREFIX = /^(?:gpt|openai|doubao|bytedance|google|alibaba|xai)[\s_-]+/i;
const MODEL_CODENAME_SUFFIX = /[\s-]+(?:sunburst|flare)$/i;

/**
 * 生成结果标头用的模型名：去掉厂商前缀与线路代号（如 GPT-Image-2.6 Sunburst → Image 2.6），
 * 完整名称由调用方放进 title。去前缀后若只剩版本号则保留原名。
 */
export function formatModelNameWithoutVendor(model?: string, isVideo?: boolean): string {
  const full = formatDisplayModel(model, isVideo);
  const stripped = full
    .replace(MODEL_VENDOR_PREFIX, '')
    .replace(MODEL_CODENAME_SUFFIX, '')
    .replace(/-(?=\d)/g, ' ')
    .trim();
  if (!stripped || /^\d/.test(stripped)) return full;
  return stripped;
}

/**
 * 智能将单段长提示词按照语义句意（句号、分号、换行）切分为结构清晰、呼吸感良好的段落
 */
export function formatPromptParagraphs(prompt?: string): string[] {
  if (!prompt) return [];
  const text = prompt.trim();

  // 1. 如果已经包含多行换行，直接按换行切分
  if (text.includes('\n')) {
    return text.split('\n').map(p => p.trim()).filter(Boolean);
  }

  // 2. 如果是连续长文本，按句号/分号/问号分句
  const sentences = text.split(/(?<=[。！？；\n])\s*/).filter(Boolean);
  if (sentences.length <= 1) return [text];

  const paragraphs: string[] = [];
  let current = '';

  for (const s of sentences) {
    // 每段大约 50~70 字，保持舒适的阅读节奏与段落呼吸感
    if ((current + s).length > 60 && current) {
      paragraphs.push(current.trim());
      current = s;
    } else {
      current += s;
    }
  }
  if (current.trim()) {
    paragraphs.push(current.trim());
  }

  return paragraphs.length > 0 ? paragraphs : [text];
}

