import type { AssistantMessage } from '@client/shared/media/creationTypes';
export type { AgentTurnTaskData, GenerationTask, ChatSession, MediaAttachment, ProductWidgetData, AssistantMessage } from '@client/shared/media/creationTypes';

export interface AssistantSession {
  id: string;
  title: string;
  createdAt: number;
  updatedAt: number;
  messages: AssistantMessage[];
  allowedTools?: string[];
}
