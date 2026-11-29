import { useAppStore } from '@client/store';
import type { AgentBatchBindings } from '@client/shared/agent/AgentBatchProvider';
import {
  currentBatchSettings as resolveBatchSettings,
  executeGenerationBatchAction as executeBatchAction,
  readGenerationBatchReceipts as readBatchReceipts,
  submitGenerationBatch as submitBatch,
  type GenerationBatchRequest,
} from '@client/shared/agent/dispatchGenerationBatch';
import type { GenerationPromptSource } from '@client/shared/agent/generationBatchSources';
import { persistDrawingStateToStorage, readStoredDrawingBatchReceipts } from './persist/generation';

export const agentBatchBindings: AgentBatchBindings = {
  useSelection: useAppStore,
  readState: () => useAppStore.getState(),
  readReceipts: readStoredDrawingBatchReceipts,
  commitBatch(tasks, sessions, currentId, receipt) {
    persistDrawingStateToStorage(tasks, sessions, currentId, { force: true, batchReceipt: receipt });
    useAppStore.setState({ sessions, generationTasks: tasks });
  },
};

export const currentBatchSettings = () => resolveBatchSettings(agentBatchBindings.readState());
export const readGenerationBatchReceipts = (sourceId: string) => readBatchReceipts(agentBatchBindings, sourceId);
export const executeGenerationBatchAction = (action: Record<string, unknown>, kind: GenerationPromptSource['kind'], sessionId: string, userText: string, signal?: AbortSignal) =>
  executeBatchAction(agentBatchBindings, action, kind, sessionId, userText, signal);
export const submitGenerationBatch = (request: GenerationBatchRequest, signal?: AbortSignal) =>
  submitBatch(agentBatchBindings, request, signal);
