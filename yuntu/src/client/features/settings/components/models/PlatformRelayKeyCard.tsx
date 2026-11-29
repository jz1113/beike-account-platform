import { useEffect, useId, useState, type FormEvent } from 'react';
import { ArrowRight } from 'lucide-react';
import { AuthApiError, bindRelayKey, resolveAigcManageBaseUrl, resolveAigcManageEntryPath } from '@client/shared/api/authClient';
import { useAuthSession } from '@client/shared/hooks/useAuthSession';
import { getPlatformCatalogItemsForModality } from '@client/shared/models/platformCatalog';
import { PLATFORM_PICKER_CHANNEL } from '@shared/domain/models/platformRelayCatalog';
import { MODALITY_KINDS } from '../../application/providerCredentialSync';
import { ProviderBrandAvatar } from '../providers/ProviderBrandControls';
import { ServiceShowcaseIntro, ServiceShowcaseSteps } from '../ServiceShowcaseOverview';

interface PlatformRelayKeyCardProps {
  showToast?: (message: string) => void;
}

function readPlatformCapabilities() {
  return new Set(MODALITY_KINDS.filter(kind => getPlatformCatalogItemsForModality(kind).length > 0));
}

function usePlatformCapabilities() {
  const [capabilities, setCapabilities] = useState(readPlatformCapabilities);

  useEffect(() => {
    const refresh = () => setCapabilities(readPlatformCapabilities());
    window.addEventListener('modality_models_updated', refresh);
    refresh();
    return () => window.removeEventListener('modality_models_updated', refresh);
  }, []);

  return capabilities;
}

export function PlatformRelayKeyCard({ showToast }: PlatformRelayKeyCardProps) {
  const { authenticated, ready, user, quota, enterpriseMode, openAuthModal, refresh } = useAuthSession();
  const capabilities = usePlatformCapabilities();
  const [keyInput, setKeyInput] = useState('');
  const [binding, setBinding] = useState(false);
  const [errorText, setErrorText] = useState('');
  const inputId = useId();
  const signedIn = authenticated && Boolean(user);
  const isEnterpriseManaged = Boolean(enterpriseMode && user?.accountType !== 'c_user');
  const hasActiveKey = signedIn && Boolean(quota?.hasActiveKey);
  const bindingGuide = !ready ? '正在读取后台算力 API 状态…'
    : !signedIn ? '登录后，在这里验证并绑定到当前账号。'
    : hasActiveKey ? '已绑定当前账号，跨设备登录后自动生效。'
    : '在下方验证并绑定到当前账号，跨设备登录后自动生效。';

  const handleBind = async (event: FormEvent) => {
    event.preventDefault();
    const trimmed = keyInput.trim();
    if (!trimmed) {
      setErrorText('请输入管理员发放的 sk-bk-... 专属算力 Key');
      return;
    }
    setErrorText('');
    setKeyInput('');
    setBinding(true);
    try {
      const res = await bindRelayKey(trimmed);
      await refresh();
      showToast?.(`已成功绑定专属算力 Key ${res.activeKey.keyPrefix}`);
    } catch (err) {
      if (err instanceof AuthApiError && err.code === 'KEY_HAS_BALANCE_OR_ACTIVE_RESERVATION') {
        setErrorText(err.message);
      } else {
        setErrorText(err instanceof Error ? err.message : '绑定专属 Key 失败');
      }
    } finally {
      setBinding(false);
    }
  };

  return (
    <section
      aria-label="贝壳后台算力 API"
      className="settings-provider-showcase @container/provider flex flex-1 flex-col rounded-2xl border p-4 text-[var(--settings-text)] @[840px]/settings-modal:p-6"
    >
      <header className="flex flex-wrap items-start justify-between gap-3">
        <div className="flex min-w-0 items-center gap-3">
          <ProviderBrandAvatar provider={{ id: 'platform_relay', name: '贝壳后台算力 API' }} size="lg" />
          <div className="min-w-0">
            <h2 className="text-base font-semibold tracking-tight">贝壳后台算力 API</h2>
            <p className="mt-0.5 text-xs leading-5 text-slate-600 dark:text-stone-400">
              平台统一中转与模型服务
            </p>
          </div>
        </div>
        {ready && signedIn && (
          <span role="status" className={`inline-flex items-center gap-2 py-2 text-xs font-medium ${hasActiveKey ? 'text-emerald-700 dark:text-emerald-300' : 'text-amber-800 dark:text-amber-300'}`}>
            <span aria-hidden="true" className="h-2 w-2 rounded-full bg-current" />
            {hasActiveKey ? '已连接' : '未绑定 Key'}
          </span>
        )}
      </header>

      <ServiceShowcaseIntro
        title={ready && !signedIn ? '登录后绑定后台算力 Key' : '接入平台算力'}
        description="通过贝壳统一中转，在创作工作台使用平台开放的模型。"
        capabilities={capabilities}
        emptyCapabilities="可用类型以平台模型目录为准。"
      />
      <ServiceShowcaseSteps rows={[
        { id: 'key', label: '领取专属 Key', value: '向管理员领取以 sk-bk- 开头的专属算力 Key，粘贴前请自行保存。' },
        { id: 'account', label: '绑定账号', value: bindingGuide },
        { id: 'models', label: '选择平台模型', value: `在工作台的模型选择器中切到「${PLATFORM_PICKER_CHANNEL}」，选择可用模型。` },
      ]} />

      {ready && signedIn && !isEnterpriseManaged && (
        <form onSubmit={handleBind} aria-busy={binding} className="space-y-3 pt-5">
          <label htmlFor={inputId} className="block text-sm font-semibold">
            {hasActiveKey ? '更换 / 绑定新算力 Key' : '绑定贝壳后台算力 Key'}
          </label>
          <div className="grid items-start gap-3 @[440px]/provider:grid-cols-[minmax(0,1fr)_auto]">
            <input
              id={inputId}
              type="password"
              autoComplete="off"
              spellCheck={false}
              value={keyInput}
              disabled={binding}
              aria-invalid={Boolean(errorText)}
              aria-describedby={errorText ? `${inputId}-error` : undefined}
              onChange={(e) => setKeyInput(e.target.value)}
              placeholder="粘贴管理员发放的 sk-bk-..."
              className="settings-field h-11! w-full min-w-0 font-mono disabled:opacity-60"
            />
            <button
              type="submit"
              disabled={binding || !keyInput.trim()}
              className="settings-button-primary h-auto! min-h-11! cursor-pointer py-2! disabled:opacity-50"
            >
              {binding ? '正在激活…' : '验证并绑定激活'}
              <ArrowRight aria-hidden="true" className="h-4 w-4 shrink-0" />
            </button>
          </div>
          {errorText && (
            <p id={`${inputId}-error`} role="alert" className="text-xs text-rose-600 dark:text-rose-400">
              {errorText}
            </p>
          )}
        </form>
      )}
      {ready && signedIn && isEnterpriseManaged && (
        <div className="mt-5 flex flex-wrap items-center justify-between gap-3 rounded-xl border border-slate-200/80 bg-slate-50/75 px-4 py-3 text-xs text-slate-600 dark:border-white/[0.08] dark:bg-white/[0.03] dark:text-zinc-300">
          <span>
            企业账号已由贝壳AGI管理中心统一分配有限算力配额（可用 {Number(quota?.pointsAvailable ?? 0).toFixed(2)} 积分）；如需个人调试，可在左侧 API 列表填入本地测试 Key。
          </span>
          <a
            href={`${resolveAigcManageBaseUrl()}${resolveAigcManageEntryPath(user)}`}
            onClick={(e) => {
              if (e.metaKey || e.ctrlKey) return;
              e.preventDefault();
              window.location.assign(`${resolveAigcManageBaseUrl()}${resolveAigcManageEntryPath(user)}`);
            }}
            className="inline-flex items-center gap-1 font-medium text-slate-900 underline-offset-2 hover:underline dark:text-white"
          >
            <span>前往管理中心</span>
            <ArrowRight aria-hidden="true" className="h-3.5 w-3.5" />
          </a>
        </div>
      )}
      {ready && !signedIn && (
        <footer className="flex justify-end pt-5">
          <button type="button" onClick={() => openAuthModal('login')} className="settings-button-primary h-auto! min-h-11! cursor-pointer py-2!">
            登录
            <ArrowRight aria-hidden="true" className="h-4 w-4 shrink-0" />
          </button>
        </footer>
      )}
    </section>
  );
}
