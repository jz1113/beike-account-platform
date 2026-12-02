import { usePromptBarBindings } from '@client/shared/prompt-bar/PromptBarProvider';
import { stripSkillPromptDirectives } from '@client/shared/skills/model/creationSkillFlows';
import { resolveSkillKind } from '@shared/domain/assistant/skills/types';
import { useState, useRef, useEffect, useCallback, useLayoutEffect, type FocusEvent, type RefObject } from 'react';
import { usePromptBarStoreState } from './usePromptBarStoreState';
import { usePromptBarVideoFrames, useVideoParameterConstraints } from './usePromptBarVideoFrames';
import { useScrollLock } from '@client/shared/hooks/useSafeTimeout';
import { 
  VIDEO_ASPECT_RATIOS, 
  VIDEO_REF_MODES,
} from '@shared/domain/media/video';
import { videoDurationOptions } from '@shared/domain/media/videoCapabilities';
import { upstreamModalityModelId } from '@client/shared/models/modalityPreferences';
import { getGatewayClientBaseUrl } from '@client/shared/api/gatewayClient';
import { matchesStoredModel, usePromptBarWorkflowModels } from './usePromptBarWorkflowModels';
import { collectEffectiveImages, resolvePromptBarVideoMode } from '../promptBarValidation';
import { useAppLayoutMode } from '@client/shared/hooks/useCompactLayout';
import { useI18n } from '@client/shared/i18n';

export interface DropdownMenuState<T extends HTMLElement = HTMLDivElement> {
  isOpen: boolean;
  setIsOpen: React.Dispatch<React.SetStateAction<boolean>>;
  toggle: () => void;
  close: () => void;
  ref: RefObject<T | null>;
}

/**
 * 轻量下拉菜单状态 Hook（自包含点击外部关闭逻辑）
 */
export function useDropdownMenu<T extends HTMLElement = HTMLDivElement>(
  initialOpen = false
): DropdownMenuState<T> {
  const [isOpen, setIsOpen] = useState<boolean>(initialOpen);
  const ref = useRef<T | null>(null);

  const toggle = useCallback(() => {
    setIsOpen((prev) => !prev);
  }, []);

  const close = useCallback(() => {
    setIsOpen(false);
  }, []);

  useEffect(() => {
    if (!isOpen) return;

    const handleClickOutside = (event: MouseEvent) => {
      const target = event.target as Node | null;
      if (!target) return;
      if (target instanceof Element && target.closest('[data-dropdown-portal]')) {
        return;
      }
      if (ref.current && !ref.current.contains(target)) {
        setIsOpen(false);
      }
    };

    const handleKeyDown = (event: KeyboardEvent) => {
      if (event.key === 'Escape') {
        setIsOpen(false);
      }
    };

    document.addEventListener('mousedown', handleClickOutside);
    document.addEventListener('keydown', handleKeyDown);
    return () => {
      document.removeEventListener('mousedown', handleClickOutside);
      document.removeEventListener('keydown', handleKeyDown);
    };
  }, [isOpen]);

  return {
    isOpen,
    setIsOpen,
    toggle,
    close,
    ref,
  };
}

import type { RichPromptInputRef } from '@client/shared/prompt-bar/RichPromptInput';
import { ALL_IMAGE_RATIO_ITEMS, IMAGE_RATIO_ITEMS, type SubjectItem } from '@client/shared/prompt-bar/promptBarConstants';
import { useDepthEnvCheck } from '@client/shared/api/generation/depthGeneration';
import { isDepthGenMode, type QuickGenMode } from '@shared/domain/media/depthVideo';
import {
  resolvePromptPlaceholder,
  resolveFileAccept,
  resolveModeButtonClass,
  hasSidebarRefMedia,
  resolveUseTopStrip,
  calculateImageDimensions,
} from '@client/shared/prompt-bar/promptBarDisplay';
import { usePromptBarMedia } from './usePromptBarMedia';
import { usePromptBarSubmit } from './usePromptBarSubmit';


export interface PromptActionBarOptions {
  dropdownPlacement?: 'up' | 'down' | 'auto';
  collapsible?: boolean;
  /** Optional surface copy without changing mode-specific placeholders elsewhere. */
  inputPlaceholder?: string;
  onExpandChange?: (expanded: boolean) => void;
  onSubmitSuccess?: Parameters<typeof usePromptBarSubmit>[0]['onSubmitSuccess'];
  extraSubjects?: SubjectItem[];
}


export function usePromptActionBar({ 
  dropdownPlacement = 'auto',
  collapsible,
  onExpandChange,
  onSubmitSuccess,
  extraSubjects,
}: PromptActionBarOptions) {
  const promptBar = usePromptBarBindings();
  const { t } = useI18n();
  const store = usePromptBarStoreState();
  const {
    quickGenMode,
    setQuickGenMode,
    quickDepthStyle,
    quickDepthQuality,
    quickPrompt,
    setQuickPrompt,
    quickRefImages,
    quickVideoAudioRefs,
    setQuickRefImages,
    addQuickRefImage,
    removeQuickRefImage,
    quickModel,
    setQuickModel,
    quickAspectId,
    quickQuality,
    quickCount,
    quickVideoModel,
    setQuickVideoModel,
    quickAudioModel,
    setQuickAudioModel,
    quickVideoDuration,
    quickVideoContextIrEnabled,
    quickVideoResolution,
    quickVideoAspectId,
    quickVideoRefMode,
    quickVideoFirstFrame,
    quickVideoLastFrame,
    setQuickVideoFirstFrame,
    setQuickVideoLastFrame,
    quickVideoMultiFrames,
    setQuickVideoMultiFrames,
    addQuickVideoMultiFrame,
    quickVideoCount,
    currentView,
    images,
  } = store;

  // 根据当前视图或参数智能判定弹窗朝上展开还是朝下展开
  const isUp = dropdownPlacement === 'up' || (dropdownPlacement === 'auto' && currentView === 'generate');

  const [isComposerFocused, setIsComposerFocused] = useState(false);
  const [controlsDropdownOpen, setControlsDropdownOpen] = useState(false);
  const richInputRef = useRef<RichPromptInputRef>(null);
  const containerRef = useRef<HTMLDivElement>(null);

  // 下拉菜单 Hook 集群
  const modeMenu = useDropdownMenu();
  const depthStyleMenu = useDropdownMenu();
  const depthQualityMenu = useDropdownMenu();
  const modelMenu = useDropdownMenu();
  const aspectMenu = useDropdownMenu();
  const videoRefModeMenu = useDropdownMenu();
  const durationMenu = useDropdownMenu();

  const isDepthMode = isDepthGenMode(quickGenMode);
  const depthEnv = useDepthEnvCheck(isDepthMode);

  // 动态加载生图与视频模型
  const { availableImageModels, availableVideoModels, availableAudioModels, availableMultimodalModels } = usePromptBarWorkflowModels(
    setQuickModel,
    setQuickVideoModel,
    setQuickAudioModel,
  );

  const activeImageModelObj = availableImageModels.find(m => matchesStoredModel(m, quickModel)) || availableImageModels[0] || { id: '', name: '请从网关拉取生图模型', provider: 'Gateway' };
  const activeImageRatioObj = ALL_IMAGE_RATIO_ITEMS.find(r => r.id === quickAspectId) || IMAGE_RATIO_ITEMS[0];
  const activeVideoModelObj = availableVideoModels.find(m => matchesStoredModel(m, quickVideoModel)) || availableVideoModels[0] || { id: '', name: '请从网关拉取视频模型', provider: 'Gateway' };
  const activeVideoRefModeObj = VIDEO_REF_MODES.find(m => m.id === quickVideoRefMode) || VIDEO_REF_MODES[0];
  const activeVideoRatioObj = VIDEO_ASPECT_RATIOS.find(r => r.id === quickVideoAspectId) || VIDEO_ASPECT_RATIOS.find(item => item.id === '16:9')!;
  const videoModelId = ('upstreamId' in activeVideoModelObj ? activeVideoModelObj.upstreamId : undefined) || activeVideoModelObj.id || quickVideoModel;
  const videoDurations = videoDurationOptions(videoModelId, quickVideoResolution, quickVideoRefMode, getGatewayClientBaseUrl(quickVideoModel));
  const videoDurationBounds = { min: videoDurations[0], max: videoDurations.at(-1) || videoDurations[0] };

  const imageModelId = ('upstreamId' in activeImageModelObj ? activeImageModelObj.upstreamId : undefined) || activeImageModelObj.id || quickModel;
  const { w: currentW, h: currentH, sizeStr } = calculateImageDimensions({
    quickModel: imageModelId,
    quickAspectId,
    quickQuality,
    baseRatio: activeImageRatioObj,
  });

  const showToastRef = useRef<(msg: string) => void>(() => {});
  const showToastBridge = useCallback((msg: string) => {
    showToastRef.current(msg);
  }, []);

  const media = usePromptBarMedia({
    quickGenMode,
    isDepthMode,
    quickPrompt,
    setQuickPrompt,
    quickRefImages,
    setQuickRefImages,
    addQuickRefImage,
    removeQuickRefImage,
    setQuickVideoFirstFrame,
    setQuickVideoLastFrame,
    setQuickVideoMultiFrames,
    images,
    showToast: showToastBridge,
    richInputRef,
    extraSubjects,
  });

  const videoDraft = {
    quickGenMode, quickPrompt, quickRefImages, allSubjects: media.allSubjects,
    quickVideoRefMode, quickVideoFirstFrame, quickVideoLastFrame, quickVideoMultiFrames, quickVideoAudioRefs,
  };
  const videoReferences = quickGenMode === 'video' ? collectEffectiveImages(videoDraft) : [];
  const videoBaseUrl = getGatewayClientBaseUrl(quickVideoModel);
  const effectiveVideoMode = quickGenMode === 'video' ? resolvePromptBarVideoMode(
    upstreamModalityModelId('video', quickVideoModel), videoDraft, videoReferences, videoBaseUrl,
  ) : quickVideoRefMode;
  useVideoParameterConstraints(effectiveVideoMode, videoReferences);

  const videoFrames = usePromptBarVideoFrames({
    setQuickVideoFirstFrame,
    setQuickVideoLastFrame,
    addQuickVideoMultiFrame,
  });

  const {
    isSubmitting,
    toastMsg,
    showToast,
    canSend,
    skillIssue,
    audioHasReferences,
    readingAttachments,
    handleSendPrompt,
    handleComposerKeyDown,
  } = usePromptBarSubmit({
    composerRef: containerRef,
    quickGenMode,
    isDepthMode,
    quickPrompt,
    quickRefImages,
    quickVideoAudioRefs,
    activeSubjects: media.activeSubjects,
    allSubjects: media.allSubjects,
    quickVideoRefMode,
    quickVideoFirstFrame,
    quickVideoLastFrame,
    quickVideoMultiFrames,
    quickCount,
    quickVideoCount,
    quickModel,
    quickVideoModel,
    sizeStr,
    quickQuality,
    quickVideoAspectId,
    quickVideoResolution,
    quickVideoDuration,
    quickVideoContextIrEnabled,
    currentView,
    availableImageModelsLength: availableImageModels.length,
    availableVideoModelsLength: currentView === 'canvas' ? Math.max(availableVideoModels.length, 1) : availableVideoModels.length,
    availableAudioModelsLength: availableAudioModels.length,
    availableAgentModels: availableMultimodalModels,
    quickAudioModel,
    quickDepthStyle,
    quickDepthQuality,
    refMediaFile: media.refMediaFile,
    depthModelReady: depthEnv.depthModelReady,
    setupCommand: depthEnv.setupCommand,
    clearComposerMedia: media.clearComposerMedia,
    setActiveSubjects: media.setActiveSubjects,
    onSubmitSuccess,
  });

  showToastRef.current = showToast;

  const anyDropdownOpen =
    modeMenu.isOpen ||
    depthStyleMenu.isOpen ||
    depthQualityMenu.isOpen ||
    modelMenu.isOpen ||
    aspectMenu.isOpen ||
    videoRefModeMenu.isOpen ||
    durationMenu.isOpen ||
    controlsDropdownOpen ||
    media.showAtMenu;

  useScrollLock(
    anyDropdownOpen,
    currentView === 'generate' ? '[data-generate-scroll]' : '[data-hub-scroll]',
  );

  const handleModeSwitch = useCallback((next: QuickGenMode) => {
    if (next !== quickGenMode && next !== 'agent') {
      const state = promptBar.readState();
      const activeSkill = state.getActiveAssistantSkill();
      if (activeSkill && resolveSkillKind(activeSkill) === 'creation') {
        state.setActiveAssistantSkillId(null);
        media.clearSkillUploadIssue();
      }
      if (/#\[skill:[^\]]+\]|【强指令·/i.test(state.quickPrompt)) {
        setQuickPrompt(stripSkillPromptDirectives(state.quickPrompt));
      }
    }
    setQuickGenMode(next);
    modeMenu.close();
  }, [quickGenMode, setQuickGenMode, modeMenu, promptBar, media, setQuickPrompt]);

  const isGenerateDock = currentView === 'generate';
  const isCollapsible = collapsible ?? isGenerateDock;

  const [isDockFocused, setIsDockFocused] = useState(false);

  // 容器失焦管理：焦点移出并且无内容时自动收回常态
  const handleContainerBlur = (e: React.FocusEvent<HTMLDivElement>) => {
    if (!containerRef.current?.contains(e.relatedTarget as Node)) {
      setIsDockFocused(false);
      setIsComposerFocused(false);
    }
  };

  const hasContent = Boolean(
    quickPrompt.trim() ||
    quickRefImages.length > 0 ||
    quickVideoAudioRefs.length > 0 ||
    quickVideoFirstFrame ||
    quickVideoLastFrame ||
    quickVideoMultiFrames.length > 0 ||
    isSubmitting
  );

  useEffect(() => {
    // Removing the focused attachment button does not dispatch a blur event.
    if (!hasContent && !containerRef.current?.contains(document.activeElement)) {
      setIsDockFocused(false);
      setIsComposerFocused(false);
    }
  }, [hasContent]);

  const isExpanded = !isCollapsible || isDockFocused || hasContent || anyDropdownOpen;
  const handleComposerFocus = usePromptBarFocus(isExpanded, richInputRef, setIsDockFocused, setIsComposerFocused);

  useEffect(() => {
    onExpandChange?.(isExpanded);
  }, [isExpanded, onExpandChange]);

  const isComposerExpanded = (isComposerFocused && Boolean(quickPrompt.trim())) || quickPrompt.trim().length > 30;

  const layoutMode = useAppLayoutMode();
  const isCompactLayout = layoutMode === 'compact';

  const visualRefCount = quickRefImages.filter((url) => !url.startsWith('agent-file:')).length;
  const hasSidebar = hasSidebarRefMedia({
    isDepthMode,
    quickGenMode,
    quickVideoRefMode,
    hasRefImages: visualRefCount > 0,
  });

  const useTopStrip = resolveUseTopStrip({
    isDepthMode,
    quickGenMode,
    quickVideoRefMode,
    isCompactLayout,
    hasSidebarRefMedia: hasSidebar,
  });

  const showInlinePolaroid = !useTopStrip;

  const hasRefMedia =
    visualRefCount > 0 ||
    Boolean(quickVideoFirstFrame) ||
    Boolean(quickVideoLastFrame) ||
    quickVideoMultiFrames.length > 0;

  const placeholder = resolvePromptPlaceholder({
    isDepthMode,
    quickGenMode,
    quickVideoRefMode,
    isGenerateDock,
    hasRefMedia,
  }, t);

  const fileAccept = resolveFileAccept(quickGenMode);

  const modeButtonClass = resolveModeButtonClass({
    quickGenMode,
    isDepthMode,
    showModeDropdown: modeMenu.isOpen,
  });

  const isFloatingDock = isGenerateDock || currentView === 'canvas';

  return {
    store,
    effectiveVideoMode,
    hasVideoReferences: videoReferences.length > 0 || quickVideoAudioRefs.length > 0,
    containerRef,
    handleComposerFocus,
    handleContainerBlur,
    anyDropdownOpen,
    setControlsDropdownOpen,
    isFloatingDock,
    isExpanded,
    useTopStrip,
    media,
    videoFrames,
    showInlinePolaroid,
    isGenerateDock,
    isComposerExpanded,
    richInputRef,
    handleComposerKeyDown,
    placeholder,
    isUp,
    isDepthMode,
    modeMenu,
    modeButtonClass,
    handleModeSwitch,
    modelMenu,
    activeVideoModelObj,
    activeImageModelObj,
    availableVideoModels,
    availableImageModels,
    depthStyleMenu,
    depthQualityMenu,
    videoRefModeMenu,
    activeVideoRefModeObj,
    aspectMenu,
    activeVideoRatioObj,
    activeImageRatioObj,
    currentW,
    currentH,
    durationMenu,
    videoDurationBounds,
    handleSendPrompt,
    canSend,
    skillIssue,
    audioHasReferences,
    readingAttachments,
    isSubmitting,
    fileAccept,
    toastMsg,
  };
}

/** Restore focus when the collapsed editor is replaced by the expanded editor. */
function usePromptBarFocus(
  expanded: boolean,
  inputRef: RefObject<RichPromptInputRef | null>,
  setDockFocused: (focused: boolean) => void,
  setComposerFocused: (focused: boolean) => void,
) {
  const restoreFocus = useRef(false);
  useLayoutEffect(() => {
    if (expanded && restoreFocus.current) {
      restoreFocus.current = false;
      inputRef.current?.focus();
    }
  }, [expanded, inputRef]);

  return (event: FocusEvent<HTMLDivElement>) => {
    const editorFocused = event.target.getAttribute('contenteditable') === 'true';
    // Keep the collapsed upload button mounted until its click opens the file picker.
    if (!expanded && !editorFocused) return;
    if (!expanded && editorFocused) restoreFocus.current = true;
    setDockFocused(true);
    setComposerFocused(editorFocused);
  };
}
