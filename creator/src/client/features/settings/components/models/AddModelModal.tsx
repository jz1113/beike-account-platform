import { loadStoredProviders } from '@client/features/settings/api/providerPreferences';
import { apiProviderDisplayName } from '@client/features/settings/model/apiProviders';
import { useI18n,type TranslationKey } from '@client/shared/i18n';
import { workflowModelRouteId } from '@shared/domain/models/workflowModels';
import { Layers,X } from 'lucide-react';
import React,{ useId,useState } from 'react';
import { useSettingsDialogFocus } from '../../hooks/useApiProviders';
import type { WorkflowModel } from "../../application/modelManagement";
import { canonicalProviderId } from "../../application/providerCredentialSync";

interface Props {
  initialChannel?: string;
  onClose: () => void;
  onAdd: (model: WorkflowModel) => boolean;
  existingRouteIds?: Set<string>;
}

const API_TEMPLATES = ['auto', 'chat_completions', 'responses', 'gemini', 'anthropic', 'azure'] as const;
const CAPABILITIES = ['chat', 'image', 'video'] as const;
type ApiTemplate = typeof API_TEMPLATES[number];

export default function AddModelModal({
  initialChannel = 'comfly',
  onClose,
  onAdd,
  existingRouteIds,
}: Props) {
  const { t } = useI18n();
  const formId = useId();
  const dialogRef = useSettingsDialogFocus<HTMLFormElement>(true, onClose);
  const [providers] = useState(loadStoredProviders);

  // 当前选中的服务商
  const currentProvider = providers.find(p => p.id === canonicalProviderId(initialChannel)) || providers[0];
  const [selectedProviderId, setSelectedProviderId] = useState<string>(currentProvider?.id || 'comfly_gateway');

  const provider = providers.find(p => p.id === selectedProviderId) || currentProvider;

  const [displayName, setDisplayName] = useState('');
  const [modelId, setModelId] = useState('');
  const [apiTemplate, setApiTemplate] = useState<ApiTemplate>('auto');
  const [capability, setCapability] = useState<typeof CAPABILITIES[number]>('chat');
  const [useProviderCreds, setUseProviderCreds] = useState(true);
  const [customBaseUrl, setCustomBaseUrl] = useState('');
  const [customApiKey, setCustomApiKey] = useState('');
  const [error, setError] = useState<TranslationKey>();
  const providerName = provider ? apiProviderDisplayName(provider, t) : t('settings.manualModel.defaultProvider');

  const submit = (event: React.FormEvent) => {
    event.preventDefault();
    const trimmedId = modelId.trim();
    if (!trimmedId) {
      setError('settings.manualModel.idRequired');
      return;
    }

    const trimmedName = displayName.trim() || trimmedId;
    const isImage = capability === 'image';
    const isVideo = capability === 'video';
    const isMultimodal = capability === 'chat';

    const model: WorkflowModel = {
      id: trimmedId,
      name: trimmedName,
      shortName: trimmedName.slice(0, 10),
      channel: provider?.id || 'comfly',
      providerId: provider?.id,
      customBaseUrl: useProviderCreds ? undefined : (customBaseUrl.trim() || undefined),
      customApiKey: useProviderCreds ? undefined : (customApiKey.trim() || undefined),
      apiTemplate,
      ...(isMultimodal ? { textProtocol: apiTemplate === 'chat_completions' || apiTemplate === 'responses' ? 'openai' as const : apiTemplate === 'gemini' ? 'gemini' as const : apiTemplate === 'anthropic' ? 'anthropic' as const : 'auto' as const } : {}),
      enabled: true,
      isCustom: true,
      isImage,
      isVideo,
      isMultimodal,
      isVision: isMultimodal,
      isAssistant: isMultimodal,
      badge: provider ? providerName.slice(0, 8) : t('settings.manualModel.manualBadge'),
      desc: t('settings.manualModel.manualDesc', { name: providerName }),
    };

    const route = workflowModelRouteId(model).toLowerCase();
    if (existingRouteIds && [...existingRouteIds].some(item => item.toLowerCase() === route)) {
      setError('settings.manualModel.duplicate');
    } else if (onAdd(model)) {
      onClose();
    } else {
      setError('settings.manualModel.failed');
    }
  };

  return (
    <div className="fixed inset-0 z-[100] flex items-center justify-center bg-slate-950/40 p-4 backdrop-blur-sm animate-fade-in">
      <form
        ref={dialogRef}
        tabIndex={-1}
        onSubmit={submit}
        role="dialog"
        aria-modal="true"
        aria-labelledby={`${formId}-title`}
        className="w-full max-w-lg rounded-2xl bg-white dark:bg-[#1a1c20] text-slate-900 dark:text-slate-100 shadow-2xl border border-slate-200 dark:border-white/10 overflow-hidden"
      >
        <header className="p-5 border-b border-slate-100 dark:border-white/10 flex justify-between items-center">
          <div className="flex items-center gap-2">
            <span className="p-1.5 rounded-lg bg-indigo-50 dark:bg-indigo-950/60 text-indigo-600 dark:text-indigo-400">
              <Layers className="w-4 h-4" />
            </span>
            <h2 id={`${formId}-title`} className="text-sm font-bold">
              {t('settings.manualModel.title')}
            </h2>
          </div>
          <button
            type="button"
            aria-label={t('settings.manualModel.close')}
            onClick={onClose}
            className="p-1 text-slate-400 hover:text-slate-600 dark:hover:text-slate-200 transition-colors"
          >
            <X className="w-4 h-4" />
          </button>
        </header>

        <div className="p-6 space-y-4 max-h-[75vh] overflow-y-auto">
          {/* 显示名称 */}
          <div>
            <label htmlFor={`${formId}-name`} className="block text-xs font-medium text-slate-700 dark:text-slate-300 mb-1">
              {t('settings.manualModel.displayName')}
            </label>
            <input
              id={`${formId}-name`} value={displayName}
              onChange={e => setDisplayName(e.target.value)}
              placeholder={t('settings.manualModel.displayPlaceholder')}
              className="w-full px-3 py-2 text-xs rounded-xl border border-slate-200 dark:border-white/10 bg-slate-50 dark:bg-white/5 outline-none focus:border-indigo-500"
            />
            <p className="mt-1 text-[11px] text-slate-400 dark:text-slate-500">
              {t('settings.manualModel.displayHint')}
            </p>
          </div>

          {/* 模型 ID */}
          <div>
            <label htmlFor={`${formId}-id`} className="block text-xs font-medium text-slate-700 dark:text-slate-300 mb-1">
              {t('settings.manualModel.id')} <span aria-hidden className="text-rose-500">*</span>
            </label>
            <input
              id={`${formId}-id`} aria-required="true" aria-describedby={`${formId}-id-hint`}
              value={modelId}
              onChange={e => {
                setModelId(e.target.value);
                setError(undefined);
              }}
              placeholder={t('settings.manualModel.idPlaceholder')}
              className="w-full px-3 py-2 text-xs font-mono rounded-xl border border-slate-200 dark:border-white/10 bg-slate-50 dark:bg-white/5 outline-none focus:border-indigo-500"
            />
            <p id={`${formId}-id-hint`} className="mt-1 text-[11px] text-slate-400 dark:text-slate-500">
              {t('settings.manualModel.idHint')}
            </p>
          </div>

          {/* 接口模板 */}
          <div>
            <label htmlFor={`${formId}-template`} className="block text-xs font-medium text-slate-700 dark:text-slate-300 mb-1">
              {t('settings.manualModel.template')}
            </label>
            <select
              id={`${formId}-template`} value={apiTemplate} aria-describedby={`${formId}-template-hint`}
              onChange={e => setApiTemplate(e.target.value as ApiTemplate)}
              className="w-full px-3 py-2 text-xs rounded-xl border border-slate-200 dark:border-white/10 bg-slate-50 dark:bg-white/5 outline-none focus:border-indigo-500"
            >
              {API_TEMPLATES.map(id => (
                <option key={id} value={id} className="dark:bg-slate-800">
                  {t(`settings.manualModel.templates.${id}.label`)}
                </option>
              ))}
            </select>
            <p id={`${formId}-template-hint`} className="mt-1 text-[11px] text-slate-400 dark:text-slate-500">
              {t(`settings.manualModel.templates.${apiTemplate}.hint`)}
            </p>
          </div>

          {/* 模型能力选择 */}
          <div>
            <div id={`${formId}-capability`} className="block text-xs font-medium text-slate-700 dark:text-slate-300 mb-1.5">
              {t('settings.manualModel.capability')}
            </div>
            <div role="group" aria-labelledby={`${formId}-capability`} className="flex gap-2">
              {CAPABILITIES.map(id => (
                <button
                  key={id}
                  type="button"
                  aria-pressed={capability === id}
                  onClick={() => setCapability(id)}
                  className={`flex-1 py-1.5 text-xs font-medium rounded-xl border transition-colors ${
                    capability === id
                      ? 'border-indigo-600 bg-indigo-50 dark:bg-indigo-950/60 text-indigo-600 dark:text-indigo-400'
                      : 'border-slate-200 dark:border-white/10 bg-slate-50 dark:bg-white/5 text-slate-600 dark:text-slate-400'
                  }`}
                >
                  {t(`settings.manualModel.${id}`)}
                </button>
              ))}
            </div>
          </div>

          {/* 所属服务商 */}
          <div>
            <label htmlFor={`${formId}-provider`} className="block text-xs font-medium text-slate-700 dark:text-slate-300 mb-1">
              {t('settings.manualModel.provider')}
            </label>
            <select
              id={`${formId}-provider`} value={selectedProviderId}
              onChange={e => { setSelectedProviderId(e.target.value); setError(undefined); }}
              className="w-full px-3 py-2 text-xs rounded-xl border border-slate-200 dark:border-white/10 bg-slate-50 dark:bg-white/5 outline-none focus:border-indigo-500"
            >
              {providers.map(p => (
                <option key={p.id} value={p.id} className="dark:bg-slate-800">
                  {apiProviderDisplayName(p, t)} ({p.baseUrl})
                </option>
              ))}
            </select>
          </div>

          {/* 使用服务商的地址和密钥 */}
          <div className="pt-2 border-t border-slate-100 dark:border-white/10 space-y-3">
            <label className="flex items-center gap-2 cursor-pointer text-xs font-medium text-slate-700 dark:text-slate-300">
              <input
                type="checkbox"
                checked={useProviderCreds}
                onChange={e => setUseProviderCreds(e.target.checked)}
                className="rounded border-slate-300 text-indigo-600 focus:ring-indigo-500"
              />
              <span>{t('settings.manualModel.reuse', { name: providerName })}</span>
            </label>

            {!useProviderCreds && (
              <div className="space-y-3 pl-5 border-l-2 border-indigo-200 dark:border-indigo-900/50 py-1">
                <div>
                  <label htmlFor={`${formId}-url`} className="block text-[11px] text-slate-500 dark:text-slate-400 mb-1">
                    {t('settings.manualModel.baseUrl')}
                  </label>
                  <input
                    id={`${formId}-url`} value={customBaseUrl}
                    onChange={e => setCustomBaseUrl(e.target.value)}
                    placeholder={provider?.baseUrl || 'https://...'}
                    className="w-full px-2.5 py-1.5 text-xs rounded-lg border border-slate-200 dark:border-white/10 bg-white dark:bg-white/5 outline-none focus:border-indigo-500"
                  />
                </div>
                <div>
                  <label htmlFor={`${formId}-key`} className="block text-[11px] text-slate-500 dark:text-slate-400 mb-1">
                    {t('settings.manualModel.key')}
                  </label>
                  <input
                    id={`${formId}-key`} type="password"
                    value={customApiKey}
                    onChange={e => setCustomApiKey(e.target.value)}
                    placeholder={t('settings.manualModel.keyHint')}
                    className="w-full px-2.5 py-1.5 text-xs rounded-lg border border-slate-200 dark:border-white/10 bg-white dark:bg-white/5 outline-none focus:border-indigo-500"
                  />
                </div>
              </div>
            )}
          </div>

          {error && (
            <p role="alert" className="text-xs text-rose-600">
              {t(error)}
            </p>
          )}
        </div>

        <footer className="p-4 bg-slate-50 dark:bg-white/[0.02] border-t border-slate-100 dark:border-white/10 flex justify-end gap-2.5">
          <button
            type="button"
            onClick={onClose}
            className="px-4 py-2 text-xs font-medium text-slate-600 dark:text-slate-400 hover:bg-slate-100 dark:hover:bg-white/5 rounded-xl transition-colors"
          >
            {t('common.cancel')}
          </button>
          <button
            type="submit"
            className="px-4 py-2 rounded-xl bg-indigo-600 hover:bg-indigo-500 text-white text-xs font-semibold shadow-sm transition hover:shadow-indigo-500/20 active:scale-[0.98] dark:bg-indigo-600 dark:hover:bg-indigo-500 dark:text-white dark:shadow-[0_0_14px_rgba(99,102,241,0.25)]"
          >
            {t('settings.manualModel.save')}
          </button>
        </footer>
      </form>
    </div>
  );
}
