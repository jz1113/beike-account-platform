import { prepareStudioGeneration,submitStudioDepth } from '@client/features/canvas/application/studioGeneration';
import { type StudioRequest } from '@client/features/canvas/model/studioGeneration';
import { useAppStore } from '@client/store';
import { mediaData } from './canvasNodeFactory';
import { batchCoverSkill,coverBatchCopyInputs,coverBatchGenerationRatio,coverBatchPreflightMatches,coverBatchPromptFormat,coverBatchTitlePrompt,coverLayoutId,coverLayoutInstructions,coverSquareSafeArea,formatCoverSkillReply,getCoverBatch,isBatchCover,isCurrentCoverTextOperation,newCoverTextOperationId,validateCoverPromptFormat } from "../model/coverBatch";
import { inheritStudioCompiler } from "../model/studioConnections";
import { studioVideoSettings } from "./studioCompilerState";
import { composeStudioVideo } from './studioCompose';
import { compilerSettings, studioNodeMedia } from "../model/studioConnections";
import { resolveStudioInputs, wardrobeReferenceKey } from "./studioConnections";
import {
normalizeStudioNode,
resolveStableStudioReference,
selectStudioModelFor,
selectStudioResultModel,
} from './studioHostRuntime';
import { studioOriginalVideo } from './studioPreview';
import {
assertStudioPromptPreparation,
prepareStudioVideoPrompt,
recoverStudioVideoPromptOperation,
reviewVideoPrompt,
studioPromptPreparationKey,
} from './studioPromptOperation';
import { canvasSpeechRequest } from './studioSpeech';
import {
restoreStudioTaskResult,
studioGenerationFailure,
studioMediaRunBlock,
studioNodeTaskId,
type StudioRunOptions,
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
  requestReview?: Parameters<typeof reviewVideoPrompt>[2];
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
  'beikeOptimizePrompt',
  'beikeVideoWorkflow',
  'beikeVideoMode',
  'beikeVideoAudio',
];

export async function executeStudioNodeGeneration(
  nodeId: string,
  options: StudioHostExecutionOptions,
  signal?: AbortSignal,
  { cover, coverBatchRunId, optimizeOnly }: StudioRunOptions = {},
): Promise<boolean> {
  const { projectId, projectTitle, commands, saveScene, loadAsset, requestReview } = options;
  let node = commands.read().nodes.find((n) => n.id === nodeId);
  if (!node || (node.settings as Record<string, unknown> | undefined)?.beikeLayerLocked) return false;
  if (optimizeOnly && (node.type !== 'gen-video' || compilerSettings(node).beikeCompilerSource || compilerSettings(node).beikeOperation)) return false;

  if (node.type === 'gen-video') {
    try {
      if (await recoverStudioVideoPromptOperation(projectId, node.id, commands, saveScene)) return false;
    } catch (error) {
      commands.update(node.id, studioNodeTaskId(node), {
        beikePromptOptimizationError: true,
        errorMsg: error instanceof Error ? error.message : '原优化结果待核对，请查询原操作',
      });
      return false;
    }
  }

  if (node.type !== 'gen-speech' && node.isGenerating && node.beikeTaskId) return false;
  if (node.type === 'gen-image' || node.type === 'gen-video') {
    const blocked = studioMediaRunBlock(node.beikeLastTaskId, Boolean(node.beikeTaskStopped && node.beikeTaskRecord));
    if (blocked) {
      commands.update(node.id, studioNodeTaskId(node), { errorMsg: blocked, beikePromptOptimizationError: optimizeOnly || undefined });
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
  node = inheritStudioCompiler(node, snapshot);
  const rawSettings = (node.settings as Record<string, unknown>) || {};
  const settings: Record<string, unknown> = {
    ...(rawSettings.beikeCompilerSource ? rawSettings : (normalizeStudioNode(node).settings as Record<string, unknown>)),
  };
  if (settings.beikeResultModelRunId) settings.model = selectStudioResultModel({ ...node, settings });

  try {
    const batchRatio = settings.beikeCoverExportRatio;
    if (node.type === 'gen-image' && (batchRatio === '3:4' || batchRatio === '4:3')) {
      const batch = snapshot.nodes.map(getCoverBatch).find(value => value?.ids.includes(node!.id));
      const writer = snapshot.nodes.find(item => item.id === node!.id + '-writer');
      const reference = snapshot.nodes.find(item => item.id === node!.id.replace(/-render$/, '-ref'));
      const writerSettings = writer && compilerSettings(writer);
      const sourceUrl = reference && studioNodeMedia(reference).url;
      const design = typeof writerSettings?.textNodeDisplayText === 'string' ? writerSettings.textNodeDisplayText.trim() : '';
      if (!coverBatchRunId || batch?.runId !== coverBatchRunId || !writerSettings || !sourceUrl ||
          !coverBatchPreflightMatches(settings, writerSettings, writer?.beikeTextOperationId, design, sourceUrl, batch.textModel)) {
        commands.update(node.id, studioNodeTaskId(node), { errorMsg: '请在右侧助手发起批量封面预检与生成' });
        return false;
      }
      settings.ratio = coverBatchGenerationRatio(batchRatio);
      settings.beikeCoverImageAttempt = { runId: coverBatchRunId, taskId };
    }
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
    const model = cover?.model ?? settings.model;
    settings.error = undefined;

    commands.update(node.id, studioNodeTaskId(node), {
      settings,
      beikeTaskId: taskId,
      beikeLastTaskId: taskId,
      beikeTaskStopped: false,
      beikePromptOptimizing: false,
      beikePromptReviewPending: false,
      beikePromptOptimizationError: undefined,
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

    const liveScene = commands.read();
    const inputScene = cover ? { ...liveScene, nodes: liveScene.nodes.map(item => item.id === node!.id
      ? { ...item, settings: { ...(item.settings as Record<string, unknown>), ratio: cover.ratio } }
      : item) } : liveScene;
    const canvasInputKey = node.type === 'gen-video' && !settings.beikeOperation ? studioPromptPreparationKey(inputScene, node.id) : undefined;
    const { prompt: inputPrompt, refs: inputs, duration: storyboardDuration, audio: storyboardAudio, coverReferencePath } = resolveStudioInputs(inputScene, node.id);
    if (settings.beikeWardrobeStage === 'reference') {
      settings.beikeWardrobeInputKey = wardrobeReferenceKey(inputs);
      commands.update(node.id, taskId, { settings: { beikeWardrobeInputKey: settings.beikeWardrobeInputKey } });
    }
    let prompt = inputPrompt;

    const coverWriters = inputScene.nodes.filter(source =>
      (source.settings as Record<string, unknown> | undefined)?.beikeCoverPromptWriter === true &&
      inputScene.connections.some(edge => edge.to === node!.id && edge.from === source.id));
    if (coverWriters.length) {
      const writerSettings = coverWriters[0].settings as Record<string, unknown>;
      if (node.type !== 'gen-image' || coverWriters.length !== 1 || inputs.length !== 1 ||
          inputs[0].type !== 'image' || inputs[0].url !== writerSettings.beikeCoverSourceUrl) {
        throw new Error('请连接撰写提示词时使用的同一张商品图，换图后重新撰写');
      }
      if (!coverReferencePath && !/@图片1(?!\d)/.test(prompt)) prompt = `以 @图片1 为商品外观基准，保留实物结构和配色。\n${prompt}`;
      const product = inputScene.nodes.find(source => source.id === inputs[0].nodeId);
      settings.beikeOriginalFileName = (product?.settings as Record<string, unknown> | undefined)?.beikeOriginalFileName;
    }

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
    if (coverReferencePath) {
      settings.beikeCoverReviewTaskId = isBatchCover(settings) ? undefined : taskId;
      settings.beikeCoverReview = undefined;
      settings.beikeCoverReviewUrl = undefined;
      settings.beikeCoverSubmittedPrompt = prompt;
      settings.beikeCoverSubmittedReferencePath = coverReferencePath;
      settings.beikeCoverSubmittedSourceUrl = inputs[0]?.url;
      commands.update(node.id, taskId, { settings });
      const url = await mediaData(coverReferencePath, 'image', signal ?? new AbortController().signal)
        .catch(error => {
          signal?.throwIfAborted();
          throw new Error('无法读取所选封面版式图，图片未提交', { cause: error });
        });
      refs.push({ type: 'image', url });
    }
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

    const compilerSource = typeof settings.beikeCompilerSource === 'string' ? inputScene.nodes.find((item) => item.id === settings.beikeCompilerSource) : undefined;
    const scriptOnly = settings.beikeScriptOnly === true || Boolean(compilerSource && (compilerSource.settings as Record<string, unknown>)?.beikeScriptOnly !== false);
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
        settings.beikeScriptOnly === true || settings.beikeCompilerSource
          ? storyboardAudio
          : settings.beikeVideoMode === 'first_frame'
            ? (storyboardAudio ?? explicitAudio)
            : (explicitAudio ?? storyboardAudio),
      model: String(model || ''),
      prompt,
      photographyPrompt: settings.beikeOperation ? undefined : photographyPrompt(drawingOptions),
      refs,
      requiresCoverStyleReference: Boolean(coverReferencePath),
      imageQuality: drawingOptions?.generationQuality,
      imageBackgroundMode: drawingOptions?.backgroundMode,
      imageSize: node.type === 'gen-image' && !cover && settings.ratio === 'custom'
        ? `${drawingOptions?.customWidth || 1024}x${drawingOptions?.customHeight || 1024}` : undefined,
      ratio: cover?.ratio ?? (typeof settings.ratio === 'string' ? settings.ratio : undefined),
      resolution: node.type === 'gen-image' ? imageResolution : typeof settings.resolution === 'string' ? settings.resolution : undefined,
      duration: settings.beikeScriptOnly === true || settings.beikeCompilerSource ? storyboardDuration : parseFloat(String(settings.duration || '')) || undefined,
      optimizePrompt: optimizeOnly || settings.beikeInlineVideoPrompt === true || settings.beikeOptimizePrompt !== false,
    };

    signal?.throwIfAborted();
    const executionSignal = signal ?? new AbortController().signal;

    let prepared = request.operation === 'depth-video' ? undefined : prepareStudioGeneration(request);
    if (request.operation !== 'depth-video' && !prepared) return false;
    if (prepared) {
      prepared = await prepareStudioVideoPrompt({prepared,request,node,projectId,commands,saveScene,requestReview,signal:executionSignal,optimizeOnly});
      if (optimizeOnly) {
        commands.update(node.id,taskId,{isGenerating:false,beikeTaskId:undefined,beikeLastTaskId:node.beikeLastTaskId,settings:{isGenerating:false}});
        await saveScene(commands.read());
        return Boolean(prepared);
      }
      if (!prepared) return false;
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
      beikePromptOptimizationError: (optimizeOnly || current.beikePromptOptimizing === true || current.beikePromptReviewPending === true) || undefined,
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
  const skill = settings.beikeBatchCoverWriter === true ? batchCoverSkill : undefined;
  if (settings.beikeBatchCoverWriter === true && !skill) throw new Error('封面提示词 Skill 未加载');
  const offset = Number(settings.beikeCoverRotationOffset) || 0;
  const used = Array.isArray(settings.beikeCoverUsedLayouts) ? settings.beikeCoverUsedLayouts.filter((id): id is string => typeof id === 'string') : [];
  const coverTarget = skill && scene.nodes.find(item => item.id + '-writer' === nodeId);
  const coverSettings = coverTarget && (coverTarget.settings as Record<string, unknown> | undefined);
  const { title, exactTitle, ratio, note } = coverBatchCopyInputs(coverSettings || {});
  const selection = { offset, used, title: exactTitle ?? title, ratio };
  const coverDraft = skill ? { offset, title, exactTitle, ratio, ...(note ? { note } : {}), sourceUrl: inputs.refs[0]?.url, model, used } : undefined;

  const runId = skill ? newCoverTextOperationId() : crypto.randomUUID();
  const wardrobeStartedAt = settings.beikeWardrobeStage === 'analysis'
    ? Math.max(Date.now(), Number(settings.beikeWardrobeScriptUpdatedAt || 0))
    : undefined;
  commands.update(nodeId, studioNodeTaskId(node), {
    ...(submitNew ? { content: '', beikeTextOperationId: runId, beikeTextRecoveryRequired: false } : {}),
    errorMsg: undefined,
    settings: { ...settings, ...(submitNew ? { text: '', textNodeDisplayText: '', beikeTextHtml: undefined, beikeTextUnconfirmedFinal: false } : {}), textNodeIsAnalyzing: true, error: undefined, beikeTextRunError: undefined,
      ...(coverDraft ? { beikeCoverDraftRequest: coverDraft } : {}),
      ...(wardrobeStartedAt ? { beikeWardrobeAnalysisStartedAt: wardrobeStartedAt } : {}) },
  });
  const ownsRun = () => !submitNew || commands.read().nodes.find(item => item.id === nodeId)?.beikeTextOperationId === runId;
  try {
    const instruction = skill && typeof title === 'string' ? coverBatchTitlePrompt(title, exactTitle, note) : storyboardAnalysisInstruction(scene, nodeId, inputs.prompt);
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
        ...(skill ? [{ role: 'system', content: [skill.prompt,
          coverBatchPromptFormat,
          coverLayoutInstructions(selection),
          '每行独立设计。以商品图为外观依据。不要用原标题推断商品结构。',
          coverSettings?.beikeCoverExportRatio === '4:3' ? coverSquareSafeArea : '按 3:4 竖屏构图。',
        ].filter(Boolean).join('\n\n') }] : []),
        { role: 'user', content: contentParts },
      ],
      beikeTextContext: {
        nodeId,
        runId,
        previousOperationId: typeof node.beikeTextOperationId === 'string' ? node.beikeTextOperationId : undefined,
        recoveryOnly: !submitNew && node.beikeTextRecoveryRequired === true,
        submitNew,
        acceptSettledIncomplete: Boolean(skill || settings.beikeTextResultRequired),
      },
      ...(skill ? { response_format: { type: 'json_object' }, max_tokens: 8192 } : {}),
      beikeStoryboardAnalysis: !skill && Boolean(settings.beikeTextResultRequired),
    };
    const response = await studioTextRequest(projectId, payload, signal, commands, saveScene);
    const data = await response.json();
    if (!ownsRun()) return;
    const choices = data.choices as Array<{ message?: { content?: unknown } }> | undefined;
    let resultText = typeof data.text === 'string' ? data.text : String(choices?.[0]?.message?.content || '');
    if (!resultText.trim()) throw new Error('文本模型返回内容为空');
    validateStoryboardAnalysis(commands.read(), nodeId, resultText);
    if (skill) {
      const operationId = commands.read().nodes.find(item => item.id === nodeId)?.beikeTextOperationId;
      if (!isCurrentCoverTextOperation(operationId)) throw new Error('旧版提示词回执已核对，请重新执行以使用新版素材');
      resultText = formatCoverSkillReply(resultText, exactTitle, selection);
      validateCoverPromptFormat(resultText, exactTitle, true);
    }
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
        ...(coverDraft ? {
          beikeCoverSourceUrl: coverDraft.sourceUrl,
          beikeBatchCoverLayout: coverLayoutId(resultText),
        } : {}),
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
