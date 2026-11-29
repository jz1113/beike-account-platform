import { useI18n } from '@client/shared/i18n';
import { useState } from 'react';
import { Activity, AlertCircle, CheckCircle2, ChevronDown, ChevronRight, Eye, EyeOff, Loader2, Save } from 'lucide-react';
import { connectionTestMessage, type ApiProvider, PROTOCOL_OPTIONS, type ApiProviderProtocol } from '../../model/apiProviders';
import type { ImageRequestTemplate } from '@shared/contracts/generate';
import { SAND_AI_BASE_URL, SAND_AI_CHINA_BASE_URL } from '@shared/domain/media/videoChannels';
import { parseCurl, qwenAsyncPreset, qwenSyncPreset } from '../../model/curlTemplate';
import { isOfficialOpenAIHost } from '@client/shared/models/modalityPreferences';
import { ProviderAvatarBar, INPUT_CLS } from "./ProviderBrandControls";
import type { Props } from "./ProviderBrandControls";

export { ProviderBrandAvatar, cleanProviderDescription, providerEndpointHost, ProviderAvatarBar } from "./ProviderBrandControls";

export function ProviderBasicConfigCard({
  provider,
  onUpdate,
  onSave,
  onTest,
  isTesting,
  isSaving,
  testOutcome,
  hideAvatarBar = false,
}: Props) {
  const { t } = useI18n();
  const [showKey, setShowKey] = useState(false);
  const [catalogOpen, setCatalogOpen] = useState(false);
  const [curlText, setCurlText] = useState('');

  const currentProtocol = PROTOCOL_OPTIONS.find(p => p.id === provider.providerType) || PROTOCOL_OPTIONS[0];
  const isSandAI = provider.id === 'sandai';
  const verificationPending = testOutcome?.queueUnverified === true;

  const handleTypeChange = (type: ApiProviderProtocol) => {
    const opt = PROTOCOL_OPTIONS.find(p => p.id === type);
    onUpdate({
      providerType: type,
      catalogPath: opt?.defaultCatalog || provider.catalogPath,
    });
  };

  return (
    <div className="space-y-5">
      {!hideAvatarBar && (
        <ProviderAvatarBar
          preview={provider}
          onChange={(patch) => onUpdate(patch)}
        />
      )}

      {/* 1. 服务商名称 */}
      <div>
        <label className="block text-xs font-medium text-slate-600 dark:text-slate-300 mb-1.5">
          {t('settings.provider.name')}
        </label>
        <input
          type="text"
          value={provider.name}
          onChange={e => onUpdate({ name: e.target.value })}
          className={INPUT_CLS}
          placeholder={t('settings.provider.namePlaceholder')}
        />
      </div>

      {/* 2. API 地址 (Base URL) */}
      <div>
        <label className="block text-xs font-medium text-slate-600 dark:text-slate-300 mb-1.5">
          {t('settings.provider.baseUrl')}
        </label>
        {isSandAI ? <select
          aria-label={t('settings.provider.baseUrl')}
          value={provider.baseUrl.trim().replace(/\/+$/, '').toLowerCase()}
          onChange={e => onUpdate({ baseUrl: e.target.value })}
          className={INPUT_CLS}
        >
          <option value={SAND_AI_CHINA_BASE_URL}>{t('serviceSettings.sandChina')} · {SAND_AI_CHINA_BASE_URL}</option>
          <option value={SAND_AI_BASE_URL}>{t('serviceSettings.sandGlobal')} · {SAND_AI_BASE_URL}</option>
        </select> : <input
          type="text"
          value={provider.baseUrl}
          onChange={e => onUpdate({ baseUrl: e.target.value })}
          placeholder="https://api.example.com"
          className={`${INPUT_CLS} font-mono text-[13px]`}
        />}
        <p className="mt-1.5 text-[11px] text-slate-400 dark:text-slate-500">
          {t(isSandAI ? 'serviceSettings.sandRegionHint' : 'settings.provider.baseUrlHint')}
        </p>
      </div>

      {/* 3. API 密钥 (API Key) + 独立方形眼睛按钮 */}
      <div>
        <div className="flex items-center justify-between mb-1.5">
          <label className="text-xs font-medium text-slate-600 dark:text-slate-300">
            {t('settings.provider.apiKey')}
          </label>
          {testOutcome && (
            <span role="status" className={`inline-flex items-center gap-1 text-[11px] font-medium ${
              verificationPending ? 'text-amber-700 dark:text-amber-400'
                : testOutcome.ok ? 'text-emerald-600 dark:text-emerald-400' : 'text-rose-600 dark:text-rose-400'
            }`}>
              {verificationPending ? (
                <>
                  <AlertCircle className="w-3.5 h-3.5" />
                  {t('serviceErrors.falQueueUnverified')}
                </>
              ) : testOutcome.ok ? (
                <>
                  <CheckCircle2 className="w-3.5 h-3.5" />
                  {t('settings.provider.connected')}
                </>
              ) : (
                <>
                  <AlertCircle className="w-3.5 h-3.5" />
                  {t('settings.provider.connectionFailed')}
                </>
              )}
            </span>
          )}
        </div>
        <div className="flex items-center gap-2">
          <input
            type={showKey ? 'text' : 'password'}
            value={provider.apiKey}
            onChange={e => onUpdate({ apiKey: e.target.value })}
            placeholder="sk-..."
            autoComplete="off"
            spellCheck={false}
            className={`${INPUT_CLS} flex-1 min-w-0 font-mono text-[13px]`}
          />
          <button
            type="button"
            onClick={() => setShowKey(!showKey)}
            aria-label={t(showKey ? 'settings.provider.hideKey' : 'settings.provider.showKey')}
            aria-pressed={showKey}
            className="inline-flex h-11 w-11 shrink-0 cursor-pointer items-center justify-center rounded-xl border border-slate-200/90 bg-white text-slate-500 transition hover:bg-slate-50 hover:text-slate-900 dark:border-white/12 dark:bg-white/[0.03] dark:text-slate-400 dark:hover:bg-white/[0.08] dark:hover:text-white"
          >
            {showKey ? <EyeOff className="w-4 h-4" /> : <Eye className="w-4 h-4" />}
          </button>
        </div>
        {verificationPending && testOutcome && (
          <p className="mt-1.5 text-[11px] leading-tight text-amber-700 dark:text-amber-400">
            {connectionTestMessage(testOutcome, t)}
          </p>
        )}
        {testOutcome && !testOutcome.ok && (
          <p role="alert" className="mt-1.5 text-[11px] text-rose-500 dark:text-rose-400 leading-tight">
            {connectionTestMessage(testOutcome, t)}
          </p>
        )}
      </div>

      {/* 4. 服务商类型 / 调用协议 */}
      <div>
        <div className="flex items-center justify-between mb-1.5">
          <label className="text-xs font-medium text-slate-600 dark:text-slate-300">
            {t('settings.provider.type')}
          </label>
          <span className="text-[11px] text-slate-400 font-mono">
            {t(currentProtocol.formatKey)}
          </span>
        </div>
        <select
          disabled={provider.id === 'sandai'}
          value={provider.providerType}
          onChange={e => handleTypeChange(e.target.value as ApiProviderProtocol)}
          className={INPUT_CLS}
        >
          {PROTOCOL_OPTIONS.filter(opt => opt.id !== 'sandai' || provider.id === 'sandai').map(opt => (
            <option key={opt.id} value={opt.id} className="dark:bg-[#1a1c20]">
              {t(opt.labelKey)}
            </option>
          ))}
        </select>
      </div>

      {provider.providerType === 'openai' && (
        <div>
          <div className="flex items-center justify-between mb-1.5">
            <label className="text-xs font-medium text-slate-600 dark:text-slate-300">
              {t('settings.provider.apiTemplate')}
            </label>
            <span className="text-[11px] text-slate-400 font-mono">
              {t(isOfficialOpenAIHost(provider.baseUrl)
                ? 'settings.provider.apiTemplateOfficialHint'
                : 'settings.provider.apiTemplateRelayHint')}
            </span>
          </div>
          <select
            aria-label={t('settings.provider.apiTemplate')}
            value={provider.apiTemplate || ''}
            onChange={e => onUpdate({ apiTemplate: (e.target.value || undefined) as ApiProvider['apiTemplate'] })}
            className={INPUT_CLS}
          >
            <option value="" className="dark:bg-[#1a1c20]">
              {t(isOfficialOpenAIHost(provider.baseUrl)
                ? 'settings.provider.apiTemplateAutoResponses'
                : 'settings.provider.apiTemplateAutoChat')}
            </option>
            <option value="responses" className="dark:bg-[#1a1c20]">
              {t('settings.provider.apiTemplateResponses')}
            </option>
            <option value="chat_completions" className="dark:bg-[#1a1c20]">
              {t('settings.provider.apiTemplateChat')}
            </option>
          </select>
        </div>
      )}

      {provider.providerType === 'template' && (
        <TemplateFields
          provider={provider}
          curlText={curlText}
          onCurlText={setCurlText}
          onUpdate={onUpdate}
        />
      )}

      {/* 模型目录设置高级折叠面板 */}
      {provider.providerType !== 'sandai' && <div className="border border-slate-200/80 dark:border-white/[0.08] rounded-xl overflow-hidden">
        <button
          type="button"
          onClick={() => setCatalogOpen(!catalogOpen)}
          className="w-full px-3.5 py-2.5 flex items-center justify-between text-left text-xs font-medium text-slate-600 dark:text-slate-400 hover:bg-slate-50 dark:hover:bg-white/[0.04] transition-colors"
        >
          <span className="flex items-center gap-1.5">
            {catalogOpen ? <ChevronDown className="w-3.5 h-3.5" /> : <ChevronRight className="w-3.5 h-3.5" />}
            {t('settings.provider.catalogPath')}
          </span>
          <span className="text-[11px] text-slate-400 font-mono">
            {provider.catalogPath || t('settings.provider.catalogDefault')}
          </span>
        </button>
        {catalogOpen && (
          <div className="p-3.5 bg-slate-50/50 dark:bg-white/[0.02] border-t border-slate-200/70 dark:border-white/[0.06] space-y-2">
            <label className="block text-[11px] text-slate-500 dark:text-slate-400">
              {t('settings.provider.catalogHint')}
            </label>
            <input
              type="text"
              value={provider.catalogPath || ''}
              onChange={e => onUpdate({ catalogPath: e.target.value })}
              placeholder={currentProtocol.defaultCatalog}
              className="w-full px-3 py-2 text-xs font-mono rounded-lg border border-slate-200 dark:border-white/10 bg-white dark:bg-white/5 outline-none focus:border-indigo-500"
            />
          </div>
        )}
      </div>}

      {/* 底部操作条：检测连接 + 保存配置 */}
      <div className="pt-2 flex flex-col sm:flex-row sm:items-center justify-between gap-3 border-t border-slate-200/70 dark:border-white/[0.08]">
        <span className="text-[11px] text-slate-400 dark:text-slate-500">
          {t('settings.provider.saveHint')}
        </span>
        <div className="flex items-center gap-2 self-end sm:self-auto shrink-0">
          <button
            type="button"
            onClick={onTest}
            disabled={isTesting || !provider.apiKey.trim() || !provider.baseUrl.trim()}
            title={t('settings.provider.testHint')}
            className="h-10 px-4 text-xs font-medium rounded-xl border border-slate-200 dark:border-white/12 bg-white dark:bg-white/[0.04] hover:bg-slate-50 dark:hover:bg-white/[0.08] text-slate-700 dark:text-slate-200 disabled:opacity-50 transition-all inline-flex items-center gap-1.5"
          >
            {isTesting ? <Loader2 className="w-3.5 h-3.5 animate-spin" /> : <Activity className="w-3.5 h-3.5" />}
            <span>{t(isTesting ? 'settings.provider.testing' : 'settings.provider.test')}</span>
          </button>
          <button
            type="button"
            onClick={onSave}
            disabled={isSaving}
            className="h-10 px-5 text-xs font-semibold rounded-xl bg-slate-900 hover:bg-slate-800 text-white disabled:opacity-50 transition-all shadow-xs inline-flex items-center justify-center gap-1.5 dark:bg-white dark:hover:bg-slate-200 dark:text-slate-900"
          >
            {isSaving ? <Loader2 className="w-3.5 h-3.5 animate-spin" /> : <Save className="w-3.5 h-3.5" />}
            <span>{t(isSaving ? 'settings.provider.saving' : 'settings.storage.saveConfig')}</span>
          </button>
        </div>
      </div>
    </div>
  );
}

function TemplateFields({
  provider,
  curlText,
  onCurlText,
  onUpdate,
}: {
  provider: ApiProvider;
  curlText: string;
  onCurlText: (value: string) => void;
  onUpdate: (updates: Partial<ApiProvider>) => void;
}) {
  const { t } = useI18n();
  const template = provider.requestTemplate;
  const fieldClass = 'w-full px-2.5 py-1.5 text-xs font-mono rounded-lg border border-slate-200 dark:border-white/10 bg-white dark:bg-white/5 outline-none focus:border-indigo-500';
  const update = (patch: Partial<ImageRequestTemplate>) => onUpdate({ requestTemplate: { submit: template?.submit || { url: provider.baseUrl }, result: template?.result || {}, ...template, ...patch } });

  return (
    <div className="space-y-3 rounded-xl border border-slate-200/70 dark:border-white/10 p-3.5">
      <div className="text-xs font-medium text-slate-700 dark:text-slate-300">{t('serviceSettings.template.curlImport')}</div>
      <textarea
        value={curlText}
        onChange={(event) => onCurlText(event.target.value)}
        placeholder={t('serviceSettings.template.curlExample')}
        className={`${fieldClass} min-h-24`}
      />
      <div className="flex flex-wrap gap-2">
        <button type="button" onClick={() => update(parseCurl(curlText))} className="px-3 py-1.5 text-xs rounded-lg border border-slate-200 dark:border-white/10">{t('serviceSettings.template.curlParse')}</button>
        <button type="button" onClick={() => onUpdate({ requestTemplate: qwenSyncPreset(provider.baseUrl) })} className="px-3 py-1.5 text-xs rounded-lg border border-slate-200 dark:border-white/10">{t('serviceSettings.template.qwenSync')}</button>
        <button type="button" onClick={() => onUpdate({ requestTemplate: qwenAsyncPreset(provider.baseUrl) })} className="px-3 py-1.5 text-xs rounded-lg border border-slate-200 dark:border-white/10">{t('serviceSettings.template.qwenAsync')}</button>
      </div>
      <label className="block text-[11px] text-slate-500 dark:text-slate-400">
        {t('serviceSettings.template.imageUrlPath')}
        <input value={template?.result.imageUrlPath || ''} onChange={(event) => update({ result: { ...template?.result, imageUrlPath: event.target.value } })} placeholder="output.choices.0.message.content.0.image" className={`${fieldClass} mt-1`} />
      </label>
      <label className="block text-[11px] text-slate-500 dark:text-slate-400">
        {t('serviceSettings.template.taskIdPath')}
        <input value={template?.result.taskIdPath || ''} onChange={(event) => update({ result: { ...template?.result, taskIdPath: event.target.value } })} placeholder="output.task_id" className={`${fieldClass} mt-1`} />
      </label>
      <label className="block text-[11px] text-slate-500 dark:text-slate-400">
        {t('serviceSettings.template.pollingUrl')}
        <input value={template?.poll?.url || ''} onChange={(event) => update({ poll: { ...template?.poll, url: event.target.value, successValues: template?.poll?.successValues || ['SUCCEEDED'], failureValues: template?.poll?.failureValues || ['FAILED'] } })} placeholder="https://example.com/tasks/{{taskId}}" className={`${fieldClass} mt-1`} />
      </label>
      <div className="grid grid-cols-2 gap-2">
        <label className="block text-[11px] text-slate-500 dark:text-slate-400">
          {t('serviceSettings.template.statusPath')}
          <input value={template?.poll?.statusPath || ''} onChange={(event) => update({ poll: { url: template?.poll?.url || '', ...template?.poll, statusPath: event.target.value } })} className={`${fieldClass} mt-1`} />
        </label>
        <label className="block text-[11px] text-slate-500 dark:text-slate-400">
          {t('serviceSettings.template.errorPath')}
          <input value={template?.poll?.errorPath || ''} onChange={(event) => update({ poll: { url: template?.poll?.url || '', ...template?.poll, errorPath: event.target.value } })} className={`${fieldClass} mt-1`} />
        </label>
      </div>
      <p className="text-[11px] leading-relaxed text-slate-400">{t('serviceSettings.template.variables', {
        variables: '{{model}} {{prompt}} {{size}} {{width}} {{height}} {{n}} {{images}} {{negativePrompt}} {{taskId}}', key: '{{apiKey}}',
      })}</p>
    </div>
  );
}
