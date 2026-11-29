import type { CanvasLocalTool, CanvasPriorityTool, CanvasSpecializedSettings } from '@client/features/canvas/model/types';

export const CANVAS_LOCAL_TOOLS = {
  'video-input': { title: '视频抽帧', width: 360, height: 400 },
  'shot-breakdown': { title: '逐帧拉片', width: 400, height: 560 },
  'image-tile': { title: '图片平铺', width: 360, height: 280 },
  'table-editor-node': { title: '表格编辑', width: 480, height: 340 },
} satisfies Record<CanvasLocalTool, { title: string; width: number; height: number }>;

export function isCanvasLocalTool(type: string): type is CanvasLocalTool {
  return Object.hasOwn(CANVAS_LOCAL_TOOLS, type);
}

export const CANVAS_PRIORITY_TOOLS = {
  'rh-app': { title: 'RH 应用', width: 340, height: 420 },
  'rh-comfy': { title: 'RH ComfyUI', width: 340, height: 420 },
  'gen-3d': { title: '3D', width: 375, height: 250 },
  'director-3d': { title: '3D导演台', width: 260, height: 260 },
  'global-perspective': { title: '全局视角', width: 440, height: 400 },
  'jimeng-super-resolution': { title: '智能超清', width: 250, height: 250 },
  'motion-control': { title: '动作迁移', width: 250, height: 250 },
  'video-analyze': { title: '视频拆解', width: 400, height: 500 },
} satisfies Record<CanvasPriorityTool, { title: string; width: number; height: number }>;

export function isCanvasPriorityTool(type: string): type is CanvasPriorityTool {
  return Object.hasOwn(CANVAS_PRIORITY_TOOLS, type);
}

export function copyCanvasSpecialized(settings?: CanvasSpecializedSettings, ids?: ReadonlyMap<string, string>) {
  if (!settings) return undefined;
  return {
    ...settings,
    operation: undefined,
    taskId: undefined,
    taskStatus: settings.taskStatus === 'done' ? settings.taskStatus : undefined,
    fields: settings.fields?.map((field) => ({
      ...field,
      sourceId: field.sourceId ? ids?.get(field.sourceId) || field.sourceId : undefined,
    })),
  };
}
