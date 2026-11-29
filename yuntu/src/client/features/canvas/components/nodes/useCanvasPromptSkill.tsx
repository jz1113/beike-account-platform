import { useCanvasReferenceCandidates } from '../../hooks/useCanvasReferenceCandidates';
import { useCanvasNodeIssue } from '../CanvasNodeIssue';
import { describeServiceError, type ServiceMessage } from '@client/shared/i18n/serviceError';
import { formatCanvasNodeReadableTitle } from "../../application/canvasNodeTitle";
import { remapPromptMediaMentions } from "../../application/canvasReferenceRemap";
import { PROMPT_SKILL_CATALOG } from '../../model/promptSkillCatalog';
import { useI18n } from '@client/shared/i18n';
import { sortStudioMediaReferences } from "../../model/studioConnections";
import { mediaReferenceSlots } from '@client/shared/media/videoReferences';
import { NativeStudioCommandsContext } from '../../hooks/useNativeStudioCommands';
import { useContext, useEffect, useMemo, useRef, useState } from 'react';
import { getMultimodalClientOverrides } from '@client/shared/api/gatewayClient';
import {
  resolveVideoPromptSkill, videoPromptMessages, videoPromptSkill, type VideoPromptInput,
} from '@shared/domain/assistant/skills/videoPromptSkills';
import { DEFAULT_MULTIMODAL_MODEL_ID } from '@shared/domain/models/modelCatalog';
import { canReference, canReferenceVideo, isTextSource } from "../../model/canvasGraph";
import { loadCanvasChatModels, mediaData, resolveCanvasChatModel } from "../../application/canvasNodeFactory";
import { requestCanvasText } from "../../application/canvasTextRequest";
import { studioCompilerSkills } from "../../application/studioCompilerState";
import { asRecord, asText } from "../../model/studioNodeValues";
import type { CanvasNode } from '../../model/types';
import { saveCanvasProjects, useCanvasStore } from '../../store/useCanvasStore';
import { uploadCanvasPromptReferences, type CanvasMentionCandidate, type CanvasPromptInputRef } from '../prompt/CanvasPromptInput';

export interface Props {
  node: CanvasNode;
  nodes: CanvasNode[];
  projectId: string;
  selected: boolean;
  onChange: (updates: Partial<CanvasNode>) => void;
}

export function useCanvasPromptSkill({ node, nodes, projectId, selected, onChange }: Props) {
  const { t } = useI18n();
  const anchor = useRef<HTMLDivElement>(null);
  const fileInputRef = useRef<HTMLInputElement>(null);
  const skillMenuRef = useRef<HTMLDivElement>(null);
  const promptInputRef = useRef<CanvasPromptInputRef>(null);
  const request = useRef<AbortController | null>(null);

  const [busy, setBusy] = useState(false);
  const [failure, setError] = useState<ServiceMessage>();
  useCanvasNodeIssue(failure);
  const [skillMenuOpen, setSkillMenuOpen] = useState(false);
  const [guideOpen, setGuideOpen] = useState(false);
  const [compareTab, setCompareTab] = useState<'diff' | 'split' | 'final'>('diff');
  const [copied, setCopied] = useState(false);
  const [editingCard, setEditingCard] = useState(false);

  useEffect(() => {
    if (!selected || node.layerLocked) setEditingCard(false);
  }, [selected, node.layerLocked]);

  const [modelOptions, setModelOptions] = useState(loadCanvasChatModels);
  useEffect(() => {
    const refresh = () => setModelOptions(loadCanvasChatModels());
    window.addEventListener('models_updated', refresh);
    window.addEventListener('modality_models_updated', refresh);
    return () => {
      window.removeEventListener('models_updated', refresh);
      window.removeEventListener('modality_models_updated', refresh);
    };
  }, []);
  const sources = useMemo(
    () => (node.referenceNodeIds || []).map((id) => nodes.find((item) => item.id === id)).filter((item): item is CanvasNode => Boolean(item)),
    [node.referenceNodeIds, nodes],
  );
  const textSources = useMemo(() => sources.filter(isTextSource), [sources]);
  const matchedLlm = resolveCanvasChatModel(modelOptions, node.textModel, textSources.find((s) => s.textModel)?.textModel);
  const llmModel = matchedLlm?.id || node.textModel || DEFAULT_MULTIMODAL_MODEL_ID;
  const upstreamLlmModel = matchedLlm?.modelId || llmModel;

  const compilerSettings = asRecord(node.studioRaw?.settings);
  const scriptCompiler = compilerSettings.beikeScriptOnly === true;
  const compilerSkills = scriptCompiler ? studioCompilerSkills() : [];
  const compilerRoute = compilerSkills.find(item => item.id === compilerSettings.model);
  const targetVideoModel = compilerRoute?.modelId || node.drawing?.model || node.promptOptimization?.videoModel || 'wan3.0-video';
  const activeSkillItem = useMemo(
    () => PROMPT_SKILL_CATALOG.find((item) => item.id === targetVideoModel || item.modelId.toLowerCase() === targetVideoModel.toLowerCase()) || PROMPT_SKILL_CATALOG[0],
    [targetVideoModel],
  );

  const videoMode = scriptCompiler ? 'omni' : (node.drawing?.refMode as 'first_frame' | 'omni' | 'text' | undefined) || activeSkillItem.defaultMode;
  const videoDuration = (scriptCompiler ? parseFloat(asText(compilerSettings.duration)) : node.drawing?.duration) || 5;
  const videoAspect = (scriptCompiler ? asText(compilerSettings.ratio) : node.drawing?.aspect) || '16:9';
  const videoResolution = (scriptCompiler ? asText(compilerSettings.resolution) : node.drawing?.quality) || '720P';
  const videoAudio = scriptCompiler ? compilerSettings.beikeVideoAudio === true : node.drawing?.audio !== false;
  const skillLabel = scriptCompiler ? compilerRoute?.label || t('canvasNodes.optimizer.chooseSkill') : t(activeSkillItem.labelKey);

  const resolvedSkill = useMemo(
    () => compilerRoute ? videoPromptSkill(compilerRoute.modelId, videoMode) :
      videoPromptSkill(activeSkillItem.modelId, videoMode) || resolveVideoPromptSkill(activeSkillItem.skillId, activeSkillItem.modelId, videoMode),
    [activeSkillItem, videoMode, compilerRoute],
  );

  const mediaSources = useMemo(() => sortStudioMediaReferences(
    sources.filter(item => canReference(item) || canReferenceVideo(item)),
    node.studioRaw?.settings,
    source => source.videoUrl || source.imageUrl,
  ), [sources, node.studioRaw?.settings]);
  const imageSources = useMemo(() => mediaSources.filter((item) => !canReferenceVideo(item)), [mediaSources]);
  const videoSources = useMemo(() => mediaSources.filter(canReferenceVideo), [mediaSources]);
  const audioSources = useMemo(() => sources.filter((item) => item.type === 'audio' || Boolean(item.audioUrl)), [sources]);

  const downstreamVideoNodes = useMemo(
    () =>
      nodes.filter(
        (candidate) =>
          candidate.id !== node.id &&
          (candidate.generationKind === 'video' || candidate.type === 'video' || candidate.studioSubType === 'motion-control') &&
          (candidate.referenceNodeIds || []).includes(node.id),
      ),
    [nodes, node.id],
  );

  const upstreamText = useMemo(() => textSources.map((item) => item.content?.trim()).filter(Boolean).join('\n\n'), [textSources]);

  const rawInputPrompt = useMemo(() => {
    const manual = (node.textPrompt || '')
      .replace(/@\["[^"]*","([^"]+)"\]/g, '@$1')
      .replace(/(?:^|\s)@[^\s@]*$/, '')
      .trim();
    return upstreamText && manual ? `${upstreamText}\n\n${manual}` : upstreamText || manual;
  }, [upstreamText, node.textPrompt]);

  const beforePrompt = node.promptOptimization?.original?.trim() || rawInputPrompt || '';
  const optimizedPrompt = node.promptOptimization?.optimized?.trim() || '';
  const pendingCompilerDraft = node.promptOptimization?.compiler && !node.promptOptimization.submitted
    ? node.promptOptimization.draft || optimizedPrompt : '';
  const finalPrompt = pendingCompilerDraft || (node.content || '').trim() || optimizedPrompt || beforePrompt;
  const hasOptimized = Boolean(optimizedPrompt);

  useEffect(() => {
    if (!skillMenuOpen) return;
    const onPointerDown = (e: PointerEvent) => {
      if (skillMenuRef.current && !skillMenuRef.current.contains(e.target as Node)) setSkillMenuOpen(false);
    };
    document.addEventListener('pointerdown', onPointerDown);
    return () => document.removeEventListener('pointerdown', onPointerDown);
  }, [skillMenuOpen]);

  const updateSkillConfig = (patch: Partial<NonNullable<CanvasNode['drawing']>>) => {
    const currentDrawing = node.drawing || {
      model: activeSkillItem.id, quality: videoResolution, aspect: videoAspect,
      count: 1, duration: videoDuration, refMode: videoMode, audio: videoAudio, references: [],
    };
    onChange({ drawing: { ...currentDrawing, ...patch } });
  };

  const removeSource = (id: string) => {
    const state = useCanvasStore.getState();
    const current = state.projects.find((project) => project.id === projectId);
    const edges = current?.edges?.filter((edge) => edge.sourceNodeId === id && edge.targetNodeId === node.id) || [];
    if (edges.length) edges.forEach((edge) => state.deleteEdge(projectId, edge.id));
    else onChange({ referenceNodeIds: node.referenceNodeIds?.filter((source) => source !== id) });
  };

  const [uploadingReferences, setUploadingReferences] = useState(false);
  const handleUploadFiles = async (files: File[]) => {
    if (!files.length || uploadingReferences) return;
    setUploadingReferences(true);
    setError(undefined);
    try {
      await uploadCanvasPromptReferences(projectId, node, files);
    } catch (error) {
      setError(describeServiceError(error, 'canvasNodes.optimizer.uploadFailed'));
    } finally {
      setUploadingReferences(false);
    }
  };

  const mediaReferenceUrls = useMemo(() => mediaSources.map((s) => s.videoUrl || s.imageUrl).filter((u): u is string => Boolean(u)), [mediaSources]);
  const mediaReferenceVideoFlags = useMemo(() => mediaSources.map(canReferenceVideo), [mediaSources]);
  const mixedReferenceOrder = Boolean((node.studioRaw?.settings as Record<string, unknown> | undefined)?.beikeStoryboardSceneSourceId);
  const mediaSlots = mediaReferenceSlots(mediaReferenceUrls, mediaReferenceVideoFlags, mixedReferenceOrder);
  const mediaReferenceTitles = useMemo(
    () =>
      mediaSources.map((s, idx) =>
        formatCanvasNodeReadableTitle(s.title, mediaReferenceVideoFlags[idx] ? 'video' : 'image', idx + 1),
      ),
    [mediaSources, mediaReferenceVideoFlags],
  );
  const textReferenceOptions = useMemo(
    () =>
      textSources.map((s, idx) => ({
        id: s.id,
        token: `@文本${idx + 1}`,
        title: formatCanvasNodeReadableTitle(s.title, 'text', idx + 1),
      })),
    [textSources],
  );
  const candidates = useCanvasReferenceCandidates(projectId, node, nodes);
  const availableCanvasNodes = useMemo(() => candidates.filter(n => canReference(n) || canReferenceVideo(n) || isTextSource(n)), [candidates]);
  const canvasCandidates = useMemo<CanvasMentionCandidate[]>(
    () =>
      availableCanvasNodes.map((n, idx) => {
        const isTxt = isTextSource(n);
        const isVid = !isTxt && canReferenceVideo(n);
        return {
          nodeId: n.id,
          isText: isTxt,
          title: formatCanvasNodeReadableTitle(n.title, isTxt ? 'text' : isVid ? 'video' : 'image', idx + 1),
          url: n.videoUrl || n.imageUrl,
          isVideo: isVid,
        };
      }),
    [availableCanvasNodes],
  );

  const handleReorderMediaSource = (fromIndex: number, toIndex: number) => {
    if (
      fromIndex === toIndex ||
      fromIndex < 0 ||
      toIndex < 0 ||
      fromIndex >= mediaSources.length ||
      toIndex >= mediaSources.length
    ) {
      return;
    }
    const reordered = [...mediaSources];
    const [moved] = reordered.splice(fromIndex, 1);
    reordered.splice(toIndex, 0, moved);
    const nextUrls = reordered.map((s) => s.videoUrl || s.imageUrl).filter((u): u is string => Boolean(u));
    const nextFlags = reordered.map(canReferenceVideo);
    const remappedPrompt = remapPromptMediaMentions(node.textPrompt || '', mediaReferenceUrls, nextUrls, {
      oldVideoFlags: mediaReferenceVideoFlags,
      newVideoFlags: nextFlags,
      mixedOrder: mixedReferenceOrder,
    });
    const mediaIdSet = new Set(mediaSources.map((s) => s.id));
    let cursor = 0;
    const baseIds = node.referenceNodeIds || sources.map((s) => s.id);
    const nextReferenceNodeIds = baseIds.map((id) =>
      mediaIdSet.has(id) ? reordered[cursor++]?.id || id : id,
    );
    const rawSettings = node.studioRaw?.settings as Record<string, unknown> | undefined;
    const hasCustomStudioOrder = Boolean(rawSettings?.inputItemOrder || rawSettings?.inputImageOrder);
    onChange({
      referenceNodeIds: nextReferenceNodeIds,
      textPrompt: remappedPrompt,
      ...(hasCustomStudioOrder && node.studioRaw
        ? {
            studioRaw: {
              ...node.studioRaw,
              settings: { ...rawSettings, inputItemOrder: nextUrls, inputImageOrder: nextUrls },
            },
          }
        : {}),
    });
  };

  const handleRemoveMediaByUrl = (url: string) => {
    const targetSource = mediaSources.find((s) => (s.videoUrl || s.imageUrl) === url);
    if (!targetSource) return;
    const remaining = mediaSources.filter((s) => s.id !== targetSource.id);
    const nextUrls = remaining.map((s) => s.videoUrl || s.imageUrl).filter((u): u is string => Boolean(u));
    const nextFlags = remaining.map(canReferenceVideo);
    const remappedPrompt = remapPromptMediaMentions(node.textPrompt || '', mediaReferenceUrls, nextUrls, {
      oldVideoFlags: mediaReferenceVideoFlags,
      newVideoFlags: nextFlags,
      mixedOrder: mixedReferenceOrder,
    });
    if (remappedPrompt !== (node.textPrompt || '')) {
      onChange({ textPrompt: remappedPrompt });
    }
    removeSource(targetSource.id);
  };

  const studioCommands = useContext(NativeStudioCommandsContext);
  const handleRunSkillOptimize = async () => {
    if (request.current || busy || node.layerLocked) return;
    const workflow = useCanvasStore.getState().projects.find(project => project.id === projectId)
      ?.studioScene?.nodes.find(item => item.id === node.id)?.settings as Record<string, unknown> | undefined;
    if (workflow?.beikePromptCompiler && (workflow.beikeScriptOnly || workflow.beikeStoryboardSceneSourceId)) {
      if (!studioCommands?.runCompiler) { setError({ key: 'canvasNodes.optimizer.runnerUnavailable' }); return; }
      setBusy(true);
      setError(undefined);
      try { await studioCommands.runCompiler(node.id); }
      catch (cause) { setError(describeServiceError(cause, 'canvasNodes.optimizer.failed')); }
      finally { setBusy(false); }
      return;
    }
    const sourcePrompt = rawInputPrompt.trim() || (node.content || '').trim();
    if (!sourcePrompt && mediaSources.length === 0) {
      setError({ key: 'canvasNodes.optimizer.missingPrompt' });
      return;
    }

    const controller = new AbortController();
    request.current = controller;
    setBusy(true);
    setError(undefined);

    try {
      const effectiveOriginal =
        sourcePrompt ||
        `根据已连接的 ${imageSources.length} 张参考图${videoSources.length ? `、${videoSources.length} 段参考视频` : ''}，编写符合 ${activeSkillItem.label} 规范的完整视频生成提示词。`;

      const skillInput: VideoPromptInput = {
        model: activeSkillItem.modelId, prompt: effectiveOriginal, mode: videoMode,
        duration: videoDuration, aspect: videoAspect, resolution: videoResolution,
        audio: videoAudio, images: imageSources.length, videos: videoSources.length,
        ...(audioSources.length ? { audios: audioSources.length } : {}),
      };

      const baseMessages = videoPromptMessages(skillInput);
      if (!baseMessages) {
        setError({ key: 'canvasNodes.optimizer.skillUnavailable' });
        return;
      }


      const data = await requestCanvasText(
        async () => {
          const overrides = getMultimodalClientOverrides(llmModel);
          const userParts: Array<Record<string, unknown>> = [
            { type: 'text', text: String(baseMessages[baseMessages.length - 1]?.content || effectiveOriginal) },
          ];
          for (const source of imageSources.slice(0, 4)) {
            const url = source.imageUrl;
            if (!url) continue;
            try {
              const sourceURL = new URL(url, location.origin);
              const reference = sourceURL.origin === location.origin ? await mediaData(url, 'image', controller.signal) : sourceURL.href;
              userParts.push({ type: 'image_url', image_url: { url: reference } });
            } catch {
              // 忽略无法内联的参考图
            }
          }
          const activeEffort =
            node.textReasoningEffort && node.textReasoningEffort !== 'auto'
              ? node.textReasoningEffort === 'xhigh' || node.textReasoningEffort === 'max' ? 'high' : node.textReasoningEffort
              : undefined;

          return {
            model: upstreamLlmModel,
            ...overrides,
            messages: [
              ...baseMessages.slice(0, -1),
              { role: 'user', content: userParts.length > 1 ? userParts : baseMessages[baseMessages.length - 1].content },
            ],
            ...(activeEffort ? { reasoning_effort: activeEffort } : {}),
          };
        },
        { usageModel: llmModel, projectId, nodeId: node.id, runId: crypto.randomUUID() },
        controller.signal,
      );

      const choices = data.choices as Array<{ message?: { content?: string } }> | undefined;
      const rawResult = typeof data.text === 'string' ? data.text : choices?.[0]?.message?.content;
      if (!rawResult?.trim()) throw new Error('大模型未返回有效的优化后提示词');

      let cleaned = rawResult.trim().replace(/^```[^\n]*\n([\s\S]*?)\n```$/, '$1').trim();
      const headerMatch = /^#{1,6}[ \t]+优化后提示词[^\n]*(?:\n|$)/m.exec(cleaned);
      if (headerMatch) cleaned = cleaned.slice(headerMatch.index + headerMatch[0].length).trim();
      cleaned = cleaned.split(/^#{1,6}[ \t]+(?:优化问题|相关原则)[^\n]*$/m)[0].trim();

      const optimizationRecord = {
        operationId: crypto.randomUUID(),
        operationInput: skillInput,
        videoModel: activeSkillItem.modelId,
        videoMode,
        original: effectiveOriginal,
        optimized: cleaned,
        draft: cleaned,
        submitted: cleaned,
        skillId: resolvedSkill?.id || activeSkillItem.skillId,
        revision: resolvedSkill?.source?.revision || resolvedSkill?.version || '1.0',
        sourceUrl: resolvedSkill?.source?.url || '',
        textModel: llmModel,
      };

      onChange({
        content: cleaned,
        promptOptimization: optimizationRecord,
        drawing: {
          model: activeSkillItem.id, quality: videoResolution, aspect: videoAspect,
          count: 1, duration: videoDuration, refMode: videoMode, audio: videoAudio,
          references: imageSources.map((s) => s.imageUrl!).filter(Boolean),
        },
      });
      setCompareTab('diff');
      await saveCanvasProjects();
    } catch (cause) {
      if (!controller.signal.aborted) setError(describeServiceError(cause, 'canvasNodes.optimizer.skillFailed'));
    } finally {
      request.current = null;
      setBusy(false);
    }
  };

  return {
    node, onChange, finalPrompt, mediaSources, downstreamVideoNodes, projectId, activeSkillItem, compilerRoute, compilerSkills, scriptCompiler, skillLabel,
    videoResolution, videoAspect, videoDuration, videoMode, videoAudio, hasOptimized, beforePrompt,
    skillMenuOpen, t, updateSkillConfig, setSkillMenuOpen, anchor, setEditingCard, selected,
    editingCard, setCompareTab, compareTab, setCopied, copied, busy, resolvedSkill,
    sources, optimizedPrompt, uploadingReferences, fileInputRef, mediaReferenceUrls, mediaSlots, textSources,
    availableCanvasNodes, handleUploadFiles, promptInputRef, handleRemoveMediaByUrl, handleReorderMediaSource, removeSource, setGuideOpen,
    guideOpen, mediaReferenceTitles, mediaReferenceVideoFlags, mixedReferenceOrder, textReferenceOptions, canvasCandidates, upstreamText,
    handleRunSkillOptimize, modelOptions, llmModel, matchedLlm, skillMenuRef,
  };
}
