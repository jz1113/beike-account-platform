import type { MediaAttachment } from '@client/shared/media/creationTypes';

export interface GenerationBatchReceipt {
  sourceId: string;
  batchId: string;
  sessionId: string;
  taskIds: string[];
  entryIds: string[];
  createdAt: number;
  operationId?: string;
}

export interface DeletedAgentTurn {
  id: string;
  originId: string;
  sessionId: string;
  createdAt: number;
  deletedAt: number;
  attemptCreatedAt?: number;
  wasHistorical?: boolean;
  historyWindow?: { hasReply: boolean; attachments: Array<Pick<MediaAttachment, 'type' | 'name'>> };
}
