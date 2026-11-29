import * as rules from '@shared/domain/assistant/reasoning';
import { selectedTextModel, selectedTextProtocol } from './modelSelection';
import { isDeepSeekRoute, type TextProtocol } from '@shared/domain/models/deepseek';
export function reasoningCapability(selection: string, protocol?: TextProtocol) {
  return rules.reasoningCapability(isDeepSeekRoute(selection) ? selection : selectedTextModel(selection).modelId, selectedTextProtocol(selection, protocol));
}
export function normalizeReasoningEffort(selection: string, value: unknown, protocol?: TextProtocol): rules.ReasoningEffort {
  return rules.normalizeReasoningEffort(isDeepSeekRoute(selection) ? selection : selectedTextModel(selection).modelId, value, selectedTextProtocol(selection, protocol));
}
