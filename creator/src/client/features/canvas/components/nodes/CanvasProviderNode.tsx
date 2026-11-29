import { useCanvasNodeIssue } from '../CanvasNodeIssue';
import { gatewayFetch } from '@client/shared/api/modelRequests';
import { useI18n } from '@client/shared/i18n';
import { describeServiceError, LocalizedServiceError, type ServiceMessage } from '@client/shared/i18n/serviceError';
import { canvasNodeTitle } from "../../application/canvasNodeTitle";
import { useEffect, useRef, useState } from 'react';
import { ArrowUp, Box, Cloud, Image as ImageIcon, Loader2, Sparkles, Workflow, X } from 'lucide-react';
import { proxyMediaUrl } from '@client/shared/api/apiClient';
import { mediaData } from "../../application/canvasNodeFactory";
import { saveCanvasProjects, useCanvasStore } from '../../store/useCanvasStore';
import type { CanvasNode, CanvasProviderField, CanvasSpecializedSettings } from '../../model/types';
import { CanvasThreeDNode, resolveThreeDMaterial, resolveThreeDModelId } from './CanvasThreeDNode';
import { mediaPatch, imageData, CanvasModelPreview, specializedSurface, specializedButton } from "./CanvasProviderPreviews";
import type { PriorityNodeProps } from "./CanvasProviderPreviews";

export { specializedButton, specializedSurface, imageData, CanvasModelPreview, CanvasPanoramaNode } from "./CanvasProviderPreviews";

export type { PriorityNodeProps } from "./CanvasProviderPreviews";

export const specializedField = 'min-w-0 rounded-md border border-black/10 bg-transparent px-2 py-1.5 text-xs outline-none focus:border-[#d2987a] dark:border-white/10';

export function CanvasProviderNode({ node, sources, projectId, selected = true, onChange }: PriorityNodeProps) {
  const { t } = useI18n();
  const threeD = node.studioSubType === 'gen-3d';
  const upscale = node.studioSubType === 'jimeng-super-resolution';
  const comfy = node.studioSubType === 'rh-comfy';
  const Icon = threeD ? Box : upscale ? Sparkles : comfy ? Workflow : Cloud;
  const state = node.specialized ?? {};
  const current = useRef({ node, onChange });
  current.current = { node, onChange };
  const request = useRef<AbortController | null>(null);
  const [busy, setBusy] = useState(false);
  const [failure, setError] = useState<ServiceMessage | undefined>(() => node.errorMessage ? describeServiceError(node.errorMessage) : undefined);
  const error = failure ? t(failure.key, failure.params) : '';
  useCanvasNodeIssue(failure);
  const [pollCount, setPollCount] = useState(0);
  const upscaleProvider = state.upscaleProvider || 'jimeng-api';
  const upscaleUnavailable = upscale && !['jimeng-api', 'jimeng-cli', 'volc-super-res'].includes(upscaleProvider);
  const upscaleResolutionUnavailable = upscale && state.upscaleResolution === '2k';
  const fields = state.fields ?? [];
  const image = sources.find(source => source.imageUrl && !source.missingMedia)?.imageUrl;
  const text = sources.filter(source => ['prompt', 'note'].includes(source.type) && source.content).map(source => source.content).join('\n');
  const patchState = (patch: Partial<CanvasSpecializedSettings>, result?: Partial<CanvasNode>) => {
    const latest = current.current;
    latest.onChange({ ...result, specialized: { ...latest.node.specialized, ...patch } });
  };

  useEffect(() => () => request.current?.abort(), []);
  useEffect(() => {
    if (!state.operation || state.taskStatus !== 'pending') return;
    const controller = new AbortController();
    const timer = window.setTimeout(async () => {
      try {
        const response = await gatewayFetch('/api/generate/canvas-specialized?status=1&operationKey=' + encodeURIComponent(state.operation!), { signal: controller.signal, cache: 'no-store' });
        const data = await response.json();
        if (controller.signal.aborted) return;
        if (data.submissionRejected) {
          patchState({ taskStatus: 'failed' });
          setError(describeServiceError({ ...data, status: response.status }, 'serviceErrors.canvasRejected'));
          return;
        }
        if (!response.ok || !data.success) throw new LocalizedServiceError(describeServiceError({ ...data, status: response.status }, 'serviceErrors.receiptPending'));
        setError(undefined);
        if (data.status === 'done') {
          const outputs = Array.isArray(data.outputs) ? data.outputs as NonNullable<CanvasSpecializedSettings['outputs']> : [];
          const primary = outputs.find(output => Object.values(mediaPatch(output)).some(Boolean));
          patchState({ taskId: data.taskId, taskStatus: 'done', outputs }, primary ? mediaPatch(primary) : {
            imageUrl: typeof data.imageUrl === 'string' ? data.imageUrl : undefined,
            modelUrl: typeof data.modelUrl === 'string' ? data.modelUrl : undefined,
          });
        } else if (data.status === 'failed') {
          patchState({ taskId: data.taskId, taskStatus: 'failed' });
          setError(describeServiceError(data, 'serviceErrors.canvasProviderFailed'));
        } else {
          if (data.taskId && data.taskId !== current.current.node.specialized?.taskId) patchState({ taskId: data.taskId });
          setPollCount(value => value + 1);
        }
      } catch (reason) {
        if (!controller.signal.aborted) setError(describeServiceError(reason, 'serviceErrors.receiptPending'));
      }
    }, pollCount ? 3500 : 900);
    return () => { window.clearTimeout(timer); controller.abort(); };
  }, [state.operation, state.taskStatus, pollCount]);

  const setField = (index: number, field: Partial<CanvasProviderField>) => patchState({ fields: fields.map((value, row) => row === index ? { ...value, ...field } : value) });
  const start = async () => {
    if (request.current || node.layerLocked || state.taskStatus === 'pending') return;
    if (upscaleUnavailable || upscaleResolutionUnavailable) {
      setError({ key: 'serviceErrors.upscaleChoice' });
      return;
    }
    const controller = new AbortController();
    request.current = controller;
    setBusy(true);
    setError(undefined);
    let operation: string | undefined;
    try {
      const threeDImages = threeD
        ? await Promise.all(
            sources
              .filter(src => Boolean(src.imageUrl && !src.missingMedia))
              .slice(0, 8)
              .map(src => imageData(src.imageUrl!, controller.signal)),
          )
        : [];
      const threeDModel = resolveThreeDModelId(state.threeDModel);
      const threeDMaterial = resolveThreeDMaterial(state);
      const sourceModelUrl = sources.find(src => Boolean(src.modelUrl))?.modelUrl;
      const payload = upscale ? {
        kind: node.studioSubType, image: image ? await imageData(image, controller.signal) : undefined,
        resolution: state.upscaleResolution || '4k', detail: state.upscaleDetail ?? 50,
      } : threeD ? {
        kind: node.studioSubType,
        model: threeDModel,
        material: threeDMaterial,
        prompt: node.textPrompt || text,
        image: threeDImages[0],
        images: threeDImages.length > 0 ? threeDImages : undefined,
        sourceFileUrl: sourceModelUrl,
        textured: threeDMaterial !== 'geometry',
      } : {
        kind: node.studioSubType, target: state.target?.trim(),
        fields: await Promise.all(fields.map(async field => {
          const source = sources.find(item => item.id === field.sourceId);
          if (field.sourceId && !source) throw new LocalizedServiceError({ key: 'serviceErrors.missingSource' });
          const media = source?.videoUrl ? { url: source.videoUrl, kind: 'video' as const } : source?.audioUrl ? { url: source.audioUrl, kind: 'audio' as const } :
            source?.imageUrl ? { url: source.imageUrl, kind: 'image' as const } : undefined;
          const fieldValue = media ? await mediaData(media.url, media.kind, controller.signal) : source ? (source.content || '') : field.fieldValue;
          return { nodeId: field.nodeId.trim(), fieldName: field.fieldName.trim(), fieldValue };
        })),
      };
      controller.signal.throwIfAborted();
      operation = crypto.randomUUID();
      patchState({ operation, taskId: undefined, taskStatus: 'pending' });
      await saveCanvasProjects();
      const response = await gatewayFetch('/api/generate/canvas-specialized', {
        method: 'POST', signal: controller.signal, headers: {
          'Content-Type': 'application/json', 'x-idempotency-key': operation,
        }, body: JSON.stringify(payload),
      });
      const data = await response.json();
      if (!response.ok || !data.success) {
        if (data.submissionRejected) patchState({ taskStatus: 'failed' });
        throw new LocalizedServiceError(describeServiceError({ ...data, status: response.status },
          data.submissionRejected ? 'serviceErrors.canvasRejected' : 'serviceErrors.receiptPending'));
      }
      patchState({ taskId: data.taskId });
      setPollCount(value => value + 1);
    } catch (reason) {
      if (!controller.signal.aborted) setError(describeServiceError(reason, operation ? 'serviceErrors.receiptPending' : 'serviceErrors.canvasRunFailed'));
      if (!operation) setPollCount(0);
    } finally {
      request.current = null;
      setBusy(false);
    }
  };
  const locked = Boolean(node.layerLocked || busy || state.taskStatus === 'pending');
  const activeThreeDModel = resolveThreeDModelId(state.threeDModel);
  const hasSourceModel = sources.some(src => Boolean(src.modelUrl));
  const disabled = locked || (upscale
    ? !image
    : threeD
      ? activeThreeDModel === 'hunyuan-3d-smart-topology-fal'
        ? !hasSourceModel
        : !image && !String(node.textPrompt || text).trim()
      : !state.target?.trim() || fields.some(field => !field.nodeId.trim() || !field.fieldName.trim()));

  if (threeD) {
    return (
      <CanvasThreeDNode
        node={node}
        sources={sources}
        projectId={projectId}
        selected={selected}
        busy={busy}
        locked={locked}
        disabled={disabled}
        error={error}
        ModelPreview={CanvasModelPreview}
        onStart={() => void start()}
        onPoll={() => setPollCount(value => value + 1)}
        onChange={onChange}
        patchState={patchState}
      />
    );
  }

  if (upscale) {
    const activeRes = state.upscaleResolution || '4k';
    const cardHeight = node.height || 250;
    return (
      <div
        role="region" aria-label={canvasNodeTitle(node, t) || t('canvasNodes.tools.enhancement')}
        className="pointer-events-auto relative w-full select-none"
        style={{ height: cardHeight }}
      >
        {/* 顶部 250×250 预览卡片：占据节点本体高度，支持直接点击选中与拖拽移动 */}
        <div
          data-testid="drawing-preview"
          style={{ height: cardHeight }}
          className="pointer-events-auto relative flex w-full flex-col items-center justify-center overflow-hidden rounded-2xl border border-white/15 bg-[#1f1f1f] text-zinc-400 cursor-grab active:cursor-grabbing"
        >
          <button
            type="button"
            title={t('canvasNodes.tools.removeNode')}
            aria-label={t('canvasNodes.tools.removeNode')}
            onMouseDown={(e) => e.stopPropagation()}
            onClick={(e) => {
              e.stopPropagation();
              useCanvasStore.getState().deleteNode(projectId, node.id);
            }}
            className="absolute right-2 top-2 z-20 flex h-6 w-6 items-center justify-center rounded-full bg-zinc-700/80 text-white/85 transition-colors hover:bg-zinc-600 cursor-pointer"
          >
            <X size={13} />
          </button>
          {state.taskStatus === 'done' && <span className="sr-only" role="status">{t('canvasNodes.threeD.complete')}</span>}
          {node.imageUrl ? (
            <img alt={t('canvasNodes.threeD.generatePreview')} className="h-full w-full object-contain pointer-events-none" src={proxyMediaUrl(node.imageUrl) || node.imageUrl} draggable={false} />
          ) : state.taskStatus === 'pending' || busy ? (
            <div className="pointer-events-none flex flex-col items-center gap-2 text-xs text-zinc-300">
              <Loader2 size={20} className="animate-spin text-white/80" />
              <span>{t('canvasNodes.tools.upscaling')}</span>
            </div>
          ) : (
            <div className="pointer-events-none flex flex-col items-center gap-2 text-zinc-400">
              <ImageIcon size={22} className="opacity-70" />
              <span className="text-xs font-medium tracking-wide">{t('canvasNodes.tools.configureGenerate')}</span>
            </div>
          )}
        </div>

        {/* 底部独立参数配置面板：使用 absolute top-full 悬浮于预览框下方，不撑高外层节点边框，同时面板空白处支持点击选中与拖拽 */}
        <div
          data-upscale-config-panel="true"
          className="pointer-events-auto absolute left-1/2 top-full z-30 mt-3 w-[380px] -translate-x-1/2 rounded-2xl border border-white/15 bg-[#1f1f1f] p-3.5 text-white shadow-[0_20px_50px_rgba(0,0,0,0.65)] cursor-grab active:cursor-grabbing"
        >
          <div className="mb-3 flex items-center gap-2.5">
            <span className="inline-flex h-8 items-center rounded-lg border border-white/15 bg-[#121212] px-3 text-xs font-medium text-white">
              {t('canvasNodes.tools.upscale')}
            </span>
            {image && (
              <img
                src={proxyMediaUrl(image) || image}
                alt={t('canvasNodes.threeD.referenceImage')}
                draggable={false}
                className="h-8 w-8 rounded-md border border-white/15 object-cover pointer-events-none"
              />
            )}
          </div>

          <div className="mb-3 flex items-center justify-between gap-3 text-xs">
            <span>{t('canvasNodes.tools.jimeng')}</span>
            {upscaleUnavailable && <button type="button" disabled={locked} onClick={() => patchState({ upscaleProvider: 'jimeng-api' })}>
              {t('canvasNodes.tools.legacyChannel')}
            </button>}
          </div>

          <div className="mb-3 flex items-center gap-3">
            <span className="w-[4.5rem] shrink-0 text-xs text-white/70">{t('canvasNodes.tools.targetQuality')}</span>
            <div className="flex flex-1 items-center gap-2" onMouseDown={(e) => e.stopPropagation()} onClick={(e) => e.stopPropagation()}>
              {(['4k', '8k'] as const).map((res) => {
                const selected = activeRes === res;
                return (
                  <button
                    key={res}
                    type="button"
                    disabled={locked}
                    aria-pressed={selected}
                    onClick={() => patchState({ upscaleResolution: res })}
                    className={`flex h-8 flex-1 items-center justify-center rounded-lg border text-xs transition-colors cursor-pointer disabled:opacity-50 ${
                      selected
                        ? 'border-white bg-white font-semibold text-black'
                        : 'border-white/20 bg-transparent text-white/90 hover:bg-white/5'
                    }`}
                  >
                    {res.toUpperCase()}
                  </button>
                );
              })}
            </div>
          </div>

          <label className="mb-3 flex items-center gap-3 text-xs">
            {t('canvasNodes.tools.detail')}
            <input aria-label={t('canvasNodes.tools.detail')} type="number" min={0} max={100} value={state.upscaleDetail ?? 50}
              disabled={locked} onChange={event => patchState({ upscaleDetail: Math.max(0, Math.min(100, Number(event.target.value))) })} />
          </label>
          {upscaleResolutionUnavailable && <p className="mb-2 text-xs">{t('canvasNodes.tools.legacyQuality')}</p>}

          <div className="flex items-center justify-end gap-2 pt-0.5" onMouseDown={(e) => e.stopPropagation()} onClick={(e) => e.stopPropagation()}>
            {state.taskStatus === 'pending' && (
              <button
                type="button"
                onClick={() => setPollCount((value) => value + 1)}
                className="rounded-lg border border-white/15 px-2.5 py-1 text-[11px] text-white/80 hover:bg-white/10 cursor-pointer"
              >
                {t('canvasNodes.threeD.checkTask')}
              </button>
            )}
            <button
              type="button"
              title={t('canvasNodes.tools.startUpscale')}
              aria-label={t('canvasNodes.tools.startUpscale')}
              disabled={disabled || upscaleUnavailable || upscaleResolutionUnavailable}
              onClick={() => void start()}
              className="flex h-8 w-8 items-center justify-center rounded-full bg-white text-black transition-opacity hover:bg-white/90 disabled:opacity-40 cursor-pointer"
            >
              <ArrowUp size={15} strokeWidth={2.4} />
            </button>
          </div>
        </div>
      </div>
    );
  }

  return <section aria-label={canvasNodeTitle(node, t)} className={specializedSurface} style={{ height: node.height }}>
    <header className="flex items-center gap-2 text-xs font-semibold"><Icon size={15} className="text-[#d2987a]" />{canvasNodeTitle(node, t)}</header>
    <div className="flex min-h-0 flex-1 flex-col gap-2 overflow-auto" onWheel={event => event.stopPropagation()}>
      <label className="flex flex-col gap-1 text-xs">{comfy ? t('canvasNodes.tools.workflowId') : t('canvasNodes.tools.appId')}
        <input className={specializedField} inputMode="numeric" value={state.target || ''} disabled={locked} onChange={event => patchState({ target: event.target.value })} />
      </label>
      {fields.map((field, index) => <div key={index} className="grid grid-cols-[1fr_1fr_auto] gap-1 rounded-lg border border-black/10 p-1.5 dark:border-white/10">
        <input aria-label={t('canvasNodes.tools.nodeIdNumber', { index: index + 1 })} placeholder={t('canvasNodes.tools.nodeId')} className={specializedField} value={field.nodeId} disabled={locked} onChange={event => setField(index, { nodeId: event.target.value })} />
        <input aria-label={t('canvasNodes.tools.fieldNumber', { index: index + 1 })} placeholder={t('canvasNodes.tools.fieldName')} className={specializedField} value={field.fieldName} disabled={locked} onChange={event => setField(index, { fieldName: event.target.value })} />
        <button type="button" aria-label={t('canvasNodes.tools.removeParameter', { index: index + 1 })} disabled={locked} onClick={() => patchState({ fields: fields.filter((_, row) => index !== row) })}>×</button>
        <select aria-label={t('canvasNodes.tools.parameterSource', { index: index + 1 })} className={`col-span-3 ${specializedField}`} value={field.sourceId || ''} disabled={locked} onChange={event => setField(index, { sourceId: event.target.value || undefined })}>
          <option value="">{t('canvasNodes.tools.manualValue')}</option>{sources.map(source => <option key={source.id} value={source.id}>{source.title || source.id}</option>)}
        </select>
        {!field.sourceId && <input aria-label={t('canvasNodes.tools.parameterNumber', { index: index + 1 })} placeholder={t('canvasNodes.tools.parameter')} className={`col-span-3 ${specializedField}`} value={field.fieldValue} disabled={locked} onChange={event => setField(index, { fieldValue: event.target.value })} />}
      </div>)}
      <button type="button" className={`${specializedButton} self-start`} disabled={locked || fields.length >= 32} onClick={() => patchState({ fields: [...fields, { nodeId: '', fieldName: '', fieldValue: '' }] })}>{t('canvasNodes.tools.addParameter')}</button>
      {node.modelUrl && <CanvasModelPreview url={node.modelUrl} />}
      {node.imageUrl && !node.modelUrl && <img alt={t('canvasNodes.threeD.generatePreview')} className="max-h-36 rounded-lg object-contain" src={proxyMediaUrl(node.imageUrl)} />}
      {node.videoUrl && <video aria-label={t('canvasNodes.script.makeVideo')} controls preload="metadata" src={proxyMediaUrl(node.videoUrl, { asVideo: true })} />}
      {node.audioUrl && <audio aria-label={t('canvasNodes.audio.generate')} controls preload="metadata" src={proxyMediaUrl(node.audioUrl, { asAudio: true })} />}
      {node.modelUrl && <a href={node.modelUrl} target="_blank" rel="noreferrer" className="text-xs underline">{t('canvasNodes.threeD.downloadGlb')}</a>}
      {state.outputs?.map((output, index) => <a key={index} href={output.url} target="_blank" rel="noreferrer" className="text-xs underline">{t('canvasNodes.tools.output')} {index + 1}{output.extension ? ' · ' + output.extension : ''}</a>)}
    </div>
    <div className="flex items-center justify-between gap-2">
      <span role="status" className="truncate text-[11px] opacity-65">{state.taskStatus === 'done' ? t('canvasNodes.threeD.complete') : state.taskStatus === 'pending' ? t('canvasNodes.threeD.waiting') : 'RunningHub'}</span>
      {state.taskStatus === 'pending' ?
        <button type="button" className={specializedButton} onClick={() => setPollCount(value => value + 1)}>{t('canvasNodes.threeD.checkTask')}</button> :
        <button type="button" className={specializedButton} disabled={disabled} onClick={() => void start()}>{t('canvasNodes.threeD.generate')}</button>}
    </div>
  </section>;
}
