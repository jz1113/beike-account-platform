import type { ComponentProps } from 'react';
import { useAppStore } from '@client/store';
import { useI18n } from '@client/shared/i18n';
import AIGeneratingCard from '@client/shared/ui/AIGeneratingCard';
import { findCanvasGenerationTask } from '../application/canvasTaskState';

type Props = Omit<ComponentProps<typeof AIGeneratingCard>, 'task'> & { taskKey: string };

export function CanvasGenerationPreview({ taskKey, statusText, ...props }: Props) {
  const { t } = useI18n();
  const task = useAppStore(state => findCanvasGenerationTask(state, taskKey));

  if (task?.routeQueryBlock) {
    return <AIGeneratingCard {...props} statusText={t('canvasMedia.history.restoreRoute')} />;
  }
  return <AIGeneratingCard {...props} task={task} statusText={statusText} />;
}
