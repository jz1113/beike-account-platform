import { useState, useEffect } from 'react';
import { useI18n } from '@client/shared/i18n';
import { skillCategoryLabel } from '@client/shared/skills/model/skillTypes';
import { confirmAction } from '@client/shared/utils/confirmAction';
import {
  X, 
  Trash2, 
  Plus, 
  RotateCcw, 
  Check, 
  Tag, 
  FolderOpen
} from 'lucide-react';
import { CategoryItem } from '@shared/domain/prompts/vision';
import { getMergedCategories, saveCategoriesList, deleteCategoryItem, resetCategoriesToDefault } from '@client/shared/models/categoryPreferences';

interface Props {
  isOpen: boolean;
  onClose: () => void;
  onCategoriesChanged?: (categories: CategoryItem[]) => void;
}

export default function CategoryManagerModal({
  isOpen,
  onClose,
  onCategoriesChanged
}: Props) {
  const { t } = useI18n();
  const [categories, setCategories] = useState<CategoryItem[]>([]);
  const [newCatName, setNewCatName] = useState('');
  const [toastMsg, setToastMsg] = useState<string | null>(null);

  useEffect(() => {
    if (isOpen) {
      setCategories(getMergedCategories());
    }
  }, [isOpen]);

  if (!isOpen) return null;

  const showToast = (msg: string) => {
    setToastMsg(msg);
    setTimeout(() => setToastMsg(null), 2500);
  };

  const handleAddCategory = () => {
    if (!newCatName.trim()) {
      showToast(t('skills.studio.style.enterCategory'));
      return;
    }
    const name = newCatName.trim();
    const id = `cat_${Date.now()}`;
    const newCat: CategoryItem = {
      id,
      name: name.startsWith('🏷️') || name.startsWith('📦') || name.startsWith('⛺') || name.startsWith('🚗') || name.startsWith('🎮') || name.startsWith('💻') ? name : `🏷️ ${name}`,
      isCustom: true
    };
    const updated = [...categories, newCat];
    setCategories(updated);
    saveCategoriesList(updated);
    if (onCategoriesChanged) onCategoriesChanged(updated);
    setNewCatName('');
    showToast(t('skills.studio.style.addedCategory', { name: newCat.name }));
  };

  const handleDelete = async (id: string, name: string) => {
    if (categories.length <= 1) {
      showToast(t('skills.studio.style.needCategory'));
      return;
    }
    if (!(await confirmAction(t('skills.studio.style.deleteCategory', { name })))) return;
    const updated = deleteCategoryItem(id);
    setCategories(updated);
    if (onCategoriesChanged) onCategoriesChanged(updated);
    showToast(t('skills.studio.style.deletedCategory', { name }));
  };

  const handleReset = async () => {
    if (!(await confirmAction(t('skills.studio.style.restoreConfirm')))) return;
    const updated = resetCategoriesToDefault();
    setCategories(updated);
    if (onCategoriesChanged) onCategoriesChanged(updated);
    showToast(t('skills.studio.style.restored'));
  };

  return (
    <div className="fixed inset-0 z-[90] flex items-center justify-center bg-slate-950/15 p-4 backdrop-blur-[2px] animate-fade-in select-none">
      <div 
        className="w-full max-w-[680px] max-h-[90vh] overflow-hidden rounded-[20px] border border-slate-200/80 bg-white text-slate-900 shadow-[0_20px_48px_-28px_rgba(15,23,42,0.3)] flex flex-col animate-scale-up dark:text-slate-100 dark:border-white/10 dark:bg-[#18191c]"
        onClick={e => e.stopPropagation()}
      >
        {/* Header */}
        <div className="flex items-center justify-between gap-5 px-5 pb-3 pt-4 sm:px-6">
          <div className="flex items-center gap-2.5">
            <div className="flex h-8 w-8 shrink-0 items-center justify-center rounded-xl bg-rose-50 ring-1 ring-rose-100">
              <FolderOpen className="h-3.5 w-3.5 text-rose-500" />
            </div>
            <div>
              <h3 className="flex items-center gap-2 text-sm font-black tracking-tight">
                <span>{t('skills.studio.style.manage')}</span>
                <span className="px-2 py-0.5 rounded-full bg-indigo-100 text-indigo-700 text-[11px] font-bold">
                  {t('skills.studio.style.categoryCount', { count: categories.length })}
                </span>
              </h3>
              <p className="mt-0.5 text-[11px] text-slate-400">
                {t('skills.studio.style.categoryHelp')}
              </p>
            </div>
          </div>
          <button 
            onClick={onClose}
            className="flex h-8 w-8 shrink-0 items-center justify-center rounded-xl text-slate-400 transition-colors hover:bg-slate-100 hover:text-slate-700 cursor-pointer dark:hover:bg-white/10"
          >
            <X className="w-4 h-4" />
          </button>
        </div>

        {/* Toast Alert */}
        {toastMsg && (
          <div className="bg-indigo-600 text-white text-xs font-bold py-2 px-4 text-center animate-fade-in flex items-center justify-center gap-2 shadow-inner">
            <Check className="w-4 h-4" />
            <span>{toastMsg}</span>
          </div>
        )}

        {/* Add Category Section */}
        <div className="border-y border-slate-100 px-5 py-3 sm:px-6 dark:border-white/10">
          <div className="flex items-center gap-2">
            <div className="relative flex-1">
              <Tag className="w-4 h-4 absolute left-3 top-1/2 -translate-y-1/2 text-slate-400" />
              <input
                type="text"
                value={newCatName}
                onChange={e => setNewCatName(e.target.value)}
                onKeyDown={e => e.key === 'Enter' && handleAddCategory()}
                placeholder={t('skills.studio.style.categoryExample')}
                className="w-full pl-9 pr-3 py-2 rounded-xl bg-white border border-slate-200 text-xs font-bold text-slate-900 outline-none focus:border-indigo-500 shadow-xs dark:text-slate-100 dark:border-white/10 dark:bg-[#18191c]"
              />
            </div>
            <button
              onClick={handleAddCategory}
              className="px-4 py-2 rounded-xl bg-indigo-600 hover:bg-indigo-700 text-white text-xs font-bold flex items-center gap-1 transition-all shadow-xs cursor-pointer flex-shrink-0"
            >
              <Plus className="w-4 h-4" />
              <span>{t('skills.studio.workshop.addCategory')}</span>
            </button>
          </div>
        </div>

        {/* Category List */}
        <div className="flex-1 space-y-2 overflow-y-auto px-5 py-4 max-h-[420px] scrollbar-thin sm:px-6">
          {categories.map(cat => (
            <div 
              key={cat.id}
              className="flex items-center justify-between p-3 rounded-2xl bg-white border border-slate-200/80 hover:border-indigo-200 hover:shadow-xs transition-all group dark:border-white/10 dark:bg-[#18191c]"
            >
              <div className="flex items-center gap-3">
                <span className="text-sm font-bold text-slate-800 dark:text-slate-100">{cat.isCustom ? cat.name : skillCategoryLabel(cat.name, t)}</span>
                {cat.isCustom && (
                  <span className="px-1.5 py-0.5 rounded-md bg-amber-50 text-amber-600 text-[10px] font-bold border border-amber-200">
                    {t('skills.studio.library.customAuthor')}
                  </span>
                )}
              </div>
              <button
                type="button"
                onClick={() => handleDelete(cat.id, cat.isCustom ? cat.name : skillCategoryLabel(cat.name, t))}
                className="p-1.5 rounded-xl bg-slate-100 hover:bg-red-50 text-slate-400 hover:text-red-600 transition-all cursor-pointer border border-transparent hover:border-red-200 dark:bg-white/10"
                title={t('skills.studio.style.deleteCategory', { name: cat.isCustom ? cat.name : skillCategoryLabel(cat.name, t) })}
              >
                <Trash2 className="w-4 h-4" />
              </button>
            </div>
          ))}
        </div>

        {/* Footer Actions */}
        <div className="flex items-center justify-between border-t border-slate-100 bg-slate-50/50 px-5 py-3 sm:px-6 dark:border-white/10 dark:bg-[#18181b]">
          <button
            type="button"
            onClick={handleReset}
            className="text-xs text-slate-500 hover:text-slate-800 font-bold flex items-center gap-1.5 cursor-pointer hover:underline transition-colors dark:hover:text-slate-100 dark:text-slate-400"
            title={t('skills.studio.style.restoreCategories')}
          >
            <RotateCcw className="w-3.5 h-3.5 text-slate-400" />
            <span>{t('skills.studio.style.restoreCategories')}</span>
          </button>
          <button
            type="button"
            onClick={onClose}
            className="rounded-xl bg-slate-950 px-3.5 py-2 text-xs font-bold text-white shadow-sm cursor-pointer transition-colors hover:bg-slate-800 dark:hover:bg-slate-200"
          >
            {t('common.ok')}
          </button>
        </div>
      </div>
    </div>
  );
}
