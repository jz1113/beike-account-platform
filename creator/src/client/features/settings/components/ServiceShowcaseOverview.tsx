import { AudioLines, Image as ImageIcon, MessageSquare, Video } from 'lucide-react';
import { useI18n } from '@client/shared/i18n';
import type { ModalityStorageKind } from '@shared/domain/models/modalityDefaults';

const CAPABILITY_ITEMS = [
  { kind: 'chat', labelKey: 'settings.provider.capChat', Icon: MessageSquare },
  { kind: 'image', labelKey: 'settings.provider.capImage', Icon: ImageIcon },
  { kind: 'video', labelKey: 'settings.provider.capVideo', Icon: Video },
  { kind: 'voice', labelKey: 'settings.provider.capVoice', Icon: AudioLines },
] as const;

export function ServiceShowcaseIntro({ title, description, capabilities, emptyCapabilities }: {
  title: string;
  description: string;
  capabilities: ReadonlySet<ModalityStorageKind>;
  emptyCapabilities?: string;
}) {
  const { t } = useI18n();

  return (
    <div className="grid grow gap-5 py-6 @[440px]/provider:min-h-40 @[440px]/provider:grid-cols-[minmax(0,1fr)_minmax(8rem,0.48fr)] @[440px]/provider:pt-9">
      <div className="flex min-w-0 flex-col justify-between gap-3 @[440px]/provider:gap-6">
        <h3 className="text-2xl leading-tight font-semibold tracking-tight [overflow-wrap:anywhere] @[440px]/provider:text-[clamp(1.75rem,6.5cqi,2.5rem)]">
          {title}
        </h3>
        <p className="text-[13px] leading-5 text-slate-600 [overflow-wrap:anywhere] dark:text-stone-400">
          {description}
        </p>
      </div>
      <div className="min-w-0 self-start @[440px]/provider:mt-1 @[440px]/provider:border-l @[440px]/provider:border-[var(--settings-provider-border)] @[440px]/provider:pl-5">
        <h3 className="mb-3 text-sm font-medium">{t('settings.provider.capabilitiesLabel')}</h3>
        {capabilities.size === 0 && emptyCapabilities ? (
          <p className="text-[13px] leading-5 text-slate-600 dark:text-stone-400">{emptyCapabilities}</p>
        ) : (
          <ul className="grid grid-cols-2 gap-x-3 gap-y-3">
            {CAPABILITY_ITEMS.filter(({ kind }) => capabilities.has(kind)).map(({ kind, labelKey, Icon }) => (
              <li key={kind} className="flex min-w-0 items-center gap-2 text-sm leading-5 text-slate-600 dark:text-stone-400">
                <Icon aria-hidden="true" className="h-4 w-4 shrink-0" />
                <span className="[overflow-wrap:anywhere]">{t(labelKey)}</span>
              </li>
            ))}
          </ul>
        )}
      </div>
    </div>
  );
}

export function ServiceShowcaseSteps({ rows }: { rows: readonly { id: string; label: string; value: string }[] }) {
  return (
    <ol className="list-none divide-y divide-[var(--settings-provider-border)] border-y border-[var(--settings-provider-border)] @[440px]/provider:flex @[440px]/provider:grow @[440px]/provider:flex-col">
      {rows.map((row, index) => (
        <li key={row.id} className="grid grid-cols-[auto_minmax(0,1fr)] items-start gap-x-3 gap-y-1 py-3 leading-5 @[380px]/provider:grid-cols-[auto_minmax(7.25rem,0.34fr)_minmax(0,1fr)] @[380px]/provider:items-center @[440px]/provider:min-h-16 @[440px]/provider:grow">
          <span aria-hidden="true" className="row-span-2 grid h-6 w-6 place-items-center rounded-full border border-[var(--settings-provider-border)] text-[11px] text-slate-600 tabular-nums dark:text-stone-400 @[380px]/provider:row-span-1">
            {String(index + 1).padStart(2, '0')}
          </span>
          <p className="text-sm font-semibold">{row.label}</p>
          <p className="text-[13px] text-slate-600 [overflow-wrap:anywhere] dark:text-stone-400">{row.value}</p>
        </li>
      ))}
    </ol>
  );
}
