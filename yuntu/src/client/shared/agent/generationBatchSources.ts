import type { AssistantMessage, ChatSession, GenerationTask, MediaAttachment } from '@client/shared/media/creationTypes';
import { extractGenerationPrompts, generationPromptParameters, promptFingerprint, type GenerationPromptEntry } from '@shared/domain/assistant/generationPrompts';
import { skillFixedImageAspect } from '@client/shared/skills/model/creationSkillFlows';
import { canvasDraftActionSchema, type CanvasFrameReferences } from '@shared/contracts/assistant';
import { canvasAssistantProjectId, canvasDraftNodeId, type CanvasFrameSlots, type CanvasVideoFrameSnapshot } from '@client/shared/workspace/canvasWorkspace';
import { getReplyReferenceMedia, type BatchFrameIndexes } from './batchReferences';
import { isVideoMediaUrl } from '@client/shared/media/mediaHelper';

type SourceEntry = GenerationPromptEntry & { referenceIndexes?: number[]; canvasReferenceIds?: string[]; frameIndexes?: BatchFrameIndexes };

export interface GenerationPromptSource {
  sourceId: string;
  kind: 'agent' | 'assistant';
  sessionId: string;
  replyId: string;
  entries: SourceEntry[];
  media: MediaAttachment[];
  lockedImageAspect?: string;
  canvasDraftOperationId?: string;
  mediaNodeIds?: (string | undefined)[];
  legacySessionId?: string;
}

type SourceState = { sessions: ChatSession[]; assistantSessions: { id: string; messages: AssistantMessage[] }[] };

function replyText(items: AssistantMessage['items'], fallback = '') {
  const messages = items?.filter(item => item.kind === 'agentMessage').map(item => item.content.trim()).filter(Boolean);
  return messages?.length ? messages.join('\n\n') : fallback.trim();
}

function sourceId(kind: string, sessionId: string, replyId: string, text: string) {
  return `${kind}:${encodeURIComponent(sessionId)}:${encodeURIComponent(replyId)}:${promptFingerprint(text)}`;
}

function resolveLockedImageAspect(skill?: {
  skillId?: string;
  systemPrompt?: string;
  resources?: ReadonlyArray<{ path: string }>;
} | null): string | undefined {
  return skillFixedImageAspect(skill
    ? { id: skill.skillId, prompt: skill.systemPrompt, files: skill.resources }
    : null);
}

type CanvasSnapshotReference = NonNullable<NonNullable<AssistantMessage['workspaceSnapshot']>['references']>[number];

function replaceCanvasMentionsInPrompt(
  prompt: string,
  kind: 'image' | 'video',
  references: readonly CanvasSnapshotReference[],
  media: readonly MediaAttachment[],
  mediaNodeIds: readonly (string | undefined)[],
  allowedRefIds?: readonly string[],
  frames?: CanvasFrameReferences,
): string {
  return prompt.replace(/[@＠]\s*(节点[1-9]\d{0,2})/g, (mention, name: string) => {
    const ref = references.find(item => item.mentionName === name);
    if (frames && ref?.id === frames.firstNodeId) return '首帧';
    if (frames && ref?.id === frames.lastNodeId) return '尾帧';
    if (!ref || (allowedRefIds && !allowedRefIds.includes(ref.id))) return mention;
    const mediaIndex = mediaNodeIds.indexOf(ref.id);
    const item = media[mediaIndex];
    if (!item || (item.type === 'video' && kind === 'image')) return ref.title || name;
    const number = kind === 'image'
      ? mediaIndex + 1
      : media.slice(0, mediaIndex + 1).filter(attachment => attachment.type === item.type).length;
    return `@${item.type === 'image' ? '图片' : '视频'}${number}`;
  });
}

function finalizeSourceEntries(entries: SourceEntry[], lockedImageAspect?: string): SourceEntry[] {
  return lockedImageAspect
    ? entries.map(entry => entry.mediaType === 'image' ? { ...entry, aspect: lockedImageAspect } : entry)
    : entries;
}

export function agentPromptSource(tasks: GenerationTask[], task: GenerationTask): GenerationPromptSource {
  const text = replyText(task.agentTurn?.items, task.agentTurn?.reply);
  const ordered = [...tasks].filter(item => item.mediaType === 'agent' || item.id.startsWith('agent-task-')).sort((a, b) => (a.createdAt || 0) - (b.createdAt || 0));
  const index = ordered.findIndex(item => item.id === task.id);
  const referenceTask = [...ordered.slice(0, index + 1)].reverse().find(item => item.referenceImages?.length);
  const media: MediaAttachment[] = (referenceTask?.referenceImages || []).map(url => ({ type: url.startsWith('agent-file:') ? 'document' : isVideoMediaUrl(url) ? 'video' : 'image', url: url.startsWith('agent-file:') ? '' : url }));
  const sessionId = task.sessionId || '';
  const lockedImageAspect = resolveLockedImageAspect(task.agentRequest?.skill);
  return {
    sourceId: sourceId('agent', sessionId, task.id, text),
    kind: 'agent',
    sessionId,
    replyId: task.id,
    entries: finalizeSourceEntries(extractGenerationPrompts(text), lockedImageAspect),
    media,
    ...(lockedImageAspect ? { lockedImageAspect } : {}),
  };
}

export function assistantPromptSource(messages: AssistantMessage[], message: AssistantMessage, sessionId: string): GenerationPromptSource {
  const text = replyText(message.items, message.content);
  const projectId = canvasAssistantProjectId(sessionId);
  const replyIndex = messages.findIndex(item => item.id === message.id);
  const user = replyIndex > 0 ? messages.slice(0, replyIndex).findLast(item => item.role === 'user') : undefined;
  const lockedImageAspect = resolveLockedImageAspect(user?.usedSkill);
  const snapshot = user?.workspaceSnapshot;
  if (projectId && snapshot?.projectId === projectId) {
    const references = snapshot.references ?? [];
    const media = (user?.attachments ?? []).filter(item => item.type !== 'document');
    const mediaNodeIds = media.map(item => references.find(ref => item.id === `canvas-node-${ref.id}`
      || (item.mentionName && item.mentionName === ref.mentionName))?.id);
    const draft = message.items?.flatMap(item => {
      if ((item.kind !== 'toolCall' && item.kind !== 'toolResult') || item.status !== 'done') return [];
      const parsed = canvasDraftActionSchema.safeParse(item.action);
      return parsed.success && parsed.data.projectId === projectId ? [parsed.data] : [];
    }).find(action => action.nodes.some(node => node.kind !== 'text'));
    if (draft) {
      const entries = draft.nodes.flatMap((node, index): SourceEntry[] => {
        if (node.kind === 'text') return [];
        const refs = node.referenceIds ?? [];
        const frames = node.frameReferences;
        const prompt = replaceCanvasMentionsInPrompt(node.text, node.kind, references, media, mediaNodeIds, refs, frames);
        return [{
          id: String(index + 1), title: node.title, mediaType: node.kind, prompt,
          ...generationPromptParameters(prompt, node.kind, node.title),
          ...(frames ? { frameIndexes: { first: mediaNodeIds.indexOf(frames.firstNodeId), last: mediaNodeIds.indexOf(frames.lastNodeId) } } : {}),
          referenceIndexes: media.flatMap((item, i) => {
            const id = mediaNodeIds[i];
            return id && refs.includes(id) && (node.kind === 'video' || item.type === 'image') ? [i] : [];
          }),
          canvasReferenceIds: refs.filter(id => !mediaNodeIds.includes(id)),
        }];
      });
      return {
        sourceId: sourceId('assistant', sessionId, message.id, JSON.stringify(draft)),
        kind: 'assistant', sessionId, replyId: message.id,
        entries: finalizeSourceEntries(entries, lockedImageAspect),
        media, mediaNodeIds,
        ...(lockedImageAspect ? { lockedImageAspect } : {}),
        canvasDraftOperationId: draft.operationId, legacySessionId: message.imageBatchSessionId,
      };
    }
    const entries = extractGenerationPrompts(text).map(entry => {
      const prompt = replaceCanvasMentionsInPrompt(entry.prompt, entry.mediaType, references, media, mediaNodeIds);
      return prompt === entry.prompt ? entry : { ...entry, prompt };
    });
    return {
      sourceId: sourceId('assistant', sessionId, message.id, text), kind: 'assistant', sessionId, replyId: message.id,
      entries: finalizeSourceEntries(entries, lockedImageAspect), media, mediaNodeIds,
      ...(lockedImageAspect ? { lockedImageAspect } : {}),
      legacySessionId: message.imageBatchSessionId,
    };
  }
  return {
    sourceId: sourceId('assistant', sessionId, message.id, text), kind: 'assistant', sessionId, replyId: message.id,
    entries: finalizeSourceEntries(extractGenerationPrompts(text), lockedImageAspect),
    media: getReplyReferenceMedia(messages, message.id),
    ...(lockedImageAspect ? { lockedImageAspect } : {}),
    legacySessionId: message.imageBatchSessionId,
  };
}

export function canvasFrameReferencesForEntry(source: GenerationPromptSource, frames: BatchFrameIndexes): CanvasFrameReferences {
  const { first, last } = frames;
  const firstNodeId = source.mediaNodeIds?.[first];
  const lastNodeId = source.mediaNodeIds?.[last];
  const firstMedia = source.media[first];
  const lastMedia = source.media[last];
  if (!firstNodeId || !lastNodeId || firstNodeId === lastNodeId || firstMedia?.type !== 'image'
    || lastMedia?.type !== 'image' || !firstMedia.url || !lastMedia.url || firstMedia.url === lastMedia.url) {
    throw new Error('请选择两张不同的画布图片作为首帧和尾帧');
  }
  return { firstNodeId, lastNodeId };
}

export function canvasBatchFrameIndexes(source: GenerationPromptSource, slots: CanvasFrameSlots): BatchFrameIndexes {
  const index = (id?: string) => id ? source.mediaNodeIds?.indexOf(id) ?? -1 : -1;
  return { first: index(slots.firstNodeId), last: index(slots.lastNodeId) };
}

export function withCanvasBatchFrameMedia(source: GenerationPromptSource, slots: CanvasVideoFrameSnapshot): GenerationPromptSource {
  const media = [...source.media];
  const mediaNodeIds = media.map((_, index) => source.mediaNodeIds?.[index]);
  for (const [id, item] of [[slots.firstNodeId, slots.firstMedia], [slots.lastNodeId, slots.lastMedia]] as const) {
    if (!id || !item) continue;
    const index = mediaNodeIds.indexOf(id);
    if (index < 0) {
      media.push(item);
      mediaNodeIds.push(id);
    } else if (media[index].url !== item.url) {
      media[index] = item;
    }
  }
  return { ...source, media, mediaNodeIds };
}

export function canvasBatchNodeId(source: GenerationPromptSource, entryId: string) {
  if (source.canvasDraftOperationId) return canvasDraftNodeId(source.canvasDraftOperationId, Number(entryId) - 1);
  return canvasDraftNodeId(`${source.replyId}-${promptFingerprint(source.sourceId)}`, source.entries.findIndex(entry => entry.id === entryId));
}

export function generationPromptSources(state: SourceState, kind: GenerationPromptSource['kind'], sessionId: string, excludeReplyId?: string, limit = 8) {
  if (kind === 'assistant') {
    const session = state.assistantSessions.find(item => item.id === sessionId);
    return (session?.messages || []).filter(message => message.role === 'assistant' && !message.error && !message.streamingStatus && !message.turnRecoveryPending && message.id !== excludeReplyId)
      .map(message => assistantPromptSource(session!.messages, message, sessionId)).filter(source => source.entries.length).slice(-limit);
  }
  const session = state.sessions.find(item => item.id === sessionId);
  return (session?.tasks || []).filter(task => (task.mediaType === 'agent' || task.id.startsWith('agent-task-')) && task.status === 'SUCCESS' && task.id !== excludeReplyId)
    .sort((a, b) => (a.createdAt || 0) - (b.createdAt || 0))
    .map(task => agentPromptSource(session!.tasks, { ...task, sessionId })).filter(source => source.entries.length).slice(-limit);
}

export function generationBatchContext(sources: GenerationPromptSource[]) {
  return sources.map(source => ({ sourceId: source.sourceId, entries: source.entries.slice(0, 30).map(entry => ({ id: entry.id, title: entry.title, mediaType: entry.mediaType })) }));
}
