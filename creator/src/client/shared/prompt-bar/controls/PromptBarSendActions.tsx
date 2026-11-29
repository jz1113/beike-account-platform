import type { ImageOutputTier } from '@shared/domain/media/imageCapabilities';
import React, { type RefObject } from 'react';
import { ArrowUp, Loader2 } from 'lucide-react';
import { type PromptBarSkillSlotsProps } from './PromptBarSkillSlots';
import { useI18n } from '@client/shared/i18n';
import { densityComposerSendBtn } from '@client/shared/ui/layoutClasses';
import type { DropdownMenuState } from '../hooks/usePromptActionBar';
import type { IMAGE_RATIO_ITEMS } from '@client/shared/prompt-bar/promptBarConstants';
import type { RichPromptInputRef } from '@client/shared/prompt-bar/RichPromptInput';
import type { usePromptBarMedia } from '@client/shared/prompt-bar/hooks/usePromptBarMedia';
import type { DepthVideoStyle, DepthQuality, QuickGenMode } from '@shared/domain/media/depthVideo';
import type { VideoAspectRatioItem, VideoRefModeItem } from '@shared/domain/media/video';

export type PromptBarModel = {
  id: string;
  name: string;
  shortName?: string;
  provider?: string;
  badge?: string;
  isPrimary?: boolean;
  isVip?: boolean;
};

export interface PromptBarControlsRowProps {
  isUp: boolean;
  anyDropdownOpen?: boolean;
  quickGenMode: QuickGenMode;
  isDepthMode: boolean;
  modeMenu: DropdownMenuState;
  modeButtonClass: string;
  handleModeSwitch: (mode: QuickGenMode) => void;
  modelMenu: DropdownMenuState;
  activeVideoModelObj: PromptBarModel;
  activeImageModelObj: PromptBarModel;
  availableVideoModels: PromptBarModel[];
  availableImageModels: PromptBarModel[];
  quickVideoModel: string;
  quickModel: string;
  quickAudioModel: string;
  setQuickAudioModel: (modelId: string) => void;
  quickVideoDuration: number;
  quickVideoContextIrEnabled?: boolean;
  setQuickVideoContextIrEnabled?: (enabled: boolean) => void;
  setQuickVideoModel: (m: string) => void;
  setQuickVideoDuration: (d: number) => void;
  setQuickModel: (m: string) => void;
  quickDepthStyle: DepthVideoStyle;
  setQuickDepthStyle: (s: DepthVideoStyle) => void;
  depthStyleMenu: DropdownMenuState;
  quickDepthQuality: DepthQuality;
  setQuickDepthQuality: (q: DepthQuality) => void;
  depthQualityMenu: DropdownMenuState;
  videoRefModeMenu: DropdownMenuState;
  activeVideoRefModeObj: VideoRefModeItem;
  effectiveVideoMode: string;
  hasVideoReferences: boolean;
  setQuickVideoRefMode: (mode: string) => void;
  aspectMenu: DropdownMenuState;
  activeVideoRatioObj: VideoAspectRatioItem;
  quickVideoResolution: string;
  quickVideoCount: number;
  activeImageRatioObj: (typeof IMAGE_RATIO_ITEMS)[number];
  quickQuality: ImageOutputTier;
  quickCount: number;
  quickVideoAspectId: string;
  setQuickVideoAspectId: (id: string) => void;
  setQuickVideoResolution: (res: '360P' | '480P' | '540P' | '720P' | '768P' | '1080P' | '2K' | '4K') => void;
  setQuickVideoCount: (c: number) => void;
  quickAspectId: string;
  setQuickAspectId: (id: string) => void;
  setQuickQuality: (q: ImageOutputTier) => void;
  setQuickCount: (c: number) => void;
  currentW: number;
  currentH: number;
  durationMenu: DropdownMenuState;
  videoDurationBounds: { min: number; max: number };
  quickPrompt: string;
  media: ReturnType<typeof usePromptBarMedia>;
  richInputRef: RefObject<RichPromptInputRef | null>;
  handleSendPrompt: () => void;
  canSend: boolean;
  mediaRequirement?: { message: string; descriptionId: string };
  isSubmitting: boolean;
  onClearCreationSkill?: () => void;
  skillSettings?: Omit<PromptBarSkillSlotsProps, 'isUp' | 'variant' | 'onOpenChange'>;
  onDropdownOpenChange?: (open: boolean) => void;
}

interface PromptBarSendActionsProps {
  canSend: boolean;
  mediaRequirement?: PromptBarControlsRowProps['mediaRequirement'];
  isSubmitting: boolean;
  handleSendPrompt: () => void;
  quickGenMode: QuickGenMode;
}

export const PromptBarSendActions = React.memo(function PromptBarSendActions({
  canSend,
  mediaRequirement,
  isSubmitting,
  handleSendPrompt,
  quickGenMode,
}: PromptBarSendActionsProps) {
  const { t } = useI18n();
  const label = t(`promptBar.submit.${quickGenMode}`);
  return (
    <div className="group/send relative flex items-center ml-auto shrink-0">
      <button
        type="button"
        onClick={canSend ? handleSendPrompt : undefined}
        disabled={!canSend && !mediaRequirement}
        aria-disabled={mediaRequirement ? true : undefined}
        aria-describedby={mediaRequirement?.descriptionId}
        aria-label={label}
        className={`${densityComposerSendBtn} flex shrink-0 select-none items-center justify-center rounded-full focus-visible:outline-2 focus-visible:outline-blue-500 motion-safe:transition-[background-color,color,scale] motion-safe:active:scale-95 ${
          canSend
            ? 'cursor-pointer bg-slate-900 text-white shadow-sm hover:bg-black dark:bg-white dark:text-slate-900 dark:hover:bg-slate-100'
            : 'bg-[#E5E7EB] dark:bg-white/10 text-slate-400 dark:text-slate-500 cursor-not-allowed'
        }`}
        title={mediaRequirement ? undefined : label}
      >
        {isSubmitting ? (
          <Loader2 className="w-4 h-4 animate-spin text-white" />
        ) : (
          <ArrowUp className="w-4 h-4 sm:w-4.5 sm:h-4.5 stroke-[2.5]" />
        )}
      </button>
      {mediaRequirement && (
        <span
          role="tooltip"
          className="pointer-events-none invisible absolute right-0 bottom-full z-50 mb-2 whitespace-nowrap rounded-lg bg-slate-800 px-2.5 py-1.5 text-xs text-white shadow-sm group-hover/send:visible group-focus-within/send:visible dark:bg-[#303137] pointer-coarse:hidden"
        >
          {mediaRequirement.message}
        </span>
      )}
    </div>
  );
});
