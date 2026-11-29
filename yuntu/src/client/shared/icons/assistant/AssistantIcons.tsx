import type { SVGProps } from 'react';
import { BUILTIN_ASSISTANT_SKILLS } from '@shared/domain/assistant/skills/builtin';
import type { AssistantSkill } from '@shared/domain/assistant/skills/types';
import {
  getModelLogoDataUri,
  hasKnownModelLogo,
  ModelIcon,
} from '@client/shared/ui/ModelIcons';
// Brand favicon linked by https://wan.video/; bundled locally for offline display.
import wanLogo from '@client/assets/model-logos/wan.ico';

export interface AssistantSkillIconProps extends SVGProps<SVGSVGElement> {
  className?: string;
  size?: number | string;
}

const ASSISTANT_SKILL_SHAPES: ReadonlyArray<
  | { kind: 'circle'; cx: number; cy: number; r: number }
  | { kind: 'rect'; x: number; y: number; width: number; height: number; rx: number }
  | { kind: 'path'; d: string; fill?: string; stroke?: string }
> = [
  { kind: 'circle', cx: 7, cy: 7, r: 3 },
  {
    kind: 'path',
    d: 'M17 3.3C17.65 5.45 18.55 6.35 20.7 7C18.55 7.65 17.65 8.55 17 10.7C16.35 8.55 15.45 7.65 13.3 7C15.45 6.35 16.35 5.45 17 3.3Z',
    fill: 'currentColor',
    stroke: 'none',
  },
  { kind: 'rect', x: 3.9, y: 13.9, width: 6.2, height: 6.2, rx: 2 },
  { kind: 'rect', x: 13.9, y: 13.9, width: 6.2, height: 6.2, rx: 2 },
];

/**
 * 全站统一「技能 / AI 工具」2×2 微模块矩阵矢量图标（侧边栏导航、首页/对话创作栏、画布助手与提示词技能节点共用）。
 */
export function AssistantSkillIcon({
  className = 'w-4 h-4',
  size,
  strokeWidth = 1.9,
  ...props
}: AssistantSkillIconProps) {
  return (
    <svg
      viewBox="0 0 24 24"
      width={size}
      height={size}
      fill="none"
      stroke="currentColor"
      strokeWidth={strokeWidth}
      strokeLinecap="round"
      strokeLinejoin="round"
      aria-hidden="true"
      className={className}
      {...props}
    >
      {ASSISTANT_SKILL_SHAPES.map((shape, index) => {
        if (shape.kind === 'circle') {
          return <circle key={index} cx={shape.cx} cy={shape.cy} r={shape.r} />;
        }
        if (shape.kind === 'rect') {
          return <rect key={index} x={shape.x} y={shape.y} width={shape.width} height={shape.height} rx={shape.rx} />;
        }
        return <path key={index} d={shape.d} fill={shape.fill} stroke={shape.stroke} />;
      })}
    </svg>
  );
}

type SkillIconKind = 'image' | 'sparkles' | 'film' | 'video' | 'waveform' | 'camera' | 'shirt' | 'default';

interface SvgShapeSpec {
  tag: 'rect' | 'circle' | 'path';
  attrs: Record<string, string | number>;
}

const SVG_NS = 'http://www.w3.org/2000/svg';

const SKILL_KIND_SHAPES: Record<SkillIconKind, readonly SvgShapeSpec[]> = {
  image: [
    { tag: 'rect', attrs: { width: 40, height: 40, rx: 10, fill: '#5CC8FF' } },
    { tag: 'circle', attrs: { cx: 13, cy: 13.5, r: 4.2, fill: '#FFE066' } },
    { tag: 'path', attrs: { d: 'M0 29.5C6.5 23.5 14.5 23 22 28.5C27.5 32.5 34 34 40 31V40H0V29.5Z', fill: '#74E39A' } },
    { tag: 'path', attrs: { d: 'M14 40C20.5 29.5 30 25.5 40 28.5V40H14Z', fill: '#3CCB7F' } },
  ],
  sparkles: [
    { tag: 'rect', attrs: { width: 40, height: 40, rx: 10, fill: '#E0F7FA' } },
    { tag: 'rect', attrs: { x: 4, y: 4, width: 32, height: 32, rx: 8, fill: '#06B6D4', 'fill-opacity': 0.14 } },
    { tag: 'path', attrs: { d: 'M20 8.5L22.4 15.6L29.5 18L22.4 20.4L20 27.5L17.6 20.4L10.5 18L17.6 15.6L20 8.5Z', fill: '#0891B2' } },
    { tag: 'circle', attrs: { cx: 28.5, cy: 11.5, r: 2.2, fill: '#22D3EE' } },
    { tag: 'circle', attrs: { cx: 12, cy: 28, r: 1.8, fill: '#06B6D4' } },
  ],
  film: [
    { tag: 'rect', attrs: { width: 40, height: 40, rx: 10, fill: '#FFF0E6' } },
    { tag: 'rect', attrs: { x: 7, y: 10, width: 26, height: 20, rx: 5, fill: '#F97316' } },
    { tag: 'path', attrs: { d: 'M17.5 16.2L24.2 20L17.5 23.8V16.2Z', fill: '#FFFFFF' } },
    { tag: 'circle', attrs: { cx: 11.5, cy: 14, r: 1.2, fill: '#FFEDD5' } },
    { tag: 'circle', attrs: { cx: 28.5, cy: 14, r: 1.2, fill: '#FFEDD5' } },
  ],
  video: [
    { tag: 'rect', attrs: { width: 40, height: 40, rx: 10, fill: '#EFF6FF' } },
    { tag: 'circle', attrs: { cx: 20, cy: 20, r: 12, fill: '#3B82F6' } },
    { tag: 'path', attrs: { d: 'M17.5 15.2L25.2 20L17.5 24.8V15.2Z', fill: '#FFFFFF' } },
  ],
  waveform: [
    { tag: 'rect', attrs: { width: 40, height: 40, rx: 10, fill: '#FFE4E6' } },
    { tag: 'rect', attrs: { x: 9, y: 16, width: 3.2, height: 8, rx: 1.6, fill: '#F43F5E' } },
    { tag: 'rect', attrs: { x: 14.5, y: 11, width: 3.2, height: 18, rx: 1.6, fill: '#E11D48' } },
    { tag: 'rect', attrs: { x: 20, y: 14, width: 3.2, height: 12, rx: 1.6, fill: '#F43F5E' } },
    { tag: 'rect', attrs: { x: 25.5, y: 9.5, width: 3.2, height: 21, rx: 1.6, fill: '#BE123C' } },
    { tag: 'rect', attrs: { x: 31, y: 15.5, width: 3.2, height: 9, rx: 1.6, fill: '#FB7185' } },
  ],
  camera: [
    { tag: 'rect', attrs: { width: 40, height: 40, rx: 10, fill: '#F3E8FF' } },
    { tag: 'rect', attrs: { x: 8, y: 12, width: 24, height: 17, rx: 4.5, fill: '#8B5CF6' } },
    { tag: 'circle', attrs: { cx: 20, cy: 20.5, r: 5, fill: '#EDE9FE' } },
    { tag: 'circle', attrs: { cx: 20, cy: 20.5, r: 2.4, fill: '#6D28D9' } },
    { tag: 'rect', attrs: { x: 14, y: 9.5, width: 6, height: 3, rx: 1.2, fill: '#7C3AED' } },
  ],
  shirt: [
    { tag: 'rect', attrs: { width: 40, height: 40, rx: 10, fill: '#FCE7F3' } },
    { tag: 'path', attrs: { d: 'M14.5 11L17 13.5C18.6 15 21.4 15 23 13.5L25.5 11L31 15L28.2 19.5L25.5 18V29H14.5V18L11.8 19.5L9 15L14.5 11Z', fill: '#EC4899' } },
  ],
  default: [
    { tag: 'rect', attrs: { width: 40, height: 40, rx: 10, fill: '#F1F5F9' } },
    { tag: 'rect', attrs: { x: 9, y: 9, width: 22, height: 22, rx: 6, fill: '#475569' } },
    { tag: 'path', attrs: { d: 'M16 15V22M21 15V22', stroke: '#FFFFFF', 'stroke-width': 2.4, 'stroke-linecap': 'round' } },
  ],
};

const SKILL_VENDOR_RULES: ReadonlyArray<{ pattern: RegExp; modelId: string }> = [
  { pattern: /\bwan\b|^wan[\d.-]|wan[\d.]|万相/i, modelId: 'wan3.0-video' },
  { pattern: /minimax|hailuo|海螺|abab/i, modelId: 'MiniMax-H3' },
  { pattern: /seedance|即梦|豆包|doubao/i, modelId: 'doubao-seedance-2.0' },
  { pattern: /seedream/i, modelId: 'doubao-seedream' },
  { pattern: /kling|可灵|可图/i, modelId: 'kling-video-v3' },
  { pattern: /vidu/i, modelId: 'viduq3' },
  { pattern: /\bveo\b|veo[\d.]/i, modelId: 'veo3.1' },
  { pattern: /grok/i, modelId: 'grok-imagine-video-1.5' },
  { pattern: /sora/i, modelId: 'sora-2' },
  { pattern: /omni[_ -]?flash|gemini|nano\s*banana/i, modelId: 'omni_flash-10s' },
  { pattern: /runway/i, modelId: 'runway' },
  { pattern: /luma|dream-machine/i, modelId: 'luma' },
  { pattern: /\bpika\b/i, modelId: 'pika' },
  { pattern: /midjourney|\bmj\b/i, modelId: 'midjourney' },
  { pattern: /\bflux\b/i, modelId: 'flux' },
  { pattern: /qwen|通义|千问/i, modelId: 'qwen' },
  { pattern: /deepseek/i, modelId: 'deepseek' },
  { pattern: /claude/i, modelId: 'claude' },
  { pattern: /openai|chatgpt|\bgpt-/i, modelId: 'gpt' },
];

function isWanModelId(modelId?: string | null): boolean {
  return Boolean(modelId && /^wan(?:$|[\d._-]|x)/i.test(modelId.trim()));
}

function hasResolvableVendorLogo(modelId?: string | null): modelId is string {
  const trimmed = modelId?.trim();
  if (!trimmed) return false;
  return isWanModelId(trimmed) || hasKnownModelLogo(trimmed);
}

function findSkillMatch(
  needle: Partial<AssistantSkill> | string | null | undefined,
  extraSkills?: readonly Partial<AssistantSkill>[],
): Partial<AssistantSkill> | undefined {
  const candidates = extraSkills?.length ? [...extraSkills, ...BUILTIN_ASSISTANT_SKILLS] : BUILTIN_ASSISTANT_SKILLS;
  const keys =
    typeof needle === 'string'
      ? [needle.trim()]
      : [needle?.id?.trim(), needle?.displayName?.trim(), needle?.name?.trim()].filter((v): v is string => Boolean(v));
  if (keys.length === 0) return undefined;

  for (const key of keys) {
    const exact = candidates.find(
      (s) => s.id === key || s.displayName === key || s.name === key,
    );
    if (exact) return exact;
  }
  const lowerKeys = keys.map((k) => k.toLowerCase());
  return candidates.find((s) => {
    const hay = [s.id, s.displayName, s.name].filter(Boolean).map((v) => v!.trim().toLowerCase());
    return lowerKeys.some((k) => hay.includes(k));
  });
}

function resolveSemanticSkillKind(skill?: Partial<AssistantSkill> | null, fallbackName = ''): SkillIconKind {
  const rawIcon = skill?.icon?.trim().toLowerCase() || '';
  if (rawIcon === 'image' || rawIcon === 'sparkle') return 'image';
  if (rawIcon === 'film') return 'film';
  if (rawIcon === 'video') return 'video';
  if (rawIcon === 'waveform') return 'waveform';
  if (rawIcon === 'camera') return 'camera';
  if (rawIcon === 'shirt') return 'shirt';

  const text = `${skill?.id || ''} ${skill?.displayName || ''} ${skill?.name || ''} ${skill?.category || ''} ${fallbackName}`.toLowerCase();
  if (/storyboard|分镜|影视/.test(text)) return 'film';
  if (/ugc|sales|带货|商品|营销|广告/.test(text)) return 'shirt';
  if (/cover|poster|封面|海报|图像/.test(text)) return 'image';
  if (/three-view|三视图|character|人物|角色/.test(text)) return 'camera';
  if (/extract|提取|反推/.test(text)) return 'sparkles';
  if (/audio|voice|music|音频|声音|配音/.test(text)) return 'waveform';
  if (/video|视频/.test(text)) return 'video';
  if (rawIcon === 'sparkles') return 'sparkles';
  return 'default';
}

export interface AssistantSkillVisual {
  skill: Partial<AssistantSkill> | null;
  modelId?: string;
  kind: SkillIconKind;
}

/**
 * 解析技能对应的厂商模型 Logo 或彩色分类图标，供 React 组件与内联胶囊共用
 */
export function resolveAssistantSkillVisual(
  skillOrName?: Partial<AssistantSkill> | string | null,
  extraSkills?: readonly Partial<AssistantSkill>[],
): AssistantSkillVisual {
  const baseObj = typeof skillOrName === 'string' ? undefined : skillOrName;
  const fallbackName = typeof skillOrName === 'string' ? skillOrName.trim() : '';
  const matched = findSkillMatch(skillOrName, extraSkills);
  const skill: Partial<AssistantSkill> | null = matched || baseObj ? { ...matched, ...baseObj } : null;

  const explicitCandidates = [
    skill?.modelIcon,
    skill?.meta?.defaultVideoModel,
    skill?.meta?.defaultImageModel,
  ];
  let modelId = explicitCandidates.find((id) => hasResolvableVendorLogo(id))?.trim();

  if (!modelId) {
    const labelText = [skill?.displayName, skill?.name, skill?.id, fallbackName].filter(Boolean).join(' ');
    const rule = SKILL_VENDOR_RULES.find((entry) => entry.pattern.test(labelText));
    if (rule && hasResolvableVendorLogo(rule.modelId)) {
      modelId = rule.modelId;
    }
  }

  return {
    skill,
    modelId,
    kind: resolveSemanticSkillKind(skill, fallbackName),
  };
}

/**
 * 为原生 DOM 场景（如富文本内联技能胶囊）构建与列表一致的技能 Logo / 图标节点
 */
export function createSkillIconElement(
  skillOrName?: Partial<AssistantSkill> | string | null,
  options?: {
    className?: string;
    logoPaddingClass?: string;
    extraSkills?: readonly Partial<AssistantSkill>[];
    inlineMonochrome?: boolean;
  },
): HTMLElement | SVGSVGElement {
  const { modelId, kind } = resolveAssistantSkillVisual(skillOrName, options?.extraSkills);
  const sizeClass = options?.className || 'size-4 rounded-[5px]';
  const logoPaddingClass = options?.logoPaddingClass ?? 'p-[1.5px]';
  const inlineMonochrome = Boolean(options?.inlineMonochrome);

  if (modelId) {
    const wrap = document.createElement('span');
    wrap.setAttribute('aria-hidden', 'true');
    wrap.className = inlineMonochrome
      ? `${sizeClass} inline-flex shrink-0 items-center justify-center overflow-hidden`
      : `${sizeClass} inline-flex shrink-0 items-center justify-center overflow-hidden bg-white/95 ${logoPaddingClass} shadow-[inset_0_0_0_1px_rgba(15,23,42,0.08)] dark:bg-white/[0.1] dark:shadow-[inset_0_0_0_1px_rgba(255,255,255,0.12)]`;

    const appendLogoImg = (src: string, extraClass = '') => {
      const img = document.createElement('img');
      img.src = src;
      img.alt = '';
      img.draggable = false;
      img.className = `h-full w-full object-contain pointer-events-none select-none ${extraClass}`.trim();
      wrap.appendChild(img);
    };

    if (isWanModelId(modelId)) {
      appendLogoImg(wanLogo, 'grayscale contrast-125');
      return wrap;
    }

    const lightUri = getModelLogoDataUri(modelId, false, true);
    if (lightUri) {
      const darkUri = getModelLogoDataUri(modelId, true, true) || lightUri;
      appendLogoImg(lightUri, 'dark:hidden');
      appendLogoImg(darkUri, 'hidden dark:block');
      return wrap;
    }
  }

  if (inlineMonochrome) {
    const svg = document.createElementNS(SVG_NS, 'svg');
    svg.setAttribute('viewBox', '0 0 24 24');
    svg.setAttribute('fill', 'none');
    svg.setAttribute('stroke', 'currentColor');
    svg.setAttribute('stroke-width', '1.9');
    svg.setAttribute('stroke-linecap', 'round');
    svg.setAttribute('stroke-linejoin', 'round');
    svg.setAttribute('aria-hidden', 'true');
    svg.setAttribute('class', `${sizeClass} shrink-0`);

    for (const shape of ASSISTANT_SKILL_SHAPES) {
      const node = document.createElementNS(SVG_NS, shape.kind);
      if (shape.kind === 'circle') {
        node.setAttribute('cx', String(shape.cx));
        node.setAttribute('cy', String(shape.cy));
        node.setAttribute('r', String(shape.r));
      } else if (shape.kind === 'rect') {
        node.setAttribute('x', String(shape.x));
        node.setAttribute('y', String(shape.y));
        node.setAttribute('width', String(shape.width));
        node.setAttribute('height', String(shape.height));
        node.setAttribute('rx', String(shape.rx));
      } else {
        node.setAttribute('d', shape.d);
        if (shape.fill) node.setAttribute('fill', shape.fill);
        if (shape.stroke) node.setAttribute('stroke', shape.stroke);
      }
      svg.appendChild(node);
    }
    return svg;
  }

  const svg = document.createElementNS(SVG_NS, 'svg');
  svg.setAttribute('viewBox', '0 0 40 40');
  svg.setAttribute('fill', 'none');
  svg.setAttribute('aria-hidden', 'true');
  svg.setAttribute(
    'class',
    `${sizeClass} shrink-0 overflow-hidden shadow-[inset_0_0_0_1px_rgba(15,23,42,0.06)] dark:shadow-[inset_0_0_0_1px_rgba(255,255,255,0.1)]`,
  );

  for (const shape of SKILL_KIND_SHAPES[kind]) {
    const node = document.createElementNS(SVG_NS, shape.tag);
    for (const [attr, val] of Object.entries(shape.attrs)) {
      node.setAttribute(attr, String(val));
    }
    svg.appendChild(node);
  }
  return svg;
}

/**
 * 技能卡片图标：优先渲染模型厂商 Logo，否则渲染多彩圆角矩形应用级图标
 */
export function AssistantSkillCardIcon({
  skill,
  size = 'md',
  className = '',
  logoPaddingClass = 'p-1.5',
  monochrome = true,
}: {
  skill?: Partial<AssistantSkill> | null;
  size?: 'sm' | 'md' | 'lg';
  className?: string;
  logoPaddingClass?: string;
  monochrome?: boolean;
}) {
  const sizeClasses = {
    sm: 'w-9 h-9 rounded-[11px]',
    md: 'w-10 h-10 rounded-[12px]',
    lg: 'w-11 h-11 rounded-[13px]',
  }[size];

  const { modelId, kind } = resolveAssistantSkillVisual(skill);

  if (modelId) {
    return (
      <span
        aria-hidden="true"
        className={`${sizeClasses} flex shrink-0 items-center justify-center overflow-hidden bg-slate-100 ${logoPaddingClass} ring-1 ring-inset ring-slate-900/[0.06] dark:bg-white/[0.1] dark:ring-white/[0.12] ${className}`}
      >
        {isWanModelId(modelId)
          ? <img src={wanLogo} alt="" draggable={false} className={`h-full w-full object-contain ${monochrome ? 'grayscale contrast-125' : ''}`} />
          : <ModelIcon modelId={modelId} monochrome={monochrome} className="h-full w-full" />}
      </span>
    );
  }

  return (
    <svg
      viewBox="0 0 40 40"
      fill="none"
      aria-hidden="true"
      className={`${sizeClasses} shrink-0 overflow-hidden shadow-[inset_0_0_0_1px_rgba(15,23,42,0.06)] dark:shadow-[inset_0_0_0_1px_rgba(255,255,255,0.1)] ${className}`}
    >
      {SKILL_KIND_SHAPES[kind].map((shape, idx) => {
        const Tag = shape.tag;
        return <Tag key={idx} {...shape.attrs} />;
      })}
    </svg>
  );
}
