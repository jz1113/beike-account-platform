import { registerRefMediaKind } from '@client/shared/media/refMediaRegistry';
import { loadPromptPreferences, savePromptPreferences, restoreImagePromptOptions } from '@client/shared/prompt-bar/promptBarPreferencesTypes';
import { Suspense, useEffect, useRef, useState, type DragEventHandler, type ReactNode } from 'react';
import { useAppStore } from '@client/store';
import { useAppTheme } from '@client/shared/hooks/useAppTheme';
import { useSafeTimeout, useViewVisibility } from '@client/shared/hooks/useSafeTimeout';
import { useToast } from '@client/shared/hooks/useToast';
import { useI18n } from '@client/shared/i18n';
import { modalityPickerSelections } from '@client/shared/models/modalityPreferences';
import { getEnabledImageModelsFromSettings, getEnabledVideoModelsFromSettings } from '@client/shared/models/modelPreferences';
import PromptActionBar from '@client/shared/prompt-bar/PromptActionBar';
import InspirationFeed from './components/inspiration/InspirationFeed';
import { inspirationComposerState, type InspirationUseOptions } from "./application/inspirationItem";

interface Props {
  homeMode: 'generate' | 'canvas';
  setHomeMode: (mode: 'generate' | 'canvas') => void;
  recentProjects?: ReactNode;
}

export default function HomePage({
  recentProjects,
  homeMode,
  setHomeMode,
}: Props) {

  const { t } = useI18n();
  const { backgroundStyle } = useAppTheme();
  const backgroundClass = backgroundStyle === 'clean' ? 'bg-[#f8fafc] dark:bg-[#121214]' : 'bg-transparent';
  const composerDrop = useRef<DragEventHandler<HTMLDivElement>>(null);
  const visible = useViewVisibility();
  const quickGenMode = useAppStore(state => state.quickGenMode);
  const { message: inspirationNotice, show: showInspirationNotice, clear: clearInspirationNotice } = useToast(6000);
  const { setSafeTimeout } = useSafeTimeout();
  const heading = t(`home.heading.${homeMode === 'canvas' ? 'canvas' : quickGenMode}`);
  const inputPlaceholder = quickGenMode === 'agent' || quickGenMode === 'image' || quickGenMode === 'video' || quickGenMode === 'audio'
    ? t(`home.placeholder.${quickGenMode}`) : undefined;
  const regionLabel = homeMode === 'canvas' ? t('home.canvasRegion') : t(quickGenMode === 'agent' ? 'home.agentRegion' : 'home.creationRegion');
  const [canvasVisited, setCanvasVisited] = useState(homeMode === 'canvas');
  useEffect(() => {
    if (homeMode === 'canvas') setCanvasVisited(true);
  }, [homeMode]);
  const modePanel = useRef<HTMLDivElement>(null);
  useEffect(() => {
    if (visible && useAppStore.getState().previousView === 'canvas') {
      modePanel.current?.focus();
    } else if (visible && useAppStore.getState().previousView === 'asset_library') {
      const frame = requestAnimationFrame(() => modePanel.current?.querySelector<HTMLElement>('[contenteditable="true"]')?.focus());
      return () => cancelAnimationFrame(frame);
    }
  }, [visible]);

  const handleUsePrompt = (prompt: string, opts: InspirationUseOptions) => {
    clearInspirationNotice();
    restoreImagePromptOptions(opts.imageGenerationQuality, opts.inferenceStrength);
    if (opts.mediaType === 'video') {
      const prefs = loadPromptPreferences();
      savePromptPreferences({ ...prefs, video: { ...prefs.video, generateAudio: opts.generateAudio ?? Boolean(opts.referenceAudioUrls?.length) } });
    }
    for (const url of opts.referenceVideoUrls ?? []) registerRefMediaKind(url, 'video');
    useAppStore.getState().invalidatePromptAttachments();
    const patch = inspirationComposerState(prompt, undefined, opts);
    const kind = patch.quickGenMode === 'video' ? 'video' : 'image';
    const modelKey = kind === 'video' ? 'quickVideoModel' : 'quickModel';
    const requestedModel = patch[modelKey];
    if (requestedModel) {
      const choices: { id: string; entryId?: string; modelId?: string }[] = modalityPickerSelections(kind)
        ?? (kind === 'video' ? getEnabledVideoModelsFromSettings() : getEnabledImageModelsFromSettings());
      const matching = opts.modelRouteKey
        ? choices.filter(model => (model.entryId ?? model.id) === opts.modelRouteKey)
        : choices.filter(model => model.id === requestedModel || model.modelId === requestedModel);
      const currentModel = useAppStore.getState()[modelKey];
      const selected = matching.find(model => model.id === currentModel) || matching[0];
      if (selected) patch[modelKey] = selected.id;
      else {
        delete patch[modelKey];
        showInspirationNotice(t(currentModel ? 'home.modelUnavailableKeep' : 'home.modelUnavailableChoose', { model: requestedModel }));
      }
    }
    setHomeMode('generate');
    useAppStore.setState(patch);
    setSafeTimeout(() => {
      const panel = modePanel.current;
      panel?.querySelector<HTMLElement>('[contenteditable="true"]')?.focus({ preventScroll: true });
      panel?.closest('[data-hub-scroll]')?.scrollTo({ top: 0 });
    }, 0);
  };

  return (
    <div
      data-hub-scroll
      onDrop={event => {
        if (!event.dataTransfer.files.length) return;
        event.preventDefault();
        // React portals also bubble here, even though their DOM is outside the homepage.
        if (event.target instanceof Node && event.currentTarget.contains(event.target)) composerDrop.current?.(event);
      }}
      className={`flex-1 min-w-0 w-full overflow-y-auto [scrollbar-gutter:stable] text-slate-900 dark:text-slate-100 select-none pb-16 relative ${backgroundClass}`}
    >
      <div className={`relative w-full px-4 pb-5 sm:px-6 lg:px-8 2xl:px-10 ${homeMode === 'generate' ? 'pt-5 sm:pt-6' : 'pt-4 sm:pt-5'}`}>
        <section className={`mx-auto w-full ${homeMode === 'generate' ? 'max-w-[980px] xl:max-w-[1060px] 2xl:max-w-[1240px]' : 'max-w-6xl xl:max-w-[1240px]'}`}>
          <h1 className="relative z-20 mb-6 text-[26px] font-semibold tracking-tight text-slate-950 dark:text-white sm:text-[30px] xl:text-[33px] 2xl:text-[36px]">
            {heading}
          </h1>

          <div ref={modePanel} id="home-mode-panel" role="region" tabIndex={-1} aria-label={regionLabel} className={`rounded-3xl ${homeMode === 'canvas' ? 'outline-none' : ''}`}>
            {homeMode === 'generate' && (
              <div className="relative z-30">
                <PromptActionBar homeComposer pageDropHandlerRef={composerDrop} inputPlaceholder={inputPlaceholder} />
                {inspirationNotice && <p role="status" className="mt-3 px-2 text-sm text-amber-700 dark:text-amber-300">{inspirationNotice}</p>}
              </div>
            )}
            {(homeMode === 'canvas' || canvasVisited) && (
              <div aria-hidden={homeMode !== 'canvas'} inert={homeMode !== 'canvas'} className={homeMode === 'canvas' ? 'relative z-20' : 'hidden'}>
                <Suspense fallback={<p role="status" className="text-sm text-slate-500">{t('canvas.loadingProjects')}</p>}>
                  {recentProjects}
                </Suspense>
              </div>
            )}
          </div>
        </section>

        <div className="relative z-0 mt-10 w-full">
          <InspirationFeed onUsePrompt={handleUsePrompt} />
        </div>
      </div>

    </div>
  );
}
