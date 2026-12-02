import type React from 'react';
import { pickerProviderBrands } from './providerBrands';
import { isPlatformEnterpriseMode } from './platformCatalog';
import { useI18n, type Translator } from '@client/shared/i18n';
import { CUSTOM_PICKER_CHANNEL, PLATFORM_PICKER_CHANNEL } from '@shared/domain/models/platformRelayCatalog';

export type ChannelPickerTone = 'adaptive' | 'canvasDark';

export function formatPickerChannelLabel(name: string, t: Translator): string {
  if (name === '官渠') return t('promptBar.channelOfficial');
  return name;
}

interface ChannelProviderFilterHeaderProps {
  fixedChannels: readonly string[];
  activeChannel: string;
  onSelectChannel: (channel: string) => void;
  providers: readonly string[];
  activeProvider: string;
  onSelectProvider: (provider: string) => void;
  tone?: ChannelPickerTone;
  compact?: boolean;
  stopMouseDown?: boolean;
  preserveFocusOnClick?: boolean;
}

/** 弹窗共用的两级渠道筛选栏：一级固定渠道页签 + 二级服务商筛选标签。 */
export function ChannelProviderFilterHeader({
  fixedChannels,
  activeChannel,
  onSelectChannel,
  providers,
  activeProvider,
  onSelectProvider,
  tone = 'adaptive',
  compact = false,
  stopMouseDown = false,
  preserveFocusOnClick = false,
}: ChannelProviderFilterHeaderProps) {
  const { t } = useI18n();
  const dark = tone === 'canvasDark';
  const handleMouseDown = (event: React.MouseEvent) => {
    if (preserveFocusOnClick) event.preventDefault();
    if (stopMouseDown) event.stopPropagation();
  };

  const trackClass = dark
    ? 'mb-1.5 flex gap-1 rounded-xl bg-[#18181b] p-1'
    : 'mb-1 flex gap-0.5 rounded-xl bg-slate-100 p-0.5 dark:bg-white/[0.06]';

  const tabClass = (selected: boolean) => {
    if (dark) {
      return `${compact ? 'h-6' : 'min-h-7'} flex-1 cursor-pointer rounded-lg px-2 text-xs font-medium transition-colors focus-visible:outline focus-visible:outline-2 focus-visible:outline-indigo-500 ${
        selected ? 'bg-[#2e2e33] text-white shadow-xs' : 'text-zinc-400 hover:text-zinc-200'
      }`;
    }
    return `${compact ? 'min-h-6' : 'min-h-7'} flex-1 cursor-pointer rounded-lg px-2 text-xs transition-colors focus-visible:outline focus-visible:outline-2 focus-visible:outline-indigo-500 ${
      selected
        ? 'bg-white font-semibold text-slate-900 shadow-sm dark:bg-white/[0.12] dark:text-white'
        : 'text-slate-600 hover:text-slate-900 dark:text-slate-400 dark:hover:text-white'
    }`;
  };

  const brands = pickerProviderBrands(providers);
  const providerChipClass = (selected: boolean) => {
    if (dark) {
      return selected ? 'bg-white/15 text-white' : 'text-zinc-300 hover:bg-white/[0.07]';
    }
    return selected
      ? 'bg-slate-200 text-slate-950 dark:bg-white/15 dark:text-white'
      : 'text-slate-600 hover:bg-slate-100 dark:text-slate-300 dark:hover:bg-white/[0.07]';
  };

  return (
    <>
      {fixedChannels.length > 1 && (
        <div role="group" aria-label={t('promptBar.modelChannels')} className={trackClass}>
          {fixedChannels.map((name) => (
            <button
              key={name}
              type="button"
              aria-pressed={name === activeChannel}
              onMouseDown={handleMouseDown}
              onClick={() => onSelectChannel(name)}
              className={tabClass(name === activeChannel)}
            >
              {formatPickerChannelLabel(name, t)}
            </button>
          ))}
        </div>
      )}

      {providers.length > 0 && (
        <div role="group" aria-label={t('promptBar.providerFilter')} className={`mb-1 flex max-h-36 shrink-0 flex-wrap gap-1 overflow-y-auto overscroll-contain border-b py-1 [scrollbar-width:thin] ${dark ? 'border-white/10' : 'border-slate-200/75 dark:border-white/10'}`}>
          {Array.from(brands, ([provider, { label, logo }]) => (
            <button
              key={provider}
              type="button"
              aria-pressed={activeProvider === provider}
              onMouseDown={handleMouseDown}
              onClick={() => onSelectProvider(provider)}
              className={`inline-flex min-h-7 max-w-full shrink-0 cursor-pointer items-center gap-1.5 rounded-lg px-2 text-xs font-medium leading-none whitespace-nowrap transition-colors focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-indigo-500 ${providerChipClass(activeProvider === provider)}`}
              title={label}
            >
              {logo && <img src={logo} alt="" draggable={false} className="size-4 shrink-0 rounded-sm bg-white object-contain" />}
              <span className="truncate">{label}</span>
            </button>
          ))}
        </div>
      )}
    </>
  );
}

interface ChannelEmptyConnectStateProps {
  onConnect: () => void;
  activeChannel?: string;
  onSwitchChannel?: (channel: string) => void;
  tone?: ChannelPickerTone;
  stopMouseDown?: boolean;
  preserveFocusOnClick?: boolean;
}

/** 来源或服务商无模型时的统一样式提示与快捷引导操作。 */
export function ChannelEmptyConnectState({
  onConnect,
  activeChannel,
  onSwitchChannel,
  tone = 'adaptive',
  stopMouseDown = false,
  preserveFocusOnClick = false,
}: ChannelEmptyConnectStateProps) {
  const { t } = useI18n();
  const dark = tone === 'canvasDark';
  const enterprise = isPlatformEnterpriseMode();
  const isPlatformEmpty = activeChannel === PLATFORM_PICKER_CHANNEL;
  const canSwitchToCustom = !enterprise && isPlatformEmpty && Boolean(onSwitchChannel);
  const emptyMessage = isPlatformEmpty
    ? '当前模态暂无平台算力模型'
    : activeChannel === CUSTOM_PICKER_CHANNEL
      ? '暂未配置自配模型'
      : t('promptBar.noModelsInChannel');
  const actionLabel = enterprise
    ? '前往渠道配置'
    : canSwitchToCustom
      ? '切换至自配'
      : activeChannel === CUSTOM_PICKER_CHANNEL
        ? '去配置自配接口'
        : t('promptBar.goConnectChannel');

  return (
    <div className={dark ? 'px-3 py-6 text-center' : 'px-3 py-6 text-center'}>
      <p className={dark ? 'text-xs text-zinc-400' : 'text-xs text-slate-500 dark:text-slate-400'}>
        {emptyMessage}
      </p>
      <button
        type="button"
        onMouseDown={(event) => {
          if (preserveFocusOnClick) event.preventDefault();
          if (stopMouseDown) event.stopPropagation();
        }}
        onClick={() => {
          if (canSwitchToCustom) onSwitchChannel?.(CUSTOM_PICKER_CHANNEL);
          else onConnect();
        }}
        className={
          dark
            ? 'mt-2.5 inline-flex cursor-pointer items-center rounded-lg border border-white/15 bg-white/[0.06] px-3 py-1 text-xs font-medium text-zinc-100 transition hover:bg-white/[0.12]'
            : 'mt-2.5 inline-flex cursor-pointer items-center rounded-lg border border-slate-200/90 bg-slate-50 px-3 py-1 text-xs font-medium text-slate-700 transition hover:bg-slate-100 dark:border-white/15 dark:bg-white/[0.06] dark:text-slate-200 dark:hover:bg-white/[0.12]'
        }
      >
        {actionLabel}
      </button>
    </div>
  );
}
