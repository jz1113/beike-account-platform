import { useCanvasReferenceCandidates } from '../../hooks/useCanvasReferenceCandidates';
import { useCanvasNodeIssue } from '../CanvasNodeIssue';
import { CanvasTextReferenceTile } from './CanvasTextReferenceTile';
import { useI18n } from '@client/shared/i18n';
import { describeServiceError, LocalizedServiceError, type ServiceMessage } from '@client/shared/i18n/serviceError';
import { runSingleCoverPrompt } from "../../application/singleCoverPrompt";
import { batchCoverSkill } from '../../model/coverBatch';
import { canvasNodeTitle } from "../../application/canvasNodeTitle";
import { sortStudioMediaReferences } from "../../model/studioConnections";
import { mediaReferenceSlots } from '@client/shared/media/videoReferences';
import { NativeStudioCommandsContext } from '../../hooks/useNativeStudioCommands';
import { loadCanvasChatModels, mediaData, resolveCanvasChatModel } from "../../application/canvasNodeFactory";
import { commerceBriefPlaceholder, validateNativeCommerceInputs } from "../../model/creativeWorkflowProjects";
import { CanvasDrawingEditor, CanvasEditorExpandButton, CanvasRichTextEditor } from '../editor/CanvasNodeMenu';
import { CanvasModelPicker } from '../tools/CanvasModelControls';
import { CanvasPromptInput, CanvasPromptReferenceThumbnail, uploadCanvasPromptReferences, type CanvasMentionCandidate, type CanvasPromptInputRef } from './CanvasPromptInput';
import { useContext, useEffect, useMemo, useRef, useState, type ChangeEvent } from 'react';
import {
  AlignLeft, ArrowUp, Eye, EyeOff,
  Plus, Sparkles, SlidersHorizontal, X,
} from 'lucide-react';
import { requestCanvasText } from "../../application/canvasTextRequest";
import { saveCanvasProjects, useCanvasStore } from '../../store/useCanvasStore';
import { getMultimodalClientOverrides } from '@client/shared/api/gatewayClient';
import { PromptBarReasoningPill } from '@client/shared/prompt-bar/controls/PromptBarReasoningPill';
import { DEFAULT_MULTIMODAL_MODEL_ID } from '@shared/domain/models/modelCatalog';
import { canReference, canReferenceVideo, isTextSource } from "../../model/canvasGraph";
import { dispatchHighlightRef } from "../../application/canvasHighlight";
import type { CanvasNode } from '../../model/types';

function formatCoverPrompt(text: string) {
  return text.trim().replace(/\r\n?/g, '\n').replace(/\n{3,}/g, '\n\n');
}

export function CanvasPromptNode({
  projectId, node, selected, nodes, onChange,
}: {
  projectId: string; node: CanvasNode; selected: boolean; nodes: CanvasNode[]; onChange: (patch: Partial<CanvasNode>) => void;
}) {
  const { t } = useI18n();
  const anchor = useRef<HTMLDivElement>(null);
  const fileInputRef = useRef<HTMLInputElement>(null);
  const promptInputRef = useRef<CanvasPromptInputRef>(null);
  const latest = useRef(node);
  latest.current = node;
  const request = useRef<AbortController | null>(null);
  const [action, setAction] = useState<'generate' | 'recover' | null>(null);
  const busy = action !== null;
  const [error, setError] = useState<ServiceMessage>();
  useCanvasNodeIssue(error);
  const [editorMessage, setEditorMessage] = useState('');
  const [showUpstream, setShowUpstream] = useState(false);
  const [shotCount, setShotCount] = useState(4);
  const [shotDuration, setShotDuration] = useState(5);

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

  const studioCommands = useContext(NativeStudioCommandsContext);

  const sources = useMemo(
    () =>
      (node.referenceNodeIds || [])
        .map((id) => nodes.find((item) => item.id === id))
        .filter((item): item is CanvasNode => !!item),
    [node.referenceNodeIds, nodes],
  );
  const textSources = sources.filter(isTextSource);
  const matchedModel = resolveCanvasChatModel(modelOptions, node.textModel, textSources.find((s) => s.textModel)?.textModel);
  const model = matchedModel?.id || node.textModel || DEFAULT_MULTIMODAL_MODEL_ID;
  const upstreamModel = matchedModel?.modelId || model;

  const isCoverWriter = node.studioSubType === 'cover-prompt-writer';
  const isOptimizer = node.studioSubType === 'video-prompt-optimizer';
  const plain = !isOptimizer;
  const settings = node.studioRaw?.settings as Record<string, unknown> | undefined;
  const unconfirmedFinal = !node.textRecoveryRequired && !!node.textOperationId && settings?.beikeTextUnconfirmedFinal === true;
  const storyboard = Boolean(settings?.beikeTextResultRequired && (settings.beikeStoryboardSceneSourceId || node.id.endsWith('-analysis')));
  const queryOnly = !storyboard && node.textRecoveryRequired === true;
  const generateLabel = t(storyboard && node.textOperationId ? 'canvasNodes.promptNode.restartAnalysis' : queryOnly
    ? (isCoverWriter ? 'canvasNodes.promptNode.recoverCover' : 'canvasNodes.promptNode.recover')
    : (isCoverWriter ? 'canvasNodes.promptNode.generateCover' : 'canvasNodes.promptNode.generate'));
  const busyLabel = t(action === 'recover' ? 'canvasNodes.promptNode.recovering' : 'canvasNodes.promptNode.working');
  const upstreamNode = t('canvasNodes.promptNode.upstreamNode');
  const coverSkill = t('canvasNodes.promptNode.skill', { version: batchCoverSkill?.version || '' });
  const upstream = textSources.map(source => source.content?.trim()).filter(value => value && (!isCoverWriter || value !== commerceBriefPlaceholder)).join('\n\n');
  const mediaSources = useMemo(() => {
    const ordered = sortStudioMediaReferences(
      sources.filter(source => canReference(source) || canReferenceVideo(source)),
      node.studioRaw?.settings,
      source => source.videoUrl || source.imageUrl,
    );
    const style = isCoverWriter ? ordered.find(source => Boolean(source.imageUrl) && !source.videoUrl &&
      (source.id === projectId + '-reference' || (source.id.endsWith('-reference') &&
        sources.some(item => item.id === source.id.replace(/-reference$/, '-product'))))) : undefined;
    return style ? [...ordered.filter(source => source !== style), style] : ordered;
  }, [isCoverWriter, projectId, node.studioRaw?.settings, sources]);
  const canRun = Boolean(node.textPrompt?.trim() || upstream || mediaSources.length);

  const mediaReferenceUrls = useMemo(
    () => mediaSources.map((s) => s.videoUrl || s.imageUrl).filter((u): u is string => Boolean(u)),
    [mediaSources],
  );
  const mediaReferenceVideoFlags = useMemo(() => mediaSources.map(canReferenceVideo), [mediaSources]);
  const mixedReferenceOrder = Boolean((node.studioRaw?.settings as Record<string, unknown> | undefined)?.beikeStoryboardSceneSourceId);
  const mediaSlots = mediaReferenceSlots(mediaReferenceUrls, mediaReferenceVideoFlags, mixedReferenceOrder);
  const mediaReferenceTitles = useMemo(
    () => mediaSources.map((s) => s.title),
    [mediaSources],
  );
  const textReferenceOptions = useMemo(
    () => textSources.map((s, idx) => ({ id: s.id, token: `@文本${idx + 1}`, title: s.title || t('canvasNodes.promptNode.textRef', { index: idx + 1 }) })),
    [textSources, t],
  );
  const candidates = useCanvasReferenceCandidates(projectId, node, nodes);
  const canvasCandidates = useMemo<CanvasMentionCandidate[]>(() => {
    return candidates
      .filter((n) => canReference(n) || canReferenceVideo(n) || isTextSource(n))
      .map((n, idx) => ({
        nodeId: n.id,
        isText: isTextSource(n),
        title: n.title || t(isTextSource(n) ? 'canvasNodes.promptNode.textNode' : 'canvasNodes.promptNode.mediaRef', { index: idx + 1 }),
        url: n.videoUrl || n.imageUrl, isVideo: canReferenceVideo(n),
      }));
  }, [candidates, t]);

  const removeSource = (id: string) => {
    const state = useCanvasStore.getState();
    const current = state.projects.find(project => project.id === projectId);
    const edges = current?.edges?.filter(edge => edge.sourceNodeId === id && edge.targetNodeId === node.id) || [];
    if (edges.length) edges.forEach(edge => state.deleteEdge(projectId, edge.id));
    else onChange({ referenceNodeIds: node.referenceNodeIds?.filter(source => source !== id) });
  };

  const [uploadingReferences, setUploadingReferences] = useState(false);
  const handleUploadReferenceFiles = async (event: ChangeEvent<HTMLInputElement>) => {
    const files = Array.from(event.target.files || []);
    event.target.value = '';
    if (!files.length || uploadingReferences) return;
    setUploadingReferences(true);
    setError(undefined);
    setEditorMessage('');
    try {
      await uploadCanvasPromptReferences(projectId, node, files);
    } catch (error) {
      setError(describeServiceError(error, 'canvasMedia.uploadFailed'));
    } finally {
      setUploadingReferences(false);
    }
  };

  useEffect(() => {
    return () => {
      request.current?.abort();
    };
  }, []);

  const openCompilerModal = () => {
    window.dispatchEvent(new CustomEvent('canvas:open-prompt-compiler', { detail: { nodeId: node.id } }));
  };

  const generate = async (recover = queryOnly) => {
    if (request.current || busy || node.layerLocked) return;
    const controller = new AbortController();
    request.current = controller;
    const original = node.content;
    setAction(recover ? 'recover' : 'generate');
    setError(undefined);
    setEditorMessage('');
    try {
      const project = useCanvasStore.getState().projects.find(item => item.id === projectId);
      const workflow = project?.studioScene?.nodes.find(item => item.id === node.id)?.settings as Record<string, unknown> | undefined;
      if (workflow?.beikeBatchCoverWriter === true ||
          (workflow?.beikeTextResultRequired && (workflow.beikeStoryboardSceneSourceId || node.id.endsWith('-analysis')))) {
        if (!studioCommands?.runText) throw new LocalizedServiceError({ key: 'canvasNodes.promptNode.unavailable' });
        await studioCommands.runText(node.id, controller.signal, recover, storyboard && !recover);
        return;
      }
      if (isCoverWriter) {
        await runSingleCoverPrompt({ projectId, nodeId: node.id, model, upstreamModel, signal: controller.signal });
        return;
      }
      const promptPrefix = isOptimizer
        ? `[视频提示词编译器 · 目标分镜数:${shotCount} · 单镜时长:${shotDuration}s]\n`
        : '';
      const instruction = [upstream && `上游文本：\n${upstream}`, node.textPrompt || ''].filter(Boolean).join('\n\n');
      const data = await requestCanvasText(
        async () => {
          validateNativeCommerceInputs(useCanvasStore.getState().projects.find(item => item.id === projectId), node.id);
          const overrides = getMultimodalClientOverrides(model);
          if (!plain) return { model: upstreamModel, prompt: `${promptPrefix}${instruction}`, ...overrides };
          const content: Array<Record<string, unknown>> = [
            { type: 'text', text: `根据以下要求生成可直接使用的文字，仅返回正文。若要求指定了格式则严格遵循；其余多部分内容用简短的 Markdown 标题、段落和列表组织，短答可直接成段。\n\n${instruction || '描述所连接的素材。'}` },
          ];
          for (const source of mediaSources) {
            const video = canReferenceVideo(source);
            const url = video ? source.videoUrl : source.imageUrl;
            if (!url) continue;
            const part = video ? 'video_url' : 'image_url';
            const sourceURL = new URL(url, location.origin);
            const forceBase64 = Boolean(node.textBase64Image && !video);
            const reference = (sourceURL.origin === location.origin || forceBase64)
              ? await mediaData(url, video ? 'video' : 'image', controller.signal)
              : sourceURL.href;
            content.push({ type: part, [part]: { url: reference } });
          }
          const activeEffort = node.textReasoningEffort && node.textReasoningEffort !== 'auto'
            ? (node.textReasoningEffort === 'xhigh' || node.textReasoningEffort === 'max' ? 'high' : node.textReasoningEffort)
            : undefined;
          return {
            model: upstreamModel, ...overrides,
            messages: [{ role: 'user', content }],
            ...(activeEffort ? { reasoning_effort: activeEffort } : {}),
            ...(node.textWebSearch ? { canvasWebSearch: true } : {}),
          };
        },
        {
          usageModel: model,
          projectId, nodeId: node.id, runId: crypto.randomUUID(),
          previousOperationId: node.textOperationId, recoveryOnly: node.textRecoveryRequired,
          onOperation: async (id) => {
            if (node.textOperationId === id && node.textRecoveryRequired) return;
            onChange({ textOperationId: id, textRecoveryRequired: true });
            await saveCanvasProjects();
          },
        },
        controller.signal,
      );
      onChange({ textRecoveryRequired: false });
      if (latest.current.content !== original || latest.current.layerLocked) {
        throw new LocalizedServiceError({ key: 'canvasNodes.promptNode.changed' });
      }
      const choices = data.choices as Array<{ message?: { content?: string } }> | undefined;
      const result = typeof data.text === 'string' ? data.text : choices?.[0]?.message?.content;
      if (!result?.trim()) throw new LocalizedServiceError({ key: 'canvasNodes.promptNode.empty' });
      onChange({ content: result, status: 'success', textHtml: undefined, textRecoveryRequired: false });
      await saveCanvasProjects();
    } catch (cause) {
      if (!isCoverWriter && cause instanceof Error && ('submissionRejected' in cause || 'submissionSettled' in cause)) {
        const status = Number('gatewayStatus' in cause && cause.gatewayStatus || 'status' in cause && cause.status);
        const errorMessage = status >= 400 && status <= 599 ? `${cause.message} (HTTP ${status})` : cause.message;
        onChange({ textRecoveryRequired: false, status: 'error', errorMessage });
        await saveCanvasProjects();
      }
      if (!controller.signal.aborted && !(cause instanceof Error && 'unconfirmedFinal' in cause)) {
        if (storyboard) {
          const current = studioCommands?.read().nodes.find(item => item.id === node.id);
          if (!current?.errorMsg) {
            const errorMessage = cause instanceof Error ? cause.message : t('canvasNodes.promptNode.failed');
            onChange({ status: 'error', errorMessage, ...(!recover ? { content: '', textHtml: undefined, textRecoveryRequired: false } : {}) });
            await saveCanvasProjects();
          }
        } else {
          setError(describeServiceError(cause, 'canvasNodes.promptNode.failed'));
        }
      }
    } finally {
      request.current = null;
      setAction(null);
    }
  };

  return (
    <div
      ref={anchor}
      className="relative rounded-[18px] bg-white dark:bg-[#1f1f1f]"
    >
      <div className="absolute -top-6 left-0 right-0 z-20 flex items-center gap-1.5 px-0.5 text-xs font-medium text-zinc-600 dark:text-[rgba(245,245,245,0.6)] select-none">
        {isOptimizer || isCoverWriter ? <Sparkles size={14} className="shrink-0 text-amber-500" /> : <AlignLeft size={14} className="shrink-0 text-zinc-400" />}
        <span className="truncate">{canvasNodeTitle(node, t) || t(isOptimizer ? 'canvas.nodeMenu.optimize.label' : 'canvas.nodeMenu.text.label')}</span>
        {(node.colorPins?.length ?? 0) > 0 && (
          <span className="ml-0.5 inline-flex items-center gap-1">
            {node.colorPins!.map((color) => (
              <span
                key={color}
                className="h-2 w-2 rounded-full border border-black/15 dark:border-white/25"
                style={{ backgroundColor: color }}
              />
            ))}
          </span>
        )}
      </div>
      <CanvasRichTextEditor referenceStyle={plain} node={node} selected={selected} busy={busy} onChange={onChange} onMessage={setEditorMessage} />
      {selected && (
        <CanvasDrawingEditor
          anchor={anchor}
          aria-label={t('canvasNodes.promptNode.requirements')}
          className="rounded-[22px] border border-slate-200/90 dark:border-white/[0.08] bg-white/98 dark:bg-[#1b1b1e]/98 px-5 pt-4 pb-3.5 shadow-[0_18px_48px_rgba(15,23,42,0.14)] dark:shadow-[0_20px_50px_rgba(0,0,0,0.75)] text-slate-700 dark:text-zinc-100"
          onMouseDown={(e) => e.stopPropagation()}
          onClick={(e) => e.stopPropagation()}
          onKeyDown={(e) => e.stopPropagation()}
        >
          {isCoverWriter && node.content && formatCoverPrompt(node.content ?? "") !== node.content && (
            <button
              type="button"
              disabled={busy || node.layerLocked}
              className="mb-2 text-xs text-amber-600 hover:underline disabled:opacity-50 dark:text-amber-400"
              onClick={() => onChange({ content: formatCoverPrompt(node.content ?? ""), textHtml: undefined })}
            >
              {t('canvasNodes.promptNode.format')}
            </button>
          )}
          {isOptimizer && (
            <div className="beike-compiler-parameters mb-2.5 border-b border-slate-100 dark:border-white/10 pb-2 text-slate-700 dark:text-zinc-200">
              <div className="beike-compiler-parameter">
                <span>{t('canvasNodes.promptNode.shotCount')}</span>
                <input aria-label={t('canvasNodes.promptNode.shotCount')} type="number" min={1} max={12} value={shotCount} onChange={(e) => setShotCount(Math.max(1, Math.min(12, Number(e.target.value) || 1)))} />
              </div>
              <div className="beike-compiler-parameter">
                <span>{t('canvasNodes.promptNode.duration')}</span>
                <input aria-label={t('canvasNodes.promptNode.duration')} type="number" min={2} max={15} value={shotDuration} onChange={(e) => setShotDuration(Math.max(2, Math.min(15, Number(e.target.value) || 5)))} />
              </div>
              <button type="button" onClick={openCompilerModal} className="ml-auto inline-flex items-center gap-1 rounded-lg border border-amber-500/30 bg-amber-500/10 px-2.5 py-1 text-xs font-medium text-amber-700 dark:text-[#f5d0b9] hover:bg-amber-500/20 cursor-pointer">
                <SlidersHorizontal size={12} />
                <span>{t('canvasNodes.promptNode.manual')}</span>
              </button>
            </div>
          )}

          {plain && (
            <div className="mb-2 flex flex-wrap items-center gap-2">
              <input ref={fileInputRef} type="file" accept="image/*,video/*" multiple className="hidden" onChange={handleUploadReferenceFiles} />

              {mediaSources.map((source, idx) => {
                const slot = mediaSlots[idx];
                return (
                  <div
                    key={source.id}
                    onMouseEnter={() => dispatchHighlightRef(source.id)}
                    onMouseLeave={() => dispatchHighlightRef(null)}
                    className="group relative size-11 shrink-0 rounded-[12px] border border-slate-200 dark:border-white/15 bg-slate-100 dark:bg-[#2a2a2e]"
                    title={[slot.name, canvasNodeTitle(source, t)].filter(Boolean).join(' · ')}
                  >
                    <span
                      aria-hidden="true"
                      className="pointer-events-none absolute left-1 top-1 z-10 flex h-4 min-w-4 items-center justify-center rounded-full bg-black/65 px-1 text-[10px] font-semibold leading-none text-white backdrop-blur-xs"
                    >
                      {slot.name}
                    </span>
                    <button
                      type="button"
                      disabled={busy || node.layerLocked}
                      onMouseDown={(e) => e.preventDefault()}
                      aria-label={t('canvasNodes.promptNode.useReference', { name: slot.name })} onClick={() => promptInputRef.current?.insertReference(idx)}
                      className="h-full w-full overflow-hidden rounded-[9px] cursor-pointer"
                    >
                      <CanvasPromptReferenceThumbnail key={slot.url} url={slot.url} poster={source.imageUrl} isVideo={mediaReferenceVideoFlags[idx]} />
                    </button>
                    <button
                      type="button" disabled={busy || node.layerLocked} aria-label={t('canvasNodes.promptNode.disconnect', { name: canvasNodeTitle(source, t) || upstreamNode })}
                      onClick={() => { dispatchHighlightRef(null); removeSource(source.id); }}
                      className="absolute -right-1 -top-1 z-10 hidden h-4 w-4 items-center justify-center rounded-full bg-black/85 text-white group-hover:flex cursor-pointer"
                    >
                      <X size={10} />
                    </button>
                  </div>
                );
              })}

              {textSources.map((source, idx) => (
                <CanvasTextReferenceTile
                  key={source.id} source={source} index={idx + 1} disabled={busy || node.layerLocked}
                  onInsert={(token) => promptInputRef.current?.insertToken(token)} onDisconnect={removeSource}
                />
              ))}

              <button
                type="button" aria-label={t('canvasNodes.promptNode.addMedia')} title={t('canvasNodes.promptNode.addMediaHint')} disabled={busy || uploadingReferences || node.layerLocked}
                onClick={() => fileInputRef.current?.click()}
                className="flex size-11 shrink-0 items-center justify-center rounded-[12px] border border-slate-200/80 dark:border-white/[0.08] bg-slate-100 dark:bg-[#2a2a2e] text-slate-500 dark:text-zinc-300 hover:bg-slate-200/80 dark:hover:bg-[#333338] hover:text-slate-800 dark:hover:text-white disabled:opacity-40 transition-colors cursor-pointer"
              >
                <Plus size={17} />
              </button>

              {upstream && (
                <button type="button" aria-label={t('canvasNodes.promptNode.previewUpstream')} title={t('canvasNodes.promptNode.previewUpstream')} aria-pressed={showUpstream} onClick={() => setShowUpstream(value => !value)} className="inline-flex h-7 w-7 items-center justify-center rounded-lg text-slate-500 hover:bg-slate-100 dark:text-zinc-400 dark:hover:bg-white/10 cursor-pointer">
                  {showUpstream ? <EyeOff size={15} /> : <Eye size={15} />}
                </button>
              )}
              <CanvasEditorExpandButton />
            </div>
          )}
          {!plain && <div className="flex"><CanvasEditorExpandButton /></div>}

          {plain && showUpstream && upstream && (
            <pre aria-label={t('canvasNodes.promptNode.upstream')} className="mb-2 max-h-36 overflow-auto whitespace-pre-wrap rounded-xl bg-slate-100 dark:bg-white/[0.06] p-2.5 font-sans text-xs text-slate-700 dark:text-zinc-200">{upstream}</pre>
          )}

          <CanvasPromptInput
            ref={promptInputRef}
            ariaLabel={t('canvasNodes.promptNode.requirements')}
            value={node.textPrompt || ''}
            references={mediaReferenceUrls}
            referenceTitles={mediaReferenceTitles}
            referenceVideoFlags={mediaReferenceVideoFlags}
            mixedReferenceOrder={mixedReferenceOrder}
            referenceNodeIds={mixedReferenceOrder ? mediaSources.map(source => source.id) : undefined}
            textReferences={textReferenceOptions}
            canvasCandidates={canvasCandidates}
            disabled={busy || node.layerLocked}
            placeholder={t(isOptimizer ? 'canvasNodes.promptNode.optimizerHint'
              : isCoverWriter ? 'canvasNodes.promptNode.coverHint' : 'canvasFields.promptPlaceholder')}
            onChange={(nextValue) => onChange({ textPrompt: nextValue })}
            onSubmit={() => {
              if (canRun && !busy && !node.layerLocked) void generate();
            }}
            onConnectCandidate={(cand) => {
              useCanvasStore.getState().addEdge(projectId, { sourceNodeId: cand.nodeId, targetNodeId: node.id });
            }}
            onRequestUpload={() => fileInputRef.current?.click()}
          />

          {unconfirmedFinal && <p role="status" className="mb-2 text-xs text-amber-700 dark:text-amber-400">{t('canvasNodes.promptNode.endedAnalysis')}</p>}
          {editorMessage && <p role="status" className="mb-2 text-xs text-slate-500 dark:text-zinc-400">{editorMessage}</p>}
          {action === 'recover' && <p role="status" className="mb-2 text-xs text-slate-500 dark:text-zinc-400">{t('canvasNodes.promptNode.recoverStatus')}</p>}

          <div className="mt-1 flex flex-wrap items-center gap-1.5 pt-1">
            <CanvasModelPicker modality="chat"
              models={modelOptions}
              value={model}
              onChange={(nextModel) => onChange({ textModel: nextModel })}
              disabled={busy || node.layerLocked}
              label={t('canvasNodes.promptNode.textModel')}
            />
            {plain && (
              <PromptBarReasoningPill
                assistantModel={matchedModel?.modelId || model}
                isUp={true}
                disabled={busy || node.layerLocked}
                value={node.textReasoningEffort}
                onChange={(nextEffort) => onChange({ textReasoningEffort: nextEffort })}
              />
            )}

            {isCoverWriter && (
              <span
                title={coverSkill}
                className="inline-flex max-w-full items-center gap-1 rounded-full bg-amber-500/10 px-2 py-1 text-xs text-amber-700 dark:text-amber-400"
              >
                <Sparkles size={12} className="shrink-0" />
                <span className="truncate">{coverSkill}</span>
              </span>
            )}
            {isCoverWriter && node.textRecoveryRequired && !busy && <span role="status" className="text-xs text-slate-500 dark:text-zinc-400">{t('canvasNodes.promptNode.waitReceipt')}</span>}

            <div className="ml-auto flex items-center gap-1">
              {storyboard && node.textRecoveryRequired && <button type="button" disabled={busy || node.layerLocked} onClick={() => void generate(true)}
                className="h-9 rounded-full px-2 text-xs text-slate-600 hover:bg-slate-200 dark:text-slate-300 dark:hover:bg-white/15">
                {action === 'recover' ? busyLabel : t('canvasNodes.promptNode.recover')}
              </button>}
              <button
                type="button" aria-label={action === 'generate' || action === 'recover' && queryOnly ? busyLabel : generateLabel}
                title={busy ? busyLabel : !isCoverWriter && !unconfirmedFinal && !node.textRecoveryRequired && node.content ? t('canvasNodes.promptNode.replaceBody') : generateLabel}
                disabled={busy || node.layerLocked || (!queryOnly && (!canRun || !model))}
                onClick={() => void generate()}
                className="flex h-9 min-w-9 items-center justify-center rounded-full bg-slate-900 dark:bg-white px-2 text-xs font-medium text-white dark:text-zinc-900 hover:bg-slate-800 dark:hover:bg-zinc-200 disabled:bg-slate-200 dark:disabled:bg-white/15 disabled:text-slate-400 dark:disabled:text-zinc-500 transition-colors cursor-pointer"
              >
                {action === 'generate' || action === 'recover' && queryOnly ? busyLabel : isCoverWriter || storyboard || queryOnly ? generateLabel : <ArrowUp size={17} strokeWidth={2.4} />}
              </button>
            </div>
          </div>
        </CanvasDrawingEditor>
      )}
    </div>
  );
}
export default CanvasPromptNode;
