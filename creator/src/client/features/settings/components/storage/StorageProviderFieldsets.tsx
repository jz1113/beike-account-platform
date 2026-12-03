import { useI18n } from '@client/shared/i18n';
import type React from 'react';
import { useEffect, useRef, useState, type CSSProperties } from 'react';
import { Check, ChevronDown, Eye, EyeOff } from 'lucide-react';
import { type StorageProvider, QINIU_ZONES } from '../../model/storageValidation';
import { TosStorageFields } from './TosStorageFields';

export interface StorageUnderlineInputProps {
  id: string;
  label: string;
  value: string;
  onChange: (e: React.ChangeEvent<HTMLInputElement>) => void;
  placeholder?: string;
  hint?: string;
  isSecret?: boolean;
  secretVisible?: boolean;
  onToggleSecret?: () => void;
  maskable?: boolean;
}

const MASK_TEXT_STYLE = { WebkitTextSecurity: 'disc' } as CSSProperties;

export function StorageUnderlineInput({
  id,
  label,
  value,
  onChange,
  placeholder,
  hint,
  isSecret = false,
  secretVisible = false,
  onToggleSecret,
  maskable = false,
}: StorageUnderlineInputProps) {
  const { t } = useI18n();
  const [masked, setMasked] = useState(false);

  const showToggle = (isSecret && Boolean(onToggleSecret)) || maskable;
  const isRevealed = isSecret ? secretVisible : !masked;
  const handleToggle = () => {
    if (isSecret && onToggleSecret) {
      onToggleSecret();
      return;
    }
    setMasked((prev) => !prev);
  };

  return (
    <div className="space-y-1">
      <label htmlFor={id} className="block text-sm font-bold text-slate-900 dark:text-slate-200 select-none">
        {label}
      </label>
      <div className="relative flex items-center border-b border-slate-200/90 dark:border-white/10 focus-within:border-slate-800 dark:focus-within:border-white/40 transition-colors">
        <input
          id={id}
          name={`beike-storage-${id}`}
          type={isSecret && !secretVisible ? 'password' : 'text'}
          value={value}
          onChange={onChange}
          placeholder={placeholder}
          autoComplete={isSecret ? 'new-password' : 'off'}
          autoCorrect="off"
          autoCapitalize="none"
          spellCheck={false}
          data-lpignore="true"
          data-1p-ignore="true"
          data-form-type="other"
          style={maskable && masked ? MASK_TEXT_STYLE : undefined}
          className="storage-underline-input w-full bg-transparent border-0 px-0 py-2.5 text-sm text-slate-900 dark:text-white placeholder:text-slate-400 dark:placeholder:text-slate-500 focus:outline-none focus:ring-0 leading-relaxed"
        />
        {showToggle && (
          <button
            type="button"
            tabIndex={-1}
            onClick={handleToggle}
            className="p-1.5 text-slate-400 hover:text-slate-700 dark:text-slate-500 dark:hover:text-slate-200 transition-colors cursor-pointer"
            aria-label={t(isRevealed ? 'settings.storage.hideSecret' : 'settings.storage.showSecret')}
          >
            {isRevealed ? <Eye className="h-4 w-4" /> : <EyeOff className="h-4 w-4" />}
          </button>
        )}
      </div>
      {hint && <p className="text-xs text-slate-400 dark:text-slate-500 pt-0.5 leading-relaxed">{hint}</p>}
    </div>
  );
}

export interface StorageProviderFieldsetsProps {
  storageProvider: StorageProvider;
  storageRegion?: string;
  setStorageRegion?: (v: string) => void;
  storageBucketName: string;
  setStorageBucketName: (v: string) => void;
  storageEndpoint: string;
  setStorageEndpoint: (v: string) => void;
  storageAccessKeyId: string;
  setStorageAccessKeyId: (v: string) => void;
  storageSecretAccessKey: string;
  setStorageSecretAccessKey: (v: string) => void;
  showStorageSecret: boolean;
  setShowStorageSecret: (v: boolean) => void;
  storagePublicDomain: string;
  setStoragePublicDomain: (v: string) => void;
  storageApiPrefix?: string;
  setStorageApiPrefix?: (v: string) => void;
  storageMaterialsPrefix?: string;
  setStorageMaterialsPrefix?: (v: string) => void;
  storageZone?: string;
  setStorageZone?: (v: string) => void;
}

export function StorageProviderFieldsets(p: StorageProviderFieldsetsProps) {
  const { t } = useI18n();

  return (
    <div className="space-y-5">
      {/* 火山引擎 TOS 专属表单 */}
      {p.storageProvider === 'tos' && (
        <TosStorageFields
          storageBucketName={p.storageBucketName}
          setStorageBucketName={p.setStorageBucketName}
          storageRegion={p.storageRegion || 'cn-beijing'}
          setStorageRegion={p.setStorageRegion}
          storageEndpoint={p.storageEndpoint}
          setStorageEndpoint={p.setStorageEndpoint}
          storageApiPrefix={p.storageApiPrefix}
          setStorageApiPrefix={p.setStorageApiPrefix}
          storageMaterialsPrefix={p.storageMaterialsPrefix}
          setStorageMaterialsPrefix={p.setStorageMaterialsPrefix}
          storageAccessKeyId={p.storageAccessKeyId}
          setStorageAccessKeyId={p.setStorageAccessKeyId}
          storageSecretAccessKey={p.storageSecretAccessKey}
          setStorageSecretAccessKey={p.setStorageSecretAccessKey}
          showStorageSecret={p.showStorageSecret}
          setShowStorageSecret={p.setShowStorageSecret}
          storagePublicDomain={p.storagePublicDomain}
          setStoragePublicDomain={p.setStoragePublicDomain}
        />
      )}

      {/* 阿里云 OSS 专属表单（字段与顺序对照标准设置视图） */}
      {p.storageProvider === 'oss' && (
        <div className="space-y-5">
          <StorageUnderlineInput
            id="oss-bucket"
            label="Bucket"
            value={p.storageBucketName}
            onChange={(e) => p.setStorageBucketName(e.target.value)}
            placeholder={t('settings.storage.bucketPlaceholder')}
            maskable
          />
          <StorageUnderlineInput
            id="oss-endpoint"
            label="Endpoint"
            value={p.storageEndpoint}
            onChange={(e) => p.setStorageEndpoint(e.target.value)}
            placeholder={t('settings.storage.endpointPlaceholder')}
          />
          <StorageUnderlineInput
            id="oss-api-prefix"
            label={t('settings.storage.apiPrefix')}
            value={p.storageApiPrefix || ''}
            onChange={(e) => p.setStorageApiPrefix?.(e.target.value)}
            placeholder={t('settings.storage.apiPrefixPlaceholder')}
          />
          <StorageUnderlineInput
            id="oss-materials-prefix"
            label={t('settings.storage.mediaPrefix')}
            value={p.storageMaterialsPrefix || ''}
            onChange={(e) => p.setStorageMaterialsPrefix?.(e.target.value)}
            placeholder={t('settings.storage.mediaPrefixPlaceholder')}
          />
          <StorageUnderlineInput
            id="oss-ak-id"
            label="AK ID"
            value={p.storageAccessKeyId}
            onChange={(e) => p.setStorageAccessKeyId(e.target.value)}
            placeholder={t('settings.storage.ossAkPlaceholder')}
          />
          <StorageUnderlineInput
            id="oss-ak-secret"
            label="AK Secret"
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
                id="oss-public-domain"
                label={t('settings.storage.publicDomain')}
                value={p.storagePublicDomain}
                onChange={(e) => p.setStoragePublicDomain(e.target.value)}
                placeholder="https://cdn.example.com"
                hint={t('settings.storage.domainHint')}
                maskable
              />
            </div>
          </details>
        </div>
      )}

      {/* 七牛云专属表单 */}
      {p.storageProvider === 'qiniu' && (
        <div className="space-y-5">
          <StorageUnderlineInput
            id="qiniu-bucket"
            label="Bucket"
            value={p.storageBucketName}
            onChange={(e) => p.setStorageBucketName(e.target.value)}
            placeholder={t('settings.storage.bucketPlaceholder')}
            maskable
          />

          {/* 存储区域下拉（自定义极简单箭头样式，规避浏览器原生三角叠加） */}
          <QiniuZoneSelect
            value={p.storageZone || 'z2'}
            label={t('settings.storage.qiniuZone')}
            onChange={(zoneId) => p.setStorageZone?.(zoneId)}
          />

          <StorageUnderlineInput
            id="qiniu-domain"
            label={t('settings.storage.externalDomain')}
            value={p.storagePublicDomain}
            onChange={(e) => p.setStoragePublicDomain(e.target.value)}
            placeholder={t('settings.storage.qiniuDomainPlaceholder')}
            hint={t('settings.storage.qiniuDomainHint')}
            maskable
          />
          <StorageUnderlineInput
            id="qiniu-api-prefix"
            label={t('settings.storage.apiPrefix')}
            value={p.storageApiPrefix || ''}
            onChange={(e) => p.setStorageApiPrefix?.(e.target.value)}
            placeholder={t('settings.storage.apiPrefixPlaceholder')}
          />
          <StorageUnderlineInput
            id="qiniu-materials-prefix"
            label={t('settings.storage.mediaPrefix')}
            value={p.storageMaterialsPrefix || ''}
            onChange={(e) => p.setStorageMaterialsPrefix?.(e.target.value)}
            placeholder={t('settings.storage.mediaPrefixPlaceholder')}
          />
          <StorageUnderlineInput
            id="qiniu-access-id"
            label="Access Key"
            value={p.storageAccessKeyId}
            onChange={(e) => p.setStorageAccessKeyId(e.target.value)}
            placeholder={t('settings.storage.keyPlaceholder')}
          />
          <StorageUnderlineInput
            id="qiniu-secret"
            label="Secret Key"
            value={p.storageSecretAccessKey}
            onChange={(e) => p.setStorageSecretAccessKey(e.target.value)}
            isSecret
            secretVisible={p.showStorageSecret}
            onToggleSecret={() => p.setShowStorageSecret(!p.showStorageSecret)}
          />
        </div>
      )}
    </div>
  );
}

function QiniuZoneSelect({
  value,
  label,
  onChange,
}: {
  value: string;
  label: string;
  onChange: (zoneId: string) => void;
}) {
  const [open, setOpen] = useState(false);
  const rootRef = useRef<HTMLDivElement>(null);
  const selectedZone = QINIU_ZONES.find((zone) => zone.id === value) ?? QINIU_ZONES[0];

  useEffect(() => {
    if (!open) return;
    const onPointerDown = (event: PointerEvent) => {
      if (rootRef.current && !rootRef.current.contains(event.target as Node)) {
        setOpen(false);
      }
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
      <label htmlFor="qiniu-zone" className="block text-sm font-bold text-slate-900 select-none dark:text-slate-200">
        {label}
      </label>
      <div className="relative flex items-center border-b border-slate-200/90 focus-within:border-slate-800 dark:focus-within:border-white/40 transition-colors dark:border-white/10">
        <button
          id="qiniu-zone"
          type="button"
          aria-haspopup="listbox"
          aria-expanded={open}
          aria-controls="qiniu-zone-listbox"
          onClick={() => setOpen((prev) => !prev)}
          className="storage-underline-input flex w-full items-center justify-between bg-transparent border-0 px-0 py-2.5 text-left text-sm text-slate-900 focus:outline-none focus:ring-0 leading-relaxed cursor-pointer dark:text-slate-100"
        >
          <span className="truncate">{selectedZone.name}</span>
          <ChevronDown className={`mr-1.5 h-4 w-4 shrink-0 text-slate-400 transition-transform duration-150 ${open ? 'rotate-180' : ''}`} />
        </button>
      </div>
      {open && (
        <ul
          id="qiniu-zone-listbox"
          role="listbox"
          aria-label={label}
          className="absolute left-0 right-0 top-full z-40 mt-1.5 max-h-60 overflow-y-auto rounded-xl border border-slate-200/90 bg-white p-1 shadow-lg dark:border-white/10 dark:bg-[#1e1f22]"
        >
          {QINIU_ZONES.map((zone) => {
            const active = zone.id === selectedZone.id;
            return (
              <li key={zone.id} role="option" aria-selected={active}>
                <button
                  type="button"
                  onClick={() => {
                    onChange(zone.id);
                    setOpen(false);
                  }}
                  className={`flex w-full items-center justify-between rounded-lg px-3 py-2 text-left text-sm transition-colors cursor-pointer ${
                    active
                      ? 'bg-slate-100 font-medium text-slate-950 dark:bg-white/10 dark:text-white'
                      : 'text-slate-700 hover:bg-slate-50 dark:text-slate-300 dark:hover:bg-white/[0.06]'
                  }`}
                >
                  <span>{zone.name}</span>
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
