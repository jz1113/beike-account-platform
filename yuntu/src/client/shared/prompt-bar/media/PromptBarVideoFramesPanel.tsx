import type { RefObject } from 'react';
import { useI18n } from '@client/shared/i18n';
import { ArrowLeftRight } from 'lucide-react';
import type { RefMediaKind } from '@client/shared/api/mediaUpload';
import type { QuickGenMode } from '@shared/domain/media/depthVideo';
import type { SubjectItem } from '@client/shared/prompt-bar/promptBarConstants';
import { PromptBarAddRefCard, PromptBarEmptyRefCard, PromptBarRefPreviewCard } from './PromptBarRefImageStack';

export interface RefMediaLightboxState {
  items: string[];
  currentIndex: number;
}

export interface PromptBarRefMediaPanelProps {
  layout?: 'sidebar' | 'strip';
  quickGenMode: QuickGenMode;
  quickVideoRefMode: string;
  quickVideoFirstFrame: string | null;
  quickVideoLastFrame: string | null;
  quickVideoMultiFrames: string[];
  quickRefImages: string[];
  isExpandedRefImages: boolean;
  setIsExpandedRefImages: (v: boolean) => void;
  setQuickVideoFirstFrame: (v: string | null) => void;
  setQuickVideoLastFrame: (v: string | null) => void;
  swapVideoFirstLastFrames: () => void;
  removeQuickVideoMultiFrame: (idx: number) => void;
  removeQuickRefImage: (idx: number) => void;
  onUploadClick: () => void;
  onFirstFrameClick: () => void;
  onLastFrameClick: () => void;
  onMultiFrameClick: () => void;
  refImagesContainerRef: RefObject<HTMLDivElement | null>;
  onMouseEnterRefImages: () => void;
  onMouseLeaveRefImages: () => void;
  resolveMediaFile?: (url: string) => File | undefined;
  resolveMediaKind?: (url: string) => RefMediaKind | undefined;
  animateVideo?: boolean;
  allSubjects?: SubjectItem[];
  onSelectSubject?: (subject: SubjectItem) => void;
  onClearAll?: () => void;
}

type PromptBarVideoFramesPanelProps = Pick<PromptBarRefMediaPanelProps,
  | 'quickGenMode'
  | 'quickVideoRefMode'
  | 'quickVideoFirstFrame'
  | 'quickVideoLastFrame'
  | 'quickVideoMultiFrames'
  | 'setQuickVideoFirstFrame'
  | 'setQuickVideoLastFrame'
  | 'swapVideoFirstLastFrames'
  | 'removeQuickVideoMultiFrame'
  | 'onFirstFrameClick'
  | 'onLastFrameClick'
  | 'onMultiFrameClick'
> & {
  setLightboxState: (state: RefMediaLightboxState) => void;
};

export function PromptBarVideoFramesPanel({
  setLightboxState,
  quickGenMode,
  quickVideoRefMode,
  quickVideoFirstFrame,
  quickVideoLastFrame,
  quickVideoMultiFrames,
  setQuickVideoFirstFrame,
  setQuickVideoLastFrame,
  swapVideoFirstLastFrames,
  removeQuickVideoMultiFrame,
  onFirstFrameClick,
  onLastFrameClick,
  onMultiFrameClick,
}: PromptBarVideoFramesPanelProps) {
  const { t } = useI18n();
  if (quickGenMode !== 'video') return null;

  if (quickVideoRefMode === 'first_last_frame') {
    const items = [quickVideoFirstFrame, quickVideoLastFrame].filter((frame): frame is string => Boolean(frame));
    const slots = [
      { slot: 'firstFrame', url: quickVideoFirstFrame, index: 0, onUpload: onFirstFrameClick, onRemove: () => setQuickVideoFirstFrame(null) },
      { slot: 'lastFrame', url: quickVideoLastFrame, index: quickVideoFirstFrame ? 1 : 0, onUpload: onLastFrameClick, onRemove: () => setQuickVideoLastFrame(null) },
    ] as const;
    const bothFramesUploaded = items.length === 2;
    const swap = (
      <button
        type="button"
        className="mx-1 grid size-7 shrink-0 cursor-pointer place-items-center rounded-full text-slate-500 hover:bg-slate-100 hover:text-slate-900 dark:text-slate-400 dark:hover:bg-white/10 dark:hover:text-white"
        aria-label={t('promptBar.referenceMedia.frames.swap')}
        title={t('promptBar.referenceMedia.frames.swap')}
        onClick={swapVideoFirstLastFrames}
      >
        <ArrowLeftRight size={15} aria-hidden="true" />
      </button>
    );
    return (
      <div className="prompt-ref-frame-row" role="group" aria-label={t('promptBar.referenceMedia.frames.firstLast')}>
        <div className={`prompt-ref-deck ${bothFramesUploaded ? 'prompt-ref-sequence' : 'prompt-ref-frame-pair'}`}>
          {slots.map(({ slot, url, index, onUpload, onRemove }) => {
            const caption = t(`mediaPreview.${slot}`);
            return (
              <div key={slot} className={bothFramesUploaded ? 'prompt-ref-frame-slot' : 'flex shrink-0 items-center'}>
                {!bothFramesUploaded && slot === 'lastFrame' && swap}
                {url ? (
                  <PromptBarRefPreviewCard
                    url={url}
                    mediaKind="image"
                    caption={caption}
                    alt={caption}
                    previewLabel={t('promptBar.referenceMedia.frames.preview', { frame: caption })}
                    removeLabel={t('promptBar.referenceMedia.frames.remove', { frame: caption })}
                    onPreview={() => setLightboxState({ items, currentIndex: index })}
                    onRemove={onRemove}
                  />
                ) : (
                  <PromptBarEmptyRefCard label={t('promptBar.referenceMedia.frames.upload', { frame: caption })} caption={caption} onUploadClick={onUpload} />
                )}
              </div>
            );
          })}
          {bothFramesUploaded && swap}
        </div>
      </div>
    );
  }

  if (quickVideoRefMode !== 'multi_frame') return null;
  const nextCaption = t('promptBar.referenceMedia.frames.numbered', { index: quickVideoMultiFrames.length + 1 });
  const uploadLabel = t('promptBar.referenceMedia.frames.add', { frame: nextCaption });

  return (
    <div className="prompt-ref-frame-row" role="group" aria-label={t('promptBar.referenceMedia.frames.multiple')}>
      {quickVideoMultiFrames.length === 0 ? (
        <PromptBarEmptyRefCard label={uploadLabel} caption={nextCaption} onUploadClick={onMultiFrameClick} />
      ) : (
        <div className="prompt-ref-deck prompt-ref-sequence">
          {quickVideoMultiFrames.map((url, index) => {
            const caption = t('promptBar.referenceMedia.frames.numbered', { index: index + 1 });
            return (
              <div key={`${url}-${index}`} className="prompt-ref-frame-slot">
                <PromptBarRefPreviewCard
                  url={url}
                  mediaKind="image"
                  caption={caption}
                  alt={caption}
                  previewLabel={t('promptBar.referenceMedia.frames.preview', { frame: caption })}
                  removeLabel={t('promptBar.referenceMedia.frames.remove', { frame: caption })}
                  onPreview={() => setLightboxState({ items: quickVideoMultiFrames, currentIndex: index })}
                  onRemove={() => removeQuickVideoMultiFrame(index)}
                />
              </div>
            );
          })}
          {quickVideoMultiFrames.length < 10 && (
            <PromptBarAddRefCard label={uploadLabel} caption={nextCaption} onUploadClick={onMultiFrameClick} />
          )}
        </div>
      )}
    </div>
  );
}
