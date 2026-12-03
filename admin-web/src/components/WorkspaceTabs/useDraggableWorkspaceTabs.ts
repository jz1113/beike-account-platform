import {
  type Dispatch,
  type PointerEvent as ReactPointerEvent,
  type SetStateAction,
  useEffect,
  useLayoutEffect,
  useRef,
  useState,
} from 'react';

export interface DragTabSlot {
  id: string;
  offsetLeft: number;
  width: number;
}

/** 将指定拖拽标签移动到目标标签所在位置，保持其余标签相对顺序不变。 */
export function reorderWorkspaceTabs<T extends { id: string }>(
  list: readonly T[],
  draggedId: string,
  targetId: string,
): T[] {
  if (!draggedId || !targetId || draggedId === targetId) return list as T[];
  const fromIdx = list.findIndex((item) => item.id === draggedId);
  const toIdx = list.findIndex((item) => item.id === targetId);
  if (fromIdx < 0 || toIdx < 0 || fromIdx === toIdx) return list as T[];
  const next = [...list];
  const [moved] = next.splice(fromIdx, 1);
  next.splice(toIdx, 0, moved);
  return next;
}

/** 将拖拽水平偏移约束在标签轨道合法边界内，避免滑出顶栏左右限制区。 */
export function clampDragOffsetX(
  rawDx: number,
  baseOffsetLeft: number,
  tabWidth: number,
  minLeft: number,
  maxRight: number,
): number {
  const minDx = minLeft - baseOffsetLeft;
  const maxDx = maxRight - (baseOffsetLeft + tabWidth);
  if (minDx > maxDx) return 0;
  return Math.min(maxDx, Math.max(minDx, rawDx));
}

/** 对齐 Chromium TabStrip 判定：拖过相邻标签几何中线 50% 触发换位（与抓取点无关）。 */
export function computeDragSwapTarget(
  slots: ReadonlyArray<DragTabSlot>,
  draggedId: string,
  visualLeft: number,
  visualRight: number,
): string | null {
  const draggedIdx = slots.findIndex((item) => item.id === draggedId);
  if (draggedIdx < 0) return null;

  let forwardTarget: string | null = null;
  for (let i = draggedIdx + 1; i < slots.length; i += 1) {
    const candidate = slots[i];
    if (visualRight > candidate.offsetLeft + candidate.width * 0.5) {
      forwardTarget = candidate.id;
    } else {
      break;
    }
  }
  if (forwardTarget) return forwardTarget;

  let backwardTarget: string | null = null;
  for (let i = draggedIdx - 1; i >= 0; i -= 1) {
    const candidate = slots[i];
    if (visualLeft < candidate.offsetLeft + candidate.width * 0.5) {
      backwardTarget = candidate.id;
    } else {
      break;
    }
  }
  return backwardTarget;
}

const DRAG_ACTIVATION_PX = 4;
const FLIP_TRANSITION = 'transform 200ms cubic-bezier(0.2, 0, 0, 1)';
const SETTLE_TRANSITION = 'transform 160ms cubic-bezier(0.2, 0, 0, 1)';

function findTabElement(
  container: HTMLElement | null,
  tabId: string,
): HTMLElement | null {
  if (!container) return null;
  const nodes = container.querySelectorAll<HTMLElement>(
    '[data-workspace-tab-id]',
  );
  for (const node of nodes) {
    if (node.dataset.workspaceTabId === tabId) return node;
  }
  return null;
}

function clearInlineTransforms(container: HTMLElement | null): void {
  if (!container) return;
  const nodes = container.querySelectorAll<HTMLElement>(
    '[data-workspace-tab-id]',
  );
  for (const node of nodes) {
    node.style.transition = '';
    node.style.transform = '';
  }
}

/** 提供与 Chrome 一致的 1:1 跟手拖拽、FLIP 邻位滑动让位及松手吸附动效。 */
export function useDraggableWorkspaceTabs<T extends { id: string }>(
  tabs: readonly T[],
  setTabs: Dispatch<SetStateAction<T[]>>,
) {
  const scrollRef = useRef<HTMLDivElement | null>(null);
  const tabsRef = useRef<readonly T[]>(tabs);
  tabsRef.current = tabs;

  const [draggingId, setDraggingId] = useState<string | null>(null);
  const [settlingId, setSettlingId] = useState<string | null>(null);
  const suppressClickRef = useRef(false);
  const cleanupRef = useRef<(() => void) | null>(null);
  const settleTimerRef = useRef<number | null>(null);
  const activeDragRef = useRef<{
    tabId: string;
    startX: number;
    anchorClientX: number;
    currentDx: number;
    activated: boolean;
  } | null>(null);
  const pendingFlipRef = useRef<{
    draggedId: string;
    prevDraggedOffsetLeft: number;
    prevLefts: Map<string, number>;
  } | null>(null);

  useEffect(
    () => () => {
      cleanupRef.current?.();
      if (settleTimerRef.current !== null) {
        window.clearTimeout(settleTimerRef.current);
      }
    },
    [],
  );

  useLayoutEffect(() => {
    const pending = pendingFlipRef.current;
    if (!pending) return;
    pendingFlipRef.current = null;

    const container = scrollRef.current;
    if (!container) return;

    const drag = activeDragRef.current;
    const nodes = Array.from(
      container.querySelectorAll<HTMLElement>('[data-workspace-tab-id]'),
    );
    const animatedPeers: { node: HTMLElement; invertX: number }[] = [];

    for (const node of nodes) {
      const id = node.dataset.workspaceTabId;
      if (!id) continue;

      if (id === pending.draggedId && drag && drag.activated) {
        const deltaLayout = node.offsetLeft - pending.prevDraggedOffsetLeft;
        drag.anchorClientX += deltaLayout;
        const nextDx = drag.currentDx - deltaLayout;
        drag.currentDx = nextDx;
        node.style.transition = 'none';
        node.style.transform = `translate3d(${nextDx}px, 0, 0)`;
        continue;
      }

      const prevLeft = pending.prevLefts.get(id);
      if (prevLeft === undefined) continue;
      node.style.transition = 'none';
      node.style.transform = '';
      const newLeft = node.getBoundingClientRect().left;
      const invertX = prevLeft - newLeft;
      if (Math.abs(invertX) > 0.5) {
        animatedPeers.push({ node, invertX });
      }
    }

    if (animatedPeers.length > 0) {
      for (const { node, invertX } of animatedPeers) {
        node.style.transform = `translate3d(${invertX}px, 0, 0)`;
      }
      void container.offsetWidth;
      for (const { node } of animatedPeers) {
        node.style.transition = FLIP_TRANSITION;
        node.style.transform = 'translate3d(0px, 0, 0)';
      }
    }
  }, [tabs]);

  const handleTabPointerDown = (
    tabId: string,
    event: ReactPointerEvent<HTMLDivElement>,
  ) => {
    if (event.button !== 0 || tabsRef.current.length <= 1) return;
    const track = scrollRef.current;
    if (
      event.pointerType === 'touch' &&
      track &&
      track.scrollWidth > track.clientWidth
    )
      return;
    const target = event.target as HTMLElement | null;
    if (target?.closest('[data-tab-close="true"]')) return;

    cleanupRef.current?.();
    cleanupRef.current = null;
    if (settleTimerRef.current !== null) {
      window.clearTimeout(settleTimerRef.current);
      settleTimerRef.current = null;
      setSettlingId(null);
      clearInlineTransforms(scrollRef.current);
    }

    activeDragRef.current = {
      tabId,
      startX: event.clientX,
      anchorClientX: event.clientX,
      currentDx: 0,
      activated: false,
    };

    const onPointerMove = (moveEvent: PointerEvent) => {
      const drag = activeDragRef.current;
      if (!drag) return;

      if (!drag.activated) {
        if (Math.abs(moveEvent.clientX - drag.startX) < DRAG_ACTIVATION_PX)
          return;
        drag.activated = true;
        suppressClickRef.current = true;
        setDraggingId(tabId);
      }

      const container = scrollRef.current;
      if (!container) return;

      const nodes = Array.from(
        container.querySelectorAll<HTMLElement>('[data-workspace-tab-id]'),
      );
      const slots: DragTabSlot[] = [];
      let draggedEl: HTMLElement | null = null;
      for (const node of nodes) {
        const id = node.dataset.workspaceTabId;
        if (!id || node.offsetWidth === 0) continue;
        slots.push({
          id,
          offsetLeft: node.offsetLeft,
          width: node.offsetWidth,
        });
        if (id === tabId) draggedEl = node;
      }
      if (!draggedEl || slots.length <= 1) return;

      const minLeft = slots[0].offsetLeft;
      const lastSlot = slots[slots.length - 1];
      const maxRight = lastSlot.offsetLeft + lastSlot.width;
      const baseLeft = draggedEl.offsetLeft;
      const tabWidth = draggedEl.offsetWidth;
      const clampedDx = clampDragOffsetX(
        moveEvent.clientX - drag.anchorClientX,
        baseLeft,
        tabWidth,
        minLeft,
        maxRight,
      );

      drag.currentDx = clampedDx;
      draggedEl.style.transition = 'none';
      draggedEl.style.transform = `translate3d(${clampedDx}px, 0, 0)`;

      const visualLeft = baseLeft + clampedDx;
      const swapTargetId = computeDragSwapTarget(
        slots,
        tabId,
        visualLeft,
        visualLeft + tabWidth,
      );
      if (swapTargetId) {
        const reordered = reorderWorkspaceTabs(
          tabsRef.current,
          tabId,
          swapTargetId,
        );
        if (reordered !== tabsRef.current) {
          const prevLefts = new Map<string, number>();
          for (const node of nodes) {
            const id = node.dataset.workspaceTabId;
            if (id) prevLefts.set(id, node.getBoundingClientRect().left);
          }
          pendingFlipRef.current = {
            draggedId: tabId,
            prevDraggedOffsetLeft: baseLeft,
            prevLefts,
          };
          tabsRef.current = reordered;
          setTabs(reordered);
        }
      }
    };

    const finishDrag = () => {
      cleanupRef.current?.();
      cleanupRef.current = null;
      const drag = activeDragRef.current;
      activeDragRef.current = null;

      if (drag?.activated) {
        const container = scrollRef.current;
        const draggedEl = findTabElement(container, drag.tabId);
        setDraggingId(null);

        if (draggedEl && Math.abs(drag.currentDx) > 0.5) {
          setSettlingId(drag.tabId);
          draggedEl.style.transition = SETTLE_TRANSITION;
          void draggedEl.offsetWidth;
          draggedEl.style.transform = 'translate3d(0px, 0, 0)';
          settleTimerRef.current = window.setTimeout(() => {
            settleTimerRef.current = null;
            setSettlingId(null);
            clearInlineTransforms(scrollRef.current);
          }, 175);
        } else {
          clearInlineTransforms(container);
        }

        window.setTimeout(() => {
          suppressClickRef.current = false;
        }, 0);
      }
    };

    window.addEventListener('pointermove', onPointerMove);
    window.addEventListener('pointerup', finishDrag);
    window.addEventListener('pointercancel', finishDrag);
    cleanupRef.current = () => {
      window.removeEventListener('pointermove', onPointerMove);
      window.removeEventListener('pointerup', finishDrag);
      window.removeEventListener('pointercancel', finishDrag);
    };
  };

  const consumeSuppressedClick = () => {
    if (!suppressClickRef.current) return false;
    suppressClickRef.current = false;
    return true;
  };

  return {
    scrollRef,
    draggingId,
    settlingId,
    handleTabPointerDown,
    consumeSuppressedClick,
  };
}
