import type { AiModelCatalogItem } from '@/services/manage/types';

export const VIDEO_RESOLUTION_LABELS: Record<string, string> = {
  '480P': '480P 标清',
  '720P': '720P 高清',
  '1080P': '1080P 全高清',
  '4K': '4K 超清',
};

export const IMAGE_RESOLUTION_LABELS: Record<string, string> = {
  '1K': '1K 标准',
  '2K': '2K 高清',
  '4K': '4K 超清',
  '8K': '8K 旗舰超清',
};

export const ASPECT_RATIO_LABELS: Record<string, string> = {
  '9:16': '9:16 竖屏全屏',
  '16:9': '16:9 横屏宽幅',
  '3:4': '3:4 竖版封面',
  '4:3': '4:3 横版图文',
  '1:1': '1:1 方形比例',
  '2:3': '2:3 竖版海报',
  '3:2': '3:2 横版摄影',
  '4:5': '4:5 竖版主图',
  '5:4': '5:4 横版主图',
  '21:9': '21:9 电影宽屏',
  '9:21': '9:21 竖版超长',
  adaptive: '自适应参考图',
};

export const IMAGE_QUALITY_OPTIONS = [
  { label: '高清画质 (high)', value: 'high' },
  { label: '均衡画质 (medium)', value: 'medium' },
  { label: '极速出图 (low)', value: 'low' },
];

export const ALL_VIDEO_RESOLUTION_OPTIONS = [
  { label: '480P 标清', value: '480P' },
  { label: '720P 高清', value: '720P' },
  { label: '1080P 全高清', value: '1080P' },
  { label: '4K 超清', value: '4K' },
];

export const ALL_IMAGE_RESOLUTION_OPTIONS = [
  { label: '1K 标准', value: '1K' },
  { label: '2K 高清', value: '2K' },
  { label: '4K 超清', value: '4K' },
  { label: '8K 旗舰超清', value: '8K' },
];

export const ALL_ASPECT_RATIO_OPTIONS = Object.entries(ASPECT_RATIO_LABELS).map(
  ([value, label]) => ({ value, label }),
);

const GPT_IMAGE_PIXEL_MAP: Record<string, Record<string, string>> = {
  '1K': {
    '1:1': '1024×1024',
    '3:4': '960×1280',
    '4:3': '1280×960',
    '9:16': '864×1536',
    '16:9': '1536×864',
    '2:3': '1024×1536',
    '3:2': '1536×1024',
    '4:5': '1024×1280',
    '5:4': '1280×1024',
    '21:9': '1536×640',
  },
  '2K': {
    '1:1': '2048×2048',
    '3:4': '1536×2048',
    '4:3': '2048×1536',
    '9:16': '1152×2048',
    '16:9': '2048×1152',
    '2:3': '1360×2048',
    '3:2': '2048×1360',
    '4:5': '1632×2048',
    '5:4': '2048×1632',
    '21:9': '2048×864',
  },
  '4K': {
    '1:1': '2880×2880',
    '3:4': '2400×3200',
    '4:3': '3200×2400',
    '9:16': '2160×3840',
    '16:9': '3840×2160',
    '2:3': '2304×3456',
    '3:2': '3456×2304',
    '4:5': '2560×3200',
    '5:4': '3200×2560',
    '21:9': '3840×1648',
  },
};

const SEEDREAM_PIXEL_MAP: Record<string, Record<string, string>> = {
  '1K': {
    '1:1': '1024×1024',
    '3:4': '864×1152',
    '4:3': '1152×864',
    '9:16': '720×1280',
    '16:9': '1280×720',
    '2:3': '832×1248',
    '3:2': '1248×832',
    '21:9': '1512×648',
  },
  '2K': {
    '1:1': '2048×2048',
    '3:4': '1536×2048',
    '4:3': '2048×1536',
    '9:16': '1152×2048',
    '16:9': '2048×1152',
    '2:3': '1360×2048',
    '3:2': '2048×1360',
    '21:9': '2048×864',
  },
};

const CLOUD_GPU_PIXEL_MAP: Record<string, Record<string, string>> = {
  '1K': {
    '1:1': '1024×1024',
    '3:4': '960×1280',
    '4:3': '1280×960',
    '16:9': '1536×864',
    '9:16': '864×1536',
    '3:2': '1536×1024',
    '2:3': '1024×1536',
    '21:9': '1536×656',
    '9:21': '656×1536',
  },
  '2K': {
    '1:1': '2048×2048',
    '3:4': '1536×2048',
    '4:3': '2048×1536',
    '16:9': '2048×1152',
    '9:16': '1152×2048',
    '3:2': '2304×1536',
    '2:3': '1536×2304',
    '21:9': '2560×1088',
    '9:21': '1088×2560',
  },
  '4K': {
    '1:1': '2880×2880',
    '3:4': '2400×3200',
    '4:3': '3200×2400',
    '16:9': '3840×2160',
    '9:16': '2160×3840',
    '3:2': '3456×2304',
    '2:3': '2304×3456',
    '21:9': '3840×1648',
    '9:21': '1648×3840',
  },
};

function isCloudGpuSelfHostImageModel(modelId?: string): boolean {
  const id = (modelId || '').trim().toLowerCase();
  if (!id) return false;
  const leaf = id.includes(':') ? id.slice(id.indexOf(':') + 1) : id;
  return (
    leaf === 'minimax-h3-image' ||
    leaf === 'minimax-h3' ||
    leaf === 'moss-image-sft' ||
    leaf === 'moss-image' ||
    leaf === 'qwen-image-2.1-turbo' ||
    leaf === 'qwen-image-2.1' ||
    leaf === 'qwen21' ||
    leaf === 'flux.2-klein-4b' ||
    leaf === 'flux2-klein-4b' ||
    leaf === 'flux.2-klein'
  );
}

function asStringArray(raw: unknown): string[] {
  if (!Array.isArray(raw)) return [];
  return raw.map((v) => String(v || '').trim()).filter(Boolean);
}

/** 读取或推断模型支持的全部输出分辨率档位（magi-2 仅 1080P，其余视频支持 480P/720P 等多档位） */
export function getModelSupportedResolutions(
  model?: Partial<AiModelCatalogItem> | null,
): string[] {
  if (!model) return [];
  const id = (model.modelId || '').toLowerCase();
  if (model.modality === 'video' && (id === 'magi-2' || id === 'magi2')) {
    return ['1080P'];
  }
  const specRes = asStringArray(model.spec?.resolutions).map((s) =>
    s.toUpperCase(),
  );
  if (specRes.length > 0) return specRes;
  if (model.fixedResolution?.trim()) {
    return [model.fixedResolution.trim().toUpperCase()];
  }
  if (model.modality === 'image') {
    if (id.includes('seedream')) return ['1K', '2K'];
    if (isCloudGpuSelfHostImageModel(id)) return ['1K', '2K', '4K'];
    return ['1K', '2K', '4K'];
  }
  if (model.modality === 'video') {
    if (id.includes('fast') || id.includes('mini')) return ['480P', '720P'];
    if (id.includes('2-0-260128') || id.includes('2.0')) {
      return ['480P', '720P', '1080P', '4K'];
    }
    if (id.includes('minimax') || id === 'h3') return ['720P', '1080P'];
    return ['480P', '720P', '1080P'];
  }
  return [];
}

/** 获取模型默认推荐分辨率 */
export function getModelDefaultResolution(
  model?: Partial<AiModelCatalogItem> | null,
): string {
  const supported = getModelSupportedResolutions(model);
  if (supported.length === 0) return '';
  const def =
    typeof model?.spec?.defaultResolution === 'string'
      ? model.spec.defaultResolution.trim().toUpperCase()
      : '';
  if (def && supported.includes(def)) return def;
  if (model?.modality === 'video') {
    return supported.includes('720P') ? '720P' : supported[0];
  }
  return supported.includes('2K') ? '2K' : supported[0];
}

/** 获取模型支持的画幅比例清单 */
export function getModelSupportedRatios(
  model?: Partial<AiModelCatalogItem> | null,
): string[] {
  if (!model) return ['1:1', '3:4', '4:3', '9:16', '16:9'];
  const specRatios = asStringArray(model.spec?.aspectRatios);
  if (specRatios.length > 0) return specRatios;
  const id = (model.modelId || '').toLowerCase();
  if (model.modality === 'image') {
    if (id.includes('seedream')) {
      return ['1:1', '3:4', '4:3', '9:16', '16:9', '2:3', '3:2', '21:9'];
    }
    return [
      '1:1',
      '3:4',
      '4:3',
      '9:16',
      '16:9',
      '2:3',
      '3:2',
      '4:5',
      '5:4',
      '21:9',
    ];
  }
  if (model.modality === 'video') {
    if (id === 'magi-2' || id === 'magi2' || id.includes('minimax')) {
      return ['16:9', '9:16', '1:1', '4:3', '3:4', '21:9'];
    }
    return ['9:16', '16:9', '1:1', '3:4', '4:3', '21:9', 'adaptive'];
  }
  return [];
}

/** 获取视频模型的支持时长范围与下拉选项 */
export function getModelDurationMeta(
  model?: Partial<AiModelCatalogItem> | null,
): {
  min: number;
  max: number;
  defaultDuration: number;
  options: number[];
} {
  const minRaw = Number(model?.spec?.minDuration || 0);
  const maxRaw = Number(model?.spec?.maxDuration || 0);
  const defRaw = Number(model?.spec?.defaultDuration || 5);
  const min = minRaw > 0 ? minRaw : 4;
  const max = maxRaw > 0 ? maxRaw : 15;
  const presets = [2, 4, 5, 6, 8, 10, 12, 15, 20, 30];
  const options = presets.filter((d) => d >= min && d <= max);
  if (options.length === 0) options.push(defRaw || 5);
  return {
    min,
    max,
    defaultDuration: options.includes(defRaw) ? defRaw : options[0],
    options,
  };
}

/** 实时计算图像模型在指定分辨率档位 + 比例下的输出像素预览 */
export function resolveImagePixelPreview(
  modelId?: string,
  resolution?: string,
  aspectRatio?: string,
): string {
  const id = (modelId || '').toLowerCase();
  const res = (resolution || '2K').toUpperCase();
  const ar = aspectRatio || '3:4';
  if (isCloudGpuSelfHostImageModel(id)) {
    const tier = CLOUD_GPU_PIXEL_MAP[res] || CLOUD_GPU_PIXEL_MAP['2K'];
    return tier[ar] || tier['3:4'] || '1536×2048';
  }
  if (id.includes('gpt-image')) {
    const tier = GPT_IMAGE_PIXEL_MAP[res] || GPT_IMAGE_PIXEL_MAP['4K'];
    return tier[ar] || tier['3:4'] || '2400×3200';
  }
  if (id.includes('nano-banana') && res === '8K') {
    const banana8kMap: Record<string, string> = {
      '1:1': '8192×8192',
      '3:4': '7008×9344',
      '4:3': '9344×7008',
      '9:16': '6144×10880',
      '16:9': '10880×6144',
    };
    return banana8kMap[ar] || '7008×9344';
  }
  if (id.includes('nano-banana') && res === '4K') {
    const banana4kMap: Record<string, string> = {
      '1:1': '4096×4096',
      '3:4': '3504×4672',
      '4:3': '4672×3504',
      '9:16': '3072×5440',
      '16:9': '5440×3072',
    };
    return banana4kMap[ar] || '3504×4672';
  }
  const tier = SEEDREAM_PIXEL_MAP[res] || SEEDREAM_PIXEL_MAP['2K'];
  return tier[ar] || tier['3:4'] || '1536×2048';
}

export function formatResolutionLabel(res: string): string {
  const u = (res || '').toUpperCase();
  return VIDEO_RESOLUTION_LABELS[u] || IMAGE_RESOLUTION_LABELS[u] || u;
}

export function formatAspectRatioLabel(ratio: string): string {
  return ASPECT_RATIO_LABELS[ratio] || ratio;
}
