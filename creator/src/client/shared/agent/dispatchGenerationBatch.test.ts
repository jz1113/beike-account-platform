import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { AppState } from '@client/store/types';
import type { AssistantMessage, GenerationTask } from '@client/store/appStoreTypes';
import { queryOriginalGenerationBeforeRetry } from '@client/shared/media/generationRetryReceipt';
import { buildGenerationPromptBatch, type BatchGenerationSettings, type BatchPromptDraft } from './buildGenerationPromptBatch';
import { assistantPromptSource, generationPromptSources } from './generationBatchSources';
import {
  currentBatchSettings as currentBatchSettingsWithContext,
  dispatchGenerationBatch as dispatchGenerationBatchWithContext,
  executeGenerationBatchAction as executeGenerationBatchActionWithContext,
  generationBatchTasks,
  readGenerationBatchDraft,
  readGenerationBatchReceipts as readGenerationBatchReceiptsWithContext,
  saveGenerationBatchDraft,
  type GenerationBatchReceipt,
  type GenerationBatchRequest,
} from './dispatchGenerationBatch';

const mocks = vi.hoisted(() => ({
  getState: vi.fn(), setState: vi.fn(), persist: vi.fn(), canvasSnapshot: vi.fn(), canvasSubmit: vi.fn(), videoFrames: vi.fn(),
}));
vi.mock('@client/shared/workspace/canvasWorkspace', async importOriginal => ({
  ...await importOriginal<typeof import('@client/shared/workspace/canvasWorkspace')>(),
  getActiveCanvasProjectId: mocks.canvasSnapshot,
  readCanvasVideoFrames: mocks.videoFrames,
  submitCanvasWorkspaceGeneration: mocks.canvasSubmit,
}));
vi.mock('@client/shared/media/generationRetryReceipt', () => ({ queryOriginalGenerationBeforeRetry: vi.fn() }));
vi.mock('@client/store/persist/generation', async importOriginal => {
  const actual = await importOriginal<typeof import('@client/store/persist/generation')>();
  mocks.persist.mockImplementation(actual.persistDrawingStateToStorage);
  return { ...actual, persistDrawingStateToStorage: mocks.persist };
});
import { getStoredDrawingSessions, readStoredDrawingBatchReceipts } from '@client/store/persist/generation';

const batchActions: import('./AgentBatchProvider').AgentBatchActions = {
  readState: mocks.getState,
  readReceipts: readStoredDrawingBatchReceipts,
  commitBatch(tasks, sessions, currentId, receipt) {
    mocks.persist(tasks, sessions, currentId, { force: true, batchReceipt: receipt });
    mocks.setState({ sessions, generationTasks: tasks });
  },
};
const dispatchGenerationBatch = dispatchGenerationBatchWithContext.bind(null, batchActions);
const executeGenerationBatchAction = executeGenerationBatchActionWithContext.bind(null, batchActions);
const readGenerationBatchReceipts = readGenerationBatchReceiptsWithContext.bind(null, batchActions);
const currentBatchSettings = () => currentBatchSettingsWithContext(batchActions.readState());
vi.mock('./buildGenerationPromptBatch', async importOriginal => {
  const actual = await importOriginal<typeof import('./buildGenerationPromptBatch')>();
  return { ...actual, buildGenerationPromptBatch: vi.fn(actual.buildGenerationPromptBatch) };
});
vi.mock('@client/shared/models/modalityPreferences', async importOriginal => ({
  ...await importOriginal<typeof import('@client/shared/models/modalityPreferences')>(),
  upstreamModalityModelId: (_kind: string, id: string) => id === 'image-channel' ? 'gpt-image-2' : id,
  modalityPickerSelections: (kind: string) => kind === 'image'
    ? [{ id: 'image-channel', name: '图片渠道', modelId: 'gpt-image-2' }]
    : [{ id: 'doubao-seedance-2.0-mini', name: '视频渠道', modelId: 'doubao-seedance-2.0-mini' }],
}));

type DispatchState = Pick<AppState, 'currentView' | 'generationHistoryReady' | 'currentSessionId' | 'currentAssistantSessionId' | 'sessions'
  | 'assistantSessions' | 'generationTasks' | 'quickModel' | 'quickAspectId' | 'quickQuality' | 'quickVideoModel'
  | 'quickVideoAspectId' | 'quickVideoResolution' | 'quickVideoDuration' | 'quickVideoRefMode'>;
const RECEIPTS = 'beike_agent_generation_receipts_v1';
const SNAPSHOT = 'drawing_history_v2';
const DRAFTS = 'beike_agent_generation_drafts_v1';
const settings: BatchGenerationSettings = { imageModel: 'image-channel', imageAspect: '3:4', imageQuality: 'high',
  videoModel: 'doubao-seedance-2.0-mini', videoAspect: '9:16', videoResolution: '480P', videoDuration: 5, videoRefMode: 'text' };
const content = '## 封面\n```image-prompt\n自然光影，商品居中\n```\n## 内页\n```image-prompt\n柔和背景，商品侧面\n```';
const reply: AssistantMessage = { id: 'reply', role: 'assistant', content, timestamp: 1 };
let state: DispatchState;
let values: Map<string, string>;

function request(overrides: Partial<GenerationBatchRequest> = {}): GenerationBatchRequest {
  const source = assistantPromptSource(state.assistantSessions[0].messages, state.assistantSessions[0].messages[0], 'assistant-session');
  return { sourceId: source.sourceId, entryIds: source.entries.map(entry => entry.id), kind: 'assistant', sessionId: 'assistant-session', ...overrides };
}
function agentTask(): GenerationTask {
  return { id: 'agent-reply', title: '原回复', prompt: '', model: '', size: '', quality: '', useReferenceImage: false,
    status: 'SUCCESS', mediaType: 'agent', progress: '100%', createdAt: 1, sessionId: 'generation-session', agentTurn: { reply: content } };
}
function expectNoPublication() {
  expect(mocks.setState).not.toHaveBeenCalled();
  expect(mocks.persist).not.toHaveBeenCalled();
  expect(state.generationTasks).toEqual([]);
}

beforeEach(() => {
  vi.clearAllMocks();
  mocks.videoFrames.mockReset();
  values = new Map();
  vi.stubGlobal('localStorage', {
    getItem: vi.fn((key: string) => values.get(key) ?? null),
    setItem: vi.fn((key: string, value: string) => { values.set(key, value); }),
    removeItem: vi.fn((key: string) => { values.delete(key); }),
  });
  state = { currentView: 'generate', generationHistoryReady: true, currentSessionId: 'generation-session', currentAssistantSessionId: 'assistant-session',
    sessions: [{ id: 'generation-session', title: '原生成会话', createdAt: 1, tasks: [] }],
    assistantSessions: [{ id: 'assistant-session', title: '原助手会话', createdAt: 1, updatedAt: 1, messages: [structuredClone(reply)] }],
    generationTasks: [], quickModel: settings.imageModel, quickAspectId: settings.imageAspect, quickQuality: settings.imageQuality,
    quickVideoModel: settings.videoModel, quickVideoAspectId: settings.videoAspect, quickVideoResolution: settings.videoResolution,
    quickVideoDuration: settings.videoDuration, quickVideoRefMode: settings.videoRefMode };
  mocks.getState.mockImplementation(() => state);
  mocks.setState.mockImplementation((update: Partial<DispatchState>) => { Object.assign(state, update); });
  mocks.canvasSubmit.mockImplementation(async (_project, _placements, publish) => { publish(); });
  vi.stubGlobal('window', { dispatchEvent: vi.fn() });
  getStoredDrawingSessions();
});
afterEach(() => vi.unstubAllGlobals());

describe('generation batch dispatch safety gates', () => {
  it('puts a confirmed sidebar batch in the project history without switching the ordinary chat', async () => {
    const threadId = 'asst-canvas:project-a:thread';
    state.assistantSessions[0].id = threadId;
    state.currentAssistantSessionId = threadId;
    state.currentView = 'canvas';
    mocks.canvasSnapshot.mockReturnValue('project-a');
    const source = generationPromptSources(state, 'assistant', threadId)[0];
    const [receipt] = await dispatchGenerationBatch({ sourceId: source.sourceId, entryIds: [source.entries[0].id], kind: 'assistant', sessionId: threadId });
    expect(receipt.sessionId).toBe('canvas-session:project-a');
    expect(state.sessions.find(session => session.id === receipt.sessionId)).toMatchObject({
      canvasProjectId: 'project-a', tasks: [{ canvasProjectId: 'project-a', sessionId: receipt.sessionId }],
    });
    expect(state.currentSessionId).toBe('generation-session');
    expect(mocks.canvasSubmit).toHaveBeenCalledWith('project-a', [expect.objectContaining({ task: expect.objectContaining({ id: receipt.taskIds[0] }) })], expect.any(Function));
  });

  it('uses the structured shots and their original node IDs, and publishes only after placement', async () => {
    const threadId = 'asst-canvas:project-a:thread';
    state.assistantSessions[0].id = threadId;
    state.currentAssistantSessionId = threadId;
    state.currentView = 'canvas';
    mocks.canvasSnapshot.mockReturnValue('project-a');
    const photo = 'https://example.com/reference.jpg';
    const message = state.assistantSessions[0].messages[0];
    state.assistantSessions[0].messages.unshift({ id: 'user', role: 'user', timestamp: 0, content: '拆分镜',
      workspaceSnapshot: { workspaceType: 'canvas', projectId: 'project-a', title: '草稿', summary: '', nodeCount: 2,
        references: [{ id: 'note', type: 'prompt', mentionName: '节点1' }, { id: 'photo', type: 'image', mentionName: '节点2' }] },
      attachments: [{ type: 'image', url: photo, id: 'canvas-node-photo', mentionName: '节点2' }],
    });
    message.items = [{ id: 'tool', createdAt: 1, kind: 'toolResult', name: 'prepare_canvas_drafts', displayName: '草稿', status: 'done', summary: '',
      action: { action: 'apply_canvas_drafts', projectId: 'project-a', operationId: 'shot-list', nodes: [
        { kind: 'text', title: '镜头说明', text: '逆光' },
        { kind: 'image', title: '镜头一', text: '沿用 @节点2 的颜色，画幅 16:9', referenceIds: ['note', 'photo'] },
        { kind: 'image', title: '镜头二', text: '产品特写' },
      ] },
    }];
    const [source] = generationPromptSources(state, 'assistant', threadId);
    expect(source.entries.map(entry => entry.id)).toEqual(['2', '3']);
    mocks.canvasSubmit.mockImplementationOnce(async () => { throw new Error('画布保存失败'); });
    const input = { sourceId: source.sourceId, entryIds: ['2'], kind: 'assistant' as const, sessionId: threadId };
    await expect(dispatchGenerationBatch(input)).rejects.toThrow('画布保存失败');
    expectNoPublication();
    const [receipt] = await dispatchGenerationBatch(input);
    expect(mocks.canvasSubmit).toHaveBeenLastCalledWith('project-a', [{ nodeId: 'assistant-shot-list-2',
      referenceIds: ['note', 'photo'], looseMediaUrls: [], task: expect.objectContaining({ id: receipt.taskIds[0], referenceImages: [photo] }),
    }], expect.any(Function));
    expect(await dispatchGenerationBatch(input)).toEqual([receipt]);
    expect(mocks.canvasSubmit).toHaveBeenCalledTimes(2);
  });

  it('submits replacement frames in canvas order and rejects a stale confirmation even when the indexes match', async () => {
    const sessionId = 'asst-canvas:project-a:thread';
    const [session] = state.assistantSessions;
    session.id = sessionId;
    state.currentAssistantSessionId = sessionId;
    state.currentView = 'canvas';
    mocks.canvasSnapshot.mockReturnValue('project-a');
    const first = '/storage/first.png';
    const last = '/storage/last.png';
    const replacement = '/storage/replacement.png';
    const [message] = session.messages;
    session.messages.unshift({
      id: 'user', role: 'user', timestamp: 0, content: '用两张图作首尾帧',
      workspaceSnapshot: { workspaceType: 'canvas', projectId: 'project-a', title: '草稿', summary: '', nodeCount: 2,
        references: [{ id: 'first', type: 'image', mentionName: '节点1' }, { id: 'last', type: 'image', mentionName: '节点2' }] },
      attachments: [{ id: 'canvas-node-first', type: 'image', url: first }, { id: 'canvas-node-last', type: 'image', url: last }],
    });
    message.items = [{
      id: 'tool', createdAt: 1, kind: 'toolResult', name: 'prepare_canvas_drafts', displayName: '草稿', status: 'done', summary: '',
      action: { action: 'apply_canvas_drafts', projectId: 'project-a', operationId: 'frame-replacement', nodes: [
        { kind: 'video', title: '转场', text: '从首帧过渡到尾帧', frameReferences: { firstNodeId: 'first', lastNodeId: 'last' } },
      ] },
    }];
    mocks.videoFrames.mockReturnValue({
      firstNodeId: 'last', firstMedia: { type: 'image', url: last },
      lastNodeId: 'replacement', lastMedia: { type: 'image', url: replacement }, editable: true,
    });
    const [source] = generationPromptSources(state, 'assistant', sessionId);
    const input: GenerationBatchRequest = {
      sourceId: source.sourceId, entryIds: ['1'], kind: 'assistant', sessionId, settings,
      drafts: [{ ...source.entries[0], frameIndexes: { first: 1, last: 2 } }],
      confirmedFrames: { '1': { first: last, last: '/storage/older-replacement.png' } },
    };
    await expect(dispatchGenerationBatch(input)).rejects.toThrow('画布首尾帧已变更');
    expectNoPublication();
    await dispatchGenerationBatch({ ...input, confirmedFrames: { '1': { first: last, last: replacement } } });
    expect(mocks.canvasSubmit).toHaveBeenCalledWith('project-a', [expect.objectContaining({
      frameReferences: { firstNodeId: 'last', lastNodeId: 'replacement' },
      task: expect.objectContaining({ firstFrameImage: last, lastFrameImage: replacement, referenceImages: [last, replacement] }),
    })], expect.any(Function));
  });

  it('retries a failed shot after refresh using its original node and a new receipt', async () => {
    const sessionId = 'asst-canvas:project-a:thread';
    state.assistantSessions[0].id = sessionId;
    state.currentAssistantSessionId = sessionId;
    state.currentView = 'canvas';
    mocks.canvasSnapshot.mockReturnValue('project-a');
    const [source] = generationPromptSources(state, 'assistant', sessionId);
    const input = { sourceId: source.sourceId, entryIds: [source.entries[0].id], kind: 'assistant' as const, sessionId };
    const [first] = await dispatchGenerationBatch(input);
    state.sessions = state.sessions.filter(session => !session.canvasProjectId);
    state.generationTasks[0].status = 'FAILURE';
    expect(generationBatchTasks([first], state).get(input.entryIds[0])?.id).toBe(first.taskIds[0]);
    vi.mocked(queryOriginalGenerationBeforeRetry).mockResolvedValueOnce(undefined);
    const [, retry] = await dispatchGenerationBatch({ ...input, retryFailed: true });
    expect(queryOriginalGenerationBeforeRetry).toHaveBeenCalledWith(expect.objectContaining({ id: first.taskIds[0] }));
    expect(retry.taskIds[0]).not.toBe(first.taskIds[0]);
    expect(mocks.canvasSubmit.mock.lastCall?.[1][0]).toMatchObject({ previousTaskId: first.taskIds[0], task: { id: retry.taskIds[0] } });
    expect(mocks.canvasSubmit.mock.lastCall?.[1][0].nodeId).toBe(mocks.canvasSubmit.mock.calls[0][1][0].nodeId);
    expect(generationBatchTasks([first, retry], state).get(input.entryIds[0])?.id).toBe(retry.taskIds[0]);
    await expect(dispatchGenerationBatch({ ...input, retryFailed: true })).rejects.toThrow('只能重试已确认失败');
  });

  it('keeps canvas Agent batches in the originating project without selecting its session', async () => {
    const original = agentTask(); state.sessions[0].tasks = [original];
    state.sessions[0].canvasProjectId = 'project-a';
    state.currentSessionId = 'ordinary-chat'; state.currentView = 'canvas';
    mocks.canvasSnapshot.mockReturnValue('project-a');
    const source = generationPromptSources(state, 'agent', 'generation-session')[0];
    await dispatchGenerationBatch({ sourceId: source.sourceId, entryIds: source.entries.map(entry => entry.id), kind: 'agent', sessionId: source.sessionId });
    expect(state.currentSessionId).toBe('ordinary-chat');
    expect(state.generationTasks.every(task => task.canvasProjectId === 'project-a' && task.sessionId === source.sessionId)).toBe(true);
    expect(state.sessions[0].canvasProjectId).toBe('project-a');
  });

  it.each(['other-project', 'left-canvas'])('rejects a canvas batch after changing workspace: %s', async change => {
    state.sessions[0].tasks = [agentTask()]; state.sessions[0].canvasProjectId = 'project-a';
    state.currentView = change === 'left-canvas' ? 'generate' : 'canvas';
    mocks.canvasSnapshot.mockReturnValue(change === 'other-project' ? 'project-b' : 'project-a');
    const source = generationPromptSources(state, 'agent', 'generation-session')[0];
    await expect(dispatchGenerationBatch({ sourceId: source.sourceId, entryIds: source.entries.map(entry => entry.id), kind: 'agent', sessionId: source.sessionId })).rejects.toThrow('已切换会话');
    expectNoPublication();
  });

  it('blocks while generation history is restoring, before preparation or storage writes', async () => {
    state.generationHistoryReady = false;
    await expect(dispatchGenerationBatch(request())).rejects.toThrow('历史正在恢复');
    expect(buildGenerationPromptBatch).not.toHaveBeenCalled();
    expect(localStorage.setItem).not.toHaveBeenCalled();
    expectNoPublication();
  });

  it.each(['assistant', 'agent'] as const)('isolates the originating %s conversation after switching', async kind => {
    const original = agentTask(); state.sessions[0].tasks = [original];
    const source = generationPromptSources(state, kind, kind === 'agent' ? 'generation-session' : 'assistant-session')[0];
    if (kind === 'agent') state.currentSessionId = 'other-generation-session';
    else state.currentAssistantSessionId = 'other-assistant-session';
    await expect(dispatchGenerationBatch({ sourceId: source.sourceId, entryIds: source.entries.map(entry => entry.id), kind, sessionId: source.sessionId })).rejects.toThrow('已切换会话');
    expect(buildGenerationPromptBatch).not.toHaveBeenCalled();
    expectNoPublication();
  });

  it('rejects a source identifier from another session even when its prompt text is identical', async () => {
    const foreign = assistantPromptSource([reply], reply, 'other-assistant-session');
    state.assistantSessions.push({ id: 'other-assistant-session', title: '其他会话', createdAt: 1, updatedAt: 1, messages: [reply] });
    await expect(dispatchGenerationBatch({ ...request(), sourceId: foreign.sourceId })).rejects.toThrow('来源已变更');
    expectNoPublication();
  });

  it.each(['streaming', 'failed', 'changed', 'deleted', 'legacy'] as const)('rejects a %s source without publishing', async condition => {
    const input = request(); const message = state.assistantSessions[0].messages[0];
    if (condition === 'streaming') message.streamingStatus = '回复中';
    if (condition === 'failed') message.error = true;
    if (condition === 'changed') message.content += '\n修改过的文字';
    if (condition === 'deleted') state.assistantSessions[0].messages = [];
    if (condition === 'legacy') message.imageBatchSessionId = 'old-batch';
    await expect(dispatchGenerationBatch(input)).rejects.toThrow(condition === 'legacy' ? '已有生成记录' : '来源已变更');
    expectNoPublication();
  });

  it.each(['empty', 'duplicate', 'foreign', 'too-many'] as const)('rejects %s selection atomically', async selection => {
    const input = request();
    input.entryIds = selection === 'empty' ? [] : selection === 'duplicate' ? [input.entryIds[0], input.entryIds[0]]
      : selection === 'foreign' ? [input.entryIds[0], 'another-reply-entry'] : Array.from({ length: 31 }, (_, i) => `entry-${i}`);
    await expect(dispatchGenerationBatch(input)).rejects.toThrow();
    expect(buildGenerationPromptBatch).not.toHaveBeenCalled();
    expectNoPublication();
  });

  it('prepares all items before reservation so invalid references cannot publish a partial batch', async () => {
    const input = request(); const source = assistantPromptSource([reply], reply, 'assistant-session');
    await expect(dispatchGenerationBatch({ ...input, drafts: source.entries.map((entry, index) => ({ ...entry, prompt: index ? '@图片3' : entry.prompt })) })).rejects.toThrow('@图片3');
    expect(values.has(RECEIPTS)).toBe(false);
    expectNoPublication();
  });

  it.each([RECEIPTS, DRAFTS])('blocks corrupt storage at %s before publishing', async key => {
    values.set(key, '{');
    await expect(dispatchGenerationBatch(request())).rejects.toThrow();
    expectNoPublication();
    expect(localStorage.setItem).not.toHaveBeenCalled();
  });

  it('fails closed when browser storage cannot be read', async () => {
    vi.mocked(localStorage.getItem).mockImplementation(() => { throw new Error('SecurityError'); });
    await expect(dispatchGenerationBatch(request())).rejects.toThrow('SecurityError');
    expectNoPublication();
  });

  it('does not publish or persist tasks when receipt storage refuses the reservation', async () => {
    vi.mocked(localStorage.setItem).mockImplementation(() => { throw new Error('QuotaExceededError'); });
    await expect(dispatchGenerationBatch(request())).rejects.toThrow('已阻止提交');
    expect(mocks.setState).not.toHaveBeenCalled();
    expect(values.has(SNAPSHOT)).toBe(false);
  });

  it('commits neither tasks nor receipts if the task snapshot cannot be written', async () => {
    const write = vi.mocked(localStorage.setItem).getMockImplementation()!;
    vi.mocked(localStorage.setItem).mockImplementation((key, value) => {
      if (key === SNAPSHOT) throw new Error('QuotaExceededError');
      write(key, value);
    });
    const input = request();
    await expect(dispatchGenerationBatch(input)).rejects.toThrow('已阻止提交');
    expect(mocks.setState).not.toHaveBeenCalled();
    expect(readGenerationBatchReceipts(input.sourceId)).toEqual([]);
    vi.mocked(localStorage.setItem).mockImplementation(write);
    const [receipt] = await dispatchGenerationBatch(input);
    const persisted = JSON.parse(values.get(SNAPSHOT)!);
    expect(persisted.batchReceipts).toEqual([receipt]);
    expect(persisted.tasks.map((task: GenerationTask) => task.id)).toEqual(receipt.taskIds);
  });
});

describe('shared button and followup batch submission', () => {
  it.each(['button-first', 'action-first'] as const)('deduplicates both entry points with %s', async order => {
    const input = request();
    const button = () => dispatchGenerationBatch(input);
    const action = () => executeGenerationBatchAction({ sourceId: input.sourceId, entryIds: input.entryIds }, 'assistant', input.sessionId, '把上面全部生成');
    const first = await (order === 'button-first' ? button() : action());
    expect(await (order === 'button-first' ? action() : button())).toEqual(first);
    expect(buildGenerationPromptBatch).toHaveBeenCalledOnce();
    expect(mocks.persist).toHaveBeenCalledOnce();
    expect(mocks.setState).toHaveBeenCalledOnce();
    expect(state.generationTasks).toHaveLength(2);
    expect(state.generationTasks.map(task => task.generationOrigin)).toEqual(input.entryIds.map(entryId => ({ sourceId: input.sourceId, entryId })));
  });

  it('submits only new selected entries in a later batch and reuses the original target session', async () => {
    const input = request();
    const first = await dispatchGenerationBatch({ ...input, entryIds: input.entryIds.slice(0, 1) });
    const second = await executeGenerationBatchAction({ sourceId: input.sourceId, entryIds: input.entryIds }, 'assistant', input.sessionId, '把这些图片全部生成');
    expect(second).toHaveLength(2);
    expect(second[0]).toEqual(first[0]);
    expect(second[1].entryIds).toEqual(input.entryIds.slice(1));
    expect(second[1].sessionId).toBe(first[0].sessionId);
    expect(state.sessions.filter(session => session.id === first[0].sessionId)).toHaveLength(1);
    expect(state.generationTasks).toHaveLength(2);
    expect(vi.mocked(buildGenerationPromptBatch).mock.calls.map(([entries]) => entries.map(entry => entry.id))).toEqual(input.entryIds.map(id => [id]));
  });

  it('does not replay reserved entries after refresh when every generated task is missing', async () => {
    const input = request(); const receipts = await dispatchGenerationBatch(input);
    state.sessions = [{ id: 'generation-session', title: '恢复的会话', createdAt: 1, tasks: [] }];
    state.generationTasks = [];
    vi.clearAllMocks(); vi.resetModules();
    const reloaded = await import('./dispatchGenerationBatch');
    const reloadedPersistence = await import('@client/store/persist/generation');
    expect(await reloaded.executeGenerationBatchAction({ ...batchActions, readReceipts: reloadedPersistence.readStoredDrawingBatchReceipts }, { sourceId: input.sourceId, entryIds: input.entryIds }, 'assistant', input.sessionId, '上面全部生成')).toEqual(receipts);
    expectNoPublication();
    expect(buildGenerationPromptBatch).not.toHaveBeenCalled();
  });

  it('uses saved prompt edits, reference selections and settings when followup omits drafts', async () => {
    const message = state.assistantSessions[0].messages[0];
    const media = [{ type: 'image' as const, url: 'https://example.com/reference.jpg' }];
    state.assistantSessions[0].messages.unshift({ id: 'input', role: 'user', content: '参考', timestamp: 0, attachments: media });
    const source = assistantPromptSource(state.assistantSessions[0].messages, message, 'assistant-session');
    const edited = source.entries.map(entry => ({ ...entry, prompt: '保存后的编辑构图 @图片1', referenceIndexes: [0] }));
    const editedSettings = { ...settings, imageAspect: '1:1', imageQuality: 'low' as const };
    saveGenerationBatchDraft(source.sourceId, edited, editedSettings);
    await executeGenerationBatchAction({ sourceId: source.sourceId, entryIds: source.entries.map(entry => entry.id) }, 'assistant', 'assistant-session', '这些图片全部生成');
    expect(buildGenerationPromptBatch).toHaveBeenCalledWith(edited, media, editedSettings);
    expect(state.generationTasks.every(task => task.prompt === '保存后的编辑构图 @图片1')).toBe(true);
    expect(state.generationTasks.every(task => task.referenceImages?.[0] === media[0].url)).toBe(true);
  });

  it('uses explicitly supplied drafts and settings before saved values', async () => {
    const source = assistantPromptSource([reply], reply, 'assistant-session');
    saveGenerationBatchDraft(source.sourceId, source.entries.map(entry => ({ ...entry, prompt: '旧版已保存的光影' })), settings);
    const drafts = source.entries.map(entry => ({ ...entry, prompt: '当前按钮编辑的构图' }));
    const explicit = { ...settings, imageQuality: 'medium' as const };
    await dispatchGenerationBatch({ ...request(), drafts, settings: explicit });
    expect(buildGenerationPromptBatch).toHaveBeenCalledWith(drafts, [], explicit);
  });

  it('adds agent batches to the original conversation without creating an assistant target', async () => {
    const original = agentTask(); state.sessions[0].tasks = [original];
    const source = generationPromptSources(state, 'agent', 'generation-session')[0];
    const receipts = await dispatchGenerationBatch({ sourceId: source.sourceId, entryIds: source.entries.map(entry => entry.id), kind: 'agent', sessionId: 'generation-session' });
    expect(receipts[0].sessionId).toBe('generation-session');
    expect(state.sessions).toHaveLength(1);
    expect(state.sessions[0].tasks.at(-1)).toEqual(original);
    expect(state.generationTasks.every(task => task.sessionId === 'generation-session')).toBe(true);
  });

  it.each(['只写提示词', '不要生成全部图片', '继续', '如果生成这些图片需要多少钱？', 'How much does it cost to generate these images?'])('requires explicit authorization for followup: %s', async text => {
    const input = request();
    await expect(executeGenerationBatchAction({ sourceId: input.sourceId, entryIds: input.entryIds }, 'assistant', input.sessionId, text)).rejects.toThrow('明确要求生成成品');
    expectNoPublication();
  });

  it.each([{ sourceId: 1, entryIds: [] }, { sourceId: 'source', entryIds: 'entry' }, { sourceId: 'source', entryIds: [1] }])('rejects malformed tool actions before dispatch', async action => {
    await expect(executeGenerationBatchAction(action, 'assistant', 'assistant-session', '上面全部生成')).rejects.toThrow('参数无效');
    expectNoPublication();
  });

  it('reads current live controls only as a fallback', () => {
    expect(currentBatchSettings()).toMatchObject({ ...settings, imageQualityTier: 'high', imageInferenceStrength: 'low', videoContextIrEnabled: true });
    Object.assign(state, { quickVideoContextIrEnabled: false });
    expect(currentBatchSettings().videoContextIrEnabled).toBe(false);
    state.quickQuality = 'medium';
    expect(currentBatchSettings().imageQuality).toBe('medium');
  });
});


const receiptFixture = (overrides: Partial<GenerationBatchReceipt> = {}): GenerationBatchReceipt => ({
  sourceId: 'assistant:session:reply:hash',
  batchId: 'batch-1',
  sessionId: 'generation-session',
  taskIds: ['task-1'],
  entryIds: ['entry-1'],
  createdAt: 1,
  ...overrides,
});

describe('generation receipt journal', () => {
  it('honors legacy reservations without creating a new task', async () => {
    const input = request();
    const original = receiptFixture({ sourceId: input.sourceId, taskIds: ['old-1', 'old-2'], entryIds: input.entryIds });
    values.set(RECEIPTS, JSON.stringify({ [input.sourceId]: [original] }));
    expect(await dispatchGenerationBatch(input)).toEqual([original]);
    expectNoPublication();
  });

  it.each([
    '{', 'null', '[]', '17', '"text"', JSON.stringify({ source: {} }),
    JSON.stringify({ source: [{ ...receiptFixture(), taskIds: ['task-1', 'task-2'] }] }),
    JSON.stringify({ source: [{ ...receiptFixture(), entryIds: [7] }] }),
    JSON.stringify({ source: [{ ...receiptFixture(), taskIds: [null] }] }),
    JSON.stringify({ source: [{ ...receiptFixture(), sessionId: null }] }),
  ])('fails closed for a corrupted journal: %s', raw => {
    values.set(RECEIPTS, raw);
    expect(() => readGenerationBatchReceipts(receiptFixture().sourceId)).toThrow();
    expect(values.get(RECEIPTS)).toBe(raw);
    expect(localStorage.setItem).not.toHaveBeenCalled();
  });

  it('does not discard corrupt receipts for a different source', () => {
    values.set(RECEIPTS, JSON.stringify({ unrelated: [{ taskIds: [] }] }));
    expect(() => readGenerationBatchReceipts('fresh-source')).toThrow('损坏');
  });

  it('surfaces storage read denial rather than treating the journal as empty', () => {
    vi.mocked(localStorage.getItem).mockImplementation(() => { throw new Error('SecurityError'); });
    expect(() => readGenerationBatchReceipts(receiptFixture().sourceId)).toThrow('SecurityError');
    expect(localStorage.setItem).not.toHaveBeenCalled();
  });


});

const draftReply = {
  id: 'reply',
  role: 'assistant' as const,
  timestamp: 1,
  content: '## 封面\n```image-prompt\n柔和光影，商品居中\n```\n## 视频\n```video-prompt\n镜头推进，总时长5秒\n```',
};
const draftSource = assistantPromptSource([draftReply], draftReply, 'session');
const draftSettings: BatchGenerationSettings = {
  imageModel: 'image-channel',
  imageAspect: '3:4',
  imageQuality: 'high',
  videoModel: 'video-channel',
  videoAspect: '9:16',
  videoResolution: '720P',
  videoDuration: 5,
  videoRefMode: 'omni',
};

describe('saved generation prompt drafts', () => {
  it('persists explicit Context IR false and the native 768P tier', () => {
    saveGenerationBatchDraft(draftSource.sourceId, draftSource.entries, { ...draftSettings, videoResolution: '768P', videoContextIrEnabled: false });
    expect(readGenerationBatchDraft(draftSource)?.settings).toMatchObject({ videoResolution: '768P', videoContextIrEnabled: false });
  });

  it('round-trips complete edits and settings without altering original source identity', () => {
    const entries: BatchPromptDraft[] = draftSource.entries.map((entry, index) => ({
      ...entry,
      title: `编辑标题${index}`,
      prompt: `编辑后的光影构图 ${index}`,
      referenceIndexes: [0, 2],
      aspect: '1:1',
      duration: 8,
    }));
    const before = structuredClone(draftSource);
    saveGenerationBatchDraft(draftSource.sourceId, entries, draftSettings);
    expect(readGenerationBatchDraft(draftSource)).toEqual({ entries, settings: draftSettings });
    expect(draftSource).toEqual(before);
    expect(readGenerationBatchDraft({ ...draftSource, sourceId: 'different-session-source' })).toBeUndefined();
  });

  it('replaces this source only and retains another session draft', () => {
    saveGenerationBatchDraft('other-session-source', draftSource.entries, draftSettings);
    saveGenerationBatchDraft(draftSource.sourceId, draftSource.entries, draftSettings);
    const edited = [{ ...draftSource.entries[0], prompt: '最新保存的构图' }];
    saveGenerationBatchDraft(draftSource.sourceId, edited, { ...draftSettings, imageQuality: 'low' });
    expect(readGenerationBatchDraft(draftSource)).toEqual({ entries: edited, settings: { ...draftSettings, imageQuality: 'low' } });
    expect(readGenerationBatchDraft({ ...draftSource, sourceId: 'other-session-source' })).toEqual({ entries: draftSource.entries, settings: draftSettings });
  });

  it('returns no draft only when the journal or the source entry is absent', () => {
    expect(readGenerationBatchDraft(draftSource)).toBeUndefined();
    values.set(DRAFTS, '{}');
    expect(readGenerationBatchDraft(draftSource)).toBeUndefined();
  });

  it.each(['{', 'null', '[]', 'false'])('rejects invalid journal %s without overwriting it', raw => {
    values.set(DRAFTS, raw);
    expect(() => readGenerationBatchDraft(draftSource)).toThrow();
    expect(() => saveGenerationBatchDraft(draftSource.sourceId, draftSource.entries, draftSettings)).toThrow();
    expect(values.get(DRAFTS)).toBe(raw);
    expect(localStorage.setItem).not.toHaveBeenCalled();
  });

  it('rejects a draft referencing entries from another reply', () => {
    saveGenerationBatchDraft(draftSource.sourceId, [{ ...draftSource.entries[0], id: 'foreign-entry' }], draftSettings);
    expect(() => readGenerationBatchDraft(draftSource)).toThrow('已失效');
  });

  it.each([
    { entries: [{ ...draftSource.entries[0], prompt: '' }], settings: draftSettings },
    { entries: [{ ...draftSource.entries[0], referenceIndexes: [-1] }], settings: draftSettings },
    { entries: [{ ...draftSource.entries[0], referenceIndexes: [50] }], settings: draftSettings },
    { entries: draftSource.entries, settings: { ...draftSettings, imageQuality: 'invalid' } },
    { entries: draftSource.entries, settings: { ...draftSettings, videoDuration: null } },
  ])('rejects invalid stored draft fields before followup can use them', invalid => {
    values.set(DRAFTS, JSON.stringify({ [draftSource.sourceId]: invalid }));
    expect(() => readGenerationBatchDraft(draftSource)).toThrow('已失效');
    expect(localStorage.setItem).not.toHaveBeenCalled();
  });

  it('validates before writing and preserves an existing draft on quota refusal', () => {
    saveGenerationBatchDraft(draftSource.sourceId, draftSource.entries, draftSettings);
    const before = values.get(DRAFTS);
    expect(() => saveGenerationBatchDraft(draftSource.sourceId, [{ ...draftSource.entries[0], prompt: '' }], draftSettings)).toThrow();
    vi.mocked(localStorage.setItem).mockImplementation(() => { throw new Error('QuotaExceededError'); });
    expect(() => saveGenerationBatchDraft(draftSource.sourceId, [{ ...draftSource.entries[0], prompt: '新的光影' }], draftSettings)).toThrow('不会启动生成');
    expect(values.get(DRAFTS)).toBe(before);
    expect(readGenerationBatchDraft(draftSource)?.entries).toEqual(draftSource.entries);
  });
});
