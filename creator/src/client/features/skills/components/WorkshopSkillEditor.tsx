import { useEffect, useRef, useState } from 'react';
import { createPortal } from 'react-dom';
import { X } from 'lucide-react';
import { apiFetch } from '@client/shared/api/apiClient';
import { useI18n, type TranslationKey } from '@client/shared/i18n';
import { describeServiceError, type ServiceMessage } from '@client/shared/i18n/serviceError';
import { announceSkillLibraryChange } from '@client/shared/api/skillLibrary';
import { getMergedCategories } from '@client/shared/models/categoryPreferences';
import type { WorkshopSkill } from '@shared/domain/skills/library';

interface Props { skill: WorkshopSkill | null; onClose: () => void; onSaved: () => void }
const inputClass = 'w-full rounded-xl border border-slate-200 bg-slate-50 px-3 py-2 text-sm outline-none focus:border-indigo-500 dark:border-white/10 dark:bg-white/5';

const workshopCategoryKeys = new Map<string, TranslationKey>([
  ['digital_3c', 'skills.studio.workshop.categories.digital_3c'],
  ['jewelry_luxury', 'skills.studio.workshop.categories.jewelry_luxury'],
  ['general', 'skills.studio.workshop.categories.general'],
]);

/** Category matching remains structured data, separate from display tags. */
export function WorkshopSkillEditor({ skill, onClose, onSaved }: Props) {
  const { t } = useI18n();
  const dialog = useRef<HTMLDialogElement>(null);
  const initialName = skill ? t('skills.studio.workshop.newVersion', { name: skill.name }) : '';
  const [editedName, setName] = useState<string>();
  const name = editedName ?? initialName;
  const [category, setCategory] = useState(skill?.category || 'general');
  const [description, setDescription] = useState(skill?.desc || '');
  const [prompt, setPrompt] = useState(skill?.promptSnippet || '');
  const [categories, setCategories] = useState(getMergedCategories);
  const [newCategory, setNewCategory] = useState('');
  const [saving, setSaving] = useState(false);
  const savingRef = useRef(false);
  const [error, setError] = useState<ServiceMessage>();
  const dirty = name !== initialName || category !== (skill?.category || 'general')
    || description !== (skill?.desc || '') || prompt !== (skill?.promptSnippet || '');
  useEffect(() => { dialog.current?.showModal(); }, []);
  const close = () => {
    if (savingRef.current || (dirty && !window.confirm(t('skills.studio.discard')))) return;
    onClose();
  };
  const save = async () => {
    if (savingRef.current) return;
    if (!name.trim() || !prompt.trim()) {
      setError({ key: 'skills.studio.workshop.required' });
      return;
    }
    savingRef.current = true;
    setSaving(true);
    setError(undefined);
    try {
      const response = await apiFetch('/api/catalog/styles', {
        method: 'POST', headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ name: name.trim(), category, desc: description, promptSnippet: prompt, tag: skill?.tag || '工坊技能',
          coverUrl: skill?.coverUrl || '', sampleImages: skill?.sampleImages || [], sourceUrl: skill ? `skill:${skill.id}` : '' }),
      });
      const result = await response.json().catch(() => null);
      if (!response.ok || result?.success !== true) {
        if (response.status === 400) {
          setError({ key: 'skills.studio.workshop.required' });
        } else {
          const message = describeServiceError(result?.error, 'skills.studio.saveFailed');
          setError(message.key !== 'skills.studio.saveFailed' || response.status >= 500
            ? message
            : describeServiceError({ status: response.status }, 'skills.studio.saveFailed'));
        }
        return;
      }
      announceSkillLibraryChange();
      onSaved();
      onClose();
    } catch (error) { setError(describeServiceError(error, 'skills.studio.saveFailed')); }
    finally { savingRef.current = false; setSaving(false); }
  };
  return createPortal(<dialog ref={dialog} onCancel={event => { event.preventDefault(); close(); }}
    aria-labelledby="workshop-skill-editor-title" className="m-auto w-[min(720px,calc(100vw-2rem))] max-h-[90dvh] overflow-y-auto rounded-2xl bg-white p-6 text-slate-900 backdrop:bg-black/40 dark:bg-[#18191c] dark:text-slate-100">
    <header className="mb-5 flex items-center justify-between">
      <h2 id="workshop-skill-editor-title" className="font-semibold">{t(skill?.isOfficial ? 'skills.studio.workshop.officialCopy' : skill ? 'skills.studio.workshop.edit' : 'skills.studio.workshop.create')}</h2>
      <button type="button" onClick={close} aria-label={t('skills.studio.workshop.close')}><X className="h-5 w-5" /></button>
    </header>
    <fieldset disabled={saving} className="space-y-4">
      {skill && <p className="text-xs text-slate-500">{t('skills.studio.workshop.versionHint')}</p>}
      <label className="block space-y-1 text-xs">{t('skills.studio.name')}<input value={name} onChange={event => setName(event.target.value)} className={inputClass} /></label>
      <label className="block space-y-1 text-xs">{t('skills.studio.workshop.category')}<select value={category} onChange={event => setCategory(event.target.value)} className={inputClass}>
        {!categories.some(item => item.id === category) && <option value={category}>{category}</option>}
        {categories.map(item => {
          const label = workshopCategoryKeys.get(item.id);
          return <option key={item.id} value={item.id}>{label ? t(label) : item.name}</option>;
        })}
      </select></label>
      <div className="flex gap-2"><input aria-label={t('skills.studio.workshop.newCategory')} placeholder={t('skills.studio.workshop.newCategory')} value={newCategory} onChange={event => setNewCategory(event.target.value)} className={inputClass} />
        <button type="button" className="shrink-0 text-xs" disabled={!newCategory.trim()} onClick={() => {
          const item = { id: `cat_${crypto.randomUUID()}`, name: newCategory.trim(), isCustom: true };
          const next = [...categories, item];
          localStorage.setItem('custom_categories', JSON.stringify(next));
          setCategories(next); setCategory(item.id); setNewCategory('');
        }}>{t('skills.studio.workshop.addCategory')}</button></div>
      <label className="block space-y-1 text-xs">{t('skills.studio.workshop.description')}<textarea value={description} onChange={event => setDescription(event.target.value)} rows={2} className={inputClass} /></label>
      <label className="block space-y-1 text-xs">{t('skills.studio.workshop.rules')}<textarea value={prompt} onChange={event => setPrompt(event.target.value)} rows={15} className={`${inputClass} font-mono leading-relaxed`} /></label>
      <p className="text-xs text-slate-500">{t('skills.studio.workshop.sampleHint')}</p>
      {error && <p role="alert" className="text-sm text-red-600">{t(error.key, error.params)}</p>}
      <footer className="flex justify-end gap-4"><button type="button" disabled={saving} onClick={close}>{t('common.cancel')}</button>
        <button type="button" disabled={saving} onClick={() => { void save(); }} className="rounded-full bg-indigo-600 px-5 py-2 text-sm text-white disabled:opacity-50">{t(saving ? 'skills.studio.saving' : skill ? 'skills.studio.workshop.saveVersion' : 'skills.studio.save')}</button></footer>
    </fieldset>
  </dialog>, document.body);
}
