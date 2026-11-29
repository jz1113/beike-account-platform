import ErrorNotice from '@client/shared/ui/ErrorNotice';
import { useI18n } from '@client/shared/i18n';
import { Box, Camera, Download, Gamepad2, Grid3X3, Hand, Layers, Maximize2, MousePointer, Plus, RotateCcw, Route, Sparkles, Sun, Trash2, User, Video, X } from 'lucide-react';
import { CanvasModelPicker } from '../tools/CanvasModelControls';
import type { CanvasNode, CanvasSpecializedSettings } from '../../model/types';

import type { Dispatch, RefObject, SetStateAction } from 'react';
import { exportDirectorObj } from '../../application/director3dExport';
import { ASPECT_OPTIONS, type AspectOption, type CameraRig, type DirectorObject3D } from '../../model/director3d';
import { StageViewportSvg } from './DirectorStageViewport';

interface DirectorStageWorkspaceProps {
  node: CanvasNode;
  locked: boolean;
  busy: boolean;
  error: string;
  availableModels: Array<{ id: string; name: string }>;
  selectedModel: string;
  onChange: (patch: Partial<CanvasNode>) => void;
  onUpdateScene: (patch: Partial<CanvasSpecializedSettings>) => void;
  onGenerateSmartScene: () => void;
  objects: DirectorObject3D[];
  yaw: number;
  pitch: number;
  zoom: number;
  pan: { x: number; y: number };
  activeCamera: CameraRig;
  cameras: CameraRig[];
  activeCamIndex: number;
  activeTool: 'select' | 'pan' | 'fly';
  aspectRatio: AspectOption;
  selectedIndex: number;
  effectivePitch: number;
  effectiveYaw: number;
  pathPoints: Array<{ x: number; z: number }>;
  linkedModel: string | undefined;
  linkedPreviewUrl: string | undefined;
  drawingPath: boolean;
  viewportMode: 'director' | 'camera' | 'top';
  showCompositionGrid: boolean;
  splitPreview: boolean;
  showFrustum: boolean;
  showGrid: boolean;
  inspectorOpen: boolean;
  smartBuildOpen: boolean;
  helpOpen: boolean;
  handleAddObject: (preset: 'cube' | 'character') => void;
  handleAddCamera: () => void;
  handleCaptureStage: () => Promise<void>;
  mainSvgRef: RefObject<SVGSVGElement | null>;
  dragRef: RefObject<{ startX: number; startY: number; startYaw: number; startPitch: number; startPanX: number; startPanY: number; mode: 'orbit' | 'pan' } | null>;
  setPitch: Dispatch<SetStateAction<number>>;
  setZoom: Dispatch<SetStateAction<number>>;
  setPan: Dispatch<SetStateAction<{ x: number; y: number }>>;
  setActiveCamIndex: Dispatch<SetStateAction<number>>;
  setSelectedIndex: Dispatch<SetStateAction<number>>;
  setActiveTool: Dispatch<SetStateAction<'select' | 'pan' | 'fly'>>;
  setAspectRatio: Dispatch<SetStateAction<AspectOption>>;
  setShowCompositionGrid: Dispatch<SetStateAction<boolean>>;
  setShowFrustum: Dispatch<SetStateAction<boolean>>;
  setInspectorOpen: Dispatch<SetStateAction<boolean>>;
  setSmartBuildOpen: Dispatch<SetStateAction<boolean>>;
  setHelpOpen: Dispatch<SetStateAction<boolean>>;
  setDrawingPath: Dispatch<SetStateAction<boolean>>;
  setPathPoints: Dispatch<SetStateAction<Array<{ x: number; z: number }>>>;
  setCameras: Dispatch<SetStateAction<CameraRig[]>>;
}

export function DirectorStageWorkspace({
  node, locked, busy, error, availableModels, selectedModel,
  onChange, onUpdateScene, onGenerateSmartScene, objects, yaw, pitch,
  zoom, pan, activeCamera, cameras, activeCamIndex, activeTool,
  aspectRatio, selectedIndex, effectivePitch, effectiveYaw, pathPoints, linkedModel,
  linkedPreviewUrl, drawingPath, viewportMode, showCompositionGrid, splitPreview, showFrustum,
  showGrid, inspectorOpen, smartBuildOpen, helpOpen, handleAddObject, handleAddCamera,
  handleCaptureStage, mainSvgRef, dragRef, setPitch, setZoom, setPan,
  setActiveCamIndex, setSelectedIndex, setActiveTool, setAspectRatio, setShowCompositionGrid, setShowFrustum,
  setInspectorOpen, setSmartBuildOpen, setHelpOpen, setDrawingPath, setPathPoints, setCameras,
}: DirectorStageWorkspaceProps) {
  const { t } = useI18n();
  return (
    <div className="relative min-h-0 flex-1 overflow-hidden">
      <aside className="absolute left-3 top-3 z-20 flex flex-col gap-1.5 rounded-2xl border border-white/10 bg-[#121318]/90 p-1.5 shadow-2xl backdrop-blur-xl">
        <button type="button" title={t('canvasNodes.director.objectList')} aria-label={t('canvasNodes.director.objectList')} onClick={() => setInspectorOpen((v) => !v)} className={`flex h-9 w-9 items-center justify-center rounded-xl transition cursor-pointer ${inspectorOpen ? 'bg-neutral-200 text-neutral-900' : 'text-zinc-400 hover:bg-white/10 hover:text-white'}`}>
          <Layers size={16} />
        </button>
        <button type="button" title={t('canvasNodes.director.addActorModel')} aria-label={t('canvasNodes.director.addCharacter')} onClick={() => handleAddObject('character')} className="flex h-9 w-9 items-center justify-center rounded-xl text-zinc-400 transition hover:bg-white/10 hover:text-white cursor-pointer">
          <User size={16} />
        </button>
        <button type="button" title={t('canvasNodes.director.addCubeModel')} aria-label={t('canvasNodes.director.addCube')} onClick={() => handleAddObject('cube')} className="flex h-9 w-9 items-center justify-center rounded-xl text-zinc-400 transition hover:bg-white/10 hover:text-white cursor-pointer">
          <Box size={16} />
        </button>
        <button type="button" title={t('canvasNodes.director.addCamera')} aria-label={t('canvasNodes.director.addLeftCamera')} onClick={handleAddCamera} className="flex h-9 w-9 items-center justify-center rounded-xl text-zinc-400 transition hover:bg-white/10 hover:text-white cursor-pointer">
          <Video size={16} />
        </button>
        <button type="button" title={t('canvasNodes.director.toggleFrustum')} aria-label={t('canvasNodes.director.lightingPreset')} onClick={() => setShowFrustum((v) => !v)} className="flex h-9 w-9 items-center justify-center rounded-xl text-zinc-400 transition hover:bg-white/10 hover:text-white cursor-pointer">
          <Sun size={16} />
        </button>
        <button
          type="button"
          title={t('canvasNodes.director.exportObj')}
          aria-label={t('canvasNodes.director.exportObj')}
          onClick={() => exportDirectorObj(objects.length ? objects : [{ label: '方块 1', x: 0, z: 0, width: 2, height: 2, depth: 2, color: '#d2987a' }])}
          className="flex h-9 w-9 items-center justify-center rounded-xl text-zinc-400 transition hover:bg-white/10 hover:text-white cursor-pointer"
        >
          <Download size={16} />
        </button>
      </aside>

      {inspectorOpen && (
        <div className="absolute left-16 top-3 z-20 w-72 rounded-2xl border border-white/12 bg-[#121319]/95 p-3 text-xs shadow-2xl backdrop-blur-xl">
          <div className="mb-2 flex items-center justify-between">
            <span className="font-semibold text-white/90">{t('canvasNodes.director.objectsCount', { count: objects.length })}</span>
            <button type="button" onClick={() => handleAddObject('cube')} className="inline-flex items-center gap-1 rounded-lg border border-white/10 bg-white/5 px-2 py-0.5 text-[11px] text-zinc-200 hover:bg-white/10 cursor-pointer">
              <Plus size={12} />
              {t('canvasNodes.director.addCube')}
            </button>
          </div>
          <div className="max-h-60 space-y-1.5 overflow-y-auto pr-1">
            {objects.length === 0 ? (
              <p className="py-3 text-center text-[11px] text-zinc-500">{t('canvasNodes.director.noObjects')}</p>
            ) : (
              objects.map((object, index) => (
                <div
                  key={index}
                  onClick={() => setSelectedIndex(index)}
                  className={`flex items-center gap-1.5 rounded-xl border p-1.5 transition cursor-pointer ${selectedIndex === index ? 'border-neutral-300/50 bg-neutral-300/10' : 'border-white/5 bg-white/[0.03] hover:bg-white/[0.06]'}`}
                >
                  <span className="h-3 w-3 shrink-0 rounded-full" style={{ backgroundColor: object.color }} />
                  <span className="min-w-0 flex-1 truncate text-[11px]">{object.label}</span>
                  {(['x', 'z', 'height'] as const).map((field) => (
                    <input
                      key={field}
                      aria-label={`${object.label} ${field}`}
                      title={field}
                      type="number"
                      min={field === 'height' ? 0.15 : -12}
                      max={12}
                      step={0.25}
                      value={object[field]}
                      onChange={(event) => {
                        const num = Math.min(12, Math.max(field === 'height' ? 0.15 : -12, Number(event.target.value)));
                        onUpdateScene({ objects: objects.map((item, row) => (row === index ? { ...item, [field]: num } : item)) });
                      }}
                      className="w-11 rounded border border-white/10 bg-black/40 px-1 py-0.5 text-center text-[10px] text-white outline-none"
                    />
                  ))}
                  <button
                    type="button"
                    aria-label={t('canvasNodes.director.deleteObject', { name: object.label })}
                    onClick={(e) => {
                      e.stopPropagation();
                      onUpdateScene({ objects: objects.filter((_, row) => row !== index) });
                    }}
                    className="text-zinc-500 hover:text-rose-400 cursor-pointer"
                  >
                    <Trash2 size={12} />
                  </button>
                </div>
              ))
            )}
          </div>
        </div>
      )}

      {smartBuildOpen && (
        <div data-testid="director-smart-build-modal" className="absolute right-3 top-3 z-30 w-80 rounded-2xl border border-white/15 bg-[#14161e]/95 p-3.5 text-xs shadow-2xl backdrop-blur-xl">
          <div className="mb-2 flex items-center justify-between">
            <span className="inline-flex items-center gap-1.5 font-semibold text-white">
              <Sparkles size={14} className="text-amber-300" />
              {t('canvasNodes.director.build')}
            </span>
            <button type="button" onClick={() => setSmartBuildOpen(false)} className="text-zinc-400 hover:text-white cursor-pointer">
              <X size={14} />
            </button>
          </div>
          {linkedModel && <details className="mb-2">
            <summary className="cursor-pointer">{t('canvasNodes.director.connectedModel')}</summary>
            <a href={linkedModel} target="_blank" rel="noreferrer" className="underline">{t('canvasNodes.director.connectedGlb')}</a>
          </details>}
          <textarea
            aria-label={t('canvasNodes.director.buildDescription')}
            placeholder={t('canvasNodes.director.buildPlaceholder')}
            value={node.textPrompt || ''}
            maxLength={3000}
            disabled={locked}
            onChange={(e) => onChange({ textPrompt: e.target.value })}
            className="mb-2.5 h-20 w-full resize-none rounded-xl border border-white/10 bg-black/40 p-2 text-xs text-white placeholder:text-zinc-500 outline-none focus:border-neutral-300/60"
          />
          {error && <ErrorNotice reason={error} className="mb-2" />}
          <div className="flex items-center justify-between gap-2">
            <CanvasModelPicker modality="chat" label={t('canvasNodes.tools.visionModel')} models={availableModels} value={selectedModel} disabled={locked} onChange={(value) => onChange({ textModel: value })} />
            <button type="button" disabled={locked || busy} onClick={onGenerateSmartScene} className="rounded-xl bg-neutral-200 px-3 py-1.5 text-xs font-medium text-neutral-900 transition hover:bg-neutral-300 disabled:opacity-45 cursor-pointer">
              {busy ? t('canvasNodes.tools.processing') : node.textRecoveryRequired ? t('canvasNodes.tools.checkReceipt') : t('canvasNodes.director.generateScene')}
            </button>
          </div>
        </div>
      )}

      {helpOpen && (
        <div className="absolute right-3 top-3 z-30 w-64 rounded-2xl border border-white/15 bg-[#14161e]/95 p-3 text-[11px] leading-relaxed text-zinc-300 shadow-2xl backdrop-blur-xl">
          <div className="mb-1.5 flex items-center justify-between font-semibold text-white">
            <span>{t('canvasNodes.director.instructions')}</span>
            <button type="button" onClick={() => setHelpOpen(false)} className="text-zinc-400 hover:text-white cursor-pointer">
              <X size={13} />
            </button>
          </div>
          <p>{t('canvasNodes.director.rotateHint')}</p>
          <p>{t('canvasNodes.director.panHint')}</p>
          <p>{t('canvasNodes.director.zoomHint')}</p>
          <p>{t('canvasNodes.director.captureHint')}</p>
        </div>
      )}

      <div
        className={`grid h-full w-full ${splitPreview ? 'grid-cols-2 divide-x divide-white/10' : 'grid-cols-1'}`}
        onPointerDown={(event) => {
          if ((event.target as HTMLElement).closest('button,input,aside')) return;
          if (drawingPath) {
            const rect = event.currentTarget.getBoundingClientRect();
            const nx = ((event.clientX - rect.left) / Math.max(1, rect.width) - 0.5) * 12;
            const nz = ((event.clientY - rect.top) / Math.max(1, rect.height) - 0.5) * 12;
            setPathPoints((prev) => [...prev, { x: Number(nx.toFixed(2)), z: Number(nz.toFixed(2)) }]);
            return;
          }
          const mode = event.button === 2 || event.button === 1 || activeTool === 'pan' ? 'pan' : 'orbit';
          event.currentTarget.setPointerCapture(event.pointerId);
          dragRef.current = { startX: event.clientX, startY: event.clientY, startYaw: yaw, startPitch: pitch, startPanX: pan.x, startPanY: pan.y, mode };
        }}
        onPointerMove={(event) => {
          const drag = dragRef.current;
          if (!drag) return;
          const dx = event.clientX - drag.startX;
          const dy = event.clientY - drag.startY;
          if (drag.mode === 'pan') {
            setPan({ x: drag.startPanX + dx, y: drag.startPanY + dy });
          } else {
            onUpdateScene({ yaw: Math.max(-180, Math.min(180, Math.round(drag.startYaw + dx * 0.45))) });
            setPitch(Math.max(-15, Math.min(85, Math.round(drag.startPitch + dy * 0.35))));
          }
        }}
        onPointerUp={() => { dragRef.current = null; }}
        onContextMenu={(e) => e.preventDefault()}
        onWheel={(event) => {
          const factor = event.deltaY < 0 ? 1.08 : 0.92;
          setZoom((prev) => Math.max(0.45, Math.min(2.6, Number((prev * factor).toFixed(2)))));
        }}
      >
        <div className="relative h-full w-full overflow-hidden">
          <StageViewportSvg
            objects={objects}
            selectedIndex={selectedIndex}
            yaw={effectiveYaw}
            pitch={effectivePitch}
            zoom={zoom}
            panX={pan.x}
            panY={pan.y}
            cameraRig={activeCamera}
            showFrustum={showFrustum && viewportMode !== 'camera'}
            showGrid={showGrid}
            pathPoints={pathPoints}
            linkedPreviewUrl={linkedPreviewUrl}
            svgRef={mainSvgRef}
            onSelectObject={setSelectedIndex}
          />
          {showCompositionGrid && (
            <div className="pointer-events-none absolute inset-12 grid grid-cols-3 grid-rows-3 border border-white/25">
              {Array.from({ length: 9 }).map((_, idx) => <div key={idx} className="border border-white/10" />)}
            </div>
          )}
        </div>

        {splitPreview && (
          <div className="relative h-full w-full overflow-hidden bg-[#050608]">
            <StageViewportSvg
              objects={objects}
              selectedIndex={selectedIndex}
              yaw={activeCamera.yaw}
              pitch={activeCamera.pitch}
              zoom={1.15}
              panX={0}
              panY={0}
              cameraRig={activeCamera}
              showFrustum={false}
              showGrid={showGrid}
              pathPoints={pathPoints}
              linkedPreviewUrl={linkedPreviewUrl}
            />
            <span className="pointer-events-none absolute left-3 top-3 rounded-md bg-black/65 px-2 py-0.5 text-[11px] text-zinc-300">
              {t('canvasNodes.director.cameraName', { index: activeCamIndex + 1 })} {t('canvasNodes.director.live')}
            </span>
          </div>
        )}
      </div>

      {/* 右上角坐标轴导航球 */}
      <div className="absolute right-3 top-3 z-20 flex flex-col items-end gap-2">
        <div className="relative flex h-20 w-20 items-center justify-center rounded-full border border-white/10 bg-[#121318]/80 shadow-xl backdrop-blur-md">
          <svg viewBox="0 0 80 80" className="h-16 w-16">
            <line x1="40" y1="40" x2="66" y2="40" stroke="#ef4444" strokeWidth="2" />
            <line x1="40" y1="40" x2="40" y2="14" stroke="#22c55e" strokeWidth="2" />
            <line x1="40" y1="40" x2="22" y2="58" stroke="#3b82f6" strokeWidth="2" />
            <g className="cursor-pointer" onClick={() => { onUpdateScene({ yaw: 90 }); setPitch(10); }}>
              <circle cx="66" cy="40" r="8" fill="#ef4444" />
              <text x="66" y="43.5" textAnchor="middle" fill="#fff" fontSize="9" fontWeight="bold">X</text>
            </g>
            <g className="cursor-pointer" onClick={() => { onUpdateScene({ yaw: 0 }); setPitch(80); }}>
              <circle cx="40" cy="14" r="8" fill="#22c55e" />
              <text x="40" y="17.5" textAnchor="middle" fill="#fff" fontSize="9" fontWeight="bold">Y</text>
            </g>
            <g className="cursor-pointer" onClick={() => { onUpdateScene({ yaw: 0 }); setPitch(15); }}>
              <circle cx="22" cy="58" r="8" fill="#3b82f6" />
              <text x="22" y="61.5" textAnchor="middle" fill="#fff" fontSize="9" fontWeight="bold">Z</text>
            </g>
          </svg>
        </div>

        <div className="flex items-center gap-1 rounded-full border border-white/10 bg-[#121318]/90 px-2 py-1 text-[11px] text-zinc-300 shadow-lg backdrop-blur-md">
          <button type="button" onClick={() => { onUpdateScene({ yaw: 35 }); setPitch(22); setZoom(1); setPan({ x: 0, y: 0 }); }} className="inline-flex items-center gap-1 rounded-full px-2 py-0.5 hover:bg-white/10 hover:text-white cursor-pointer">
            <RotateCcw size={11} />
            <span>{t('canvasNodes.threeD.reset')}</span>
          </button>
          <span className="h-3 w-px bg-white/10" />
          <button type="button" onClick={() => { setZoom(0.85); setPan({ x: 0, y: 0 }); }} className="inline-flex items-center gap-1 rounded-full px-2 py-0.5 hover:bg-white/10 hover:text-white cursor-pointer">
            <Maximize2 size={11} />
            <span>{t('canvasNodes.director.wholeScene')}</span>
          </button>
        </div>
      </div>

      {/* 左下角画幅比例与构图参考线 */}
      <div className="absolute bottom-3 left-3 z-20 flex items-center gap-1 rounded-full border border-white/10 bg-[#121318]/92 px-2 py-1 text-[11px] text-zinc-300 shadow-2xl backdrop-blur-xl">
        {ASPECT_OPTIONS.map((item) => (
          <button
            key={item}
            type="button"
            onClick={() => setAspectRatio(item)}
            className={`rounded-full px-2.5 py-1 font-medium transition cursor-pointer ${aspectRatio === item ? 'bg-neutral-200 text-neutral-900' : 'text-zinc-400 hover:bg-white/10 hover:text-white'}`}
          >
            {item}
          </button>
        ))}
        <span className="mx-0.5 h-3.5 w-px bg-white/15" />
        <button
          type="button"
          onClick={() => setShowCompositionGrid((v) => !v)}
          className={`inline-flex items-center gap-1 rounded-full px-2.5 py-1 font-medium transition cursor-pointer ${showCompositionGrid ? 'bg-white/15 text-white' : 'text-zinc-400 hover:bg-white/10 hover:text-white'}`}
        >
          <Grid3X3 size={12} />
          <span>{t('canvasNodes.director.composition')}</span>
        </button>
      </div>

      {/* 中下角路径绘制与工具条 */}
      <div className="absolute bottom-3 left-1/2 z-20 flex -translate-x-1/2 flex-col items-center gap-2">
        <button
          type="button"
          onClick={() => {
            setDrawingPath((v) => !v);
            if (drawingPath) setPathPoints([]);
          }}
          className={`inline-flex items-center gap-1.5 rounded-full border px-3.5 py-1.5 text-xs font-medium shadow-xl backdrop-blur-xl transition cursor-pointer ${drawingPath ? 'border-amber-400/60 bg-amber-500/20 text-amber-200' : 'border-white/12 bg-[#14161d]/90 text-zinc-200 hover:bg-white/12'}`}
        >
          <Route size={13} />
          <span>{drawingPath ? t('canvasNodes.director.finishPath') : t('canvasNodes.director.drawPath')}</span>
        </button>

        <div className="flex items-center gap-1 rounded-full border border-white/12 bg-[#121318]/95 p-1 shadow-2xl backdrop-blur-xl">
          <button type="button" title={t('canvasNodes.director.selectTransform')} aria-label={t('canvasNodes.director.selectTool')} onClick={() => setActiveTool('select')} className={`flex h-8 w-8 items-center justify-center rounded-full transition cursor-pointer ${activeTool === 'select' ? 'bg-neutral-200 text-neutral-900' : 'text-zinc-400 hover:bg-white/10 hover:text-white'}`}>
            <MousePointer size={14} />
          </button>
          <button type="button" title={t('canvasNodes.director.panView')} aria-label={t('canvasNodes.director.panTool')} onClick={() => setActiveTool('pan')} className={`flex h-8 w-8 items-center justify-center rounded-full transition cursor-pointer ${activeTool === 'pan' ? 'bg-neutral-200 text-neutral-900' : 'text-zinc-400 hover:bg-white/10 hover:text-white'}`}>
            <Hand size={14} />
          </button>
          <button type="button" title={t('canvasNodes.director.roam')} aria-label={t('canvasNodes.director.roamTool')} onClick={() => setActiveTool('fly')} className={`flex h-8 w-8 items-center justify-center rounded-full transition cursor-pointer ${activeTool === 'fly' ? 'bg-neutral-200 text-neutral-900' : 'text-zinc-400 hover:bg-white/10 hover:text-white'}`}>
            <Gamepad2 size={14} />
          </button>
          <span className="mx-0.5 h-4 w-px bg-white/15" />
          <button type="button" title={t('canvasNodes.director.exportScene')} aria-label={t('canvasNodes.director.exportScene')} onClick={() => void handleCaptureStage()} className="flex h-8 w-8 items-center justify-center rounded-full text-zinc-200 transition hover:bg-white/15 hover:text-white cursor-pointer">
            <Camera size={14} />
          </button>
        </div>
      </div>

      {/* 右下角机位画中画监视器 */}
      <div data-testid="director-camera-pip" className="absolute bottom-3 right-3 z-20 w-[272px] overflow-hidden rounded-2xl border border-white/12 bg-[#111217]/95 shadow-2xl backdrop-blur-xl">
        <div className="flex items-center justify-between border-b border-white/[0.08] px-3 py-1.5 text-[11px]">
          <div className="flex items-center gap-1.5">
            <span className="h-2 w-2 rounded-full bg-emerald-400" />
            <select aria-label={t('canvasNodes.director.chooseCamera')} value={activeCamIndex} onChange={(e) => setActiveCamIndex(Number(e.target.value))} className="bg-transparent font-semibold text-white outline-none cursor-pointer">
              {cameras.map((cam, idx) => <option key={cam.id} value={idx} className="bg-[#15171f] text-white">{t('canvasNodes.director.cameraName', { index: idx + 1 })}</option>)}
            </select>
          </div>
          <span className="text-[10px] text-zinc-400">FOV {activeCamera.fov}° · {aspectRatio.toLowerCase()}</span>
        </div>

        <div className="relative h-[138px] w-full overflow-hidden bg-[#050608]">
          <StageViewportSvg
            objects={objects}
            selectedIndex={selectedIndex}
            yaw={activeCamera.yaw}
            pitch={activeCamera.pitch}
            zoom={1.1}
            panX={0}
            panY={0}
            cameraRig={activeCamera}
            showFrustum={false}
            showGrid={showGrid}
            pathPoints={pathPoints}
            linkedPreviewUrl={linkedPreviewUrl}
            compact
          />
        </div>

        <div className="grid grid-cols-4 gap-1 border-t border-white/[0.08] p-1.5 text-[10px]">
          <button type="button" onClick={() => setPan({ x: 0, y: 0 })} className="rounded-lg bg-white/[0.05] py-1 text-zinc-300 transition hover:bg-white/12 hover:text-white cursor-pointer">{t('canvasNodes.director.focusSelected')}</button>
          <button type="button" onClick={() => { onUpdateScene({ yaw: activeCamera.yaw }); setPitch(activeCamera.pitch); }} className="rounded-lg bg-white/[0.05] py-1 text-zinc-300 transition hover:bg-white/12 hover:text-white cursor-pointer">{t('canvasNodes.director.align')}</button>
          <button type="button" onClick={() => setCameras((prev) => prev.map((cam, idx) => (idx === activeCamIndex ? { ...cam, yaw, pitch } : cam)))} className="rounded-lg bg-white/[0.05] py-1 text-zinc-300 transition hover:bg-white/12 hover:text-white cursor-pointer">{t('canvasNodes.director.overwriteCamera')}</button>
          <button type="button" onClick={handleAddCamera} className="rounded-lg bg-white/[0.05] py-1 text-zinc-300 transition hover:bg-white/12 hover:text-white cursor-pointer">{t('canvasNodes.director.addCameraShort')}</button>
        </div>
      </div>
    </div>
  );
}
