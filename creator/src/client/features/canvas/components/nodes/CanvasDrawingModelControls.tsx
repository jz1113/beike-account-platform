import { isVideoMediaUrl } from '@client/shared/media/mediaHelper';
import { ArrowUp, Loader2 } from 'lucide-react';
import type { ReactNode } from 'react';
import { CanvasModelPicker } from '../tools/CanvasModelControls';
import { CanvasImageParameters } from '../video/CanvasImageParameters';
import { resolveVideoParameters } from '@shared/domain/media/videoCapabilities';
import { upstreamModalityModelId } from '@client/shared/models/modalityPreferences';
import { getGatewayClientBaseUrl } from '@client/shared/api/gatewayClient';
import { menuLabelForModel } from '@client/shared/prompt-bar/controls/PromptBarModelPickerModal';
import { CanvasUnifiedVideoControls, resolveCanvasImageConfig } from '../video/CanvasVideoPlayer';
import { useCanvasDrawingPromptPanel } from "./useCanvasDrawingPromptPanel";

type renderCanvasDrawingModelControlsProps = Pick<ReturnType<typeof useCanvasDrawingPromptPanel>,
  "node" | "isVideo" | "t" | "models" | "selectedModel" | "config" | "onChangeConfig" | "videoMode" |
  "duration" | "refs" | "busy" | "isMotionControl" | "recovering" | "uploading" | "onGenerate"
> & { promptTools?: ReactNode; singleOutput: boolean };

export function renderCanvasDrawingModelControls({
  node, isVideo, t, models, selectedModel, config, onChangeConfig, videoMode,
  duration, refs, busy, isMotionControl, recovering, uploading, onGenerate, promptTools, singleOutput,
}: renderCanvasDrawingModelControlsProps) {
  const generateLabel = t(isMotionControl ? 'canvasNodes.drawing.generateMotion'
    : isVideo ? 'canvasNodes.drawing.generateVideo' : 'canvasNodes.drawing.generateImage');
  const disabled = busy || Boolean(node.layerLocked);
  const historicalRun = !selectedModel && node.resultModelRunId
    ? node.runs?.find(run => run.id === node.resultModelRunId) : undefined;
  const historicalModel = historicalRun?.model || historicalRun?.modelRouteKey;
  const placeholder = historicalModel
    ? menuLabelForModel(historicalModel, undefined, isVideo ? 'video' : 'image')
    : !isVideo && selectedModel && !models.some(model => model.id === selectedModel) ? t('canvasFields.missingModel') : undefined;
  return (
    <div
      data-qiaodoumayi-gen-toolbar="true"
      data-qiaodoumayi-gen-node-type={isVideo ? 'gen-video' : 'gen-image'}
      className="qiaodoumayi-gen-toolbar flex items-center gap-1.5 pt-1"
    >
      <div className="canvas-generation-parameters flex min-w-0 flex-1 flex-wrap items-center gap-1.5">
        <CanvasModelPicker
          modality={isVideo ? 'video' : 'image'}
          label={isVideo ? t('canvasNodes.drawing.videoModel') : t('canvasNodes.drawing.imageModel')}
          models={models}
          value={selectedModel}
          placeholder={placeholder}
          onChange={(model) => {
            if (!isVideo) {
              const { aspect, quality, generationQuality, backgroundMode } = resolveCanvasImageConfig(
                config,
                upstreamModalityModelId('image', model),
                model,
              );
              onChangeConfig({ model, aspect, quality, generationQuality, backgroundMode });
              return;
            }
            const next = resolveVideoParameters(
              upstreamModalityModelId('video', model),
              {
                mode: videoMode,
                aspect: config.aspect,
                resolution: config.quality,
                duration,
              },
              getGatewayClientBaseUrl(model),
              {
                images: refs.filter((url) => !isVideoMediaUrl(url)).length,
                videos: refs.filter(isVideoMediaUrl).length,
              },
            );
            onChangeConfig({
              model,
              aspect: next.aspect,
              quality: next.resolution,
              refMode: next.mode,
              duration: next.duration,
            });
          }}
          disabled={disabled}
        />

        {isMotionControl ? (
          <>
            <span className="qiaodoumayi-gen-model-size-divider" aria-hidden="true" />
            <label className="flex items-center gap-1 px-1.5 text-xs">
              {t('canvasNodes.drawing.quality')}
              <select
                aria-label={t('canvasNodes.drawing.motionQuality')}
                value={config.quality}
                disabled={disabled}
                onChange={(event) => onChangeConfig({ quality: event.target.value })}
                className="rounded-md bg-transparent px-1 py-0.5 text-xs outline-none"
              >
                <option>720P</option>
                <option>1080P</option>
              </select>
            </label>
            <label className="flex items-center gap-1 px-1 text-xs cursor-pointer">
              <input
                type="checkbox"
                className="accent-neutral-700 dark:accent-neutral-300"
                checked={config.audio !== false}
                disabled={disabled}
                onChange={(event) => onChangeConfig({ audio: event.target.checked })}
              />
              {t('canvasNodes.drawing.originalAudio')}
            </label>
          </>
        ) : isVideo ? (
          <CanvasUnifiedVideoControls
            generation
            singleOutput={singleOutput}
            config={{ ...config, references: refs, refMode: videoMode, duration }}
            model={selectedModel}
            onChange={onChangeConfig}
            disabled={disabled}
          />
        ) : (
          <CanvasImageParameters
            config={config}
            model={upstreamModalityModelId('image', selectedModel)}
            selection={selectedModel}
            onChange={onChangeConfig}
            disabled={disabled}
            hasReferences={refs.length > 0}
            singleOutput={singleOutput}
          />
        )}
      </div>

      <div className="qiaodoumayi-gen-submit-wrap ml-auto flex shrink-0 items-center gap-1.5">
        {promptTools}
        <button
          type="button"
          aria-label={generateLabel}
          aria-busy={busy || undefined}
          title={recovering ? t('canvasNodes.drawing.checkOptimization') : undefined}
          disabled={disabled || uploading}
          onClick={onGenerate}
          className="qiaodoumayi-gen-submit cursor-pointer"
        >
          {busy ? <Loader2 size={15} className="animate-spin" /> : <ArrowUp size={15} strokeWidth={2.2} />}
        </button>
      </div>
    </div>
  );
}
