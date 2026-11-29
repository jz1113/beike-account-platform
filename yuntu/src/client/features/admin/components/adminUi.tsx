import { useEffect, useRef, useState, type ReactNode } from 'react';
import { createPortal } from 'react-dom';
import { Check, CheckCircle2, ChevronDown, X, XCircle } from 'lucide-react';

/** 统一管理后台白底细框卡片样式令牌（参考 shadcn Admin Kit）。 */
export const ADMIN_CARD_CLASS =
  'rounded-xl border border-zinc-200/85 bg-white shadow-[0_1px_2px_rgba(15,23,42,0.03)]';
export const ADMIN_SUBCARD_CLASS = 'rounded-lg border border-zinc-200/80 bg-zinc-50/70';
export const ADMIN_INPUT_CLASS =
  'w-full h-9 rounded-md border border-zinc-200 bg-white px-3 text-[13px] text-zinc-950 placeholder:text-zinc-400 shadow-2xs transition focus:outline-none focus:border-zinc-400 focus:ring-2 focus:ring-zinc-900/10';
export const ADMIN_TEXTAREA_CLASS =
  'w-full rounded-md border border-zinc-200 bg-white p-3 text-[13px] text-zinc-950 placeholder:text-zinc-400 shadow-2xs transition focus:outline-none focus:border-zinc-400 focus:ring-2 focus:ring-zinc-900/10';
export const ADMIN_BTN_PRIMARY =
  'inline-flex items-center justify-center gap-1.5 h-9 px-3.5 rounded-md bg-zinc-900 hover:bg-zinc-800 text-white text-[13px] font-medium whitespace-nowrap shrink-0 shadow-2xs transition-colors disabled:opacity-50';
export const ADMIN_BTN_SECONDARY =
  'inline-flex items-center justify-center gap-1.5 h-9 px-3 rounded-md border border-zinc-200 bg-white hover:bg-zinc-50 text-zinc-800 text-[13px] font-medium whitespace-nowrap shrink-0 shadow-2xs transition-colors disabled:opacity-50';
export const ADMIN_BTN_SM =
  'inline-flex items-center justify-center gap-1 h-7 px-2.5 rounded-md border border-zinc-200 bg-white hover:bg-zinc-50 text-zinc-700 text-xs font-medium whitespace-nowrap shrink-0 transition-colors disabled:opacity-45';
export const ADMIN_BTN_DANGER_SM =
  'inline-flex items-center justify-center gap-1 h-7 px-2.5 rounded-md border border-red-200 bg-white hover:bg-red-50 text-red-600 text-xs font-medium whitespace-nowrap shrink-0 transition-colors disabled:opacity-45';

export type AdminBadgeTone = 'success' | 'warning' | 'danger' | 'info' | 'neutral';

const BADGE_TONE_CLASSES: Record<AdminBadgeTone, string> = {
  success: 'border-emerald-200 bg-emerald-50 text-emerald-700',
  warning: 'border-amber-200 bg-amber-50 text-amber-700',
  danger: 'border-red-200 bg-red-50 text-red-700',
  info: 'border-sky-200 bg-sky-50 text-sky-700',
  neutral: 'border-zinc-200 bg-zinc-100 text-zinc-600',
};

/** 极简语义状态徽章。 */
export function AdminBadge({
  tone = 'neutral',
  className = '',
  title,
  children,
}: {
  tone?: AdminBadgeTone;
  className?: string;
  title?: string;
  children: ReactNode;
}) {
  return (
    <span
      title={title}
      className={`inline-flex items-center gap-1 rounded-md border px-2 py-0.5 text-xs font-medium leading-4 whitespace-nowrap ${BADGE_TONE_CLASSES[tone]} ${className}`}
    >
      {children}
    </span>
  );
}

/** 统一管理后台页面顶部标题与右侧动作区。 */
export function AdminPageHeader({
  title,
  description,
  actions,
}: {
  title: string;
  description?: string;
  actions?: ReactNode;
}) {
  return (
    <div className="flex flex-col sm:flex-row sm:items-center sm:justify-between gap-3 pb-1">
      <div className="min-w-0">
        <h1 className="text-[22px] font-semibold tracking-[-0.02em] text-zinc-950">{title}</h1>
        {description && <p className="mt-1 text-[13px] text-zinc-500 leading-relaxed">{description}</p>}
      </div>
      {actions && <div className="flex flex-wrap items-center gap-2 shrink-0">{actions}</div>}
    </div>
  );
}

/** 统一操作反馈通知条。 */
export function AdminNoticeBanner({
  notice,
  onClose,
}: {
  notice: { ok: boolean; text: string } | null;
  onClose?: () => void;
}) {
  if (!notice) return null;
  return (
    <div
      role="status"
      className={`flex items-center justify-between gap-3 rounded-lg border px-3.5 py-2.5 text-xs ${
        notice.ok
          ? 'border-emerald-200 bg-emerald-50/70 text-emerald-800'
          : 'border-red-200 bg-red-50/70 text-red-800'
      }`}
    >
      <div className="flex items-center gap-2 min-w-0">
        {notice.ok ? <CheckCircle2 className="w-4 h-4 shrink-0" /> : <XCircle className="w-4 h-4 shrink-0" />}
        <span className="leading-relaxed">{notice.text}</span>
      </div>
      {onClose && (
        <button
          type="button"
          onClick={onClose}
          aria-label="关闭提示"
          className="p-1 rounded-md text-current/60 hover:text-current hover:bg-black/5 transition-colors shrink-0"
        >
          <X className="w-3.5 h-3.5" />
        </button>
      )}
    </div>
  );
}

/** 统一极简居中模态框外壳，支持 Esc 关闭与遮罩点击关闭。 */
export function AdminModal({
  open,
  onClose,
  maxWidth = 'max-w-md',
  children,
}: {
  open: boolean;
  onClose: () => void;
  maxWidth?: string;
  children: ReactNode;
}) {
  useEffect(() => {
    if (!open) return;
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === 'Escape') onClose();
    };
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, [open, onClose]);

  if (!open) return null;
  return (
    <div
      className="fixed inset-0 z-50 bg-zinc-950/35 backdrop-blur-[2px] flex items-center justify-center p-4"
      onClick={onClose}
    >
      <div
        className={`w-full ${maxWidth} rounded-xl border border-zinc-200 bg-white shadow-xl overflow-hidden`}
        onClick={(e) => e.stopPropagation()}
      >
        {children}
      </div>
    </div>
  );
}

export interface AdminSelectOption {
  value: string;
  label: string;
}

const ADMIN_SELECT_SIZE_CLASSES = {
  sm: 'h-7 px-2 text-xs',
  md: 'h-8 px-2.5 text-xs',
  lg: 'h-9 px-3 text-[13px]',
} as const;

/** 管理后台轻量定制下拉选择器（无原生 <select> 双箭头兼容问题，Portal 弹出防表格裁切）。 */
export function AdminSelect({
  value,
  options,
  onChange,
  size = 'lg',
  variant = 'default',
  className = '',
  disabled = false,
  ariaLabel,
}: {
  value: string;
  options: readonly AdminSelectOption[];
  onChange: (value: string) => void;
  size?: 'sm' | 'md' | 'lg';
  variant?: 'default' | 'embedded';
  className?: string;
  disabled?: boolean;
  ariaLabel?: string;
}) {
  const [open, setOpen] = useState(false);
  const [pos, setPos] = useState<{ top: number; left: number; minWidth: number } | null>(null);
  const triggerRef = useRef<HTMLButtonElement>(null);
  const menuRef = useRef<HTMLDivElement>(null);

  const selected = options.find((opt) => opt.value === value) ?? options[0];

  useEffect(() => {
    if (!open) return;
    const syncPosition = () => {
      const rect = triggerRef.current?.getBoundingClientRect();
      if (!rect) return;
      const estimatedHeight = Math.min(options.length * 32 + 12, 240);
      const openUp = rect.bottom + estimatedHeight > window.innerHeight - 12 && rect.top > estimatedHeight;
      setPos({
        top: openUp ? Math.max(8, rect.top - estimatedHeight - 4) : rect.bottom + 4,
        left: Math.max(8, Math.min(rect.left, window.innerWidth - Math.max(rect.width, 136) - 8)),
        minWidth: Math.max(rect.width, 128),
      });
    };
    const onPointerDown = (event: MouseEvent) => {
      const target = event.target as Node;
      if (triggerRef.current?.contains(target) || menuRef.current?.contains(target)) return;
      setOpen(false);
    };
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === 'Escape') setOpen(false);
    };
    syncPosition();
    document.addEventListener('mousedown', onPointerDown);
    window.addEventListener('keydown', onKeyDown);
    window.addEventListener('resize', syncPosition);
    window.addEventListener('scroll', syncPosition, true);
    return () => {
      document.removeEventListener('mousedown', onPointerDown);
      window.removeEventListener('keydown', onKeyDown);
      window.removeEventListener('resize', syncPosition);
      window.removeEventListener('scroll', syncPosition, true);
    };
  }, [open, options.length]);

  return (
    <>
      <button
        ref={triggerRef}
        type="button"
        role="combobox"
        aria-expanded={open}
        aria-label={ariaLabel}
        disabled={disabled}
        onClick={() => setOpen((prev) => !prev)}
        className={
          variant === 'embedded'
            ? `inline-flex items-center justify-between gap-1.5 h-full px-2.5 bg-transparent text-xs text-zinc-900 focus:outline-none disabled:opacity-50 whitespace-nowrap ${className}`
            : `inline-flex items-center justify-between gap-1.5 rounded-md border border-zinc-200 bg-white text-zinc-900 shadow-2xs transition hover:border-zinc-300 focus:outline-none focus:border-zinc-400 focus:ring-2 focus:ring-zinc-900/10 disabled:opacity-50 whitespace-nowrap ${ADMIN_SELECT_SIZE_CLASSES[size]} ${className}`
        }
      >
        <span className="truncate">{selected?.label ?? value}</span>
        <ChevronDown className={`w-3.5 h-3.5 text-zinc-500 shrink-0 transition-transform ${open ? 'rotate-180' : ''}`} />
      </button>
      {open &&
        pos &&
        typeof document !== 'undefined' &&
        createPortal(
          <div
            ref={menuRef}
            role="listbox"
            style={{ top: pos.top, left: pos.left, minWidth: pos.minWidth }}
            className="fixed z-[80] max-h-60 overflow-y-auto rounded-lg border border-zinc-200 bg-white p-1 shadow-lg"
          >
            {options.map((opt) => {
              const active = opt.value === value;
              return (
                <button
                  key={opt.value}
                  type="button"
                  role="option"
                  aria-selected={active}
                  onClick={() => {
                    onChange(opt.value);
                    setOpen(false);
                  }}
                  className={`w-full flex items-center justify-between gap-2 rounded-md px-2.5 py-1.5 text-left text-xs transition-colors ${
                    active ? 'bg-zinc-100 font-medium text-zinc-950' : 'text-zinc-700 hover:bg-zinc-50 hover:text-zinc-950'
                  }`}
                >
                  <span className="truncate">{opt.label}</span>
                  {active && <Check className="w-3.5 h-3.5 text-zinc-900 shrink-0" />}
                </button>
              );
            })}
          </div>,
          document.body,
        )}
    </>
  );
}
