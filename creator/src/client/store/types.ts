import type { PromptDraftState } from '@client/shared/prompt-bar/promptDraftState';
import type { AssistantSkill } from '@shared/domain/assistant/skills/types';
import type { SkillLibrary } from '@shared/domain/skills/library';
import type { ProductWidgetData } from '@client/store/appStoreTypes';
import type {
  AssistantMessage,
  AssistantSession,
  ChatSession,
  GenerationTask,
  MediaAttachment,
} from '@client/store/appStoreTypes';
import type { AppView } from '@client/store/appView';

export type { AppView } from '@client/store/appView';

export type ImageCategoryType = 'main' | 'sku' | 'detail';

export interface ProductImage {
  url: string;
  type: ImageCategoryType;
  selected: boolean;
}

export interface ProductData {
  id?: string;
  itemId?: string;
  skuId?: string;
  title: string;
  platform?: string;
  price?: string | number;
  picUrl?: string;
  detailUrls?: string;
  props?: Record<string, string>;
  createdAt?: string | Date;
}

export type {
  GenerationTask,
  ChatSession,
  MediaAttachment,
  ProductWidgetData,
  AssistantMessage,
  AssistantSession,
} from '@client/store/appStoreTypes';

export interface ViewSlice {
  currentView: AppView;
  previousView: AppView | null;
  setCurrentView: (view: AppView) => void;
  navigateToSettings: (section?: string) => void;
  backFromSettings: () => void;
}

export type { PromptDraftState as HomeSlice } from '@client/shared/prompt-bar/promptDraftState';

export interface GenerateSlice {
  generationHistoryReady: boolean;
  sessions: ChatSession[];
  currentSessionId: string;
  previewTask: GenerationTask | null;
  previewQueue: GenerationTask[];
  generationTasks: GenerationTask[];
  createSession: () => void;
  switchSession: (id: string) => void;
  deleteSession: (id: string, options?: { preserveGenerations?: boolean }) => void;
  renameSession: (id: string, newTitle: string) => void;
  pinSession: (id: string) => void;
  setPreviewTask: (task: GenerationTask | null, queue?: GenerationTask[]) => void;
  addGenerationTask: (task: GenerationTask, isNewSession?: boolean, requireCommit?: boolean) => void;
  addBatchGenerationTasks: (tasks: GenerationTask[], customTitle?: string, isNewSession?: boolean) => void;
  updateGenerationTask: (id: string, updates: Partial<GenerationTask>, opts?: { persist?: boolean; requireReceipt?: boolean }) => void;
  deleteGenerationTask: (id: string) => void;
  deleteGenerationPermanently: (ids: string[], urls?: string[], recordIds?: string[]) => void;
}

export interface WorkshopSlice {
  product: ProductWidgetData | ProductData | null;
  images: ProductImage[];
  setProductData: (product: ProductWidgetData | ProductData | null, images: { main: string[]; details: string[]; skus: string[] }) => void;
}

export interface AssistantSlice {
  isAssistantOpen: boolean;
  assistantSessions: AssistantSession[];
  currentAssistantSessionId: string;
  assistantModel: string;
  assistantHistoryLimit: number;
  assistantAttachments: MediaAttachment[];
  assistantInputDraft: string;
  /** Unsaved text belongs to its conversation, never to the next new chat. */
  assistantSessionDrafts: Record<string, string>;
  setIsAssistantOpen: (open: boolean) => void;
  setAssistantModel: (model: string) => void;
  setAssistantInputDraft: (draft: string) => void;
  createAssistantSession: (projectId?: string, persist?: boolean) => void;
  openCanvasAssistant: (projectId: string) => void;
  assistantCanvasReferenceRequest: { projectId: string; nodeId: string } | null;
  requestAssistantCanvasReference: (projectId: string, nodeId: string) => void;
  clearAssistantCanvasReferenceRequest: () => void;
  assistantCanvasReferences: import('@client/shared/workspace/canvasWorkspace').CanvasNodeReference[] | null;
  setAssistantCanvasReferences: (refs: AssistantSlice['assistantCanvasReferences']) => void;
  switchAssistantSession: (id: string) => void;
  deleteAssistantSession: (id: string) => Promise<{ success: boolean; error?: string; unauthorized?: boolean }>;
  reconcileAssistantDeletions: () => void;
  renameAssistantSession: (id: string, title: string) => void;
  addAssistantMessage: (sessionId: string, message: AssistantMessage) => void;
  updateAssistantMessage: (sessionId: string, messageId: string, updates: Partial<AssistantMessage>) => void;
  persistAssistantNow: () => void;
  hydrateAssistantSessions: (signal?: AbortSignal) => Promise<void>;
  setAssistantAttachments: (attachments: MediaAttachment[]) => void;
  replaceAssistantDraftAttachment: (sessionId: string, previous: MediaAttachment, saved: MediaAttachment) => void;
  addAssistantAttachment: (att: MediaAttachment) => void;
  removeAssistantAttachment: (index: number) => void;
  clearAssistantAttachments: () => void;
}


export interface AssistantSkillSlice {
  assistantCustomSkills: AssistantSkill[];
  disabledBuiltinSkillIds: string[];
  canManagePlatformSkills: boolean;
  assistantSkillsError: string | null;
  refreshAssistantSkills: () => Promise<SkillLibrary>;
  activeAssistantSkillId: string | null;
  activeAssistantSkillSnapshot: AssistantSkill | null;
  /** 创作技能参数覆盖表（仅在提交时合成强指令，不污染可见草稿） */
  creationSkillOverrides: Record<string, string>;
  setActiveAssistantSkillId: (id: string | null) => void;
  setCreationSkillOverrides: (overrides: Record<string, string>) => void;
  addAssistantSkill: (skill: AssistantSkill) => Promise<void>;
  updateAssistantSkill: (id: string, updates: Partial<AssistantSkill>) => Promise<void>;
  deleteAssistantSkill: (id: string) => Promise<void>;
  getAllAssistantSkills: () => AssistantSkill[];
  getActiveAssistantSkill: () => AssistantSkill | null;
}

export type AppState = ViewSlice & PromptDraftState & GenerateSlice & WorkshopSlice & AssistantSlice & AssistantSkillSlice;
