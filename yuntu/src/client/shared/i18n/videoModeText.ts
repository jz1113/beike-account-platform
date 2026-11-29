import type { VideoModeOption, videoInputIssue } from '@shared/domain/media/videoCapabilities';
import { veoExtensionKind } from '@shared/domain/media/veoChannels';
import type { ServiceMessage } from './serviceError';
import type { Translator } from './types';

export function videoModeText({ id, hint }: VideoModeOption, t: Translator) {
  const label = hint === 'veoLastFrame' ? hint : id;
  return { id, label: t(`videoSettings.modes.${label}`), desc: t(`videoSettings.hints.${hint ?? id}`) };
}

export function videoExtensionText(model: string, mode: string, baseUrl: string | undefined, t: Translator) {
  const extension = veoExtensionKind(model, mode, baseUrl);
  return extension ? t(`videoSettings.hints.${extension}`) : undefined;
}

export function videoInputMessage(issue: NonNullable<ReturnType<typeof videoInputIssue>>): ServiceMessage {
  const key = `videoSettings.validation.${issue.key}` as const;
  return issue.params ? { key, params: issue.params } : { key };
}
