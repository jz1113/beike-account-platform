import { browserStorage } from '@client/shared/config/runtime';
import { findConfiguredModalityModel } from './modalityPreferences';
import { isPlatformCloudRoute, stripPlatformCloudPrefix } from '@shared/domain/models/platformRelayCatalog';
import { configuredTextProtocol, resolveTextProtocol, type TextProtocol } from '@shared/domain/models/deepseek';


function stripTextRoute(id: string): string {
  return id.replace(/^(?:cloud:|openai-responses:|deepseek-official:)/i, '');
}


/** Resolve by selection ID first so duplicate upstream IDs keep their channel and explicit protocol. */
export function selectedTextModel(selection: string): { modelId: string; textProtocol?: TextProtocol; apiTemplate?: string } {
  if (isPlatformCloudRoute(selection)) {
    return { modelId: stripPlatformCloudPrefix(selection) };
  }
  const modality = findConfiguredModalityModel(selection);
  if (modality) return { modelId: modality.modelId, textProtocol: configuredTextProtocol(modality), apiTemplate: modality.apiTemplate };
  try {
    const models: unknown = JSON.parse(browserStorage()?.getItem('custom_models') || '[]');
    if (Array.isArray(models)) {
      const model = models.find(item => item?.routeId === selection) || models.find(item => item?.id === selection);
      if (model) return { modelId: stripTextRoute(model.id), textProtocol: configuredTextProtocol(model), apiTemplate: model.apiTemplate };
    }
  } catch { /* Malformed storage does not override protocol inference. */ }
  return { modelId: stripTextRoute(selection) };
}


export function selectedTextProtocol(selection: string, preference?: TextProtocol) {
  if (selection.startsWith('openai-responses:')) return 'openai';
  const model = selectedTextModel(selection);
  return resolveTextProtocol(model.modelId, preference || model.textProtocol || (model.apiTemplate === 'responses' ? 'openai' : undefined));
}