import { useI18n } from '@client/shared/i18n';
import { LocalizedServiceError, formatServiceError } from '@client/shared/i18n/serviceError';
import { buildImageEditTask, type ImageEditRequest, type MarkerPoint } from './smartEditTypes';
import { useState, useRef, useCallback } from 'react';
import { useAppStore } from '@client/store';
import type { GenerationTask } from '@client/store/appStoreTypes';
import { currentBatchSettings } from '@client/store/agentBatchAdapter';

export type ImageEditAction = 'multi_angle' | 'smart_edit' | 'outpaint';

export function useLightboxEditActions(
  previewTask: GenerationTask | null,
  isVideo: boolean,
  showToast: (message: string) => void,
) {
  const { t } = useI18n();
  const [isMultiAngleOpen, setIsMultiAngleOpen] = useState(false);
  const [isSmartEditOpen, setIsSmartEditOpen] = useState(false);
  const [isOutpaintOpen, setIsOutpaintOpen] = useState(false);
  const submitting = useRef(false);
  const handleToolAction = useCallback(
    (actionKey: ImageEditAction) => {
      if (isVideo) {
        showToast(t('resultTools.imagesOnly'));
        return;
      }
      if (actionKey === 'multi_angle') setIsMultiAngleOpen(true);
      else if (actionKey === 'smart_edit') setIsSmartEditOpen(true);
      else if (actionKey === 'outpaint') setIsOutpaintOpen(true);
    },
    [isVideo, showToast, t],
  );

  const submit = useCallback(
    (request: Omit<ImageEditRequest, 'source' | 'originalPrompt'>) => {
      if (submitting.current) return false;
      submitting.current = true;
      try {
        const state = useAppStore.getState();
        if (!state.generationHistoryReady) throw new LocalizedServiceError({ key: 'resultTools.restoring' });
        const task = buildImageEditTask(
          { ...request, source: previewTask?.resultUrl || '', originalPrompt: previewTask?.prompt },
          currentBatchSettings(),
        );
        state.addGenerationTask(task, false);
        setIsMultiAngleOpen(false);
        setIsSmartEditOpen(false);
        setIsOutpaintOpen(false);
        state.setPreviewTask(null);
        state.setCurrentView('generate');
        showToast(t('resultTools.submitted'));
        return true;
      } catch (error) {
        showToast(formatServiceError(error, t, 'resultTools.submitFailed'));
        submitting.current = false;
        return false;
      }
    },
    [previewTask, showToast, t],
  );
  // A new source represents a new explicit edit operation.
  const sourceId = useRef(previewTask?.id);
  if (sourceId.current !== previewTask?.id) {
    sourceId.current = previewTask?.id;
    submitting.current = false;
  }

  const handleSubmitNovelView = useCallback(
    (params: { azimuth: number; elevation: number; angleName: string; model?: string; quality?: string; aspectRatio?: string }) => {
      const state = useAppStore.getState();
      return submit({ ...params, kind: 'multi_angle', model: params.model || state.quickModel, quality: params.quality || state.quickQuality });
    },
    [submit],
  );
  const handleSubmitSmartEdit = useCallback(
    (params: { markers: MarkerPoint[]; prompt: string; model: string; quality: string; aspectRatio?: string }) => {
      return submit({ ...params, kind: 'smart_edit' });
    },
    [submit],
  );
  const handleSubmitOutpaint = useCallback(
    (params: { aspectRatio: string; widthScale: number; heightScale: number; prompt: string; model: string; quality: string }) =>
      submit({ ...params, kind: 'outpaint' }),
    [submit],
  );
  return {
    isMultiAngleOpen,
    setIsMultiAngleOpen,
    isSmartEditOpen,
    setIsSmartEditOpen,
    isOutpaintOpen,
    setIsOutpaintOpen,
    handleToolAction,
    handleSubmitNovelView,
    handleSubmitSmartEdit,
    handleSubmitOutpaint,
  };
}
