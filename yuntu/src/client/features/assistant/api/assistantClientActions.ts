import { currentBatchSettings, executeGenerationBatchAction } from '@client/store/agentBatchAdapter';
import { readGenerationBatchDraft } from '@client/shared/agent/dispatchGenerationBatch';
import { assistantPromptSource,canvasFrameReferencesForEntry } from '@client/shared/agent/generationBatchSources';
import { prepareBatchVideoPrompt } from '@client/shared/agent/batchReferences';
import { batchVideoParameters } from '@client/shared/agent/buildGenerationPromptBatch';
import { apiFetch } from '@client/shared/api/apiClient';
import { apiRequest } from '@client/shared/api/apiRequest';
import { useAppStore } from '@client/store';
import type { AssistantTurn } from '@shared/domain/assistant/types';
import { normalizeAssistantItems,normalizeAssistantTask } from '@shared/domain/assistant/normalizeAssistantItems';
import type { ApprovalDecision } from '../model/assistantTurnTypes';
import { isAppView, requestEcommerceCanvas } from '@client/store/appView';
import { getReplyReferenceMedia,prepareAssistantImagePrompt } from '@client/shared/agent/batchReferences';
import { runAssistantSessionAction,runAssistantSessionOperation,verifyAssistantSessionDeleted } from '@client/store/persist/index';
import { canvasDraftActionSchema,canvasWorkflowActionSchema } from '@shared/contracts/assistant';
import { consumeStagedCanvasBatch,peekStagedCanvasBatch } from '@client/shared/workspace/canvasBatchStaging';
import {
applyCanvasWorkspaceDrafts,
canvasAssistantProjectId,
getActiveCanvasProjectId,
hasCanvasWorkflowOperation,
startCanvasWorkflow,
} from '@client/shared/workspace/canvasWorkspace';
import { assistantToolActionId } from "../application/assistantActivity";

async function readSnapshotResponse(res: Response, turnId: string, threadId?: string): Promise<AssistantTurn | null> {
  if (!res.ok) return null;
  const data = await res.json().catch(() => null);
  const snapshot = data?.snapshot;
  if (
    data?.success !== true ||
    !snapshot ||
    snapshot.id !== turnId ||
    typeof snapshot.threadId !== 'string' ||
    (threadId && snapshot.threadId !== threadId) ||
    !['running', 'awaiting_approval', 'completed', 'interrupted', 'failed'].includes(snapshot.status)
  ) {
    return null;
  }
  return {
    ...snapshot,
    items: normalizeAssistantItems(snapshot.items),
    task: normalizeAssistantTask(snapshot.task),
    modelUsed: typeof snapshot.modelUsed === 'string' ? snapshot.modelUsed : undefined,
  };
}

export async function fetchAssistantTurnSnapshot(turnId: string, threadId?: string): Promise<AssistantTurn | null> {
  const res = await apiRequest('GET', '/api/assistant/turns/{turnId}/snapshot', { pathParams: { turnId } });
  return readSnapshotResponse(res, turnId, threadId);
}

export async function approveAssistantTool(
  turnId: string,
  approvalId: string,
  decision: ApprovalDecision,
): Promise<boolean> {
  const res = await apiFetch('/api/assistant/turn/approve', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ turnId, approvalId, decision }),
  });
  const data = await res.json();
  if (!res.ok || !data.success) throw new Error(data.error || '审批提交失败，请重试');
  return true;
}

export async function executeClientToolAction(
  action: Record<string, unknown> | undefined,
  showToast: (msg: string) => void,
  originSessionId?: string,
  originUserText = '',
  signal?: AbortSignal,
  manual = false,
  originReplyId?: string,
): Promise<boolean> {
  if (!action?.action || !originSessionId) return true;
  if (action.action === 'apply_canvas_drafts' && !manual) return false;

  const sessionDeleted = async () => {
    if (!await verifyAssistantSessionDeleted(originSessionId, signal)) return false;
    useAppStore.getState().reconcileAssistantDeletions();
    return true;
  };
  try {
    if (await sessionDeleted()) return true;
    let applied = false;
    const run = manual ? runAssistantSessionOperation : runAssistantSessionAction;
    const result = await run(originSessionId, async operationSignal => {
      operationSignal.throwIfAborted();
      if (useAppStore.getState().currentAssistantSessionId !== originSessionId) return;
      applied = await applyClientToolAction(action, showToast, originSessionId, originUserText, operationSignal, originReplyId);
    }, signal);
    if (result === 'deleted' || (!applied && await sessionDeleted())) {
      useAppStore.getState().reconcileAssistantDeletions();
      return true;
    }
    if (!applied && !signal?.aborted && action.action !== 'apply_canvas_drafts') showToast('已保留工具结果，可在原回复中应用');
    return applied;
  } catch {
    if (!signal?.aborted) showToast('暂时无法确认原会话状态，已暂停工具操作');
    return false;
  }
}

async function applyClientToolAction(
  action: Record<string, unknown>,
  showToast: (msg: string) => void,
  originSessionId: string,
  originUserText: string,
  signal?: AbortSignal,
  originReplyId?: string,
): Promise<boolean> {
  const store = useAppStore.getState();
  if (store.currentAssistantSessionId !== originSessionId) {
    showToast('原会话的操作结果已保留；切换会话后不会修改当前工作区');
    return false;
  }

  switch (action.action) {
    case 'apply_canvas_drafts': {
      const draft = canvasDraftActionSchema.safeParse(action);
      const messages = store.assistantSessions.find(session => session.id === originSessionId)?.messages || [];
      const index = messages.findIndex(message => message.id === originReplyId);
      const reply = messages[index];
      const source = index > 0 ? messages.slice(0, index).findLast(message => message.role === 'user') : undefined;
      const snapshot = source?.workspaceSnapshot;
      const hasPendingDraft = (reply?.items || []).some(item => {
        const id = assistantToolActionId(item);
        return id && (item.kind === 'toolCall' || item.kind === 'toolResult') && item.action?.operationId === action.operationId
          && reply?.deferredToolActions?.includes(id);
      });
      if (!draft.success || !hasPendingDraft || store.currentView !== 'canvas' || snapshot?.projectId !== draft.data.projectId
        || canvasAssistantProjectId(originSessionId) !== draft.data.projectId) {
        showToast('这份草稿不属于当前画布或已应用');
        return false;
      }
      try {
        const batch = draft.data.nodes.some(node => node.frameReferences) ? assistantPromptSource(messages, reply, originSessionId) : undefined;
        const saved = batch?.canvasDraftOperationId === draft.data.operationId ? readGenerationBatchDraft(batch) : undefined;
        const settings = batch ? saved?.settings ?? currentBatchSettings() : undefined;
        const nodes = draft.data.nodes.map((node, i) => {
          if (!node.frameReferences || !batch || !settings || batch.canvasDraftOperationId !== draft.data.operationId) return node;
          const original = batch.entries.find(item => item.id === String(i + 1));
          if (!original?.frameIndexes) return node;
          const edit = saved?.entries.find(item => item.id === original.id);
          const entry = { ...original, ...edit, frameIndexes: edit?.frameIndexes ?? original.frameIndexes };
          const frameReferences = canvasFrameReferencesForEntry(batch, entry.frameIndexes);
          const prepared = prepareBatchVideoPrompt(entry.prompt, batch.media, undefined, entry.frameIndexes);
          const video = batchVideoParameters(settings, entry, prepared);
          return { ...node, text: prepared.prompt, frameReferences,
            videoSettings: { model: settings.videoModel, aspect: video.aspect, quality: video.resolution, duration: video.duration,
              audio: video.audioSupported ? settings.videoGenerateAudio ?? false : undefined, contextIrEnabled: settings.videoContextIrEnabled },
          };
        });
        await applyCanvasWorkspaceDrafts({ ...draft.data, nodes }, snapshot.references?.map(ref => ref.id) ?? []);
        showToast(`已加入画布 · ${draft.data.nodes.length} 个节点`);
        return true;
      } catch (error) {
        showToast(error instanceof Error ? error.message : '画布草稿未能保存');
        return false;
      }
    }
    case 'generate_batch': {
      try {
        const receipts = await executeGenerationBatchAction(action, 'assistant', originSessionId, originUserText, signal);
        showToast(`已保留 ${receipts.reduce((sum, receipt) => sum + receipt.taskIds.length, 0)} 项提交记录，请在原回复清单查看进度`);
        return true;
      } catch (error) {
        showToast(error instanceof Error ? error.message : '批量生成未提交');
        return false;
      }
    }
    case 'run_canvas_workflow': {
      const parsed = canvasWorkflowActionSchema.safeParse(action);
      const messages = store.assistantSessions.find(session => session.id === originSessionId)?.messages || [];
      const index = messages.findIndex(message => message.id === originReplyId);
      const source = index > 0 ? messages.slice(0, index).findLast(message => message.role === 'user') : undefined;
      if (!parsed.success || !source || store.currentView !== 'canvas' || source.workspaceSnapshot?.projectId !== parsed.data.projectId
        || canvasAssistantProjectId(originSessionId) !== parsed.data.projectId || getActiveCanvasProjectId() !== parsed.data.projectId) {
        showToast('这次画布工作流调度不属于当前画布，未执行');
        return false;
      }
      // 序号与发送给模型的图片顺序一致：先画布引用，再用户上传
      const images = (source.attachments || []).filter(item => item.type === 'image' && item.url);
      const pick = (position?: number) => {
        if (position === undefined) return undefined;
        const image = images[position - 1];
        if (!image) throw new Error(`本条消息没有第 ${position} 张图片`);
        return { url: image.url, name: image.name };
      };
      const workflowLabel =
        parsed.data.kind === 'workshop'
          ? '商品图文工作流'
          : parsed.data.kind === 'sales'
            ? '商品短片工作流'
            : '封面工作流';
      try {
        const {
          operationId,
          kind,
          stage,
          title,
          brief,
          note,
          ratio,
          clearStyle,
          stagedBatchId,
          folderRatio,
        } = parsed.data;
        if (hasCanvasWorkflowOperation(operationId)) {
          showToast(`这次${workflowLabel}调度已提交过，不会重复执行`);
          return true;
        }
        const stagedBatch = stagedBatchId
          ? peekStagedCanvasBatch(stagedBatchId, parsed.data.projectId)
          : undefined;
        if (stagedBatchId && !stagedBatch) {
          throw new Error('待导入的批次已失效，请重新拖入图片文件夹或表格');
        }
        const started = startCanvasWorkflow(parsed.data.projectId, {
          operationId,
          kind,
          stage,
          title,
          brief,
          note,
          ratio,
          clearStyle,
          folderRatio,
          stagedBatch,
          product: pick(parsed.data.productImage),
          style: pick(parsed.data.styleImage),
        });
        if (stagedBatchId) {
          consumeStagedCanvasBatch(stagedBatchId, parsed.data.projectId);
        }
        showToast(
          started
            ? `已交给${workflowLabel}：由画布节点构建提示词并执行`
            : `这次${workflowLabel}调度已提交过，不会重复执行`,
        );
        return true;
      } catch (error) {
        showToast(error instanceof Error ? error.message : `${workflowLabel}未能启动`);
        return false;
      }
    }
    case 'navigate': {
      const target = action.target_view as string;
      if (target === 'workshop' || target === 'buyer_show') {
        requestEcommerceCanvas();
        showToast(String(action.message || '已打开电商图文画布'));
      } else if (target && isAppView(target)) {
        store.setCurrentView(target);
        showToast(String(action.message || '已切换工作台视图'));
      } else if (target) showToast('这个页面已经收进首页或画布');
      break;
    }
    case 'load_workshop_product': {
      const product = action.product as Record<string, unknown> | undefined;
      const images = action.images as { main?: string[]; details?: string[]; skus?: string[] } | undefined;
      const urls = (value: unknown) => Array.isArray(value) ? value.filter((url): url is string => typeof url === 'string' && Boolean(url)) : [];
      const imageGroups = { main: urls(images?.main), details: urls(images?.details), skus: urls(images?.skus) };
      if (!product?.itemId || ![...imageGroups.main, ...imageGroups.details, ...imageGroups.skus].length) {
        showToast('未找到可载入的商品图片，请先采集商品或从商品库选择');
        break;
      }
      store.setProductData({ itemId: String(product.itemId), title: String(product.title || product.itemId),
        platform: String(product.platform || 'local'), price: typeof product.price === 'number' ? product.price : String(product.price || ''),
        picUrl: typeof product.picUrl === 'string' ? product.picUrl : imageGroups.main[0] }, imageGroups);
      showToast(String(action.message || '已装载至电商图文'));
      break;
    }
    case 'trigger_generate': {
      const prompt = String(action.prompt || '');
      if (!prompt.trim()) break;
      const messages = store.assistantSessions.find((session) => session.id === originSessionId)?.messages || [];
      const reply = originReplyId ? messages.find(message => message.id === originReplyId)
        : messages.findLast(message => message.role === 'assistant');
      try {
        const prepared = prepareAssistantImagePrompt(prompt, reply ? getReplyReferenceMedia(messages, reply.id) : []);
        store.invalidatePromptAttachments();
        store.setQuickRefImages(prepared.urls);
        store.setQuickPrompt(prepared.prompt);
        store.setQuickGenMode('image');
        store.setCurrentView('home');
        store.setIsAssistantOpen(false);
        showToast('已载入首页生图输入，请检查提示词、参考图和生成设置后点击生成');
      } catch (error) {
        showToast(error instanceof Error ? error.message : '生图提示词载入失败');
        return false;
      }
      break;
    }
    default:
      break;
  }
  return true;
}
