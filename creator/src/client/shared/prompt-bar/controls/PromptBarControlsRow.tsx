import React, { useEffect, useRef, useState } from 'react';
import { ChevronDown, ChevronUp, Sparkles, X } from 'lucide-react';
import { AssistantSkillIcon } from '@client/shared/icons/assistant/AssistantIcons';
import { getModelCredentials } from '@client/shared/api/gatewayClient';
import { PromptBarAtMenu } from './PromptBarAtMenu';
import { agentTriggerModelName, menuLabelForModel, PromptBarModelPickerModal } from './PromptBarModelPickerModal';
import { PromptBarReasoningPill } from './PromptBarReasoningPill';
import { PromptBarParamsPill } from './PromptBarParamsPill';
import { PromptBarSkillSlots } from './PromptBarSkillSlots';
import PromptBarSkillsModal, { type SkillTabKey } from './PromptBarSkillsModal';
import { formatH3LoraChipLabel, isMiniMaxH3SelfHostUrl } from './preferences/h3LoraCatalog';
import {
  loadPromptPreferences,
  promptPreferencesChanged,
  savePromptPreferences,
  type PromptComposerPreferences,
} from '../promptBarPreferencesTypes';
import { PromptBarSkillCreatorHost, usePromptBarSkillCreator } from './PromptBarSkillCreator';
import { usePromptBarBindings } from '@client/shared/prompt-bar/PromptBarProvider';
import { useI18n } from '@client/shared/i18n';
import { ModelIcon } from '@client/shared/ui/ModelIcons';
import { CUSTOM_PICKER_CHANNEL, isPlatformCloudRoute, isPlatformPickerProvider } from '@shared/domain/models/platformRelayCatalog';
import { isPlatformEnterpriseMode } from '@client/shared/models/platformCatalog';
import { hasPlatformRelayCatalog } from '@client/shared/models/platformCatalog';
import { matchesStoredModel, usePreferenceModels } from '../hooks/usePromptBarWorkflowModels';
import { DEFAULT_MULTIMODAL_MODEL_ID, modelRouteLabel } from '@shared/domain/models/modelCatalog';
import { isMultimodalModelAvailable } from '@shared/domain/models/modelAvailability';
import { upstreamModalityModelId } from '@client/shared/models/modalityPreferences';
import type { QuickGenMode } from '@shared/domain/media/depthVideo';
import { PromptBarSendActions } from "./PromptBarSendActions";
import type { PromptBarControlsRowProps } from "./PromptBarSendActions";
import { PromptBarModeSelector } from "./PromptBarModeSelector";

export { PromptBarSendActions } from "./PromptBarSendActions";

export type { PromptBarModel, PromptBarControlsRowProps } from "./PromptBarSendActions";

function flatTriggerClass(active: boolean) {
  return `flex min-w-0 cursor-pointer items-center gap-1.5 rounded-lg px-2 text-[13.5px] sm:text-[14px] xl:text-[14.5px] font-medium transition-colors ${
    active
      ? 'bg-slate-100 text-slate-900 dark:bg-white/10 dark:text-white'
      : 'text-slate-800 hover:bg-slate-100 dark:text-slate-100 dark:hover:bg-white/10'
  }`;
}

function modalityOf(mode: QuickGenMode): 'chat' | 'image' | 'video' | 'audio' {
  if (mode === 'agent') return 'chat';
  if (mode === 'video' || mode === 'depth-video') return 'video';
  if (mode === 'audio') return 'audio';
  return 'image';
}

export const PromptBarControlsRow = React.memo(function PromptBarControlsRow(props: PromptBarControlsRowProps) {
  const promptBar = usePromptBarBindings();
  const { t } = useI18n();
  const {
    isUp,
    anyDropdownOpen = false,
    quickGenMode,
    isDepthMode,
    modeMenu,
    modeButtonClass,
    handleModeSwitch,
    setQuickVideoModel,
    setQuickVideoDuration,
    setQuickModel,
    setQuickVideoAspectId,
    setQuickVideoResolution,
    setQuickAspectId,
    setQuickQuality,
    media,
    richInputRef,
    handleSendPrompt,
    canSend,
    mediaRequirement,
    isSubmitting,
    quickVideoModel,
    quickModel,
    quickAudioModel,
    setQuickAudioModel,
    effectiveVideoMode,
    hasVideoReferences,
    setQuickVideoRefMode,
    quickVideoAspectId,
    quickVideoResolution,
    quickVideoDuration,
    quickVideoContextIrEnabled,
    setQuickVideoContextIrEnabled,
    quickAspectId,
    quickQuality,
    onClearCreationSkill,
    skillSettings,
    onDropdownOpenChange,
  } = props;

  const [isAtHovered, setIsAtHovered] = useState(false);
  const [showSkillsModal, setShowSkillsModal] = useState(false);
  const [skillsInitialTab, setSkillsInitialTab] = useState<SkillTabKey>('all');
  const [prefs, setPrefs] = useState<PromptComposerPreferences>(() => loadPromptPreferences());
  const [showModelPicker, setShowModelPicker] = useState(false);
  const [pillMenuOpen, setPillMenuOpen] = useState(false);
  const [skillSettingsOpen, setSkillSettingsOpen] = useState(false);
  const skillCreator = usePromptBarSkillCreator(richInputRef);
  const assistantModel = promptBar.useSelection((state) => state.assistantModel);
  const setAssistantModel = promptBar.useSelection((state) => state.setAssistantModel);
  const { ready, videoModels, imageModels, audioModels, multimodalModels } = usePreferenceModels();

  const skillsButtonRef = useRef<HTMLButtonElement>(null);
  const modelButtonRef = useRef<HTMLButtonElement>(null);

  const isAgent = quickGenMode === 'agent';
  const isVideo = quickGenMode === 'video' || quickGenMode === 'depth-video';
  const isAudio = quickGenMode === 'audio';
  const showReferenceControls = !isAudio && quickGenMode !== 'collect';
  const currentModelsList = isAgent ? multimodalModels : isVideo ? videoModels : isAudio ? audioModels : imageModels;
  const storedModelId = isAgent ? assistantModel : isVideo ? quickVideoModel : isAudio ? quickAudioModel : quickModel;

  useEffect(() => {
    if (!ready || quickGenMode === 'collect' || isDepthMode) return;
    const apply = isAgent ? setAssistantModel : isVideo ? setQuickVideoModel : isAudio ? setQuickAudioModel : setQuickModel;
    const retired = isAgent && !isMultimodalModelAvailable(upstreamModalityModelId('chat', storedModelId));
    if (!currentModelsList.length) {
      if (storedModelId && (!isAgent || retired || storedModelId === DEFAULT_MULTIMODAL_MODEL_ID)) apply('');
      return;
    }
    const match = currentModelsList.find(model => model.id === storedModelId)
      || currentModelsList.find(model => matchesStoredModel(model, storedModelId));
    // Keep a temporarily unavailable route selected until the user changes it.
    if (!match && isAgent && !retired && storedModelId && storedModelId !== DEFAULT_MULTIMODAL_MODEL_ID) return;
    const selection = match?.id || currentModelsList[0].id;
    if (selection !== storedModelId) apply(selection);
  }, [
    ready,
    quickGenMode,
    isDepthMode,
    isAgent,
    isVideo,
    isAudio,
    currentModelsList,
    storedModelId,
    setAssistantModel,
    setQuickVideoModel,
    setQuickAudioModel,
    setQuickModel,
  ]);

  const selected = currentModelsList.find(model => model.id === storedModelId)
    || currentModelsList.find(model => matchesStoredModel(model, storedModelId));
  const selectedModelId = selected?.id || '';
  const modelSourceId = selected?.upstreamId || selectedModelId;
  const modality = modalityOf(quickGenMode);
  const modelDisplayName = modelSourceId ? menuLabelForModel(modelSourceId, selected?.name, modality) : t('promptBar.noModel');
  const agentModelName = agentTriggerModelName(modelSourceId, selected?.name || modelDisplayName);
  const modelTitle = isAgent ? agentModelName : modelDisplayName;
  const modelTooltip = [...new Set([modelTitle, modelSourceId, modelRouteLabel(modelSourceId), selected?.name, selected?.provider].filter(Boolean))].join(' · ');

  const localMenuOpen = showSkillsModal || skillCreator.overlayOpen || showModelPicker || pillMenuOpen || skillSettingsOpen;
  useEffect(() => { onDropdownOpenChange?.(localMenuOpen); return () => onDropdownOpenChange?.(false); }, [localMenuOpen, onDropdownOpenChange]);
  useEffect(() => {
    const sync = () => setPrefs(loadPromptPreferences());
    window.addEventListener(promptPreferencesChanged, sync);
    return () => window.removeEventListener(promptPreferencesChanged, sync);
  }, []);
  const menuOpen = anyDropdownOpen || localMenuOpen || media.showAtMenu;
  const activeLora = prefs.image.lora?.trim() || '';
  const activeLoraScale = prefs.image.loraScale ?? 1.0;
  const isCloudLoraModel = /(?:h3-image|moss-image|qwen-image-2[.-]1|flux\.?2-klein)/i;
  const showActiveLoraChip = !isAgent && !isVideo && !isAudio && isCloudLoraModel.test(modelSourceId || selectedModelId) && Boolean(activeLora);
  const h3Routes = imageModels.filter((m) => isCloudLoraModel.test(m.upstreamId || m.id));
  const h3Route = h3Routes.find((m) => isPlatformCloudRoute(m.id))
    || h3Routes.find((m) => isMiniMaxH3SelfHostUrl(getModelCredentials(m.id).baseUrl))
    || h3Routes[0];
  const candidateLoraBase = getModelCredentials(h3Route?.id || selectedModelId).baseUrl;
  const loraBaseUrl = isMiniMaxH3SelfHostUrl(candidateLoraBase) ? candidateLoraBase : undefined;

  const handleApplyLora = (alias: string, scale: number, examplePrompt?: string) => {
    const nextPrefs: PromptComposerPreferences = {
      ...loadPromptPreferences(),
      image: { ...loadPromptPreferences().image, lora: alias, loraScale: scale },
    };
    savePromptPreferences(nextPrefs);
    if (quickGenMode !== 'image') handleModeSwitch('image');
    if (h3Route && !isCloudLoraModel.test(modelSourceId || selectedModelId) && quickModel !== h3Route.id) setQuickModel(h3Route.id);
    if (examplePrompt) promptBar.readState().setQuickPrompt(examplePrompt);
    richInputRef.current?.focus();
  };

  const handleClearLora = () => {
    const current = loadPromptPreferences();
    savePromptPreferences({ ...current, image: { ...current.image, lora: undefined } });
  };

  return (
    <div className={`relative mt-auto flex select-none flex-wrap items-center gap-1.5 pt-1 sm:gap-2 sm:pt-1.5 ${menuOpen ? 'z-40' : 'z-10'}`}>
      <div className="flex shrink-0 items-center gap-1.5 sm:gap-2">
        <PromptBarModeSelector
          isUp={isUp}
          quickGenMode={quickGenMode}
          isOpen={modeMenu.isOpen}
          onToggle={modeMenu.toggle}
          menuRef={modeMenu.ref}
          modeButtonClass={modeButtonClass}
          onSelectMode={handleModeSwitch}
        />

        {quickGenMode !== 'collect' && (
          <div className="relative flex items-center gap-1.5">
            <button
              ref={skillsButtonRef}
              type="button"
              onClick={() => {
                setSkillsInitialTab('all');
                setShowSkillsModal(!showSkillsModal);
              }}
              className={`${flatTriggerClass(showSkillsModal)} h-8.5 sm:h-9 shrink-0`}
              title={t('promptBar.selectSkills')}
            >
              <AssistantSkillIcon className="h-4 w-4 shrink-0 text-current" />
              <span>{t('sidebar.skills')}</span>
              <ChevronDown className="h-3.5 w-3.5 shrink-0" />
            </button>
            {showActiveLoraChip && (
              <div className="inline-flex h-7 items-center gap-1 rounded-full bg-blue-500/10 pl-2 pr-1 text-[12px] font-medium text-blue-600 dark:bg-blue-500/20 dark:text-blue-300">
                <button
                  type="button"
                  onClick={() => {
                    setSkillsInitialTab('lora');
                    setShowSkillsModal(true);
                  }}
                  className="inline-flex cursor-pointer items-center gap-1 hover:opacity-80"
                  title="点击切换 LoRA"
                >
                  <Sparkles className="h-3 w-3 shrink-0" />
                  <span className="max-w-[128px] truncate">LoRA · {formatH3LoraChipLabel(activeLora, activeLoraScale)}</span>
                </button>
                <button
                  type="button"
                  onClick={handleClearLora}
                  aria-label="取消使用 LoRA"
                  title="切回原版底模"
                  className="flex h-4 w-4 cursor-pointer items-center justify-center rounded-full hover:bg-blue-500/20"
                >
                  <X className="h-3 w-3" />
                </button>
              </div>
            )}
            <PromptBarSkillsModal
              isOpen={showSkillsModal}
              initialTab={skillsInitialTab}
              loraBaseUrl={loraBaseUrl}
              onClose={() => setShowSkillsModal(false)}
              triggerRef={skillsButtonRef}
              isUp={isUp}
              onUseSkill={skillCreator.useSkill}
              onClearCreationSkill={onClearCreationSkill}
              onApplyLora={handleApplyLora}
              onAgentCreate={skillCreator.openAgentCreate}
              onManualCreate={skillCreator.openManualCreate}
              onUploadFiles={skillCreator.uploadFiles}
            />
          </div>
        )}

        {skillSettings && quickGenMode === 'agent' && (
          <PromptBarSkillSlots
            {...skillSettings}
            isUp={isUp}
            onOpenChange={setSkillSettingsOpen}
          />
        )}

        <div className={showReferenceControls ? 'relative' : 'hidden'} ref={media.atMenuButtonRef}>
          <button
            type="button"
            aria-label={t('promptBar.referenceSubjects')}
            onClick={() => {
              setIsAtHovered(false);
              if (media.showAtMenu) {
                media.setShowAtMenu(false);
                media.setAtMenuTrigger?.(null);
              } else {
                richInputRef.current?.insertAtSymbol();
                media.setAtMenuTrigger?.('button');
                media.setShowAtMenu(true);
              }
              richInputRef.current?.focus();
            }}
            onMouseEnter={() => setIsAtHovered(true)}
            onMouseLeave={() => setIsAtHovered(false)}
            className={`flex h-7.5 w-7.5 shrink-0 cursor-pointer items-center justify-center rounded-full transition-all active:scale-95 sm:h-8 sm:w-8 ${
              media.showAtMenu
                ? 'bg-slate-100 text-slate-900 dark:bg-white/20 dark:text-white'
                : 'bg-transparent text-slate-600 hover:bg-slate-100/80 hover:text-slate-900 dark:text-slate-300 dark:hover:bg-white/10 dark:hover:text-white'
            }`}
          >
            <span className="select-none text-[15px] font-medium leading-none text-slate-700 dark:text-slate-200">@</span>
          </button>
          {isAtHovered && !media.showAtMenu && (
            <div role="tooltip" className={`pointer-events-none absolute left-1/2 z-50 w-64 max-w-[calc(100vw-2rem)] -translate-x-1/2 rounded-2xl border border-slate-200 bg-white p-3 text-left text-slate-700 shadow-[0_12px_28px_rgba(0,0,0,0.12)] sm:left-0 sm:translate-x-0 dark:border-white/10 dark:bg-[#18191c] dark:text-slate-200 ${isUp ? 'bottom-full mb-2.5' : 'top-full mt-2.5'}`}>
              <div className="mb-1 text-[13px] font-semibold">{t('promptBar.referenceSubjects')}</div>
              <div className="text-xs font-normal leading-relaxed text-slate-500 dark:text-slate-400">{t('promptBar.referenceHelp')}</div>
            </div>
          )}
          {media.showAtMenu && media.atMenuTrigger === 'button' && (
            <PromptBarAtMenu
              atMenuRef={media.atMenuRef}
              anchorRef={media.atMenuButtonRef}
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
        </div>
      </div>

      {quickGenMode !== 'collect' && <div className="ml-auto flex min-w-0 max-w-full flex-wrap items-center justify-end gap-1">
        {!isDepthMode && <div className="relative min-w-0 max-w-full">
          <button
            ref={modelButtonRef}
            aria-haspopup="dialog"
            aria-expanded={showModelPicker}
            type="button"
            onClick={() => setShowModelPicker(!showModelPicker)}
            className={`${flatTriggerClass(showModelPicker)} min-h-8.5 sm:min-h-9 max-w-[min(300px,100%)] py-1`}
            title={selectedModelId ? t('promptBar.currentModel', { model: modelTooltip }) : t('promptBar.noModel')}
          >
            {(modelSourceId || selectedModelId) && (
              <ModelIcon modelId={modelSourceId || selectedModelId} monochrome className="h-4 w-4 shrink-0 object-contain" />
            )}
            <span className="min-w-0 text-left leading-tight [overflow-wrap:anywhere]">{isAgent && modelSourceId ? agentModelName : modelDisplayName}</span>
            {hasPlatformRelayCatalog()
              && !isPlatformEnterpriseMode()
              && Boolean(selectedModelId)
              && !isPlatformCloudRoute(selectedModelId)
              && !isPlatformPickerProvider(selected?.provider) && (
              <span className="shrink-0 rounded bg-slate-100 px-1.5 py-0.5 text-[10.5px] font-medium leading-none text-slate-500 dark:bg-white/[0.08] dark:text-zinc-300">
                {CUSTOM_PICKER_CHANNEL}
              </span>
            )}
            {showModelPicker ? <ChevronUp className="h-3.5 w-3.5 shrink-0" /> : <ChevronDown className="h-3.5 w-3.5 shrink-0" />}
          </button>
          <PromptBarModelPickerModal
            isOpen={showModelPicker}
            onClose={() => setShowModelPicker(false)}
            triggerRef={modelButtonRef}
            isUp={false}
            models={currentModelsList}
            selectedModelId={selectedModelId}
            modalityKind={modality}
            onSelectModel={(modelId) => {
              if (isAgent) setAssistantModel(modelId);
              else if (isVideo) setQuickVideoModel(modelId);
              else if (isAudio) setQuickAudioModel(modelId);
              else setQuickModel(modelId);
            }}
          />
        </div>}

        {isAgent ? (
          <PromptBarReasoningPill assistantModel={selectedModelId || modelSourceId} isUp={false} onOpenChange={setPillMenuOpen} />
        ) : (
          <PromptBarParamsPill
            isUp={isUp}
            quickGenMode={quickGenMode}
            modelId={selectedModelId}
            supportedAspectRatios={selected?.supportedAspectRatios}
            supportedResolutions={selected?.supportedResolutions}
            quickVideoRefMode={effectiveVideoMode}
            hasVideoReferences={hasVideoReferences}
            quickVideoAspectId={quickVideoAspectId}
            quickVideoResolution={quickVideoResolution}
            quickVideoDuration={quickVideoDuration}
            quickVideoContextIrEnabled={quickVideoContextIrEnabled}
            setQuickVideoContextIrEnabled={setQuickVideoContextIrEnabled}
            setQuickVideoRefMode={setQuickVideoRefMode}
            setQuickVideoAspectId={setQuickVideoAspectId}
            setQuickVideoResolution={setQuickVideoResolution}
            setQuickVideoDuration={setQuickVideoDuration}
            quickAspectId={quickAspectId}
            quickQuality={quickQuality}
            setQuickAspectId={setQuickAspectId}
            setQuickQuality={setQuickQuality}
            onOpenChange={setPillMenuOpen}
          />
        )}
      </div>}

      <div className={`${quickGenMode === 'collect' ? 'ml-auto ' : ''}flex shrink-0 items-center`}>
        <PromptBarSendActions
          canSend={canSend}
          mediaRequirement={mediaRequirement}
          isSubmitting={isSubmitting}
          handleSendPrompt={handleSendPrompt}
          quickGenMode={quickGenMode}
        />
      </div>

      <PromptBarSkillCreatorHost creator={skillCreator} />
    </div>
  );
});
