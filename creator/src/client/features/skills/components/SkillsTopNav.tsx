import { useI18n } from '@client/shared/i18n';
import { useEffect, useRef, useState, type ReactNode } from 'react';
import { FolderOpen, RefreshCw, Search, SlidersHorizontal, X } from 'lucide-react';

interface Props {
  scopeControls: ReactNode;
  categoryControls: ReactNode;
  searchQuery: string;
  onSearchChange: (query: string) => void;
  onSelectAgentCreate: () => void;
  onSelectLocalUpload: () => void;
  onSelectManualCreate: () => void;
  onRefresh: () => void;
  loading: boolean;
  onFilesLocation?: () => void;
  onOpenPlatformControl?: () => void;
}

export function SkillsTopNav({
  scopeControls,
  categoryControls,
  searchQuery,
  onSearchChange,
  loading,
  onRefresh,
  onFilesLocation,
  onOpenPlatformControl,
  ...createActions
}: Props) {
  const { t } = useI18n();
  const [open, setOpen] = useState(false);
  const triggerRef = useRef<HTMLButtonElement>(null);
  const closeMenu = () => setOpen(false);

  return (
    <header className="relative z-30 shrink-0 px-5 pt-3.5 sm:px-8">
      <div className="flex min-w-0 flex-wrap items-center justify-between gap-x-6 gap-y-3 border-b border-slate-200/70 pb-3 dark:border-white/[0.07]">
        {scopeControls}
        <div className="flex w-full min-w-0 flex-wrap items-center gap-2.5 lg:w-auto">
          <div className="flex h-9 min-w-28 flex-1 items-center gap-2 rounded-full border border-slate-200/80 bg-slate-200/55 px-3.5 transition focus-within:border-slate-300 focus-within:bg-white lg:w-64 lg:flex-none dark:border-white/10 dark:bg-white/[0.05] dark:focus-within:border-white/25 dark:focus-within:bg-white/[0.08]">
            <Search size={15} className="shrink-0 text-slate-400 dark:text-slate-500" />
            <input
              aria-label={t('skills.search')}
              value={searchQuery}
              onChange={(event) => onSearchChange(event.target.value)}
              placeholder={t('skills.search')}
              className="min-w-0 w-full bg-transparent text-xs outline-none placeholder:text-slate-400 dark:text-slate-100 dark:placeholder:text-slate-500"
            />
            {searchQuery && (
              <button
                type="button"
                aria-label={t('skills.clearSearch')}
                onClick={() => onSearchChange('')}
                className="rounded-full p-0.5 text-slate-400 hover:text-slate-700 dark:hover:text-white"
              >
                <X size={13} />
              </button>
            )}
          </div>

          <button
            type="button"
            aria-label={t('skills.refresh')}
            title={t('skills.refresh')}
            disabled={loading}
            onClick={onRefresh}
            className="flex h-9 w-9 shrink-0 cursor-pointer items-center justify-center rounded-full text-slate-500 transition hover:bg-slate-200/60 disabled:opacity-40 dark:text-slate-400 dark:hover:bg-white/10"
          >
            <RefreshCw size={15} className={loading ? 'animate-spin' : ''} />
          </button>

          {onFilesLocation && (
            <button
              type="button"
              aria-label={t('skills.manageFiles')}
              title={t('skills.manageFiles')}
              onClick={onFilesLocation}
              className="flex h-9 shrink-0 cursor-pointer items-center gap-1.5 rounded-full px-2.5 text-xs text-slate-500 transition hover:bg-slate-200/60 dark:text-slate-400 dark:hover:bg-white/10"
            >
              <FolderOpen size={16} />
              <span className="hidden lg:inline">{t('skills.files')}</span>
            </button>
          )}

          {onOpenPlatformControl && (
            <button
              type="button"
              onClick={onOpenPlatformControl}
              title="前往管理系统 Skill 总控台统一配置内置开关与平台技能"
              className="flex h-9 shrink-0 cursor-pointer items-center gap-1.5 rounded-full border border-slate-200/80 bg-white px-3 text-xs font-medium text-slate-700 transition hover:bg-slate-50 dark:border-white/15 dark:bg-white/[0.06] dark:text-slate-200 dark:hover:bg-white/[0.1]"
            >
              <SlidersHorizontal size={14} />
              <span>Skill总控</span>
            </button>
          )}

          <div className="relative shrink-0">
            <button
              ref={triggerRef}
              data-skill-create-trigger
              type="button"
              aria-expanded={open}
              aria-haspopup="menu"
              aria-controls="skill-create-options"
              onClick={() => setOpen((value) => !value)}
              onKeyDown={(event) => {
                if (event.key === 'ArrowDown') { event.preventDefault(); setOpen(true); }
              }}
              className="flex h-9 cursor-pointer items-center justify-center rounded-full bg-slate-900 px-4 text-xs font-semibold text-white shadow-2xs transition hover:bg-slate-800 dark:bg-white dark:text-slate-950 dark:hover:bg-slate-200"
            >
              <span>{t('skills.create')}</span>
            </button>
            <div id="skill-create-options">
              <CreateSkillDropdown isOpen={open} onClose={closeMenu} {...createActions} />
            </div>
          </div>
        </div>
      </div>
      {categoryControls}
    </header>
  );
}

interface CreateSkillDropdownProps {
  isOpen: boolean;
  onClose: () => void;
  onSelectAgentCreate: () => void;
  onSelectLocalUpload: () => void;
  onSelectManualCreate: () => void;
}

function CreateSkillDropdown({
  isOpen,
  onClose,
  onSelectAgentCreate,
  onSelectLocalUpload,
  onSelectManualCreate,
}: CreateSkillDropdownProps) {
  const { t } = useI18n();
  const menuRef = useRef<HTMLDivElement>(null);
  const closeRef = useRef(onClose);
  closeRef.current = onClose;

  useEffect(() => {
    if (!isOpen) return;
    menuRef.current?.querySelector<HTMLButtonElement>('button')?.focus();
    const outside = (event: MouseEvent) => {
      const target = event.target as HTMLElement;
      if (!menuRef.current?.contains(target) && !target.closest('[data-skill-create-trigger]')) {
        closeRef.current();
      }
    };
    const keyboard = (event: KeyboardEvent) => {
      if (event.key === 'Escape') {
        event.preventDefault();
        event.stopPropagation();
        closeRef.current();
        document.querySelector<HTMLButtonElement>('[data-skill-create-trigger]')?.focus();
      } else if (event.key === 'Tab') {
        closeRef.current();
      } else if (['ArrowDown', 'ArrowUp', 'Home', 'End'].includes(event.key)) {
        if (!menuRef.current?.contains(document.activeElement)) return;
        event.preventDefault();
        const items = Array.from(menuRef.current.querySelectorAll<HTMLButtonElement>('button'));
        const index = items.indexOf(document.activeElement as HTMLButtonElement);
        const next = event.key === 'Home' ? 0 : event.key === 'End' ? items.length - 1 : (index + (event.key === 'ArrowDown' ? 1 : items.length - 1)) % items.length;
        items[next]?.focus();
      }
    };
    document.addEventListener('mousedown', outside);
    window.addEventListener('keydown', keyboard);
    return () => {
      document.removeEventListener('mousedown', outside);
      window.removeEventListener('keydown', keyboard);
    };
  }, [isOpen]);

  if (!isOpen) return null;

  const actions = [
    { label: t('skills.createWithAgent'), action: onSelectAgentCreate },
    { label: t('skills.upload'), action: onSelectLocalUpload },
    { label: t('skills.createManually'), action: onSelectManualCreate },
  ];

  return (
    <div
      ref={menuRef}
      role="menu"
      aria-label={t('skills.createMethod')}
      className="absolute right-0 top-full z-50 mt-2.5 w-44 rounded-[22px] border border-slate-200/80 bg-white/95 p-2 shadow-[0_16px_40px_rgba(15,23,42,0.12)] backdrop-blur-xl dark:border-white/10 dark:bg-[#22242A]/95 dark:shadow-[0_18px_44px_rgba(0,0,0,0.55)]"
    >
      {actions.map(({ label, action }) => (
        <button
          type="button"
          role="menuitem"
          tabIndex={-1}
          key={label}
          onClick={() => {
            onClose();
            action();
          }}
          className="flex w-full cursor-pointer items-center rounded-xl px-4 py-2.5 text-left text-[13px] font-medium text-slate-600 transition-colors hover:bg-slate-100/90 hover:text-slate-950 focus:outline-none focus-visible:bg-slate-100/90 dark:text-slate-300 dark:hover:bg-white/[0.08] dark:hover:text-white dark:focus-visible:bg-white/[0.08]"
        >
          <span>{label}</span>
        </button>
      ))}
    </div>
  );
}
