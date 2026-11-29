import { useI18n } from '@client/shared/i18n';
import { type ComponentProps, type ReactNode } from 'react';
import { createPortal } from 'react-dom';
import { Download, FolderOpen, SearchX, Upload, X } from 'lucide-react';
import { useModalDialog } from '@client/shared/hooks/useModalDialog';
import { skillCategoryLabel, type SkillItem } from '@client/shared/skills/model/skillTypes';
import { SkillCard } from '@client/shared/skills/components/SkillCard';

interface SkillsCategoryFilterProps {
  selectedCategory: string;
  onSelectCategory: (category: string) => void;
  categories: string[];
}

/** 仅在存在多个实际有效分类时渲染次级筛选，避免展示无内容的空分类胶囊。 */
export function SkillsCategoryFilter({ selectedCategory, onSelectCategory, categories }: SkillsCategoryFilterProps) {
  const { t } = useI18n();
  if (categories.length <= 1) return null;
  return (
    <div
      role="tablist"
      aria-label={t('skills.categories')}
      className="flex flex-wrap items-center gap-2 pt-3"
    >
      {categories.map((category, index) => {
        const active = selectedCategory === category;
        return (
          <button
            key={category}
            type="button"
            role="tab"
            aria-selected={active}
            tabIndex={active ? 0 : -1}
            onClick={() => onSelectCategory(category)}
            onKeyDown={(event) => {
              if (event.nativeEvent.isComposing || !['ArrowLeft', 'ArrowRight', 'Home', 'End'].includes(event.key)) return;
              event.preventDefault();
              const next = event.key === 'Home' ? 0 : event.key === 'End' ? categories.length - 1 : (index + (event.key === 'ArrowRight' ? 1 : categories.length - 1)) % categories.length;
              onSelectCategory(categories[next]);
              event.currentTarget.parentElement?.querySelectorAll<HTMLButtonElement>('[role="tab"]')[next]?.focus();
            }}
            className={`shrink-0 cursor-pointer rounded-full border px-3.5 py-2 text-xs transition-colors focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-blue-500 ${
              active
                ? 'border-transparent bg-slate-200/90 font-semibold text-slate-900 dark:bg-[#2c2c2c] dark:text-white'
                : 'border-slate-200 bg-transparent font-medium text-slate-600 hover:bg-slate-100 dark:border-white/10 dark:text-neutral-400 dark:hover:bg-white/[0.06] dark:hover:text-white'
            }`}
          >
            {skillCategoryLabel(category, t)}
          </button>
        );
      })}
    </div>
  );
}

interface SkillsCardGridProps extends Omit<ComponentProps<typeof SkillCard>, 'skill' | 'isFavorite' | 'isActive' | 'hideDescription'> {
  skills: SkillItem[];
  favorites: Set<string>;
  activeSkillKey?: string;
  emptyMessage?: string;
  onEmptyAction?: () => void;
  emptyActionLabel?: string;
  createTile?: ReactNode;
}

export function SkillsCardGrid({
  skills,
  favorites,
  activeSkillKey,
  emptyMessage,
  onEmptyAction,
  emptyActionLabel,
  createTile,
  ...actions
}: SkillsCardGridProps) {
  if (skills.length === 0) {
    return <SkillsEmptyState message={emptyMessage} onAction={onEmptyAction} actionLabel={emptyActionLabel} />;
  }
  return (
    <div className="grid grid-cols-1 items-start gap-x-3 gap-y-6 sm:grid-cols-2 lg:grid-cols-3 xl:grid-cols-4">
      {skills.map((skill) => (
        <SkillCard
          key={skill.id}
          skill={skill}
          isFavorite={favorites.has(skill.id)}
          isActive={skill.id === activeSkillKey}
          compact
          hideDescription={skill.runtime === 'assistant' && skill.isBuiltin}
          {...actions}
        />
      ))}
      {createTile}
    </div>
  );
}

interface SkillsEmptyStateProps {
  message?: string;
  onAction?: () => void;
  actionLabel?: string;
}

function SkillsEmptyState({ message, onAction, actionLabel }: SkillsEmptyStateProps) {
  const { t } = useI18n();
  return (
    <div role="status" className="flex min-h-72 flex-col items-center justify-center rounded-2xl border border-dashed border-slate-200 bg-white/30 px-5 py-12 text-center dark:border-white/10 dark:bg-white/[0.015]">
      <span className="mb-4 flex h-12 w-12 items-center justify-center rounded-2xl bg-slate-200/50 text-slate-400 dark:bg-white/5">
        <SearchX size={23} />
      </span>
      <h3 className="text-sm font-medium text-slate-700 dark:text-slate-200">{message ?? t('skills.noSkills')}</h3>
      <p className="mt-2 text-xs text-slate-500 dark:text-slate-400">{t('skills.emptyHelp')}</p>
      {onAction && (
        <button type="button" onClick={onAction} className="mt-5 rounded-lg bg-slate-900 px-4 py-2 text-xs font-medium text-white hover:bg-slate-700 dark:bg-white dark:text-slate-900">
          {actionLabel ?? t('skills.create')}
        </button>
      )}
    </div>
  );
}

export function SkillFilesLocationDialog({ onClose, onImportFolder }: { onClose: () => void; onImportFolder: () => void }) {
  const { t } = useI18n();
  const dialogRef = useModalDialog(true, onClose);
  return createPortal(
    <div
      className="fixed inset-0 z-[130] flex items-center justify-center bg-slate-950/30 p-4 backdrop-blur-sm dark:bg-black/60"
      onMouseDown={(event) => {
        if (event.target === event.currentTarget) onClose();
      }}
    >
      <div
        ref={dialogRef}
        role="dialog"
        aria-modal="true"
        aria-label={t('skills.manageFiles')}
        tabIndex={-1}
        className="w-full max-w-xl rounded-3xl border border-slate-200 bg-white p-6 shadow-2xl dark:border-white/10 dark:bg-[#1b1d20]"
      >
        <div className="flex items-center justify-between">
          <h2 className="flex items-center gap-2 text-base font-semibold text-slate-900 dark:text-white">
            <FolderOpen size={18} />
            {t('skills.files')}
          </h2>
          <button type="button" onClick={onClose} aria-label={t('skills.fileManager.close')} className="rounded-full p-2 text-slate-400 hover:bg-slate-100 dark:hover:bg-white/5">
            <X size={16} />
          </button>
        </div>
        <p className="mt-4 text-sm leading-6 text-slate-500 dark:text-slate-400">{t('skills.fileManager.layout')}</p>
        <pre className="mt-4 rounded-xl bg-slate-50 p-4 font-mono text-xs leading-6 text-slate-500 dark:bg-black/20 dark:text-slate-400">
          {t('skills.fileManager.tree')}
        </pre>
        <p className="mt-4 text-xs leading-6 text-slate-500 dark:text-slate-400">
          {t('skills.fileManager.storage')}
        </p>
        <details className="mt-3 text-xs text-slate-400">
          <summary className="cursor-pointer">{t('skills.fileManager.source')}</summary>
          <code className="mt-2 block break-all rounded-lg bg-slate-50 p-3 dark:bg-white/5">src/shared/domain/assistant/skills/packages/</code>
        </details>
        <div className="mt-6 flex flex-wrap items-center justify-between gap-3">
          <span className="flex items-center gap-1.5 text-[11px] text-slate-400">
            <Download size={12} />
            {t('skills.fileManager.exportHint')}
          </span>
          <button
            type="button"
            onClick={() => {
              onClose();
              onImportFolder();
            }}
            className="flex items-center gap-2 rounded-full bg-slate-900 px-4 py-2.5 text-xs font-medium text-white dark:bg-white dark:text-slate-900"
          >
            <Upload size={14} />
            {t('skills.fileManager.importFolder')}
          </button>
        </div>
      </div>
    </div>,
    document.body,
  );
}
