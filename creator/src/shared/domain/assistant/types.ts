import type { AssistantTaskState } from './taskPolicy';
/** Codex-inspired Thread / Turn / Item model for the AI assistant. */

type TurnStatus =
  | 'running'
  | 'completed'
  | 'interrupted'
  | 'awaiting_approval'
  | 'failed';

type ItemKind =
  | 'userMessage'
  | 'agentReasoning'
  | 'agentMessage'
  | 'toolCall'
  | 'toolResult'
  | 'approvalRequest'
  | 'subAgent';

export type ToolScope = 'server' | 'client';
export type ToolApprovalPolicy = 'none' | 'per_turn' | 'per_session';

export type ApprovalDecision = 'accept' | 'decline' | 'acceptForSession' | 'cancel';

interface AssistantItemBase {
  id: string;
  kind: ItemKind;
  createdAt: number;
}

export interface UserMessageItem extends AssistantItemBase {
  kind: 'userMessage';
  content: string;
}

export interface AgentReasoningItem extends AssistantItemBase {
  kind: 'agentReasoning';
  content: string;
  collapsed?: boolean;
}

export interface AgentMessageItem extends AssistantItemBase {
  kind: 'agentMessage';
  content: string;
}

export type ToolRunStatus = 'running' | 'done' | 'error' | 'declined' | 'cancelled';

export interface ToolCallItem extends AssistantItemBase {
  kind: 'toolCall';
  name: string;
  displayName: string;
  args: string;
  status: ToolRunStatus;
  summary?: string;
  callId: string;
  action?: Record<string, unknown>;
}

export interface ToolResultItem extends AssistantItemBase {
  visualImages?: Array<{ url: string; label?: string }>;
  kind: 'toolResult';
  name: string;
  displayName: string;
  status: Exclude<ToolRunStatus, 'running'>;
  summary: string;
  /** Structured payload for client-side actions */
  action?: Record<string, unknown>;
}

export interface ApprovalRequestItem extends AssistantItemBase {
  kind: 'approvalRequest';
  approvalId: string;
  toolName: string;
  displayName: string;
  args: Record<string, unknown>;
  status: 'pending' | 'accepted' | 'declined' | 'expired';
  decision?: ApprovalDecision;
}

export interface SubAgentItem extends AssistantItemBase {
  kind: 'subAgent';
  skillId: string;
  prompt: string;
  status: 'spawning' | 'running' | 'completed' | 'failed';
  result?: string;
  subTurnId?: string;
}

export type AssistantItem =
  | UserMessageItem
  | AgentReasoningItem
  | AgentMessageItem
  | ToolCallItem
  | ToolResultItem
  | ApprovalRequestItem
  | SubAgentItem;

export interface AssistantTurn {
  task?: AssistantTaskState;
  id: string;
  threadId: string;
  status: TurnStatus;
  items: AssistantItem[];
  usage?: { inputTokens: number; outputTokens: number };
  modelUsed?: string;
}
