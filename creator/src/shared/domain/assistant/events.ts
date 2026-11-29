import type { AssistantTaskState } from './taskPolicy';
import type { ApprovalDecision, AssistantTurn } from './types';

/** Legacy events (backward compatible) */
type LegacySSEEvent =
  | { type: 'task'; task: AssistantTaskState }
  | { type: 'status'; phase: string; message: string }
  | { type: 'meta'; modelUsed?: string; modelSwitched?: boolean; requestedModel?: string; productWidget?: unknown }
  | { type: 'delta'; content: string }
  | { type: 'thinking'; content: string }
  | { type: 'tool_call'; name: string; displayName: string; status: string; detail?: string }
  | {
      type: 'tool_result';
      name: string;
      displayName: string;
      status: string;
      detail?: string;
      action?: Record<string, unknown>;
      visualImages?: Array<{ url: string; label?: string }>;
    }
  | {
      type: 'tool_visual_inspection';
      turnId?: string;
      toolName: string;
      displayName: string;
      images: Array<{ url: string; label?: string }>;
      message: string;
    }
  | { type: 'usage'; usage: Record<string, unknown> }
  | { type: 'done' }
  | { type: 'error'; error: string }
  | { type: 'ping' };

/** Codex-inspired turn events */
type TurnSSEEvent =
  | { type: 'turn/started'; turnId: string; threadId: string; model?: string }
  | { type: 'turn/completed'; turnId: string; usage?: { inputTokens: number; outputTokens: number } }
  | { type: 'turn/interrupted'; turnId: string }
  | { type: 'turn/snapshot'; turnId: string; threadId: string; snapshot: AssistantTurn }
  | { type: 'item/started'; turnId: string; itemId: string; kind: string; meta?: Record<string, unknown> }
  | {
      type: 'item/completed';
      turnId: string;
      itemId: string;
      kind: string;
      status?: 'done' | 'error' | 'cancelled';
      meta?: Record<string, unknown>;
    }
  | { type: 'item/agentMessage/started'; turnId: string; itemId: string }
  | { type: 'item/agentMessage/delta'; turnId: string; itemId: string; delta: string }
  | { type: 'item/agentMessage/completed'; turnId: string; itemId: string; content: string }
  | { type: 'item/agentReasoning/started'; turnId: string; itemId: string }
  | { type: 'item/agentReasoning/delta'; turnId: string; itemId: string; delta: string }
  | { type: 'item/agentReasoning/completed'; turnId: string; itemId: string; content: string }
  | {
      type: 'item/toolCall/started';
      turnId: string;
      itemId: string;
      name: string;
      displayName: string;
      args: string;
    }
  | {
      type: 'item/toolCall/delta';
      turnId: string;
      itemId: string;
      /** Partial JSON arguments accumulated so far */
      argsDelta: string;
    }
  | {
      type: 'item/toolCall/completed';
      turnId: string;
      itemId: string;
      name: string;
      displayName: string;
      status: 'done' | 'error' | 'declined' | 'cancelled';
      summary: string;
      action?: Record<string, unknown>;
      visualImages?: Array<{ url: string; label?: string }>;
    }
  | {
      type: 'item/approval/request';
      turnId: string;
      approvalId: string;
      toolName: string;
      displayName: string;
      args: Record<string, unknown>;
    }
  | { type: 'item/approval/resolved'; turnId: string; approvalId: string; decision: ApprovalDecision };

export type AssistantSSEEvent = LegacySSEEvent | TurnSSEEvent;
