import { repairWorkflowModelId, upstreamModelId } from './workflowModels';
import { canonicalModelId } from './modelCatalog';

export function resolveEnabledModelId(storedId: string | null | undefined, models: readonly { id: string }[]): string {
  if (!storedId) return models[0]?.id || '';
  // 1. 精确匹配
  const exact = models.find(model => model.id === storedId || model.id.toLowerCase() === storedId.toLowerCase());
  if (exact) return exact.id;

  // 2. 去除前缀和别名后的规范化核心 ID 双向比对
  const cleanStored = upstreamModelId(storedId).trim().toLowerCase();
  const canonicalStored = canonicalModelId(cleanStored).toLowerCase();
  const repairedStored = repairWorkflowModelId(cleanStored).toLowerCase();

  const matched = models.find((model) => {
    const rawId = model.id.toLowerCase();
    const cleanModel = upstreamModelId(model.id).trim().toLowerCase();
    const canonicalModel = canonicalModelId(cleanModel).toLowerCase();
    const repairedModel = repairWorkflowModelId(cleanModel).toLowerCase();

    return (
      cleanModel === cleanStored ||
      canonicalModel === canonicalStored ||
      repairedModel === repairedStored ||
      rawId === `openai-responses:${cleanStored}` ||
      rawId === `openai-responses:${repairedStored}` ||
      rawId === `openai-responses:${canonicalStored}` ||
      `openai-responses:${rawId}` === cleanStored
    );
  });

  return matched?.id || models[0]?.id || '';
}

export interface WorkflowDefaults { vision: string; assistant: string; image: string; video: string }
