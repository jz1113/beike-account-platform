import { useEffect, useLayoutEffect, useRef, useState, type ReactNode, type RefObject } from 'react';
import { createPortal } from 'react-dom';
import { ChevronDown } from 'lucide-react';

/** Render outside the editor's scrolling area so opening controls never moves the node/editor. */
function CanvasGenerationPopover({ anchor, children, width: preferredWidth = 340 }: { anchor: RefObject<HTMLButtonElement | null>; children: ReactNode; width?: number }) {
  const popup = useRef<HTMLDivElement>(null);
  const [position, setPosition] = useState({ left: 8, top: 8, width: 340, maxHeight: 480 });
  useLayoutEffect(() => {
    const place = () => {
      const rect = anchor.current?.getBoundingClientRect();
      if (!rect) return;
      const width = Math.min(preferredWidth, window.innerWidth - 24);
      const above = rect.top - 20, below = window.innerHeight - rect.bottom - 20;
      const up = above >= Math.min(560, below);
      const maxHeight = Math.max(80, Math.min(560, up ? above : below));
      const height = Math.min(popup.current?.scrollHeight || 480, maxHeight);
      setPosition({ width, maxHeight, left: Math.max(12, Math.min(rect.left, window.innerWidth - width - 12)), top: Math.max(12, up ? rect.top - height - 8 : rect.bottom + 8) });
    };
    place();
    const observer = new ResizeObserver(place);
    if (popup.current) observer.observe(popup.current);
    if (anchor.current) observer.observe(anchor.current);
    const editor = anchor.current?.closest('[data-canvas-node-editor]');
    const editorPosition = new MutationObserver(place);
    if (editor) editorPosition.observe(editor, { attributes: true, attributeFilter: ['style'] });
    window.addEventListener('resize', place);
    window.addEventListener('scroll', place, true);
    return () => {
      observer.disconnect();
      editorPosition.disconnect();
      window.removeEventListener('resize', place);
      window.removeEventListener('scroll', place, true);
    };
  }, [anchor, preferredWidth]);
  return createPortal(<div ref={popup} data-drawing-settings style={position} className="fixed z-[200] overflow-y-auto overscroll-contain rounded-2xl border border-slate-200 dark:border-white/10 bg-white dark:bg-[#1B1B1E] text-slate-700 dark:text-[#C7C7CC] shadow-[0_8px_28px_rgba(15,23,42,0.12)] dark:shadow-[0_20px_50px_rgba(0,0,0,0.6)]"
    onMouseDown={event => event.stopPropagation()} onClick={event => event.stopPropagation()} onWheel={event => event.stopPropagation()} onKeyDown={event => event.stopPropagation()}>{children}</div>, document.body);
}

export function CanvasGenerationMenu({
  label, summary, children, type, width, disabled, iconOnly = false,
}: {
  label: string;
  summary: ReactNode;
  children: (close: () => void) => ReactNode;
  type: string;
  width?: number;
  disabled?: boolean;
  iconOnly?: boolean;
}) {
  const trigger = useRef<HTMLButtonElement>(null);
  const panel = useRef<HTMLDivElement>(null);
  const [open, setOpen] = useState(false);
  const close = () => {
    setOpen(false);
    trigger.current?.focus({ preventScroll: true });
  };

  useEffect(() => {
    if (!open) return;
    const dismiss = (event: PointerEvent) => {
      const target = event.target as Node;
      if (!trigger.current?.contains(target) && !panel.current?.contains(target)) setOpen(false);
    };
    const escape = (event: KeyboardEvent) => {
      if (event.key !== 'Escape' || event.isComposing) return;
      event.preventDefault();
      event.stopPropagation();
      close();
    };
    panel.current?.focus({ preventScroll: true });
    document.addEventListener('pointerdown', dismiss);
    document.addEventListener('keydown', escape, true);
    return () => {
      document.removeEventListener('pointerdown', dismiss);
      document.removeEventListener('keydown', escape, true);
    };
  }, [open]);

  return (
    <>
      <button
        ref={trigger}
        type="button"
        data-gen-dropdown-type={type}
        aria-label={label}
        title={label}
        aria-expanded={open}
        aria-haspopup="dialog"
        disabled={disabled}
        onClick={() => setOpen(value => !value)}
        onKeyDown={event => {
          if (event.key !== 'ArrowDown') return;
          event.preventDefault();
          if (open) panel.current?.focus();
          else setOpen(true);
        }}
        className={`beike-generation-trigger inline-flex min-h-7 min-w-0 max-w-full items-center justify-center gap-1.5 rounded-lg border border-zinc-200 bg-zinc-50 px-2 text-xs font-medium whitespace-nowrap text-zinc-700 hover:bg-zinc-100 focus-visible:outline-2 focus-visible:outline-zinc-500 disabled:opacity-50 aria-expanded:border-zinc-300 aria-expanded:bg-zinc-100 dark:border-white/10 dark:bg-white/5 dark:text-zinc-100 dark:hover:bg-white/10 dark:aria-expanded:border-white/25 dark:aria-expanded:bg-white/10 ${iconOnly ? 'w-7 shrink-0 px-0' : ''}`}
      >
        {summary}
        {!iconOnly && <ChevronDown size={11} aria-hidden="true" className="shrink-0 opacity-60" />}
      </button>
      {open && (
        <CanvasGenerationPopover anchor={trigger} width={width}>
          <div ref={panel} role="dialog" aria-label={label} tabIndex={-1} className="grid min-w-0 gap-3 p-3 outline-none"
            onKeyDown={event => {
              if (event.key !== 'Tab') return;
              const controls = [...event.currentTarget.querySelectorAll('button:not(:disabled), input:not(:disabled), summary, a[href]')]
                .filter(control => control.getClientRects().length > 0);
              const active = document.activeElement;
              const edge = event.shiftKey ? controls[0] : controls[controls.length - 1];
              if (active === edge || (event.shiftKey && active === event.currentTarget) || controls.length === 0) {
                event.preventDefault();
                close();
              }
            }}>
            {children(close)}
          </div>
        </CanvasGenerationPopover>
      )}
    </>
  );
}
