import { useI18n } from '@client/shared/i18n';
import { FilePenLine, Loader2, SlidersHorizontal } from 'lucide-react';
import { isSeedance, isSeedance25 } from '@shared/domain/media/videoCapabilities';
import type { VideoPromptOptimization } from '@client/shared/agent/videoPromptOptimizer';
import { VideoPromptOptimizationDetails } from './StudioStoryboardDialog';
import { CanvasGenerationMenu } from './CanvasGenerationPopover';

function CanvasVideoPromptGuide({ model, mode }: { model: string; mode: string }) {
  const { t } = useI18n();
  const workflow =
    mode === 'edit'
      ? '说明要编辑哪个视频、修改哪些元素，以及哪些内容必须保留。'
      : mode === 'extend'
        ? '说明要延长哪个视频，接着写后续动作、镜头和声音；避免重新描述整段剧情。'
        : mode === 'first_frame' || mode === 'first_last_frame'
          ? '图片决定起始或结束画面，文字重点描述中间发生的动作、变化和运镜。'
          : '先写主体、场景与动作，再补镜头、风格和声音；每个参考素材明确说明用途。';
  const timing = isSeedance25(model)
    ? '多镜头可用 0–5 秒、5–10 秒等整数时间段；安排要与所选总时长一致。'
    : isSeedance(model)
      ? '多镜头按“镜头一、镜头二”描述先后关系，不依赖精确秒点控制。'
      : '一个镜头聚焦一个主要动作，避免同时给出相互矛盾的运镜要求。';
  return (
    <details className="mt-2 text-[11px] leading-relaxed text-zinc-500 dark:text-zinc-400">
      <summary className="w-fit cursor-pointer select-none text-zinc-400 hover:text-zinc-700 dark:hover:text-zinc-200">
        {t('canvasNodes.optimizer.guide')}
      </summary>
      <div className="mt-1.5 space-y-1 rounded-lg bg-zinc-100 p-2.5 dark:bg-white/[0.05]">
        <p>{workflow}</p>
        <p>{timing}</p>
        <p>{t('canvasNodes.drawing.referenceHint')}</p>
      </div>
    </details>
  );
}

export function CanvasVideoPromptTools({
  model, mode, disabled, recovering, optimizing, onCancel, onOptimize, skillName, automatic, onAutomaticChange, value, result, historical,
}: {
  model: string;
  mode: string;
  disabled: boolean;
  recovering: boolean;
  optimizing: boolean;
  onCancel: () => void;
  onOptimize?: () => void;
  skillName?: string;
  automatic?: boolean;
  onAutomaticChange: (enabled: boolean) => void;
  value?: VideoPromptOptimization;
  result: boolean;
  historical: boolean;
}) {
  const { t } = useI18n();
  const label = t(recovering ? 'canvasNodes.drawing.checkOptimization' : 'canvasNodes.drawing.modelOptimizer');
  const title = recovering ? label : [t('canvasNodes.generationParameters.promptOptimization'), skillName].filter(Boolean).join(' · ');
  return <>
    {optimizing ? (
      <button type="button" onClick={onCancel} aria-label={t('canvasNodes.drawing.cancelOptimize')}
        title={t('canvasNodes.drawing.cancelOptimize')}
        className="grid size-7 shrink-0 place-items-center rounded-lg text-neutral-700 hover:bg-neutral-100 focus-visible:outline-2 focus-visible:outline-neutral-500 dark:focus-visible:outline-neutral-400 dark:text-neutral-200 dark:hover:bg-white/10">
        <Loader2 size={15} aria-hidden="true" className="animate-spin" />
      </button>
    ) : onOptimize && (
      <button type="button" onClick={onOptimize} aria-label={label} title={title} disabled={disabled}
        className="grid size-7 shrink-0 place-items-center rounded-lg bg-neutral-100 text-neutral-700 hover:bg-neutral-200 focus-visible:outline-2 focus-visible:outline-neutral-500 dark:focus-visible:outline-neutral-400 disabled:opacity-50 dark:bg-white/10 dark:text-neutral-200 dark:hover:bg-white/15">
        <FilePenLine size={15} aria-hidden="true" />
      </button>
    )}
    <CanvasGenerationMenu label={t('canvasNodes.generationParameters.optimizationSettings')} type="optimization-settings" width={320}
      summary={<SlidersHorizontal size={14} aria-hidden="true" />} iconOnly>
      {() => <>
        {automatic !== undefined && (
          <label className="flex items-center justify-between gap-2 text-xs font-medium text-zinc-700 dark:text-zinc-200">
            {t('canvasNodes.generationParameters.automaticOptimization')}
            <input type="checkbox" checked={automatic} disabled={disabled} onChange={event => onAutomaticChange(event.target.checked)}
              className="size-4 accent-neutral-700 focus-visible:outline-2 focus-visible:outline-neutral-500 dark:focus-visible:outline-neutral-400 dark:accent-neutral-300" />
          </label>
        )}
        <VideoPromptOptimizationDetails result={result} historical={historical} value={value} />
        <CanvasVideoPromptGuide model={model} mode={mode} />
      </>}
    </CanvasGenerationMenu>
  </>;
}
