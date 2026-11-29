import { useLayoutEffect, useRef, useState, type RefObject } from 'react';

const EDGE_PADDING = 16;
const PANEL_GAP = 8;
const PANEL_WIDTH = 480;
const PANEL_MAX_HEIGHT = 448;

interface PopoverLayout {
  isUp: boolean;
  left: number;
  width: number;
  maxHeight: number;
  top?: number;
  bottom?: number;
}

/** Keep parameter menus inside the visible workspace, with scrolling when neither side fits. */
export function usePromptBarPopoverLayout(
  isOpen: boolean,
  preferUp: boolean | 'below',
  anchorRef: RefObject<HTMLElement | null>,
  panelWidth = PANEL_WIDTH,
  panelMaxHeight = PANEL_MAX_HEIGHT,
  shrinkToContent = false,
  portal = false,
  {
    align = 'start',
    minimumAbove,
    offsetX = 0,
    gap = PANEL_GAP,
    verticalBoundarySelector,
  }: {
    align?: 'start' | 'center' | 'end';
    minimumAbove?: number;
    offsetX?: number;
    gap?: number;
    verticalBoundarySelector?: string;
  } = {},
) {
  const panelRef = useRef<HTMLDivElement>(null);
  const [layout, setLayout] = useState<PopoverLayout | null>(null);

  useLayoutEffect(() => {
    if (!isOpen) {
      setLayout(null);
      return;
    }
    const anchor = anchorRef.current;
    const panel = panelRef.current;
    if (!anchor || !panel) return;

    const viewport = window.visualViewport;
    const update = () => {
      const bounds = {
        left: viewport?.offsetLeft ?? 0,
        top: viewport?.offsetTop ?? 0,
        right: (viewport?.offsetLeft ?? 0) + (viewport?.width ?? window.innerWidth),
        bottom: (viewport?.offsetTop ?? 0) + (viewport?.height ?? window.innerHeight),
      };
      // Workspace containers also clip menus, especially beside the sidebar on narrow screens.
      for (let parent = portal ? null : anchor.parentElement; parent; parent = parent.parentElement) {
        const style = getComputedStyle(parent);
        const rect = parent.getBoundingClientRect();
        if (/(auto|scroll|hidden|clip)/.test(style.overflowX)) {
          bounds.left = Math.max(bounds.left, rect.left + parent.clientLeft);
          bounds.right = Math.min(bounds.right, rect.left + parent.clientLeft + parent.clientWidth);
        }
        if (/(auto|scroll|hidden|clip)/.test(style.overflowY)) {
          bounds.top = Math.max(bounds.top, rect.top + parent.clientTop);
          bounds.bottom = Math.min(bounds.bottom, rect.top + parent.clientTop + parent.clientHeight);
        }
      }

      const rect = anchor.getBoundingClientRect();
      const boundaryEl = verticalBoundarySelector ? anchor.closest(verticalBoundarySelector) : null;
      const boundaryRect = boundaryEl?.getBoundingClientRect();
      const available = Math.max(0, bounds.right - bounds.left - EDGE_PADDING * 2);
      let width = Math.min(panelWidth, available);
      if (shrinkToContent) {
        const previousWidth = panel.style.width;
        panel.style.width = 'max-content';
        const natural = Math.ceil(panel.getBoundingClientRect().width);
        panel.style.width = previousWidth;
        if (natural > 0) width = Math.min(width, natural);
      }
      const anchorTop = boundaryRect && preferUp === true ? boundaryRect.top : rect.top;
      const anchorBottom = boundaryRect && preferUp !== true ? boundaryRect.bottom : rect.bottom;
      const above = Math.max(0, anchorTop - bounds.top - EDGE_PADDING - gap);
      const below = Math.max(0, bounds.bottom - anchorBottom - EDGE_PADDING - gap);
      const desiredHeight = Math.min(panelMaxHeight, panel.scrollHeight + panel.offsetHeight - panel.clientHeight);
      // A requested dropdown can scroll below its trigger if at least a few rows fit.
      const requiredBelow = preferUp === 'below' ? Math.min(120, desiredHeight) : desiredHeight;
      const isUp = preferUp === true
        ? above >= Math.min(desiredHeight, minimumAbove ?? desiredHeight) || above >= below
        : below < requiredBelow && above > below;
      const edgeTop = isUp && boundaryRect ? boundaryRect.top : rect.top;
      const edgeBottom = !isUp && boundaryRect ? boundaryRect.bottom : rect.bottom;
      let alignedLeft = rect.left;
      if (align === 'center') alignedLeft += (rect.width - width) / 2;
      if (align === 'end') alignedLeft = rect.right - width;
      const left = Math.max(bounds.left + EDGE_PADDING, Math.min(alignedLeft + offsetX, bounds.right - EDGE_PADDING - width));
      const next = {
        isUp,
        width,
        left: left - (portal ? 0 : rect.left),
        top: portal && !isUp ? edgeBottom + gap : undefined,
        bottom: portal && isUp ? window.innerHeight - edgeTop + gap : undefined,
        maxHeight: Math.min(panelMaxHeight, isUp ? above : below),
      };
      setLayout(previous => previous && Object.keys(next).every(key => previous[key as keyof PopoverLayout] === next[key as keyof PopoverLayout]) ? previous : next);
    };

    update();
    const boundaryTarget = verticalBoundarySelector ? anchor.closest(verticalBoundarySelector) : null;
    const rafId = requestAnimationFrame(update);
    const settleTimer = window.setTimeout(update, 220);
    const observer = new ResizeObserver(update);
    observer.observe(anchor);
    observer.observe(panel);
    if (boundaryTarget) observer.observe(boundaryTarget);
    window.addEventListener('resize', update);
    window.addEventListener('scroll', update, true);
    viewport?.addEventListener('resize', update);
    viewport?.addEventListener('scroll', update);
    return () => {
      cancelAnimationFrame(rafId);
      clearTimeout(settleTimer);
      observer.disconnect();
      window.removeEventListener('resize', update);
      window.removeEventListener('scroll', update, true);
      viewport?.removeEventListener('resize', update);
      viewport?.removeEventListener('scroll', update);
    };
  }, [isOpen, preferUp, anchorRef, panelWidth, panelMaxHeight, shrinkToContent, portal, align, minimumAbove, offsetX, gap, verticalBoundarySelector]);

  return {
    panelRef,
    opensUp: layout?.isUp ?? (preferUp === true),
    panelStyle: layout ? { left: layout.left, width: layout.width, maxHeight: layout.maxHeight, ...(portal ? { top: layout.top, bottom: layout.bottom } : {}) } : undefined,
  };
}
