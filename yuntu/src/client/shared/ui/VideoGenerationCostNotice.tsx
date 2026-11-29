import { isMetasoH3 } from '@shared/domain/media/videoChannels';
import { useI18n } from '@client/shared/i18n';

interface Props {
  model: string;
  baseUrl?: string;
  duration: number;
  contextIrEnabled?: boolean;
  className?: string;
}

export function VideoGenerationCostNotice({ model, baseUrl, duration, contextIrEnabled = true, className }: Props) {
  const { t } = useI18n();
  if (!isMetasoH3(model, baseUrl)) return null;
  return (
    <p role="note" className={className || 'text-xs leading-relaxed text-slate-500 dark:text-slate-400'}>
      {duration > 15
        ? t('videoSettings.costOver', { duration })
        : t('videoSettings.costLimit')}
      {' '}{t(contextIrEnabled ? 'videoSettings.costIrOn' : 'videoSettings.costIrOff')}
    </p>
  );
}
