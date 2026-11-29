import { z } from 'zod';
import { loadPromptPreferences } from '@client/shared/prompt-bar/promptBarPreferencesTypes';
import type { AgentBatchActions, BatchPreferenceState } from './AgentBatchProvider';
import type { ChatSession, GenerationTask } from '@client/shared/media/creationTypes';
import type { GenerationBatchReceipt } from '@client/shared/agent/agentHistoryTypes';
import { GENERATION_MEDIA_CONCURRENCY_DEFAULT, normalizeGenerationMediaConcurrency } from '@shared/domain/assistant/generationPrompts';
import { canvasBatchFrameIndexes, canvasBatchNodeId, canvasFrameReferencesForEntry, generationPromptSources, withCanvasBatchFrameMedia, type GenerationPromptSource } from './generationBatchSources';
import { buildGenerationPromptBatch, type BatchGenerationSettings, type BatchPromptDraft } from './buildGenerationPromptBatch';
import { explicitBatchGenerationRequest } from '@shared/domain/assistant/mediaAnalysis';
import { canvasAssistantProjectId, getActiveCanvasProjectId, readCanvasVideoFrames, submitCanvasWorkspaceGeneration } from '@client/shared/workspace/canvasWorkspace';
import { queryOriginalGenerationBeforeRetry } from '@client/shared/media/generationRetryReceipt';

const concurrencyListeners = new Set<() => void>();
const CONCURRENCY_KEY = 'beike_generation_media_concurrency';
let concurrency = GENERATION_MEDIA_CONCURRENCY_DEFAULT;
try {
  const stored = localStorage.getItem(CONCURRENCY_KEY);
  if (stored !== null) concurrency = normalizeGenerationMediaConcurrency(Number(stored));
} catch { /* Keep the default when local storage is unavailable. */ }

export function getGenerationMediaConcurrency(): number { return concurrency; }
export function setGenerationMediaConcurrency(value: number): number {
  const next = normalizeGenerationMediaConcurrency(value);
  if (next !== concurrency) {
    concurrency = next;
    try { localStorage.setItem(CONCURRENCY_KEY, String(next)); } catch { /* Current tab still uses the preference. */ }
    for (const listener of concurrencyListeners) listener();
  }
  return next;
}
export function subscribeGenerationMediaConcurrency(listener: () => void): () => void {
  concurrencyListeners.add(listener);
  return () => { concurrencyListeners.delete(listener); };
}

const DRAFT_KEY = 'beike_agent_generation_drafts_v1';
const draftSchema = z.object({
  entries: z.array(z.object({
    id: z.string().min(1).max(128), title: z.string().max(160), prompt: z.string().min(1).max(100_000),
    mediaType: z.enum(['image', 'video']), aspect: z.string().max(32).optional(), duration: z.number().finite().optional(),
    issue: z.string().optional(), imageSize: z.string().max(32).optional(), imageResolution: z.literal('512px').optional(),
    referenceAudioUrls: z.array(z.string()).max(50).optional(), referenceIndexes: z.array(z.number().int().min(0).max(49)).max(50).optional(),
    frameIndexes: z.object({ first: z.number().int().min(-1).max(49), last: z.number().int().min(-1).max(49) }).optional(),
  })).max(30),
  settings: z.object({
    imageModel: z.string().max(200), imageAspect: z.string().max(32), imageQuality: z.enum(['high', 'medium', 'low', '512px']),
    imageQualityTier: z.enum(['low', 'medium', 'high', 'xhigh', 'max']).optional(),
    imageInferenceStrength: z.enum(['low', 'medium', 'high', 'xhigh', 'max']).optional(),
    videoModel: z.string().max(200), videoAspect: z.string().max(32), videoResolution: z.enum(['360P', '480P', '540P', '720P', '768P', '1080P', '2K', '4K']),
    videoDuration: z.number().finite(), videoRefMode: z.string().max(40), videoGenerateAudio: z.boolean().optional(),
    videoContextIrEnabled: z.boolean().optional(),
  }),
});

function readDrafts(): Record<string, unknown> {
  const raw = localStorage.getItem(DRAFT_KEY);
  if (!raw) return {};
  const value: unknown = JSON.parse(raw);
  if (!value || typeof value !== 'object' || Array.isArray(value)) throw new Error('提示词草稿记录无效，请重新保存清单');
  return value as Record<string, unknown>;
}

export function readGenerationBatchDraft(source: GenerationPromptSource) {
  const record = readDrafts()[source.sourceId];
  if (!record) return undefined;
  const result = draftSchema.safeParse(record);
  if (!result.success || result.data.entries.some(entry => !source.entries.some(original => original.id === entry.id))) throw new Error('提示词草稿已失效，请重新保存原回复清单');
  return result.data;
}

export function saveGenerationBatchDraft(sourceId: string, entries: BatchPromptDraft[], settings: BatchGenerationSettings) {
  const data = draftSchema.parse({ entries, settings });
  const drafts = readDrafts(); drafts[sourceId] = data;
  try { localStorage.setItem(DRAFT_KEY, JSON.stringify(drafts)); }
  catch { throw new Error('草稿保存失败，请检查浏览器存储空间；不会启动生成'); }
}

export type { GenerationBatchReceipt };
const RECEIPT_KEY = 'beike_agent_generation_receipts_v1';
type Journal = Record<string, GenerationBatchReceipt[]>;

function validReceipt(item: unknown): item is GenerationBatchReceipt {
  if (!item || typeof item !== 'object') return false;
  const receipt = item as Partial<GenerationBatchReceipt>;
  return typeof receipt.sourceId === 'string' && typeof receipt.batchId === 'string' && typeof receipt.sessionId === 'string'
    && Array.isArray(receipt.taskIds) && receipt.taskIds.every(id => typeof id === 'string')
    && Array.isArray(receipt.entryIds) && receipt.entryIds.every(id => typeof id === 'string')
    && receipt.taskIds.length === receipt.entryIds.length && receipt.entryIds.length > 0 && Number.isFinite(receipt.createdAt)
    && new Set(receipt.entryIds).size === receipt.entryIds.length && new Set(receipt.taskIds).size === receipt.taskIds.length;
}

function readLegacyJournal(): Journal {
  const raw = localStorage.getItem(RECEIPT_KEY);
  if (!raw) return {};
  const value: unknown = JSON.parse(raw);
  if (!value || typeof value !== 'object' || Array.isArray(value)) throw new Error('生成回执无法读取，已阻止重复提交');
  for (const [sourceId, receipts] of Object.entries(value)) {
    if (!Array.isArray(receipts) || receipts.some(item => !validReceipt(item) || item.sourceId !== sourceId)) throw new Error('生成回执已损坏，请先核实原任务，不能重新提交');
  }
  return value as Journal;
}

export function readGenerationBatchReceipts(actions: Pick<AgentBatchActions, 'readReceipts'>, sourceId: string): GenerationBatchReceipt[] {
  const legacy = readLegacyJournal();
  const receipts = actions.readReceipts();
  if (!Array.isArray(receipts) || !receipts.every(validReceipt)) throw new Error('生成回执已损坏，请先核实原任务');
  const prior = Object.hasOwn(legacy, sourceId) ? legacy[sourceId] : [];
  return [...prior, ...receipts.filter(receipt => receipt.sourceId === sourceId)];
}

export function currentBatchSettings(state: BatchPreferenceState): BatchGenerationSettings {
  const prefs = loadPromptPreferences();
  return { imageModel: state.quickModel, imageAspect: state.quickAspectId, imageQuality: state.quickQuality,
    imageQualityTier: prefs.image.quality, imageInferenceStrength: prefs.image.inferenceStrength,
    videoModel: state.quickVideoModel, videoAspect: state.quickVideoAspectId, videoResolution: state.quickVideoResolution,
    videoDuration: state.quickVideoDuration, videoGenerateAudio: prefs.video.generateAudio, videoRefMode: state.quickVideoRefMode, videoContextIrEnabled: state.quickVideoContextIrEnabled ?? true };
}

export interface GenerationBatchRequest {
  sourceId: string; entryIds: string[]; kind: GenerationPromptSource['kind']; sessionId: string;
  drafts?: BatchPromptDraft[]; settings?: BatchGenerationSettings;
  operationId?: string;
  retryFailed?: boolean;
  confirmedFrames?: Record<string, { first: string; last: string }>;
}

export function generationBatchTasks(receipts: GenerationBatchReceipt[], { sessions, generationTasks }: { sessions: ChatSession[]; generationTasks: GenerationTask[] }) {
  const entries = new Map<string, GenerationBatchReceipt>();
  for (const receipt of receipts) {
    for (const entryId of receipt.entryIds) {
      if ((entries.get(entryId)?.createdAt ?? -Infinity) <= receipt.createdAt) entries.set(entryId, receipt);
    }
  }
  const byId = new Map(generationTasks.map(task => [task.id, task]));
  return new Map([...entries].map(([entryId, receipt]) => {
    const taskId = receipt.taskIds[receipt.entryIds.indexOf(entryId)];
    return [entryId, byId.get(taskId) ?? sessions.find(session => session.id === receipt.sessionId)?.tasks.find(task => task.id === taskId)];
  }));
}

/** Both UI and tool actions enter here; selection always resolves against the original session. */
export async function dispatchGenerationBatch(actions: AgentBatchActions, request: GenerationBatchRequest, signal?: AbortSignal): Promise<GenerationBatchReceipt[]> {
  signal?.throwIfAborted();
  const state = actions.readState();
  if (!state.generationHistoryReady) throw new Error('生成历史正在恢复，请稍后再提交');
  const canvasProjectId = request.kind === 'agent' ? state.sessions.find(session => session.id === request.sessionId)?.canvasProjectId
    : canvasAssistantProjectId(request.sessionId);
  const sameWorkspace = canvasProjectId
    ? state.currentView === 'canvas' && getActiveCanvasProjectId() === canvasProjectId
      && (request.kind === 'agent' || state.currentAssistantSessionId === request.sessionId)
    : (request.kind === 'agent' ? state.currentSessionId : state.currentAssistantSessionId) === request.sessionId;
  if (!sameWorkspace) throw new Error('已切换会话，请返回原会话提交');
  const source = generationPromptSources(state, request.kind, request.sessionId, undefined, Number.POSITIVE_INFINITY).find(item => item.sourceId === request.sourceId);
  if (!source) throw new Error('提示词来源已变更或尚未完成，请使用原会话中已完成的最新清单');
  if (source.legacySessionId) throw new Error('这组提示词已有生成记录，请查看原批次');
  if (!request.entryIds.length || request.entryIds.length > 30 || new Set(request.entryIds).size !== request.entryIds.length) throw new Error('请选择 1–30 个不重复的任务');
  const originals = request.entryIds.map(id => {
    const entry = source.entries.find(item => item.id === id);
    if (!entry) throw new Error('选中项不属于这条回复，请重新选择');
    return entry;
  });
  const prior = readGenerationBatchReceipts(actions, source.sourceId);
  const priorTasks = generationBatchTasks(prior, state);
  const canvasBatch = Boolean(canvasProjectId && source.kind === 'assistant');
  const pending = request.retryFailed ? originals : originals.filter(entry => !priorTasks.has(entry.id));
  if (request.retryFailed && (!canvasBatch || pending.some(entry => {
    const task = priorTasks.get(entry.id);
    return task?.status !== 'FAILURE' || task.resultUrl || task.submissionRecoveryRequired;
  }))) throw new Error('只能重试已确认失败的画布任务');
  if (!pending.length) return prior;
  const savedDraft = readGenerationBatchDraft(source);
  const frameSources = new Map<string, GenerationPromptSource>();
  const entries = pending.map(entry => {
    const draft = request.drafts?.find(item => item.id === entry.id) ?? savedDraft?.entries.find(item => item.id === entry.id);
    const slots = entry.frameIndexes && canvasProjectId ? readCanvasVideoFrames(canvasProjectId, canvasBatchNodeId(source, entry.id)) : undefined;
    if (slots?.editable === false) throw new Error('请在可编辑的首尾帧视频节点中确认清单');
    const confirmed = entry.frameIndexes ? draft?.frameIndexes ?? entry.frameIndexes : undefined;
    const entrySource = slots ? withCanvasBatchFrameMedia(source, slots) : source;
    const live = slots && canvasBatchFrameIndexes(entrySource, slots);
    const frameIndexes = live || confirmed;
    const confirmedUrls = request.confirmedFrames?.[entry.id];
    const indexesChanged = live && request.drafts && confirmed && (live.first !== confirmed.first || live.last !== confirmed.last);
    const imagesChanged = frameIndexes && confirmedUrls && (entrySource.media[frameIndexes.first]?.url !== confirmedUrls.first
      || entrySource.media[frameIndexes.last]?.url !== confirmedUrls.last);
    if (indexesChanged || imagesChanged) {
      throw new Error('画布首尾帧已变更，请核对清单后重新确认');
    }
    if (frameIndexes) frameSources.set(entry.id, entrySource);
    return { ...entry, ...draft, frameIndexes,
      mediaType: entry.frameIndexes ? 'video' as const : draft?.mediaType ?? entry.mediaType };
  });
  const frameReferences = entries.map(entry => entry.frameIndexes && canvasFrameReferencesForEntry(frameSources.get(entry.id) ?? source, entry.frameIndexes));
  const settings = request.settings || savedDraft?.settings || currentBatchSettings(actions.readState());
  const tasks = frameSources.size
    ? buildGenerationPromptBatch(entries, source.media, settings, true, new Map([...frameSources].map(([id, entrySource]) => [id, entrySource.media])))
    : buildGenerationPromptBatch(entries, source.media, settings);
  const targetSessionId = source.kind === 'agent' ? source.sessionId
    : canvasProjectId ? `canvas-session:${canvasProjectId}` : prior[0]?.sessionId || `session-${crypto.randomUUID()}`;
  const title = state.sessions.find(session => session.id === targetSessionId)?.title || `${entries[0].title} · 批量生成`;
  const linkedTasks = tasks.map((task, index) => ({ ...task, canvasProjectId, sessionId: targetSessionId, sessionTitle: title,
    generationOrigin: { sourceId: source.sourceId, entryId: entries[index].id } }));
  const receipt: GenerationBatchReceipt = { sourceId: source.sourceId, batchId: tasks[0].batchId!, sessionId: targetSessionId,
    taskIds: linkedTasks.map(task => task.id), entryIds: entries.map(entry => entry.id), createdAt: Date.now(),
    ...(request.operationId ? { operationId: request.operationId } : {}) };
  const publish = () => {
    const latest = actions.readState();
    const target = latest.sessions.find(session => session.id === targetSessionId);
    if (source.kind === 'agent' && !target) throw new Error('原生成会话已删除');
    const session = { ...(target || { id: targetSessionId, title, createdAt: Date.now(), canvasProjectId }), tasks: [...linkedTasks, ...(target?.tasks || [])] };
    const sessions = target ? latest.sessions.map(item => item.id === targetSessionId ? session : item) : [session, ...latest.sessions];
    const generationTasks = [...linkedTasks, ...latest.generationTasks];
    actions.commitBatch(generationTasks, sessions, latest.currentSessionId, receipt);
  };
  if (canvasProjectId && source.kind === 'assistant') {
    if (request.retryFailed) {
      const originals = pending.map(entry => priorTasks.get(entry.id)!);
      const results = await Promise.all(originals.map(task => queryOriginalGenerationBeforeRetry(task)));
      signal?.throwIfAborted();
      for (const [index, resultUrl] of results.entries()) {
        if (resultUrl) actions.readState().updateGenerationTask(originals[index].id, { status: 'SUCCESS', progress: '100%', resultUrl, failReason: undefined });
      }
      if (results.some(Boolean)) throw new Error('已恢复原生成结果，请重新选择仍失败的分镜');
    }
    const placements = linkedTasks.map((task, index) => {
      const referenceIds = new Set(pending[index].canvasReferenceIds);
      const looseMediaUrls = new Set(task.referenceImages);
      const frames = frameReferences[index];
      const nodeId = canvasBatchNodeId(source, entries[index].id);
      const retry = request.retryFailed ? { previousTaskId: priorTasks.get(entries[index].id)!.id } : {};
      if (frames) return { nodeId, task, referenceIds: [...referenceIds], frameReferences: frames, looseMediaUrls: [], ...retry };
      const referenceIndexes = entries[index].referenceIndexes;
      source.media.forEach((item, i) => {
        if (referenceIndexes && !referenceIndexes.includes(i)) return;
        const nodeId = source.mediaNodeIds?.[i];
        if (nodeId && task.referenceImages?.includes(item.url)) {
          referenceIds.add(nodeId);
          looseMediaUrls.delete(item.url);
        }
      });
      return { nodeId, task, referenceIds: [...referenceIds], looseMediaUrls: [...looseMediaUrls], ...retry };
    });
    await submitCanvasWorkspaceGeneration(canvasProjectId, placements, () => {
      signal?.throwIfAborted();
      const latest = actions.readState();
      if (latest.currentView !== 'canvas' || getActiveCanvasProjectId() !== canvasProjectId || latest.currentAssistantSessionId !== request.sessionId
        || !generationPromptSources(latest, request.kind, request.sessionId, undefined, Number.POSITIVE_INFINITY).some(item => item.sourceId === request.sourceId)) {
        throw new Error('画布或会话已切换，请返回原回复提交');
      }
      if (request.retryFailed) {
        const currentTasks = generationBatchTasks(readGenerationBatchReceipts(actions, source.sourceId), latest);
        if (pending.some(entry => {
          const task = currentTasks.get(entry.id);
          return task?.status !== 'FAILURE' || task.id !== priorTasks.get(entry.id)?.id || task.resultUrl || task.submissionRecoveryRequired;
        })) throw new Error('原任务状态已变化，请核对后重试');
      }
      publish();
    });
  } else {
    publish();
  }
  return [...prior, receipt];
}

export async function submitGenerationBatch(actions: AgentBatchActions, request: GenerationBatchRequest, signal?: AbortSignal): Promise<GenerationBatchReceipt[]> {
  signal?.throwIfAborted();
  const locks = typeof navigator === 'undefined' ? undefined : navigator.locks;
  // Serialize receipt reads and commits across tabs when Web Locks is available.
  if (locks) return locks.request('beike-generation-batch', { signal }, () => {
    signal?.throwIfAborted();
    return dispatchGenerationBatch(actions, request, signal);
  });
  return dispatchGenerationBatch(actions, request, signal);
}

export async function executeGenerationBatchAction(actions: AgentBatchActions, action: Record<string, unknown>, kind: GenerationPromptSource['kind'], sessionId: string, userText: string, signal?: AbortSignal) {
  if (!explicitBatchGenerationRequest(userText)) throw new Error('请明确要求生成成品；仅编写提示词不会启动计费生成。');
  if (typeof action.sourceId !== 'string' || !Array.isArray(action.entryIds) || !action.entryIds.every((id): id is string => typeof id === 'string')) throw new Error('批量生成请求参数无效');
  const operationId = typeof action.operationId === 'string' ? action.operationId : undefined;
  return submitGenerationBatch(actions, { sourceId: action.sourceId, entryIds: action.entryIds, kind, sessionId, operationId }, signal);
}
