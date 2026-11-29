import type { ChatSession, GenerationTask } from './appStoreTypes';
import type { DeletedAgentTurn, GenerationBatchReceipt } from '@client/shared/agent/agentHistoryTypes';
export type { DeletedAgentTurn, GenerationBatchReceipt } from '@client/shared/agent/agentHistoryTypes';

export interface DrawingSnapshot {
  sessions: ChatSession[];
  tasks: GenerationTask[];
  currentId: string;
  updatedAt: number;
  batchReceipts?: GenerationBatchReceipt[];
  deletedTaskIds?: string[];
  deletedSessionIds?: string[];
  deletedAgentTurns?: DeletedAgentTurn[];
}

export function isCreationConversation(session: ChatSession): boolean {
  return !session.canvasProjectId && !session.id.startsWith('canvas-session:') && session.tasks.length > 0;
}

export function creationHistorySnapshot(snapshot: DrawingSnapshot): DrawingSnapshot {
  const tasks = new Map(snapshot.tasks.map(task => [task.id, task]));
  for (const session of snapshot.sessions) {
    for (const task of session.tasks) if (!tasks.has(task.id)) tasks.set(task.id, task);
  }
  return { ...snapshot, tasks: [...tasks.values()], sessions: snapshot.sessions.filter(isCreationConversation) };
}

/** Older clients saved direct generations with their original session links but omitted the session rows. */
export function restoreCreationConversations(snapshot: DrawingSnapshot, now: number): DrawingSnapshot {
  const existingIds = new Set(snapshot.sessions.filter(session => session.tasks.length > 0 || session.canvasProjectId).map(session => session.id));
  const deletedSessions = new Set(snapshot.deletedSessionIds);
  const deletedTasks = new Set(snapshot.deletedTaskIds);
  const recovered = new Map<string, ChatSession>();
  for (const task of snapshot.tasks) {
    const id = task.sessionId;
    const createdAt = task.createdAt;
    if (!id || !id.startsWith('session-') || existingIds.has(id) || deletedSessions.has(id) || deletedTasks.has(task.id)
      || !task.id.startsWith('hub-gen-') || task.canvasProjectId || task.batchId?.startsWith('canvas-project-')
      || typeof createdAt !== 'number' || !Number.isFinite(createdAt) || createdAt <= 0 || now - createdAt >= CONVERSATION_LIFETIME_MS) continue;
    const session = recovered.get(id);
    if (session) {
      session.tasks.push(task);
      session.createdAt = Math.min(session.createdAt, createdAt);
    } else {
      recovered.set(id, { id, title: task.sessionTitle || task.title || task.prompt?.slice(0, 25) || '未命名对话', tasks: [task], createdAt });
    }
  }
  if (!recovered.size) return snapshot;
  const sessions = [...snapshot.sessions.filter(session => !recovered.has(session.id)), ...recovered.values()];
  return { ...snapshot, sessions };
}

export const CONVERSATION_LIFETIME_MS = 24 * 60 * 60 * 1000;
