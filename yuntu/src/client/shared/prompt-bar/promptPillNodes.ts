import { proxyMediaUrl } from '@client/shared/api/apiClient';
import { isVideoMediaUrl } from '@client/shared/media/mediaHelper';
import type { SubjectItem } from './promptBarConstants';
import { getRefMediaIdentity } from '@client/shared/media/refMediaRegistry';
import { createSkillIconElement } from '@client/shared/icons/assistant/AssistantIcons';
import type { AssistantSkill } from '@shared/domain/assistant/skills/types';

export const SKILL_MENTION_REGEX = /#\[skill:([^\]]+)\]/gi;

export interface MentionNodeOptions {
  enableSwap?: boolean;
  skills?: readonly Partial<AssistantSkill>[];
}

const SVG_NS = 'http://www.w3.org/2000/svg';

function createSvgElement(viewBox: string, className: string): SVGSVGElement {
  const svg = document.createElementNS(SVG_NS, 'svg');
  svg.setAttribute('viewBox', viewBox);
  svg.setAttribute('class', className);
  svg.setAttribute('aria-hidden', 'true');
  svg.setAttribute('fill', 'none');
  return svg;
}

export function createSkillNode(skillName: string, options?: MentionNodeOptions): HTMLElement {
  const pill = document.createElement('span');
  pill.contentEditable = 'false';
  pill.draggable = true;
  pill.setAttribute('data-skill-name', skillName);
  pill.title = skillName;
  pill.className = [
    'inline-skill-pill group/pill relative inline-flex h-[26px] max-w-full items-center gap-1.5 mr-1.5 pl-0.5 pr-1.5 rounded-[7px]',
    'text-[14px] sm:text-[14.5px] font-medium leading-[26px] text-slate-900',
    'hover:bg-slate-900/[0.06] hover:pr-5',
    'data-[pill-selected=true]:bg-slate-900/[0.1] data-[pill-selected=true]:pr-5',
    'dark:text-white/95 dark:hover:bg-white/[0.08] dark:data-[pill-selected=true]:bg-white/[0.12]',
    'select-none align-top cursor-pointer transition-colors duration-150',
  ].join(' ');

  const iconEl = createSkillIconElement(skillName, {
    className: 'size-[15px] shrink-0 text-slate-700 dark:text-white/85',
    inlineMonochrome: true,
    extraSkills: options?.skills,
  });

  const label = document.createElement('span');
  label.textContent = skillName;
  label.className = 'min-w-0 truncate leading-[26px] max-w-[220px]';

  const removeBtn = document.createElement('span');
  removeBtn.setAttribute('role', 'button');
  removeBtn.setAttribute('data-skill-remove-trigger', 'true');
  removeBtn.setAttribute('aria-label', skillName);
  removeBtn.className =
    'absolute right-1 top-1/2 -translate-y-1/2 inline-flex size-3.5 shrink-0 items-center justify-center rounded-full text-slate-400 opacity-0 hover:bg-slate-900/10 hover:text-slate-700 group-hover/pill:opacity-100 group-data-[pill-selected=true]/pill:opacity-100 dark:text-zinc-400 dark:hover:bg-white/15 dark:hover:text-white transition-opacity';
  const closeSvg = createSvgElement('0 0 12 12', 'size-2.5');
  closeSvg.setAttribute('stroke', 'currentColor');
  closeSvg.setAttribute('stroke-width', '1.6');
  closeSvg.setAttribute('stroke-linecap', 'round');
  const closePath = document.createElementNS(SVG_NS, 'path');
  closePath.setAttribute('d', 'M3.25 3.25l5.5 5.5M8.75 3.25l-5.5 5.5');
  closeSvg.appendChild(closePath);
  removeBtn.appendChild(closeSvg);

  pill.append(iconEl, label, removeBtn);
  return pill;
}

export function formatMentionDisplayLabel(name: string): string {
  return name.replace(/^(图片|视频|音频|文本|主体|节点)(\d+)$/, '$1 $2');
}

function createPlayBadgeOverlay(): HTMLElement {
  const overlay = document.createElement('span');
  overlay.setAttribute('aria-hidden', 'true');
  overlay.className =
    'pointer-events-none absolute inset-0 flex items-center justify-center bg-black/35 text-white';
  const svg = createSvgElement('0 0 12 12', 'size-2.5 fill-current');
  const path = document.createElementNS(SVG_NS, 'path');
  path.setAttribute('d', 'M3.6 2.4a.6.6 0 0 1 .92-.5l5.1 3.6a.6.6 0 0 1 0 1l-5.1 3.6a.6.6 0 0 1-.92-.5V2.4Z');
  svg.appendChild(path);
  overlay.appendChild(svg);
  return overlay;
}

function createSwapOverlay(): HTMLElement {
  const swap = document.createElement('span');
  swap.setAttribute('data-mention-swap-trigger', 'true');
  swap.setAttribute('title', '点击替换参考素材');
  swap.className =
    'absolute inset-0 z-10 flex items-center justify-center rounded-[4px] bg-black/75 text-white opacity-0 group-hover/pill:opacity-100 transition-opacity cursor-pointer';
  const svg = createSvgElement('0 0 12 12', 'size-2.5');
  svg.setAttribute('stroke', 'currentColor');
  svg.setAttribute('stroke-width', '1.4');
  svg.setAttribute('stroke-linecap', 'round');
  svg.setAttribute('stroke-linejoin', 'round');
  const p1 = document.createElementNS(SVG_NS, 'path');
  p1.setAttribute('d', 'M2.2 4.2h7.6L7.6 2M9.8 7.8H2.2L4.4 10');
  svg.appendChild(p1);
  swap.appendChild(svg);
  return swap;
}

function createTextOrNodeIcon(kind: 'text' | 'node'): HTMLElement {
  const wrap = document.createElement('span');
  wrap.setAttribute('aria-hidden', 'true');
  wrap.className =
    'inline-flex size-4 shrink-0 items-center justify-center rounded-[4px] bg-slate-200/90 text-slate-600 dark:bg-white/12 dark:text-zinc-300';
  const svg = createSvgElement('0 0 14 14', 'size-3');
  svg.setAttribute('stroke', 'currentColor');
  svg.setAttribute('stroke-width', '1.35');
  svg.setAttribute('stroke-linecap', 'round');
  svg.setAttribute('stroke-linejoin', 'round');
  const path = document.createElementNS(SVG_NS, 'path');
  if (kind === 'text') {
    path.setAttribute('d', 'M2.5 3.5h9M2.5 7h9M2.5 10.5h5.5');
  } else {
    path.setAttribute('d', 'M3 2.5h8a1 1 0 0 1 1 1v7a1 1 0 0 1-1 1H3a1 1 0 0 1-1-1v-7a1 1 0 0 1 1-1Zm2.2 4.5h3.6');
  }
  svg.appendChild(path);
  wrap.appendChild(svg);
  return wrap;
}

export function createMentionNode(subject: SubjectItem, options?: MentionNodeOptions): HTMLElement {
  const pill = document.createElement('span');
  pill.contentEditable = 'false';
  pill.draggable = !subject.pendingSelection;

  const isTextRef =
    subject.nodeKind === 'text' ||
    subject.url.startsWith('text:') ||
    subject.id.startsWith('text-ref-');
  const isGenericNode =
    !isTextRef &&
    (subject.url.startsWith('node:') || (!subject.url && !subject.thumbnailUrl));
  const isVideo =
    !isTextRef &&
    !isGenericNode &&
    (subject.nodeKind === 'video' || /^视频\d+$/.test(subject.name) || isVideoMediaUrl(subject.url));

  pill.setAttribute('data-mention-id', subject.id);
  const identity =
    subject.plainToken || isTextRef || isGenericNode
      ? ''
      : subject.id.startsWith('canvas-node:')
        ? subject.id
        : getRefMediaIdentity(subject.url);
  pill.setAttribute('data-mention-media-id', identity);
  pill.setAttribute('data-mention-name', subject.name);
  if (subject.plainToken) {
    pill.setAttribute('data-mention-plain', 'true');
  }
  if (subject.pendingSelection) {
    pill.setAttribute('data-canvas-pending', 'true');
  }

  const displayText = subject.displayLabel || formatMentionDisplayLabel(subject.name);
  pill.setAttribute('data-mention-label', displayText);
  if (!isTextRef && !isGenericNode && subject.url) {
    pill.setAttribute('data-mention-preview-url', subject.url);
    pill.setAttribute('data-mention-preview-kind', isVideo ? 'video' : 'image');
  }

  pill.className = [
    'inline-mention-pill group/pill inline-flex items-center gap-1.5 mx-0.5 px-1.5 h-6 rounded-[8px]',
    'border border-slate-300/90 bg-white/75 text-slate-800 hover:border-[#0690ae]',
    'data-[pill-selected=true]:border-[#0690ae] data-[pill-selected=true]:bg-[#0690ae]/10',
    'dark:border-[#525252] dark:bg-transparent dark:text-[#ececec] dark:hover:border-[#07b8dd]',
    'dark:data-[pill-selected=true]:border-[#07b8dd] dark:data-[pill-selected=true]:bg-[#07b8dd]/15',
    'text-[13px] font-normal select-none align-middle relative -top-[1px] cursor-pointer transition-colors',
    subject.pendingSelection ? 'opacity-60 border-dashed' : '',
  ].filter(Boolean).join(' ');

  if (isTextRef) {
    pill.appendChild(createTextOrNodeIcon('text'));
  } else if (isGenericNode && !subject.thumbnailUrl) {
    pill.appendChild(createTextOrNodeIcon('node'));
  } else {
    const thumbBox = document.createElement('span');
    thumbBox.className = 'relative inline-flex size-4 shrink-0 items-center justify-center overflow-hidden rounded-[4px] bg-black/25';
    const coverSrc = subject.thumbnailUrl || (!isVideo ? subject.url : '');
    if (coverSrc) {
      const img = document.createElement('img');
      img.src = proxyMediaUrl(coverSrc, { thumb: true, width: 64 });
      img.alt = '';
      img.draggable = false;
      img.className = 'size-4 object-cover pointer-events-none select-none';
      thumbBox.appendChild(img);
      if (isVideo) {
        thumbBox.appendChild(createPlayBadgeOverlay());
      }
    } else if (isVideo && subject.url) {
      const video = document.createElement('video');
      video.src = proxyMediaUrl(subject.url, { asVideo: true });
      video.muted = true;
      video.playsInline = true;
      video.preload = 'metadata';
      video.className = 'size-4 object-cover pointer-events-none select-none';
      thumbBox.appendChild(video);
      thumbBox.appendChild(createPlayBadgeOverlay());
    } else {
      thumbBox.appendChild(createTextOrNodeIcon('node'));
    }

    if (options?.enableSwap && !subject.pendingSelection) {
      thumbBox.appendChild(createSwapOverlay());
    }
    pill.appendChild(thumbBox);
  }

  const label = document.createElement('span');
  label.textContent = displayText;
  label.className = 'min-w-0 truncate max-w-[148px] text-[13px] leading-[16px] pr-0.5';
  pill.appendChild(label);
  return pill;
}
