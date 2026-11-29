import { canvasFramePorts, canvasFrameRole, canvasVideoFrameNodes, getNodeInputPorts, getNodeOutputPorts, hasCanvasFramePorts, isCanvasNodeVisible, nodeBounds, type CanvasPortDefinition } from "../model/canvasGraph";
import type { CanvasNode, CanvasVideoFrameNodes } from "../model/types";

export type Point = { x: number; y: number };

const outputPort = { id: 'out', label: 'canvasNodes.ports.output', type: 'any', position: 'right' } as const;
const inputPort = { id: 'in', label: 'canvasNodes.ports.input', type: 'any', position: 'left' } as const;

export function portPoint(node: CanvasNode, port: CanvasPortDefinition, isInput: boolean): Point {
  const bounds = nodeBounds(node);
  const role = isInput && hasCanvasFramePorts(node) ? canvasFrameRole(port.id) : undefined;
  const offset = role ? bounds.height / 2 + (role === 'first' ? -1 : 1) * Math.max(38, bounds.height * 0.2)
    : isInput && node.studioSubType === 'motion-control' ? port.offsetY : undefined;
  return { x: isInput ? bounds.x : bounds.x + bounds.width, y: bounds.y + (offset ?? bounds.height / 2) };
}

export function frameSlotScale(node: CanvasNode, portScale: number) {
  return Math.min(portScale, Math.max(38, nodeBounds(node).height * 0.2) / 36);
}

export function canvasConnectionGeometry(
  from: CanvasNode,
  to: CanvasNode,
  byId: ReadonlyMap<string, CanvasNode>,
  stackLeaders: ReadonlyMap<string, CanvasNode>,
) {
  if (from.layerHidden || !isCanvasNodeVisible(to)) return;
  const output = getNodeOutputPorts(from)[0] ?? outputPort;
  const inputs = getNodeInputPorts(to);
  const frames = hasCanvasFramePorts(to) ? canvasVideoFrameNodes(to, byId) : undefined;
  const role: keyof CanvasVideoFrameNodes | undefined = frames?.first === from.id ? 'first' : frames?.last === from.id ? 'last' : undefined;
  const handle = frames ? inputs.find(port => port.id === (role ? canvasFramePorts[role] : 'input-prompt'))
    : to.studioSubType === 'motion-control' ? inputs.find(port => port.type === output.type) : undefined;
  const input = handle ?? inputs[0] ?? inputPort;
  // The stack only supplies the rendered anchor. Edge actions still address the original image.
  const groupId = from.foldedInGroupId ?? from.groupId;
  const stack = role && groupId ? stackLeaders.get(groupId) : undefined;
  if (from.foldedInGroupId && (!stack || to.groupId === groupId)) return;
  const bounds = stack && nodeBounds(stack);
  const a = bounds
    ? { x: bounds.x + bounds.width, y: bounds.y + bounds.height * (role === 'first' ? 0.32 : 0.68) }
    : portPoint(from, output, false);
  return { a, b: portPoint(to, input, true), input, role, stack };
}

export function connectionCurve(a: Point, b: Point) {
  const bend = Math.max(32, Math.abs(b.x - a.x) * 0.5);
  return `M ${a.x} ${a.y} C ${a.x + bend} ${a.y}, ${b.x - bend} ${b.y}, ${b.x} ${b.y}`;
}
