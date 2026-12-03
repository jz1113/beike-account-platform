import { useI18n } from '@client/shared/i18n';
import { Check, ChevronDown } from 'lucide-react';
import { useEffect, useRef, useState } from 'react';
import { VOLC_TOS_REGIONS } from '../../model/storageValidation';
import { StorageUnderlineInput } from './StorageProviderFieldsets';

export interface TosStorageFieldsProps {
  storageBucketName: string;
  setStorageBucketName: (v: string) => void;
  storageRegion: string;
  setStorageRegion?: (v: string) => void;
  storageEndpoint: string;
  setStorageEndpoint: (v: string) => void;
  storageApiPrefix?: string;
  setStorageApiPrefix?: (v: string) => void;
  storageMaterialsPrefix?: string;
  setStorageMaterialsPrefix?: (v: string) => void;
  storageAccessKeyId: string;
  setStorageAccessKeyId: (v: string) => void;
  storageSecretAccessKey: string;
  setStorageSecretAccessKey: (v: string) => void;
  showStorageSecret: boolean;
  setShowStorageSecret: (v: boolean) => void;
  storagePublicDomain: string;
  setStoragePublicDomain: (v: string) => void;
}

export function TosStorageFields(p: TosStorageFieldsProps) {
  const { t } = useI18n();

  const handleRegionSelect = (regionId: string) => {
    p.setStorageRegion?.(regionId);
    const matched = VOLC_TOS_REGIONS.find((r) => r.id === regionId);
    const cur = p.storageEndpoint.trim();
    const isTemplate = !cur || /^https?:\/\/tos(?:-s3)?-[a-z0-9-]+\.volces\.com\/?$/i.test(cur);
    if (matched && isTemplate) {
      p.setStorageEndpoint(matched.endpoint);
    }
  };

  return (
    <div className="space-y-5">
      <StorageUnderlineInput
        id="tos-bucket"
        label="Bucket"
        value={p.storageBucketName}
        onChange={(e) => p.setStorageBucketName(e.target.value)}
        placeholder={t('settings.storage.bucketPlaceholder')}
        maskable
      />
      <TosRegionSelect
        value={p.storageRegion || 'cn-beijing'}
        label={t('settings.storage.tosRegion')}
        onChange={handleRegionSelect}
      />
      <StorageUnderlineInput
        id="tos-endpoint"
        label="Endpoint"
        value={p.storageEndpoint}
        onChange={(e) => p.setStorageEndpoint(e.target.value)}
        placeholder={t('settings.storage.tosEndpointPlaceholder')}
      />
      <StorageUnderlineInput
        id="tos-api-prefix"
        label={t('settings.storage.apiPrefix')}
        value={p.storageApiPrefix || ''}
        onChange={(e) => p.setStorageApiPrefix?.(e.target.value)}
        placeholder={t('settings.storage.apiPrefixPlaceholder')}
      />
      <StorageUnderlineInput
        id="tos-materials-prefix"
        label={t('settings.storage.mediaPrefix')}
        value={p.storageMaterialsPrefix || ''}
        onChange={(e) => p.setStorageMaterialsPrefix?.(e.target.value)}
        placeholder={t('settings.storage.mediaPrefixPlaceholder')}
      />
      <StorageUnderlineInput
        id="tos-ak-id"
        label="AccessKey ID"
        value={p.storageAccessKeyId}
        onChange={(e) => p.setStorageAccessKeyId(e.target.value)}
        placeholder={t('settings.storage.ossAkPlaceholder')}
      />
      <StorageUnderlineInput
        id="tos-ak-secret"
        label="SecretAccessKey"
        value={p.storageSecretAccessKey}
        onChange={(e) => p.setStorageSecretAccessKey(e.target.value)}
        isSecret
        secretVisible={p.showStorageSecret}
        onToggleSecret={() => p.setShowStorageSecret(!p.showStorageSecret)}
      />
      <details open={Boolean(p.storagePublicDomain.trim())} className="pt-1">
        <summary className="cursor-pointer select-none text-xs text-slate-400 hover:text-slate-600 dark:text-slate-500 dark:hover:text-slate-300">
          {t('settings.storage.publicDomain')}
        </summary>
        <div className="pt-3">
          <StorageUnderlineInput
            id="tos-public-domain"
            label={t('settings.storage.publicDomain')}
            value={p.storagePublicDomain}
            onChange={(e) => p.setStoragePublicDomain(e.target.value)}
            placeholder="https://cdn.example.com"
            hint={t('settings.storage.tosDomainHint')}
            maskable
          />
        </div>
      </details>
    </div>
  );
}

function TosRegionSelect({
  value,
  label,
  onChange,
}: {
  value: string;
  label: string;
  onChange: (regionId: string) => void;
}) {
  const [open, setOpen] = useState(false);
  const rootRef = useRef<HTMLDivElement>(null);
  const selected = VOLC_TOS_REGIONS.find((r) => r.id === value) ?? VOLC_TOS_REGIONS[0];

  useEffect(() => {
    if (!open) return;
    const onPointerDown = (event: PointerEvent) => {
      if (rootRef.current && !rootRef.current.contains(event.target as Node)) setOpen(false);
    };
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === 'Escape') setOpen(false);
    };
    document.addEventListener('pointerdown', onPointerDown);
    document.addEventListener('keydown', onKeyDown);
    return () => {
      document.removeEventListener('pointerdown', onPointerDown);
      document.removeEventListener('keydown', onKeyDown);
    };
  }, [open]);

  return (
    <div ref={rootRef} className="relative space-y-1">
      <label htmlFor="tos-region" className="block text-sm font-bold text-slate-900 select-none dark:text-slate-200">
        {label}
      </label>
      <div className="relative flex items-center border-b border-slate-200/90 focus-within:border-slate-800 dark:focus-within:border-white/40 transition-colors dark:border-white/10">
        <button
          id="tos-region"
          type="button"
          aria-haspopup="listbox"
          aria-expanded={open}
          aria-controls="tos-region-listbox"
          onClick={() => setOpen((prev) => !prev)}
          className="storage-underline-input flex w-full items-center justify-between bg-transparent border-0 px-0 py-2.5 text-left text-sm text-slate-900 focus:outline-none focus:ring-0 leading-relaxed cursor-pointer dark:text-slate-100"
        >
          <span className="truncate">{selected.name}</span>
          <ChevronDown className={`mr-1.5 h-4 w-4 shrink-0 text-slate-400 transition-transform duration-150 ${open ? 'rotate-180' : ''}`} />
        </button>
      </div>
      {open && (
        <ul
          id="tos-region-listbox"
          role="listbox"
          aria-label={label}
          className="absolute left-0 right-0 top-full z-40 mt-1.5 max-h-60 overflow-y-auto rounded-xl border border-slate-200/90 bg-white p-1 shadow-lg dark:border-white/10 dark:bg-[#1e1f22]"
        >
          {VOLC_TOS_REGIONS.map((reg) => {
            const active = reg.id === selected.id;
            return (
              <li key={reg.id} role="option" aria-selected={active}>
                <button
                  type="button"
                  onClick={() => {
                    onChange(reg.id);
                    setOpen(false);
                  }}
                  className={`flex w-full items-center justify-between rounded-lg px-3 py-2 text-left text-sm transition-colors cursor-pointer ${
                    active
                      ? 'bg-slate-100 font-medium text-slate-950 dark:bg-white/10 dark:text-white'
                      : 'text-slate-700 hover:bg-slate-50 dark:text-slate-300 dark:hover:bg-white/[0.06]'
                  }`}
                >
                  <span>{reg.name}</span>
                  {active && <Check className="h-3.5 w-3.5 shrink-0" />}
                </button>
              </li>
            );
          })}
        </ul>
      )}
    </div>
  );
}
