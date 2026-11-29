import { listSelectableModels, vendorLabel } from '@shared/domain/models/modelCatalog';

export interface CategoryItem {
  id: string;
  name: string;
  isCustom?: boolean;
}

export const DEFAULT_CATEGORIES: CategoryItem[] = [
  { id: 'digital_3c', name: '📱 手机数码 / 电脑办公' },
  { id: 'jewelry_luxury', name: '💎 珠宝首饰' },
  { id: 'general', name: '🌐 通用生活买家秀' }
];

interface VisionModel {
  id: string;
  name: string;
  shortName: string;
  provider: string;
  badge?: string;
  description?: string;
}

export const VISION_MODELS: VisionModel[] = listSelectableModels('multimodal').map((m) => ({
  id: m.id,
  name: m.name,
  shortName: m.shortName,
  provider: vendorLabel(m.vendor),
  badge: m.badge,
  description: m.description,
}));
