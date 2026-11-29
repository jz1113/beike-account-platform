import { useEffect, useLayoutEffect, useRef, useState } from 'react';
import type { CSSProperties } from 'react';
import { Video } from 'lucide-react';
import { proxyMediaUrl } from '@client/shared/api/apiClient';
import { useI18n } from '@client/shared/i18n';
import { createStudioVideoPosterQueue } from '../../application/studioVideoPosters';
import { useCanvasImagePreview } from '../../hooks/useCanvasImagePreview';
import './canvasDrawingResultFan.css';

const videoPosters = createStudioVideoPosterQueue();

function CanvasImageResultThumbnail({ source }: { source: string }) {
  const { preview, ready } = useCanvasImagePreview(source);
  if (!ready) return null;
  const original = proxyMediaUrl(source, { thumb: true, width: 280 });
  return <img src={preview?.url || original} alt="" draggable={false} decoding="async" loading="lazy"
    onError={event => {
      if (preview && event.currentTarget.getAttribute('src') !== original) event.currentTarget.src = original;
    }} />;
}

function CanvasVideoResultPoster({ source }: { source: string }) {
  const placeholder = useRef<HTMLSpanElement>(null);
  const [poster, setPoster] = useState<{ source: string; url: string }>();
  useEffect(() => {
    const element = placeholder.current;
    if (!element) return;
    const controller = new AbortController();
    const request = () => {
      void videoPosters.request(source, controller.signal).then(url => {
        if (!controller.signal.aborted) setPoster({ source, url });
      }, () => {});
    };
    const observer = new IntersectionObserver(([entry]) => {
      if (!entry?.isIntersecting) return;
      observer.disconnect();
      request();
    });
    observer.observe(element);
    return () => {
      observer.disconnect();
      controller.abort();
    };
  }, [source]);
  return <span ref={placeholder} className="canvas-drawing-result-poster">
    {poster?.source === source
      ? <img src={poster.url} alt="" draggable={false} decoding="async" />
      : <Video size={19} aria-hidden="true" />}
  </span>;
}

function resultCardArc(width: number, height: number, count: number) {
  const maxTilt = Math.min(16, 5500 / Math.max(width, height));
  const maxDrop = Math.min(108, height * .25);
  let previousEdge = 0;
  let paddingY = 0;
  let minPaddingTop = 0;
  const cards = Array.from({ length: count }, (_, index) => {
    const progress = index / Math.max(2, count - 1);
    const tilt = maxTilt * (.12 + .88 * progress);
    const radians = tilt * Math.PI / 180;
    const drop = maxDrop * progress ** 2;
    const edge = Math.max(0, (width * Math.cos(radians) + height * Math.sin(radians) - width) / 2);
    const spacing = index ? previousEdge + edge : 0;
    previousEdge = edge;
    const verticalEdge = (height * Math.cos(radians) + width * Math.sin(radians) - height) / 2;
    paddingY = Math.max(paddingY, verticalEdge);
    minPaddingTop = Math.max(minPaddingTop, verticalEdge - drop);
    return { drop, tilt, edge, spacing };
  });
  return {
    cards,
    paddingStart: Math.ceil((cards[0]?.edge ?? 0) + 9),
    paddingEnd: Math.ceil((cards.at(-1)?.edge ?? 0) + 9),
    paddingY: Math.ceil(paddingY + 12),
    minPaddingTop: Math.ceil(minPaddingTop),
  };
}

function resultFanRoom(anchor: HTMLElement, viewport: Element) {
  const bounds = viewport.getBoundingClientRect();
  const preview = anchor.getBoundingClientRect();
  const scale = preview.width / anchor.offsetWidth;
  if (bounds.width <= 16 || bounds.height <= 16 || !Number.isFinite(scale) || scale <= 0) return;

  const left = bounds.left + 8;
  const right = bounds.right - 8;
  const top = bounds.top + 8;
  const bottom = bounds.bottom - 8;
  const gap = 18 * scale;
  return {
    preview, scale, left, right, top, bottom, gap,
    roomRight: clamp(right - preview.right - gap, 0, right - left),
    roomLeft: clamp(preview.left - gap - left, 0, right - left),
    roomAbove: clamp(preview.top - gap - top, 0, bottom - top),
    roomBelow: clamp(bottom - preview.bottom - gap, 0, bottom - top),
  };
}

function positionResultFan(
  element: HTMLDivElement, room: NonNullable<ReturnType<typeof resultFanRoom>>,
  { paddingY, paddingStart, paddingEnd, minPaddingTop }: Pick<ReturnType<typeof resultCardArc>, 'paddingY' | 'paddingStart' | 'paddingEnd' | 'minPaddingTop'>,
) {
  const { preview, scale, left, right, top, bottom, gap, roomRight, roomLeft, roomAbove, roomBelow } = room;
  const side = element.dataset.fanSide;
  const roomBeside = side === 'left' ? roomLeft : side === 'right' ? roomRight : Math.max(roomRight, roomLeft);
  const roomVertical = Math.max(roomAbove, roomBelow);
  const firstCardWidth = preview.width + (paddingStart + paddingEnd) * scale;
  const firstCardHeight = preview.height + paddingY * 2 * scale;
  const beside = Boolean(side) || roomBeside >= firstCardWidth || (
    roomVertical < firstCardHeight && roomBeside / firstCardWidth >= roomVertical / firstCardHeight
  );
  // At high zoom the preview may cover the viewport. Keep a usable scroller in view.
  const floating = !side && Math.max(roomBeside, roomVertical) < 64;
  // Let the shadow margin shrink at the viewport edge while retaining the space occupied by tilted cards.
  const topPadding = beside && !floating ? clamp((preview.top - top) / scale, minPaddingTop, paddingY) : paddingY;
  element.style.paddingBlockStart = topPadding + 'px';
  element.style.maxWidth = ((beside && !floating ? roomBeside : right - left) / scale) + 'px';
  const maxHeight = floating ? (bottom - top) / 2 : beside ? bottom - top : roomVertical;
  element.style.maxHeight = maxHeight / scale + 'px';

  const width = element.offsetWidth * scale;
  const height = element.offsetHeight * scale;
  const onLeft = side === 'left' || (!side && beside && !floating && roomRight < roomLeft && roomRight < width);
  const above = roomAbove >= roomBelow;
  const wasOnLeft = element.hasAttribute('data-fan-left');
  element.toggleAttribute('data-fan-left', onLeft);
  if (onLeft !== wasOnLeft) element.scrollLeft = 0;

  const x = floating ? right - width : beside
    ? onLeft ? preview.left - gap - width : preview.right + gap
    : preview.left - paddingStart * scale;
  const y = floating ? top : beside
    ? preview.top - topPadding * scale
    : above ? preview.top - gap - height : preview.bottom + gap;
  element.style.left = (clamp(x, left, right - width) - preview.left) / scale + 'px';
  element.style.top = (clamp(y, top, bottom - height) - preview.top) / scale + 'px';
  element.toggleAttribute('data-scrollable', element.scrollWidth > element.clientWidth || element.scrollHeight > element.clientHeight);
}

function clamp(value: number, min: number, max: number) {
  return Math.max(min, Math.min(value, max));
}

export function CanvasDrawingResultFan({ runs, activeIndex, activeVideoUrl, isVideo, width, height, onSelect }: {
  runs: { id: string; index: number; url: string }[];
  activeIndex: number;
  activeVideoUrl?: string;
  isVideo: boolean;
  width: number;
  height: number;
  onSelect: (index: number) => void;
}) {
  const { t } = useI18n();
  const group = useRef<HTMLDivElement>(null);
  const focusSlot = useRef<number | null>(null);
  const [split, setSplit] = useState(false);
  const versions = runs.map((run, index) => ({ ...run, number: index + 1 }))
    .filter(run => !isVideo || run.index !== activeIndex || run.url !== activeVideoUrl);
  const half = Math.floor(versions.length / 2);
  const wings = split
    ? [
      { side: 'left', runs: versions.slice(0, half).reverse(), slot: 0 },
      { side: 'right', runs: versions.slice(half), slot: half },
    ]
    : [{ side: undefined, runs: versions, slot: 0 }];
  const balancedArc = resultCardArc(width, height, versions.length - half);
  const arc = split ? balancedArc : resultCardArc(width, height, versions.length);
  const minWingWidth = width + balancedArc.paddingStart + balancedArc.paddingEnd;
  const { paddingY, paddingStart, paddingEnd, minPaddingTop } = arc;

  useLayoutEffect(() => {
    const element = group.current;
    const anchor = element?.parentElement;
    const viewport = anchor?.closest('[data-testid="canvas-viewport"]');
    if (!element || !anchor || !viewport) return;
    const scrollers = element.querySelectorAll<HTMLDivElement>('.canvas-drawing-result-fan');
    const position = () => {
      const room = resultFanRoom(anchor, viewport);
      if (!room) return;
      const canSplit = isVideo && versions.length > 1 &&
        Math.min(room.roomLeft, room.roomRight) >= minWingWidth * room.scale;
      if (canSplit !== split) setSplit(canSplit);
      for (const scroller of scrollers) {
        positionResultFan(scroller, room, { paddingY, paddingStart, paddingEnd, minPaddingTop });
      }
    };
    const scroll = (event: WheelEvent) => {
      const scroller = event.target instanceof Element
        ? event.target.closest<HTMLDivElement>('.canvas-drawing-result-fan') : null;
      if (!scroller?.hasAttribute('data-scrollable') || event.ctrlKey || event.metaKey) return;
      event.stopPropagation();
      if (scroller.scrollHeight > scroller.clientHeight || event.deltaX || event.shiftKey || !event.deltaY) return;
      event.preventDefault();
      const unit = event.deltaMode === 1 ? 16 : event.deltaMode === 2 ? scroller.clientWidth : 1;
      scroller.scrollLeft += event.deltaY * unit * (scroller.hasAttribute('data-fan-left') ? -1 : 1);
    };

    position();
    element.addEventListener('wheel', scroll, { passive: false });
    const size = new ResizeObserver(position);
    for (const target of [viewport, anchor, ...scrollers]) size.observe(target);
    const transforms = new MutationObserver(position);
    const world = anchor.closest('[data-native-canvas-world]');
    const stage = anchor.closest('[data-canvas-node-id]');
    for (const target of [world, stage]) {
      if (target) transforms.observe(target, { attributes: true, attributeFilter: ['style'] });
    }
    return () => {
      element.removeEventListener('wheel', scroll);
      size.disconnect();
      transforms.disconnect();
    };
  }, [isVideo, split, width, height, versions.length, minWingWidth, paddingY, paddingStart, paddingEnd, minPaddingTop]);

  useLayoutEffect(() => {
    const element = group.current;
    if (!element) return;
    if (focusSlot.current !== null) {
      const buttons = element.querySelectorAll<HTMLButtonElement>('button');
      buttons[Math.min(focusSlot.current, buttons.length - 1)]?.focus();
      focusSlot.current = null;
    }
    const selected = element.querySelector<HTMLButtonElement>('[aria-pressed="true"]');
    const scroller = selected?.closest<HTMLDivElement>('.canvas-drawing-result-fan');
    if (selected && scroller && scroller.scrollWidth > scroller.clientWidth) {
      const bounds = scroller.getBoundingClientRect();
      const card = selected.getBoundingClientRect();
      const offset = card.right > bounds.right ? card.right - bounds.right : Math.min(0, card.left - bounds.left);
      if (bounds.width) scroller.scrollLeft += offset * scroller.offsetWidth / bounds.width;
    }
  }, [activeIndex, width, height, versions.length]);

  return (
    <div ref={group} role="group" aria-label={t('canvasNodes.drawing.resultVersions')}
      style={{ '--result-card-width': width + 'px', '--result-card-height': height + 'px' } as CSSProperties}
      className="canvas-drawing-result-group"
      onClick={event => event.stopPropagation()}
      onDoubleClick={event => event.stopPropagation()}
      onMouseDown={event => { if (event.button === 0) event.stopPropagation(); }}
    >
      {wings.map(wing => (
        <div key={wing.side ?? 'auto'} className="canvas-drawing-result-fan" data-fan-side={wing.side}
          style={{ paddingBlockEnd: paddingY, paddingInlineStart: paddingStart, paddingInlineEnd: paddingEnd }}
        >
          {wing.runs.map((run, index) => {
            const card = arc.cards[index];
            return (
              <button key={run.id + ':' + run.index} type="button"
                className="canvas-drawing-result-card"
                data-canvas-result-run={run.index}
                aria-label={t('canvasNodes.drawing.version', { number: run.number })}
                aria-pressed={isVideo ? undefined : run.index === activeIndex}
                style={{
                  marginBlockStart: card.drop,
                  '--result-tilt': card.tilt + 'deg',
                  marginInlineStart: card.spacing,
                } as CSSProperties}
                onClick={event => {
                  if (isVideo && event.detail === 0) focusSlot.current = wing.slot + index;
                  onSelect(run.index);
                }}
              >
                {isVideo ? <CanvasVideoResultPoster source={run.url} /> : <CanvasImageResultThumbnail source={run.url} />}
                <span aria-hidden="true" className="canvas-drawing-result-number">{String(run.number).padStart(2, '0')}</span>
              </button>
            );
          })}
        </div>
      ))}
    </div>
  );
}
