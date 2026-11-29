import { useI18n } from '@client/shared/i18n';
import { useEffect, useMemo, useRef, useState } from 'react';
import { createPortal } from 'react-dom';
import { Check, ChevronLeft, ChevronRight, Columns2, Download, Eye, HelpCircle, Pause, Play, Sparkles } from 'lucide-react';
import type { CanvasNode, CanvasSpecializedSettings } from '../../model/types';

import { DEFAULT_CAMERAS, PALETTE, formatTimecode, type AspectOption, type CameraRig, type DirectorObject3D } from '../../model/director3d';
import { DirectorStageWorkspace } from './DirectorStageWorkspace';

export interface CanvasDirector3DModalProps {
  node: CanvasNode;
  sources: CanvasNode[];
  projectId: string;
  availableModels: Array<{ id: string; name: string }>;
  selectedModel: string;
  busy: boolean;
  locked: boolean;
  error: string;
  initialSmartBuildOpen?: boolean;
  onClose: () => void;
  onChange: (patch: Partial<CanvasNode>) => void;
  onUpdateScene: (patch: Partial<CanvasSpecializedSettings>) => void;
  onGenerateSmartScene: () => void;
  onCaptureToCanvas: (dataUrl: string) => void;
}

export function CanvasDirector3DModal({
  node, sources, availableModels, selectedModel, busy, locked, error,
  initialSmartBuildOpen = false, onClose, onChange, onUpdateScene, onGenerateSmartScene, onCaptureToCanvas,
}: CanvasDirector3DModalProps) {
  const { t } = useI18n();
  const objects = node.specialized?.objects ?? [];
  const yaw = node.specialized?.yaw ?? 35;
  const [pitch, setPitch] = useState(22);
  const [zoom, setZoom] = useState(1);
  const [pan, setPan] = useState({ x: 0, y: 0 });

  const [editMode, setEditMode] = useState<'edit' | 'preview'>('edit');
  const [viewportMode, setViewportMode] = useState<'director' | 'camera' | 'top'>('director');
  const [activeTool, setActiveTool] = useState<'select' | 'pan' | 'fly'>('select');
  const [aspectRatio, setAspectRatio] = useState<AspectOption>('Auto');
  const [showCompositionGrid, setShowCompositionGrid] = useState(false);
  const [splitPreview, setSplitPreview] = useState(false);
  const [showFrustum, setShowFrustum] = useState(true);
  const [showGrid, setShowGrid] = useState(true);
  const [viewMenuOpen, setViewMenuOpen] = useState(false);
  const [helpOpen, setHelpOpen] = useState(false);
  const [inspectorOpen, setInspectorOpen] = useState(false);
  const [smartBuildOpen, setSmartBuildOpen] = useState(initialSmartBuildOpen);
  const [drawingPath, setDrawingPath] = useState(false);
  const [pathPoints, setPathPoints] = useState<Array<{ x: number; z: number }>>([]);
  const [selectedIndex, setSelectedIndex] = useState(0);

  const [cameras, setCameras] = useState<CameraRig[]>(DEFAULT_CAMERAS);
  const [activeCamIndex, setActiveCamIndex] = useState(0);
  const activeCamera = cameras[activeCamIndex] || DEFAULT_CAMERAS[0];

  const [playing, setPlaying] = useState(false);
  const [currentFrame, setCurrentFrame] = useState(0);
  const [interpolation, setInterpolation] = useState<'linear' | 'smooth' | 'hold'>('linear');
  const [simpleBody, setSimpleBody] = useState(true);
  const [autoKey, setAutoKey] = useState(false);
  const [timelineZoom, setTimelineZoom] = useState(100);
  const fps = 24;
  const totalFrames = 359;

  const mainSvgRef = useRef<SVGSVGElement>(null);
  const dragRef = useRef<{ startX: number; startY: number; startYaw: number; startPitch: number; startPanX: number; startPanY: number; mode: 'orbit' | 'pan' } | null>(null);

  const linkedModel = sources.find(source => source.studioSubType === 'gen-3d' && /^https?:\/\//i.test(source.modelUrl || ''))?.modelUrl;
  const linkedPreviewUrl = useMemo(() => {
    const threeDSource = sources.find((s) => s.studioSubType === 'gen-3d' && (s.imageUrl || s.modelUrl));
    if (threeDSource?.imageUrl) return threeDSource.imageUrl;
    return sources.find((s) => s.imageUrl && !s.missingMedia)?.imageUrl;
  }, [sources]);

  useEffect(() => {
    if (!playing) return;
    const timer = window.setInterval(() => setCurrentFrame((prev) => (prev >= totalFrames ? 0 : prev + 1)), Math.round(1000 / fps));
    return () => window.clearInterval(timer);
  }, [playing]);

  useEffect(() => {
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key !== 'Escape') return;
      if (smartBuildOpen) setSmartBuildOpen(false);
      else onClose();
    };
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, [onClose, smartBuildOpen]);

  const effectiveYaw = viewportMode === 'camera' ? activeCamera.yaw : viewportMode === 'top' ? 0 : yaw;
  const effectivePitch = viewportMode === 'camera' ? activeCamera.pitch : viewportMode === 'top' ? 82 : pitch;

  const handleAddObject = (preset: 'cube' | 'character') => {
    if (locked || objects.length >= 24) return;
    const index = objects.length;
    const offset = (index % 5) * 1.4 - 2;
    const newObj: DirectorObject3D =
      preset === 'character'
        ? { label: `角色 ${index + 1}`, x: offset, z: 0, width: 0.9, height: 1.8, depth: 0.6, color: '#d2987a' }
        : { label: `方块 ${index + 1}`, x: offset, z: 0, width: 2, height: 2, depth: 2, color: PALETTE[index % PALETTE.length] };
    const next = [...objects, newObj];
    onUpdateScene({ objects: next });
    setSelectedIndex(next.length - 1);
  };

  const handleAddCamera = () => {
    const nextIdx = cameras.length + 1;
    setCameras((prev) => [...prev, { id: `cam-${nextIdx}`, yaw, pitch, fov: 45, distance: 8.5 }]);
    setActiveCamIndex(cameras.length);
  };

  const handleCaptureStage = async () => {
    if (!mainSvgRef.current) return;
    const raw = new XMLSerializer().serializeToString(mainSvgRef.current);
    const url = URL.createObjectURL(new Blob([raw], { type: 'image/svg+xml' }));
    try {
      const image = new Image();
      image.src = url;
      await image.decode();
      const canvas = document.createElement('canvas');
      canvas.width = 1280;
      canvas.height = 720;
      const ctx = canvas.getContext('2d');
      if (!ctx) return;
      ctx.drawImage(image, 0, 0, canvas.width, canvas.height);
      onCaptureToCanvas(canvas.toDataURL('image/png'));
    } finally {
      URL.revokeObjectURL(url);
    }
  };

  const modal = (
    <div
      data-director3d-workbench="" role="dialog" aria-modal="true" aria-label={t('canvasNodes.titles.director')}
      onMouseDown={(e) => e.stopPropagation()}
      onClick={(e) => e.stopPropagation()}
      onWheel={(e) => e.stopPropagation()}
      className="fixed inset-0 z-[270] flex flex-col overflow-hidden bg-[#060608] text-zinc-100 select-none"
    >
      {/* 顶部工作台导航栏 */}
      <header className="relative z-30 flex h-11 shrink-0 items-center justify-between border-b border-white/[0.08] bg-[#0e0f14]/95 px-3 text-xs backdrop-blur-xl">
        <div className="flex items-center gap-2">
          <button type="button" onClick={onClose} className="inline-flex items-center gap-1 rounded-lg border border-white/10 bg-white/[0.04] px-2.5 py-1 text-xs font-medium text-zinc-200 transition hover:bg-white/10 cursor-pointer">
            <ChevronLeft size={14} />
            <span>{t('common.back')}</span>
          </button>

          <div className="flex items-center rounded-lg border border-white/10 bg-black/40 p-0.5">
            {(['edit', 'preview'] as const).map((m) => (
              <button
                key={m}
                type="button"
                onClick={() => setEditMode(m)}
                className={`rounded-md px-2.5 py-1 text-[11px] font-medium transition cursor-pointer ${editMode === m ? 'bg-neutral-200 text-neutral-900' : 'text-zinc-400 hover:text-zinc-200'}`}
              >
                {m === 'edit' ? t('common.edit') : t('canvasNodes.threeD.preview')}
              </button>
            ))}
          </div>

          <span className="inline-flex items-center gap-1 rounded-md px-2 py-0.5 text-[11px] text-emerald-400/90">
            <Check size={12} />
            {t('canvasNodes.director.saved')}
          </span>
        </div>

        <div className="flex items-center rounded-xl border border-white/10 bg-[#15171e] p-0.5">
          {([
            { id: 'director', label: 'canvasNodes.director.directorView' },
            { id: 'camera', label: 'canvasNodes.director.cameraView' },
            { id: 'top', label: 'canvasNodes.director.topView' },
          ] as const).map((tab) => (
            <button
              key={tab.id}
              type="button"
              onClick={() => setViewportMode(tab.id)}
              className={`rounded-lg px-3 py-1 text-xs font-medium transition cursor-pointer ${viewportMode === tab.id ? 'bg-neutral-200 text-neutral-900 shadow-sm' : 'text-zinc-400 hover:text-zinc-200'}`}
            >
              {t(tab.label)}
            </button>
          ))}
        </div>

        <div className="flex items-center gap-1.5">
          <button
            type="button"
            onClick={() => setSmartBuildOpen((v) => !v)}
            className={`inline-flex items-center gap-1.5 rounded-lg border px-2.5 py-1 text-xs font-medium transition cursor-pointer ${smartBuildOpen ? 'border-neutral-300/50 bg-neutral-300/20 text-neutral-300' : 'border-white/10 bg-white/[0.04] text-zinc-200 hover:bg-white/10'}`}
          >
            <Sparkles size={13} className="text-amber-300" />
            <span>{t('canvasNodes.titles.smartBuild')}</span>
          </button>

          <button
            type="button"
            onClick={() => setSplitPreview((v) => !v)}
            className={`inline-flex items-center gap-1.5 rounded-lg border px-2.5 py-1 text-xs font-medium transition cursor-pointer ${splitPreview ? 'border-neutral-300/50 bg-neutral-300/20 text-neutral-300' : 'border-white/10 bg-white/[0.04] text-zinc-300 hover:bg-white/10'}`}
          >
            <Columns2 size={13} />
            <span>{t('canvasNodes.director.splitPreview')}</span>
          </button>

          <div className="relative">
            <button type="button" onClick={() => setViewMenuOpen((v) => !v)} className="inline-flex items-center gap-1 rounded-lg border border-white/10 bg-white/[0.04] px-2.5 py-1 text-xs font-medium text-zinc-300 transition hover:bg-white/10 cursor-pointer">
              <Eye size={13} />
              <span>{t('canvasNodes.director.view')}</span>
            </button>
            {viewMenuOpen && (
              <div className="absolute right-0 top-full z-40 mt-1.5 w-44 rounded-xl border border-white/15 bg-[#15171f] p-2 text-xs shadow-2xl">
                <label className="flex cursor-pointer items-center justify-between rounded-lg px-2 py-1.5 hover:bg-white/5">
                  <span>{t('canvasNodes.director.groundGrid')}</span>
                  <input type="checkbox" className="accent-neutral-300" checked={showGrid} onChange={(e) => setShowGrid(e.target.checked)} />
                </label>
                <label className="flex cursor-pointer items-center justify-between rounded-lg px-2 py-1.5 hover:bg-white/5">
                  <span>{t('canvasNodes.director.cameraFrustum')}</span>
                  <input type="checkbox" className="accent-neutral-300" checked={showFrustum} onChange={(e) => setShowFrustum(e.target.checked)} />
                </label>
              </div>
            )}
          </div>

          <button type="button" onClick={() => setHelpOpen((v) => !v)} className="inline-flex items-center gap-1 rounded-lg border border-white/10 bg-white/[0.04] px-2.5 py-1 text-xs font-medium text-zinc-300 transition hover:bg-white/10 cursor-pointer">
            <HelpCircle size={13} />
            <span>{t('canvasNodes.director.help')}</span>
          </button>
        </div>
      </header>

      <DirectorStageWorkspace
        node={node} locked={locked} busy={busy} error={error}
        availableModels={availableModels} selectedModel={selectedModel} onChange={onChange} onUpdateScene={onUpdateScene}
        onGenerateSmartScene={onGenerateSmartScene} objects={objects} yaw={yaw} pitch={pitch}
        zoom={zoom} pan={pan} activeCamera={activeCamera} cameras={cameras}
        activeCamIndex={activeCamIndex} activeTool={activeTool} aspectRatio={aspectRatio} selectedIndex={selectedIndex}
        effectivePitch={effectivePitch} effectiveYaw={effectiveYaw} pathPoints={pathPoints} linkedModel={linkedModel}
        linkedPreviewUrl={linkedPreviewUrl} drawingPath={drawingPath} viewportMode={viewportMode} showCompositionGrid={showCompositionGrid}
        splitPreview={splitPreview} showFrustum={showFrustum} showGrid={showGrid} inspectorOpen={inspectorOpen}
        smartBuildOpen={smartBuildOpen} helpOpen={helpOpen} handleAddObject={handleAddObject} handleAddCamera={handleAddCamera}
        handleCaptureStage={handleCaptureStage} mainSvgRef={mainSvgRef} dragRef={dragRef} setPitch={setPitch}
        setZoom={setZoom} setPan={setPan} setActiveCamIndex={setActiveCamIndex} setSelectedIndex={setSelectedIndex}
        setActiveTool={setActiveTool} setAspectRatio={setAspectRatio} setShowCompositionGrid={setShowCompositionGrid} setShowFrustum={setShowFrustum}
        setInspectorOpen={setInspectorOpen} setSmartBuildOpen={setSmartBuildOpen} setHelpOpen={setHelpOpen} setDrawingPath={setDrawingPath}
        setPathPoints={setPathPoints} setCameras={setCameras}
      />

      {/* 底部时间轴控制栏 */}
      <footer className="relative z-30 flex h-11 shrink-0 items-center justify-between gap-3 border-t border-white/[0.08] bg-[#0c0d12]/95 px-3 text-[11px] text-zinc-300">
        <div className="flex items-center gap-2">
          <button type="button" aria-label={playing ? t('canvasNodes.tools.pause') : t('canvasNodes.tools.play')} onClick={() => setPlaying((v) => !v)} className="flex h-7 w-7 items-center justify-center rounded-lg bg-white/[0.06] text-white hover:bg-white/15 cursor-pointer">
            {playing ? <Pause size={13} /> : <Play size={13} />}
          </button>
          <button type="button" aria-label={t('canvasNodes.director.prevFrame')} onClick={() => setCurrentFrame((f) => Math.max(0, f - 1))} className="flex h-6 w-6 items-center justify-center rounded text-zinc-400 hover:bg-white/10 hover:text-white cursor-pointer">
            <ChevronLeft size={13} />
          </button>
          <button type="button" aria-label={t('canvasNodes.director.nextFrame')} onClick={() => setCurrentFrame((f) => Math.min(totalFrames, f + 1))} className="flex h-6 w-6 items-center justify-center rounded text-zinc-400 hover:bg-white/10 hover:text-white cursor-pointer">
            <ChevronRight size={13} />
          </button>
          <span className="font-mono text-xs text-zinc-200">{formatTimecode(currentFrame, fps)}</span>

          <div className="ml-1 flex items-center rounded-lg border border-white/10 bg-black/40 p-0.5">
            {([
              { id: 'linear', label: 'canvasNodes.director.linear' },
              { id: 'smooth', label: 'canvasNodes.director.smooth' },
              { id: 'hold', label: 'canvasNodes.director.hold' },
            ] as const).map((item) => (
              <button
                key={item.id}
                type="button"
                onClick={() => setInterpolation(item.id)}
                className={`rounded px-2 py-0.5 text-[10px] transition cursor-pointer ${interpolation === item.id ? 'bg-neutral-200 text-neutral-900' : 'text-zinc-400 hover:text-zinc-200'}`}
              >
                {t(item.label)}
              </button>
            ))}
          </div>

          <button type="button" onClick={() => void handleCaptureStage()} className="inline-flex items-center gap-1 rounded-lg border border-white/10 bg-white/[0.04] px-2 py-1 text-[10px] text-zinc-300 hover:bg-white/10 cursor-pointer">
            <Download size={11} />
            <span>{t('assets.video')}</span>
          </button>

          <button type="button" onClick={() => setSimpleBody((v) => !v)} className={`rounded-lg border px-2 py-1 text-[10px] transition cursor-pointer ${simpleBody ? 'border-neutral-300/40 bg-neutral-300/15 text-neutral-300' : 'border-white/10 bg-white/[0.04] text-zinc-400'}`}>
            {t('canvasNodes.director.simplifiedActor')}
          </button>
        </div>

        <div className="flex min-w-[140px] flex-1 items-center gap-2 px-2">
          <input type="range" aria-label={t('canvasNodes.director.framePosition')} min={0} max={totalFrames} value={currentFrame} onChange={(e) => setCurrentFrame(Number(e.target.value))} className="h-1.5 w-full cursor-pointer accent-neutral-300" />
        </div>

        <div className="flex items-center gap-2.5 text-[11px] text-zinc-400">
          <span>FPS {fps}</span>
          <span>{t('canvasNodes.director.duration')}</span>
          <button type="button" onClick={() => setAutoKey((v) => !v)} className={`rounded-md border px-2 py-0.5 text-[10px] transition cursor-pointer ${autoKey ? 'border-amber-400/50 bg-amber-500/20 text-amber-200' : 'border-white/10 text-zinc-400 hover:text-white'}`}>
            {t('canvasNodes.video.autoK')}
          </button>
          <span className="font-mono text-zinc-300">{currentFrame} / {totalFrames}</span>
          <div className="flex items-center gap-1">
            <button type="button" onClick={() => setTimelineZoom((z) => Math.max(50, z - 25))} className="px-1 text-zinc-400 hover:text-white cursor-pointer">-</button>
            <span className="w-9 text-center font-mono text-[10px]">{timelineZoom}%</span>
            <button type="button" onClick={() => setTimelineZoom((z) => Math.min(200, z + 25))} className="px-1 text-zinc-400 hover:text-white cursor-pointer">+</button>
          </div>
        </div>
      </footer>
    </div>
  );

  return typeof document !== 'undefined' ? createPortal(modal, document.body) : modal;
}
