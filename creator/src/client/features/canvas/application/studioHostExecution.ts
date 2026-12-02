import { prepareStudioGeneration,submitStudioDepth } from '@client/features/canvas/application/studioGeneration';
import { type StudioRequest } from '@client/features/canvas/model/studioGeneration';
import { useAppStore } from '@client/store';
import { studioVideoSettings } from "./studioVideoSettings";
import { composeStudioVideo } from './studioCompose';
import { resolveStudioInputs, wardrobeReferenceKey } from "./studioConnections";
import {
normalizeStudioNode,
resolveStableStudioReference,
selectStudioModelFor,
selectStudioResultModel,
} from './studioHostRuntime';
import { studioOriginalVideo } from './studioPreview';
import { assertStudioPromptPreparation, studioPromptPreparationKey } from './studioVideoInput';
import { canvasSpeechRequest } from './studioSpeech';
import {
restoreStudioTaskResult,
studioGenerationFailure,
studioMediaRunBlock,
studioNodeTaskId,
type StudioTaskCommands,
} from './studioTaskState';
import type { CanvasNode, StudioScene } from "../model/types";
import { photographyPrompt } from '../model/canvasPhotography';
import { recoverStudioTextRun,storyboardAnalysisInstruction,studioTextRequest,validateStoryboardAnalysis } from './videoWorkflowRecovery';
export interface StudioHostExecutionOptions {
  projectId: string;
  projectTitle: string;
  commands: StudioTaskCommands;
  saveScene: (scene: StudioScene) => Promise<void>;
  loadAsset?: (url: string, localId: string | null) => Promise<Blob | undefined>;
}

const TASK_SETTING_KEYS = [
  'model',
  'ratio',
  'resolution',
  'duration',
  'gptImageQuality',
  'beikeDrawingExtras',
  'beikeOperation',
  'beikeOriginalNodeId',
  'beikeVideoWorkflow',
  'beikeVideoMode',
  'beikeVideoAudio',
];

export async function executeStudioNodeGeneration(
  nodeId: string,
  options: StudioHostExecutionOptions,
  signal?: AbortSignal,
): Promise<boolean> {
  const { projectId, projectTitle, commands, saveScene, loadAsset } = options;
  const node = commands.read().nodes.find((n) => n.id === nodeId);
  if (!node || (node.settings as Record<string, unknown> | undefined)?.beikeLayerLocked) return false;
  if (node.type !== 'gen-speech' && node.isGenerating && node.beikeTaskId) return false;
  if (node.type === 'gen-image' || node.type === 'gen-video') {
    const blocked = studioMediaRunBlock(node.beikeLastTaskId, Boolean(node.beikeTaskStopped && node.beikeTaskRecord));
    if (blocked) {
      commands.update(node.id, studioNodeTaskId(node), { errorMsg: blocked });
      return false;
    }
  }

  const previousSpeechId =
    (typeof node.beikeSpeechOperationId === 'string' && node.beikeSpeechOperationId) ||
    (node.type === 'gen-speech' ? studioNodeTaskId(node) : undefined);
  const speechRecovery = node.beikeSpeechRecoveryRequired === true || (node.type === 'gen-speech' && Boolean(node.isGenerating));
  let speechPrepared = false;
  let taskId = node.type === 'gen-speech' && speechRecovery && previousSpeechId ? previousSpeechId : `studio-${crypto.randomUUID()}`;

  const snapshot = commands.read();
  const settings: Record<string, unknown> = { ...(normalizeStudioNode(node).settings as Record<string, unknown>) };
  if (settings.beikeResultModelRunId) settings.model = selectStudioResultModel({ ...node, settings });

  try {
    const videoSettings = studioVideoSettings({ ...node, settings }, snapshot);
    if (videoSettings) {
      Object.assign(settings, {
        beikeVideoMode: videoSettings.beikeSelectedMode,
        ratio: videoSettings.selectedRatio,
        resolution: videoSettings.selectedResolution,
        duration: videoSettings.selectedDuration,
        ...(videoSettings.showAudio && settings.beikeInlineVideoPrompt !== true ? { beikeVideoAudio: videoSettings.audioEnabled } : {}),
      });
    }
    if (settings.beikeVideoWorkflow === 'w3-copy') {
      settings.beikeRawVideoUrl = undefined;
      settings.beikeSilentDelivery = false;
    }
    const taskSettings = Object.fromEntries(TASK_SETTING_KEYS.filter(k => settings[k] !== undefined).map(k => [k, settings[k]]));
    const model = settings.model;
    settings.error = undefined;

    commands.update(node.id, studioNodeTaskId(node), {
      settings,
      beikeTaskId: taskId,
      beikeLastTaskId: taskId,
      beikeTaskStopped: false,
      beikeTaskRecord: undefined,
      beikeLastTaskPrompt: node.prompt,
      beikeLastTaskSettings: taskSettings,
      isGenerating: true,
      errorMsg: '',
    });

    if (node.type !== 'gen-speech' && !settings.beikeOperation && !model) {
      throw new Error(
        settings.beikeVideoWorkflow === 'w3-copy'
          ? '请在模型设置中启用秘塔 MiniMax-H3 线路'
          : `贝壳AGI暂无可用的${node.type === 'gen-video' ? '视频' : '图片'}模型`,
      );
    }

    const inputScene = commands.read();
    const canvasInputKey = node.type === 'gen-video' && !settings.beikeOperation ? studioPromptPreparationKey(inputScene, node.id) : undefined;
    const { prompt: inputPrompt, refs: inputs, duration: storyboardDuration, audio: storyboardAudio } = resolveStudioInputs(inputScene, node.id);
    if (settings.beikeWardrobeStage === 'reference') {
      settings.beikeWardrobeInputKey = wardrobeReferenceKey(inputs);
      commands.update(node.id, taskId, { settings: { beikeWardrobeInputKey: settings.beikeWardrobeInputKey } });
    }
    const prompt = inputPrompt;

    if (settings.beikeVideoWorkflow === 'w3-copy' || settings.beikeStoryboardKeyframe === true) {
      const upstream = new Set(inputScene.connections.filter(edge => edge.to === node!.id).map(edge => edge.from));
      const analysis = inputScene.nodes.find(item => upstream.has(item.id) && item.id.endsWith('-analysis'));
      const analysisSettings = analysis?.settings as Record<string, unknown> | undefined;
      const script = String(analysisSettings?.textNodeDisplayText || analysisSettings?.text || analysis?.content || '');
      if (storyboardDuration !== 15 || storyboardAudio !== false || [...script.matchAll(/【视频片段\s+\d+｜/g)].length !== 1)
        throw new Error('分镜必须是单条15秒且为静音，请检查05分镜');
      if (node.type === 'gen-video' && (settings.beikeVideoMode !== 'first_frame' || inputs.length !== 1 ||
          inputs[0].type !== 'image' || !inputs[0].nodeId.endsWith('-keyframe')))
        throw new Error('视频只允许提交本次目标首帧和分镜脚本');
    }

    if (settings.beikeVideoWorkflow === 'w3-copy') {
      settings.duration = `${storyboardDuration}s`;
      Object.assign(taskSettings, { duration: settings.duration, resolution: settings.resolution });
      commands.update(node.id, taskId, { settings, beikeLastTaskSettings: taskSettings });
    }

    if (node.type === 'gen-speech') {
      const url = await canvasSpeechRequest(
        String(settings.model || ''),
        prompt,
        String(settings.voice || settings.voiceId || '') || undefined,
        taskId,
        {
          projectId,
          nodeId: node.id,
          signal,
          previousOperationId: previousSpeechId,
          recoveryOnly: speechRecovery,
          onOperation: async (id) => {
            taskId = id;
            speechPrepared = true;
            commands.update(node!.id, undefined, {
              beikeTaskId: taskId,
              beikeLastTaskId: taskId,
              beikeSpeechOperationId: taskId,
              beikeSpeechRecoveryRequired: true,
            });
            await saveScene(commands.read());
          },
        },
      );
      commands.update(node.id, taskId, {
        content: url,
        settings: { ...settings, audioUrl: url, isGenerating: false },
        beikeSpeechRecoveryRequired: false,
        beikeTaskId: undefined,
        isGenerating: false,
        errorMsg: '',
      });
      await saveScene(commands.read());
      return true;
    }

    const refs = await Promise.all(inputs.map((item) => resolveStableStudioReference(item, loadAsset)));
    if (canvasInputKey) assertStudioPromptPreparation(commands.read(), node.id, taskId, canvasInputKey);

    if (settings.beikeOperation === 'compose-original') {
      const source = studioOriginalVideo(commands.read(), node.id);
      const original = await resolveStableStudioReference(source, loadAsset);
      const clips = refs.filter((ref, index) => ref.type === 'video' && inputs[index].nodeId !== source.nodeId);
      if (!clips.length) throw new Error('请先生成视频，再运行原声合成');
      const url = await composeStudioVideo([original.url, ...clips.map((ref) => ref.url)]);
      commands.update(node.id, taskId, {
        content: url,
        videoUrl: url,
        previewType: 'video',
        beikeTaskId: undefined,
        isGenerating: false,
        errorMsg: '',
      });
      await saveScene(commands.read());
      return true;
    }

    const scriptOnly = settings.beikeScriptOnly === true;
    const explicitAudio = typeof settings.beikeVideoAudio === 'boolean' ? settings.beikeVideoAudio : undefined;

    const drawingOptions = settings.beikeDrawingExtras as CanvasNode['drawing'];
    const storedImageResolution = settings.gptImageQuality;
    const imageResolution = storedImageResolution === 'custom' ? 'custom' : storedImageResolution === '512px' ? '512px'
      : storedImageResolution === 'low' ? '1K' : storedImageResolution === 'medium' ? '2K' : storedImageResolution === 'high' ? '4K' : undefined;
    const request: StudioRequest = {
      taskId,
      canvasInputKey,
      operation: typeof settings.beikeOperation === 'string' ? settings.beikeOperation : undefined,
      videoWorkflow: settings.beikeVideoWorkflow === 'w3-copy' ? 'w3-copy' : undefined,
      scriptOnly,
      videoMode: typeof settings.beikeVideoMode === 'string' ? settings.beikeVideoMode : undefined,
      audio:
        scriptOnly
          ? storyboardAudio
          : settings.beikeVideoMode === 'first_frame'
            ? (storyboardAudio ?? explicitAudio)
            : (explicitAudio ?? storyboardAudio),
      model: String(model || ''),
      prompt,
      photographyPrompt: settings.beikeOperation ? undefined : photographyPrompt(drawingOptions),
      refs,
      imageQuality: drawingOptions?.generationQuality,
      imageBackgroundMode: drawingOptions?.backgroundMode,
      lora: drawingOptions?.lora,
      loraScale: drawingOptions?.loraScale,
      imageSize: node.type === 'gen-image' && settings.ratio === 'custom'
        ? `${drawingOptions?.customWidth || 1024}x${drawingOptions?.customHeight || 1024}` : undefined,
      ratio: typeof settings.ratio === 'string' ? settings.ratio : undefined,
      resolution: node.type === 'gen-image' ? imageResolution : typeof settings.resolution === 'string' ? settings.resolution : undefined,
      duration: scriptOnly ? storyboardDuration : parseFloat(String(settings.duration || '')) || undefined,
    };

    signal?.throwIfAborted();
    const executionSignal = signal ?? new AbortController().signal;

    const prepared = request.operation === 'depth-video' ? undefined : prepareStudioGeneration(request);
    if (request.operation !== 'depth-video' && !prepared) return false;
    if (prepared) {
      prepared.task = { ...prepared.task, canvasProjectId: projectId, sessionTitle: projectTitle };
      commands.update(node.id, request.taskId, {
        beikeTaskRecord: prepared.task,
        ...(prepared.settings ? { settings: { ...settings, ...prepared.settings } } : {}),
      });
    }
    const pendingScene = commands.read();
    const pendingInput = canvasInputKey ? studioPromptPreparationKey(pendingScene, node.id) : undefined;
    await saveScene(pendingScene);
    signal?.throwIfAborted();
    const live = commands.read().nodes.find(item => item.id === node!.id);
    if (!live?.isGenerating || live.beikeTaskStopped || live.beikeTaskId !== taskId) return false;
    if (pendingInput) assertStudioPromptPreparation(commands.read(), node.id, taskId, pendingInput);
    if (prepared) useAppStore.getState().addGenerationTask(prepared.task, false);
    else await submitStudioDepth(request, projectId, executionSignal);
    return true;
  } catch (error) {
    const current = commands.read().nodes.find((item) => item.id === node!.id) || node;
    if (current.beikeTaskStopped) return false;
    const message = error instanceof Error ? error.message : '生成提交失败';
    const isRejected = Boolean(error && typeof error === 'object' && 'submissionRejected' in error && (error as { submissionRejected?: boolean }).submissionRejected === true);
    commands.update(node.id, taskId, {
      ...studioGenerationFailure((current.settings as Record<string, unknown>) || settings, message),
      ...(node.type === 'gen-speech' && speechPrepared ? { beikeSpeechRecoveryRequired: !isRejected } : {}),
      content: restoreStudioTaskResult(current).content,
    });
    return false;
  }
}

export async function executeStudioTextNodeAnalysis(
  projectId: string,
  nodeId: string,
  commands: StudioTaskCommands,
  saveScene: (scene: StudioScene) => Promise<void>,
  signal: AbortSignal,
  { loadAsset, recoveryOnly = false, submitNew = false }: Pick<StudioHostExecutionOptions, 'loadAsset'> & { recoveryOnly?: boolean; submitNew?: boolean } = {},
): Promise<void> {
  signal.throwIfAborted();
  if ((!submitNew || recoveryOnly) && await recoverStudioTextRun(projectId, nodeId, commands, saveScene, signal, recoveryOnly)) return;
  if (recoveryOnly) throw new Error('未找到原文本节点，无法查询回执');
  const scene = commands.read();
  const node = scene.nodes.find((n) => n.id === nodeId);
  if (!node) throw new Error('文本节点不存在');
  const settings = (node.settings as Record<string, unknown>) || {};
  if (settings.beikeTextUnconfirmedFinal === true && !submitNew) {
    throw new Error('上次分镜分析已结束，请在节点上确认是否重新分析');
  }
  const model = selectStudioModelFor('text-node', settings.textNodeChatModel);
  if (!model) throw new Error('请先在渠道管理中启用文本模型');
  const inputs = resolveStudioInputs(scene, nodeId);
  const runId = crypto.randomUUID();
  const wardrobeStartedAt = settings.beikeWardrobeStage === 'analysis'
    ? Math.max(Date.now(), Number(settings.beikeWardrobeScriptUpdatedAt || 0))
    : undefined;
  commands.update(nodeId, studioNodeTaskId(node), {
    ...(submitNew ? { content: '', beikeTextOperationId: runId, beikeTextRecoveryRequired: false } : {}),
    errorMsg: undefined,
    settings: { ...settings, ...(submitNew ? { text: '', textNodeDisplayText: '', beikeTextHtml: undefined, beikeTextUnconfirmedFinal: false } : {}), textNodeIsAnalyzing: true, error: undefined, beikeTextRunError: undefined,
      ...(wardrobeStartedAt ? { beikeWardrobeAnalysisStartedAt: wardrobeStartedAt } : {}) },
  });
  const ownsRun = () => !submitNew || commands.read().nodes.find(item => item.id === nodeId)?.beikeTextOperationId === runId;
  try {
    const instruction = storyboardAnalysisInstruction(scene, nodeId, inputs.prompt);
    const contentParts: Array<Record<string, unknown>> = [{ type: 'text', text: instruction }];
    for (const ref of inputs.refs) {
      if (ref.type === 'audio') continue;
      const stable = await resolveStableStudioReference(ref, loadAsset).catch((cause: unknown) => {
        signal.throwIfAborted();
        const name = scene.nodes.find(source => source.id === ref.nodeId)?.nodeName;
        throw new Error(`无法读取参考${ref.type === 'video' ? '视频' : '图'}${name ? `「${name}」` : ''}，请重新导入该素材`, { cause });
      });
      signal.throwIfAborted();
      const part = ref.type === 'video' ? 'video_url' : 'image_url';
      contentParts.push({ type: part, [part]: { url: stable.url } });
    }
    if (!ownsRun()) return;
    const payload: Record<string, unknown> = {
      model,
      messages: [
        { role: 'user', content: contentParts },
      ],
      beikeTextContext: {
        nodeId,
        runId,
        previousOperationId: typeof node.beikeTextOperationId === 'string' ? node.beikeTextOperationId : undefined,
        recoveryOnly: !submitNew && node.beikeTextRecoveryRequired === true,
        submitNew,
        acceptSettledIncomplete: Boolean(settings.beikeTextResultRequired),
      },
      beikeStoryboardAnalysis: Boolean(settings.beikeTextResultRequired),
    };
    const response = await studioTextRequest(projectId, payload, signal, commands, saveScene);
    const data = await response.json();
    if (!ownsRun()) return;
    const choices = data.choices as Array<{ message?: { content?: unknown } }> | undefined;
    const resultText = typeof data.text === 'string' ? data.text : String(choices?.[0]?.message?.content || '');
    if (!resultText.trim()) throw new Error('文本模型返回内容为空');
    validateStoryboardAnalysis(commands.read(), nodeId, resultText);
    const latest = commands.read().nodes.find((n) => n.id === nodeId);
    const latestSettings = (latest?.settings as Record<string, unknown>) || settings;
    commands.update(nodeId, latest ? studioNodeTaskId(latest) : undefined, {
      content: resultText,
      beikeTextRecoveryRequired: false,
      isGenerating: false,
      errorMsg: undefined,
      settings: {
        ...latestSettings,
        text: resultText,
        textNodeDisplayText: resultText,
        beikeTextHtml: undefined,
        error: undefined,
        aiGenerated: true,
        _chatCompletedAt: wardrobeStartedAt ?? Date.now(),
        textNodeIsAnalyzing: false,
        isGenerating: false,
        beikeTextRunError: undefined,
      },
    });
    await saveScene(commands.read());
  } catch (error) {
    if (!ownsRun()) return;
    const message = error instanceof Error ? error.message : '文本分析失败';
    const latest = commands.read().nodes.find((n) => n.id === nodeId);
    const latestSettings = (latest?.settings as Record<string, unknown>) || settings;
    commands.update(nodeId, latest ? studioNodeTaskId(latest) : undefined, {
      errorMsg: message, ...(error instanceof Error && 'submissionSettled' in error ? { beikeTextRecoveryRequired: false } : {}),
      isGenerating: false,
      settings: { ...latestSettings, isGenerating: false, textNodeIsAnalyzing: false, beikeTextRunError: message },
    });
    await saveScene(commands.read());
    throw error;
  }
}
