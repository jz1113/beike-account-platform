import { apiProviderDisplayName, connectionTestMessage, type ApiProvider } from '@client/features/settings/model/apiProviders';
import { useI18n } from '@client/shared/i18n';
import { Plus, Search } from 'lucide-react';
import { ProviderBrandAvatar, cleanProviderDescription, providerEndpointHost } from '../components/providers/ProviderBasicConfigCard';
import type { ApiProvidersNavListProps } from "./ApiProviderDetailPanel";

export function ApiProvidersNavList({
  providers,
  selectedId,
  isAdding = false,
  showExtensions = true,
  onSelect,
  onOpenAddModal,
  searchQuery,
  onSearchChange,
  testResults = {},
  platformStatus,
}: ApiProvidersNavListProps) {
  const { t } = useI18n();
  const q = searchQuery.trim().toLowerCase();
  const filtered = providers.filter(p =>
    !q || apiProviderDisplayName(p, t).toLowerCase().includes(q) || p.name.toLowerCase().includes(q)
      || (p.description && p.description.toLowerCase().includes(q))
  );

  const renderStatusDot = (provider: ApiProvider) => {
    const res = testResults[provider.id];
    if (res?.queueUnverified) {
      return <span className="w-2 h-2 rounded-full bg-amber-400 shadow-xs" title={t('serviceErrors.falQueueUnverified')} />;
    }
    if (res) {
      return res.ok ? (
        <span className="w-2 h-2 rounded-full bg-emerald-500 shadow-xs" title={t('settings.provider.connected')} />
      ) : (
        <span className="w-2 h-2 rounded-full bg-rose-500 shadow-xs" title={connectionTestMessage(res, t)} />
      );
    }
    if (!provider.apiKey) {
      return (
        <span className="w-1.5 h-1.5 rounded-full bg-amber-400/80" title={t('settings.status.keyMissing')} />
      );
    }
    return (
      <span className="w-1.5 h-1.5 rounded-full bg-slate-300 dark:bg-white/20" title={t('settings.status.keyUntested')} />
    );
  };

  const renderProviderSubtitle = (provider: ApiProvider) => {
    const res = testResults[provider.id];
    if (res) return connectionTestMessage(res, t);
    const shortDesc = cleanProviderDescription(provider.description);
    if (shortDesc) return shortDesc;
    const host = providerEndpointHost(provider.baseUrl);
    if (host) return host;
    return t(provider.apiKey ? 'settings.status.keyUntested' : 'settings.status.keyMissing');
  };

  return (
    <aside
      className="settings-service-nav hidden @[840px]/settings-modal:flex w-56 lg:w-60 border-r border-slate-200/80 dark:border-white/10 bg-slate-50/50 dark:bg-[#141619] p-3 flex-col shrink-0 min-h-0"
      aria-label={t('settings.api.providersList')}
    >
      {/* 胶囊搜索框 + 内联添加按钮 */}
      <div className="mb-3 flex h-9 items-center gap-1.5 rounded-xl border border-slate-200 dark:border-white/10 bg-white dark:bg-[#1a1d22] px-2.5 focus-within:border-indigo-500 transition-colors">
        <Search className="w-3.5 h-3.5 text-slate-400 shrink-0" />
        <input
          aria-label={t('settings.api.searchProviders')}
          value={searchQuery}
          onChange={e => onSearchChange(e.target.value)}
          placeholder={t('settings.api.searchProviders')}
          className="settings-bare-input flex-1 min-w-0 bg-transparent text-xs text-slate-800 dark:text-[var(--settings-text)] placeholder:text-slate-400 outline-none"
        />
        <span className="h-4 w-px bg-slate-200 dark:bg-white/10 shrink-0" aria-hidden />
        <button
          type="button"
          onClick={onOpenAddModal}
          title={t('settings.api.addProvider')}
          aria-label={t('settings.api.addProvider')}
          aria-pressed={isAdding}
          className={`h-6 w-6 rounded-lg flex items-center justify-center transition-colors shrink-0 ${
            isAdding
              ? 'bg-indigo-600 text-white'
              : 'text-slate-500 hover:text-slate-900 hover:bg-slate-100 dark:text-slate-300 dark:hover:text-[var(--settings-text)] dark:hover:bg-white/10'
          }`}
        >
          <Plus className="w-3.5 h-3.5" />
        </button>
      </div>

      <div className="flex-1 overflow-y-auto space-y-4 pr-0.5">
        <div>
          <div className="px-2 mb-1.5 flex items-center justify-between text-[11px] font-medium text-slate-400 dark:text-slate-500">
            <span>后台算力接入</span>
            <span className="text-[10px] text-indigo-500">推荐</span>
          </div>
          <button
            type="button"
            aria-current={!isAdding && selectedId === 'platform_relay' ? 'page' : undefined}
            onClick={() => onSelect('platform_relay')}
            className={`w-full text-left px-2.5 py-2.5 rounded-xl flex items-center gap-2.5 transition-all ${
              !isAdding && selectedId === 'platform_relay'
                ? 'bg-white dark:bg-[#202328] text-slate-900 dark:text-[var(--settings-text)] shadow-xs ring-1 ring-slate-200 dark:ring-white/15'
                : 'hover:bg-white/70 dark:hover:bg-white/5 text-slate-700 dark:text-slate-300'
            }`}
          >
            <ProviderBrandAvatar provider={{ id: 'platform_relay', name: '贝壳后台算力 API' }} size="sm" />
            <div className="min-w-0 flex-1">
              <div className="text-xs font-semibold truncate">贝壳后台算力 API</div>
              <p className="text-[11px] text-slate-400 dark:text-slate-500 truncate mt-0.5">
                {!platformStatus.authenticated
                  ? '请先登录并绑定 sk-bk-...'
                  : platformStatus.hasKey
                    ? '已连接后台中转服务'
                    : '未绑定专属 Key'}
              </p>
            </div>
            <span
              className={`w-2 h-2 rounded-full shrink-0 ${
                platformStatus.hasKey ? 'bg-emerald-500' : 'bg-slate-300 dark:bg-white/20'
              }`}
            />
          </button>
        </div>

        <div>
          <div className="px-2 mb-1.5 flex items-center justify-between text-[11px] font-medium text-slate-400 dark:text-slate-500">
            <span>{t('settings.provider.groupConnected')}（可选 BYOK）</span>
            <span className="tabular-nums">{filtered.length}</span>
          </div>

          <div className="space-y-1">
            {filtered.map(item => {
              const active = !isAdding && selectedId === item.id;
              return (
                <button
                  key={item.id}
                  type="button"
                  aria-current={active ? 'page' : undefined}
                  onClick={() => onSelect(item.id)}
                  className={`w-full text-left px-2.5 py-2 rounded-xl flex items-center gap-2.5 transition-all ${
                    active
                      ? 'bg-white dark:bg-[#202328] text-slate-900 dark:text-[var(--settings-text)] shadow-xs ring-1 ring-slate-200 dark:ring-white/15'
                      : 'hover:bg-white/70 dark:hover:bg-white/5 text-slate-700 dark:text-slate-300'
                  }`}
                >
                  <ProviderBrandAvatar provider={item} size="sm" />
                  <div className="min-w-0 flex-1">
                    <div className="flex items-center gap-1.5 min-w-0">
                      <span className="text-xs font-semibold truncate">{apiProviderDisplayName(item, t)}</span>
                      {item.isPromoted && (
                        <span className="px-1 py-0.2 text-[9px] font-medium rounded bg-amber-100 dark:bg-amber-950/60 text-amber-700 dark:text-amber-300 shrink-0">
                          {t('settings.api.promoted')}
                        </span>
                      )}
                    </div>
                    <p className="text-[11px] text-slate-400 dark:text-slate-500 truncate mt-0.5">
                      {renderProviderSubtitle(item)}
                    </p>
                  </div>
                  <div className="shrink-0 flex items-center pl-1">
                    {renderStatusDot(item)}
                  </div>
                </button>
              );
            })}
          </div>
        </div>

        {/* 扩展工具接入（仅系统管理员可见） */}
        {showExtensions && (
          <div className="pt-2 border-t border-slate-200/60 dark:border-white/5">
            <div className="px-2 mb-1.5 text-[11px] font-medium text-slate-400 dark:text-slate-500">
              {t('settings.provider.groupExtensions')}
            </div>
            <div className="space-y-1">
              {[
                { id: 'wanbang_ecommerce', name: t('serviceSettings.wanbang') },
              ].map(svc => {
                const active = !isAdding && selectedId === svc.id;
                return (
                  <button
                    key={svc.id}
                    type="button"
                    aria-current={active ? 'page' : undefined}
                    onClick={() => onSelect(svc.id)}
                    className={`w-full text-left px-2.5 py-2 rounded-xl flex items-center gap-2.5 transition-all ${
                      active
                        ? 'bg-white dark:bg-[#202328] text-slate-900 dark:text-[var(--settings-text)] shadow-xs ring-1 ring-slate-200 dark:ring-white/15'
                        : 'hover:bg-white/70 dark:hover:bg-white/5 text-slate-700 dark:text-slate-300'
                    }`}
                  >
                    <ProviderBrandAvatar provider={svc} size="sm" />
                    <span className="text-xs font-medium truncate">{svc.name}</span>
                  </button>
                );
              })}
            </div>
          </div>
        )}
      </div>
    </aside>
  );
}
