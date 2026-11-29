import { APPROVED_MODELS, canonicalModelId } from '@shared/domain/model-registry/modelRegistry';

// 显示名称与后端、设置页共用同一份模型目录，上游路由 ID 保持原样。
const labels = new Map(APPROVED_MODELS.map(model => [model.id.toLowerCase(), model.name]));

export function modelDisplayIdentity(modelId: string): string {
  const canonical = canonicalModelId(modelId);
  const key = typeof canonical === 'string' ? canonical.toLowerCase() : '';
  return labels.has(key) ? key : modelId.trim().toLowerCase();
}

export function getModelDisplayName(modelId: string | undefined): string | undefined {
  return modelId ? labels.get(modelDisplayIdentity(modelId)) : undefined;
}
