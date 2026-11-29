import { useI18n } from '@client/shared/i18n';
import { AlignLeft, X } from 'lucide-react';
import { dispatchHighlightRef } from '../../application/canvasHighlight';
import { canvasNodeTitle } from '../../application/canvasNodeTitle';
import type { CanvasNode } from '../../model/types';

interface CanvasTextReferenceTileProps {
  source: CanvasNode;
  index: number;
  disabled?: boolean;
  onInsert?: (token: string) => void;
  onDisconnect?: (nodeId: string) => void;
}

export function CanvasTextReferenceTile({ source, index, disabled, onInsert, onDisconnect }: CanvasTextReferenceTileProps) {
  const { t } = useI18n();
  const label = t('canvasNodes.promptNode.textRef', { index });
  const title = canvasNodeTitle(source, t) || label;

  return (
    <div
      title={title}
      onMouseEnter={() => dispatchHighlightRef(source.id)}
      onMouseLeave={() => dispatchHighlightRef(null)}
      className="group relative flex size-11 shrink-0 items-center justify-center rounded-[12px] border border-slate-200 bg-slate-100 text-slate-600 dark:border-white/15 dark:bg-[#2a2a2e] dark:text-zinc-200"
    >
      <span aria-hidden={Boolean(onInsert)} className="pointer-events-none absolute left-1 top-1 z-10 flex h-4 min-w-4 items-center justify-center rounded-full bg-black/65 px-1 text-[10px] font-semibold leading-none text-white backdrop-blur-xs">
        {label}
      </span>
      {onInsert ? (
        <button
          type="button"
          disabled={disabled}
          onMouseDown={(event) => event.preventDefault()}
          aria-label={t('canvasNodes.promptNode.chooseText', { index })}
          onClick={() => onInsert(`@文本${index}`)}
          className="flex h-full w-full cursor-pointer items-center justify-center rounded-[9px]"
        >
          <AlignLeft size={15} aria-hidden="true" />
        </button>
      ) : <AlignLeft size={15} aria-hidden="true" />}
      {onDisconnect && (
        <button
          type="button"
          disabled={disabled}
          aria-label={t('canvasNodes.promptNode.disconnect', { name: title })}
          onClick={() => {
            dispatchHighlightRef(null);
            onDisconnect(source.id);
          }}
          className="absolute -right-1 -top-1 z-10 flex h-4 w-4 cursor-pointer items-center justify-center rounded-full bg-black/85 text-white opacity-0 focus-visible:opacity-100 group-hover:opacity-100"
        >
          <X size={10} />
        </button>
      )}
    </div>
  );
}
