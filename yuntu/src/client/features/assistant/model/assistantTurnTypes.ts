import type { PreparedAgentInput } from '@shared/domain/assistant/mediaAnalysis';
import type { ReasoningEffort } from '@shared/domain/assistant/reasoning';
import type { AssistantRunMode, ReferenceScope } from '@shared/domain/assistant/taskPolicy';
import type { AssistantTaskState } from '@shared/domain/assistant/taskPolicy';
import type { ProductWidgetData } from '@client/store/appStoreTypes';
import type { ReportedUsage } from '@client/shared/utils/modelUsage';

export type ApprovalDecision = 'accept' | 'decline' | 'acceptForSession' | 'cancel';

export interface PendingApproval {
  turnId: string;
  approvalId: string;
  toolName: string;
  displayName: string;
  args: Record<string, unknown>;
}

export interface ToolActivityEntry {
  name: string;
  displayName: string;
  status: 'running' | 'done' | 'error' | 'declined' | 'cancelled';
  detail?: string;
  action?: Record<string, unknown>;
  visualImages?: Array<{ url: string; label?: string }>;
}

export interface TurnStreamState {
  task?: AssistantTaskState;
  content: string;
  thinking: string;
  modelUsed: string;
  usage?: ReportedUsage;
  productWidget?: ProductWidgetData;
  deferredToolActions?: string[];
  appliedToolActions?: string[];
  toolActivity: ToolActivityEntry[];
  pendingApprovals: PendingApproval[];
  streamingStatus?: string;
  sessionApprovals: string[];
}

export const ASSISTANT_SHOW_THINKING_KEY = 'assistant_show_thinking';

export interface RunTurnParams {
  sessionId: string;
  assistantMsgId: string;
  retryParentId?: string;
  messages: Array<{ id?: string; timestamp?: number; error?: boolean; role: string; content: string; attachments?: unknown[] }>;
  agentInput?: PreparedAgentInput;
  model: string;
  reasoningEffort?: ReasoningEffort;
  runMode?: AssistantRunMode;
  referenceScope?: ReferenceScope;
  fallbackModels: string[];
  historyLimit: number;
  systemPrompt: string;
  skillId?: string;
  allowedTools?: string[];
  skillResources?: Array<{ path: string; content: string }>;
  skillCatalog?: Array<{
    id: string;
    builtinRevision?: string;
    name: string;
    description: string;
    prompt?: string;
    tools?: string[];
    resources?: Array<{ path: string; content: string }>;
  }>;
  language: string;
  clientContext: Record<string, unknown>;
  sessionApprovals: string[];
  signal: AbortSignal;
  onUpdate: (patch: Partial<TurnStreamState>, deferPublish?: boolean) => void;
  onFirstResponseDelta?: () => Promise<void>;
  onTurnPrepared: (turnId: string) => void | Promise<void>;
  onSessionDeleted?: () => void;
  showToast: (msg: string) => void;
}
