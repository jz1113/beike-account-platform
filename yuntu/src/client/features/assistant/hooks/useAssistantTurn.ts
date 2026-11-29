import { apiFetch } from '@client/shared/api/apiClient';
import {
approveAssistantTool,
executeClientToolAction,
fetchAssistantTurnSnapshot,
} from '@client/features/assistant/api/assistantClientActions';
import type {
ApprovalDecision,
RunTurnParams,
ToolActivityEntry,
TurnStreamState,
} from '@client/features/assistant/model/assistantTurnTypes';
import { getGatewayClientHeaders, getMultimodalClientOverrides } from '@client/shared/api/gatewayClient';
import { gatewayHeaders, prepareTextRequest } from '@client/shared/api/modelRequests';
import { getWorkspaceSecret } from '@client/shared/api/workspaceClient';
import { t } from '@client/shared/i18n';
import { readEffectiveModalityModels } from '@client/shared/models/modalityPreferences';
import { hasWorkflowModelConfiguration,resolveAssistantModelSelection } from '@client/shared/models/modelPreferences';
import { loadPromptPreferences } from '@client/shared/prompt-bar/promptBarPreferencesTypes';
import { readReportedUsage } from '@client/shared/utils/modelUsage';
import type { ProductWidgetData } from '@client/store';
import { isAssistantSessionDeleted } from '@client/store/persist/index';
import { prepareAgentMediaRequest } from '@shared/domain/assistant/mediaAnalysis';
import { normalizeAssistantItems,normalizeAssistantTask } from '@shared/domain/assistant/normalizeAssistantItems';
import type {
ApprovalRequestItem,
AssistantItem,
} from '@shared/domain/assistant/types';
import { isPlatformCloudRoute } from '@shared/domain/models/platformRelayCatalog';
import { useCallback,useRef } from 'react';
import {
applyItemEvent,
assistantRetryTurnId,
AssistantTurnNotDispatchedError,
deriveLegacyState,
finishInterruptedItems,
initialState,
prepareAssistantUsage,
readAssistantEvents,
recordAssistantChatUsage,
recoverDeferredToolActions,
submitPreparedAssistantTurn,
} from "../application/assistantActivity";

export function useAssistantTurn() {
  const turnIdRef = useRef<string | null>(null);
  /** 安全：记录**上一个**已完成的 turnId，用于断线重连时恢复快照（避免用新生成的 ID 查历史） */
  const lastTurnIdRef = useRef<string | null>(null);
  const stateRef = useRef<TurnStreamState>(initialState());
  const itemsRef = useRef<AssistantItem[]>([]);
  const turnIdForApprovalRef = useRef<string>('');

  const patch = useCallback((partial: Partial<TurnStreamState>, onUpdate: RunTurnParams['onUpdate'], deferPublish = false) => {
    stateRef.current = { ...stateRef.current, ...partial };
    onUpdate(partial, deferPublish);
  }, []);

  const handleApprovalDecision = useCallback(
    async (approvalId: string, decision: ApprovalDecision, onUpdate: RunTurnParams['onUpdate']) => {
      const turnId = turnIdRef.current;
      const approval = stateRef.current.pendingApprovals.find((item) => item.approvalId === approvalId);
      if (!turnId || !approval) throw new Error('审批请求已过期，请刷新当前任务');
      await approveAssistantTool(turnId, approvalId, decision);
      if (turnIdRef.current !== turnId || !stateRef.current.pendingApprovals.some((item) => item.approvalId === approvalId)) return;

      const nextItems = applyItemEvent(itemsRef.current, {
        type: 'item/approval/resolved',
        turnId,
        approvalId,
        decision,
      });
      itemsRef.current = nextItems;
      const legacy = deriveLegacyState(nextItems);
      patch(
        {
          ...legacy,
          sessionApprovals:
            decision === 'acceptForSession'
              ? [
                  ...stateRef.current.sessionApprovals, approval.toolName,
                ].filter((name, index, list) => list.indexOf(name) === index)
              : stateRef.current.sessionApprovals,
        },
        onUpdate,
      );
    },
    [patch],
  );

  /**
   * 恢复上轮对话进度（用于断线重连）。
   * 使用 lastTurnIdRef 而非当前 turnIdRef，确保查的是"上一轮"而非正在生成的"新 turn"。
   */
  const fetchTurnSnapshot = useCallback(
    async (turnId: string, showToast: (msg: string) => void, sessionId?: string) => {
      const targetTurnId = turnId || lastTurnIdRef.current;
      if (!targetTurnId) return null;
      try {
        const snapshot = await fetchAssistantTurnSnapshot(targetTurnId, sessionId);
        if (!snapshot) return null;
        recordAssistantChatUsage(snapshot.modelUsed || '', snapshot.usage, targetTurnId);
        showToast(t('assistant.messageUi.recovered'));
        return snapshot;
      } catch {
        return null;
      }
    },
    [],
  );

  const runTurn = useCallback(async (params: RunTurnParams) => {
    const {
      sessionId,
      messages,
      model,
      fallbackModels,
      historyLimit,
      systemPrompt,
      skillId,
      allowedTools,
      skillResources,
      skillCatalog,
      language,
      clientContext,
      sessionApprovals,
      signal,
      onUpdate,
      showToast,
    } = params;

    stateRef.current = { ...initialState(), sessionApprovals: [...sessionApprovals] };
    itemsRef.current = [];

    // Retries of the same prior attempt share an ID across tabs; a retry of its result gets a new ID.
    lastTurnIdRef.current = turnIdRef.current;
    const nextTurnId = params.retryParentId === undefined
      ? `turn_${Date.now()}_${Math.random().toString(36).slice(2, 8)}`
      : assistantRetryTurnId(sessionId, params.assistantMsgId, params.retryParentId);
    turnIdRef.current = nextTurnId;
    turnIdForApprovalRef.current = nextTurnId;
    patch({}, onUpdate);

    const prefs = loadPromptPreferences();
    const media = prepareAgentMediaRequest(messages, skillId, false, undefined, params.agentInput);
    if (media.issue) throw new AssistantTurnNotDispatchedError(media.issue);
    const hadConfiguredRoutes = readEffectiveModalityModels('chat').configured || hasWorkflowModelConfiguration() || isPlatformCloudRoute(model);
    const checkRoute = (originalRoute?: string) => {
      const configured = hadConfiguredRoutes || readEffectiveModalityModels('chat').configured || hasWorkflowModelConfiguration();
      const route = configured ? resolveAssistantModelSelection(model) : model;
      if (!route || (originalRoute && route !== originalRoute)) {
        throw new AssistantTurnNotDispatchedError('原对话模型线路已停用或不可用，请选择可用线路重新发送');
      }
      return route;
    };
    const route = checkRoute();
    const { apiFormat, textProtocol, customBaseUrl, customApiKey } = getMultimodalClientOverrides(route);
    const headers = getGatewayClientHeaders(route);
    if (textProtocol === 'openai' && customBaseUrl && customApiKey
      && (headers['x-custom-base-url'] || headers['x-custom-api-key'])) {
      headers['x-custom-base-url'] = customBaseUrl;
      headers['x-custom-api-key'] = customApiKey;
    }

    const request = prepareTextRequest({
      method: 'POST',
      headers: {
        'Content-Type': 'application/json',
        'x-custom-base-url': '', 'x-custom-api-key': '', 'x-custom-protocol': '',
        ...headers, 'x-workspace-token': getWorkspaceSecret(),
      },
      body: JSON.stringify({
        threadId: sessionId,
        turnId: nextTurnId,
        messages: media.messages,
        model: route,
        apiFormat,
        strictImageAttachments: true,
        reasoningEffort: params.reasoningEffort || prefs.reasoning?.reasoningEffort || 'medium',
        generationMode: 'auto',
        fallbackModels,
        historyLimit,
        runMode: params.runMode,
        referenceScope: params.referenceScope,
        systemPrompt,
        skillId,
        allowedTools,
        ...(skillResources?.length ? { skillResources } : {}),
        ...(media.enableAgentTools && skillCatalog?.length ? { skillCatalog } : {}),
        enableAgentTools: media.enableAgentTools,
        language,
        clientContext,
        sessionApprovals: stateRef.current.sessionApprovals,
      }),
      signal,
    }, { fallback: true, assistantAttachments: true });
    if (!request || typeof request.body !== 'string') throw new Error('对话请求准备失败，本次未提交');
    const wire = { customBaseUrl: '', customApiKey: '', ...JSON.parse(request.body) };
    request.body = JSON.stringify(wire);
    request.headers = gatewayHeaders(request.headers);
    prepareAssistantUsage(nextTurnId, wire, Object.fromEntries(new Headers(request.headers)));
    const res = await submitPreparedAssistantTurn(nextTurnId, params.onTurnPrepared, () => {
      checkRoute(route);
      return apiFetch('/api/assistant/turn/start', request, () => {
        if (isAssistantSessionDeleted(sessionId)) throw new AssistantTurnNotDispatchedError('原对话已删除，本次未提交');
      });
    }, signal);

    const contentType = res.headers.get('content-type') || '';
    if (contentType.includes('application/json')) {
      const data = await res.json();
      recordAssistantChatUsage(data.modelUsed || model, data.usage, nextTurnId);
      if (!res.ok || !data.success) {
        if (res.status === 410 && data.submissionNotDispatched === true) {
          params.onSessionDeleted?.();
          throw new AssistantTurnNotDispatchedError(data.error || '原对话已删除，本次未提交');
        }
        if ((res.status === 400 || res.status === 413) && data.submissionNotDispatched === true) {
          throw new AssistantTurnNotDispatchedError(data.error || '服务端在任务开始前拒绝了请求，请修正后重试');
        }
        throw Object.assign(new Error(data.error || 'Assistant request failed'), {
          status: res.status, gatewayStatus: data.gatewayStatus, code: data.code,
        });
      }
      patch({ content: data.reply || '' }, onUpdate, true);
      return stateRef.current;
    }

    if (!res.ok) throw new Error(`AI 助手请求失败（HTTP ${res.status}）`);
    if (!contentType.includes('text/event-stream')) throw new Error('AI 助手返回了无效的流式响应');
    if (!res.body) throw new Error('未获取到流式响应体');

    let receivedTerminal = false;
    let receivedResponseDelta = false;
    let receivedSnapshot = false;
    const executedActions = new Set<string>();
    try {
      for await (const evt of readAssistantEvents(res.body, signal)) {
        if (!receivedResponseDelta && (evt.type === 'delta' || evt.type === 'thinking'
          || evt.type === 'item/agentMessage/delta' || evt.type === 'item/agentReasoning/delta')) {
          receivedResponseDelta = true;
          await params.onFirstResponseDelta?.();
        }
        if (evt.type === 'turn/snapshot' && ((evt.snapshot?.threadId && evt.snapshot.threadId !== sessionId) || (evt.snapshot?.id && evt.snapshot.id !== turnIdRef.current))) throw new Error('对话快照与当前任务不匹配');
        if (evt.type === 'usage' || evt.type === 'turn/completed' || (evt.type === 'turn/snapshot' && evt.snapshot?.usage)) {
          const usage = evt.type === 'turn/snapshot' ? evt.snapshot.usage : evt.usage;
          recordAssistantChatUsage(evt.type === 'turn/snapshot' ? evt.snapshot.modelUsed || stateRef.current.modelUsed : stateRef.current.modelUsed, usage, nextTurnId);
          const reported = readReportedUsage(usage);
          if (reported) stateRef.current = { ...stateRef.current, usage: reported };
        }
        if (evt.type === 'done' || evt.type === 'turn/completed') receivedTerminal = true;
        if (evt.type === 'turn/interrupted') throw new Error('对话已中断，已生成内容已保留，请重试。');

        if (evt.type === 'turn/started' && evt.turnId) {
          if (evt.threadId && evt.threadId !== sessionId) throw new Error('对话响应与当前会话不匹配');
          // Server normally echoes nextTurnId; still accept its canonical ID.
          turnIdRef.current = evt.turnId;
          turnIdForApprovalRef.current = evt.turnId;
        }

        // turn/snapshot: 直接替换 item[]，重建 UI
        if (evt.type === 'turn/snapshot' && evt.snapshot) {
          if ((evt.snapshot.threadId && evt.snapshot.threadId !== sessionId) || (evt.snapshot.id && evt.snapshot.id !== turnIdRef.current)) throw new Error('对话快照与当前任务不匹配');
          const snapItems = normalizeAssistantItems(evt.snapshot.items);
          receivedSnapshot = true;
          itemsRef.current = snapItems;
          // 同步 pendingApprovals 的 turnId
          const legacy = deriveLegacyState(snapItems);
          patch(
            {
              ...legacy,
              deferredToolActions: recoverDeferredToolActions(snapItems, stateRef.current) ?? [],
              ...(normalizeAssistantTask(evt.snapshot.task) ? { task: normalizeAssistantTask(evt.snapshot.task) } : {}),
              modelUsed: evt.snapshot.modelUsed || stateRef.current.modelUsed,
              pendingApprovals: legacy.pendingApprovals.map((a) => ({
                ...a,
                turnId: turnIdForApprovalRef.current,
              })),
            },
            onUpdate, true,
          );
          continue;
        }

        if (evt.type === 'meta') {
          patch(
            {
              modelUsed: evt.modelUsed || model,
              productWidget: evt.productWidget as ProductWidgetData | undefined,
              streamingStatus: undefined,
            },
            onUpdate, Boolean(evt.productWidget),
          );
          if (evt.modelSwitched && evt.modelUsed && evt.modelUsed !== model) {
            showToast(t('assistant.messageUi.switchedModel', { model: evt.modelUsed }));
          }
        }

        if (evt.type === 'task') {
          const task = normalizeAssistantTask(evt.task);
          if (task) patch({ task }, onUpdate);
        }
        if ((evt.type === 'turn/completed' || evt.type === 'done') && stateRef.current.task?.status === 'running') {
          patch({ task: { ...stateRef.current.task, status: 'completed', stage: '本轮已完成' } }, onUpdate, true);
        }
        if (evt.type === 'status' && evt.message) {
          patch({ streamingStatus: String(evt.message) }, onUpdate);
        }

        // ── Codex-style item/* events (primary path) ──
        if (evt.type && typeof evt.type === 'string' && evt.type.startsWith('item/')) {
          if (evt.type === 'item/toolCall/completed' && evt.action && evt.status === 'done' && !executedActions.has(evt.itemId)) {
            executedActions.add(evt.itemId);
            const applied = await executeClientToolAction(evt.action, showToast, sessionId,
              messages.findLast(message => message.role === 'user')?.content || '', signal, false, params.assistantMsgId);
            if (applied === false) {
              stateRef.current.deferredToolActions = [...(stateRef.current.deferredToolActions || []), evt.itemId];
            } else {
              stateRef.current.appliedToolActions = [...(stateRef.current.appliedToolActions || []), evt.itemId];
              stateRef.current.deferredToolActions = stateRef.current.deferredToolActions?.filter(id => id !== evt.itemId);
            }
            signal?.throwIfAborted();
          }
          const nextItems = applyItemEvent(itemsRef.current, evt);
          itemsRef.current = nextItems;
          const legacy = deriveLegacyState(nextItems);
          // 注入 turnId 到 pendingApprovals
          const pendingApprovals = legacy.pendingApprovals.map((a) => ({
            ...a,
            turnId: turnIdForApprovalRef.current,
          }));
          // sessionApprovals 增量更新
          let nextSessionApprovals = stateRef.current.sessionApprovals;
          if (evt.type === 'item/approval/resolved' && evt.decision === 'acceptForSession') {
            const ap = nextItems.find(
              (x) => x.kind === 'approvalRequest' && (x as ApprovalRequestItem).approvalId === evt.approvalId,
            ) as ApprovalRequestItem | undefined;
            if (ap && !nextSessionApprovals.includes(ap.toolName)) {
              nextSessionApprovals = [...nextSessionApprovals, ap.toolName];
            }
          }
          patch(
            {
              ...legacy,
              pendingApprovals,
              sessionApprovals: nextSessionApprovals,
              deferredToolActions: stateRef.current.deferredToolActions,
              appliedToolActions: stateRef.current.appliedToolActions,
              ...(evt.type === 'item/agentMessage/delta' ? { streamingStatus: undefined } : {}),
            },
            onUpdate, receivedSnapshot || evt.type === 'item/agentMessage/completed' || evt.type === 'item/agentReasoning/completed',
          );

          continue;
        }

        // ── Legacy events (backward compat) ──
        if (evt.type === 'delta' && evt.content && !itemsRef.current.some((item) => item.kind === 'agentMessage')) {
          patch(
            {
              content: stateRef.current.content + evt.content,
              streamingStatus: undefined,
            },
            onUpdate,
          );
        }

        if (evt.type === 'thinking' && evt.content && !itemsRef.current.some((item) => item.kind === 'agentReasoning')) {
          patch({ thinking: stateRef.current.thinking + evt.content }, onUpdate);
        }

        if ((evt.type === 'tool_call' || evt.type === 'tool_result') && !itemsRef.current.some((item) => item.kind === 'toolCall')) {
          const prev = [...stateRef.current.toolActivity];
          const idx = prev.findIndex((t) => t.name === evt.name && t.status === 'running');
          const visualImages = evt.type === 'tool_result' ? evt.visualImages : undefined;
          const entry: ToolActivityEntry = {
            name: evt.name,
            displayName: evt.displayName || evt.name,
            status: (evt.status === 'done' || evt.status === 'error' || evt.status === 'declined' || evt.status === 'cancelled' ? evt.status : 'running') as ToolActivityEntry['status'],
            detail: evt.detail,
            action: evt.type === 'tool_result' ? evt.action : undefined,
            ...(visualImages ? { visualImages } : {}),
          };

          if (evt.type === 'tool_result' && idx >= 0) {
            prev[idx] = {
              ...entry,
              visualImages: visualImages || prev[idx].visualImages,
            };
          } else if (evt.type === 'tool_call') {
            prev.push(entry);
          } else {
            prev.push(entry);
          }
          if (evt.type === 'tool_result' && idx >= 0 && evt.action && evt.status === 'done') {
            const applied = await executeClientToolAction(evt.action, showToast, sessionId,
              messages.findLast(message => message.role === 'user')?.content || '', signal, false, params.assistantMsgId);
            if (applied === false) {
              stateRef.current.deferredToolActions = [...(stateRef.current.deferredToolActions || []), `legacy:${idx >= 0 ? idx : prev.length - 1}`];
            }
            signal?.throwIfAborted();
          }
          patch({ toolActivity: prev, deferredToolActions: stateRef.current.deferredToolActions }, onUpdate);
        }

        if (evt.type === 'tool_visual_inspection') {
          const inspEvt = evt;
          const prev = [...stateRef.current.toolActivity];
          const idx = prev.findIndex((t) => t.name === inspEvt.toolName);
          if (idx >= 0) {
            prev[idx] = {
              ...prev[idx],
              visualImages: inspEvt.images || prev[idx].visualImages,
              detail: inspEvt.message || prev[idx].detail,
            };
            patch({ toolActivity: prev }, onUpdate);
          }
        }

        if (evt.type === 'error') {
          throw new Error(evt.error || '流式传输异常');
        }
        if (receivedTerminal) break;
      }
    } catch (streamErr: unknown) {
      // 将 SSE 错误交给调用方提示用户并尝试重连。
      itemsRef.current = finishInterruptedItems(itemsRef.current, signal.aborted);
      patch({ ...(!receivedSnapshot && itemsRef.current.length ? deriveLegacyState(itemsRef.current) : { pendingApprovals: [] }), streamingStatus: undefined,
        ...(stateRef.current.task ? { task: { ...stateRef.current.task, status: signal.aborted ? 'cancelled' : 'failed', stage: signal.aborted ? '用户已停止' : '本轮未完成' } } : {}),
      }, onUpdate, receivedSnapshot || signal.aborted);
      console.error('[SSE stream error]', streamErr);
      throw streamErr instanceof Error
        ? streamErr
        : new Error(typeof streamErr === 'string' ? streamErr : 'SSE 流异常断开');
    }

    if (!receivedTerminal) {
      itemsRef.current = finishInterruptedItems(itemsRef.current, false);
      patch({ ...(itemsRef.current.length ? deriveLegacyState(itemsRef.current) : { pendingApprovals: [] }), streamingStatus: undefined,
        ...(stateRef.current.task ? { task: { ...stateRef.current.task, status: 'failed', stage: '连接中断，执行结果待核实' } } : {}),
      }, onUpdate, receivedSnapshot);
      throw new Error('对话连接意外断开（服务重启或网络中断），已生成内容已保留，请重试。');
    }
    return stateRef.current;
  }, [patch]);

  return {
    runTurn,
    handleApprovalDecision,
    turnIdRef,
    fetchTurnSnapshot,
    /** 当前 turn 的 items[]（Codex-style 单一数据源） */
    getItems: () => itemsRef.current,
  };
}
