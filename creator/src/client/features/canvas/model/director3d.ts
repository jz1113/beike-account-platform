import type { CanvasSpecializedSettings } from './types';

export type DirectorObject3D = NonNullable<CanvasSpecializedSettings['objects']>[number];

export interface CameraRig { id: string; yaw: number; pitch: number; fov: number; distance: number }

export const DEFAULT_CAMERAS: CameraRig[] = [{ id: 'cam-1', yaw: -28, pitch: 18, fov: 45, distance: 8.5 }];
export const ASPECT_OPTIONS = ['Auto', '16:9', '9:16', '4:3', '3:4', '2.39:1'] as const;
export type AspectOption = (typeof ASPECT_OPTIONS)[number];

export const PALETTE = ['#d2987a', '#789ca3', '#d3b16c', '#8d90bb', '#7ebdc2', '#c97b84'];
const CORNERS = [[0, 0, 0], [1, 0, 0], [1, 0, 1], [0, 0, 1], [0, 1, 0], [1, 1, 0], [1, 1, 1], [0, 1, 1]] as const;
const FACES = [[0, 3, 2, 1], [4, 5, 6, 7], [0, 1, 5, 4], [1, 2, 6, 5], [2, 3, 7, 6], [3, 0, 4, 7]] as const;

export function buildObjectVertices(object: DirectorObject3D): number[][] {
  return CORNERS.map(([x, y, z]) => [object.x + (x - 0.5) * object.width, y * object.height, object.z + (z - 0.5) * object.depth]);
}

export function directorObjText(objects: DirectorObject3D[]) {
  const lines = objects.flatMap((object, index) => [
    `o object_${index + 1}`,
    ...buildObjectVertices(object).map((v) => 'v ' + v.join(' ')),
    ...FACES.map((face) => 'f ' + face.map((vertex) => vertex + index * 8 + 1).join(' ')),
  ]);
  return lines.join('\n') + '\n';
}

export function directorPerspective(yaw: number, pitch: number, centerX: number, centerY: number, unitScale: number) {
  const yawRad = (yaw * Math.PI) / 180;
  const pitchRad = (pitch * Math.PI) / 180;
  const cosY = Math.cos(yawRad);
  const sinY = Math.sin(yawRad);
  const cosP = Math.cos(pitchRad);
  const sinP = Math.sin(pitchRad);

  return ([x, y, z]: number[]): [number, number, number] => {
    const rx = x * cosY - z * sinY;
    const rz = x * sinY + z * cosY;
    const ry = y * cosP - rz * sinP;
    const depth = y * sinP + rz * cosP;
    const perspective = Math.max(0.35, 18 / (18 + depth * 0.65));
    return [centerX + rx * unitScale * perspective, centerY - ry * unitScale * perspective, depth];
  };

}

export function directorPolygons(displayObjects: DirectorObject3D[], project: ReturnType<typeof directorPerspective>) {
  return displayObjects
    .flatMap((object, index) => {
      const pts = buildObjectVertices(object).map(project);
      return FACES.slice(1).map((face, side) => ({
        id: `${index}-${side}`,
        objectIndex: index,
        depth: face.reduce<number>((sum, v) => sum + pts[v][2], 0) / 4,
        points: face.map((v) => `${pts[v][0].toFixed(1)},${pts[v][1].toFixed(1)}`).join(' '),
        color: object.color || PALETTE[index % PALETTE.length],
        opacity: side === 0 ? 0.92 : side % 2 === 0 ? 0.78 : 0.64,
      }));
    })
    .sort((a, b) => b.depth - a.depth);
}

export function formatTimecode(frame: number, fps: number): string {
  const totalSec = Math.floor(frame / fps);
  const pad = (n: number) => String(n).padStart(2, '0');
  return `${Math.floor(totalSec / 3600)}:${pad(Math.floor(totalSec / 60) % 60)}:${pad(totalSec % 60)}:${pad(frame % fps)}`;
}
