import { Copy, Ellipsis, Pencil, RotateCcw, Trash2 } from 'lucide-react';
import { useEffect, useRef, useState, type ReactNode } from 'react';
import { useI18n } from '@client/shared/i18n';

export interface FeedCardActionBarProps {
  onReuse: () => void;
  onRegenerate?: () => void;
  onDelete: () => void;
  onCopyPrompt?: () => void;
  deleteText?: string;
  deleteLabel?: string;
  regenerateTitle?: string;
  regenerateDisabled?: boolean;
  regenerateLabel?: string;
  reEditTitle?: string;
  reEditLabel?: string;
  extraAction?: ReactNode;
  failedCount?: number;
  onClearFailed?: () => void;
}

// 幽灵按钮：平时无底色，悬停出现浅底；文字仅在容器宽度足够时显示，保证操作栏不超出图片宽度。
const ghostButtonClass =
  'inline-flex h-7 min-w-7 shrink-0 items-center justify-center gap-1.5 whitespace-nowrap rounded-md px-1.5 text-xs font-medium text-slate-500 transition-colors focus-visible:outline-2 focus-visible:outline-offset-1 focus-visible:outline-sky-500 enabled:cursor-pointer enabled:hover:bg-slate-100 enabled:hover:text-slate-900 disabled:opacity-50 dark:text-white/55 dark:enabled:hover:bg-white/[0.08] dark:enabled:hover:text-white';
const ghostLabelClass = 'hidden @min-[220px]:inline';
const iconClass = 'size-[15px] shrink-0';
const menuItemClass =
  'flex w-full items-center gap-2 rounded-lg px-2.5 py-1.5 text-left text-xs whitespace-nowrap cursor-pointer text-slate-700 hover:bg-slate-100 dark:text-slate-200 dark:hover:bg-white/10';
const menuDangerClass =
  'flex w-full items-center gap-2 rounded-lg px-2.5 py-1.5 text-left text-xs whitespace-nowrap cursor-pointer text-rose-600 hover:bg-rose-50 dark:text-rose-400 dark:hover:bg-rose-400/10';

/**
 * 生成结果操作栏：常用操作以图标按钮平铺，删除等次要操作收进「更多」菜单。
 * 外层为尺寸容器，按自身宽度（即图片宽度）决定是否显示文字。
 */
export default function FeedCardActionBar({
  onReuse,
  onRegenerate,
  onDelete,
  onCopyPrompt,
  deleteText,
  deleteLabel,
  regenerateLabel,
  regenerateTitle,
  regenerateDisabled = false,
  reEditTitle,
  reEditLabel,
  extraAction,
  failedCount = 0,
  onClearFailed,
}: FeedCardActionBarProps) {
  const { t } = useI18n();
  const [menuOpen, setMenuOpen] = useState(false);
  const menuRef = useRef<HTMLDivElement>(null);
  const reEdit = reEditTitle ?? t('resultTools.batch.reedit');
  const regenerate = regenerateLabel ?? t('mediaPreview.regenerate');
  const regenerateHint = regenerateTitle ?? regenerate;
  const remove = deleteText ?? t('resultTools.batch.deleteGroup');
  const hasFailed = failedCount > 0 && typeof onClearFailed === 'function';

  useEffect(() => {
    if (!menuOpen) return;
    const closeOnOutside = (event: PointerEvent) => {
      if (!menuRef.current?.contains(event.target as Node)) setMenuOpen(false);
    };
    const closeOnEscape = (event: KeyboardEvent) => {
      if (event.key === 'Escape') setMenuOpen(false);
    };
    document.addEventListener('pointerdown', closeOnOutside);
    document.addEventListener('keydown', closeOnEscape);
    return () => {
      document.removeEventListener('pointerdown', closeOnOutside);
      document.removeEventListener('keydown', closeOnEscape);
    };
  }, [menuOpen]);

  const runMenuAction = (action: () => void) => {
    setMenuOpen(false);
    action();
  };

  return (
    <div className="@container w-full">
      <div className="-ml-1.5 flex w-[calc(100%+0.375rem)] items-center gap-0.5 select-none">
        <button type="button" onClick={onReuse} className={ghostButtonClass} title={reEdit} aria-label={reEdit}>
          <Pencil aria-hidden="true" className={iconClass} />
          <span className={ghostLabelClass}>{reEditLabel ?? t('resultTools.batch.editPrompt')}</span>
        </button>

        {onRegenerate && (
          <button
            type="button"
            onClick={onRegenerate}
            className={ghostButtonClass}
            title={regenerateHint}
            aria-label={regenerateDisabled ? regenerate : regenerateHint}
            aria-description={regenerateDisabled ? regenerateHint : undefined}
            disabled={regenerateDisabled}
          >
            <RotateCcw aria-hidden="true" className={iconClass} />
            <span className={ghostLabelClass}>{regenerate}</span>
          </button>
        )}
        {extraAction}

        <div ref={menuRef} className="relative ml-auto">
          <button
            type="button"
            onClick={() => setMenuOpen(open => !open)}
            className={ghostButtonClass}
            title={t('common.moreActions')}
            aria-label={t('common.moreActions')}
            aria-haspopup="menu"
            aria-expanded={menuOpen}
          >
            <Ellipsis aria-hidden="true" className={iconClass} />
          </button>
          {menuOpen && (
            <div
              role="menu"
              className="absolute right-0 bottom-full z-40 mb-1 min-w-32 rounded-xl border border-slate-200 bg-white p-1 shadow-lg dark:border-white/10 dark:bg-[#1F2024]"
            >
              {onCopyPrompt && (
                <button type="button" role="menuitem" className={menuItemClass} onClick={() => runMenuAction(onCopyPrompt)}>
                  <Copy aria-hidden="true" className="size-3.5 shrink-0" />
                  <span>{t('resultTools.batch.copyPrompt')}</span>
                </button>
              )}
              {hasFailed && (
                <button
                  type="button"
                  role="menuitem"
                  className={menuDangerClass}
                  title={t('resultTools.batch.clearFailedBatch', { count: failedCount })}
                  onClick={() => runMenuAction(onClearFailed!)}
                >
                  <Trash2 aria-hidden="true" className="size-3.5 shrink-0" />
                  <span>{t('resultTools.batch.clearFailedCount', { count: failedCount })}</span>
                </button>
              )}
              <button type="button" role="menuitem" className={menuDangerClass} title={remove} onClick={() => runMenuAction(onDelete)}>
                <Trash2 aria-hidden="true" className="size-3.5 shrink-0" />
                <span>{deleteLabel ?? t('resultTools.batch.removeResult')}</span>
              </button>
            </div>
          )}
        </div>
      </div>
    </div>
  );
}
