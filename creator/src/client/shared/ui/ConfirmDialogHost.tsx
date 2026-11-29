import { useState, useEffect, useCallback, useRef } from 'react';
import { createPortal } from 'react-dom';
import { X } from 'lucide-react';
import { useI18n } from '@client/shared/i18n';
import { registerConfirmHandler, type ConfirmActionOptions } from '@client/shared/utils/confirmAction';

interface PendingConfirm extends ConfirmActionOptions {
  resolve: (value: boolean) => void;
}

const dialogStyles = {
  default: {
    dialog: 'max-w-[440px] backdrop:bg-black/40 backdrop:backdrop-blur-xs',
    panel: 'rounded-3xl border border-slate-100 dark:border-white/10 bg-white dark:bg-[#1B1B1E] p-6 shadow-2xl animate-in zoom-in-95 duration-150',
    close: 'right-5 top-5 rounded-lg p-1 text-slate-400 hover:bg-slate-100 dark:hover:bg-white/10 hover:text-slate-700 dark:hover:text-white',
    icon: 'size-4',
    description: 'mt-3 text-[13px] leading-relaxed text-slate-500 dark:text-[#8E8E93]',
    footer: 'mt-7',
    cancel: 'rounded-xl bg-[#F2F3F5] dark:bg-white/10 px-5 py-2 text-slate-800 dark:text-[#EDEDED] hover:bg-[#E5E6EB] dark:hover:bg-white/15',
    confirm: 'rounded-xl bg-slate-900 hover:bg-black text-white dark:bg-indigo-600 dark:hover:bg-indigo-500 px-5 py-2 shadow-xs active:scale-[0.98] dark:shadow-[0_0_14px_rgba(99,102,241,0.25)]',
  },
  neutral: {
    dialog: 'max-w-[510px] backdrop:bg-black/65',
    panel: 'rounded-2xl bg-white dark:bg-[#1b1b1b] p-6 sm:p-8 shadow-xl',
    close: 'right-5 top-5 sm:right-7 sm:top-7 grid size-8 place-items-center rounded-lg text-neutral-800 dark:text-neutral-100 hover:bg-black/5 dark:hover:bg-white/10',
    icon: 'size-5',
    description: 'mt-6 text-sm leading-5 text-neutral-600 dark:text-[#b6b6b6]',
    footer: 'mt-8',
    cancel: 'h-9 min-w-20 rounded-lg bg-neutral-100 dark:bg-[#303030] px-4 text-neutral-900 dark:text-neutral-100 hover:bg-neutral-200 dark:hover:bg-neutral-700',
    confirm: 'h-9 min-w-20 rounded-lg bg-neutral-900 dark:bg-neutral-50 px-4 text-white dark:text-neutral-900 hover:bg-black dark:hover:bg-neutral-200',
  },
};

export function ConfirmDialogHost() {
  const { t } = useI18n();
  const [pending, setPending] = useState<PendingConfirm | null>(null);
  const pendingRef = useRef<PendingConfirm | null>(null);
  const dialogRef = useRef<HTMLDialogElement>(null);
  const confirmBtnRef = useRef<HTMLButtonElement>(null);
  const cancelBtnRef = useRef<HTMLButtonElement>(null);

  const handleClose = useCallback((value: boolean) => {
    const current = pendingRef.current;
    if (!current) return;
    pendingRef.current = null;
    dialogRef.current?.close();
    setPending(null);
    current.resolve(value);
  }, []);

  useEffect(() => {
    const unregister = registerConfirmHandler((options) => {
      if (options.signal?.aborted) return Promise.resolve(false);
      return new Promise<boolean>((resolve) => {
        pendingRef.current?.resolve(false);
        const next: PendingConfirm = {
          ...options,
          resolve: value => {
            options.signal?.removeEventListener('abort', onAbort);
            resolve(value);
          },
        };
        const onAbort = () => {
          if (pendingRef.current === next) handleClose(false);
        };
        options.signal?.addEventListener('abort', onAbort, { once: true });
        pendingRef.current = next;
        setPending(next);
      });
    });
    return () => {
      unregister();
      pendingRef.current?.resolve(false);
      pendingRef.current = null;
    };
  }, [handleClose]);

  // Native modal dialogs share the top layer with their callers and own focus/keyboard handling.
  useEffect(() => {
    const dialog = dialogRef.current;
    if (!pending || !dialog) return;
    if (!dialog.open) dialog.showModal();
    const destructive = pending.danger || pending.deletion;
    (destructive ? cancelBtnRef : confirmBtnRef).current?.focus();
    return () => {
      if (dialog.open) dialog.close();
    };
  }, [pending]);

  if (!pending || typeof document === 'undefined') return null;

  const title = pending.title || t(pending.deletion ? 'common.confirmDeletion' : 'common.confirmAction');
  const description = pending.description || '';
  const confirmText = pending.confirmText || t(pending.deletion ? 'common.delete' : 'common.ok');
  const cancelText = pending.cancelText || t('common.cancel');
  const styles = dialogStyles[pending.appearance ?? 'default'];

  return createPortal(
    <dialog
      ref={dialogRef}
      className={`fixed inset-0 m-auto w-[calc(100%_-_2rem)] max-h-[calc(100dvh_-_2rem)] overflow-y-auto border-0 bg-transparent p-0 ${styles.dialog}`}
      role={pending.appearance === 'neutral' && pending.deletion ? 'alertdialog' : undefined}
      aria-modal="true"
      aria-label={title}
      aria-describedby={description ? 'confirm-dialog-description' : undefined}
      onCancel={(event) => { event.preventDefault(); event.stopPropagation(); handleClose(false); }}
      onKeyDown={(event) => event.stopPropagation()}
      onClick={(event) => { if (event.target === event.currentTarget) handleClose(false); }}
    >
      <div
        className={`relative w-full text-slate-900 dark:text-white ${styles.panel}`}
        onClick={(event) => event.stopPropagation()}
      >
        <button
          type="button"
          aria-label={t('common.close')}
          onClick={() => handleClose(false)}
          className={`absolute cursor-pointer transition-colors ${styles.close}`}
        >
          <X aria-hidden="true" className={styles.icon} />
        </button>

        <h3 className="pr-8 text-base font-semibold">{title}</h3>

        {description && (
          <p id="confirm-dialog-description" className={styles.description}>{description}</p>
        )}

        <div className={`flex justify-end gap-3 ${styles.footer}`}>
          <button
            ref={cancelBtnRef}
            type="button"
            onClick={() => handleClose(false)}
            className={`cursor-pointer text-[13px] font-medium transition-colors ${styles.cancel}`}
          >
            {cancelText}
          </button>
          <button
            ref={confirmBtnRef}
            type="button"
            onClick={() => handleClose(true)}
            className={`cursor-pointer text-[13px] font-medium transition-colors ${styles.confirm}`}
          >
            {confirmText}
          </button>
        </div>
      </div>
    </dialog>,
    document.body
  );
}
