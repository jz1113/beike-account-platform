import type { AssistantTaskState, AssistantRunMode, ReferenceScope } from '@shared/domain/assistant/taskPolicy';

import type { UsageScope } from '@client/shared/utils/usageScope';
import type { DepthVideoStyle } from '@shared/domain/media/depthVideo';
import type { AssistantItem } from '@shared/domain/assistant/types';
import type { PreparedAgentInput } from '@shared/domain/assistant/mediaAnalysis';
import type { AssistantSkillRuntime } from '@shared/domain/assistant/skills';
import type { ReasoningEffort } from '@shared/domain/assistant/reasoning';
import type { GenerationTask as ContractGenerationTask } from '@shared/contracts/generate';

export interface AgentTurnTaskData {
  productWidget?: ProductWidgetData;
  threadId?: string;
  turnId?: string;
  modelUsed?: string;
  thinking?: string;
  reply?: string;
  statusText?: string;
  generationNotice?: string;
  steps?: Array<{
    id: string;
    category: string;
    label?: string;
    detail?: string;
    status?: 'pending' | 'in_progress' | 'completed' | 'blocked';
    defaultExpanded?: boolean;
  }>;
  toolActivity?: Array<{
    name: string;
    displayName: string;
    status: 'running' | 'done' | 'error' | 'declined' | 'cancelled';
    detail?: string;
    action?: Record<string, unknown>;
    visualImages?: Array<{ url: string; label?: string }>;
  }>;
  items?: AssistantItem[];
  suggestions?: string[];
  cards?: Array<{
    title: string;
    badge?: string;
    description?: string;
    actionPrompt?: string;
  }>;
  deliverable?: {
    filename: string;
    kind: 'md' | 'ppt' | 'word';
    title: string;
    markdown: string;
    sizeLabel?: string;
  };
}

export type GenerationTask = ContractGenerationTask & {
  firstFrameImage?: string;
  lastFrameImage?: string;
  /** Signed-in workspace that created this device draft. */
  historyWorkspaceId?: string;
  /** Canvas tasks belong to their project, independently of the selected conversation. */
  canvasProjectId?: string;
  /** Legacy task metadata retained by restored generation history. */
  outputUrl?: string;
  source?: string;
  workshopMode?: string;
  aspectRatio?: string;
  params?: { quality?: string; duration?: number | string };
  options?: { quality?: string; duration?: number | string };
  /** Original assistant deliverable; kept across generation history restoration. */
  generationOrigin?: { sourceId: string; entryId: string };
  depthStyle?: DepthVideoStyle;
  /** Local cache fallback omitted input media; require restoration before a new attempt. */
  referenceMediaMissing?: boolean;
  /** The original submission may have been accepted; only query it until reconciled. */
  submissionRecoveryRequired?: boolean;
  /** The backend saved an unconfirmed submission without a queryable upstream task. */
  submissionUnconfirmed?: boolean;
  /** Latest query was blocked before reaching the original upstream channel. */
  routeQueryBlock?: string;
  /** Real runtime data when mediaType === 'agent' */
  agentTurn?: AgentTurnTaskData;
  agentRequest?: { skill: AssistantSkillRuntime | null; reasoningEffort: ReasoningEffort };
  agentOrigin?: { id: string; createdAt: number };
  agentRetryOf?: string;
  agentInput?: Omit<PreparedAgentInput, 'attachments'> & { attachments: MediaAttachment[] };
  /** Durable uploads indexed by the original attachment slot, including partially uploaded attempts. */
  agentUploadedRefs?: Record<number, string>;
  /** Extracted documents retained independently of the ephemeral upload registry. */
  agentDocuments?: MediaAttachment[];
  /** 模态条目 id。与 model 不同时，请求凭证按这个条目而不是上游 ID 的第一条匹配。 */
  modelRouteKey?: string;
  usageScope?: UsageScope;
};

export interface ChatSession {
  id: string;
  canvasProjectId?: string;
  title: string;
  createdAt: number;
  updatedAt?: number;
  isPinned?: boolean;
  tasks: GenerationTask[];
}

export interface MediaAttachment {
  /** Stable alias used by assistant image mentions, independent of attachment order. */
  mentionName?: string;
  id?: string;
  type: 'image' | 'video' | 'document';
  url: string;
  thumbnailUrl?: string;
  name?: string;
  size?: number;
  mime?: string;
  /** 文档抽取出的纯文本（截断后），供聊天注入 */
  extractedText?: string;
}

export interface ProductWidgetData {
  shopName?: string;
  currentSpecs?: Record<string, string>;
  variantMetadata?: {
    selectedVariantId?: string;
    variants: Array<{ id: string; color?: string }>;
  };
  imageSources?: Array<{ url: string; label: string; sourceUrl?: string }>;
  id?: string;
  itemId: string;
  skuId?: string;
  platform: string;
  title: string;
  price?: number | string;
  category?: string;
  picUrl?: string;
  detailUrls?: string;
  mainImages: string[];
  detailImages: string[];
  skuImages: string[];
  allImages: string[];
  props?: Record<string, string>;
  author?: string;
  videoUrl?: string | null;
  coreSpecs?: { label: string; value: string }[];
  sellingPoints?: string[];
  apiUsed?: string;
}

export interface AssistantMessage {
  task?: AssistantTaskState;
  runMode?: AssistantRunMode;
  referenceScope?: ReferenceScope;
  /** 本条消息发送时的技能快照，重试复用原始指令。 */
  usedSkill?: { name: string; skillId: string; systemPrompt: string; allowedTools?: string[]; libraryVersion?: string; resources?: Array<{ path: string; content: string }> };
  imageBatchSessionId?: string;
  id: string;
  role: 'user' | 'assistant';
  content: string;
  attachments?: MediaAttachment[];
  agentInput?: GenerationTask['agentInput'];
  /** Immutable canvas context of the originating user message; reused on retry. */
  workspaceSnapshot?: import('@shared/contracts/assistant').WorkspaceSnapshot;
  timestamp: number;
  modelUsed?: string;
  productWidget?: ProductWidgetData;
  productWidgetRecoveryPending?: true;
  toolResultsRecoveryPending?: true;
  deferredToolActions?: string[];
  appliedToolActions?: string[];
  /** 智能体工具调用轨迹（轻量展示） */
  toolActivity?: Array<{
    name: string;
    displayName: string;
    status: 'running' | 'done' | 'error' | 'declined' | 'cancelled';
    detail?: string;
    action?: Record<string, unknown>;
    visualImages?: Array<{ url: string; label?: string }>;
  }>;
  /** 模型思考过程（reasoning） */
  thinking?: string;
  /** 流式生成阶段提示（准备/规划/生成中） */
  streamingStatus?: string;
  /** 请求失败标记（用于展示「重新执行」） */
  error?: boolean;
  /** A local preparation error proved this attempt never reached the submission endpoint. */
  submissionNotDispatched?: boolean;
  turnRecoveryPending?: boolean;
  interruptionReason?: string;
  /**
   * Codex-style 完整 item 列表。新版 UI 直接消费此字段；
   * 旧版组件会自动从 `items` 派生 legacy 字段（content/thinking/toolActivity），
   * 维持单源真相。
   * 仅 assistant 角色会有。
   */
  items?: AssistantItem[];
  /**
   * 当前 turn 的唯一 ID，用于持久化 & 跨会话定位。server 端 `turn/started` 事件携带。
   */
  turnId?: string;
}
