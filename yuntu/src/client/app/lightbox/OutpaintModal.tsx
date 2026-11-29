import { useId, useState } from 'react';
import { useI18n } from '@client/shared/i18n';
import { ImageOff, Loader2, X } from 'lucide-react';
import { resolveLightboxImageParameters, useCanvasToolConfig } from '@client/shared/hooks/useCanvasToolConfig';
import { useModalDialog } from '@client/shared/hooks/useModalDialog';
import { LightboxGenConfigToolbar } from '@client/shared/modals/LightboxGenConfigToolbar';
import { imageOutputTier } from '@shared/domain/media/imageCapabilities';
import { useLightboxEditImage } from './LightboxMediaPanel';

interface OutpaintModalProps {
  onClose: () => void;
  imageUrl: string;
  onSubmitOutpaint: (params: {
    aspectRatio: string;
    widthScale: number;
    heightScale: number;
    prompt: string;
    model: string;
    quality: string;
  }) => void | boolean;
}

function aspectValue(ratio: string) {
  const [width, height] = ratio.split(':').map(Number);
  return width / height;
}

export function OutpaintModal({ onClose, imageUrl, onSubmitOutpaint }: OutpaintModalProps) {
  const { t, locale } = useI18n();
  const titleId = useId();
  const dialogRef = useModalDialog(true, onClose, { initialFocusSelector: '[data-lightbox-close]' });
  const [requestedRatio, setRequestedRatio] = useState('original');
  const [scale, setScale] = useState(1.5);
  const [prompt, setPrompt] = useState('');
  const image = useLightboxEditImage(imageUrl);
  const config = useCanvasToolConfig();

  const { ratios } = resolveLightboxImageParameters(config.selectedModelId, config.selectedAspectId, config.selectedQuality);
  const explicitRatios = ratios.filter(option => option.id !== 'smart');
  const originalAspect = image.size ? image.size.width / image.size.height : 1;
  const distance = (id: string) => Math.abs(Math.log(aspectValue(id) / originalAspect));
  const closestRatio = explicitRatios.reduce<(typeof explicitRatios)[number] | undefined>((closest, option) => {
    return !closest || distance(option.id) < distance(closest.id) ? option : closest;
  }, undefined);
  const originalOutput = closestRatio && Math.abs(aspectValue(closestRatio.id) / originalAspect - 1) < 0.005
    ? closestRatio.id : ratios.find(option => option.id === 'smart')?.id;
  const originalAllowed = Boolean(originalOutput || !config.selectedModelId || !image.size);
  const fallbackRatio = originalAllowed ? 'original' : closestRatio?.id || 'original';
  const selectedRatio = requestedRatio === 'original'
    ? fallbackRatio
    : explicitRatios.some(option => option.id === requestedRatio) ? requestedRatio : fallbackRatio;
  const isOriginal = selectedRatio === 'original';
  const targetAspect = isOriginal ? originalAspect : aspectValue(selectedRatio);
  const aspectChange = targetAspect / originalAspect;
  const expansion = isOriginal ? scale : Math.max(1.2, aspectChange, 1 / aspectChange);
  const widthScale = expansion * Math.min(1, aspectChange);
  const heightScale = expansion * Math.min(1, 1 / aspectChange);
  const canSubmit = Boolean(image.size && config.selectedModelId && (!isOriginal || originalOutput));

  const handleSubmit = () => {
    if (!canSubmit) return;
    const submitted = onSubmitOutpaint({
      aspectRatio: isOriginal ? originalOutput || 'smart' : selectedRatio,
      widthScale,
      heightScale,
      prompt: prompt.trim(),
      model: config.selectedModelId,
      quality: imageOutputTier(config.selectedQuality),
    });
    if (submitted !== false) onClose();
  };

  return (
    <div
      className="fixed inset-0 z-[100] flex items-center justify-center bg-black/65 p-3 sm:p-6 select-none animate-fade-in"
      onClick={(event) => { event.stopPropagation(); onClose(); }}
    >
      <div
        ref={dialogRef} role="dialog" aria-modal="true" aria-labelledby={titleId} tabIndex={-1}
        className="relative flex w-full max-w-[860px] max-h-[calc(100dvh-1.5rem)] sm:max-h-[calc(100dvh-3rem)] flex-col gap-3 overflow-y-auto rounded-3xl border border-slate-200 bg-white p-4 text-slate-900 shadow-2xl sm:gap-4 sm:p-6 dark:border-white/10 dark:bg-[#1B1B1E] dark:text-slate-100"
        onClick={(event) => event.stopPropagation()}
      >
        <header className="flex shrink-0 items-center justify-between border-b border-slate-200 pb-3 dark:border-white/10">
          <h3 id={titleId} className="text-[17px] font-bold">{t('mediaPreview.outpaint')}</h3>
          <button type="button" data-lightbox-close aria-label={t('common.close')} title={t('resultTools.closeEsc')} onClick={onClose}
            className="rounded-lg p-1.5 text-slate-500 hover:bg-slate-100 hover:text-slate-800 dark:text-slate-400 dark:hover:bg-white/10 dark:hover:text-white">
            <X className="size-5" />
          </button>
        </header>

        <div className="grid h-[clamp(12rem,46dvh,30rem)] shrink-0 place-items-center rounded-2xl border border-slate-200 bg-slate-50 dark:border-white/10 dark:bg-[#151518] [container-type:size]">
          {image.src && (
            <div
              className="relative col-start-1 row-start-1 grid place-items-center overflow-hidden rounded-sm shadow-lg ring-1 ring-slate-900/30 dark:ring-white/45 [--checker:#d9dee7] dark:[--checker:#35353d] [background:repeating-conic-gradient(var(--checker)_0%_25%,transparent_0%_50%)_0_0/16px_16px]"
              style={{ width: `min(100cqw - 2rem, (100cqh - 2rem) * ${targetAspect})`, aspectRatio: targetAspect }}
              role="group" aria-label={t('resultTools.outpaint.frame')}
            >
              <img
                {...image.imageProps}
                alt={t('resultTools.outpaint.source')}
                className={`absolute left-1/2 top-1/2 -translate-x-1/2 -translate-y-1/2 object-contain ${image.size ? '' : 'opacity-0'}`}
                style={{ width: `${100 / widthScale}%`, height: `${100 / heightScale}%` }}
              />
            </div>
          )}
          {!image.size && (
            <div role="status" className="col-start-1 row-start-1 z-10 flex items-center gap-2 text-sm text-slate-600 dark:text-slate-300">
              {image.src ? <Loader2 className="size-5 animate-spin" /> : <ImageOff className="size-5" />}
              {t(image.src ? 'resultTools.loadSource' : 'resultTools.imageFailed')}
            </div>
          )}
        </div>

        <div className="flex shrink-0 flex-wrap items-center justify-between gap-2">
          <label className="flex items-center gap-2 text-sm font-medium">
            {t('resultTools.outpaint.ratio')}
            <select value={selectedRatio} onChange={event => setRequestedRatio(event.target.value)}
              className="rounded-lg border border-slate-200 bg-slate-50 px-2 py-1.5 dark:border-white/15 dark:bg-zinc-800">
              <option value="original" disabled={!originalAllowed}>{t('resultTools.outpaint.original')}</option>
              {explicitRatios.map(option => <option key={option.id} value={option.id}>{option.label}</option>)}
            </select>
          </label>
          {isOriginal && (
            <div role="group" aria-label={t('resultTools.outpaint.scale')} className="flex gap-1 rounded-xl bg-slate-100 p-1 dark:bg-white/8">
              {[1.5, 2, 3].map(value => (
                <button key={value} type="button" aria-pressed={scale === value} onClick={() => setScale(value)}
                  className={`rounded-lg px-3 py-1 text-xs font-semibold ${scale === value
                    ? 'bg-blue-100 text-blue-800 dark:bg-blue-500/25 dark:text-blue-100'
                    : 'text-slate-600 hover:bg-slate-200 dark:text-slate-300 dark:hover:bg-white/10'}`}>
                  {value}×
                </button>
              ))}
            </div>
          )}
          {image.size && !isOriginal && (
            <span className="text-xs tabular-nums text-slate-600 dark:text-slate-300">
              {t('resultTools.outpaint.scales', {
                width: widthScale.toLocaleString(locale, { minimumFractionDigits: 2, maximumFractionDigits: 2 }),
                height: heightScale.toLocaleString(locale, { minimumFractionDigits: 2, maximumFractionDigits: 2 }),
              })}
            </span>
          )}
          {!originalAllowed && <p className="basis-full text-xs text-slate-600 dark:text-slate-300">{t('resultTools.outpaint.unsupported')}</p>}
        </div>

        <form className="flex shrink-0 flex-wrap items-center gap-2" onSubmit={event => { event.preventDefault(); handleSubmit(); }}>
          <input
            type="text" aria-label={t('resultTools.outpaint.prompt')} placeholder={t('resultTools.outpaint.placeholder')}
            value={prompt} onChange={event => setPrompt(event.target.value)}
            className="min-w-0 flex-1 basis-full rounded-lg bg-slate-100 px-3 py-2 text-sm placeholder:text-slate-500 focus-visible:outline-2 focus-visible:outline-blue-500 sm:basis-48 dark:bg-white/5 dark:placeholder:text-slate-400"
          />
          <LightboxGenConfigToolbar
            availableImageModels={config.availableImageModels}
            selectedModelId={config.selectedModelId}
            onSelectModel={config.handleSelectModel}
            selectedQuality={config.selectedQuality}
            onSelectQuality={config.handleSelectQuality}
            selectedAspectId={selectedRatio}
            onSelectAspect={setRequestedRatio}
            hideAspect
          />
          <button type="submit" disabled={!canSubmit}
            className="ml-auto shrink-0 rounded-xl bg-slate-900 px-5 py-2 text-sm font-semibold text-white hover:bg-black disabled:cursor-not-allowed disabled:opacity-50 dark:bg-white dark:text-slate-900 dark:hover:bg-slate-200">
            {t('resultTools.generate')}
          </button>
        </form>
      </div>
    </div>
  );
}
