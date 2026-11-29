import { useEffect, useRef, type ChangeEvent } from 'react';
import { useShallow } from 'zustand/react/shallow';
import { getVideoModelById } from '@shared/domain/media/video';
import { resolveVideoParameters } from '@shared/domain/media/videoCapabilities';
import { upstreamModalityModelId } from '@client/shared/models/modalityPreferences';
import { isVideoMediaUrl } from '@client/shared/media/mediaHelper';
import { readFileAsDataUrl } from '@client/shared/api/mediaUpload';
import { getGatewayClientBaseUrl } from '@client/shared/api/gatewayClient';
import { usePromptBarBindings } from '../PromptBarProvider';

interface UsePromptBarVideoFramesOptions {
  setQuickVideoFirstFrame: (frame: string | null) => void;
  setQuickVideoLastFrame: (frame: string | null) => void;
  addQuickVideoMultiFrame: (frame: string) => void;
}

export function usePromptBarVideoFrames({
  setQuickVideoFirstFrame,
  setQuickVideoLastFrame,
  addQuickVideoMultiFrame,
}: UsePromptBarVideoFramesOptions) {
  const promptBar = usePromptBarBindings();
  const firstFrameInputRef = useRef<HTMLInputElement>(null);
  const lastFrameInputRef = useRef<HTMLInputElement>(null);
  const multiFrameInputRef = useRef<HTMLInputElement>(null);
  const latestRead = useRef({ first: 0, last: 0 });

  const uploadFrames = (event: ChangeEvent<HTMLInputElement>, apply: (url: string) => void, slot?: keyof typeof latestRead.current) => {
    const files = Array.from(event.target.files ?? []);
    event.target.value = '';
    if (!files.length) return;
    const draft = promptBar.readState();
    const version = slot && ++latestRead.current[slot];
    void draft.readPromptAttachments(async (isCurrent) => {
      const results = await Promise.allSettled(files.map(readFileAsDataUrl));
      if (!isCurrent() || (slot && latestRead.current[slot] !== version)) return;
      const errors: string[] = [];
      results.forEach((result, index) => {
        if (result.status === 'fulfilled') apply(result.value);
        else errors.push(`${files[index].name}：无法读取参考帧，请重新选择图片`);
      });
      draft.reportPromptAttachmentErrors(errors);
    }).catch(() => draft.reportPromptAttachmentErrors(['无法读取参考帧，请重新选择图片']));
  };

  return {
    firstFrameInputRef,
    lastFrameInputRef,
    multiFrameInputRef,
    handleUploadFirstFrame: (event: ChangeEvent<HTMLInputElement>) => uploadFrames(event, setQuickVideoFirstFrame, 'first'),
    handleUploadLastFrame: (event: ChangeEvent<HTMLInputElement>) => uploadFrames(event, setQuickVideoLastFrame, 'last'),
    handleUploadMultiFrame: (event: ChangeEvent<HTMLInputElement>) => uploadFrames(event, addQuickVideoMultiFrame),
  };
}

/** Keep persisted controls valid when changing model, workflow, or output quality. */
export function useVideoParameterConstraints(effectiveMode: string, references: string[]) {
  const promptBar = usePromptBarBindings();
  const videoCount = references.filter(isVideoMediaUrl).length;
  const imageCount = references.length - videoCount;
  const state = promptBar.useSelection(useShallow(s => ({
    mode: s.quickGenMode, model: s.quickVideoModel, refMode: s.quickVideoRefMode,
    resolution: s.quickVideoResolution, aspect: s.quickVideoAspectId, duration: s.quickVideoDuration,
  })));
  const baseUrl = getGatewayClientBaseUrl(state.model);
  useEffect(() => {
    if (state.mode !== 'video') return;
    const modelId = upstreamModalityModelId('video', state.model);
    const profile = getVideoModelById(modelId, baseUrl);
    if (!profile) return;
    const store = promptBar.readState();
    const { mode } = resolveVideoParameters(modelId, { mode: state.refMode }, baseUrl, { images: imageCount, videos: videoCount });
    const { resolution, aspect, duration } = resolveVideoParameters(
      modelId, { ...state, mode: effectiveMode }, baseUrl, { images: imageCount, videos: videoCount },
    );
    if (store.quickVideoRefMode !== mode) {
      if (store.quickVideoRefMode === 'multi_frame') {
        const references = [...new Set([...store.quickVideoMultiFrames, ...store.quickRefImages])];
        promptBar.patchDraft({
          quickVideoRefMode: mode,
          quickRefImages: references,
          quickRefImage: references[0] ?? null,
          quickVideoMultiFrames: [],
        });
      } else {
        store.setQuickVideoRefMode(mode);
      }
    }
    if (state.resolution !== resolution) store.setQuickVideoResolution(resolution);
    if (state.aspect !== aspect) store.setQuickVideoAspectId(aspect);
    if (state.duration !== duration) store.setQuickVideoDuration(duration);
  }, [state, baseUrl, effectiveMode, imageCount, videoCount, promptBar]);
}
