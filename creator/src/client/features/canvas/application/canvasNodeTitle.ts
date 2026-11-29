import type { TranslationKey, Translator } from '@client/shared/i18n';
import { CANVAS_LOCAL_TOOLS, CANVAS_PRIORITY_TOOLS, isCanvasLocalTool, isCanvasPriorityTool } from "../model/canvasNodeDefaults";
import type { CanvasNode } from "../model/types";

const labels: Partial<Record<NonNullable<CanvasNode['defaultTitleKind']>, TranslationKey>> = {
  'rh-app': 'canvasNodes.titles.rhApp',
  'director-3d': 'canvasNodes.titles.director',
  'smart-build': 'canvasNodes.titles.smartBuild',
  'global-perspective': 'canvasNodes.titles.perspective',
  'jimeng-super-resolution': 'canvasNodes.titles.upscale',
  'motion-control': 'canvasNodes.titles.motion',
  'video-analyze': 'canvasNodes.titles.videoAnalysis',
  'video-input': 'canvasNodes.titles.extractFrames',
  'shot-breakdown': 'canvasNodes.titles.shotBreakdown',
  'image-tile': 'canvasNodes.titles.imageTile',
  'table-editor-node': 'canvas.nodeMenu.table.label',
  'video-prompt-optimizer': 'canvas.nodeMenu.optimize.label',
  'cover-prompt-writer': 'canvas.nodeMenu.cover.label',
  'file': 'canvasNodes.titles.upload',
  'prompt': 'canvas.nodeMenu.text.label',
  'image-generation': 'assets.image',
  'image-crop-result': 'canvasNodes.imageTools.cropResult',
  'image-depth-result': 'canvasNodes.imageTools.depthResult',
  'video-generation': 'canvasNodes.titles.video',
  'audio': 'assets.audio',
  'storyboard-node': 'canvasNodes.titles.storyboardTable',
  'storyboard-chart-node': 'canvasNodes.titles.storyboardChart',
  'video-timeline': 'canvasNodes.titles.timeline',
  'doodle-canvas': 'canvasNodes.titles.doodle',
  'compare': 'canvas.nodeMenu.compare.label',
  'preview': 'canvasNodes.titles.monitor',
  'save': 'canvasNodes.titles.export',
};

function legacyDefaultKind(node: CanvasNode): NonNullable<CanvasNode['defaultTitleKind']> | undefined {
  const kind = node.studioSubType;
  if (kind && (isCanvasLocalTool(kind) || isCanvasPriorityTool(kind))) {
    const defaultTitle = isCanvasLocalTool(kind) ? CANVAS_LOCAL_TOOLS[kind].title : CANVAS_PRIORITY_TOOLS[kind].title;
    if (!node.title || node.title === defaultTitle) return kind;
  }
  if (kind === 'director-3d' && node.specialized?.smartBuild && node.title === '智能搭建') return 'smart-build';
  if (kind === 'video-prompt-optimizer' && node.title === '视频提示词优化') return kind;
  if (kind === 'cover-prompt-writer' && node.title === '封面提示词撰写') return kind;
  if (kind === 'storyboard-node' && node.title === '分镜视表') return kind;
  if (kind === 'storyboard-chart-node' && node.title === '分镜图表') return kind;
  if (kind === 'video-timeline' && node.title === '视频多轨剪辑') return kind;
  if (kind === 'doodle-canvas' && node.title === '涂鸦手绘板') return kind;
  if (node.type === 'drawing' && ['图片生成', '绘图', '图片'].includes(node.title || '')) return 'image-generation';
  if (node.type === 'drawing' && ['视频生成', '视频'].includes(node.title || '')) return 'video-generation';
  if (node.type === 'audio' && (!node.title || ['AI 配音 / 语音', '音频'].includes(node.title))) return 'audio';
  if (node.type === 'prompt' && node.title === '文本') return 'prompt';
  if (node.type === 'file' && node.title === '上传参考素材') return 'file';
  if (node.type === 'compare' && node.title === '对比') return 'compare';
  if (node.type === 'preview' && node.title === '画面预览') return 'preview';
  if (node.type === 'save' && node.title === '批量导出保存') return 'save';
}

export function canvasNodeTitle(node: CanvasNode, t: Translator): string | undefined {
  const kind = node.defaultTitleKind === undefined ? legacyDefaultKind(node) : node.defaultTitleKind;
  const key = kind && Object.hasOwn(labels, kind) ? labels[kind] : undefined;
  return key ? t(key) : node.title;
}

const MACHINE_HASH_STEM_RE =
  /^(?:[0-9a-f]{16,64}|[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12})(?:\.[a-z0-9]{2,5})?(\s*(?:-\s*副本|\(\d+\)|（\d+）))?$/i;

/**
 * 将画布上传节点的机器哈希文件名（如 294bdd47ce11665d6b0113f7d8a978f3）美化为可读的
 * 「图片节点 N」/「视频节点 N」/「文本节点 N」，同时保留用户自定义标题与「 - 副本」后缀。
 */
export function formatCanvasNodeReadableTitle(
  rawTitle: string | undefined,
  kind: 'text' | 'image' | 'video' | 'node',
  kindIndex?: number,
): string {
  const fallbackBase = { text: '文本节点', image: '图片节点', video: '视频节点', node: '未命名节点' }[kind];
  const indexedFallback = kindIndex && kind !== 'node' ? `${fallbackBase} ${kindIndex}` : fallbackBase;
  const trimmed = rawTitle?.trim().slice(0, 160);
  if (!trimmed) return indexedFallback;
  const hashMatch = trimmed.match(MACHINE_HASH_STEM_RE);
  if (hashMatch) {
    const copySuffix = hashMatch[1] || '';
    return `${indexedFallback}${copySuffix}`;
  }
  return trimmed;
}
