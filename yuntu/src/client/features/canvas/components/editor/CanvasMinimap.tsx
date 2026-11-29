import { useI18n } from '@client/shared/i18n';
import { useEffect, useMemo, useRef, type PointerEvent } from 'react';
import { useAppTheme } from '@client/shared/hooks/useAppTheme';
import { canvasNavigationNodes } from "../../model/canvasGraph";
import type { CanvasNode } from '../../model/types';

const minimapWidth = 186;
const minimapHeight = 130;
const minimapPadding = 12;
const minimapFrameInset = 7;
export function CanvasMinimap({ nodes, pan, zoom, viewportSize, selectedNodeIds, onCenter }: {
  nodes: CanvasNode[];
  pan: { x: number; y: number };
  zoom: number;
  viewportSize: { width: number; height: number };
  selectedNodeIds: string[];
  onCenter: (x: number, y: number, zoomDelta?: number) => void;
}) {
  const { t } = useI18n();
  const { isDark } = useAppTheme();
  const mapRef = useRef<SVGSVGElement>(null);
  const visible = useMemo(() => canvasNavigationNodes(nodes), [nodes]);
  const projection = useMemo(() => {
    if (!visible.length) return null;
    const bounds = visible.map(item => item.bounds);
    const left = Math.min(...bounds.map(box => box.x));
    const top = Math.min(...bounds.map(box => box.y));
    const right = Math.max(...bounds.map(box => box.x + box.width));
    const bottom = Math.max(...bounds.map(box => box.y + box.height));
    const scale = Math.min(
      (minimapWidth - minimapPadding * 2) / (right - left),
      (minimapHeight - minimapPadding * 2) / (bottom - top),
    );
    return {
      scale,
      x: (minimapWidth - (right - left) * scale) / 2 - left * scale,
      y: (minimapHeight - (bottom - top) * scale) / 2 - top * scale,
    };
  }, [visible]);
  const viewport = { x: -pan.x / zoom, y: -pan.y / zoom,
    width: viewportSize.width / zoom, height: viewportSize.height / zoom };
  const contentInView = visible.some(({ bounds }) =>
    bounds.x < viewport.x + viewport.width && bounds.x + bounds.width > viewport.x &&
    bounds.y < viewport.y + viewport.height && bounds.y + bounds.height > viewport.y);
  const selected = new Set(selectedNodeIds);
  const viewFrame = projection && {
    left: Math.max(minimapFrameInset, viewport.x * projection.scale + projection.x),
    top: Math.max(minimapFrameInset, viewport.y * projection.scale + projection.y),
    right: Math.min(minimapWidth - minimapFrameInset, (viewport.x + viewport.width) * projection.scale + projection.x),
    bottom: Math.min(minimapHeight - minimapFrameInset, (viewport.y + viewport.height) * projection.scale + projection.y),
  };

  useEffect(() => {
    const map = mapRef.current;
    if (!map || !projection) return;
    const onWheel = (event: WheelEvent) => {
      event.preventDefault();
      const { left, top, width, height } = map.getBoundingClientRect();
      const x = ((event.clientX - left) * minimapWidth / width - projection.x) / projection.scale;
      const y = ((event.clientY - top) * minimapHeight / height - projection.y) / projection.scale;
      const units = event.deltaMode === 1 ? 16 : event.deltaMode === 2 ? height : 1;
      const delta = Math.max(-100, Math.min(100, event.deltaY * units));
      if (delta) onCenter(x, y, -delta * 0.0005);
    };
    map.addEventListener('wheel', onWheel, { passive: false });
    return () => map.removeEventListener('wheel', onWheel);
  }, [onCenter, projection]);

  const moveViewport = (event: PointerEvent<SVGSVGElement>) => {
    if (!projection) return;
    const rect = event.currentTarget.getBoundingClientRect();
    const x = (event.clientX - rect.left) * minimapWidth / rect.width;
    const y = (event.clientY - rect.top) * minimapHeight / rect.height;
    onCenter((x - projection.x) / projection.scale, (y - projection.y) / projection.scale);
  };

  return <aside aria-label={t('canvasNodes.editor.navigation')} className="canvas-fixed-ui absolute bottom-[52px] left-4 z-30 hidden overflow-hidden rounded-[10px] border border-zinc-200 bg-zinc-50 dark:border-white/[0.14] dark:bg-[#18181a] sm:[@media(min-height:600px)]:block">
    <svg ref={mapRef} role="img" aria-label={t('canvasFields.minimapHint')} width={minimapWidth} height={minimapHeight}
      viewBox={`0 0 ${minimapWidth} ${minimapHeight}`} className={projection ? 'block touch-none cursor-crosshair' : 'block'}
      onPointerDown={event => {
        if (!projection || !event.isPrimary || event.button !== 0) return;
        event.currentTarget.setPointerCapture(event.pointerId);
        const nodeId = (event.target as Element).getAttribute('data-minimap-node-id');
        const target = nodeId && visible.find(item => item.node.id === nodeId)?.bounds;
        if (target) onCenter(target.x + target.width / 2, target.y + target.height / 2);
        else moveViewport(event);
      }}
      onPointerMove={event => { if (event.currentTarget.hasPointerCapture(event.pointerId)) moveViewport(event); }}>
      {projection ? <>
        {visible.map(({ node, bounds }) => {
          const w = bounds.width * projection.scale;
          const h = bounds.height * projection.scale;
          return <rect key={node.id} data-minimap-node-id={node.id} x={bounds.x * projection.scale + projection.x - Math.max(0, 3 - w) / 2}
            y={bounds.y * projection.scale + projection.y - Math.max(0, 3 - h) / 2}
            width={Math.max(3, w)} height={Math.max(3, h)} rx={0.75}
            fill={selected.has(node.id) ? (isDark ? '#686871' : '#71717a')
              : node.type === 'frame' ? (isDark ? '#2d2d32' : '#e4e4e7') : (isDark ? '#3b3b43' : '#a1a1aa')} />;
        })}
        {contentInView && viewFrame && <rect pointerEvents="none"
          x={viewFrame.left} y={viewFrame.top}
          width={Math.max(0, viewFrame.right - viewFrame.left)}
          height={Math.max(0, viewFrame.bottom - viewFrame.top)}
          rx={12} fill="none" stroke={isDark ? '#74747b' : '#71717a'} strokeWidth={1.25} />}
      </> : <text x={minimapWidth / 2} y={minimapHeight / 2} textAnchor="middle" dominantBaseline="middle" fontSize={11} fill="currentColor" className="text-zinc-500 dark:text-zinc-400">{t('canvasNodes.localProject.empty')}</text>}
    </svg>
    {projection && !contentInView && <span className="pointer-events-none absolute inset-x-0 bottom-2 text-center text-[11px] text-zinc-600 dark:text-zinc-400">{t('canvasNodes.editor.outside')}</span>}
  </aside>;
}
