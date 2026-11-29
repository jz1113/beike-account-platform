import type { CanvasNode, CanvasQuickNodeType } from '@client/features/canvas/model/types';
import { CANVAS_LOCAL_TOOLS, CANVAS_PRIORITY_TOOLS } from '../model/canvasNodeDefaults';

export function buildQuickCanvasNode(
  kind: CanvasQuickNodeType,
  position: { x: number; y: number },
  options?: {
    id?: string;
    referenceNodeIds?: string[];
    sourceImageUrl?: string;
    sourceVideoUrl?: string;
  },
): Omit<CanvasNode, 'id' | 'createdAt'> & { id: string; createdAt: number } {
  const id = options?.id || crypto.randomUUID();
  const now = Date.now();
  const refs = options?.referenceNodeIds?.length ? options.referenceNodeIds : undefined;

  let type: CanvasNode['type'] = 'drawing';
  let studioSubType: CanvasNode['studioSubType'] = undefined;
  let generationKind: CanvasNode['generationKind'] = undefined;
  let dimensions = { width: 250, height: 250 };
  let title = '新建节点';
  let content: string | undefined = undefined;
  let drawing: CanvasNode['drawing'] = undefined;
  let specialized: CanvasNode['specialized'];
  let storyboardShots: CanvasNode['storyboardShots'] = undefined;

  switch (kind) {
    case 'rh-app':
    case 'rh-comfy':
    case 'gen-3d':
    case 'director-3d':
    case 'smart-build':
    case 'global-perspective':
    case 'jimeng-super-resolution':
    case 'motion-control':
    case 'video-analyze':
      studioSubType = kind === 'smart-build' ? 'director-3d' : kind;
      type = kind === 'video-analyze' ? 'prompt' : kind === 'motion-control' ? 'drawing' : 'note';
      if (kind === 'motion-control') {
        generationKind = 'video';
        drawing = {
          model: '',
          quality: '720P',
          aspect: '1:1',
          count: 1,
          references: [],
          refMode: 'motion_control',
          audio: true,
          optimizePrompt: false,
        };
      }
      ({ title, ...dimensions } = CANVAS_PRIORITY_TOOLS[studioSubType]);
      if (kind === 'smart-build') {
        title = '智能搭建';
        specialized = { smartBuild: true };
      }
      break;
    case 'video-input':
    case 'shot-breakdown':
    case 'image-tile':
    case 'table-editor-node':
      type = 'note';
      studioSubType = kind;
      ({ title, ...dimensions } = CANVAS_LOCAL_TOOLS[kind]);
      break;
    case 'file':
      type = 'file';
      dimensions = { width: 250, height: 250 };
      title = '上传参考素材';
      break;
    case 'prompt':
      type = 'prompt';
      dimensions = { width: 250, height: 250 };
      title = '文本';
      break;
    case 'cover-prompt-writer':
      type = 'prompt';
      studioSubType = 'cover-prompt-writer';
      dimensions = { width: 250, height: 250 };
      title = '封面提示词撰写';
      break;
    case 'image-generation':
      type = 'drawing';
      generationKind = 'image';
      dimensions = { width: 250, height: 250 };
      title = '图片';
      drawing = {
        model: '',
        quality: 'medium',
        aspect: '1:1',
        count: 1,
        references: [],
      };
      break;
    case 'video-generation':
      type = 'drawing';
      generationKind = 'video';
      dimensions = { width: 444, height: 250 };
      title = '视频';
      drawing = {
        model: '',
        refMode: 'omni',
        quality: '480P',
        aspect: 'adaptive',
        count: 1,
        duration: 5,
        references: [],
        optimizePrompt: true,
      };
      break;
    case 'audio':
      type = 'audio';
      dimensions = { width: 444, height: 250 };
      title = '音频';
      break;
    case 'storyboard-node':
      type = 'prompt';
      studioSubType = 'storyboard-node';
      dimensions = { width: 600, height: 500 };
      title = '分镜视表';
      content = '';
      storyboardShots = [];
      break;
    case 'storyboard-chart-node':
      type = 'prompt';
      studioSubType = 'storyboard-chart-node';
      dimensions = { width: 540, height: 480 };
      title = '分镜图表';
      break;
    case 'video-timeline':
      type = 'drawing';
      studioSubType = 'video-timeline';
      generationKind = 'video';
      dimensions = { width: 700, height: 220 };
      title = '视频多轨剪辑';
      break;
    case 'doodle-canvas':
      type = 'drawing';
      studioSubType = 'doodle-canvas';
      generationKind = 'image';
      dimensions = { width: 700, height: 300 };
      title = '涂鸦手绘板';
      break;
    case 'compare':
      type = 'compare';
      dimensions = { width: 320, height: 240 };
      title = '对比';
      break;
    case 'preview':
      type = 'preview';
      dimensions = { width: 340, height: 300 };
      title = '画面预览';
      break;
    case 'save':
      type = 'save';
      dimensions = { width: 320, height: 380 };
      title = '批量导出保存';
      break;
  }

  return {
    id,
    type,
    studioSubType,
    specialized,
    generationKind,
    title,
    defaultTitleKind: kind,
    content,
    drawing,
    storyboardShots,
    referenceNodeIds: refs,
    referenceImageUrl: options?.sourceImageUrl,
    x: Math.round(position.x - dimensions.width / 2),
    y: Math.round(position.y - dimensions.height / 2),
    width: dimensions.width,
    height: dimensions.height,
    createdAt: now,
  };
}
