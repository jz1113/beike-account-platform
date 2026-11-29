import { useI18n } from '@client/shared/i18n';
import { X } from 'lucide-react';
import { useEffect, useId, useRef, type ReactNode } from 'react';
import { createPortal } from 'react-dom';

export function CanvasPhotographyDialog({ title, onClose, children, headerActions, footer, className }: {
  title: string;
  onClose: () => void;
  children: ReactNode;
  headerActions?: ReactNode;
  footer: ReactNode;
  className?: string;
}) {
  const { t } = useI18n();
  const titleId = useId();
  const ref = useRef<HTMLDialogElement>(null);

  useEffect(() => {
    const dialog = ref.current;
    if (!dialog) return;
    const previous = document.activeElement instanceof HTMLElement ? document.activeElement : null;
    dialog.showModal();
    dialog.querySelector<HTMLElement>('[data-photography-focus]')?.focus({ preventScroll: true });
    return () => {
      dialog.close();
      if (previous?.isConnected) previous.focus({ preventScroll: true });
    };
  }, []);

  return createPortal(
    <dialog
      ref={ref}
      aria-labelledby={titleId}
      aria-modal="true"
      className={className ? `canvas-photography-dialog ${className}` : 'canvas-photography-dialog'}
      onCancel={event => { event.preventDefault(); event.stopPropagation(); onClose(); }}
      onKeyDown={event => event.stopPropagation()}
      onPointerDown={event => event.stopPropagation()}
      onMouseDown={event => event.stopPropagation()}
      onDoubleClick={event => event.stopPropagation()}
      onWheel={event => event.stopPropagation()}
      onClick={event => { event.stopPropagation(); if (event.target === event.currentTarget) onClose(); }}
    >
      <section className="canvas-photography-shell">
        <header className="canvas-photography-header">
          <h2 id={titleId}>{title}</h2>
          <div className="canvas-photography-header-actions">
            {headerActions}
            <button type="button" className="canvas-photography-icon" aria-label={t('common.close')} onClick={onClose}>
              <X size={18} aria-hidden="true" />
            </button>
          </div>
        </header>
        <div className="canvas-photography-body">{children}</div>
        <footer className="canvas-photography-footer">{footer}</footer>
      </section>
    </dialog>,
    document.body,
  );
}
