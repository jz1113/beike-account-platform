import './settingsWorkspace.css';
import { clearQueuedSettingsSection, peekQueuedSettingsSection, SETTINGS_NAV_ITEMS, type SettingsNavSection } from './model/settingsNavigation';
import { useI18n, type Translator } from '@client/shared/i18n';
import { useState, useEffect, useCallback } from 'react';
import { useToast } from '@client/shared/hooks/useToast';
import {
  AudioLines, HardDrive, Languages, MessageSquare,
  Palette, Plug, Video, X,
} from 'lucide-react';
import { useAuthSession } from '@client/shared/hooks/useAuthSession';
import { useAppStore } from '@client/store';
import { workflowModelRouteId } from '@shared/domain/models/workflowModels';
import ApiServicesTab from './tabs/ApiServicesTab';
import type { ModelChannel } from './application/modelManagement';
import AddModelModal from './components/models/AddModelModal';
import { useSettingsConfig } from './hooks/useSettingsConfig';
import { useCustomModels } from './hooks/useCustomModels';
import { useSettingsDialogFocus } from './hooks/useApiProviders';
import { ModalityHubView } from './components/modality/ModalityHubView';
import { MODALITY_STORAGE_KEY_PREFIX, readEffectiveModalityModels } from '@client/shared/models/modalityPreferences';
import { getPlatformCatalogItemsForModality } from '@client/shared/models/platformCatalog';
import { modelDisplayIdentity } from '@client/shared/models/modelDisplayNames';
import { isModelAvailableForModality } from '@shared/domain/models/modelAvailability';
import { groupModalityModels } from './model/modalityMeta';
import type { ModalityKind } from './application/modalityModelStorage';
import { confirmAction } from '@client/shared/utils/confirmAction';

const SECTION_ICONS = {
  api: Plug,
  chat: MessageSquare,
  image: Palette,
  video: Video,
  voice: AudioLines,
  storage: HardDrive,
  language: Languages,
} satisfies Record<SettingsNavSection, typeof Plug>;

function SettingsSidebar({
  navSection,
  setNavSection,
  modalityCounts,
  items,
}: {
  navSection: SettingsNavSection;
  setNavSection: (section: SettingsNavSection) => void;
  modalityCounts?: Partial<Record<SettingsNavSection, number>>;
  items: readonly SettingsNavSection[];
}) {
  const { t } = useI18n();

  return (
    <aside data-settings-sidebar className="settings-sidebar hidden md:flex w-52 xl:w-56 shrink-0 h-full flex-col overflow-hidden">
      <div className="px-4 pt-5 pb-2">
        <div className="px-2 text-[var(--settings-muted)] dark:text-[var(--settings-text)]">{t('settings.globalSettings')}</div>
      </div>
      <div className="flex-1 overflow-y-auto px-3 py-2 space-y-0.5">
        {items.map((id) => {
          const Icon = SECTION_ICONS[id];
          const active = navSection === id;
          const countBadge = modalityCounts?.[id];
          const displayLabel = t(`settings.nav.${id}`);
          return (
            <button
              key={id}
              type="button"
              aria-current={active ? 'page' : undefined}
              onClick={() => setNavSection(id)}
              className="w-full px-2.5 py-2 flex items-center justify-between gap-2"
            >
              <span className="flex items-center gap-2.5 min-w-0">
                <Icon className="w-4 h-4 shrink-0" />
                <span className="truncate">{displayLabel}</span>
              </span>
              {countBadge !== undefined ? (
                <span title={t('settings.configuredModelCount')} className="settings-sidebar-badge text-slate-500 dark:text-slate-400">{countBadge}</span>
              ) : null}
            </button>
          );
        })}
      </div>
    </aside>
  );
}

function useSettingsLeaveGuard(dirty: boolean, leave: () => void, busy: boolean, showToast: (message: string) => void, t: Translator) {
  const requestLeave = useCallback((navigate: () => void) => {
    if (busy) { showToast(t('settings.saveInProgress')); return; }
    if (!dirty) { navigate(); return; }
    void confirmAction(t('settings.unsavedChanges')).then((confirmed) => {
      if (confirmed) navigate();
    });
  }, [dirty, busy, showToast, t]);
  useEffect(() => {
    if (!dirty && !busy) return;
    const handleBeforeUnload = (event: BeforeUnloadEvent) => {
      event.preventDefault();
      event.returnValue = '';
    };
    const handleNavigation = (event: Event) => {
      event.preventDefault();
      requestLeave((event as CustomEvent<{ navigate: () => void }>).detail.navigate);
    };
    window.addEventListener('beforeunload', handleBeforeUnload);
    window.addEventListener('app:before-navigate', handleNavigation);
    return () => {
      window.removeEventListener('beforeunload', handleBeforeUnload);
      window.removeEventListener('app:before-navigate', handleNavigation);
    };
  }, [dirty, busy, requestLeave]);
  return useCallback(() => requestLeave(leave), [requestLeave, leave]);
}

function readModalityCounts(): Partial<Record<SettingsNavSection, number>> {
  const kinds: ModalityKind[] = ['chat', 'image', 'video', 'voice'];
  return Object.fromEntries(kinds.map(kind => {
    const { models } = readEffectiveModalityModels(kind);
    const modelIds = [...groupModalityModels(kind, models).keys(),
      ...getPlatformCatalogItemsForModality(kind).map(item => item.modelId).filter(id => isModelAvailableForModality(kind, id))];
    return [kind, new Set(modelIds.map(modelDisplayIdentity)).size];
  }));
}

interface Props {
  onBack?: () => void;
}

export default function SettingsWorkspaceView({ onBack }: Props) {
  const backFromSettings = useAppStore(s => s.backFromSettings);

  const leaveSettings = useCallback(() => {
    if (onBack) {
      onBack();
    } else {
      backFromSettings();
    }
  }, [onBack, backFromSettings]);

  const { message: toastMsg, show: showToast } = useToast();
  const { user } = useAuthSession();
  // 企业融合模式下对象存储由平台统一托管，不再展示冲突的云端存储 tab；仅个人模式的平台管理员可见
  const isPlatformAdmin = user?.role === 'admin';
  const storageAllowed = isPlatformAdmin && !user?.enterpriseMode;
  const visibleNavItems = SETTINGS_NAV_ITEMS.filter((id) => id !== 'storage' || storageAllowed);

  const [navSection, setNavSection] = useState<SettingsNavSection>(() => {
    const queued = peekQueuedSettingsSection();
    if (queued && (queued !== 'storage' || storageAllowed)) return queued;
    return 'api';
  });
  useEffect(() => {
    clearQueuedSettingsSection();
  }, []);

  // 默认聚焦个人 API Key（BYOK / 统一算力 Key），企业网关介绍不再作为落地页重复展示
  const [selectedServiceId, setSelectedServiceId] = useState<string>('platform_relay');
  const [serviceSearch, setServiceSearch] = useState('');

  const config = useSettingsConfig({ isOpen: true, showToast });
  const models = useCustomModels({
    isOpen: true,
    showToast,
  });

  const [isAddingModelModalOpen, setIsAddingModelModalOpen] = useState(false);
  const [modalityHeaderActions, setModalityHeaderActions] = useState<HTMLDivElement | null>(null);
  const [addingChannel, setAddingChannel] = useState<ModelChannel>('comfly');
  const busy = config.isSavingConfig || config.isMigratingStorage;
  const { t, locale, locales, setLocale, localeLoadFailed } = useI18n();
  const handleBackToApp = useSettingsLeaveGuard(config.hasUnsavedChanges, leaveSettings, busy, showToast, t);
  const dialogRef = useSettingsDialogFocus<HTMLDivElement>(true);
  const changeSection = (section: SettingsNavSection) => {
    if (busy) { showToast(t('settings.saveInProgress')); return; }
    setNavSection(section);
  };
  const changeService = (setter: (id: string) => void, id: string) => {
    if (busy) { showToast(t('settings.saveInProgress')); return; }
    setter(id);
  };
  useEffect(() => {
    const handleKeyDown = (event: KeyboardEvent) => {
      if (event.key !== 'Escape' || event.defaultPrevented) return;
      if (isAddingModelModalOpen) { event.preventDefault(); setIsAddingModelModalOpen(false); return; }
      const target = event.target as HTMLElement | null;
      if (target?.closest('dialog[open], input, textarea, select, [contenteditable="true"]')) return;
      event.preventDefault(); handleBackToApp();
    };
    window.addEventListener('keydown', handleKeyDown);
    return () => window.removeEventListener('keydown', handleKeyDown);
  }, [handleBackToApp, isAddingModelModalOpen]);
  const openAddModel = (channel: ModelChannel) => { setAddingChannel(channel); setIsAddingModelModalOpen(true); };
  const activeTitle = t(`settings.nav.${navSection}`);

  const [modalityCounts, setModalityCounts] = useState(readModalityCounts);
  useEffect(() => {
    let active = true;
    const refresh = () => queueMicrotask(() => {
      if (active) setModalityCounts(readModalityCounts());
    });
    const onStorage = (event: StorageEvent) => {
      if (!event.key || event.key.startsWith(MODALITY_STORAGE_KEY_PREFIX)) refresh();
    };
    window.addEventListener('models_updated', refresh);
    window.addEventListener('modality_models_updated', refresh);
    window.addEventListener('storage', onStorage);
    return () => {
      active = false;
      window.removeEventListener('models_updated', refresh);
      window.removeEventListener('modality_models_updated', refresh);
      window.removeEventListener('storage', onStorage);
    };
  }, []);

  const storageOpen = navSection === 'storage';
  const modalityOpen = navSection === 'chat' || navSection === 'image' || navSection === 'video' || navSection === 'voice';

  return (
    <div className="settings-workspace fixed inset-0 z-[80] flex items-center justify-center p-4 text-slate-900 font-sans sm:p-8" role="presentation">
      <button type="button" aria-label={t('settings.closeSettings')} className="absolute inset-0 bg-slate-950/25 dark:bg-black/60" onClick={handleBackToApp} />
      {toastMsg && (
        <div role="status" aria-live="polite" className="max-w-[calc(100%-2rem)] break-words absolute top-4 left-1/2 -translate-x-1/2 z-50 px-4 py-2 rounded-xl bg-slate-900 text-white text-xs font-semibold shadow-xl flex items-center gap-2 border border-slate-700 animate-fade-in dark:bg-white dark:text-slate-950">
          <span>{toastMsg}</span>
        </div>
      )}
      <div ref={dialogRef} tabIndex={-1} role="dialog" aria-modal="true" aria-label={t('settings.dialog')} className="settings-shell relative flex h-[min(760px,calc(100%-64px))] w-[min(1120px,calc(100%-64px))] overflow-hidden rounded-[20px] border border-slate-200/80 bg-white shadow-2xl dark:border-white/[0.08] dark:bg-[#141416]">
        <button type="button" data-initial-focus onClick={handleBackToApp} aria-label={t('common.close')} className="absolute right-4 top-4 z-30 flex h-8 w-8 items-center justify-center rounded-full text-slate-500 hover:bg-white hover:text-slate-900 dark:text-slate-400 dark:hover:bg-white/10 dark:hover:text-[var(--settings-text)]">
          <X className="h-4 w-4" />
        </button>
        <SettingsSidebar navSection={navSection} setNavSection={changeSection} modalityCounts={modalityCounts} items={visibleNavItems} />
        <main className="flex-1 min-w-0 h-full flex flex-col bg-white overflow-hidden relative z-10 dark:bg-[#141416]">
          <div className="h-16 px-4 sm:px-6 md:px-8 border-b border-slate-100 bg-white flex items-center gap-2 shrink-0 dark:border-white/[0.08] dark:bg-[#161619]">
            <h1 className={`shrink text-base sm:text-lg font-semibold text-slate-900 tracking-tight truncate dark:text-[var(--settings-text)] ${modalityOpen ? '' : 'pr-10'}`}>{activeTitle}</h1>
            {modalityOpen && <div ref={setModalityHeaderActions} className="ml-auto min-w-0 pr-10" />}
          </div>
          <div className="md:hidden px-4 py-3 border-b border-slate-100 flex items-center gap-2 dark:border-white/[0.08]">
            <select aria-label={t('settings.section')} value={navSection} onChange={event => changeSection(event.target.value as SettingsNavSection)} className="flex-1 min-w-0 rounded-lg border border-slate-200 bg-white p-2 text-xs dark:border-white/10 dark:bg-[#151518] dark:text-[var(--settings-text)]">
              {visibleNavItems.map(id => <option key={id} value={id}>{t(`settings.nav.${id}`)}</option>)}
            </select>
          </div>
          {!config.configLoaded && (navSection === 'api' || storageOpen) && <div role={config.configLoadError ? 'alert' : 'status'} className="px-5 py-3 text-xs text-slate-600 border-b border-slate-100 dark:text-slate-300 dark:border-white/10">
            {config.configLoadError || t('settings.loadingConfig')}
            {config.configLoadError && <button type="button" onClick={() => void config.reloadConfig()} className="ml-3 text-indigo-600">{t('common.reload')}</button>}
          </div>}
          {navSection === 'language' ? (
            <section className="space-y-4 p-5" aria-label={t('settings.interfaceLanguage')}>
              <p>{t('settings.interfaceLanguageDesc')}</p>
              {localeLoadFailed && <p role="alert">{t('settings.languageLoadFailed')}</p>}
              <div className="flex flex-wrap gap-2">
                {locales.map((option) => (
                  <button key={option.id} type="button" lang={option.id} aria-pressed={option.id === locale}
                    onClick={() => void setLocale(option.id)}
                    className="rounded-md border px-3 py-2 aria-pressed:border-blue-500 aria-pressed:text-blue-600 dark:aria-pressed:text-blue-300">
                    {option.nativeLabel}
                  </button>
                ))}
              </div>
            </section>
          ) : navSection === 'api' || storageOpen ? (
            <div className="flex-1 min-h-0 flex flex-col overflow-hidden @container/settings-modal bg-white dark:bg-[#141416]">
              <div className="flex-1 min-h-0 flex overflow-hidden">
                <ApiServicesTab config={config} models={models} group={storageOpen ? 'storage' : 'all'}
                  selectedServiceId={storageOpen ? 'cloud_storage' : selectedServiceId}
                  setSelectedServiceId={id => changeService(setSelectedServiceId, id)}
                  serviceSearch={serviceSearch} setServiceSearch={setServiceSearch}
                  onAddModel={openAddModel} showToast={showToast} />
              </div>
            </div>
          ) : (
            <div className="flex-1 overflow-y-auto min-h-0 settings-page-scroll p-4 sm:p-6 lg:p-8">
              <div className="settings-page-content w-full min-w-0">
                {modalityOpen && (
                  <ModalityHubView
                    key={navSection}
                    kind={navSection as ModalityKind}
                    showToast={showToast}
                    headerActions={modalityHeaderActions}
                    onOpenApi={() => changeSection('api')}
                  />
                )}
              </div>
            </div>
          )}
        </main>
      </div>

      {isAddingModelModalOpen && <AddModelModal
        initialChannel={addingChannel}
        existingRouteIds={new Set(models.customModels.map(workflowModelRouteId))}
        onClose={() => setIsAddingModelModalOpen(false)}
        onAdd={models.handleAddCustomModel}
      />}
    </div>
  );
}
