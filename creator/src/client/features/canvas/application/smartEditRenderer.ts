import { proxyMediaUrl } from '@client/shared/api/apiClient';

export interface SmartEditPoint {
  x: number;
  y: number;
}

export type SmartEditElement =
  | { id: string; type: 'marker'; x: number; y: number; endX?: number; endY?: number }
  | { id: string; type: 'brush'; color: string; lineWidth: number; points: SmartEditPoint[] }
  | { id: string; type: 'arrow' | 'circle'; color: string; lineWidth: number; startX: number; startY: number; endX: number; endY: number }
  | { id: string; type: 'text'; color: string; fontSize: number; x: number; y: number; text: string };

export const MARKER_COLOR = '#009EFA';
export const MAX_SMART_EDIT_EXPORT_EDGE = 1600;

export const clampSmartEdit = (val: number, min: number, max: number) => Math.max(min, Math.min(max, val));

function toJimengCoord(value: number, total: number) {
  if (!Number.isFinite(value) || !Number.isFinite(total) || total <= 0) return 0;
  return clampSmartEdit(Math.round((value / total) * 999), 0, 999);
}

export function formatMarkerCoordinateTag(
  marker: Extract<SmartEditElement, { type: 'marker' }>,
  width: number,
  height: number,
) {
  if (typeof marker.endX === 'number' && typeof marker.endY === 'number') {
    const x1 = toJimengCoord(Math.min(marker.x, marker.endX), width);
    const y1 = toJimengCoord(Math.min(marker.y, marker.endY), height);
    const x2 = toJimengCoord(Math.max(marker.x, marker.endX), width);
    const y2 = toJimengCoord(Math.max(marker.y, marker.endY), height);
    return `<bbox>${x1} ${y1} ${x2} ${y2}</bbox>`;
  }
  return `<point>${toJimengCoord(marker.x, width)} ${toJimengCoord(marker.y, height)}</point>`;
}

export function drawMarkerPin(ctx: CanvasRenderingContext2D, x: number, y: number, index: number, scale = 1) {
  const r = 12 * scale;
  ctx.save();
  ctx.translate(x, y);
  ctx.beginPath();
  ctx.arc(0, -r, r, Math.PI * 0.78, Math.PI * 0.22, false);
  ctx.lineTo(0, 0);
  ctx.closePath();
  ctx.fillStyle = MARKER_COLOR;
  ctx.shadowColor = 'rgba(0,0,0,0.38)';
  ctx.shadowBlur = 8 * scale;
  ctx.shadowOffsetY = 2 * scale;
  ctx.fill();
  ctx.shadowColor = 'transparent';
  ctx.lineWidth = Math.max(1.5, 2 * scale);
  ctx.strokeStyle = '#ffffff';
  ctx.stroke();

  ctx.beginPath();
  ctx.arc(0, -r, r * 0.68, 0, Math.PI * 2);
  ctx.fillStyle = '#ffffff';
  ctx.fill();

  ctx.fillStyle = MARKER_COLOR;
  ctx.font = `700 ${Math.round(11 * scale)}px "PingFang SC", "Microsoft YaHei", sans-serif`;
  ctx.textAlign = 'center';
  ctx.textBaseline = 'middle';
  ctx.fillText(String(index), 0, -r + 0.5 * scale);
  ctx.restore();
}

export function drawVisualElement(ctx: CanvasRenderingContext2D, el: SmartEditElement, scaleX = 1, scaleY = 1) {
  const scale = (scaleX + scaleY) / 2;
  ctx.save();
  ctx.lineCap = 'round';
  ctx.lineJoin = 'round';

  if (el.type === 'brush') {
    if (el.points.length === 0) { ctx.restore(); return; }
    ctx.strokeStyle = el.color;
    ctx.fillStyle = el.color;
    ctx.lineWidth = Math.max(2, el.lineWidth * scale);
    const pts = el.points.map((p) => ({ x: p.x * scaleX, y: p.y * scaleY }));
    if (pts.length === 1) {
      ctx.beginPath();
      ctx.arc(pts[0].x, pts[0].y, Math.max(2, (el.lineWidth * scale) / 2), 0, Math.PI * 2);
      ctx.fill();
      ctx.restore();
      return;
    }
    ctx.beginPath();
    ctx.moveTo(pts[0].x, pts[0].y);
    for (let i = 1; i < pts.length - 1; i += 1) {
      ctx.quadraticCurveTo(pts[i].x, pts[i].y, (pts[i].x + pts[i + 1].x) / 2, (pts[i].y + pts[i + 1].y) / 2);
    }
    ctx.lineTo(pts[pts.length - 1].x, pts[pts.length - 1].y);
    ctx.stroke();
    ctx.restore();
    return;
  }

  if (el.type === 'arrow') {
    const sx = el.startX * scaleX, sy = el.startY * scaleY, ex = el.endX * scaleX, ey = el.endY * scaleY;
    const dx = ex - sx, dy = ey - sy;
    if (Math.hypot(dx, dy) < 2) { ctx.restore(); return; }
    const lw = Math.max(2, el.lineWidth * scale);
    const angle = Math.atan2(dy, dx);
    const headLen = Math.max(14 * scale, lw * 3.8);
    const headAngle = Math.PI / 6.5;

    ctx.strokeStyle = el.color;
    ctx.fillStyle = el.color;
    ctx.lineWidth = lw;
    ctx.beginPath();
    ctx.moveTo(sx, sy);
    ctx.lineTo(ex - Math.cos(angle) * (headLen * 0.55), ey - Math.sin(angle) * (headLen * 0.55));
    ctx.stroke();

    ctx.beginPath();
    ctx.moveTo(ex, ey);
    ctx.lineTo(ex - headLen * Math.cos(angle - headAngle), ey - headLen * Math.sin(angle - headAngle));
    ctx.lineTo(ex - headLen * Math.cos(angle + headAngle), ey - headLen * Math.sin(angle + headAngle));
    ctx.closePath();
    ctx.fill();
    ctx.restore();
    return;
  }

  if (el.type === 'circle') {
    const sx = el.startX * scaleX, sy = el.startY * scaleY, ex = el.endX * scaleX, ey = el.endY * scaleY;
    const rx = Math.abs(ex - sx) / 2, ry = Math.abs(ey - sy) / 2;
    if (rx < 1 || ry < 1) { ctx.restore(); return; }
    ctx.strokeStyle = el.color;
    ctx.lineWidth = Math.max(2, el.lineWidth * scale);
    ctx.beginPath();
    ctx.ellipse((sx + ex) / 2, (sy + ey) / 2, rx, ry, 0, 0, Math.PI * 2);
    ctx.stroke();
    ctx.restore();
    return;
  }

  if (el.type === 'text') {
    ctx.fillStyle = el.color;
    ctx.font = `700 ${Math.max(14, Math.round(el.fontSize * scale))}px "PingFang SC", "Microsoft YaHei", sans-serif`;
    ctx.textBaseline = 'top';
    ctx.shadowColor = 'rgba(0,0,0,0.35)';
    ctx.shadowBlur = 4 * scale;
    const lineHeight = Math.max(18, Math.round(el.fontSize * scale * 1.24));
    el.text.split('\n').forEach((line, idx) => {
      ctx.fillText(line, el.x * scaleX, el.y * scaleY + idx * lineHeight);
    });
    ctx.restore();
  }
}

export async function renderSmartEditComposite(options: {
  imageUrl?: string | null;
  allElements: SmartEditElement[];
  naturalSize: { width: number; height: number };
  stageSize: { width: number; height: number };
}): Promise<{ dataUrl: string; width: number; height: number } | null> {
  const visualElements = options.allElements.filter((item) => item.type !== 'marker');
  if (visualElements.length === 0 || !options.imageUrl) return null;

  const img = new Image();
  img.crossOrigin = 'anonymous';
  await new Promise<void>((resolve, reject) => {
    img.onload = () => resolve();
    img.onerror = () => reject(new Error('智能改图底图加载失败'));
    img.src = proxyMediaUrl(options.imageUrl || '');
  });

  const srcW = Math.max(1, img.naturalWidth || options.naturalSize.width || 1024);
  const srcH = Math.max(1, img.naturalHeight || options.naturalSize.height || 1024);
  const downscale = Math.min(1, MAX_SMART_EDIT_EXPORT_EDGE / Math.max(srcW, srcH));
  const outW = Math.max(1, Math.round(srcW * downscale));
  const outH = Math.max(1, Math.round(srcH * downscale));
  const scaleX = options.stageSize.width > 0 ? outW / options.stageSize.width : downscale;
  const scaleY = options.stageSize.height > 0 ? outH / options.stageSize.height : downscale;

  const offscreen = document.createElement('canvas');
  offscreen.width = outW;
  offscreen.height = outH;
  try {
    const ctx = offscreen.getContext('2d');
    if (!ctx) return null;
    ctx.fillStyle = '#ffffff';
    ctx.fillRect(0, 0, outW, outH);
    ctx.drawImage(img, 0, 0, outW, outH);
    visualElements.forEach((el) => drawVisualElement(ctx, el, scaleX, scaleY));
    return { dataUrl: offscreen.toDataURL('image/jpeg', 0.88), width: outW, height: outH };
  } finally {
    offscreen.width = 0;
    offscreen.height = 0;
  }
}
