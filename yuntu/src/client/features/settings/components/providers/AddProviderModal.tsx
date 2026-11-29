import { loadStoredProviders } from '@client/features/settings/api/providerPreferences';
import { PROTOCOL_OPTIONS,type ApiProvider,type ApiProviderProtocol } from '@client/features/settings/model/apiProviders';
import { useI18n } from '@client/shared/i18n';
import { isOfficialOpenAIHost } from '@client/shared/models/modalityPreferences';
import { isDashScopeBase } from '@shared/domain/media/imageCapabilities';
import { Eye,EyeOff,Plus,X } from 'lucide-react';
import React,{ useState } from 'react';
import { ProviderAvatarBar,cleanProviderDescription } from './ProviderBasicConfigCard';

interface ProviderPreset {
  name: string;
  protocol: ApiProviderProtocol;
  baseUrl: string;
}

const comflyFalUrl = 'https://ai.comfly.org/fal';

/** 手动选择后才填入表单，不改已配置的渠道或密钥。 */
const providerPresets: readonly ProviderPreset[] = [
  { name: 'OpenAI', protocol: 'openai', baseUrl: 'https://api.openai.com' },
  { name: 'Anthropic', protocol: 'anthropic', baseUrl: 'https://api.anthropic.com' },
  { name: 'Google Gemini', protocol: 'gemini', baseUrl: 'https://generativelanguage.googleapis.com' },
  { name: 'DeepSeek', protocol: 'openai', baseUrl: 'https://api.deepseek.com' },
  { name: '阿里云百炼', protocol: 'dashscope', baseUrl: 'https://dashscope.aliyuncs.com' },
  { name: 'Comfly · Fal', protocol: 'fal', baseUrl: comflyFalUrl },
  { name: 'Fal 直连', protocol: 'fal', baseUrl: 'https://queue.fal.run' },
  { name: '火山方舟', protocol: 'custom', baseUrl: 'https://ark.cn-beijing.volces.com/api/v3' },
  { name: '可灵官方', protocol: 'custom', baseUrl: 'https://api-singapore.klingai.com' },
  { name: '硅基流动', protocol: 'openai', baseUrl: 'https://api.siliconflow.cn' },
  { name: 'OpenRouter', protocol: 'openai', baseUrl: 'https://openrouter.ai/api/v1' },
];

interface Props {
  isOpen: boolean;
  onClose: () => void;
  onAdd: (provider: Omit<ApiProvider, 'id' | 'isRemovable'>) => string | false;
}

export function AddProviderModal({ isOpen, onClose, onAdd }: Props) {
  const [avatarUrl, setAvatarUrl] = useState<string | undefined>(undefined);
  const [builtinAvatar, setBuiltinAvatar] = useState<string | undefined>(undefined);
  const { t } = useI18n();
  const [name, setName] = useState('');
  const [providerType, setProviderType] = useState<ApiProviderProtocol>('openai');
  const [baseUrl, setBaseUrl] = useState('https://api.openai.com');
  const [apiKey, setApiKey] = useState('');
  const [showKey, setShowKey] = useState(false);
  const [catalogPath, setCatalogPath] = useState('/v1/models');

  if (!isOpen) return null;
  const comflyApiKey = providerType === 'fal' && baseUrl.trim() === comflyFalUrl
    ? loadStoredProviders().find(provider => provider.id === 'comfly_gateway' && provider.enabled !== false
      && /^https:\/\/ai\.comfly\.org(?:\/v1)?\/?$/i.test(provider.baseUrl.trim()))?.apiKey?.trim()
    : '';

  const handleTypeChange = (type: ApiProviderProtocol) => {
    setProviderType(type);
    const opt = PROTOCOL_OPTIONS.find(o => o.id === type);
    if (opt) {
      setCatalogPath(opt.defaultCatalog);
      if (type === 'gemini') {
        setBaseUrl('https://generativelanguage.googleapis.com');
      } else if (type === 'anthropic') {
        setBaseUrl('https://api.anthropic.com');
      } else if (type === 'openai') {
        setBaseUrl('https://api.openai.com');
      } else if (type === 'dashscope') {
        setBaseUrl('https://maas.qianwenaiapi.com');
      } else if (type === 'fal') {
        setBaseUrl('https://queue.fal.run');
      }
    }
  };

  const selectPreset = (value: string) => {
    const preset = providerPresets.find(item => item.name === value);
    if (!preset) return;
    handleTypeChange(preset.protocol);
    setBaseUrl(preset.baseUrl);
    setName(preset.name);
    setApiKey('');
  };

  const handleBaseUrl = (value: string) => {
    setBaseUrl(value);
    if (isDashScopeBase(value) && providerType !== 'template') {
      setProviderType('dashscope');
      setCatalogPath('/compatible-mode/v1/models');
    }
  };

  const handleSubmit = (e: React.FormEvent) => {
    e.preventDefault();
    if (!name.trim()) return;
    const added = onAdd({
      name: name.trim(),
      providerType,
      baseUrl: baseUrl.trim(),
      apiKey: apiKey.trim(),
      enabled: true,
      catalogPath: catalogPath.trim(),
      isCustom: true,
      description: cleanProviderDescription(PROTOCOL_OPTIONS.find(o => o.id === providerType)?.label) || '自定义服务商',
      ...(avatarUrl ? { avatarUrl } : {}),
      ...(builtinAvatar ? { builtinAvatar } : {}),
    });
    if (!added) return;
    setAvatarUrl(undefined);
    setBuiltinAvatar(undefined);
    setName('');
    setApiKey('');
    setShowKey(false);
    onClose();
  };

  return (
    <div className="w-full max-w-2xl space-y-5 animate-fade-in">
      {/* 头部标题 + 快速模板与关闭 */}
      <div className="flex flex-wrap items-center justify-between gap-3 pb-3 border-b border-slate-200/80 dark:border-white/10">
        <div className="flex items-center gap-2.5 min-w-0">
          <h2 className="text-base font-bold text-slate-900 dark:text-slate-100">
            {t('settings.provider.customTitle')}
          </h2>
          <span className="text-[11px] text-slate-400 dark:text-slate-500 truncate">
            {t('settings.provider.avatarHint')}
          </span>
        </div>
        <div className="flex items-center gap-2">
          <select
            aria-label={t('serviceSettings.fromPreset')}
            value=""
            onChange={e => selectPreset(e.target.value)}
            className="h-8 rounded-lg border border-slate-200 dark:border-white/10 bg-white dark:bg-[#202328] px-2.5 text-xs text-slate-700 dark:text-slate-200 outline-none focus:border-indigo-500 transition-colors"
          >
            <option value="">{t('settings.provider.presetQuickFill')}</option>
            {providerPresets.map(preset => (
              <option key={preset.name} value={preset.name} className="dark:bg-[#1a1c20]">
                {preset.name}
              </option>
            ))}
          </select>
          <button
            type="button"
            onClick={onClose}
            aria-label={t('common.cancel')}
            className="p-1.5 rounded-lg text-slate-400 hover:text-slate-700 dark:hover:text-slate-200 hover:bg-slate-100 dark:hover:bg-white/10 transition-colors"
          >
            <X className="w-4 h-4" />
          </button>
        </div>
      </div>

      <form onSubmit={handleSubmit} className="space-y-4">
        {/* 图标与自定义头像区 */}
        <ProviderAvatarBar
          preview={{
            id: 'custom_preview',
            name: name.trim() || t('settings.provider.customTitle'),
            iconType: 'custom',
            avatarUrl,
            builtinAvatar,
          }}
          onChange={patch => {
            setAvatarUrl(patch.avatarUrl);
            setBuiltinAvatar(patch.builtinAvatar);
          }}
        />

        {/* 服务商名称 */}
        <div>
          <label className="block text-xs font-medium text-slate-700 dark:text-slate-300 mb-1.5">
            {t('settings.provider.name')} <span className="text-rose-500">*</span>
          </label>
          <input
            type="text"
            required
            value={name}
            onChange={e => setName(e.target.value)}
            placeholder={t('settings.provider.namePlaceholder')}
            className="w-full h-11 px-3.5 text-sm rounded-xl border border-slate-200 dark:border-white/10 bg-slate-50/70 dark:bg-white/[0.04] text-slate-900 dark:text-slate-100 focus:bg-white dark:focus:bg-[#141619] focus:border-indigo-500 outline-none transition-all"
          />
        </div>

        {/* API 地址 (Base URL) */}
        <div>
          <label className="block text-xs font-medium text-slate-700 dark:text-slate-300 mb-1.5">
            {t('settings.provider.baseUrl')} <span className="text-rose-500">*</span>
          </label>
          <input
            type="text"
            required
            value={baseUrl}
            onChange={e => handleBaseUrl(e.target.value)}
            placeholder="https://..."
            className="w-full h-11 px-3.5 text-sm font-mono rounded-xl border border-slate-200 dark:border-white/10 bg-slate-50/70 dark:bg-white/[0.04] text-slate-900 dark:text-slate-100 focus:bg-white dark:focus:bg-[#141619] focus:border-indigo-500 outline-none transition-all"
          />
          <p className="mt-1.5 text-[11px] text-slate-400 dark:text-slate-500">
            {providerType === 'openai' && isOfficialOpenAIHost(baseUrl)
              ? t('settings.provider.openAiOfficialPresetHint')
              : t('settings.provider.baseUrlHint')}
          </p>
        </div>

        {/* API 密钥 + 独立明文切换按钮 */}
        <div>
          <label className="block text-xs font-medium text-slate-700 dark:text-slate-300 mb-1.5">
            {t('settings.provider.apiKey')}
          </label>
          <div className="flex items-center gap-2">
            <input
              type={showKey ? 'text' : 'password'}
              value={apiKey}
              onChange={e => setApiKey(e.target.value)}
              placeholder={t('serviceSettings.optionalKey')}
              className="flex-1 min-w-0 h-11 px-3.5 text-sm font-mono rounded-xl border border-slate-200 dark:border-white/10 bg-slate-50/70 dark:bg-white/[0.04] text-slate-900 dark:text-slate-100 focus:bg-white dark:focus:bg-[#141619] focus:border-indigo-500 outline-none transition-all"
            />
            <button
              type="button"
              onClick={() => setShowKey(v => !v)}
              aria-label={t(showKey ? 'settings.provider.hideKey' : 'settings.provider.showKey')}
              title={t(showKey ? 'settings.provider.hideKey' : 'settings.provider.showKey')}
              className="h-11 w-11 shrink-0 rounded-xl border border-slate-200 dark:border-white/10 bg-slate-50/70 dark:bg-white/[0.04] hover:bg-slate-100 dark:hover:bg-white/10 text-slate-500 dark:text-slate-300 flex items-center justify-center transition-colors"
            >
              {showKey ? <EyeOff className="w-4 h-4" /> : <Eye className="w-4 h-4" />}
            </button>
          </div>
          {comflyApiKey && !apiKey && (
            <button
              type="button"
              onClick={() => setApiKey(comflyApiKey)}
              className="mt-1.5 min-h-7 rounded px-1.5 text-xs text-indigo-700 hover:underline dark:text-indigo-300"
            >
              {t('serviceSettings.useComfly')}
            </button>
          )}
        </div>

        {/* 服务商协议类型 */}
        <div>
          <label className="block text-xs font-medium text-slate-700 dark:text-slate-300 mb-1.5">
            {t('settings.provider.type')}
          </label>
          <select
            value={providerType}
            onChange={e => handleTypeChange(e.target.value as ApiProviderProtocol)}
            className="w-full h-11 px-3.5 text-sm rounded-xl border border-slate-200 dark:border-white/10 bg-slate-50/70 dark:bg-white/[0.04] text-slate-900 dark:text-slate-100 focus:bg-white dark:focus:bg-[#141619] focus:border-indigo-500 outline-none transition-all"
          >
            {PROTOCOL_OPTIONS.filter(opt => opt.id !== 'sandai').map(opt => (
              <option key={opt.id} value={opt.id} className="dark:bg-[#1a1c20]">
                {t(opt.labelKey)}
              </option>
            ))}
          </select>
        </div>

        {/* 底部提交栏 */}
        <div className="flex items-center justify-end gap-2.5 pt-4 border-t border-slate-200/80 dark:border-white/10">
          <button
            type="button"
            onClick={onClose}
            className="h-9 px-4 text-xs font-medium text-slate-600 dark:text-slate-300 hover:bg-slate-100 dark:hover:bg-white/10 rounded-xl transition-colors"
          >
            {t('common.cancel')}
          </button>
          <button
            type="submit"
            disabled={!name.trim() || !baseUrl.trim()}
            className="h-9 px-4 text-xs font-medium text-white bg-indigo-600 hover:bg-indigo-700 disabled:opacity-50 rounded-xl transition-colors inline-flex items-center gap-1.5 shadow-sm"
          >
            <Plus className="w-3.5 h-3.5" />
            {t('settings.provider.createAndSave')}
          </button>
        </div>
      </form>
    </div>
  );
}
