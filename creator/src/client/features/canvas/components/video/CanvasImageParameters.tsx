import { useI18n } from '@client/shared/i18n';
import { H3LoraSelector } from '@client/shared/prompt-bar/controls/preferences/H3LoraSelector';
import type { CanvasNode } from '../../model/types';
import { CanvasGenerationChoice, CanvasGenerationCount, CanvasGenerationField, CanvasRatioIcon } from './CanvasGenerationChoices';
import { CanvasGenerationMenu } from './CanvasGenerationPopover';
import { resolveImageModelCapabilities } from './canvasImageSettings';

type DrawingConfig = NonNullable<CanvasNode['drawing']>;

const qualityKeys = {
  low: 'low', medium: 'standard', high: 'high', xhigh: 'ultra', max: 'maximum',
} as const;
const backgroundModes = ['auto', 'preserve', 'transparent'] as const;

export function CanvasImageParameters({ config, model, selection, disabled, hasReferences, singleOutput, onChange }: {
  config: DrawingConfig;
  model: string;
  selection: string;
  disabled: boolean;
  hasReferences: boolean;
  singleOutput: boolean;
  onChange: (patch: Partial<DrawingConfig>) => void;
}) {
  const { t } = useI18n();
  const caps = resolveImageModelCapabilities(model, selection);
  const qualityLabel = (id: keyof typeof qualityKeys) => t(`canvasNodes.generationParameters.${qualityKeys[id]}`);
  const ratioLabel = (ratio: string) => ratio === 'smart' ? t('canvasNodes.video.autoFit') : ratio === 'custom' ? t('canvasNodes.video.custom') : ratio;
  const count = singleOutput ? 1 : config.count || 1;
  const countLabel = (count: number) => t('canvasNodes.generationParameters.imageQuantity', { count });
  const activeResolution = caps.resolutions.find(item => item.id === config.quality);
  const activeQuality = caps.qualities.find(item => item.id === config.generationQuality);
  const custom = config.aspect === 'custom';
  const dimension = config.customWidth || 1024;
  const height = config.customHeight || 1024;
  const summary = [
    custom ? `${dimension}×${height}` : ratioLabel(config.aspect),
    activeQuality && qualityLabel(activeQuality.id),
    activeResolution?.id !== 'custom' && activeResolution?.short,
    caps.supportsLora && config.lora ? `LoRA:${config.lora}` : '',
    countLabel(count),
  ].filter(Boolean).join(' · ');
  const background = config.backgroundMode || 'auto';

  return (
    <CanvasGenerationMenu label={t('canvasNodes.drawing.expandSettings')} type="ratio" width={374} disabled={disabled}
      summary={<><CanvasRatioIcon ratio={config.aspect} /><span className="truncate">{summary}</span></>}>
      {() => <>
        {caps.qualities.length > 0 && (
          <CanvasGenerationField label={t('canvasFields.generationQuality')}>
            <div className="grid grid-cols-3 gap-1.5">
              {[...caps.qualities].reverse().map(({ id }) => (
                <CanvasGenerationChoice key={id} selected={id === config.generationQuality} onClick={() => onChange({ generationQuality: id })}>
                  {qualityLabel(id)}
                </CanvasGenerationChoice>
              ))}
            </div>
          </CanvasGenerationField>
        )}
        {caps.resolutions.length > 0 && (
          <CanvasGenerationField label={t('canvasFields.resolution')}>
            <div className="grid grid-cols-3 gap-1.5">
              {caps.resolutions.map(({ id, short }) => (
                <CanvasGenerationChoice key={id} selected={id === config.quality}
                  onClick={() => onChange({ quality: id, aspect: id === 'custom' ? 'custom' : custom ? '1:1' : config.aspect })}>
                  {id === 'custom' ? t('canvasNodes.video.custom') : short}
                </CanvasGenerationChoice>
              ))}
            </div>
            {custom && (
              <div className="flex flex-wrap gap-x-3 gap-y-1 pt-1 text-xs">
                {([
                  ['customWidth', dimension, t('canvasFields.width')],
                  ['customHeight', height, t('canvasFields.height')],
                ] as const).map(([key, value, label]) => (
                  <label key={key} className="flex items-center gap-2">
                    {label}
                    <input type="number" min={256} max={3840} step={16} value={value}
                      onChange={event => { if (event.target.value) onChange({ [key]: Math.min(3840, Math.max(256, Number(event.target.value))) }); }}
                      className="w-20 rounded-md border border-zinc-200 bg-white px-2 py-1 focus-visible:outline-2 focus-visible:outline-neutral-500 dark:focus-visible:outline-neutral-400 dark:border-white/15 dark:bg-black/25" />
                  </label>
                ))}
              </div>
            )}
          </CanvasGenerationField>
        )}
        <CanvasGenerationField label={t('canvasNodes.threeD.background')}>
          <div className="grid grid-cols-3 gap-1.5">
            {backgroundModes.map(id => (
              <CanvasGenerationChoice key={id} selected={background === id}
                disabled={id === 'preserve' ? !hasReferences && background !== 'preserve' : id === 'transparent' && !caps.supportsBackground}
                title={id === 'preserve' ? t('canvasNodes.generationParameters.preserveHint') : id === 'transparent' && !caps.supportsBackground ? t('canvasNodes.generationParameters.transparentUnavailable') : undefined}
                onClick={() => onChange({ backgroundMode: id })}>
                {t(`canvasNodes.generationParameters.background.${id}`)}
              </CanvasGenerationChoice>
            ))}
          </div>
        </CanvasGenerationField>
        <CanvasGenerationField label={t('canvasNodes.video.aspect')}>
          <div className="grid grid-cols-5 gap-1.5">
            {caps.ratios.map(ratio => (
              <CanvasGenerationChoice key={ratio} selected={ratio === config.aspect} tile
                onClick={() => onChange({ aspect: ratio, ...(ratio === 'custom' ? { quality: 'custom' } : custom ? { quality: 'medium' } : {}) })}>
                <CanvasRatioIcon ratio={ratio} />
                {ratioLabel(ratio)}
              </CanvasGenerationChoice>
            ))}
          </div>
        </CanvasGenerationField>
        <CanvasGenerationCount label={t('canvasNodes.generationParameters.count')} count={count} itemLabel={countLabel} fixed={singleOutput}
          onChange={value => onChange({ count: value })} />
        {caps.supportsLora && (
          <div className="pt-1">
            <H3LoraSelector
              compact
              disabled={disabled}
              lora={config.lora}
              loraScale={config.loraScale ?? 1.0}
              baseUrl={caps.loraBaseUrl}
              onLoraChange={lora => onChange({ lora })}
              onLoraScaleChange={loraScale => onChange({ loraScale })}
            />
          </div>
        )}
      </>}
    </CanvasGenerationMenu>
  );
}
