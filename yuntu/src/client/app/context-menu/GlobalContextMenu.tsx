import { memo } from 'react';
import { createPortal } from 'react-dom';
import { Copy, Download, Home, ImagePlus, Send, Trash2 } from 'lucide-react';
import { useGlobalContextMenuActions } from "./useGlobalContextMenuActions";
import type { GlobalContextMenuProps } from "./useGlobalContextMenuActions";

const GlobalContextMenu = memo(function GlobalContextMenu(props: GlobalContextMenuProps) {
  const {
    menu, closeMenu, showToast, t, enterpriseMode, showcaseState, menuRef, handleMenuKeyDown,
    initialPosition, isMediaMenu, handleDownloadMedia, handleCopyMedia, handleToggleShowcase, handleUseAsReference,
    handleDeliverToProject, deleteStrategy, handleDeleteMedia, toastMsg,
  } = useGlobalContextMenuActions(props);

  // 文本选区复制
  const handleCopySelection = async () => {
    if (!menu.selectedText) return;
    closeMenu();
    try {
      await navigator.clipboard.writeText(menu.selectedText);
      showToast(t('mediaPreview.selectionCopied'));
    } catch {
      showToast(t('mediaPreview.selectionCopyFailed'));
    }
  };

  if (typeof document === 'undefined') return null;

  const showcaseLabel =
    showcaseState.mode === 'already-built-in'
      ? t('mediaPreview.alreadyOnHome')
      : showcaseState.mode === 'unpublish'
      ? t('mediaPreview.removeFromHome')
      : t('mediaPreview.featureOnHome');

  const menuItemClass =
    'group w-full h-9 px-2.5 rounded-[10px] flex items-center gap-3 text-[13.5px] text-left transition-colors duration-100 cursor-pointer outline-none hover:bg-black/[0.05] hover:text-slate-950 focus-visible:bg-black/[0.05] focus-visible:text-slate-950 dark:hover:bg-white/[0.08] dark:hover:text-white dark:focus-visible:bg-white/[0.08] dark:focus-visible:text-white';
  const menuIconClass =
    'w-4 h-4 shrink-0 text-slate-500 group-hover:text-slate-900 group-focus-visible:text-slate-900 dark:text-[#A6A6AE] dark:group-hover:text-white dark:group-focus-visible:text-white transition-colors';
  const dividerClass = 'my-1.5 mx-2 h-px bg-black/[0.06] dark:bg-white/[0.08]';

  return createPortal(
    <>
      {menu.visible && (
        <div
          ref={menuRef}
          role="menu"
          aria-label={t('mediaPreview.quickActions')}
          onKeyDown={handleMenuKeyDown}
          style={{
            left: `${initialPosition.x}px`,
            top: `${initialPosition.y}px`,
          }}
          className={`fixed z-[999999] ${
            isMediaMenu ? 'w-[204px]' : 'min-w-[136px]'
          } rounded-2xl p-1.5 select-none animate-in fade-in zoom-in-95 duration-100 bg-white/[0.98] border border-black/[0.08] text-slate-800 shadow-[0_16px_40px_rgba(15,23,42,0.14),0_2px_6px_rgba(15,23,42,0.06)] dark:bg-[#232326]/[0.98] dark:border-white/[0.08] dark:text-[#ECECEF] dark:shadow-[0_18px_48px_rgba(0,0,0,0.58),0_2px_8px_rgba(0,0,0,0.28)]`}
        >
          {isMediaMenu && (
            <>
              <button
                type="button"
                role="menuitem"
                onClick={() => void handleDownloadMedia()}
                className={menuItemClass}
              >
                <Download className={menuIconClass} strokeWidth={1.8} />
                <span className="truncate">{t('mediaPreview.downloadMenu')}</span>
              </button>

              <button
                type="button"
                role="menuitem"
                onClick={() => void handleCopyMedia()}
                className="group w-full h-9 px-2.5 rounded-[10px] flex items-center justify-between gap-2 text-[13.5px] text-left transition-colors duration-100 cursor-pointer outline-none hover:bg-black/[0.05] hover:text-slate-950 focus-visible:bg-black/[0.05] focus-visible:text-slate-950 dark:hover:bg-white/[0.08] dark:hover:text-white dark:focus-visible:bg-white/[0.08] dark:focus-visible:text-white"
              >
                <span className="flex items-center gap-3 min-w-0">
                  <Copy className={menuIconClass} strokeWidth={1.8} />
                  <span className="truncate">{t('mediaPreview.copyMenu')}</span>
                </span>
                <span className="text-xs text-slate-400 dark:text-[#8E8E95] shrink-0">
                  {t(menu.type === 'image' ? 'mediaPreview.copyHintImage' : 'mediaPreview.copyHintLink')}
                </span>
              </button>

              <div role="separator" className={dividerClass} />

              <button
                type="button"
                role="menuitem"
                disabled={showcaseState.disabled}
                title={showcaseState.disabled ? t('mediaPreview.builtInShowcaseHint') : undefined}
                onClick={() => void handleToggleShowcase()}
                className={
                  showcaseState.disabled
                    ? 'w-full h-9 px-2.5 rounded-[10px] flex items-center gap-3 text-[13.5px] text-left opacity-45 cursor-not-allowed outline-none'
                    : menuItemClass
                }
              >
                <Home
                  className={
                    showcaseState.disabled
                      ? 'w-4 h-4 shrink-0 text-slate-400 dark:text-[#7A7A82]'
                      : menuIconClass
                  }
                  strokeWidth={1.8}
                />
                <span className="truncate">{showcaseLabel}</span>
              </button>

              <button
                type="button"
                role="menuitem"
                onClick={handleUseAsReference}
                className={menuItemClass}
              >
                <ImagePlus className={menuIconClass} strokeWidth={1.8} />
                <span className="truncate">{t('mediaPreview.useAsReference')}</span>
              </button>

              {enterpriseMode && (
                <button
                  type="button"
                  role="menuitem"
                  onClick={handleDeliverToProject}
                  className={menuItemClass}
                >
                  <Send className={menuIconClass} strokeWidth={1.8} />
                  <span className="truncate">投递至管理项目</span>
                </button>
              )}

              <div role="separator" className={dividerClass} />

              <button
                type="button"
                role="menuitem"
                disabled={deleteStrategy.kind === 'none'}
                title={deleteStrategy.kind === 'none' ? t('mediaPreview.deleteUnavailableHint') : undefined}
                onClick={() => void handleDeleteMedia()}
                className={
                  deleteStrategy.kind === 'none'
                    ? 'w-full h-9 px-2.5 rounded-[10px] flex items-center gap-3 text-[13.5px] text-left opacity-45 cursor-not-allowed outline-none'
                    : 'group w-full h-9 px-2.5 rounded-[10px] flex items-center gap-3 text-[13.5px] text-left transition-colors duration-100 cursor-pointer outline-none hover:bg-rose-50 hover:text-rose-600 focus-visible:bg-rose-50 focus-visible:text-rose-600 dark:hover:bg-red-500/15 dark:hover:text-red-400 dark:focus-visible:bg-red-500/15 dark:focus-visible:text-red-400'
                }
              >
                <Trash2
                  className={
                    deleteStrategy.kind === 'none'
                      ? 'w-4 h-4 shrink-0 text-slate-400 dark:text-[#7A7A82]'
                      : 'w-4 h-4 shrink-0 text-slate-500 group-hover:text-rose-600 group-focus-visible:text-rose-600 dark:text-[#A6A6AE] dark:group-hover:text-red-400 dark:group-focus-visible:text-red-400 transition-colors'
                  }
                  strokeWidth={1.8}
                />
                <span className="truncate">{t('mediaPreview.deleteMenu')}</span>
              </button>
            </>
          )}

          {menu.type === 'selection' && (
            <button
              type="button"
              role="menuitem"
              onClick={() => void handleCopySelection()}
              className={menuItemClass}
            >
              <Copy className={menuIconClass} strokeWidth={1.8} />
              <span className="truncate">{t('mediaPreview.copySelection')}</span>
            </button>
          )}
        </div>
      )}

      {toastMsg && (
        <div
          role="status"
          aria-live="polite"
          className="fixed top-6 left-1/2 -translate-x-1/2 z-[1000000] px-4 py-2 rounded-xl bg-slate-900/95 dark:bg-[#232326]/[0.98] text-white text-[13px] font-medium border border-black/10 dark:border-white/10 shadow-xl pointer-events-none animate-in fade-in slide-in-from-top-4 duration-200 whitespace-nowrap"
        >
          {toastMsg}
        </div>
      )}
    </>,
    document.body,
  );
});

export default GlobalContextMenu;
