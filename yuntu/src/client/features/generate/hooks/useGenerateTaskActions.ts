import { useCallback, useRef } from 'react';
import { useAppStore, type AppState, type GenerationTask } from '@client/store';
import { cleanPromptText, getAspectRatioFromSize, stripWorkshopPromptGuards } from '@shared/domain/media/drawing';
import { getGatewayClientBaseUrl } from '@client/shared/api/gatewayClient';
import { getVideoModelById, isSandVideoModel, resolveVideoResolution } from '@shared/domain/media/video';
import { resolveVideoParameters } from '@shared/domain/media/videoCapabilities';
import { peekDepthSubmit } from '@client/shared/api/generation/depthGeneration';
import { registerRefMedia, registerRefMediaKind } from '@client/shared/media/refMediaRegistry';
import { createGenerationAttemptId, isDepthImageTask, isDepthVideoTask, prepareGenerationAttempt } from '@client/shared/media/generationAttempt';
import { queryOriginalGenerationBeforeRetry } from '@client/shared/media/generationRetryReceipt';
import { isAgentRetryArchiveUnverified, isStoredAgentSourceDeleted, readStoredGenerationTask } from '@client/store/persist/generation';
import { resolveAssistantModelSelection } from '@client/shared/models/modelPreferences';
import { selectedTextModel } from '@client/shared/models/modelSelection';
import { isImageTaskActive, isImageTaskFailed } from '@shared/domain/core/taskStatus';
import { loadPromptPreferences, savePromptPreferences, restoreImagePromptOptions } from '@client/shared/prompt-bar/promptBarPreferencesTypes';
import { isGenerateVideoTask } from '../model/generateWorkspaceLayout';

type VideoSettingsStore = Pick<AppState, 'setQuickVideoModel' | 'setQuickVideoAspectId' | 'setQuickVideoDuration' | 'setQuickVideoResolution' | 'setQuickVideoContextIrEnabled'>;

/** Reuse the saved channel and explicit false values from restored tasks. */
export function restoreVideoTaskSettings(store: VideoSettingsStore, task: GenerationTask) {
  const selection = task.modelRouteKey || task.model;
  if (selection) store.setQuickVideoModel(selection);
  store.setQuickVideoContextIrEnabled(task.videoContextIrEnabled ?? true);
  const resolution = task.videoResolution || task.quality;
  const baseUrl = getGatewayClientBaseUrl(selection);
  const aspect = getAspectRatioFromSize(task.size);
  const sand = isSandVideoModel(task.model) ? resolveVideoParameters(task.model, {
    mode: task.videoRefMode, duration: task.videoDuration, resolution,
    aspect: task.size?.includes('x') ? aspect : task.size,
  }, baseUrl) : undefined;
  store.setQuickVideoAspectId(sand?.aspect ?? aspect);
  store.setQuickVideoDuration(sand?.duration ?? (task.videoDuration || 5));
  store.setQuickVideoResolution(sand?.resolution ?? resolveVideoResolution(resolution, getVideoModelById(task.model, baseUrl)?.supportedResolutions));
}

function getLiveTask(task: GenerationTask): GenerationTask {
  const store = useAppStore.getState();
  const current = store.generationTasks.find((item) => item.id === task.id);
  if (current) return current;
  for (const session of store.sessions) {
    const item = session.tasks.find((candidate) => candidate.id === task.id);
    if (item) return item;
  }
  return task;
}

export function useGenerateTaskActions(onShowToast: (message: string) => void) {
  const pendingAttemptsRef = useRef(new Set<string>());

  const handleReuseTask = useCallback((task: GenerationTask) => {
    const store = useAppStore.getState();
    store.invalidatePromptAttachments();
    const depthVideo = isDepthVideoTask(task);
    const depthImage = isDepthImageTask(task);
    const video = isGenerateVideoTask(task);
    const audio = task.mediaType === 'audio';
    let references = task.referenceImages?.length ? task.referenceImages : task.images?.length ? task.images :
      [task.referenceImageUrl || task.sourceImageUrl || task.productImageUrl].filter((url): url is string => Boolean(url));
    if (task.referenceVideoUrls) {
      for (const url of references) registerRefMediaKind(url, task.referenceVideoUrls.includes(url) ? 'video' : 'image');
    }
    store.setQuickPrompt(stripWorkshopPromptGuards(cleanPromptText(task.prompt || '', true), true));
    store.setQuickGenMode(depthVideo ? 'depth-video' : depthImage ? 'depth-image' : video ? 'video' : audio ? 'audio' : 'image');
    store.setQuickCount(1);
    store.setQuickVideoCount(1);
    store.setQuickVideoFirstFrame(null);
    store.setQuickVideoLastFrame(null);
    store.setQuickVideoMultiFrames([]);
    store.setQuickVideoAudioRefs(video ? [...(task.referenceAudioUrls || [])] : []);
    if (depthVideo || depthImage) {
      if (task.depthStyle) store.setQuickDepthStyle(task.depthStyle);
      if (['fast', 'standard', 'high'].includes(task.quality)) {
        store.setQuickDepthQuality(task.quality as 'fast' | 'standard' | 'high');
      }
      const payload = peekDepthSubmit(task.id);
      if (payload?.file) {
        const url = URL.createObjectURL(payload.file);
        registerRefMedia(url, payload.file);
        references = [url];
      }
      onShowToast(payload?.file ? '已恢复深度生成参数和参考文件' : '已恢复深度生成参数，请确认参考文件后生成');
    } else if (audio) {
      const selection = task.modelRouteKey || task.model;
      if (selection) store.setQuickAudioModel(selection);
      const preferences = loadPromptPreferences();
      savePromptPreferences({ ...preferences, audio: {
        modelId: selection, format: task.audioFormat || 'mp3',
        voice: task.audioVoice || 'zh-female-commercial', speed: task.audioSpeed ?? 1,
      } });
    } else if (video) {
      restoreVideoTaskSettings(store, task);
      const preferences = loadPromptPreferences();
      savePromptPreferences({ ...preferences, video: { ...preferences.video, generateAudio: task.generateAudio ?? Boolean(task.referenceAudioUrls?.length) } });
      const refMode = task.videoRefMode || 'omni';
      store.setQuickVideoRefMode(refMode);
      if (refMode === 'first_last_frame') {
        store.setQuickVideoFirstFrame(task.firstFrameImage || references[0] || null);
        store.setQuickVideoLastFrame(task.lastFrameImage || references[1] || null);
        references = [];
      } else if (refMode === 'multi_frame') {
        store.setQuickVideoMultiFrames(references);
        references = [];
      }
    } else {
      const selection = task.modelRouteKey || task.model;
      if (selection) store.setQuickModel(selection);
      restoreImagePromptOptions(task.imageQuality, task.inferenceStrength);
      store.setQuickAspectId(getAspectRatioFromSize(task.size));
      store.setQuickQuality(['high', 'medium', 'low'].includes(task.quality)
        ? task.quality as 'high' | 'medium' | 'low' : 'high');
    }
    store.setQuickRefImages([...new Set(references)]);
    requestAnimationFrame(() => {
      const editors = document.querySelectorAll<HTMLElement>('[data-prompt-composer] [contenteditable="true"]');
      Array.from(editors).find(editor => editor.getClientRects().length)?.focus();
    });
  }, [onShowToast]);

  const startAttempts = useCallback(async (tasks: GenerationTask[], file?: File, replacementSelection?: string) => {
    if (!tasks.length) return false;
    const liveTasks = tasks.map(getLiveTask);
    const original = liveTasks[0];
    const agentRetry = liveTasks.length === 1 && (original.mediaType === 'agent' || original.id.startsWith('agent-task-'));
    if (agentRetry && !useAppStore.getState().generationHistoryReady) {
      onShowToast('正在恢复对话归档，请等待恢复完成后再试');
      return false;
    }
    if (liveTasks.some((task) => task.submissionRecoveryRequired)) {
      onShowToast('原任务提交结果待核对，请先核对原任务后再重试');
      return false;
    }
    const operationKey = tasks.map((task) => task.id).join(',');
    if (pendingAttemptsRef.current.has(operationKey)) return false;
    pendingAttemptsRef.current.add(operationKey);
    const sessionId = useAppStore.getState().currentSessionId;
    try {
      for (const task of liveTasks) {
        if (!(task.canvasProjectId || task.id.startsWith('studio-')) || !isImageTaskFailed(task.status) || task.resultUrl) continue;
        const resultUrl = await queryOriginalGenerationBeforeRetry(task);
        if (getLiveTask(task) !== task) throw new Error('原任务状态已更新，请重新检查后重试');
        if (resultUrl) {
          useAppStore.getState().updateGenerationTask(task.id,{status:'SUCCESS',progress:'100%',resultUrl,failReason:undefined,submissionRecoveryRequired:false});
          onShowToast('已恢复原任务结果，没有重新提交');
          return false;
        }
      }
      const batchId = createGenerationAttemptId('batch');
      if (agentRetry) {
        const commit = async () => {
          const state = useAppStore.getState();
          if (state.currentSessionId !== sessionId) return false;
          const current = getLiveTask(original);
          if (isStoredAgentSourceDeleted(current)) {
            onShowToast('原任务已删除，无法重试');
            return false;
          }
          if (isAgentRetryArchiveUnverified(current.id)) {
            onShowToast('暂时无法核对原对话回执，请恢复浏览器存储并刷新后再试');
            return false;
          }
          const saved = readStoredGenerationTask(current.id);
          const requiresRecovery = (live: GenerationTask, saved?: GenerationTask) => live.submissionRecoveryRequired || (saved && (saved.submissionRecoveryRequired
            || (isImageTaskActive(saved.status) && (saved.taskId || saved.agentTurn?.turnId))
            || (saved.status === 'SUCCESS' && live.status !== 'SUCCESS')));
          if ((current.status === 'SUCCESS' && original.status !== 'SUCCESS') || requiresRecovery(current, saved)) {
            onShowToast('原任务状态已更新，请刷新对话核对原结果');
            return false;
          }

          const ledger = { ...current.agentUploadedRefs, ...saved?.agentUploadedRefs };
          const completeSavedReferences = saved?.referenceImages?.length && !saved.referenceMediaMissing
            && saved.referenceImages.length >= (current.referenceImages?.length || 0);
          const referenceImages = completeSavedReferences ? saved.referenceImages
            : current.referenceImages?.map((url, index) => !current.referenceMediaMissing ? ledger[index] || url : url);
          const route = replacementSelection ? resolveAssistantModelSelection(replacementSelection) : undefined;
          if (replacementSelection && !route) {
            onShowToast('所选线路已停用或不可用，请重新选择');
            return false;
          }
          const attempt = await prepareGenerationAttempt({
            ...current, referenceImages, agentUploadedRefs: ledger,
            referenceMediaMissing: completeSavedReferences ? false : current.referenceMediaMissing,
            agentInput: saved?.agentInput || current.agentInput,
            ...(route ? { modelRouteKey: route, model: selectedTextModel(route).modelId } : {}),
          }, batchId, file);
          if (!attempt) {
            onShowToast('无法恢复原参考文件，请重新选择文件后生成');
            return false;
          }

          const latest = useAppStore.getState();
          if (latest.currentSessionId !== sessionId) return false;
          if (isStoredAgentSourceDeleted(current)) {
            onShowToast('原任务已删除，无法重试');
            return false;
          }
          if (getLiveTask(current) !== current || requiresRecovery(current, readStoredGenerationTask(current.id))) {
            onShowToast('原任务状态已更新，请重新检查后重试');
            return false;
          }
          const existing = readStoredGenerationTask(attempt.id) || latest.generationTasks.find(item => item.id === attempt.id);
          const routeRejectedBeforeDispatch = route && existing?.status === 'FAILURE' && !existing.taskId && !existing.agentTurn?.turnId
            && existing.failReason?.startsWith('原对话模型线路已停用或不可用');
          if (existing && !routeRejectedBeforeDispatch) {
            onShowToast('这条消息已经发起过重试，请查看最新尝试');
            return false;
          }
          latest.addGenerationTask(attempt, false, true);
          return true;
        };
        const locks = navigator.locks;
        if (!locks) return await commit();
        return await locks.request(`beike:agent-dispatch:${original.id}`, { ifAvailable: true }, lock => {
          if (lock) return commit();
          onShowToast('原任务仍在另一个页面处理，请等待原任务结束');
          return false;
        });
      }
      const attempts = await Promise.all(liveTasks.map((task) => prepareGenerationAttempt(task, batchId, file)));
      if (attempts.some((task) => !task)) {
        onShowToast('无法恢复原参考文件，请重新选择文件后生成');
        return false;
      }
      const store = useAppStore.getState();
      if (store.currentSessionId !== sessionId) {
        onShowToast('对话已切换，请在目标对话中重新点击生成');
        return false;
      }
      if (tasks.map(getLiveTask).some((task) => task.submissionRecoveryRequired)) {
        onShowToast('原任务提交结果待核对，请先核对原任务后再重试');
        return false;
      }
      const ready = attempts as GenerationTask[];
      if (ready.length === 1) store.addGenerationTask(ready[0], false);
      else store.addBatchGenerationTasks(ready, undefined, false);
      return true;
    } catch (error) {
      onShowToast(error instanceof Error ? error.message : '无法准备生成任务，请重新选择参考文件后再试');
      return false;
    } finally {
      pendingAttemptsRef.current.delete(operationKey);
    }
  }, [onShowToast]);

  return {
    handleReuseTask,
    handleRetryTask: useCallback((task: GenerationTask) => startAttempts([task]), [startAttempts]),
    handleRegenerateTask: useCallback((task: GenerationTask, route?: string) => startAttempts([task], undefined, route), [startAttempts]),
    handleRegenerateBatch: useCallback((tasks: GenerationTask[]) => startAttempts(tasks), [startAttempts]),
    handleRetryWithFile: useCallback((task: GenerationTask, file: File) => startAttempts([task], file), [startAttempts]),
  };
}
