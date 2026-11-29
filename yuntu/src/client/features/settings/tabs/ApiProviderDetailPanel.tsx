import { apiProviderDisplayName, type ApiProvider, type ConnectionTestRecord } from '@client/features/settings/model/apiProviders';
import { useI18n } from '@client/shared/i18n';
import { ArrowLeft, Plus, Trash2 } from 'lucide-react';
import { useEffect, useRef, useState } from 'react';
import { ProviderAvatarBar, ProviderBasicConfigCard, ProviderBrandAvatar, cleanProviderDescription } from '../components/providers/ProviderBasicConfigCard';
import { ProviderModelDiscovery } from '../components/providers/ProviderModelDiscovery';
import { supportsModelDiscovery } from '../model/providerModelDiscovery';
import { ProviderShowcaseCard } from '../components/providers/ProviderShowcaseCard';

interface ApiProviderDetailPanelProps {
  provider: ApiProvider;
  onUpdateProvider: (updates: Partial<ApiProvider>) => void;
  onSaveProvider: () => Promise<boolean>;
  onRemoveProvider: (id: string) => void;
  onTestProvider: () => void;
  onAddModel: () => void;
  isTesting: boolean;
  isSaving: boolean;
  testOutcome?: ConnectionTestRecord;
}

export function ApiProviderDetailPanel({
  provider,
  onUpdateProvider,
  onSaveProvider,
  onRemoveProvider,
  onTestProvider,
  onAddModel,
  isTesting,
  isSaving,
  testOutcome,
}: ApiProviderDetailPanelProps) {
  const { t } = useI18n();
  const [isEditing, setIsEditing] = useState(false);
  const [confirmDeleteOpen, setConfirmDeleteOpen] = useState(false);
  const backButtonRef = useRef<HTMLButtonElement>(null);

  // 切换左侧服务商时回到展示卡片模式并收起移除确认
  useEffect(() => {
    setIsEditing(false);
    setConfirmDeleteOpen(false);
  }, [provider.id]);

  useEffect(() => {
    if (isEditing) backButtonRef.current?.focus();
  }, [isEditing]);

  const handleConfirmRemove = () => {
    onRemoveProvider(provider.id);
    setConfirmDeleteOpen(false);
  };

  const handleSaveAndReturn = async () => {
    if (await onSaveProvider()) {
      setIsEditing(false);
    }
  };

  if (!isEditing) {
    return (
      <ProviderShowcaseCard
        provider={provider}
        onEdit={() => setIsEditing(true)}
        onToggleEnabled={() => onUpdateProvider({ enabled: !provider.enabled })}
      />
    );
  }

  return (
    <fieldset disabled={isSaving} className="m-0 min-w-0 w-full space-y-5 border-0 p-0">
      {/* 返回展示卡片按钮 */}
      <div>
        <button
          ref={backButtonRef}
          type="button"
          onClick={() => setIsEditing(false)}
          className="inline-flex items-center gap-1.5 rounded-lg px-2 py-1 -ml-2 text-xs font-medium text-slate-500 hover:bg-slate-100 hover:text-slate-900 dark:text-slate-400 dark:hover:bg-white/[0.06] dark:hover:text-[var(--settings-text)] transition-colors cursor-pointer"
        >
          <ArrowLeft className="w-3.5 h-3.5" />
          <span>{t('settings.provider.backToCard')}</span>
        </button>
      </div>

      {/* 顶部 Header：单头像 + 标题 + 内联头像操作 + 开关 */}
      <div className="flex flex-col gap-3 pb-3.5 border-b border-slate-200/80 dark:border-white/10">
        <div className="flex flex-col sm:flex-row sm:items-center justify-between gap-3">
          <div className="flex items-center gap-3 min-w-0">
            <ProviderBrandAvatar provider={provider} size="lg" />
            <div className="min-w-0">
              <h2 className="text-base font-bold text-slate-900 dark:text-[var(--settings-text)] truncate">
                {apiProviderDisplayName(provider, t)}
              </h2>
              {provider.description && (
                <p className="text-xs text-slate-400 dark:text-slate-500 truncate mt-0.5">
                  {cleanProviderDescription(provider.description) || provider.description}
                </p>
              )}
            </div>
          </div>

          {/* 整个服务商启用开关 */}
          <div className="flex items-center gap-2.5 self-end sm:self-center">
            <button
              type="button"
              onClick={onAddModel}
              className="inline-flex items-center gap-1 rounded-lg border border-slate-200 px-2 py-1 text-xs font-medium dark:border-white/10 cursor-pointer"
            >
              <Plus aria-hidden size={14} />{t('settings.manualModel.open')}
            </button>
            <span className="text-xs text-slate-500 dark:text-slate-400 font-medium">
              {t(provider.enabled ? 'settings.api.providerEnabled' : 'settings.api.providerDisabled')}
            </span>
            <button
              type="button"
              role="switch"
              aria-checked={provider.enabled}
              onClick={() => onUpdateProvider({ enabled: !provider.enabled })}
              className={`relative inline-flex h-6 w-11 shrink-0 cursor-pointer rounded-full border-2 border-transparent transition-colors duration-200 ease-in-out focus:outline-none ${
                provider.enabled ? 'bg-indigo-600' : 'bg-slate-300 dark:bg-white/20'
              }`}
            >
              <span
                className={`pointer-events-none inline-block h-5 w-5 transform rounded-full bg-white shadow-lg ring-0 transition duration-200 ease-in-out ${
                  provider.enabled ? 'translate-x-5' : 'translate-x-0'
                }`}
              />
            </button>
          </div>
        </div>

        {/* 头像操作栏与上方单一头像对齐，不再重复展示第二枚预览图标 */}
        <ProviderAvatarBar
          hidePreview
          compact
          preview={provider}
          onChange={onUpdateProvider}
        />
      </div>

      {/* 核心编辑表单：隐藏内部重复头像条 */}
      <ProviderBasicConfigCard
        hideAvatarBar
        provider={provider}
        onUpdate={onUpdateProvider}
        onSave={() => void handleSaveAndReturn()}
        onTest={onTestProvider}
        isTesting={isTesting}
        isSaving={isSaving}
        testOutcome={testOutcome}
      />

      {/* 底部危险操作区：仅允许移除自定义/可移除服务商 */}
      {supportsModelDiscovery(provider) && <ProviderModelDiscovery key={provider.id} provider={provider} />}

      {provider.isRemovable && (
        <div className="pt-2 flex items-center justify-end">
          {confirmDeleteOpen ? (
            <div className="flex items-center gap-3 p-3 rounded-xl bg-rose-50 dark:bg-rose-950/40 border border-rose-200 dark:border-rose-900/40 text-xs">
              <span className="text-rose-700 dark:text-rose-300">
                {t('settings.api.removeConfirmation', { name: apiProviderDisplayName(provider, t) })}
              </span>
              <div className="flex items-center gap-2">
                <button
                  type="button"
                  onClick={handleConfirmRemove}
                  className="px-2.5 py-1 rounded-lg bg-rose-600 hover:bg-rose-700 text-white font-medium transition-colors"
                >
                  {t('settings.api.confirmRemove')}
                </button>
                <button
                  type="button"
                  onClick={() => setConfirmDeleteOpen(false)}
                  className="px-2.5 py-1 rounded-lg bg-slate-200 dark:bg-white/10 text-slate-700 dark:text-slate-300 transition-colors"
                >
                  {t('common.cancel')}
                </button>
              </div>
            </div>
          ) : (
            <button
              type="button"
              onClick={() => setConfirmDeleteOpen(true)}
              className="text-xs text-slate-400 hover:text-rose-600 dark:hover:text-rose-400 transition-colors inline-flex items-center gap-1.5 py-1"
            >
              <Trash2 className="w-3.5 h-3.5" />
              {t('settings.api.removeProvider')}
            </button>
          )}
        </div>
      )}
    </fieldset>
  );
}

export interface ApiProvidersNavListProps {
  providers: ApiProvider[];
  selectedId: string;
  isAdding?: boolean;
  showExtensions?: boolean;
  onSelect: (id: string) => void;
  onOpenAddModal: () => void;
  searchQuery: string;
  onSearchChange: (query: string) => void;
  testResults?: Record<string, ConnectionTestRecord>;
  platformStatus: {
    authenticated: boolean;
    hasKey: boolean;
    pointsAvailable: number;
  };
}
