import { useEffect, useId, useRef, useState } from 'react';
import { Check, ChevronDown, Info, Plus, X } from 'lucide-react';
import { usePreferenceModels } from '@client/shared/prompt-bar/hooks/usePromptBarWorkflowModels';
import { compressImageToDataUrl } from '@client/shared/media/image-utils';
import { useI18n } from '@client/shared/i18n';
import {
  type SkillDraftData,
  type SkillOutputGenre,
  SKILL_GENRES,
  SKILL_GENRE_LABELS,
  SKILL_TAG_OPTIONS,
  skillCategoryLabel,
} from '../model/skillTypes';
import { createPortal } from 'react-dom';

export interface SkillMetadataFormProps {
  draft: SkillDraftData;
  onChange: (updated: SkillDraftData) => void;
  onSaveAndUse: () => void;
  showToast: (msg: string) => void;
  saving?: boolean;
  saveLabel?: string;
}

export function SkillMetadataForm({
  draft,
  onChange,
  onSaveAndUse,
  showToast,
  saving = false,
  saveLabel,
}: SkillMetadataFormProps) {
  const { t } = useI18n();
  const formId = useId();
  const coverInputRef = useRef<HTMLInputElement>(null);
  const showcaseInputRef = useRef<HTMLInputElement>(null);
  const { videoModels, imageModels } = usePreferenceModels();
  const isAgent = draft.kind === 'agent';
  const promptHint = t(isAgent ? 'skills.studio.triggerHint' : 'skills.studio.promptHint');
  const assetHint = t(isAgent ? 'skills.studio.inputHint' : 'skills.studio.assetHint');

  const toggleGenre = (genre: SkillOutputGenre) => {
    const prev = draft.genres;
    const next = prev.includes(genre)
      ? prev.length === 1
        ? prev
        : prev.filter((g) => g !== genre)
      : [...prev, genre];
    onChange({ ...draft, genres: next });
  };

  const toggleTag = (tag: string) => {
    const prev = draft.tags;
    if (prev.includes(tag)) {
      onChange({ ...draft, tags: prev.filter((t) => t !== tag) });
      return;
    }
    if (prev.length >= 3) {
      showToast(t('skills.studio.tagLimit'));
      return;
    }
    onChange({ ...draft, tags: [...prev, tag] });
  };

  const readCompressedImage = async (file: File, maxDimension: number) => {
    if (!file.type.startsWith('image/')) {
      showToast(t('skills.studio.imagesOnly'));
      return '';
    }
    const url = await compressImageToDataUrl(file, maxDimension, 0.85);
    if (!url) showToast(t('skills.studio.imageFailed'));
    return url;
  };

  const handleCoverUpload = async (e: React.ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0];
    e.target.value = '';
    if (!file) return;
    const url = await readCompressedImage(file, 960);
    if (!url) return;
    onChange({ ...draft, coverUrl: url });
    showToast(t('skills.studio.coverLoaded'));
  };

  const handleShowcaseUpload = async (e: React.ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0];
    e.target.value = '';
    if (!file) return;
    if (draft.showcaseUrls.length >= 4) {
      showToast(t('skills.studio.showcaseLimit'));
      return;
    }
    const url = await readCompressedImage(file, 640);
    if (!url) return;
    onChange({ ...draft, showcaseUrls: [...draft.showcaseUrls, url] });
    showToast(t('skills.studio.showcaseAdded'));
  };

  return (
    <section className="flex w-full shrink-0 flex-col md:w-[360px] lg:w-[400px] overflow-hidden bg-white dark:bg-[#18181B]">
      <div className="flex-1 overflow-y-auto p-5 space-y-4">
        <fieldset className="space-y-2">
          <legend className="text-xs font-semibold text-slate-800 dark:text-slate-200">{t('skills.types')}</legend>
          <div className="flex gap-2">{(['creation', 'agent'] as const).map(kind => <button key={kind} type="button" aria-pressed={(draft.kind || 'creation') === kind}
            onClick={() => onChange({ ...draft, kind })} className={`rounded-full px-4 py-2 text-xs ${(draft.kind || 'creation') === kind ? 'bg-slate-900 text-white dark:bg-white dark:text-slate-900' : 'bg-slate-100 text-slate-500 dark:bg-white/10'}`}>
            {t(`skills.${kind}`)}</button>)}</div>
          <p className="text-xs text-slate-500">{t(isAgent ? 'skills.studio.agentHint' : 'skills.studio.creationHint')}</p>
        </fieldset>
        {/* 技能名称 * (0/20) */}
        <div>
          <div className="flex items-center justify-between mb-1.5">
            <label htmlFor={`${formId}-name`} className="text-xs font-semibold text-slate-800 dark:text-slate-200">
              {t('skills.studio.name')} <span aria-hidden="true" className="text-red-500">*</span>
            </label>
            <span className="text-[11px] text-slate-400 dark:text-slate-500">
              {draft.title.length} / 20
            </span>
          </div>
          <input
            id={`${formId}-name`}
            type="text"
            maxLength={20}
            value={draft.title}
            onChange={(e) => onChange({ ...draft, title: e.target.value })}
            placeholder={t('skills.studio.namePlaceholder')}
            className="w-full rounded-xl border border-slate-200 dark:border-white/10 bg-slate-50/60 dark:bg-white/[0.04] px-3.5 py-2 text-xs text-slate-900 dark:text-white placeholder:text-slate-400 focus:bg-white dark:focus:bg-black/20 focus:outline-none"
          />
        </div>

        {/* 一句话介绍 * (0/50) */}
        <div>
          <div className="flex items-center justify-between mb-1.5">
            <label htmlFor={`${formId}-description`} className="text-xs font-semibold text-slate-800 dark:text-slate-200">
              {t('skills.studio.description')} <span aria-hidden="true" className="text-red-500">*</span>
            </label>
            <span className="text-[11px] text-slate-400 dark:text-slate-500">
              {draft.description.length} / 50
            </span>
          </div>
          <textarea
            id={`${formId}-description`}
            rows={2}
            maxLength={50}
            value={draft.description}
            onChange={(e) => onChange({ ...draft, description: e.target.value })}
            placeholder={t('skills.studio.descriptionPlaceholder')}
            className="w-full resize-none rounded-xl border border-slate-200 dark:border-white/10 bg-slate-50/60 dark:bg-white/[0.04] px-3.5 py-2 text-xs text-slate-900 dark:text-white placeholder:text-slate-400 focus:bg-white dark:focus:bg-black/20 focus:outline-none"
          />
        </div>

        {isAgent && <div className="rounded-xl border border-blue-200 bg-blue-50 p-3 text-xs leading-6 text-blue-700 dark:border-blue-500/20 dark:bg-blue-500/10 dark:text-blue-300">{t('skills.studio.agentInstructions')}</div>}
        {!isAgent && <>
        {/* 输出体裁 * */}
        <div>
          <label className="block text-xs font-semibold text-slate-800 dark:text-slate-200 mb-1.5">
            {t('skills.studio.genre')} <span className="text-red-500">*</span>
          </label>
          <div className="grid grid-cols-4 gap-2">
            {SKILL_GENRES.map((g) => {
              const isSelected = draft.genres.includes(g);
              return (
                <button
                  key={g}
                  type="button"
                  aria-pressed={isSelected}
                  onClick={() => toggleGenre(g)}
                  className={`flex h-8 items-center justify-center rounded-full text-xs font-medium transition-all cursor-pointer ${
                    isSelected
                      ? 'bg-slate-900 dark:bg-white font-semibold text-white dark:text-slate-900 shadow-xs'
                      : 'border border-slate-200 dark:border-white/10 bg-slate-50/50 dark:bg-white/[0.04] text-slate-600 dark:text-slate-300 hover:bg-slate-100 dark:hover:bg-white/[0.08]'
                  }`}
                >
                  {t(SKILL_GENRE_LABELS[g])}
                </button>
              );
            })}
          </div>
        </div>

        {SKILL_TAG_OPTIONS.length > 0 && (
          <div>
            <div className="flex items-center gap-1.5 mb-1.5">
              <label className="text-xs font-semibold text-slate-800 dark:text-slate-200">
                {t('skills.studio.tagsLabel')}
              </label>
              <span className="text-[11px] text-slate-400">({draft.tags.length}/3)</span>
              <span className="text-red-500">*</span>
            </div>
            <div className="flex flex-wrap gap-1.5">
              {SKILL_TAG_OPTIONS.map((tag) => {
                const isSelected = draft.tags.includes(tag);
                return (
                  <button
                    key={tag}
                    type="button"
                    aria-pressed={isSelected}
                    onClick={() => toggleTag(tag)}
                    className={`rounded-full px-3 py-1 text-xs transition-colors cursor-pointer ${
                      isSelected
                        ? 'bg-slate-900 dark:bg-white font-medium text-white dark:text-slate-900'
                        : 'border border-slate-200 dark:border-white/10 bg-slate-50/50 dark:bg-white/[0.04] text-slate-600 dark:text-slate-300 hover:bg-slate-100 dark:hover:bg-white/[0.08]'
                    }`}
                  >
                    {skillCategoryLabel(tag, t)}
                  </button>
                );
              })}
            </div>
          </div>
        )}

        <SkillModelSelect
          label={t('skills.studio.defaultVideo')}
          hint={t('skills.studio.defaultVideoHint')}
          value={draft.defaultVideoModel}
          models={videoModels}
          onChange={(defaultVideoModel) => onChange({ ...draft, defaultVideoModel })}
        />
        <SkillModelSelect
          label={t('skills.studio.defaultImage')}
          hint={t('skills.studio.defaultImageHint')}
          value={draft.defaultImageModel}
          models={imageModels}
          onChange={(defaultImageModel) => onChange({ ...draft, defaultImageModel })}
        />

        {/* 技能封面为可选展示资料 */}
        <div>
          <label className="block text-xs font-semibold text-slate-800 dark:text-slate-200 mb-1.5">
            {t('skills.studio.cover')}
          </label>
          <input
            ref={coverInputRef}
            type="file"
            accept="image/*"
            onChange={handleCoverUpload}
            className="hidden"
          />
          <button
            type="button"
            aria-label={t('skills.studio.uploadCover')}
            onClick={() => coverInputRef.current?.click()}
            className="group relative flex h-24 w-40 items-center justify-center overflow-hidden rounded-2xl border-2 border-dashed border-slate-200 dark:border-white/15 bg-slate-50/50 dark:bg-white/[0.02] hover:border-slate-400 dark:hover:border-white/30 transition-all cursor-pointer"
          >
            {draft.coverUrl ? (
              <img src={draft.coverUrl} alt={t('skills.studio.coverPreview')} className="h-full w-full object-cover" />
            ) : (
              <Plus className="h-5 w-5 text-slate-400 group-hover:scale-110 transition-transform" />
            )}
          </button>
        </div>

        <div>
          <label className="block text-xs font-medium text-slate-700 dark:text-slate-300 mb-1.5">
            {t('skills.studio.showcase')}
          </label>
          <input
            ref={showcaseInputRef}
            type="file"
            accept="image/*"
            onChange={handleShowcaseUpload}
            className="hidden"
          />
          <div className="flex flex-wrap gap-2">
            {draft.showcaseUrls.map((url, i) => (
              <div
                key={`${url.slice(0, 32)}-${i}`}
                className="relative h-20 w-32 overflow-hidden rounded-xl border border-black/10 dark:border-white/10"
              >
                <img src={url} alt={t('skills.studio.showcaseImage', { index: i + 1 })} className="h-full w-full object-cover" />
                <button
                  type="button"
                  aria-label={t('skills.studio.removeShowcase', { index: i + 1 })}
                  onClick={() => onChange({ ...draft, showcaseUrls: draft.showcaseUrls.filter((_, index) => index !== i) })}
                  className="absolute right-1 top-1 flex h-5 w-5 cursor-pointer items-center justify-center rounded-full bg-black/60 text-white"
                >
                  <X className="h-3 w-3" />
                </button>
              </div>
            ))}
            <button
              type="button"
              aria-label={t('skills.studio.addShowcase')}
              onClick={() => showcaseInputRef.current?.click()}
              className="group flex h-20 w-32 items-center justify-center rounded-2xl border-2 border-dashed border-slate-200 dark:border-white/15 bg-slate-50/50 dark:bg-white/[0.02] hover:border-slate-400 dark:hover:border-white/30 transition-all cursor-pointer"
            >
              <Plus className="h-4 w-4 text-slate-400 group-hover:scale-110 transition-transform" />
            </button>
          </div>
        </div>

        </>}
        <div>
          <div className="flex items-center justify-between mb-1.5">
            <div className="flex items-center gap-1">
              <label htmlFor={`${formId}-prompt`} className="text-xs font-medium text-slate-700 dark:text-slate-300">
                {t(isAgent ? 'skills.studio.triggerGuide' : 'skills.studio.promptGuide')}
              </label>
              <FieldHint text={promptHint} />
            </div>
            <span className="text-[11px] text-slate-400">
              {draft.promptGuide.length} / 50
            </span>
          </div>
          <input
            id={`${formId}-prompt`}
            type="text"
            maxLength={50}
            value={draft.promptGuide}
            onChange={(e) => onChange({ ...draft, promptGuide: e.target.value })}
            placeholder={promptHint}
            className="w-full rounded-xl border border-slate-200 dark:border-white/10 bg-slate-50/60 dark:bg-white/[0.04] px-3.5 py-2 text-xs text-slate-900 dark:text-white placeholder:text-slate-400 focus:bg-white dark:focus:bg-black/20 focus:outline-none"
          />
        </div>

        <div>
          <div className="flex items-center justify-between mb-1.5">
            <div className="flex items-center gap-1">
              <label htmlFor={`${formId}-assets`} className="text-xs font-medium text-slate-700 dark:text-slate-300">
                {t(isAgent ? 'skills.studio.requiredInputs' : 'skills.studio.assetGuide')}
              </label>
              <FieldHint text={assetHint} />
            </div>
            <span className="text-[11px] text-slate-400">
              {draft.assetGuide.length} / 12
            </span>
          </div>
          <input
            id={`${formId}-assets`}
            type="text"
            maxLength={12}
            value={draft.assetGuide}
            onChange={(e) => onChange({ ...draft, assetGuide: e.target.value })}
            placeholder={assetHint}
            className="w-full rounded-xl border border-slate-200 dark:border-white/10 bg-slate-50/60 dark:bg-white/[0.04] px-3.5 py-2 text-xs text-slate-900 dark:text-white placeholder:text-slate-400 focus:bg-white dark:focus:bg-black/20 focus:outline-none"
          />
        </div>
      </div>

      <footer className="flex h-16 shrink-0 items-center justify-between border-t border-black/[0.06] dark:border-white/[0.08] px-6">
        <label className="flex items-center gap-2 text-xs text-slate-600 dark:text-slate-300 cursor-pointer select-none">
          <input
            type="checkbox"
            checked={draft.isPublic}
            onChange={(e) => onChange({ ...draft, isPublic: e.target.checked })}
            className="h-4 w-4 rounded-full border-slate-300 text-black focus:ring-0 cursor-pointer"
          />
          <span>{t('skills.studio.publish')}</span>
        </label>

        <button
          type="button"
          onClick={onSaveAndUse}
          disabled={saving}
          className="flex h-9 items-center rounded-full bg-slate-900 hover:bg-black dark:bg-white dark:hover:bg-slate-100 px-6 text-xs font-semibold text-white dark:text-slate-900 shadow-md active:scale-95 transition-all cursor-pointer"
        >
          {saving ? t('skills.studio.saving') : saveLabel ?? t('skills.studio.save')}
        </button>
      </footer>
    </section>
  );
}

function FieldHint({ text }: { text: string }) {
  const [anchor, setAnchor] = useState<{ x: number; y: number } | null>(null);
  return (
    <span
      className="inline-flex"
      onMouseEnter={(event) => {
        const rect = event.currentTarget.getBoundingClientRect();
        setAnchor({ x: rect.left + rect.width / 2, y: rect.top });
      }}
      onMouseLeave={() => setAnchor(null)}
    >
      <Info className="h-3 w-3 text-slate-400" />
      {anchor && createPortal(
        <span
          role="tooltip"
          style={{ left: anchor.x, top: anchor.y - 8 }}
          className="pointer-events-none fixed z-[140] w-52 -translate-x-1/2 -translate-y-full rounded-lg bg-slate-900 px-2.5 py-1.5 text-[11px] font-normal leading-relaxed text-white shadow-lg"
        >
          {text}
        </span>,
        document.body,
      )}
    </span>
  );
}

function SkillModelSelect({
  label,
  hint,
  value,
  models,
  onChange,
}: {
  label: string;
  hint: string;
  value: string;
  models: { id: string; name: string }[];
  onChange: (id: string) => void;
}) {
  const { t } = useI18n();
  const [open, setOpen] = useState(false);
  const rootRef = useRef<HTMLDivElement>(null);
  const selected = models.find((model) => model.id === value);

  useEffect(() => {
    if (!open) return;
    const close = (event: MouseEvent) => {
      if (!rootRef.current?.contains(event.target as Node)) setOpen(false);
    };
    document.addEventListener('mousedown', close);
    return () => document.removeEventListener('mousedown', close);
  }, [open]);

  return (
    <div ref={rootRef}>
      <div className="mb-1.5 flex items-center gap-1">
        <label className="text-xs font-medium text-slate-700 dark:text-slate-300">{label}</label>
        <FieldHint text={hint} />
      </div>
      <div className="relative">
        <button
          type="button"
          onClick={() => setOpen((current) => !current)}
          className="flex h-9 w-full cursor-pointer items-center justify-between rounded-xl border border-slate-200 bg-slate-50/60 px-3 text-xs text-slate-800 transition-colors hover:border-slate-400 dark:border-white/10 dark:bg-white/[0.04] dark:text-slate-200 dark:hover:border-white/30"
        >
          <span>{selected?.name || value || t('common.selectModel')}</span>
          <ChevronDown className="h-3.5 w-3.5 text-slate-400" />
        </button>
        {open && (
          <div className="absolute left-0 right-0 top-full z-30 mt-1 max-h-48 overflow-y-auto rounded-xl border border-black/10 bg-white p-1 shadow-xl dark:border-white/15 dark:bg-[#1E1E22]">
            <button
              type="button"
              onClick={() => { onChange(''); setOpen(false); }}
              className="flex w-full items-center justify-between rounded-lg px-2.5 py-1.5 text-xs text-slate-500 hover:bg-slate-100 dark:hover:bg-white/10"
            >
              <span>{t('skills.studio.autoModel')}</span>
              {!value && <Check className="h-3.5 w-3.5" />}
            </button>
            {models.map((model) => (
              <button
                key={model.id}
                type="button"
                onClick={() => { onChange(model.id); setOpen(false); }}
                className="flex w-full items-center justify-between rounded-lg px-2.5 py-1.5 text-xs text-slate-800 hover:bg-slate-100 dark:text-slate-200 dark:hover:bg-white/10"
              >
                <span>{model.name}</span>
                {value === model.id && <Check className="h-3.5 w-3.5" />}
              </button>
            ))}
          </div>
        )}
      </div>
    </div>
  );
}
