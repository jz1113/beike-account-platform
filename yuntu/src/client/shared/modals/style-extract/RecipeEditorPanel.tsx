import { SUPPORTED_LOCALES, translate, useI18n } from '@client/shared/i18n';
import { skillCategoryLabel } from '@client/shared/skills/model/skillTypes';
import React from 'react';
import { 
  BookmarkCheck, 
  Plus, 
  Trash2, 
  Sparkles, 
  Layers, 
  Check, 
  Loader2 
} from 'lucide-react';
import { CategoryItem } from '@shared/domain/prompts/vision';

export interface BaseStyleSkill {
  id: string;
  name: string;
  category: string;
  promptSnippet: string;
}

export interface ExtractedRecipeData {
  name: string;
  category: string;
  tag: string;
  desc: string;
  has_human?: boolean;
  subject_type?: string;
  model_persona?: string;
  promptSnippet: string;
  architecture?: {
    role_definition?: string;
    structure_steps?: Array<{
      step_no?: number;
      title?: string;
      rule?: string;
    }>;
    prompt_formula?: string;
    anti_ai_rules?: string;
    spatial?: string;
    lighting?: string;
    props?: string;
    optics?: string;
    productSlot?: string;
  } | null;
  storyboardTemplates?: Array<{
    shot_no: number;
    title: string;
    has_human?: boolean;
    shot_type?: string;
    template: string;
  }> | null;
}

interface RecipeEditorPanelProps {
  extractedRecipe: ExtractedRecipeData;
  setExtractedRecipe: React.Dispatch<React.SetStateAction<ExtractedRecipeData | null>>;
  categories: CategoryItem[];
  isCreatingCategory: boolean;
  setIsCreatingCategory: (v: boolean) => void;
  newCategoryName: string;
  setNewCategoryName: (v: string) => void;
  handleCreateNewCategory: () => void;
  setIsCategoryManagerOpen: (v: boolean) => void;
  handleSaveRecipe: () => void;
  isSaving: boolean;
  showToast: (msg: string) => void;
}

export const RecipeEditorPanel: React.FC<RecipeEditorPanelProps> = ({
  extractedRecipe,
  setExtractedRecipe,
  categories,
  isCreatingCategory,
  setIsCreatingCategory,
  newCategoryName,
  setNewCategoryName,
  handleCreateNewCategory,
  setIsCategoryManagerOpen,
  handleSaveRecipe,
  isSaving,
  showToast,
}) => {
  const { t } = useI18n();
  return (
    <div className="p-5 rounded-3xl bg-slate-50 border border-indigo-100 space-y-4 animate-fade-in shadow-inner dark:bg-white/5">
      <div className="flex items-center justify-between pb-2 border-b border-slate-200 dark:border-white/10">
        <span className="text-xs font-bold text-indigo-900 flex items-center gap-2">
          <BookmarkCheck className="w-4 h-4 text-indigo-600" />
          {t('skills.studio.style.workbench')}
        </span>
        <span className="text-[10px] text-emerald-600 font-bold bg-emerald-50 px-2 py-0.5 rounded-full border border-emerald-200">
          {t('skills.studio.style.ready')}
        </span>
      </div>

      <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
        {/* 风格名称 */}
        <div className="space-y-1">
          <label className="text-[11px] font-bold text-slate-700 dark:text-slate-200">{t('skills.studio.name')}</label>
          <input
            type="text"
            value={extractedRecipe.name}
            onChange={e => setExtractedRecipe({ ...extractedRecipe, name: e.target.value })}
            className="w-full px-3 py-2 rounded-xl bg-white border border-slate-200 text-xs font-bold text-slate-900 outline-none focus:border-indigo-500 dark:text-slate-100 dark:border-white/10 dark:bg-[#18191c]"
          />
        </div>

        {/* 归属品类 */}
        <div className="space-y-1">
          <div className="flex items-center justify-between">
            <label className="text-[11px] font-bold text-slate-700 dark:text-slate-200">{t('skills.studio.workshop.category')}</label>
            <div className="flex items-center gap-2">
              <button
                type="button"
                onClick={() => setIsCreatingCategory(!isCreatingCategory)}
                className="text-[10px] text-indigo-600 hover:text-indigo-700 font-bold flex items-center gap-0.5 cursor-pointer hover:underline"
              >
                <Plus className="w-3 h-3" />
                <span>{t(isCreatingCategory ? 'skills.studio.style.chooseCategory' : 'skills.studio.workshop.addCategory')}</span>
              </button>
              <button
                type="button"
                onClick={() => setIsCategoryManagerOpen(true)}
                className="text-[10px] text-slate-500 hover:text-red-600 font-bold flex items-center gap-0.5 cursor-pointer hover:underline dark:text-slate-400"
                title={t('skills.studio.style.manage')}
              >
                <Trash2 className="w-3 h-3" />
                <span>{t('skills.studio.style.manage')}</span>
              </button>
            </div>
          </div>

          {isCreatingCategory ? (
            <div className="flex items-center gap-1.5 animate-fade-in">
              <input
                type="text"
                value={newCategoryName}
                onChange={e => setNewCategoryName(e.target.value)}
                placeholder={t('skills.studio.style.categoryExample')}
                className="flex-1 px-3 py-1.5 rounded-xl bg-white border border-indigo-300 text-xs font-bold text-slate-900 outline-none focus:ring-1 focus:ring-indigo-500 shadow-xs dark:text-slate-100 dark:bg-[#18191c]"
                autoFocus
              />
              <button
                type="button"
                onClick={handleCreateNewCategory}
                className="px-3 py-1.5 rounded-xl bg-indigo-600 hover:bg-indigo-700 text-white text-xs font-bold transition-all shadow-xs cursor-pointer flex-shrink-0"
              >
                {t('common.confirm')}
              </button>
              <button
                type="button"
                onClick={() => setIsCreatingCategory(false)}
                className="px-2 py-1.5 rounded-xl bg-slate-200 hover:bg-slate-300 text-slate-600 text-xs font-medium cursor-pointer dark:text-slate-300 dark:bg-white/10"
              >
                {t('common.cancel')}
              </button>
            </div>
          ) : (
            <select
              value={extractedRecipe.category}
              onChange={e => {
                if (e.target.value === '__NEW__') {
                  setIsCreatingCategory(true);
                } else if (e.target.value === '__MANAGE__') {
                  setIsCategoryManagerOpen(true);
                } else {
                  setExtractedRecipe({ ...extractedRecipe, category: e.target.value });
                }
              }}
              className="w-full px-3 py-2 rounded-xl bg-white border border-slate-200 text-xs font-medium text-slate-900 outline-none focus:border-indigo-500 cursor-pointer dark:text-slate-100 dark:border-white/10 dark:bg-[#18191c]"
            >
              {categories.map(c => (
                <option key={c.id} value={c.id}>{c.isCustom ? c.name : skillCategoryLabel(c.name, t)}</option>
              ))}
              <option value="__NEW__">{t('skills.studio.workshop.addCategory')}</option>
              <option value="__MANAGE__">{t('skills.studio.style.manage')}</option>
            </select>
          )}
        </div>
      </div>

      {/* 特征标签 */}
      <div className="space-y-1">
        <label className="text-[11px] font-bold text-slate-700 dark:text-slate-200">{t('skills.studio.style.tag')}</label>
        <input
          type="text"
          value={extractedRecipe.tag}
          onChange={e => setExtractedRecipe({ ...extractedRecipe, tag: e.target.value })}
          className="w-full px-3 py-2 rounded-xl bg-white border border-slate-200 text-xs text-slate-700 outline-none focus:border-indigo-500 dark:text-slate-200 dark:border-white/10 dark:bg-[#18191c]"
        />
      </div>

      <div className="p-4.5 rounded-2xl bg-gradient-to-br from-indigo-50/70 via-purple-50/50 to-pink-50/30 border border-indigo-100/80 space-y-3.5 shadow-xs">
        <div className="flex items-center justify-between pb-2 border-b border-indigo-100/60">
          <span className="text-xs font-bold text-indigo-950 flex items-center gap-1.5">
            <Sparkles className="w-3.5 h-3.5 text-amber-500" />
            {t('skills.studio.style.blueprint')}
          </span>
          <div className="flex items-center gap-1.5">
            <span className="text-[10px] text-indigo-700 font-bold bg-indigo-100/80 px-2.5 py-0.5 rounded-full border border-indigo-200 shadow-2xs">
              {t('skills.studio.style.ready')}
            </span>
          </div>
        </div>

        {/* 架构核心理念说明 */}
        <div className="p-2.5 rounded-xl bg-white/90 border border-indigo-100 text-[11px] text-slate-700 leading-relaxed space-y-1 shadow-2xs dark:text-slate-200 dark:bg-[#18191c]/95">
          <p className="font-bold text-indigo-900 flex items-center gap-1">
            <span>{t('skills.studio.style.rulesHelp')}</span>
          </p>
          <p className="text-[10px] text-slate-600 dark:text-slate-300">
            {t('skills.studio.style.rulesDescription')}
          </p>
        </div>

        {/* 结构化构建步骤展示 */}
        <div className="space-y-2">
          <div className="text-[11px] font-bold text-slate-700 flex items-center gap-1 dark:text-slate-200">
            <Layers className="w-3.5 h-3.5 text-indigo-600" />
            <span>{t('skills.studio.style.structure')}</span>
          </div>

          <div className="grid grid-cols-1 sm:grid-cols-2 gap-2 text-[11px]">
            {extractedRecipe.architecture?.structure_steps && Array.isArray(extractedRecipe.architecture.structure_steps) ? (
              extractedRecipe.architecture.structure_steps.map((step, sIdx) => (
                <div key={sIdx} className="p-2.5 rounded-xl bg-white border border-slate-200/80 space-y-0.5 shadow-2xs dark:border-white/10 dark:bg-[#18191c]">
                  <div className="flex items-center gap-1.5 font-bold text-indigo-900 text-xs">
                    <span className="w-4 h-4 rounded-full bg-indigo-50 text-indigo-600 border border-indigo-200 flex items-center justify-center text-[10px]">
                      {step.step_no || sIdx + 1}
                    </span>
                    <span>[{step.title}]</span>
                  </div>
                  <p className="text-[10px] text-slate-600 leading-relaxed pl-5 dark:text-slate-300">
                    {step.rule}
                  </p>
                </div>
              ))
            ) : (
              ([1, 2, 3, 4, 5] as const).map(number => (
                <div key={number} className="p-2.5 rounded-xl bg-white border border-slate-200/80 space-y-0.5 dark:border-white/10 dark:bg-[#18191c]">
                  <span className="font-bold text-indigo-900 text-xs">{number}. {t(`skills.studio.style.sampleTitle.step${number}`)}</span>
                  <p className="text-[10px] text-slate-600 dark:text-slate-300">{t(`skills.studio.style.sampleBody.step${number}`)}</p>
                </div>
              ))
            )}
          </div>
        </div>

        {/* 输出拼接范式 */}
        {extractedRecipe.architecture?.prompt_formula && (
          <div className="p-2.5 rounded-xl bg-white border border-indigo-100 flex items-center justify-between gap-2 shadow-2xs dark:bg-[#18191c]">
            <span className="text-[10px] font-bold text-slate-600 whitespace-nowrap dark:text-slate-300">{t('skills.studio.style.formula')}</span>
            <code className="text-[10px] font-mono text-indigo-800 bg-indigo-50/70 px-2 py-1 rounded-lg border border-indigo-200/60 truncate flex-1">
              {extractedRecipe.architecture.prompt_formula}
            </code>
          </div>
        )}
      </div>

      {/* 核心提示词元架构指南 (可按需直接在线编辑) */}
      <div className="space-y-1.5">
        <div className="flex items-center justify-between">
          <label className="text-[11px] font-bold text-slate-700 flex items-center gap-1.5 dark:text-slate-200">
            <span>{t('skills.studio.style.system')}</span>
          </label>
          <span className="text-[10px] text-slate-400 font-mono">{t('skills.studio.style.systemHelp')}</span>
        </div>
        <textarea
          value={extractedRecipe.promptSnippet}
          onChange={e => setExtractedRecipe({ ...extractedRecipe, promptSnippet: e.target.value })}
          rows={6}
          className="soft-textarea w-full p-3 text-xs leading-relaxed text-slate-800 font-mono resize-y custom-scrollbar dark:text-slate-100"
        />

        {/* 快捷微调增强标签 */}
        <div className="flex flex-wrap gap-1.5 text-[10px] pt-0.5">
          {([
            { rule: 'phoneRule', label: 'addPhone', legacy: 'iPhone 16 Pro' },
            { rule: 'lightRule', label: 'addLight', legacy: '自然漫射天光' },
            { rule: 'gravityRule', label: 'addGravity', legacy: '物理重力承托' },
            { rule: 'cleanRule', label: 'addClean', legacy: '严禁出现任何非现实' },
          ] as const).map(({ rule, label, legacy }) => {
            const key = `skills.studio.style.${rule}` as const;
            const text = t(`skills.studio.style.${label}`);
            const appendRule = () => {
              const content = extractedRecipe.promptSnippet;
              if (content.includes(legacy) || SUPPORTED_LOCALES.some(({ id }) => content.includes(translate(id, key)))) return;
              setExtractedRecipe({ ...extractedRecipe, promptSnippet: `${content}\n- ${t(key)}` });
              showToast(t('skills.studio.style.ruleAdded', { name: text }));
            };
            return (
              <button key={rule} type="button" onClick={appendRule}
                className="px-2.5 py-1 rounded-lg bg-indigo-50 hover:bg-indigo-100 text-indigo-700 font-medium transition-colors cursor-pointer border border-indigo-100">
                + {text}
              </button>
            );
          })}
        </div>
      </div>

      {/* 保存按钮 */}
      <button
        onClick={handleSaveRecipe}
        disabled={isSaving}
        className="w-full py-3 rounded-2xl bg-gradient-to-r from-indigo-600 to-purple-600 hover:from-indigo-500 hover:to-purple-500 text-white text-xs font-bold flex items-center justify-center gap-2 transition-all shadow-md cursor-pointer active:scale-98"
      >
        {isSaving ? <Loader2 className="w-4 h-4 animate-spin" /> : <Check className="w-4 h-4" />}
        <span>{t('skills.studio.style.save')}</span>
      </button>
    </div>
  );
};
