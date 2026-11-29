import { collectionRequest } from '@shared/domain/collection/collectionInput';
import { createUsageScope } from '@client/shared/utils/usageScope';
import { DEFAULT_MULTIMODAL_MODEL_ID } from '@shared/domain/models/modelCatalog';
import type { AssistantSSEEvent } from '@shared/domain/assistant/events';
import { useAppStore, type GenerationTask } from '@client/store';
import { isStoredAgentSourceDeleted, readDrawingDeletions } from '@client/store/persist/generation';
import { apiFetch } from '@client/shared/api/apiClient';
import { gatewayFetch, modelFetch } from '@client/shared/api/modelRequests';
import { readSseEvents } from '@client/shared/api/sseStream';
import { applyItemEvent, deriveTurnView, finishInterruptedItems } from '@client/shared/agent/turnItems';
import type { AssistantItem } from '@shared/domain/assistant/types';
import { visibleAgentPrompt, agentMessageAttachments, priorAgentMessages } from '@client/shared/media/agentArtifact';
import { creationSkillAcceptsAttachment, creationSkillAttachmentIssue, creationSkillFlow, creationSkillInputIssue } from '@client/shared/skills/model/creationSkillFlows';
import type { AgentTurnTaskData, MediaAttachment } from '@client/store/appStoreTypes';
import { composeSkillCatalog } from '@shared/domain/assistant/skills';
import { generationBatchContext, generationPromptSources } from '@client/shared/agent/generationBatchSources';
import { persistAssistantMedia } from '@client/shared/api/persistAssistantMedia';
import { prepareAgentMediaRequest } from '@shared/domain/assistant/mediaAnalysis';
import { resolveAssistantModelSelection } from '@client/shared/models/modelPreferences';
import { executeGenerationBatchAction } from '@client/store/agentBatchAdapter';
import { readProductWidget } from '@client/shared/agent/productWidget';
import { hasCompletedAgentTurnOutput, readAgentTurnSnapshot, recordAgentTaskUsage, recoverAgentTurn, restoreAgentTurnItems, type TaskUpdater } from './recoverAgentTurn';

/** Default system prompt for generation turns. There is no persona picker. */
export const DEFAULT_AGENT_SYSTEM_PROMPT = `你是贝壳AGI的「全能创作总监 Agent」，参考 Codex 与 DeepSeek Hermes 的优秀交互与执行范式。
你的核心职责：
1. 具备清晰的规划意识：遇到复杂或多步骤任务时，优先使用 update_plan 工具拆解清晰的执行清单（待办/进行中/完成/受阻）；
2. 充分结合多模态素材：认真分析用户上传的图片、视频或文档；
3. 输出高专业度、结构严密的创作结果（包括分镜脚本、视觉提示词、剧情大纲或执行排期）；
4. 当需要生成视觉画面或测试效果时，积极建议或调用工具落地。
硬规则：消息里已经有图片或文件时，本轮就基于这些素材交付。反推绘图提示词时，直接写出可复制的提示词，写明主体、服装与文字、姿态、光线、背景、镜头和风格。不要回答「请上传图片」。`;

export function resolveAgentSystemPrompt(): string {
  return DEFAULT_AGENT_SYSTEM_PROMPT;
}

const liveStops = new Map<string, AbortController>();

async function interruptAgentTurn(turnId: string, threadId?: string) {
  const response = await apiFetch('/api/assistant/turn/interrupt', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ turnId, threadId }),
  });
  if (!response.ok) throw new Error('停止请求未确认');
}

export function stopAgentTask(taskId: string) {
  const task = useAppStore.getState().generationTasks.find((item) => item.id === taskId);
  liveStops.get(taskId)?.abort();
  const turnId = task?.agentTurn?.turnId || task?.taskId;
  if (turnId && task?.model !== 'direct-collection') {
    useAppStore.getState().updateGenerationTask(taskId, {
      submissionRecoveryRequired: true,
      agentTurn: { ...task?.agentTurn, statusText: '正在核对停止结果…' },
    });
    void interruptAgentTurn(turnId, task?.agentTurn?.threadId || task?.sessionId).catch(() => {
      const store = useAppStore.getState();
      const current = store.generationTasks.find(item => item.id === taskId);
      if (current?.submissionRecoveryRequired) {
        store.updateGenerationTask(taskId, { agentTurn: { ...current.agentTurn, statusText: '停止请求未确认，可再次点击停止' } });
      }
    });
    return;
  }
  useAppStore.getState().updateGenerationTask(taskId, {
    status: 'FAILURE',
    submissionRecoveryRequired: false,
    failReason: '已停止生成',
  });
}

async function submitProductCollection(task: GenerationTask, update: TaskUpdater, signal?: AbortSignal) {
  const controller = new AbortController();
  liveStops.set(task.id, controller);
  const timeout = AbortSignal.timeout(60_000);
  const requestSignal = signal ? AbortSignal.any([controller.signal, timeout, signal]) : AbortSignal.any([controller.signal, timeout]);
  update(task.id, { status: 'IN_PROGRESS', progress: '15%', failReason: undefined, agentTurn: { modelUsed: 'direct-collection', statusText: '正在查询商品资料，缓存未命中时需等待采集服务返回…' } });
  try {
    const response = await gatewayFetch('/api/catalog/collect', {
      method: 'POST', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(collectionRequest(task.prompt)), signal: requestSignal,
    });
    const data = await response.json();
    const product = data?.product;
    const widget = readProductWidget(product && { ...product, allImages: product.images || product.allImages, apiUsed: data.apiUsed });
    if (!response.ok || data?.success !== true || !widget) throw new Error(data?.error || '未获取到完整商品信息');
    const reply = data.fromCache === true ? '已复用商品采集结果，未重复调用采集服务或 AI 模型。' : '商品采集完成，未调用 AI 模型。';
    update(task.id, { status: 'SUCCESS', progress: '100%', submissionRecoveryRequired: false,
      agentTurn: { modelUsed: 'direct-collection', reply, productWidget: widget } });
  } catch (error) {
    if (controller.signal.aborted) return;
    const message = signal?.aborted ? '采集连接已中断，结果未确认；请检查商品库后再重试' : timeout.aborted ? '采集超时，结果未确认；请检查商品库后再重试' : error instanceof Error ? error.message : '采集失败，请稍后重试';
    update(task.id, { status: 'FAILURE', progress: '0%', submissionRecoveryRequired: false,
      failReason: message, agentTurn: { modelUsed: 'direct-collection', reply: `商品采集失败：${message}` } });
  } finally {
    liveStops.delete(task.id);
  }
}

export async function submitAgentTask(
  task: GenerationTask,
  updateGenerationTask: TaskUpdater,
  signal?: AbortSignal,
) {
  const locks = typeof navigator === 'undefined' ? undefined : navigator.locks;
  if (!locks) return runAgentTask(task, updateGenerationTask, signal);
  return locks.request(`beike:agent-dispatch:${task.id}`, { ifAvailable: true }, lock => {
    if (lock && !signal?.aborted) return runAgentTask(task, updateGenerationTask, signal);
  });
}

async function runAgentTask(
  task: GenerationTask,
  updateGenerationTask: TaskUpdater,
  signal?: AbortSignal,
) {
  if (isStoredAgentSourceDeleted(task)) {
    updateGenerationTask(task.id, { status: 'FAILURE', failReason: '原任务已删除，本次未提交' });
    return;
  }
  if (task.model === 'direct-collection') return submitProductCollection(task, updateGenerationTask, signal);
  const { modelRouteKey } = task;
  const rawModel = modelRouteKey || task.model || useAppStore.getState().assistantModel || DEFAULT_MULTIMODAL_MODEL_ID;
  const expectedModel = modelRouteKey ? task.model : undefined;
  const model = rawModel === 'deepseek-flash' ? 'deepseek-v4-flash' : rawModel;
  const turnId = task.agentTurn?.turnId || (task.id.startsWith('agent-task-retry-')
    ? `turn-${task.id}` : `turn-agent-${Date.now()}-${Math.random().toString(36).slice(2, 7)}`);
  const threadId = task.sessionId || task.agentTurn?.threadId || `session-${task.batchId || 'agent'}`;
  const local = new AbortController();
  liveStops.set(task.id, local);
  const stop = () => local.abort();
  if (signal?.aborted) local.abort();
  else signal?.addEventListener('abort', stop, { once: true });

  const agentTurn: AgentTurnTaskData = {
    turnId,
    threadId,
    modelUsed: model,
    thinking: '',
    reply: '',
    steps: [],
    toolActivity: [],
    suggestions: [],
    items: [],
  };

  updateGenerationTask(task.id, {
    status: 'IN_PROGRESS',
    progress: '15%',
    failReason: undefined,
    agentTurn: { ...agentTurn, turnId: undefined, statusText: '正在准备请求…' },
  });

  const currentPrompt = visibleAgentPrompt(task.prompt || '') || task.prompt || '';
  let response: Response;
  let dispatched = false;
  let preparationIssue: string | undefined;
  let usageScope = task.usageScope;
  const checkModel = (originalRoute?: string) => {
    if (isStoredAgentSourceDeleted(task)) {
      preparationIssue = '原任务已删除，本次未提交';
      throw new Error(preparationIssue);
    }
    if (task.agentOrigin && !modelRouteKey) {
      preparationIssue = '原对话模型线路已停用或不可用：旧记录缺少原线路标识，请明确选择线路后重新发送';
      throw new Error(preparationIssue);
    }
    const route = resolveAssistantModelSelection(originalRoute || model,
      expectedModel || (originalRoute && originalRoute !== model ? task.model : undefined));
    if (route && (!originalRoute || route === originalRoute)) return route;
    preparationIssue = '原对话模型线路已停用或不可用。请恢复原线路，或选择可用线路重新发送';
    throw new Error(preparationIssue);
  };
  const requireRecovery = (message: string) => updateGenerationTask(task.id, {
    status: 'IN_PROGRESS', submissionRecoveryRequired: true,
    failReason: `${message}；正在核对原对话结果，不会重复提交`,
    agentTurn: { ...agentTurn, statusText: '正在恢复原对话结果…' },
  });
  try {
    const skillRuntime = task.agentRequest?.skill;
    const flow = creationSkillFlow(skillRuntime?.skillId);
    const currentAttachments = agentMessageAttachments(task);
    const accepts = (item: Pick<MediaAttachment, 'type' | 'name'>) => !flow || creationSkillAcceptsAttachment(flow, item.type, item.name);
    const needsPreviousVisual = Boolean(creationSkillInputIssue(skillRuntime?.skillId, currentPrompt, false));
    const prepare = (original = task.agentInput) => {
      const deleted = readDrawingDeletions();
      const cutoff = task.agentOrigin?.createdAt ?? task.createdAt ?? 0;
      const removed = deleted.agentTurns.filter(turn => turn.sessionId === threadId && (turn.attemptCreatedAt ?? turn.createdAt) <= cutoff && turn.deletedAt >= cutoff
        && turn.originId !== (task.agentOrigin?.id || task.id));
      const removedHistory = removed.filter(turn => turn.wasHistorical);
      const history = priorAgentMessages(useAppStore.getState(), task, accepts, removedHistory);
      const sourceIds = history.flatMap(message => [message.id, message.attachmentSourceId].filter((id): id is string => Boolean(id)));
      return prepareAgentMediaRequest([
        ...history,
        { role: 'user', content: currentPrompt || (currentAttachments.length ? '请分析上传的素材。' : '你好'), attachments: currentAttachments },
      ], skillRuntime?.skillId, needsPreviousVisual, 10, original, {
        deletedSourceIds: new Set(sourceIds.filter(deleted.task)),
        legacyRetry: Boolean(task.agentOrigin),
        uncertainHistory: deleted.hasUnscopedAgentTurnDeletion || removed.some(turn => !turn.wasHistorical)
          || removedHistory.some(turn => history.some(message => message.id === turn.originId && !message.deletedSource && message.attachmentSourceId !== turn.id)),
        historyChanged: removedHistory.length > 0,
      });
    };
    let media = prepare();
    const checkMedia = (issue?: string) => {
      if (!issue) return;
      preparationIssue = issue;
      throw new Error(issue);
    };
    checkMedia(media.issue);
    if (flow) {
      checkMedia(creationSkillAttachmentIssue(flow, media.uploadSlots.map(index => currentAttachments[index]))
        || creationSkillInputIssue(skillRuntime?.skillId, currentPrompt, Boolean(media.input?.attachments.length)));
    }
    const route = checkModel();
    if (!modelRouteKey) updateGenerationTask(task.id, { modelRouteKey: route });
    const references = [...(task.referenceImages ?? [])];
    const uploadedRefs = { ...task.agentUploadedRefs };
    if (!task.agentInput) {
      const slots = media.uploadSlots;
      await persistAssistantMedia(slots.map(slot => currentAttachments[slot]), local.signal, (saved, index) => {
        const slot = slots[index];
        currentAttachments[slot] = saved;
        if (!saved.url || saved.url === references[slot]) return;
        references[slot] = saved.url;
        uploadedRefs[slot] = saved.url;
        updateGenerationTask(task.id, { referenceImages: [...references], agentUploadedRefs: { ...uploadedRefs } });
      });
      media = prepare();
      checkMedia(media.issue);
    }
    const store = useAppStore.getState();
    if (media.input && (!task.agentInput || (media.input.historyDocuments && !task.agentInput.historyDocuments)
      || (media.input.selectedDocumentSources?.length && !task.agentInput.selectedDocumentSources?.length))) {
      updateGenerationTask(task.id, { agentInput: {
        ...media.input, attachments: media.input.attachments as MediaAttachment[],
      } });
    }
    const requestBody: Record<string, unknown> = {
      turnId,
      threadId,
      model: route,
      messages: media.messages,
      strictImageAttachments: true,
      enableAgentTools: media.enableAgentTools,
      systemPrompt: [resolveAgentSystemPrompt(), skillRuntime?.systemPrompt || ''].filter(Boolean).join('\n\n'),
      generationMode: 'auto',
      clientContext: { currentView: 'generate', surface: 'creation', generationBatches: generationBatchContext(generationPromptSources(store, 'agent', threadId, task.id)) },
      reasoningEffort: task.agentRequest?.reasoningEffort || 'medium',
    };
    if (skillRuntime) {
      requestBody.skillId = skillRuntime.skillId;
      if (skillRuntime.allowedTools) requestBody.allowedTools = skillRuntime.allowedTools;
      if (skillRuntime.resources.length) requestBody.skillResources = skillRuntime.resources;
    }
    const skillCatalog = composeSkillCatalog(store.getAllAssistantSkills());
    if (media.enableAgentTools && skillCatalog.length) requestBody.skillCatalog = skillCatalog;

    checkModel(route);
    usageScope ||= createUsageScope('chat', route);
    response = await modelFetch('/api/assistant/turn/start', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(requestBody),
      signal: local.signal,
    }, { fallback: true, assistantAttachments: true, onDispatch: () => {
      checkModel(route);
      const latestMedia = prepare(media.input ? {
        ...media.input, attachments: media.input.attachments as MediaAttachment[],
      } : undefined);
      checkMedia(latestMedia.issue);
      const historicalDocs = (messages: typeof media.messages) => messages.slice(0, -1)
        .flatMap(message => message.attachments?.filter(item => (item as MediaAttachment)?.type === 'document') || []);
      if (JSON.stringify(historicalDocs(latestMedia.messages)) !== JSON.stringify(historicalDocs(media.messages))) {
        checkMedia('原参考文档已变更，请重新检查后发送');
      }
      try {
        updateGenerationTask(task.id, { taskId: turnId, usageScope, agentTurn: { ...agentTurn } }, { requireReceipt: true });
      } catch (error) {
        preparationIssue = error instanceof Error ? error.message : '原对话回执无法保存，本次未提交';
        throw error;
      }
      dispatched = true;
    } });
  } catch (err: unknown) {
    liveStops.delete(task.id);
    signal?.removeEventListener('abort', stop);
    if (local.signal.aborted) {
      if (dispatched) void interruptAgentTurn(turnId, threadId).catch(() => undefined);
      return;
    }
    const msg = err instanceof Error ? err.message : String(err);
    if (dispatched) { requireRecovery(`提交回执未确认: ${msg}`); return; }
    updateGenerationTask(task.id, {
      status: 'FAILURE',
      submissionRecoveryRequired: false,
      failReason: preparationIssue || `连接模型服务失败: ${msg}。请检查网络或在「设置 → 服务接口配置」中核对服务地址。`,
    });
    return;
  }

  if (!response.ok || !response.body) {
    liveStops.delete(task.id);
    signal?.removeEventListener('abort', stop);
    let errMsg = `请求失败 HTTP ${response.status}`;
    let unknown = response.status >= 500 || response.status === 408 || response.status === 409 || response.ok;
    try {
      const errJson = await response.json();
      if (errJson.error) errMsg = errJson.error;
      unknown ||= errJson.submissionUnknown === true;
    } catch { /* keep the status text */ }
    if (unknown) { requireRecovery(errMsg); return; }
    updateGenerationTask(task.id, {
      status: 'FAILURE',
      submissionRecoveryRequired: false,
      failReason: errMsg,
    });
    return;
  }

  let items: AssistantItem[] = [];
  const executedBatchActions = new Set<string>();
  let lastUpdateTime = 0;
  let receivedTerminal = false;

  const flushUpdate = (force = false) => {
    const now = Date.now();
    if (!force && now - lastUpdateTime < 50) return;
    lastUpdateTime = now;
    const view = deriveTurnView(items);
    agentTurn.items = items;
    agentTurn.reply = view.content;
    agentTurn.thinking = view.thinking;
    agentTurn.toolActivity = view.toolActivity;
    updateGenerationTask(task.id, {
      agentTurn: { ...agentTurn, items: [...items] },
      progress: view.content ? '70%' : view.toolActivity.length ? '50%' : '35%',
    });
  };

  const completeTask = () => {
    const view = deriveTurnView(items);
    const hasOutput = hasCompletedAgentTurnOutput(view, items, agentTurn.productWidget, executedBatchActions.size > 0);
    agentTurn.statusText = undefined;
    updateGenerationTask(task.id, {
      status: hasOutput ? 'SUCCESS' : 'FAILURE',
      progress: hasOutput ? '100%' : undefined,
      submissionRecoveryRequired: false,
      failReason: hasOutput ? undefined : '模型没有返回内容，请重试。',
      agentTurn: { ...agentTurn, items: [...items], reply: view.content, thinking: view.thinking, toolActivity: view.toolActivity },
    });
  };

  const failTask = (reason: string) => {
    agentTurn.statusText = undefined;
    items = finishInterruptedItems(items, false);
    const view = deriveTurnView(items);
    updateGenerationTask(task.id, {
      status: 'FAILURE',
      submissionRecoveryRequired: false,
      failReason: reason,
      agentTurn: { ...agentTurn, items: [...items], reply: view.content, thinking: view.thinking, toolActivity: view.toolActivity },
    });
  };

  try {
    for await (const event of readSseEvents<AssistantSSEEvent>(response.body, local.signal)) {
      if (local.signal.aborted) break;
      if (event.type === 'item/toolCall/completed' && event.action?.action === 'generate_batch' && event.status === 'done' && !executedBatchActions.has(event.itemId)) {
        executedBatchActions.add(event.itemId);
        try {
          const receipts = await executeGenerationBatchAction(event.action, 'agent', threadId, currentPrompt, local.signal);
          agentTurn.generationNotice = `已保留 ${receipts.reduce((sum, receipt) => sum + receipt.taskIds.length, 0)} 项提交记录，可在对应回复清单或下方媒体卡片查看进度。`;
        } catch (error) { agentTurn.generationNotice = `批量生成未提交：${error instanceof Error ? error.message : '请检查清单设置'}`; }
      }
      if (typeof event.type === 'string' && event.type.startsWith('item/')) {
        items = applyItemEvent(items, event);
        flushUpdate(event.type.endsWith('/completed') || event.type.endsWith('/started'));
      }
      switch (event.type) {
        case 'usage':
          recordAgentTaskUsage({ usageScope }, agentTurn.turnId || turnId, agentTurn.modelUsed || model, event.usage);
          break;
        case 'turn/started':
          agentTurn.turnId = event.turnId || turnId;
          if (event.model) agentTurn.modelUsed = event.model;
          break;
        case 'status':
          if (event.message) {
            agentTurn.statusText = event.message;
            flushUpdate();
          }
          break;
        case 'meta':
          agentTurn.productWidget = readProductWidget(event.productWidget) || agentTurn.productWidget;
          if (event.modelUsed) agentTurn.modelUsed = event.modelUsed;
          break;
        case 'turn/snapshot': {
          const snapshot = readAgentTurnSnapshot(event.snapshot, agentTurn.turnId || turnId, threadId);
          if (!snapshot) throw new Error('对话快照与当前任务不匹配');
          recordAgentTaskUsage({ usageScope }, agentTurn.turnId || turnId, snapshot.modelUsed || agentTurn.modelUsed || model, snapshot.usage);
          items = restoreAgentTurnItems(items, snapshot);
          agentTurn.productWidget = snapshot.productWidget || agentTurn.productWidget;
          if (snapshot.modelUsed) agentTurn.modelUsed = snapshot.modelUsed;
          if (snapshot.status === 'failed' || snapshot.status === 'interrupted') {
            failTask(snapshot.error || (snapshot.status === 'interrupted'
              ? '本轮已中断，已生成内容已保留。' : '模型执行中遇到异常，请检查配置后重试。'));
            return;
          }
          receivedTerminal = snapshot.status === 'completed';
          flushUpdate(true);
          break;
        }
        case 'turn/completed':
          recordAgentTaskUsage({ usageScope }, agentTurn.turnId || turnId, agentTurn.modelUsed || model, event.usage);
          receivedTerminal = true;
          break;
        case 'done':
          receivedTerminal = true;
          break;
        case 'turn/interrupted':
        case 'error':
          failTask(event.type === 'error' ? event.error || '模型执行中遇到异常，请检查配置后重试。' : '本轮已中断，已生成内容已保留。');
          return;
        default:
          break;
      }
      if (receivedTerminal) break;
    }

    if (local.signal.aborted) {
      void interruptAgentTurn(agentTurn.turnId || turnId, threadId).catch(() => undefined);
      return;
    }
    if (!receivedTerminal) throw new Error('连接在模型回复完成前关闭');
    completeTask();
  } catch (streamErr: unknown) {
    if (local.signal.aborted) {
      void interruptAgentTurn(agentTurn.turnId || turnId, threadId).catch(() => undefined);
      return;
    }
    agentTurn.statusText = '连接暂时中断，正在恢复本轮结果…';
    flushUpdate(true);
    let recoveryTimedOut = false;
    const snapshot = await recoverAgentTurn(agentTurn.turnId || turnId, threadId, local.signal, (saved) => {
      recordAgentTaskUsage({ usageScope }, agentTurn.turnId || turnId, saved.modelUsed || agentTurn.modelUsed || model, saved.usage);
      items = restoreAgentTurnItems(items, saved);
      agentTurn.productWidget = saved.productWidget || agentTurn.productWidget;
      if (saved.modelUsed) agentTurn.modelUsed = saved.modelUsed;
      flushUpdate(true);
    }, undefined, () => { recoveryTimedOut = true; }).catch(() => null);
    if (local.signal.aborted) {
      void interruptAgentTurn(agentTurn.turnId || turnId, threadId).catch(() => undefined);
      return;
    }
    if (snapshot?.status === 'completed') {
      completeTask();
      return;
    }
    if (recoveryTimedOut) {
      failTask('等待模型回复超时，请重试。');
      return;
    }
    if (!snapshot || snapshot.status === 'running' || snapshot.status === 'awaiting_approval') {
      requireRecovery('原对话结果暂时无法确认');
      return;
    }
    const msg = snapshot?.error || (snapshot?.status === 'interrupted' ? '本轮已中断，已生成内容已保留。'
      : streamErr instanceof Error ? streamErr.message : String(streamErr));
    failTask(`读取模型回复中断: ${msg}`);
  } finally {
    liveStops.delete(task.id);
    signal?.removeEventListener('abort', stop);
  }
}
