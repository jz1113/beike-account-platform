import { useI18n } from '@client/shared/i18n';
import { useState, useRef, useEffect, useId } from 'react';
import type { ModalityGlobalConfig } from "../../application/modalityModelStorage";
import { Eye, EyeOff, ChevronDown, X } from 'lucide-react';

interface Props {
  globalConfig: ModalityGlobalConfig;
  updateGlobalConfig: (updates: Partial<ModalityGlobalConfig>) => void;
  saveGlobalConfig: () => void;
  selectBaseUrl: (url: string) => void;
  removeBaseUrlFromHistory: (url: string) => void;
  selectApiKey: (key: string) => void;
  removeApiKeyFromHistory: (key: string) => void;
}

export function ModalityGlobalConfigCard({
  globalConfig,
  updateGlobalConfig,
  saveGlobalConfig,
  selectBaseUrl,
  removeBaseUrlFromHistory,
  selectApiKey,
  removeApiKeyFromHistory,
}: Props) {
  const { t } = useI18n();
  const addressId = useId();
  const apiKeyId = useId();
  const [showGlobalKey, setShowGlobalKey] = useState(false);
  const [showUrlDropdown, setShowUrlDropdown] = useState(false);
  const [showKeyDropdown, setShowKeyDropdown] = useState(false);

  const urlDropdownRef = useRef<HTMLDivElement>(null);
  const keyDropdownRef = useRef<HTMLDivElement>(null);

  useEffect(() => {
    function handleClickOutside(event: MouseEvent) {
      if (urlDropdownRef.current && !urlDropdownRef.current.contains(event.target as Node)) {
        setShowUrlDropdown(false);
      }
      if (keyDropdownRef.current && !keyDropdownRef.current.contains(event.target as Node)) {
        setShowKeyDropdown(false);
      }
    }
    document.addEventListener('mousedown', handleClickOutside);
    return () => document.removeEventListener('mousedown', handleClickOutside);
  }, []);

  return (
    <section className="rounded-2xl bg-white dark:bg-[#1a1c20] border border-slate-200/90 dark:border-white/10 p-4 sm:p-5 space-y-4 shadow-xs">
      <div className="flex flex-col sm:flex-row sm:items-center justify-between gap-2 pb-3 border-b border-slate-100 dark:border-white/5">
        <div className="min-w-0">
          <h3 className="text-xs font-semibold text-slate-900 dark:text-slate-100">
            {t('settings.modality.globalConfigTitle')}
          </h3>
          <p className="text-[11px] text-slate-400 dark:text-slate-500 mt-0.5">
            {t('settings.modality.defaultsHint')}
          </p>
        </div>
        <div className="flex flex-wrap items-center gap-2 shrink-0">
          <button
            type="button"
            onClick={() => saveGlobalConfig()}
            className="h-8 px-3.5 rounded-xl bg-indigo-600 hover:bg-indigo-500 text-xs font-semibold text-white shadow-xs transition-all active:scale-[0.98]"
          >
            {t('settings.modality.saveGlobal')}
          </button>
        </div>
      </div>

      <div className="grid grid-cols-1 md:grid-cols-2 gap-3.5">
        {/* 全局地址（明文显示 + 历史下拉快切） */}
        <form autoComplete="off" onSubmit={event => event.preventDefault()} className="space-y-1.5">
          <label htmlFor={addressId} className="block text-[11px] font-medium text-slate-600 dark:text-slate-400 select-none">
            {t('settings.modality.globalUrl')}
          </label>
          <div className="relative" ref={urlDropdownRef}>
            <input
              id={addressId}
              type="url"
              autoComplete="off"
              spellCheck={false}
              value={globalConfig.baseUrl}
              onChange={(e) => updateGlobalConfig({ baseUrl: e.target.value })}
              onFocus={() => setShowUrlDropdown(true)}
              className="w-full h-10 px-3 rounded-xl bg-slate-50/80 dark:bg-white/[0.04] border border-slate-200 dark:border-white/10 focus:bg-white dark:focus:bg-[#141619] focus:border-indigo-500 outline-none text-slate-800 dark:text-slate-100 font-mono text-xs pr-9 transition-colors placeholder:text-slate-400"
              placeholder="https://ai.comfly.org"
            />
            <button
              type="button"
              onClick={() => setShowUrlDropdown(!showUrlDropdown)}
              className="absolute right-2 top-1/2 -translate-y-1/2 p-1 text-slate-400 hover:text-slate-600 dark:hover:text-slate-200 transition-colors"
              title={t('settings.modality.providerUrls')}
            >
              <ChevronDown className="w-3.5 h-3.5" />
            </button>

            {showUrlDropdown && (
              <div className="absolute left-0 top-full mt-1.5 w-full rounded-xl bg-white dark:bg-[#202328] border border-slate-200 dark:border-white/10 shadow-xl z-50 py-1 max-h-56 overflow-y-auto">
                <div className="px-3 py-1.5 text-[11px] font-medium text-slate-400 dark:text-slate-500 border-b border-slate-100 dark:border-white/5">
                  {t('settings.modality.providerHistory')}
                </div>
                {globalConfig.baseUrlHistory.length > 0 ? (
                  globalConfig.baseUrlHistory.map((url) => (
                    <div
                      key={url}
                      className={`flex items-center justify-between px-3 py-2 text-xs font-mono hover:bg-slate-50 dark:hover:bg-white/5 cursor-pointer transition-colors ${
                        url === globalConfig.baseUrl
                          ? 'bg-indigo-50/70 dark:bg-indigo-950/40 text-indigo-700 dark:text-indigo-300 font-medium'
                          : 'text-slate-700 dark:text-slate-300'
                      }`}
                      onClick={() => {
                        selectBaseUrl(url);
                        setShowUrlDropdown(false);
                      }}
                    >
                      <span className="truncate pr-2">{url}</span>
                      <button
                        type="button"
                        onClick={(e) => {
                          e.stopPropagation();
                          removeBaseUrlFromHistory(url);
                        }}
                        className="p-0.5 text-slate-400 hover:text-rose-500 dark:hover:text-rose-400 transition-colors"
                        title={t('settings.modality.removeHistory')}
                      >
                        <X className="w-3 h-3" />
                      </button>
                    </div>
                  ))
                ) : (
                  <div className="px-3 py-2 text-xs text-slate-400">{t('settings.modality.noUrlHistory')}</div>
                )}
              </div>
            )}
          </div>
        </form>

        {/* Give the API key a separate form owner so the address is not treated as its username. */}
        <form autoComplete="off" onSubmit={event => event.preventDefault()} className="space-y-1.5">
          <label htmlFor={apiKeyId} className="block text-[11px] font-medium text-slate-600 dark:text-slate-400 select-none">
            {t('settings.modality.globalKey')}
          </label>
          <div className="relative" ref={keyDropdownRef}>
            <input
              id={apiKeyId}
              type={showGlobalKey ? 'text' : 'password'}
              autoComplete={showGlobalKey ? 'off' : 'new-password'}
              spellCheck={false}
              value={globalConfig.apiKey}
              onChange={(e) => updateGlobalConfig({ apiKey: e.target.value })}
              onFocus={() => {
                if (globalConfig.apiKeyHistory.length > 0) setShowKeyDropdown(true);
              }}
              className="w-full h-10 px-3 rounded-xl bg-slate-50/80 dark:bg-white/[0.04] border border-slate-200 dark:border-white/10 focus:bg-white dark:focus:bg-[#141619] focus:border-indigo-500 outline-none text-slate-800 dark:text-slate-100 font-mono text-xs pr-16 transition-colors placeholder:text-slate-400"
              placeholder="sk-..."
            />
            <div className="absolute right-2 top-1/2 -translate-y-1/2 flex items-center gap-1">
              {globalConfig.apiKeyHistory.length > 0 && (
                <button
                  type="button"
                  onClick={() => setShowKeyDropdown(!showKeyDropdown)}
                  className="p-1 text-slate-400 hover:text-slate-600 dark:hover:text-slate-200 transition-colors"
                  title={t('settings.modality.savedKeys')}
                >
                  <ChevronDown className="w-3.5 h-3.5" />
                </button>
              )}
              <button
                type="button"
                onClick={() => setShowGlobalKey(!showGlobalKey)}
                className="p-1 text-slate-400 hover:text-slate-600 dark:hover:text-slate-200 transition-colors"
                title={t(showGlobalKey ? 'common.hide' : 'common.show')}
              >
                {showGlobalKey ? <EyeOff className="w-3.5 h-3.5" /> : <Eye className="w-3.5 h-3.5" />}
              </button>
            </div>

            {showKeyDropdown && globalConfig.apiKeyHistory.length > 0 && (
              <div className="absolute left-0 top-full mt-1.5 w-full rounded-xl bg-white dark:bg-[#202328] border border-slate-200 dark:border-white/10 shadow-xl z-50 py-1 max-h-56 overflow-y-auto">
                <div className="px-3 py-1.5 text-[11px] font-medium text-slate-400 dark:text-slate-500 border-b border-slate-100 dark:border-white/5">
                  {t('settings.modality.keyHistory')}
                </div>
                {globalConfig.apiKeyHistory.map((key) => {
                  const masked = key.length > 10 ? `${key.slice(0, 4)}••••••••${key.slice(-4)}` : '••••••••';
                  return (
                    <div
                      key={key}
                      className={`flex items-center justify-between px-3 py-2 text-xs font-mono hover:bg-slate-50 dark:hover:bg-white/5 cursor-pointer transition-colors ${
                        key === globalConfig.apiKey
                          ? 'bg-indigo-50/70 dark:bg-indigo-950/40 text-indigo-700 dark:text-indigo-300 font-medium'
                          : 'text-slate-700 dark:text-slate-300'
                      }`}
                      onClick={() => {
                        selectApiKey(key);
                        setShowKeyDropdown(false);
                      }}
                    >
                      <span className="truncate pr-2">{masked}</span>
                      <button
                        type="button"
                        onClick={(e) => {
                          e.stopPropagation();
                          removeApiKeyFromHistory(key);
                        }}
                        className="p-0.5 text-slate-400 hover:text-rose-500 dark:hover:text-rose-400 transition-colors"
                        title={t('settings.modality.removeHistory')}
                      >
                        <X className="w-3 h-3" />
                      </button>
                    </div>
                  );
                })}
              </div>
            )}
          </div>
        </form>
      </div>
    </section>
  );
}
