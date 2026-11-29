import { createContext, useContext } from 'react';
import type { AssistantSkill } from '@shared/domain/assistant/skills/types';
import type { SkillLibrary } from '@shared/domain/skills/library';
import type { ChatSession, GenerationTask } from '@client/shared/media/creationTypes';
import type { AppView } from '@client/shared/workspace/appView';
import type { PromptDraftState } from './promptDraftState';

export interface PromptBarState extends PromptDraftState {
  currentView: AppView;
  setCurrentView: (view: AppView) => void;
  navigateToSettings: (section?: string) => void;
  images: { url: string; selected: boolean; type: 'main' | 'sku' | 'detail' }[];
  sessions: ChatSession[];
  generationTasks: GenerationTask[];
  currentSessionId: string;
  addBatchGenerationTasks: (tasks: GenerationTask[], customTitle?: string, isNewSession?: boolean) => void;
  assistantModel: string;
  setAssistantModel: (model: string) => void;
  activeAssistantSkillId: string | null;
  assistantCustomSkills: AssistantSkill[];
  disabledBuiltinSkillIds?: string[];
  canManagePlatformSkills?: boolean;
  getActiveAssistantSkill: () => AssistantSkill | null;
  setActiveAssistantSkillId: (id: string | null) => void;
  addAssistantSkill: (skill: AssistantSkill) => Promise<void>;
  deleteAssistantSkill: (id: string) => Promise<void>;
  refreshAssistantSkills: () => Promise<SkillLibrary>;
  creationSkillOverrides: Record<string, string>;
  setCreationSkillOverrides: (overrides: Record<string, string>) => void;
}

type DraftPatch = Partial<Pick<PromptDraftState,
  'quickRefImage' | 'quickRefImages' | 'quickVideoAudioRefs' | 'quickVideoFirstFrame'
  | 'quickVideoLastFrame' | 'quickVideoMultiFrames' | 'quickVideoRefMode'>>;

export interface PromptBarBindings {
  useSelection: <T>(selector: (state: PromptBarState) => T) => T;
  readState: () => PromptBarState;
  patchDraft: (patch: DraftPatch | ((state: PromptDraftState) => DraftPatch)) => void;
}

const PromptBarContext = createContext<PromptBarBindings | null>(null);

export const PromptBarProvider = PromptBarContext.Provider;

export function usePromptBarBindings() {
  const bindings = useContext(PromptBarContext);
  if (!bindings) throw new Error('PromptBarProvider is missing');
  return bindings;
}
