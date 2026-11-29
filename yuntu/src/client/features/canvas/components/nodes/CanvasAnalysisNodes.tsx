import { useCanvasNodeIssue } from '../CanvasNodeIssue';
import { useI18n } from '@client/shared/i18n';
import { describeServiceError, LocalizedServiceError, type ServiceMessage } from '@client/shared/i18n/serviceError';
import { canvasNodeTitle } from "../../application/canvasNodeTitle";
import { lazy, Suspense, useEffect, useRef, useState } from 'react';
import { Film, Orbit, Sparkles } from 'lucide-react';
import { getMultimodalClientOverrides } from '@client/shared/api/gatewayClient';
import { proxyMediaUrl } from '@client/shared/api/apiClient';
import { requestCanvasText } from "../../application/canvasTextRequest";
import { extractVideoFrame } from "../../application/canvasVideoFrame";
import { saveCanvasProjects, useCanvasStore } from '../../store/useCanvasStore';
import { CanvasModelPicker } from '../tools/CanvasModelControls';
import { imageData, specializedButton, specializedField, specializedSurface, type PriorityNodeProps } from './CanvasProviderNode';
import { loadCanvasChatModels, resolveCanvasChatModel } from "../../application/canvasNodeFactory";
import type { CanvasSpecializedSettings } from '../../model/types';
import type { DirectorObject3D } from '../../model/director3d';

const CanvasDirector3DModal = lazy(async () => ({
  default: (await import('./CanvasDirector3DModal')).CanvasDirector3DModal,
}));
type Object3D = DirectorObject3D;
const palette = ['#d2987a', '#789ca3', '#d3b16c', '#8d90bb'];
const models = () => loadCanvasChatModels();

function sceneObjects(text: string): Object3D[] {
  const json = JSON.parse(text.trim().replace(/^\x60\x60\x60(?:json)?\s*|\s*\x60\x60\x60$/gi, '')) as { objects?: unknown[] };
  if (!Array.isArray(json.objects) || json.objects.length === 0 || json.objects.length > 24) {
    throw new Error('模型需要返回 1–24 个场景对象');
  }
  return json.objects.map((value, index) => {
    if (!value || typeof value !== 'object') throw new Error('场景对象格式无效');
    const item = value as Record<string, unknown>;
    const [x, z, width, height, depth] = ['x', 'z', 'width', 'height', 'depth'].map((key) => item[key]);
    if (![x, z, width, height, depth].every((number) => typeof number === 'number' && Number.isFinite(number))) {
      throw new Error('场景坐标和尺寸必须是数字');
    }
    const size = (number: unknown) => Math.min(12, Math.max(0.15, Number(number)));
    const position = (number: unknown) => Math.min(12, Math.max(-12, Number(number)));
    return {
      label: String(item.label || '物体').slice(0, 60),
      x: position(x),
      z: position(z),
      width: size(width),
      height: size(height),
      depth: size(depth),
      color: typeof item.color === 'string' && /^#[\da-f]{6}$/i.test(item.color) ? item.color : palette[index % palette.length],
    };
  });
}

export function CanvasAnalysisNode({ node, sources, projectId, onChange }: PriorityNodeProps) {
  const { t } = useI18n();
  const director = node.studioSubType === 'director-3d';
  const smart = node.specialized?.smartBuild === true;
  const Icon = director ? (smart ? Sparkles : Orbit) : Film;
  const [available, setAvailable] = useState(models);
  const [busy, setBusy] = useState(false);
  const [failure, setError] = useState<ServiceMessage>();
  const error = failure ? t(failure.key, failure.params) : '';
  useCanvasNodeIssue(failure);
  const [workbenchOpen, setWorkbenchOpen] = useState(false);
  const controllerRef = useRef<AbortController | null>(null);
  const latest = useRef(node);
  latest.current = node;

  const matchedModel = resolveCanvasChatModel(available, node.textModel, sources.find((s) => s.textModel)?.textModel);
  const model = matchedModel?.id || node.textModel || available[0]?.id || '';
  const upstreamModel = matchedModel?.modelId || model;
  const video = sources.find((source) => source.videoUrl && !source.missingMedia)?.videoUrl;
  const image = sources.find((source) => source.imageUrl && !source.missingMedia)?.imageUrl;
  const linkedText = sources
    .filter((source) => source.type === 'prompt' || source.type === 'note')
    .map((source) => source.content)
    .filter(Boolean)
    .join('\n');
  const locked = Boolean(node.layerLocked || busy);
  const updateScene = (patch: Partial<CanvasSpecializedSettings>) =>
    onChange({ specialized: { ...latest.current.specialized, ...patch } });

  useEffect(() => {
    const refresh = () => setAvailable(models());
    window.addEventListener('models_updated', refresh);
    window.addEventListener('modality_models_updated', refresh);
    return () => {
      window.removeEventListener('models_updated', refresh);
      window.removeEventListener('modality_models_updated', refresh);
      controllerRef.current?.abort();
    };
  }, []);

  useEffect(() => {
    if (!director) return;
    const handleOpenDirector = (event: Event) => {
      const detail = (event as CustomEvent<{ nodeId?: string }>).detail;
      if (detail?.nodeId === node.id) {
        setWorkbenchOpen(true);
      }
    };
    window.addEventListener('canvas:open-director-3d', handleOpenDirector);
    return () => window.removeEventListener('canvas:open-director-3d', handleOpenDirector);
  }, [director, node.id]);

  const generate = async () => {
    if (locked || controllerRef.current) return;
    const controller = new AbortController();
    controllerRef.current = controller;
    const signal = controller.signal;
    setBusy(true);
    setError(undefined);
    try {
      let parts: Array<Record<string, unknown>> = [];
      if (!node.textRecoveryRequired) {
        if (director) {
          parts = [
            {
              type: 'text',
              text:
                '你是3D场景搭建师。使用米、Y轴向上，输出可编辑的矩形预演布景。只返回 JSON：{"objects":[{"label":"物体名称","x":0,"z":0,"width":2,"height":1,"depth":1,"color":"#aabbcc"}]}。对象放在地面上，最多24个。\n' +
                (node.textPrompt || linkedText || '按照参考图布置场景'),
            },
          ];
          if (image) parts.push({ type: 'image_url', image_url: { url: await imageData(image, signal) } });
        } else if (video) {
          const first = await extractVideoFrame(video, 0, 720);
          if (first.duration > 60) throw new LocalizedServiceError({ key: 'serviceErrors.videoBreakdownLimit' });
          parts = [
            {
              type: 'text',
              text: `根据按时间排序的原片抽帧拆解视频（时长 ${first.duration.toFixed(2)} 秒）。逐镜输出时间段、景别、机位、运镜、人物动作、光线与场景；注明抽帧无法判断的内容。\n${node.textPrompt || ''}`,
            },
          ];
          for (let index = 0; index < 8; index += 1) {
            signal.throwIfAborted();
            const seconds = (first.duration * index) / 8;
            const frame = index ? await extractVideoFrame(video, seconds, 720) : first;
            parts.push({ type: 'text', text: `原片 ${seconds.toFixed(2)} 秒` }, { type: 'image_url', image_url: { url: frame.dataUrl } });
          }
        }
      }
      signal.throwIfAborted();
      const overrides = getMultimodalClientOverrides(model);
      const activeEffort =
        node.textReasoningEffort && node.textReasoningEffort !== 'auto'
          ? node.textReasoningEffort === 'xhigh' || node.textReasoningEffort === 'max'
            ? 'high'
            : node.textReasoningEffort
          : undefined;
      const data = await requestCanvasText(
        () => ({
          model: upstreamModel,
          messages: [{ role: 'user', content: parts }],
          ...overrides,
          ...(activeEffort ? { reasoning_effort: activeEffort } : {}),
        }),
        {
          usageModel: model,
          projectId,
          nodeId: node.id,
          runId: crypto.randomUUID(),
          previousOperationId: node.textOperationId,
          recoveryOnly: node.textRecoveryRequired,
          onOperation: async (id) => {
            onChange({ textOperationId: id, textRecoveryRequired: true });
            await saveCanvasProjects();
          },
        },
        signal,
      );
      const choices = data.choices as Array<{ message?: { content?: unknown } }> | undefined;
      const result = typeof data.text === 'string' ? data.text : String(choices?.[0]?.message?.content || '');
      if (!result.trim()) throw new LocalizedServiceError({ key: 'serviceErrors.noContent' });
      if (latest.current.layerLocked) throw new LocalizedServiceError({ key: 'serviceErrors.lockedNode' });
      if (director) {
        try {
          onChange({ specialized: { ...latest.current.specialized, objects: sceneObjects(result) }, textRecoveryRequired: false });
        } catch {
          onChange({ textRecoveryRequired: false });
          throw new LocalizedServiceError({ key: 'serviceErrors.invalidScene' });
        }
      } else onChange({ content: result, textRecoveryRequired: false });
      await saveCanvasProjects();
    } catch (reason) {
      if (reason instanceof Error && 'submissionRejected' in reason) onChange({ textRecoveryRequired: false });
      if (!signal.aborted) setError(describeServiceError(reason, 'serviceErrors.canvasRunFailed'));
    } finally {
      controllerRef.current = null;
      setBusy(false);
    }
  };

  if (director) {
    const cardHeight = node.height || 260;
    return (
      <div
        role="region" aria-label={canvasNodeTitle(node, t) || t('canvasNodes.titles.director')}
        className="pointer-events-auto relative w-full select-none"
        style={{ height: cardHeight }}
      >
        <div className="pointer-events-none absolute -top-6 left-0.5 z-20 flex items-center gap-1.5 text-xs text-zinc-400">
          <Icon size={14} className="shrink-0 text-zinc-400" />
          <span className="font-medium text-zinc-300">{canvasNodeTitle(node, t) || t('canvasNodes.titles.director')}</span>
        </div>

        <div
          style={{ height: cardHeight }}
          className="relative flex w-full flex-col items-center justify-center overflow-hidden rounded-2xl border border-white/[0.14] bg-[#1f1f1f] px-4 text-zinc-100 shadow-[0_8px_28px_rgba(0,0,0,0.42)] cursor-grab active:cursor-grabbing"
        >
          <button
            type="button"
            disabled={Boolean(node.layerLocked)}
            onMouseDown={(e) => e.stopPropagation()}
            onClick={(e) => {
              e.stopPropagation();
              setWorkbenchOpen(true);
            }}
            className="flex items-center gap-2 rounded-lg border border-zinc-500 bg-transparent px-4 py-2 text-xs font-medium text-zinc-100 transition hover:bg-zinc-800/60 disabled:cursor-not-allowed disabled:opacity-50 cursor-pointer"
          >
            {t('canvasNodes.tools.open')}
          </button>

          <div className="mt-2.5 text-center text-[10px] leading-relaxed text-zinc-500">
            {smart ? (
              <>
                {t('canvasNodes.tools.design3d')}
                <br />
                {t('canvasNodes.tools.editCapture')}
              </>
            ) : (
              <>
                {t('canvasNodes.tools.openDirector')}
                <br />
                {t('canvasNodes.tools.positionCamera')}
              </>
            )}
          </div>
        </div>

        {workbenchOpen && <Suspense fallback={null}>
          <CanvasDirector3DModal
            node={node}
            sources={sources}
            projectId={projectId}
            availableModels={available}
            selectedModel={model}
            busy={busy}
            locked={locked}
            error={error}
            initialSmartBuildOpen={smart}
            onClose={() => setWorkbenchOpen(false)}
            onChange={onChange}
            onUpdateScene={updateScene}
            onGenerateSmartScene={() => void generate()}
            onCaptureToCanvas={(dataUrl) => {
              onChange({ imageUrl: dataUrl });
              useCanvasStore.getState().addNode(projectId, {
                type: 'image',
                title: `${node.title || '3D导演台'} 机位截图`,
                imageUrl: dataUrl,
                x: Math.round(node.x + (node.width || 260) + 72),
                y: Math.round(node.y),
                width: 280,
                height: 158,
                resultWidth: 1280,
                resultHeight: 720,
                referenceNodeIds: [node.id],
              });
            }}
          />
        </Suspense>}
      </div>
    );
  }

  return (
    <section aria-label={node.title} className={specializedSurface} style={{ height: node.height }}>
      <header className="flex items-center gap-2 text-xs font-semibold">
        <Icon size={15} className="text-[#d2987a]" />
        {node.title}
      </header>
      <div className="flex min-h-0 flex-1 flex-col gap-2 overflow-auto" onWheel={(event) => event.stopPropagation()}>
        {video ? (
          <video aria-label={t('canvasNodes.tools.breakdown')} className="max-h-36 rounded-lg" controls preload="metadata" src={proxyMediaUrl(video, { asVideo: true })} />
        ) : (
          <p className="text-xs opacity-65">{t('canvasNodes.tools.connectVideo')}</p>
        )}
        {node.content && (
          <div role="status" className="whitespace-pre-wrap rounded-lg bg-black/5 p-2 text-xs dark:bg-white/5">
            {node.content}
          </div>
        )}
        <textarea
          aria-label={t('canvasNodes.tools.directions')}
          className={specializedField}
          maxLength={3000}
          value={node.textPrompt || ''}
          disabled={locked}
          onChange={(event) => onChange({ textPrompt: event.target.value })}
        />
      </div>
      <div className="flex items-center justify-between gap-2">
        <CanvasModelPicker modality="chat"
          label={t('canvasNodes.tools.visionModel')}
          models={available}
          value={model}
          disabled={locked}
          onChange={(value) => onChange({ textModel: value })}
        />
        <button
          type="button"
          className={specializedButton}
          disabled={locked || (!node.textRecoveryRequired && (!model || !video))}
          onClick={() => void generate()}
        >
          {busy ? t('canvasNodes.tools.processing') : node.textRecoveryRequired ? t('canvasNodes.tools.checkReceipt') : t('canvasNodes.tools.startBreakdown')}
        </button>
      </div>
    </section>
  );
}
