import { canvasStackLeaders, isCanvasNodeVisible, nodeBounds } from './canvasGraph';
import type { CanvasNode } from './types';

type Bounds = ReturnType<typeof nodeBounds>;

export function canvasEnclosingBounds(boxes: Bounds[]): Bounds | undefined {
  const first = boxes[0];
  if (!first) return undefined;
  let { x, y } = first;
  let right = first.x + first.width;
  let bottom = first.y + first.height;
  for (const box of boxes) {
    x = Math.min(x, box.x);
    y = Math.min(y, box.y);
    right = Math.max(right, box.x + box.width);
    bottom = Math.max(bottom, box.y + box.height);
  }
  return { x, y, width: right - x, height: bottom - y };
}

export const defaultCanvasGroupSwatch = '#85858b';

export function canvasGroupAccent(color: string | undefined) {
  return typeof color === 'string' && /^#(?:[\da-f]{3}|[\da-f]{6})$/i.test(color) ? color : undefined;
}

export function canvasGroupFrames(nodes: CanvasNode[]) {
  const groups = new Map<string, CanvasNode[]>();
  const leaders = canvasStackLeaders(nodes);
  for (const node of nodes) {
    if (!node.groupId || node.layerHidden) continue;
    const members = groups.get(node.groupId) ?? [];
    members.push(node);
    groups.set(node.groupId, members);
  }

  return [...groups].flatMap(([id, members]) => {
    const bounds = canvasEnclosingBounds(members.filter(isCanvasNodeVisible).map(nodeBounds));
    if (!bounds) return [];
    return [{
      id,
      count: members.length,
      nodeIds: members.map(node => node.id),
      folded: leaders.has(id),
      color: canvasGroupAccent(members.find(node => node.groupColor)?.groupColor),
      bounds: { x: bounds.x - 20, y: bounds.y - 56, width: bounds.width + 40, height: bounds.height + 76 },
    }];
  });
}

export type CanvasGroupFrame = ReturnType<typeof canvasGroupFrames>[number];
