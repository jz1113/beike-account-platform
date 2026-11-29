import { isRetiredModel, modelSelectionLeaf } from '@shared/domain/model-registry/modelRegistry';
import { imageResolutionRouteBaseId } from '@shared/domain/model-registry/imageModelSpecs';
import type { ModalityStorageKind } from './modalityDefaults';
import { parseModelDetails } from './modelParsing';

export function isModelAvailableForModality(kind: ModalityStorageKind, modelId: string): boolean {
  if (kind === 'chat') return isMultimodalModelAvailable(modelId);
  if (isRetiredModel(modelId)) return false;
  const id = modelSelectionLeaf(modelId).toLowerCase();
  if (kind === 'image') {
    const base = imageResolutionRouteBaseId(id) ?? id;
    const gptSizeRoute = base.startsWith('gpt-image-') && /[-_](?:2k|4k)(?=[-_.]|$)/.test(id);
    return !gptSizeRoute;
  }
  return true;
}

/** The selectable models for new work. Routing metadata remains available for saved tasks. */
export function isMultimodalModelAvailable(modelId: string): boolean {
  if (isRetiredModel(modelId)) return false;
  const raw = modelId.trim().toLowerCase();
  const id = modelSelectionLeaf(raw.replace(/^openai-responses:/, ''))
    .replace(/^fal-vision-/, '')
    .replace(/^(?:openai-(?=(?:chat)?gpt-)|google-(?=gemini-)|anthropic-(?=claude-))/, '');
  if (/^(?:xiaomi|mimo)(?=[-_.:]|v?\d|$)/.test(id) || /(?:^|\/)xiaomi\//.test(raw)) return false;
  if (/^(?:gpt|chatgpt)[-_]5[._-]6(?=[-_:.]|$)/.test(id)) return false;
  if (/^gemini[-_]3[._-]7(?=[-_:.]|$)/.test(id)) return false;
  if (/^deepseek(?=[-_:]|$)/.test(id)) return id === 'deepseek-v4.1-flash-1017';
  if (/^claude[-_]/.test(id)) {
    const { versionScore, isArchived } = parseModelDetails(id, 'chat');
    return !isArchived && (versionScore === 0 || versionScore >= 501);
  }
  return true;
}
