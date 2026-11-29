import type { ReactNode } from 'react';
import { Scan } from 'lucide-react';

export function CanvasGenerationField({ label, children }: { label: string; children: ReactNode }) {
  return (
    <fieldset className="m-0 grid min-w-0 gap-1.5 border-0 p-0">
      <legend className="mb-1.5 text-xs font-semibold text-zinc-800 dark:text-zinc-100">{label}</legend>
      {children}
    </fieldset>
  );
}

export function CanvasGenerationChoice({ children, selected, disabled, onClick, title, tile = false }: {
  children: ReactNode;
  selected: boolean;
  disabled?: boolean;
  onClick: () => void;
  title?: string;
  tile?: boolean;
}) {
  return (
    <button
      type="button"
      aria-pressed={selected}
      disabled={disabled}
      title={title}
      onClick={onClick}
      className={`flex min-w-0 items-center justify-center rounded-lg border border-zinc-200 bg-white px-1.5 text-center text-xs font-medium text-zinc-700 hover:bg-zinc-100 focus-visible:outline-2 focus-visible:outline-zinc-500 disabled:opacity-45 aria-pressed:border-slate-300 aria-pressed:font-semibold aria-pressed:text-slate-950 dark:border-white/10 dark:bg-white/[0.03] dark:text-zinc-200 dark:hover:bg-white/10 dark:aria-pressed:border-white/25 dark:aria-pressed:bg-white/20 dark:aria-pressed:text-white ${tile ? 'min-h-12 flex-col gap-1.5' : 'min-h-8 py-1'}`}
    >
      {children}
    </button>
  );
}

export function CanvasRatioIcon({ ratio, size = 14 }: { ratio: string; size?: number }) {
  const [width, height] = ratio.split(':').map(Number);
  if (!(width > 0 && height > 0)) return <Scan aria-hidden="true" size={size} className="shrink-0" />;
  return (
    <span aria-hidden="true" className="inline-flex shrink-0 items-center justify-center" style={{ width: size, height: size }}>
      <span className="box-border rounded-[2px] border border-current"
        style={{ width: (size * width) / Math.max(width, height), height: (size * height) / Math.max(width, height) }} />
    </span>
  );
}

export function CanvasGenerationCount({ label, count, itemLabel, onChange, fixed = false }: {
  label: string;
  count: number;
  fixed?: boolean;
  itemLabel: (count: number) => string;
  onChange: (count: number) => void;
}) {
  const options = fixed ? [1] : [1, 2, 4];
  // Older nodes may already have a batch of nine saved.
  if (!options.includes(count)) options.push(count);
  return (
    <CanvasGenerationField label={label}>
      <div className="grid grid-cols-3 gap-1.5">
        {options.map(value => (
          <CanvasGenerationChoice key={value} selected={value === count} disabled={fixed} onClick={() => onChange(value)}>
            {itemLabel(value)}
          </CanvasGenerationChoice>
        ))}
      </div>
    </CanvasGenerationField>
  );
}
