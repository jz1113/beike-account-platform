import { apiFetch,proxyMediaUrl } from '@client/shared/api/apiClient';
import { getGatewayClientBaseUrl } from '@client/shared/api/gatewayClient';
import { readClientStorageConfig,storageConfigHeaders } from '@client/shared/api/storagePreferences';
import { LocalizedServiceError } from '@client/shared/i18n/serviceError';
import { startBlobDataUrlRead } from '@client/shared/media/image-utils';
import { extractImageDimensionsFromFile,extractVideoMetadataFromFile } from '@client/shared/media/mediaHelper';
import type { MultiAngleParams } from '@client/shared/modals/multi-angle/CanvasMultiAngleModal';
import { findConfiguredModalityModel, modalityPickerSelections, readStoredModalityModels, resolveConfiguredModalitySelection, selectableMotionControlModels, upstreamModalityModelId } from '@client/shared/models/modalityPreferences';
import { getEnabledImageModelsFromSettings,getEnabledMultimodalModelsFromSettings,getEnabledVideoModelsFromSettings,readWorkflowModelsFromStorage } from '@client/shared/models/modelPreferences';
import { getVideoModelById } from '@shared/domain/media/video';
import { compareModelDisplayOrder, DEFAULT_MULTIMODAL_MODEL_ID, getSelectableModel } from '@shared/domain/models/modelCatalog';
import { isModelAvailableForModality } from '@shared/domain/models/modelAvailability';
import type { CanvasNode } from "../model/types";

export type MainLightDirection = 'left' | 'top' | 'right' | 'front' | 'bottom' | 'back';

export interface LightingParams {
  viewMode: 'perspective' | 'front';
  smartMode: boolean;
  brightness: number; // 0 - 100
  color: string; // 'original' | hex
  mainLight: MainLightDirection;
  rimLight: boolean;
  lightCoords: { x: number; y: number }; // normalized 0 - 100
  model?: string;
  quality?: string;
  aspectRatio?: string;
}

// 分视图的光源预设坐标 (透视视角 vs 正面视角)
export const LIGHT_DIRECTION_COORDS_BY_VIEW: Record<'perspective' | 'front', Record<MainLightDirection, { x: number; y: number }>> = {
  perspective: {
    left: { x: 14, y: 50 },
    top: { x: 50, y: 15 },
    right: { x: 86, y: 50 },
    front: { x: 22, y: 70 }, // 透视视角下偏左前侧
    bottom: { x: 50, y: 86 },
    back: { x: 74, y: 32 },
  },
  front: {
    left: { x: 14, y: 50 },
    top: { x: 50, y: 14 },
    right: { x: 86, y: 50 },
    front: { x: 50, y: 64 }, // 正面视角下落在卡片正中下部（如截图所示）
    bottom: { x: 50, y: 86 },
    back: { x: 50, y: 38 },
  },
};

export const DEFAULT_LIGHTING_PARAMS: LightingParams = {
  viewMode: 'perspective',
  smartMode: false,
  brightness: 50,
  color: 'original',
  mainLight: 'front',
  rimLight: false,
  lightCoords: { x: 22, y: 70 }, // 默认透视视角的前方位置
};

// 常用推荐光色预设
export const PRESET_LIGHT_COLORS = [
  { labelKey: 'original', value: 'original', color: '#ffffff' },
  { labelKey: 'warm', value: '#ffd199', color: '#ffd199' },
  { labelKey: 'sunset', value: '#ff884d', color: '#ff884d' },
  { labelKey: 'moonlight', value: '#99d6ff', color: '#99d6ff' },
  { labelKey: 'neon', value: '#d966ff', color: '#d966ff' },
  { labelKey: 'mint', value: '#70e0a5', color: '#70e0a5' },
] as const;

export interface CanvasGenerationModel {
  entryId?: string;
  id: string;
  name: string;
  modelId?: string;
  provider?: string;
  supportedAspectRatios?: string[];
  supportedResolutions?: string[];
  supportedDurations?: number[];
}

/** 读取设置页的文本与多模态模型选项。 */
export function loadCanvasChatModels(): CanvasGenerationModel[] {
  const configured = modalityPickerSelections('chat');
  if (configured) {
    return configured.map((item) => ({
      id: item.id,
      name: item.name,
      modelId: item.modelId,
      provider: item.provider,
    }));
  }
  return getEnabledMultimodalModelsFromSettings(readWorkflowModelsFromStorage(), 'assistant')
    .filter((item) => typeof item.id === 'string' && item.id)
    .sort((a, b) => compareModelDisplayOrder(a.id, b.id))
    .map((item) => ({
      id: String(item.id),
      name: typeof item.name === 'string' && item.name ? item.name : String(item.id),
      modelId: String(item.id),
      provider: item.provider,
    }));
}

/** 解析当前多模态节点实际使用的模型（优先当前节点 -> 上游文本节点继承 -> 默认旗舰多模态模型 -> 列表首项）。 */
export function resolveCanvasChatModel(
  models: CanvasGenerationModel[],
  preferred?: string,
  fallbackUpstream?: string,
): CanvasGenerationModel | undefined {
  const candidates = [preferred, fallbackUpstream, DEFAULT_MULTIMODAL_MODEL_ID].filter(
    (v): v is string => Boolean(v && v.trim()),
  );
  for (const target of candidates) {
    const match = models.find((item) => item.id === target || item.modelId === target);
    if (match) return match;
  }
  return models[0];
}

export function selectCanvasDrawingModel(node: CanvasNode, preferred: string, models: CanvasGenerationModel[]) {
  const resultModel = node.resultModelRunId ? node.runs?.find(run => run.id === node.resultModelRunId) : undefined;
  const selectionMatch = (model: CanvasGenerationModel) => model.id === preferred || model.entryId === preferred;
  const matchedModel = resultModel?.modelRouteKey
    ? models.find(m => (m.entryId ?? m.id) === preferred && (!resultModel.model || m.modelId === resultModel.model))
    : models.find(selectionMatch) ?? models.find(m => m.modelId === preferred);
  const kind = node.generationKind === 'video' ? 'video' : 'image';
  const storedModel = preferred || '';
  const usableStoredModel = node.studioSubType !== 'motion-control' && !models.length
    && isModelAvailableForModality(kind, upstreamModalityModelId(kind, storedModel));
  // A saved channel entry can disappear when its model is retired or the channel is removed.
  // Catalog defaults can still select an available model when opening an unconfigured template.
  const unavailableImageRoute = kind === 'image' && node.drawing?.model && matchedModel?.id !== storedModel
    && (findConfiguredModalityModel(storedModel) || !getSelectableModel(storedModel, 'image'))
    && resolveConfiguredModalitySelection('image', storedModel) === null;
  return resultModel ? matchedModel?.id || '' : unavailableImageRoute ? storedModel
    : matchedModel?.id || models[0]?.id || (usableStoredModel ? storedModel : '');
}

/** Preserve configured channel IDs so the picker and dispatch resolve one route. */
export function loadCanvasGenerationModels(video = false, motionOnly = false): CanvasGenerationModel[] {
  if (motionOnly) {
    // Motion Control still has its own API and uses previously configured routes.
    const videoSelections = modalityPickerSelections('video') ?? [];
    return selectableMotionControlModels(readStoredModalityModels('video'), getGatewayClientBaseUrl)
      .map(item => ({
        id: item.id,
        name: item.name,
        modelId: item.modelId,
        provider: videoSelections.find(sel => sel.id === item.id || sel.modelId === item.modelId)?.provider,
      }));
  }
  const configured = modalityPickerSelections(video ? 'video' : 'image');
  if (configured)
    return configured.map((item) => {
      const profile = video ? getVideoModelById(item.modelId, getGatewayClientBaseUrl(item.id)) : undefined;
      return {
        id: item.id,
        entryId: item.entryId,
        name: item.name,
        modelId: item.modelId,
        provider: item.provider,
        supportedAspectRatios: profile?.supportedAspectRatios,
        supportedResolutions: profile?.supportedResolutions,
        supportedDurations: profile?.supportedDurations,
      };
    });
  return (video ? getEnabledVideoModelsFromSettings : getEnabledImageModelsFromSettings)(readWorkflowModelsFromStorage())
    .filter((item) => typeof item.id === 'string' && item.id)
    .sort((a, b) => compareModelDisplayOrder(a.id, b.id))
    .map((item) => ({
      id: String(item.id),
      name: typeof item.name === 'string' ? item.name : String(item.id),
      modelId: String(item.id),
      provider: video ? undefined : item.provider,
      supportedAspectRatios: 'supportedAspectRatios' in item ? item.supportedAspectRatios : undefined,
      supportedResolutions: 'supportedResolutions' in item ? item.supportedResolutions : undefined,
      supportedDurations: 'supportedDurations' in item ? item.supportedDurations : undefined,
    }));
}

// The 64 MiB multipart request limit also counts headers and form fields.
export const canvasMediaUploadLimitMb = { image: 30, video: 63, audio: 31 };

export function canvasMediaKind(file: File): 'video' | 'audio' | 'image' | undefined {
  if (/^(video|audio|image)\//.test(file.type)) {
    if (file.type.startsWith('video/')) return 'video';
    if (file.type.startsWith('audio/')) return 'audio';
    return 'image';
  }
  if (/\.(mp4|webm|mov|mkv|avi|flv|m4v)$/i.test(file.name)) return 'video';
  if (/\.(mp3|wav|m4a|aac|ogg|flac|opus)$/i.test(file.name)) return 'audio';
  if (/\.(png|jpe?g|webp|gif|avif|bmp|svg)$/i.test(file.name)) return 'image';
}

function cardSize(isVideo: boolean, width: number, height: number) {
  const ratio = width > 0 && height > 0 ? width / height : 1;
  if (isVideo) {
    const cardWidth = ratio >= 1 ? 360 : 280;
    return { width: cardWidth, height: Math.round(cardWidth / ratio) };
  }
  return { width: 300, height: Math.round(300 / ratio) };
}

export async function persistCanvasMedia(file: File, viewCenterX: number, viewCenterY: number, signal?: AbortSignal): Promise<Omit<CanvasNode, 'id' | 'createdAt'>> {
  signal?.throwIfAborted();
  const kind = canvasMediaKind(file);
  if (!kind) throw new Error('请选择图片、视频或音频文件');
  const isVideo = kind === 'video';
  const isAudio = kind === 'audio';
  const limit = canvasMediaUploadLimitMb[kind];
  if (file.size > limit * 1024 * 1024) {
    throw new LocalizedServiceError({ key: 'canvasMedia.uploadSizeLimit', params: { size: limit } });
  }

  let resultWidth: number | undefined;
  let resultHeight: number | undefined;
  let thumbnailUrl: string | undefined;
  if (isVideo) {
    const meta = await extractVideoMetadataFromFile(file);
    resultWidth = meta.width;
    resultHeight = meta.height;
    thumbnailUrl = meta.thumbnailUrl;
  } else if (!isAudio) {
    const meta = await extractImageDimensionsFromFile(file);
    resultWidth = meta.width;
    resultHeight = meta.height;
  }

  const form = new FormData();
  form.append('file', file);
  form.append('category', isVideo ? 'generated/videos' : 'assets');
  form.append('customConfig', JSON.stringify(readClientStorageConfig()));
  const res = await apiFetch('/api/assets/storage/upload', { method: 'POST', headers: storageConfigHeaders(), body: form, signal });
  if (res.status === 413) throw new LocalizedServiceError({ key: 'canvasMedia.uploadRequestTooLarge', status: 413 });
  const data = await res.json();
  if (!res.ok || !data.success || !data.url || /^(data:|blob:)/.test(data.url)) throw new Error(data.error || '媒体保存失败');
  const display =
    resultWidth && resultHeight
      ? cardSize(isVideo, resultWidth, resultHeight)
      : { width: 300, height: isVideo ? 480 : 400 };
  return {
    missingMedia: false,
    type: isAudio ? ('audio' as const) : isVideo ? ('video' as const) : ('image' as const),
    originalFileName: file.name,
    title: file.name.replace(/\.[^/.]+$/, '') || '本地素材',
    ...(isAudio ? { audioUrl: data.url } : isVideo ? { videoUrl: data.url, imageUrl: thumbnailUrl } : { imageUrl: data.url }),
    x: Math.round(viewCenterX - display.width / 2),
    y: Math.round(viewCenterY - display.height / 2),
    width: display.width,
    height: display.height,
    resultWidth,
    resultHeight,
  };
}

export async function mediaData(url: string, kind: 'image' | 'video' | 'audio', signal: AbortSignal) {
  const response = await fetch(proxyMediaUrl(url, { asVideo: kind === 'video', asAudio: kind === 'audio' }), { signal });
  if (!response.ok) throw new Error('无法读取已连接的参考图');
  const blob = await response.blob();
  const supported = {
    image: ['image/png', 'image/jpeg', 'image/webp'],
    video: ['video/mp4', 'video/webm', 'video/quicktime'],
    audio: ['audio/mpeg', 'audio/wav', 'audio/ogg'],
  };
  if (blob.size > 6 * 1024 * 1024 || !supported[kind].includes(blob.type)) {
    throw new Error('参考素材格式不支持或超过 6 MB');
  }
  return new Promise<string>((resolve, reject) => {
    startBlobDataUrlRead(blob, reader => resolve(String(reader.result)), () => reject(new Error('读取参考图失败')));
  });
}

const LIGHT_DIR_MAP: Record<string, string> = {
  left: '左侧',
  top: '顶部',
  right: '右侧',
  front: '前方',
  bottom: '底部',
  back: '后方',
};

const ANGLE_PRESET_MAP: Record<string, string> = {
  custom: '自定义',
  fisheye: '鱼眼视角',
  tilted: '倾斜视角',
  'front-high': '正面俯拍',
  'front-low': '正面仰拍',
  'pano-high': '全景俯拍',
  back: '背面视角',
};

function derivedPlacement(source: CanvasNode, options: { model?: string; quality?: string; aspectRatio?: string }) {
  const quality =
    options.quality === '512px' ? '512px'
    : options.quality === '1K' || options.quality === 'low'
      ? 'low'
      : options.quality === '4K' || options.quality === 'high'
        ? 'high'
        : 'medium';
  return {
    type: 'drawing' as const,
    generationKind: 'image' as const,
    drawing: {
      model: options.model || '',
      quality,
      aspect: options.aspectRatio || 'smart',
      count: 1,
      references: source.imageUrl ? [source.imageUrl] : [],
    },
    x: source.x + source.width + 48,
    y: source.y,
    width: source.width,
    height: source.height,
    referenceImageUrl: source.imageUrl,
  };
}

export function buildLightingDerivedNode(
  source: CanvasNode,
  params: LightingParams,
  options?: { model?: string; quality?: string; aspectRatio?: string },
) {
  const selectedModel = options?.model || params.model;
  const dirName = LIGHT_DIR_MAP[params.mainLight] || params.mainLight;
  const lightDesc = `主光:${dirName}, 光源位置:(${params.lightCoords.x}%, ${params.lightCoords.y}%), 亮度:${params.brightness}%, 光色:${params.color === 'original' ? '白光' : params.color}, 轮廓光:${params.rimLight ? '开启' : '关闭'}, 智能光照:${params.smartMode ? '开启' : '关闭'}`;
  return {
    ...derivedPlacement(source, { ...params, ...options }),
    title: `${source.title || (source.type === 'video' ? '视频素材' : '图片素材')} (打光)`,
    content: `以 @图片1 为参考，保持主体身份、形状、材质与构图，重新生成指定光照的图片。${lightDesc}。光源坐标以${params.viewMode === 'front' ? '正面' : '透视'}视图为准，真实呈现光影和反射。`,
    model: selectedModel,
  };
}

export function buildMultiAngleDerivedNode(
  source: CanvasNode,
  params: MultiAngleParams,
  options?: { model?: string; quality?: string; aspectRatio?: string },
) {
  const selectedModel = options?.model || params.model;
  const angleLabel = ANGLE_PRESET_MAP[params.preset] || '多角度';
  const angleDesc = `视角:${angleLabel}, 水平环绕:${params.azimuth}°, 垂直俯仰:${params.elevation}°, 景别:${params.shotScale}${params.promptEnabled && params.prompt ? `, 补充要求:${params.prompt}` : ''}`;
  return {
    ...derivedPlacement(source, { ...params, ...options }),
    title: `${source.title || (source.type === 'video' ? '视频素材' : '图片素材')} (${angleLabel})`,
    content: `以 @图片1 为参考，保持主体身份、形状与材质，生成同一主体的新镜头角度。${angleDesc}。0° 水平角为正面，180° 为背面；正俯仰为俯视，负俯仰为仰视。`,
    model: selectedModel,
  };
}
