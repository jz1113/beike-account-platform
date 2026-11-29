import { useI18n } from '@client/shared/i18n';
import { useMemo } from 'react';
import { proxyMediaUrl } from '@client/shared/api/apiClient';

import { directorPerspective, directorPolygons, type CameraRig, type DirectorObject3D } from '../../model/director3d';

interface StageViewportSvgProps {
  objects: DirectorObject3D[]; selectedIndex: number; yaw: number; pitch: number; zoom: number;
  panX: number; panY: number; cameraRig: CameraRig; showFrustum: boolean; showGrid: boolean;
  pathPoints: Array<{ x: number; z: number }>; linkedPreviewUrl?: string;
  svgRef?: React.RefObject<SVGSVGElement | null>; compact?: boolean; onSelectObject?: (index: number) => void;
}

export function StageViewportSvg({
  objects, selectedIndex, yaw, pitch, zoom, panX, panY, cameraRig,
  showFrustum, showGrid, pathPoints, linkedPreviewUrl, svgRef, compact = false, onSelectObject,
}: StageViewportSvgProps) {
  const { t } = useI18n();
  const viewW = compact ? 320 : 1280;
  const viewH = compact ? 180 : 720;
  const centerX = viewW / 2 + (compact ? 0 : panX);
  const centerY = viewH * 0.56 + (compact ? 0 : panY);
  const unitScale = (compact ? 14 : 38) * zoom;

  const project = useMemo(() => directorPerspective(yaw, pitch, centerX, centerY, unitScale), [yaw, pitch, centerX, centerY, unitScale]);

  const displayObjects: DirectorObject3D[] = useMemo(
    () => (objects.length > 0 ? objects : [{ label: '主体模型', x: 0, z: 0, width: 1.8, height: 2.2, depth: 1.4, color: '#d2987a' }]),
    [objects],
  );

  const polygons = useMemo(() => directorPolygons(displayObjects, project), [displayObjects, project]);

  const activeObj = displayObjects[Math.min(selectedIndex, displayObjects.length - 1)] || displayObjects[0];
  const gizmoOrigin = activeObj ? project([activeObj.x, activeObj.height * 0.5, activeObj.z]) : project([0, 1, 0]);
  const gizmoX = activeObj ? project([activeObj.x + 1.9, activeObj.height * 0.5, activeObj.z]) : project([1.9, 1, 0]);
  const gizmoY = activeObj ? project([activeObj.x, activeObj.height * 0.5 + 1.9, activeObj.z]) : project([0, 2.9, 0]);
  const gizmoZ = activeObj ? project([activeObj.x, activeObj.height * 0.5, activeObj.z + 1.9]) : project([0, 1, 1.9]);

  const camYawRad = (cameraRig.yaw * Math.PI) / 180;
  const camOrigin = project([-Math.sin(camYawRad) * 5.2, 2.1, Math.cos(camYawRad) * 5.2]);
  const frustumNearTL = project([-1.8, 2.8, 0.4]);
  const frustumNearTR = project([1.8, 2.8, 0.4]);
  const frustumNearBR = project([1.8, 0.3, 0.4]);
  const frustumNearBL = project([-1.8, 0.3, 0.4]);

  return (
    <svg
      ref={svgRef}
      xmlns="http://www.w3.org/2000/svg"
      viewBox={`0 0 ${viewW} ${viewH}`}
      role="img"
      aria-label={compact ? t('canvasNodes.director.cameraPreview') : t('canvasNodes.director.stage')}
      className="block h-full w-full select-none"
    >
      <defs>
        <radialGradient id={compact ? 'stage-bg-pip' : 'stage-bg-main'} cx="50%" cy="54%" r="62%">
          <stop offset="0%" stopColor="#151821" />
          <stop offset="65%" stopColor="#090a0f" />
          <stop offset="100%" stopColor="#050608" />
        </radialGradient>
      </defs>
      <rect width={viewW} height={viewH} fill={`url(#${compact ? 'stage-bg-pip' : 'stage-bg-main'})`} />

      {showGrid &&
        Array.from({ length: 21 }, (_, idx) => idx - 10).flatMap((line) => {
          const isMajor = line % 5 === 0;
          const isAxis = line === 0;
          const [x1, y1] = project([line, 0, -10]);
          const [x2, y2] = project([line, 0, 10]);
          const [x3, y3] = project([-10, 0, line]);
          const [x4, y4] = project([10, 0, line]);
          return [
            <line key={`gz-${line}`} x1={x1} y1={y1} x2={x2} y2={y2} stroke={isAxis ? '#3b82f6' : isMajor ? '#2c313d' : '#1b1e26'} strokeWidth={isAxis ? '1.3' : isMajor ? '0.9' : '0.6'} strokeOpacity={isAxis ? 0.75 : 0.85} />,
            <line key={`gx-${line}`} x1={x3} y1={y3} x2={x4} y2={y4} stroke={isAxis ? '#ef4444' : isMajor ? '#2c313d' : '#1b1e26'} strokeWidth={isAxis ? '1.3' : isMajor ? '0.9' : '0.6'} strokeOpacity={isAxis ? 0.75 : 0.85} />,
          ];
        })}

      {pathPoints.length > 1 && (
        <polyline
          fill="none"
          stroke="#fbbf24"
          strokeWidth="2.2"
          strokeDasharray="6 4"
          points={pathPoints.map((pt) => {
            const [px, py] = project([pt.x, 0.08, pt.z]);
            return `${px.toFixed(1)},${py.toFixed(1)}`;
          }).join(' ')}
        />
      )}

      {polygons.map((poly) => (
        <polygon
          key={poly.id}
          points={poly.points}
          fill={poly.color}
          fillOpacity={poly.opacity}
          stroke={poly.objectIndex === selectedIndex ? '#ffffff' : '#1e2028'}
          strokeWidth={poly.objectIndex === selectedIndex ? '1.1' : '0.65'}
          className="cursor-pointer transition-opacity hover:opacity-95"
          onClick={(e) => {
            if (!onSelectObject) return;
            e.stopPropagation();
            onSelectObject(poly.objectIndex);
          }}
        />
      ))}

      {linkedPreviewUrl && activeObj && (
        <image
          href={proxyMediaUrl(linkedPreviewUrl) || linkedPreviewUrl}
          x={gizmoOrigin[0] - (compact ? 26 : 58)}
          y={gizmoOrigin[1] - (compact ? 28 : 64)}
          width={compact ? 52 : 116}
          height={compact ? 52 : 116}
          preserveAspectRatio="xMidYMid meet"
          style={{ pointerEvents: 'none' }}
        />
      )}

      {!compact && showFrustum && (
        <g pointerEvents="none">
          <line x1={camOrigin[0]} y1={camOrigin[1]} x2={frustumNearTL[0]} y2={frustumNearTL[1]} stroke="#eab308" strokeWidth="1.1" strokeOpacity="0.8" />
          <line x1={camOrigin[0]} y1={camOrigin[1]} x2={frustumNearTR[0]} y2={frustumNearTR[1]} stroke="#eab308" strokeWidth="1.1" strokeOpacity="0.8" />
          <line x1={camOrigin[0]} y1={camOrigin[1]} x2={frustumNearBR[0]} y2={frustumNearBR[1]} stroke="#eab308" strokeWidth="1.1" strokeOpacity="0.8" />
          <line x1={camOrigin[0]} y1={camOrigin[1]} x2={frustumNearBL[0]} y2={frustumNearBL[1]} stroke="#eab308" strokeWidth="1.1" strokeOpacity="0.8" />
          <polygon
            points={`${frustumNearTL[0]},${frustumNearTL[1]} ${frustumNearTR[0]},${frustumNearTR[1]} ${frustumNearBR[0]},${frustumNearBR[1]} ${frustumNearBL[0]},${frustumNearBL[1]}`}
            fill="rgba(59,130,246,0.05)"
            stroke="#eab308"
            strokeWidth="1.2"
            strokeOpacity="0.85"
          />
          <rect x={camOrigin[0] - 9} y={camOrigin[1] - 7} width="18" height="14" rx="3" fill="#505050" stroke="#d4d4d4" strokeWidth="1.4" />
        </g>
      )}

      {!compact && activeObj && (
        <g pointerEvents="none">
          <ellipse cx={gizmoOrigin[0]} cy={gizmoOrigin[1]} rx={34 * zoom} ry={14 * zoom} fill="none" stroke="#22c55e" strokeWidth="1.5" strokeOpacity="0.7" />
          <ellipse cx={gizmoOrigin[0]} cy={gizmoOrigin[1]} rx={16 * zoom} ry={32 * zoom} fill="none" stroke="#ef4444" strokeWidth="1.5" strokeOpacity="0.7" />
          <line x1={gizmoOrigin[0]} y1={gizmoOrigin[1]} x2={gizmoX[0]} y2={gizmoX[1]} stroke="#ef4444" strokeWidth="2.4" />
          <circle cx={gizmoX[0]} cy={gizmoX[1]} r="4" fill="#ef4444" />
          <line x1={gizmoOrigin[0]} y1={gizmoOrigin[1]} x2={gizmoY[0]} y2={gizmoY[1]} stroke="#22c55e" strokeWidth="2.4" />
          <circle cx={gizmoY[0]} cy={gizmoY[1]} r="4" fill="#22c55e" />
          <line x1={gizmoOrigin[0]} y1={gizmoOrigin[1]} x2={gizmoZ[0]} y2={gizmoZ[1]} stroke="#3b82f6" strokeWidth="2.4" />
          <circle cx={gizmoZ[0]} cy={gizmoZ[1]} r="4" fill="#3b82f6" />
          <rect x={gizmoOrigin[0] - 4.5} y={gizmoOrigin[1] - 4.5} width="9" height="9" fill="#facc15" stroke="#18181b" strokeWidth="1" />
        </g>
      )}
    </svg>
  );
}
