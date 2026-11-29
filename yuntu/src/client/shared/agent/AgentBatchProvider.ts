import { createContext, useContext } from 'react';
import type { AssistantMessage, ChatSession, GenerationTask } from '@client/shared/media/creationTypes';
import type { PromptDraftState } from '@client/shared/prompt-bar/promptDraftState';
import type { AppView } from '@client/shared/workspace/appView';
import type { GenerationBatchReceipt } from './agentHistoryTypes';

export type BatchPreferenceState = Pick<PromptDraftState,
  'quickModel' | 'quickQuality' | 'quickAspectId' | 'quickVideoModel' | 'quickVideoAspectId'
  | 'quickVideoResolution' | 'quickVideoDuration' | 'quickVideoRefMode' | 'quickVideoContextIrEnabled'>;

interface AgentBatchState extends BatchPreferenceState {
  sessions: ChatSession[];
  generationTasks: GenerationTask[];
  generationHistoryReady: boolean;
  currentView: AppView;
  currentSessionId: string;
  assistantSessions: { id: string; messages: AssistantMessage[] }[];
  currentAssistantSessionId: string;
  updateGenerationTask: (id: string, updates: Partial<GenerationTask>) => void;
}

export interface AgentBatchActions {
  readState: () => AgentBatchState;
  readReceipts: () => unknown;
  commitBatch: (tasks: GenerationTask[], sessions: ChatSession[], currentId: string, receipt: GenerationBatchReceipt) => void;
}

interface AgentBatchUIState extends AgentBatchState {
  switchSession: (id: string) => void;
  setCurrentView: (view: AppView) => void;
  setIsAssistantOpen: (open: boolean) => void;
  setPreviewTask: (task: GenerationTask) => void;
}

export interface AgentBatchBindings extends AgentBatchActions {
  readState: () => AgentBatchUIState;
  useSelection: <T>(selector: (state: AgentBatchUIState) => T) => T;
}

const AgentBatchContext = createContext<AgentBatchBindings | null>(null);

export const AgentBatchProvider = AgentBatchContext.Provider;

export function useAgentBatchBindings() {
  const bindings = useContext(AgentBatchContext);
  if (!bindings) throw new Error('AgentBatchProvider is missing');
  return bindings;
}
