import { useI18n } from '@client/shared/i18n';
import { useRef, useState } from 'react';
import { Bot, Cloud, Cpu, Globe, RotateCcw, Server, Sparkles, Upload, Zap } from 'lucide-react';
import comflyLogo from '@client/assets/provider-logos/comfly.png';
import falLogo from '@client/assets/provider-logos/fal.png';
import metasoLogo from '@client/assets/provider-logos/metaso.png';
import moarkLogo from '@client/assets/provider-logos/moark.png';
import openAILogo from '@client/assets/provider-logos/openai.svg';
import qwenLogo from '@client/assets/provider-logos/qwen.svg';
import sandAILogo from '@client/assets/provider-logos/sandai.svg';
import soonStudioLogo from '@client/assets/provider-logos/soonstudio.png';
import { type ApiProvider, type ConnectionTestRecord } from '../../model/apiProviders';
import { DeepSeekLogo, OneBoundLogo } from '@client/shared/icons/brands/BrandIcons';
import { ModelIcon } from '@client/shared/ui/ModelIcons';

const BUILTIN_AVATAR_CHOICES = [
  { id: 'server', label: 'Server', color: 'text-slate-700', Icon: Server },
  { id: 'sparkles', label: 'Sparkles', color: 'text-indigo-700', Icon: Sparkles },
  { id: 'zap', label: 'Zap', color: 'text-amber-700', Icon: Zap },
  { id: 'cpu', label: 'Cpu', color: 'text-emerald-700', Icon: Cpu },
  { id: 'cloud', label: 'Cloud', color: 'text-sky-700', Icon: Cloud },
  { id: 'bot', label: 'Bot', color: 'text-violet-700', Icon: Bot },
] as const;

type AvatarProvider = Pick<ApiProvider, 'id' | 'name' | 'iconType' | 'avatarUrl' | 'builtinAvatar'> & { baseUrl?: string };
const AVATAR_FRAME = 'inline-flex shrink-0 items-center justify-center overflow-hidden border border-slate-200 bg-white dark:border-white/10';

const providerLogos: ReadonlyArray<{
  id: string;
  iconType: string;
  alt: string;
  src: string;
  hint: RegExp;
  padded?: boolean;
}> = [
  { id: 'fal_official', iconType: 'fal', alt: 'Fal', src: falLogo, hint: /\bfal\b|fal\.run|fal\.ai/ },
  { id: 'comfly_gateway', iconType: 'comfly', alt: 'Comfly', src: comflyLogo, hint: /\bcomfly\b/, padded: true },
  { id: 'soonstudio', iconType: 'soonstudio', alt: 'SoonStudio', src: soonStudioLogo, hint: /soon\s*studio/ },
  { id: 'openai_official', iconType: 'openai', alt: 'OpenAI', src: openAILogo, hint: /\bopenai\b/ },
  { id: 'qianwen_platform', iconType: 'qwen', alt: 'Qwen', src: qwenLogo, hint: /qianwenai\.com/ },
  { id: 'moark', iconType: 'moark', alt: 'Moark', src: moarkLogo, hint: /\bmoark\b|模力方舟/ },
  { id: 'mita', iconType: 'mita', alt: 'MetaSo', src: metasoLogo, hint: /\bmetaso\b|秘塔/ },
  { id: 'sandai', iconType: 'sandai', alt: 'Sand AI', src: sandAILogo, hint: /\bsand\s*ai\b|\bsand\.ai\b/, padded: true },
];

async function readProviderAvatar(file: File): Promise<string> {
  const bitmap = await createImageBitmap(file);
  const size = 96;
  const canvas = document.createElement('canvas');
  canvas.width = size;
  canvas.height = size;
  const context = canvas.getContext('2d');
  if (!context) throw new Error('avatar');
  const scale = Math.max(size / bitmap.width, size / bitmap.height);
  const width = bitmap.width * scale;
  const height = bitmap.height * scale;
  context.drawImage(bitmap, (size - width) / 2, (size - height) / 2, width, height);
  bitmap.close();
  return canvas.toDataURL('image/png');
}

function renderProviderMark(provider: AvatarProvider, iconCls: string, imageCls: string) {
  if (provider.id === 'platform_relay') {
    return <img src="/app_logo.png" alt="贝壳AGI" draggable={false} className={`${imageCls} object-contain`} />;
  }
  if (provider.id === 'wanbang_ecommerce') {
    return <OneBoundLogo className={imageCls} />;
  }
  if (provider.avatarUrl) {
    return <img src={provider.avatarUrl} alt="" className={`${imageCls} rounded-sm object-contain`} />;
  }

  const builtin = BUILTIN_AVATAR_CHOICES.find((item) => item.id === provider.builtinAvatar);
  if (builtin) {
    const Icon = builtin.Icon;
    return <Icon className={`${iconCls} ${builtin.color}`} />;
  }

  const host = providerEndpointHost(provider.baseUrl).toLowerCase();
  const name = provider.name.toLowerCase();
  const logo = providerLogos.find(item => item.id === provider.id)
    || providerLogos.find(item => item.iconType === provider.iconType)
    || providerLogos.find(item => item.hint.test(host))
    || providerLogos.find(item => item.hint.test(name));
  if (logo) {
    return <img src={logo.src} alt={logo.alt} draggable={false} className={`${logo.padded ? 'size-full' : imageCls} object-contain`} />;
  }

  if (provider.id === 'google' || provider.iconType === 'google') {
    return <ModelIcon modelId="gemini-3.1-pro-preview" className={iconCls} />;
  }
  if (provider.id === 'deepseek_official' || provider.iconType === 'deepseek' || /\bdeepseek\b/.test(`${host} ${name}`)) {
    return <DeepSeekLogo className={iconCls} />;
  }
  return <Globe className={`${iconCls} text-slate-600`} />;
}

export function ProviderBrandAvatar({ provider, size = 'md' }: {
  provider: AvatarProvider;
  size?: 'sm' | 'md' | 'lg';
}) {
  const sizes = {
    sm: { frame: 'size-8 rounded-lg', icon: 'size-4', image: 'size-5' },
    md: { frame: 'size-9 rounded-xl', icon: 'size-5', image: 'size-6' },
    lg: { frame: 'size-11 rounded-xl', icon: 'size-6', image: 'size-7' },
  }[size];

  return (
    <span className={`${AVATAR_FRAME} ${sizes.frame}`}>
      {renderProviderMark(provider, sizes.icon, sizes.image)}
    </span>
  );
}

/** 去除协议说明末尾冗长括号列举，保持侧栏与卡片副标题利落。 */
export function cleanProviderDescription(description?: string): string {
  return (description || '').replace(/\s*[（(][^）)]*[）)]\s*$/, '').trim();
}

/** 提取服务商 Base URL 的主机域名（解析失败返回空串）。 */
export function providerEndpointHost(baseUrl?: string): string {
  const raw = (baseUrl || '').trim();
  if (!raw) return '';
  try {
    const normalized = /^https?:\/\//i.test(raw) ? raw : `https://${raw}`;
    return new URL(normalized).host;
  } catch {
    return '';
  }
}

/** 图标与头像编辑工具条：上传图片 / 内置头像 / 重置头像。 */
export function ProviderAvatarBar({
  preview,
  onChange,
  hidePreview = false,
  compact = false,
}: {
  preview: AvatarProvider;
  onChange: (patch: Pick<ApiProvider, 'avatarUrl' | 'builtinAvatar'>) => void;
  hidePreview?: boolean;
  compact?: boolean;
}) {
  const { t } = useI18n();
  const fileRef = useRef<HTMLInputElement>(null);
  const [pickerOpen, setPickerOpen] = useState(false);
  const btnCls = compact
    ? 'inline-flex h-8 cursor-pointer items-center gap-1.5 rounded-xl border px-2.5 text-xs font-medium transition'
    : 'inline-flex h-9 cursor-pointer items-center gap-1.5 rounded-xl border px-3 text-xs font-medium transition';

  return (
    <div className="space-y-2.5">
      <div className="flex flex-wrap items-center gap-2">
        {!hidePreview && <ProviderBrandAvatar provider={preview} size="lg" />}
        <button
          type="button"
          onClick={() => fileRef.current?.click()}
          className={`${btnCls} border-slate-200 bg-white text-slate-700 hover:bg-slate-50 dark:border-white/10 dark:bg-white/[0.04] dark:text-slate-200 dark:hover:bg-white/[0.08]`}
        >
          <Upload className="h-3.5 w-3.5" />
          <span>{t('settings.provider.uploadAvatar')}</span>
        </button>
        <button
          type="button"
          aria-expanded={pickerOpen}
          onClick={() => setPickerOpen((open) => !open)}
          className={`${btnCls} ${
            pickerOpen
              ? 'border-slate-900 bg-slate-900 text-white dark:border-white dark:bg-white dark:text-slate-900'
              : 'border-slate-200 bg-white text-slate-700 hover:bg-slate-50 dark:border-white/10 dark:bg-white/[0.04] dark:text-slate-200 dark:hover:bg-white/[0.08]'
          }`}
        >
          <Sparkles className="h-3.5 w-3.5" />
          <span>{t('settings.provider.builtinAvatar')}</span>
        </button>
        {(preview.avatarUrl || preview.builtinAvatar) && (
          <button
            type="button"
            onClick={() => {
              onChange({ avatarUrl: undefined, builtinAvatar: undefined });
              setPickerOpen(false);
            }}
            className="inline-flex h-9 cursor-pointer items-center gap-1.5 rounded-xl border border-slate-200 bg-white px-3 text-xs font-medium text-slate-500 transition hover:text-slate-900 dark:border-white/10 dark:bg-white/[0.04] dark:text-slate-400 dark:hover:text-white"
          >
            <RotateCcw className="h-3.5 w-3.5" />
            <span>{t('settings.provider.resetAvatar')}</span>
          </button>
        )}
        <input
          ref={fileRef}
          type="file"
          accept="image/*"
          className="sr-only"
          onChange={(event) => {
            const file = event.target.files?.[0];
            event.target.value = '';
            if (!file) return;
            void readProviderAvatar(file).then((avatarUrl) => {
              onChange({ avatarUrl, builtinAvatar: undefined });
              setPickerOpen(false);
            }).catch(() => undefined);
          }}
        />
      </div>

      {pickerOpen && (
        <div className="flex flex-wrap items-center gap-2 rounded-xl border border-slate-200/80 bg-slate-50/70 p-2.5 dark:border-white/[0.08] dark:bg-white/[0.03]">
          {BUILTIN_AVATAR_CHOICES.map(({ id, label, color, Icon }) => {
            const active = preview.builtinAvatar === id && !preview.avatarUrl;
            return (
              <button
                key={id}
                type="button"
                aria-label={label}
                aria-pressed={active}
                onClick={() => {
                  onChange({ avatarUrl: undefined, builtinAvatar: id });
                  setPickerOpen(false);
                }}
                className={`${AVATAR_FRAME} size-9 cursor-pointer rounded-xl transition ${color} ${
                  active ? 'ring-2 ring-indigo-500 ring-offset-2 dark:ring-offset-[#141416]' : 'hover:border-indigo-400'
                }`}
              >
                <Icon className="h-4 w-4" />
              </button>
            );
          })}
          <span className="ml-auto text-[11px] text-slate-400 dark:text-slate-500">
            {t('settings.provider.avatarHint')}
          </span>
        </div>
      )}
    </div>
  );
}

export interface Props {
  provider: ApiProvider;
  onUpdate: (updates: Partial<ApiProvider>) => void;
  onSave: () => void;
  onTest: () => void;
  isTesting: boolean;
  isSaving: boolean;
  testOutcome?: ConnectionTestRecord;
  hideAvatarBar?: boolean;
}

export const INPUT_CLS = 'w-full h-11 px-3.5 text-sm rounded-xl border border-slate-200/90 dark:border-white/12 bg-white dark:bg-white/[0.03] text-slate-900 dark:text-slate-100 focus:border-indigo-500 dark:focus:border-indigo-400 outline-none transition-colors';
