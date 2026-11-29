import { createPortal } from 'react-dom';
import { proxyMediaUrl } from '@client/shared/api/apiClient';

export interface PromptPillHoverPreviewState {
  url: string;
  kind: 'image' | 'video';
  label: string;
  left: number;
  top: number;
}

export function PromptPillHoverPreview({
  preview,
}: {
  preview: PromptPillHoverPreviewState | null;
}) {
  if (!preview || typeof document === 'undefined') return null;

  return createPortal(
    <div
      data-mention-pill-hover-preview="true"
      style={{
        left: preview.left,
        top: preview.top,
        transform: 'translate(-50%, -100%)',
      }}
      className="pointer-events-none fixed z-[10020] overflow-hidden rounded-[12px] border border-white/12 bg-zinc-950 shadow-[0_12px_32px_rgba(0,0,0,0.55)]"
    >
      <div className="relative h-[108px] min-w-[80px] max-w-[192px] overflow-hidden">
        {preview.kind === 'video' ? (
          <video
            src={proxyMediaUrl(preview.url, { asVideo: true })}
            muted
            autoPlay
            loop
            playsInline
            preload="metadata"
            className="block h-[108px] w-auto object-cover"
          />
        ) : (
          <img
            src={proxyMediaUrl(preview.url, { thumb: true, width: 240 })}
            alt=""
            className="block h-[108px] w-auto object-cover"
          />
        )}
        {preview.label && (
          <div className="pointer-events-none absolute inset-x-0 bottom-0 bg-gradient-to-t from-black/85 via-black/45 to-transparent px-2 pb-1 pt-3">
            <div className="truncate text-[11px] font-medium leading-tight text-white">
              {preview.label}
            </div>
          </div>
        )}
      </div>
    </div>,
    document.body,
  );
}
