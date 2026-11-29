import { collectionValidationMessage } from './promptBarValidation';
import { useEffect, useId, useImperativeHandle, type DragEventHandler, type Ref } from 'react';
import { PromptBarAgentDocuments } from './PromptBarAgentDocuments';
import { CREATION_SKILL_MEDIA_REQUIRED, creationSkillFlow, stripSkillPromptDirectives } from '@client/shared/skills/model/creationSkillFlows';
import { FileAudio, Plus, X } from 'lucide-react';
import { usePromptBarBindings } from '@client/shared/prompt-bar/PromptBarProvider';
import { resolveSkillKind } from '@shared/domain/assistant/skills/types';
import { resolveCreationSkillModifiableSummary } from '@client/shared/skills/model/creationSkillModifiers';
import { densityComposerInputMaxH, densityComposerPad, composerContainer, densityComposerRadius } from '@client/shared/ui/layoutClasses';
import { isVideoMediaUrl } from '@client/shared/media/mediaHelper';
import { useI18n } from '@client/shared/i18n';
import { RichPromptInput } from './RichPromptInput';
import { isAgentAttachmentUrl } from './agentAttachments';
import { PromptBarAtMenu } from './controls/PromptBarAtMenu';
import { PromptBarSkillShortcut } from './controls/PromptBarSkillShortcut';
import PromptBarRefMediaPanel from './media/PromptBarRefMediaPanel';
import { PromptBarEmptyRefCard } from './media/PromptBarRefImageStack';
import { PromptBarControlsRow, PromptBarSendActions } from './controls/PromptBarControlsRow';
import { usePromptActionBar, type PromptActionBarOptions } from './hooks/usePromptActionBar';
import { usePromptBarSkillShortcut } from './hooks/usePromptBarSkillShortcut';
import { AUDIO_REFERENCE_ERROR, IMAGE_VIDEO_REFERENCE_ERROR_KEY, removeVideoAudioMention } from './promptBarValidation';

export type { SubjectItem } from './promptBarConstants';

export default function PromptActionBar(props: PromptActionBarOptions & { homeComposer?: boolean; pageDropHandlerRef?: Ref<DragEventHandler<HTMLDivElement>> }) {
  const promptBar = usePromptBarBindings();
  const { t } = useI18n();
  const {
    store, effectiveVideoMode, hasVideoReferences, containerRef, handleComposerFocus, handleContainerBlur, anyDropdownOpen: controlsOpen, setControlsDropdownOpen,
    isFloatingDock, isExpanded, useTopStrip, media, videoFrames,
    showInlinePolaroid, isGenerateDock, isComposerExpanded, richInputRef, handleComposerKeyDown,
    placeholder, isUp, isDepthMode, modeMenu, modeButtonClass, handleModeSwitch, modelMenu,
    activeVideoModelObj, activeImageModelObj, availableVideoModels, availableImageModels,
    depthStyleMenu, depthQualityMenu, videoRefModeMenu, activeVideoRefModeObj, aspectMenu,
    activeVideoRatioObj, activeImageRatioObj, currentW, currentH, durationMenu, videoDurationBounds,
    handleSendPrompt, canSend, skillIssue, audioHasReferences, readingAttachments, isSubmitting, fileAccept, toastMsg,
  } = usePromptActionBar(props);
  useImperativeHandle(props.pageDropHandlerRef, () => media.dropZoneProps.onDrop, [media.dropZoneProps.onDrop]);
  const {
    quickGenMode,
    quickDepthStyle,
    setQuickDepthStyle,
    quickDepthQuality,
    setQuickDepthQuality,
    quickPrompt,
    setQuickPrompt,
    quickRefImages,
    quickVideoAudioRefs,
    quickModel,
    setQuickModel,
    quickAspectId,
    setQuickAspectId,
    quickQuality,
    setQuickQuality,
    quickCount,
    setQuickCount,
    quickVideoModel,
    setQuickVideoModel,
    quickAudioModel,
    setQuickAudioModel,
    quickVideoDuration,
    setQuickVideoDuration,
    quickVideoContextIrEnabled,
    setQuickVideoContextIrEnabled,
    quickVideoResolution,
    setQuickVideoResolution,
    quickVideoAspectId,
    setQuickVideoAspectId,
    quickVideoRefMode,
    setQuickVideoRefMode,
    quickVideoFirstFrame,
    quickVideoLastFrame,
    setQuickVideoFirstFrame,
    setQuickVideoLastFrame,
    swapVideoFirstLastFrames,
    quickVideoMultiFrames,
    removeQuickVideoMultiFrame,
    quickVideoCount,
    setQuickVideoCount,
  } = store;

  const customSkills = promptBar.useSelection((s) => s.assistantCustomSkills);
  const skillShortcut = usePromptBarSkillShortcut(richInputRef, customSkills, isExpanded && quickGenMode !== 'collect');
  const anyDropdownOpen = controlsOpen || skillShortcut.open;
  const activeSkill = promptBar.useSelection((s) =>
    s.activeAssistantSkillId ? s.getActiveAssistantSkill() : null,
  );
  const attachmentErrors = promptBar.useSelection(s => s.promptAttachmentErrors);
  const clearAttachmentErrors = promptBar.useSelection(s => s.clearPromptAttachmentErrors);
  const creationSkill = quickGenMode === 'agent' && activeSkill && resolveSkillKind(activeSkill) === 'creation' ? activeSkill : null;
  const flow = creationSkillFlow(creationSkill?.id);
  const skillSuggestion = /^#\[skill:[^\]]+\]$/i.test(quickPrompt.trim()) ? flow?.starter : undefined;
  const { setIsExpandedRefImages } = media;
  useEffect(() => {
    if (!creationSkill?.id) return;
    setIsExpandedRefImages(false);
    richInputRef.current?.setCursorToEnd();
  }, [creationSkill?.id, richInputRef, setIsExpandedRefImages]);
  const usesVideoFrameSlots = quickGenMode === 'video'
    && (quickVideoRefMode === 'first_last_frame' || quickVideoRefMode === 'multi_frame');
  const usesHomeReferenceCards = props.homeComposer && !usesVideoFrameSlots
    && (quickGenMode === 'agent' || quickGenMode === 'image' || quickGenMode === 'video');
  const hasVisualRefImages = quickRefImages.some(url => !isAgentAttachmentUrl(url));
  const documentRefs = quickGenMode === 'agent'
    ? quickRefImages.flatMap((url, index) => isAgentAttachmentUrl(url) ? [{ url, index }] : [])
    : [];
  const showInlineDocuments = documentRefs.length > 0 && !hasVisualRefImages && !skillSuggestion;
  const isReferenceGalleryOpen = !usesVideoFrameSlots && media.isExpandedRefImages && hasVisualRefImages;
  const showReferenceStrip = (!usesHomeReferenceCards && !creationSkill && useTopStrip) || isReferenceGalleryOpen;
  const showReferenceStack = (usesHomeReferenceCards || creationSkill || showInlinePolaroid) && !isReferenceGalleryOpen && hasVisualRefImages;
  const uploadIssue = media.skillUploadIssue?.skillId === creationSkill?.id ? media.skillUploadIssue?.message : undefined;
  const mediaRequirementId = useId();
  const needsSkillMedia = skillIssue === CREATION_SKILL_MEDIA_REQUIRED;
  const showEmptyRefCard = !hasVisualRefImages && documentRefs.length === 0
    && (usesHomeReferenceCards || (flow?.requiresMedia && (needsSkillMedia || readingAttachments)));
  const wrapPromptAroundReferences = usesHomeReferenceCards && !skillSuggestion
    && (showInlineDocuments || showReferenceStack || showEmptyRefCard);
  const referenceUploadLabel = flow?.inputLabel || t(quickGenMode === 'image' ? 'promptBar.uploadReferenceImage' : 'promptBar.uploadReference');
  const isDraggingReference = (usesHomeReferenceCards || creationSkill) && media.isDragging;
  const mediaRequirement = needsSkillMedia && !readingAttachments
    ? { message: t('promptBar.skillMediaRequired'), descriptionId: mediaRequirementId }
    : undefined;
  const collectionIssue = quickGenMode === 'collect' && quickPrompt.trim() ? collectionValidationMessage(quickPrompt) : null;
  const openReferencePicker = () => media.fileInputRef.current?.click();
  const documentCards = documentRefs.length > 0 && (
    <PromptBarAgentDocuments
      documents={documentRefs}
      onRemove={media.handleRemoveRefImage}
      onFocusPrompt={() => richInputRef.current?.focus()}
      onAdd={readingAttachments ? undefined : openReferencePicker}
    />
  );
  const referencePanelProps = {
    quickGenMode,
    quickVideoRefMode,
    quickVideoFirstFrame,
    quickVideoLastFrame,
    quickVideoMultiFrames,
    quickRefImages,
    isExpandedRefImages: media.isExpandedRefImages,
    setIsExpandedRefImages,
    setQuickVideoFirstFrame,
    setQuickVideoLastFrame,
    swapVideoFirstLastFrames,
    removeQuickVideoMultiFrame,
    removeQuickRefImage: media.handleRemoveRefImage,
    onUploadClick: openReferencePicker,
    onFirstFrameClick: () => videoFrames.firstFrameInputRef.current?.click(),
    onLastFrameClick: () => videoFrames.lastFrameInputRef.current?.click(),
    onMultiFrameClick: () => videoFrames.multiFrameInputRef.current?.click(),
    refImagesContainerRef: media.refImagesContainerRef,
    onMouseEnterRefImages: media.handleMouseEnterRefImages,
    onMouseLeaveRefImages: media.handleMouseLeaveRefImages,
    resolveMediaFile: media.resolveMediaFile,
    resolveMediaKind: media.resolveMediaKind,
    allSubjects: media.allSubjects,
    onSelectSubject: media.handleSelectSubject,
    onClearAll: media.handleClearAllRefImages,
    animateVideo: !creationSkill,
  };
  const creationModifiable = creationSkill ? resolveCreationSkillModifiableSummary(creationSkill) : null;
  const skillSettings =
    creationSkill && creationModifiable && creationModifiable.slots.length > 0
      ? {
          skillTitle: creationSkill.displayName || creationSkill.name,
          slots: creationModifiable.slots,
          quickPrompt,
          onUpdatePrompt: setQuickPrompt,
        }
      : undefined;
  const effectivePlaceholder =
    creationModifiable
      ? creationModifiable.composerPlaceholder
      : quickGenMode === 'collect' ? placeholder : props.inputPlaceholder ?? placeholder;

  const clearActiveSkill = (prompt: string) => {
    promptBar.readState().setActiveAssistantSkillId(null);
    media.clearSkillUploadIssue();
    setQuickPrompt(stripSkillPromptDirectives(prompt));
  };

  const handlePromptChange = (next: string) => {
    if (creationSkill && /#\[skill:[^\]]+\]/i.test(quickPrompt) && !/#\[skill:[^\]]+\]/i.test(next)) {
      clearActiveSkill(next);
      return;
    }
    setQuickPrompt(next);
  };

  const isAgentDock = isGenerateDock && quickGenMode === 'agent';
  const composerClass = isAgentDock && isExpanded
    ? 'bg-white dark:bg-[#202024] border border-slate-200/80 dark:border-white/10 shadow-[0_2px_12px_rgba(0,0,0,0.04)] rounded-[22px] pt-3 px-4 pb-2 gap-2'
    : isGenerateDock || !isExpanded
      ? `rounded-[22px] border border-slate-200/90 bg-card px-3 shadow-[0_4px_16px_rgba(0,0,0,0.06)] hover:border-slate-300 focus-within:border-slate-300 sm:px-4 dark:border-white/10 dark:shadow-[0_4px_16px_rgba(0,0,0,0.22)] dark:hover:border-white/20 dark:focus-within:border-white/20 ${
          isExpanded ? 'gap-2.5 pt-3.5 pb-2.5 sm:gap-3' : 'py-2'
        }`
      : `bg-white dark:bg-[#18191c]/90 dark:backdrop-blur-xl border border-slate-200/80 dark:border-white/10 shadow-[0_4px_24px_rgba(0,0,0,0.03)] dark:shadow-[0_8px_32px_rgba(0,0,0,0.4)] ${densityComposerRadius} gap-2.5 sm:gap-3 ${
          isFloatingDock ? 'pt-3.5 px-3.5 sm:px-4 pb-2.5' : densityComposerPad
        }`;

  return (
    <div
      ref={containerRef}
      data-prompt-composer
      onFocusCapture={handleComposerFocus}
      onBlur={handleContainerBlur}
      className={`w-full relative ${anyDropdownOpen ? 'z-40' : 'z-20'} ${!isFloatingDock ? composerContainer : ''}`}
    >
      <div
        {...media.dropZoneProps}
        data-reference-dragging={isDraggingReference ? true : undefined}
        className={`group/composer relative flex w-full flex-col motion-safe:transition-[background-color,border-color,box-shadow] motion-safe:duration-200 motion-safe:ease-out ${
          anyDropdownOpen ? 'z-40' : 'z-20'
        } ${composerClass} ${props.homeComposer
          ? '[&_.rich-mention-contenteditable]:caret-blue-600 dark:[&_.rich-mention-contenteditable]:caret-blue-400'
          : ''} ${isDraggingReference ? 'ring-2 ring-inset ring-blue-400/70' : ''}`}
      >
        {isExpanded ? (
          <div className={`flex h-full flex-col ${isAgentDock ? 'gap-2' : 'gap-2.5 sm:gap-3'} motion-safe:animate-fade-in`}>
            {!showInlineDocuments && documentCards}
            {quickGenMode === 'image' && quickRefImages.some(isVideoMediaUrl) && (
              <p role="status" className="text-xs text-amber-700 dark:text-amber-300">{t(IMAGE_VIDEO_REFERENCE_ERROR_KEY)}</p>
            )}
            {quickVideoAudioRefs.length > 0 && (
              <div className="flex flex-wrap items-center gap-2 px-0.5" aria-label={t('promptBar.audioReference')}>
                {quickVideoAudioRefs.map((url, index) => (
                  <span key={url} className="inline-flex items-center gap-1.5 rounded-full border border-slate-200 bg-slate-50 px-2.5 py-1 text-xs text-slate-700 dark:border-white/10 dark:bg-white/5 dark:text-slate-200">
                    <FileAudio className="size-3.5" aria-hidden="true" />
                    <span>{t('promptBar.numberedAudio', { index: index + 1 })}</span>
                    <button type="button" aria-label={t('promptBar.removeAudio', { index: index + 1 })}
                      onClick={() => promptBar.patchDraft(state => ({
                        quickVideoAudioRefs: state.quickVideoAudioRefs.filter((_, slot) => slot !== index),
                        quickPrompt: removeVideoAudioMention(state.quickPrompt, index, state.quickVideoAudioRefs.length),
                      }))}
                      className="grid size-6 place-items-center rounded-full hover:bg-slate-200 dark:hover:bg-white/15">
                      <X className="size-3.5" aria-hidden="true" />
                    </button>
                  </span>
                ))}
                {quickGenMode !== 'video' && (
                  <span className="text-xs text-slate-500 dark:text-slate-400">{t('promptBar.audioReferenceHint')}</span>
                )}
              </div>
            )}
            {showReferenceStrip && (
              <div className="pb-2">
                <PromptBarRefMediaPanel {...referencePanelProps} layout="strip" />
              </div>
            )}

            <div className={`relative ${wrapPromptAroundReferences
              ? `-mx-2 -my-1 overflow-x-hidden overflow-y-auto px-2 py-1 scrollbar-none ${densityComposerInputMaxH}`
              : 'flex w-full items-start'} ${usesHomeReferenceCards ? 'min-h-[96px] sm:min-h-[102px]' : ''}`}>
              {(showInlineDocuments || showReferenceStack || showEmptyRefCard) && (
                <div className={`relative z-20 shrink-0 ${wrapPromptAroundReferences ? 'float-start' : ''}`}>
                  {showInlineDocuments && documentCards}
                  {showReferenceStack && <PromptBarRefMediaPanel {...referencePanelProps} layout="sidebar" />}
                  {showEmptyRefCard && (
                    <PromptBarEmptyRefCard
                      label={referenceUploadLabel}
                      reading={readingAttachments}
                      onUploadClick={openReferencePicker}
                    />
                  )}
                </div>
              )}

              <div className={wrapPromptAroundReferences ? 'relative z-10' : 'flex-1 min-w-0 relative z-10 overflow-x-hidden scrollbar-none no-scrollbar'}>
                <RichPromptInput
                  ref={richInputRef}
                  wrapAroundReferences={wrapPromptAroundReferences}
                  variant={isAgentDock ? 'compact' : isGenerateDock ? 'default' : 'composer'}
                  expanded={!isGenerateDock && isComposerExpanded}
                  value={quickPrompt}
                  onChange={handlePromptChange}
                  onKeyDown={event => {
                    if (!skillShortcut.handleKeyDown(event)) handleComposerKeyDown(event);
                  }}
                  onBlur={skillShortcut.close}
                  ariaControls={skillShortcut.open ? skillShortcut.listId : undefined}
                  ariaActiveDescendant={skillShortcut.open && skillShortcut.options.length
                    ? `${skillShortcut.listId}-${skillShortcut.selectedIndex}` : undefined}
                  onPasteFiles={media.handlePasteFiles}
                  placeholder={effectivePlaceholder}
                  suggestion={skillSuggestion}
                  allSubjects={media.allSubjects}
                  quickRefImages={quickRefImages}
                  skills={customSkills}
                  onDeletePill={(info) => {
                    if (info.kind === 'skill') clearActiveSkill(promptBar.readState().quickPrompt);
                  }}
                  onTriggerAtMenu={quickGenMode === 'audio' ? undefined : (pos, query) => {
                    media.setCursorPosition(pos);
                    media.setAtMenuQuery(query || '');
                    media.setAtMenuTrigger(media.showAtMenu && media.atMenuTrigger === 'button' ? 'button' : 'input');
                    media.setShowAtMenu(true);
                  }}
                  onCloseAtMenu={() => {
                    media.setShowAtMenu(false);
                    media.setAtMenuTrigger(null);
                  }}
                  onTriggerSlashMenu={quickGenMode !== 'collect' ? skillShortcut.trigger : undefined}
                  onCloseSlashMenu={skillShortcut.close}
                />
                {mediaRequirement && (
                  <p id={mediaRequirementId} className={`mt-2 hidden text-xs leading-5 text-slate-600 dark:text-slate-400 ${uploadIssue ? '' : 'pointer-coarse:block'}`}>
                    {mediaRequirement.message}
                  </p>
                )}
              </div>
            </div>
            {uploadIssue && <p role="alert" className="text-xs text-rose-700 dark:text-rose-300">{uploadIssue}</p>}

            {quickGenMode !== 'audio' && media.showAtMenu && media.atMenuTrigger === 'input' && (
              <PromptBarAtMenu
                atMenuRef={media.atMenuRef}
                anchorRef={containerRef}
                isUp={isUp}
                atMenuQuery={media.atMenuQuery}
                allSubjects={media.allSubjects}
                activeSubjects={media.activeSubjects}
                onCreateSubjectClick={() => media.createSubjectInputRef.current?.click()}
                onSelectSubject={media.handleSelectSubject}
                onClose={() => {
                  media.setShowAtMenu(false);
                  media.setAtMenuTrigger?.(null);
                }}
              />
            )}

            {skillShortcut.open && <PromptBarSkillShortcut shortcut={skillShortcut} anchorRef={containerRef} isUp={isUp} />}

            <PromptBarControlsRow
              isUp={isUp}
              anyDropdownOpen={anyDropdownOpen}
              quickGenMode={quickGenMode}
              isDepthMode={isDepthMode}
              modeMenu={modeMenu}
              modeButtonClass={modeButtonClass}
              handleModeSwitch={handleModeSwitch}
              modelMenu={modelMenu}
              activeVideoModelObj={activeVideoModelObj}
              activeImageModelObj={activeImageModelObj}
              availableVideoModels={availableVideoModels}
              availableImageModels={availableImageModels}
              quickVideoModel={quickVideoModel}
              quickModel={quickModel}
              quickAudioModel={quickAudioModel}
              setQuickAudioModel={setQuickAudioModel}
              quickVideoDuration={quickVideoDuration}
              quickVideoContextIrEnabled={quickVideoContextIrEnabled}
              setQuickVideoContextIrEnabled={setQuickVideoContextIrEnabled}
              setQuickVideoModel={setQuickVideoModel}
              setQuickVideoDuration={setQuickVideoDuration}
              setQuickModel={setQuickModel}
              quickDepthStyle={quickDepthStyle}
              setQuickDepthStyle={setQuickDepthStyle}
              depthStyleMenu={depthStyleMenu}
              quickDepthQuality={quickDepthQuality}
              setQuickDepthQuality={setQuickDepthQuality}
              depthQualityMenu={depthQualityMenu}
              videoRefModeMenu={videoRefModeMenu}
              activeVideoRefModeObj={activeVideoRefModeObj}
              effectiveVideoMode={effectiveVideoMode}
              hasVideoReferences={hasVideoReferences}
              setQuickVideoRefMode={setQuickVideoRefMode}
              aspectMenu={aspectMenu}
              activeVideoRatioObj={activeVideoRatioObj}
              quickVideoResolution={quickVideoResolution}
              quickVideoCount={quickVideoCount}
              activeImageRatioObj={activeImageRatioObj}
              quickQuality={quickQuality}
              quickCount={quickCount}
              quickVideoAspectId={quickVideoAspectId}
              setQuickVideoAspectId={setQuickVideoAspectId}
              setQuickVideoResolution={setQuickVideoResolution}
              setQuickVideoCount={setQuickVideoCount}
              quickAspectId={quickAspectId}
              setQuickAspectId={setQuickAspectId}
              setQuickQuality={setQuickQuality}
              setQuickCount={setQuickCount}
              currentW={currentW}
              currentH={currentH}
              durationMenu={durationMenu}
              videoDurationBounds={videoDurationBounds}
              quickPrompt={quickPrompt}
              media={media}
              canSend={canSend}
              mediaRequirement={mediaRequirement}
              isSubmitting={isSubmitting}
              handleSendPrompt={handleSendPrompt}
              richInputRef={richInputRef}
              onDropdownOpenChange={setControlsDropdownOpen}
              skillSettings={skillSettings}
              onClearCreationSkill={creationSkill ? () => {
                clearActiveSkill(quickPrompt);
                richInputRef.current?.focus();
              } : undefined}
            />
          </div>
        ) : (
          <div className="flex min-h-9 w-full items-center gap-2">
            <button
              type="button"
              onClick={openReferencePicker}
              className="grid size-7.5 shrink-0 cursor-pointer place-items-center rounded-full text-slate-600 hover:bg-slate-100/80 hover:text-slate-900 focus-visible:outline-2 focus-visible:outline-blue-500 motion-safe:transition-colors sm:size-8 dark:text-slate-300 dark:hover:bg-white/10 dark:hover:text-white"
              aria-label={t('promptBar.uploadReference')}
              title={t('promptBar.uploadReference')}
            >
              <Plus className="size-4 stroke-[2.2]" aria-hidden="true" />
            </button>

            <div className="flex-1 min-w-0 relative z-10 overflow-x-hidden scrollbar-none no-scrollbar flex items-center">
              <RichPromptInput
                ref={richInputRef}
                variant="composer"
                expanded={false}
                singleLine={true}
                value={quickPrompt}
                onChange={handlePromptChange}
                onKeyDown={handleComposerKeyDown}
                onPasteFiles={media.handlePasteFiles}
                placeholder={
                  quickGenMode === 'video'
                    ? t('promptBar.seedancePlaceholder')
                    : effectivePlaceholder
                }
                allSubjects={media.allSubjects}
                quickRefImages={quickRefImages}
                onTriggerAtMenu={(pos, query) => {
                    media.setCursorPosition(pos);
                    media.setAtMenuQuery(query || '');
                    media.setAtMenuTrigger(media.showAtMenu && media.atMenuTrigger === 'button' ? 'button' : 'input');
                    media.setShowAtMenu(true);
                  }}
                  onCloseAtMenu={() => {
                    media.setShowAtMenu(false);
                    media.setAtMenuTrigger(null);
                  }}
              />
            </div>

            <PromptBarSendActions
              canSend={canSend}
              isSubmitting={isSubmitting}
              handleSendPrompt={handleSendPrompt}
              quickGenMode={quickGenMode}
            />
          </div>
        )}
      </div>

      <input ref={media.fileInputRef} type="file" accept={flow?.accept || fileAccept} multiple={!isDepthMode} className="hidden" onChange={media.handleFileUpload} />
      <input ref={media.createSubjectInputRef} type="file" accept="image/*" className="hidden" onChange={media.handleCreateSubject} />
      <input ref={videoFrames.firstFrameInputRef} type="file" accept="image/*" className="hidden" onChange={videoFrames.handleUploadFirstFrame} />
      <input ref={videoFrames.lastFrameInputRef} type="file" accept="image/*" className="hidden" onChange={videoFrames.handleUploadLastFrame} />
      <input ref={videoFrames.multiFrameInputRef} type="file" accept="image/*" multiple className="hidden" onChange={videoFrames.handleUploadMultiFrame} />

      {readingAttachments && <p role="status" className="mt-1 text-xs text-slate-500 dark:text-slate-400">{t('promptBar.readingAttachments')}</p>}
      {audioHasReferences && (
        <div role="status" className="mt-2 flex flex-wrap items-center gap-2 text-xs text-amber-700 dark:text-amber-300">
          <span>{AUDIO_REFERENCE_ERROR}</span>
          <button type="button" onClick={media.clearAudioReferences} className="underline underline-offset-2">{t('promptBar.removeReference')}</button>
        </div>
      )}
      {attachmentErrors.length > 0 && (
        <div className="mt-2 flex items-start gap-2 rounded-lg bg-amber-50 px-3 py-2 text-xs text-amber-900 dark:bg-amber-950/40 dark:text-amber-200">
          <ul role="alert" className="min-w-0 flex-1 space-y-1 break-words">
            {attachmentErrors.map(message => <li key={message}>{message}</li>)}
          </ul>
          <button type="button" onClick={clearAttachmentErrors} aria-label={t('promptBar.dismissReadError')} className="rounded p-0.5 hover:bg-amber-100 dark:hover:bg-amber-900">
            <X size={14} aria-hidden="true" />
          </button>
        </div>
      )}
      {collectionIssue && <p role="status" className="mt-1 text-xs text-rose-700 dark:text-rose-300">{collectionIssue}</p>}
      {toastMsg && (
        <div className="fixed bottom-6 left-1/2 -translate-x-1/2 z-[80] px-4 py-2.5 rounded-2xl bg-slate-900 text-white text-xs font-medium shadow-xl dark:bg-white dark:text-slate-950">
          {toastMsg}
        </div>
      )}
    </div>
  );
}
