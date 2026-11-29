import { EXTENDED_IMAGE_RATIO_ITEMS, IMAGE_RATIO_ITEMS } from '../../promptBarConstants';
import { t as translate, useI18n, type TranslationKey, type Translator } from '@client/shared/i18n';
import type { ImageInferenceStrength, ImageQualityTier, ImageResolutionOption } from '../../promptBarPreferencesTypes';
import { resolveImageInferenceStrength, type ImageCapability } from '@shared/domain/media/imageCapabilities';
import { AspectRatioCardGroup } from './AspectRatioCardGroup';
export { imageOutputResolution as imageResolutionLabel, imageOutputTier as qualityForResolution } from '@shared/domain/media/imageCapabilities';

const ASPECT_OPTIONS = IMAGE_RATIO_ITEMS.map((item) => ({ id: item.id, label: item.label }));

const RESOLUTIONS: ImageResolutionOption[] = ['1K', '2K', '4K'];

const QUALITIES: { id: ImageQualityTier; label: string }[] = [
  { id: 'low', label: 'Low' },
  { id: 'medium', label: 'Medium' },
  { id: 'high', label: 'High' },
  { id: 'xhigh', label: 'XHigh' },
  { id: 'max', label: 'Max' },
];

const REWRITE_STRENGTHS: { id: ImageInferenceStrength; label: TranslationKey; desc: TranslationKey }[] = [
  { id: 'low', label: 'promptBar.imageSettings.rewriteOff', desc: 'promptBar.imageSettings.rewriteOffHint' },
  { id: 'medium', label: 'promptBar.imageSettings.rewriteOn', desc: 'promptBar.imageSettings.rewriteOnHint' },
  { id: 'high', label: 'promptBar.imageSettings.rewriteReason', desc: 'promptBar.imageSettings.rewriteReasonHint' },
];

const THINKING_STRENGTHS = [
  { id: 'low', label: 'common.off', desc: 'promptBar.imageSettings.reasonOffHint' },
  { id: 'high', label: 'canvasNodes.video.enabled', desc: 'promptBar.imageSettings.reasonOnHint' },
] as const;

interface Props {
  aspect: string;
  resolution: ImageResolutionOption;
  strength: ImageInferenceStrength;
  quality: ImageQualityTier;
  allowedResolutions?: ImageResolutionOption[];
  allowedQualities?: ImageQualityTier[];
  allowedAspectRatios?: string[];
  rewrite?: ImageCapability['rewrite'];
  strengthMode?: 'quality' | 'prompt-extend' | 'none';
  compact?: boolean;
  onAspect: (aspect: string) => void;
  onResolution: (resolution: ImageResolutionOption) => void;
  onStrength: (strength: ImageInferenceStrength) => void;
  onQuality: (quality: ImageQualityTier) => void;
}

function choiceClass(selected: boolean) {
  return `flex-1 py-1.5 px-2 rounded-xl text-xs font-semibold transition-all cursor-pointer ${
    selected
      ? 'bg-white dark:bg-white/15 text-slate-950 dark:text-white shadow-xs'
      : 'text-slate-600 dark:text-slate-300 hover:text-slate-900 dark:hover:text-white'
  }`;
}

export function PromptBarImageTab({
  aspect,
  resolution,
  strength,
  quality,
  allowedResolutions,
  allowedQualities,
  allowedAspectRatios,
  strengthMode = 'none',
  rewrite,
  compact = false,
  onAspect,
  onResolution,
  onStrength,
  onQuality,
}: Props) {
  const { t } = useI18n();
  const extraAspectOptions = EXTENDED_IMAGE_RATIO_ITEMS.filter(
    (item) => allowedAspectRatios?.includes(item.id),
  );
  const aspects = ASPECT_OPTIONS.filter(item => !allowedAspectRatios || allowedAspectRatios.includes(item.id))
    .map(item => item.id === 'smart' ? { ...item, label: t('videoSettings.smart') } : item);
  const rewriteOptions = rewrite === 'thinking' ? THINKING_STRENGTHS
    : rewrite === 'toggle' ? REWRITE_STRENGTHS.slice(0, 2) : REWRITE_STRENGTHS;
  const rewriteActive = resolveImageInferenceStrength(strength, { strength: strengthMode, rewrite });
  const rewriteDescription = rewriteOptions.find(item => item.id === rewriteActive)?.desc;
  const visibleQualities = allowedQualities
    ? QUALITIES.filter(item => allowedQualities.includes(item.id))
    : QUALITIES.slice(0, 3);
  const activeQuality = visibleQualities.some(item => item.id === quality) ? quality : visibleQualities.at(-1)?.id;
  const qualityDescription = activeQuality ? t(`promptBar.imageSettings.${activeQuality}`) : undefined;
  const showResolution = (allowedResolutions ?? RESOLUTIONS).length > 1;

  const resolutionBlock = showResolution ? (
    <div className="space-y-1.5">
      <div className="text-xs font-medium text-slate-500 dark:text-slate-400">{t(strengthMode === 'prompt-extend' ? 'promptBar.imageSettings.outputSize' : 'canvasFields.resolution')}</div>
      <div className="flex gap-1 p-1 bg-slate-100/80 dark:bg-white/5 rounded-2xl">
        {(allowedResolutions ?? RESOLUTIONS).map((item) => (
            <button key={item} type="button" aria-pressed={resolution === item} onClick={() => onResolution(item)} className={choiceClass(resolution === item)}>
              {item}
            </button>
        ))}
      </div>
    </div>
  ) : null;

  const qualityBlock = strengthMode === 'quality' && visibleQualities.length > 1 ? (
    <div className="space-y-1.5">
      <div className="text-xs font-medium text-slate-500 dark:text-slate-400">{t('promptBar.imageSettings.quality')}</div>
      <div className="flex gap-1 p-1 bg-slate-100/80 dark:bg-white/5 rounded-2xl">
        {visibleQualities.map((item) => (
          <button key={item.id} type="button" aria-pressed={activeQuality === item.id} title={t(`promptBar.imageSettings.${item.id}`)} onClick={() => onQuality(item.id)} className={choiceClass(activeQuality === item.id)}>
            {item.label}
          </button>
        ))}
      </div>
      {!compact && <p className="px-1 text-[11px] leading-relaxed text-slate-400 dark:text-slate-500">{qualityDescription}</p>}
    </div>
  ) : null;

  const rewriteBlock = strengthMode === 'prompt-extend' ? (
    <div className="space-y-1.5">
      <div className="text-xs font-medium text-slate-500 dark:text-slate-400">{t(rewrite === 'thinking' ? 'promptBar.imageSettings.think' : 'promptBar.imageSettings.rewrite')}</div>
      <div className="flex gap-1 p-1 bg-slate-100/80 dark:bg-white/5 rounded-2xl">
        {rewriteOptions.map((item) => (
          <button key={item.id} type="button" aria-pressed={rewriteActive === item.id} title={t(item.desc)} onClick={() => onStrength(item.id)} className={choiceClass(rewriteActive === item.id)}>
            {t(item.label)}
          </button>
        ))}
      </div>
      {!compact && rewriteDescription && <p className="px-1 text-[11px] leading-relaxed text-slate-400 dark:text-slate-500">{t(rewriteDescription)}</p>}
    </div>
  ) : null;

  return (
    <div className={compact ? 'space-y-3' : 'space-y-4'}>
      {aspects.length + extraAspectOptions.length > 1 && <div className="space-y-1.5">
        <div className="text-xs font-medium text-slate-500 dark:text-slate-400">{t('videoSettings.aspect')}</div>
        {aspects.length > 0 && <AspectRatioCardGroup value={aspect} onChange={onAspect} options={aspects} />}
        {extraAspectOptions.length > 0 && (
          <div className="flex gap-1 p-1 bg-slate-100/80 dark:bg-white/5 rounded-2xl">
            {extraAspectOptions.map((item) => (
              <button
                key={item.id}
                type="button"
                aria-pressed={aspect === item.id}
                onClick={() => onAspect(item.id)}
                className={choiceClass(aspect === item.id)}
              >
                {item.label}
              </button>
            ))}
          </div>
        )}
      </div>}

      {compact && resolutionBlock && (qualityBlock || rewriteBlock) ? (
        <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
          {resolutionBlock}
          {qualityBlock}
          {rewriteBlock}
        </div>
      ) : (
        <>
          {resolutionBlock}
          {qualityBlock}
          {rewriteBlock}
        </>
      )}
    </div>
  );
}

export function imageQualityLabel(quality: string): string {
  return QUALITIES.find((item) => item.id === quality)?.label || 'High';
}

export function promptRewriteStrengthLabel(strength: ImageInferenceStrength, rewrite?: ImageCapability['rewrite'], t: Translator = translate): string {
  if (rewrite === 'thinking') return t(strength === 'low' ? 'promptBar.imageSettings.reasonOff' : 'promptBar.imageSettings.reasonOn');
  if (strength === 'low') return t('promptBar.imageSettings.rewriteOff');
  if (rewrite === 'toggle' || strength === 'medium') return t('promptBar.imageSettings.rewriteOn');
  return t('promptBar.imageSettings.rewriteReason');
}
