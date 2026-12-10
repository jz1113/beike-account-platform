import { useI18n } from '@client/shared/i18n';
import { useCallback, useEffect, useRef, useState } from 'react';
import { createPortal } from 'react-dom';
import { Eye, EyeOff, RotateCcw, Sun, X } from 'lucide-react';
import { proxyMediaUrl } from '@client/shared/api/apiClient';
import { ViewfinderOverlay, LightControlPopover } from "./CanvasThreeDViewerControls";
import type { ThreeDViewerLights, CanvasThreeDViewerModalProps, ViewfinderRatio } from "./CanvasThreeDViewerControls";

export type { ThreeDViewerLights, ViewfinderRatio, CanvasThreeDViewerModalProps } from "./CanvasThreeDViewerControls";

const DEFAULT_THREE_D_LIGHTS: ThreeDViewerLights = {
  ambient: 1.4,
  key: 2.2,
  fill: 0.9,
  exposure: 1.3,
  background: '#000000',
};

type DisposableResource = { dispose?: () => void };
type DisposableMaterial = DisposableResource & Record<string, unknown>;

function disposeThreeMaterial(material: DisposableMaterial) {
  for (const value of Object.values(material)) {
    if (value && typeof value === 'object' && 'isTexture' in value && typeof (value as DisposableResource).dispose === 'function') {
      (value as DisposableResource).dispose?.();
    }
  }
  material.dispose?.();
}

function disposeThreeObject(root: { traverse: (cb: (child: unknown) => void) => void }) {
  root.traverse((child) => {
    const meshLike = child as {
      geometry?: DisposableResource;
      material?: DisposableMaterial | DisposableMaterial[];
    };
    meshLike.geometry?.dispose?.();
    if (Array.isArray(meshLike.material)) {
      for (const item of meshLike.material) disposeThreeMaterial(item);
    } else if (meshLike.material) {
      disposeThreeMaterial(meshLike.material);
    }
  });
}

export function CanvasThreeDViewerModal({
  node,
  onClose,
  onCaptureToCanvas,
  onImportToDirector,
}: CanvasThreeDViewerModalProps) {
  const { t } = useI18n();
  const [lights, setLights] = useState<ThreeDViewerLights>(DEFAULT_THREE_D_LIGHTS);
  const [viewfinderActive, setViewfinderActive] = useState(false);
  const [ratio, setRatio] = useState<ViewfinderRatio>('16:9');
  const [lightOpen, setLightOpen] = useState(false);
  const [capturing, setCapturing] = useState(false);

  const stageHostRef = useRef<HTMLDivElement>(null);
  const webglCanvasRef = useRef<HTMLCanvasElement | null>(null);
  const fallbackImgRef = useRef<HTMLImageElement | null>(null);
  const resetCameraRef = useRef<(() => void) | null>(null);
  const lightsHandlerRef = useRef<((next: ThreeDViewerLights) => void) | null>(null);
  const lightsRef = useRef(lights);
  lightsRef.current = lights;

  // Interactive fallback orbit state when only imageUrl is available or GLB fails CORS
  const [fallbackTransform, setFallbackTransform] = useState({ yaw: -16, pitch: 8, scale: 1, panX: 0, panY: 0 });
  const [webglReady, setWebglReady] = useState(false);
  const dragRef = useRef<{ mode: 'rotate' | 'pan'; startX: number; startY: number; yaw: number; pitch: number; panX: number; panY: number } | null>(null);

  useEffect(() => {
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === 'Escape') {
        event.stopPropagation();
        onClose();
      }
    };
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, [onClose]);

  useEffect(() => {
    lightsHandlerRef.current?.(lights);
  }, [lights]);

  useEffect(() => {
    const host = stageHostRef.current;
    const url = node.modelUrl;
    if (!host || !url || !/^https?:\/\//i.test(url)) {
      setWebglReady(false);
      return;
    }

    const controller = new AbortController();
    const { signal } = controller;
    let gltfScene: { traverse: (cb: (child: unknown) => void) => void } | null = null;
    let scene: { clear: () => void } | null = null;
    let renderer: { dispose: () => void; forceContextLoss: () => void; domElement: HTMLCanvasElement } | null = null;
    let controls: { removeEventListener: (type: 'change', listener: () => void) => void; dispose: () => void } | null = null;
    let observer: ResizeObserver | null = null;
    let drawFn: (() => void) | null = null;

    const disposeResources = () => {
      if (observer) {
        observer.disconnect();
        observer = null;
      }
      if (controls) {
        if (drawFn) controls.removeEventListener('change', drawFn);
        controls.dispose();
        controls = null;
      }
      if (gltfScene) {
        disposeThreeObject(gltfScene);
        gltfScene = null;
      }
      if (scene) {
        scene.clear();
        scene = null;
      }
      if (renderer) {
        renderer.dispose();
        renderer.forceContextLoss();
        renderer.domElement.remove();
        renderer = null;
      }
      webglCanvasRef.current = null;
      lightsHandlerRef.current = null;
      resetCameraRef.current = null;
      drawFn = null;
    };

    const setup = async () => {
      const [three, { GLTFLoader }, { OrbitControls }] = await Promise.all([
        import('three'),
        import('three/addons/loaders/GLTFLoader.js'),
        import('three/addons/controls/OrbitControls.js'),
      ]);
      signal.throwIfAborted();
      const response = await fetch(url, { signal, credentials: 'omit' });
      if (!response.ok) throw new Error('模型文件无法读取');
      const buffer = await response.arrayBuffer();
      signal.throwIfAborted();

      const gltf = await new GLTFLoader().parseAsync(buffer, '');
      gltfScene = gltf.scene;
      signal.throwIfAborted();

      const bounds = new three.Box3().setFromObject(gltf.scene);
      const sizeVec = bounds.getSize(new three.Vector3());
      const scale = sizeVec.length();
      if (!Number.isFinite(scale) || scale <= 0) throw new Error('GLB 无有效网格');

      const nextRenderer = new three.WebGLRenderer({ antialias: true, preserveDrawingBuffer: true, alpha: false });
      renderer = nextRenderer;
      nextRenderer.setPixelRatio(Math.min(window.devicePixelRatio || 1, 2));
      nextRenderer.toneMapping = three.ACESFilmicToneMapping;
      nextRenderer.domElement.className = 'block h-full w-full touch-none';
      webglCanvasRef.current = nextRenderer.domElement;

      const initialLights = lightsRef.current;
      const nextScene = new three.Scene();
      scene = nextScene;
      const ambientLight = new three.HemisphereLight(0xffffff, 0x5c5b66, initialLights.ambient);
      const keyLight = new three.DirectionalLight(0xffffff, initialLights.key);
      keyLight.position.set(3.5, 5, 4);
      const fillLight = new three.DirectionalLight(0xdbeafe, initialLights.fill);
      fillLight.position.set(-3.5, 2, -3);
      nextScene.add(gltf.scene, ambientLight, keyLight, fillLight);

      const center = bounds.getCenter(new three.Vector3());
      const camera = new three.PerspectiveCamera(36, 1, scale / 100, scale * 100);
      const defaultPos = center.clone().add(new three.Vector3(scale * 0.95, scale * 0.45, scale * 1.55));
      camera.position.copy(defaultPos);

      const nextControls = new OrbitControls(camera, nextRenderer.domElement);
      controls = nextControls;
      nextControls.target.copy(center);
      nextControls.enableDamping = true;
      nextControls.dampingFactor = 0.08;
      nextControls.update();

      const draw = () => nextRenderer.render(nextScene, camera);
      drawFn = draw;

      lightsHandlerRef.current = (nextLights) => {
        ambientLight.intensity = nextLights.ambient;
        keyLight.intensity = nextLights.key;
        fillLight.intensity = nextLights.fill;
        nextRenderer.toneMappingExposure = nextLights.exposure;
        nextRenderer.setClearColor(nextLights.background || '#000000');
        draw();
      };
      lightsHandlerRef.current(initialLights);

      resetCameraRef.current = () => {
        camera.position.copy(defaultPos);
        nextControls.target.copy(center);
        nextControls.update();
        draw();
      };

      const resize = () => {
        const w = Math.max(1, host.clientWidth);
        const h = Math.max(1, host.clientHeight);
        nextRenderer.setSize(w, h, false);
        camera.aspect = w / h;
        camera.updateProjectionMatrix();
        draw();
      };

      signal.throwIfAborted();
      host.innerHTML = '';
      host.appendChild(nextRenderer.domElement);
      nextControls.addEventListener('change', draw);
      observer = new ResizeObserver(resize);
      observer.observe(host);
      resize();
      setWebglReady(true);
    };

    void setup().catch(() => {
      disposeResources();
      if (!signal.aborted) {
        setWebglReady(false);
      }
    });

    return () => {
      controller.abort();
      disposeResources();
    };
  }, [node.modelUrl]);

  const handleResetView = useCallback(() => {
    if (resetCameraRef.current) {
      resetCameraRef.current();
    } else {
      setFallbackTransform({ yaw: -16, pitch: 8, scale: 1, panX: 0, panY: 0 });
    }
  }, []);

  const handleCapture = useCallback(
    async (frameRect: DOMRect) => {
      if (capturing) return;
      setCapturing(true);
      try {
        const outCanvas = document.createElement('canvas');
        const outW = Math.max(320, Math.round(frameRect.width * 2));
        const outH = Math.max(240, Math.round(frameRect.height * 2));
        outCanvas.width = outW;
        outCanvas.height = outH;
        const ctx = outCanvas.getContext('2d');
        if (!ctx) return;

        ctx.fillStyle = lights.background || '#000000';
        ctx.fillRect(0, 0, outW, outH);

        const webglCanvas = webglCanvasRef.current;
        if (webglCanvas && webglReady) {
          const canvasRect = webglCanvas.getBoundingClientRect();
          const scaleX = webglCanvas.width / Math.max(1, canvasRect.width);
          const scaleY = webglCanvas.height / Math.max(1, canvasRect.height);
          const sx = Math.max(0, (frameRect.left - canvasRect.left) * scaleX);
          const sy = Math.max(0, (frameRect.top - canvasRect.top) * scaleY);
          const sw = Math.min(webglCanvas.width - sx, frameRect.width * scaleX);
          const sh = Math.min(webglCanvas.height - sy, frameRect.height * scaleY);
          if (sw > 0 && sh > 0) {
            ctx.drawImage(webglCanvas, sx, sy, sw, sh, 0, 0, outW, outH);
          }
        } else if (fallbackImgRef.current) {
          const img = fallbackImgRef.current;
          const aspect = (img.naturalWidth || 512) / (img.naturalHeight || 512);
          const drawH = outH * 0.78 * fallbackTransform.scale;
          const drawW = drawH * aspect;
          ctx.save();
          ctx.translate(outW / 2 + fallbackTransform.panX, outH / 2 + fallbackTransform.panY);
          ctx.filter = `brightness(${(lights.exposure * (0.45 + lights.key * 0.22 + lights.ambient * 0.12)).toFixed(2)})`;
          ctx.drawImage(img, -drawW / 2, -drawH / 2, drawW, drawH);
          ctx.restore();
        }

        const dataUrl = outCanvas.toDataURL('image/png');
        onCaptureToCanvas(dataUrl, outW, outH, ratio);
        onClose();
      } catch (err) {
        console.warn('[CanvasThreeDViewerModal] 截屏失败:', err);
      } finally {
        setCapturing(false);
      }
    },
    [capturing, fallbackTransform, lights, onCaptureToCanvas, onClose, ratio, webglReady],
  );

  const previewImgUrl = node.imageUrl ? proxyMediaUrl(node.imageUrl) || node.imageUrl : '';
  const brightnessFilter = (lights.exposure * (0.45 + lights.key * 0.18 + lights.ambient * 0.12)).toFixed(2);

  const modalContent = (
    <div
      data-testid="three-d-fullscreen-modal"
      style={{ background: lights.background || '#050505' }}
      onMouseDown={(e) => e.stopPropagation()}
      onClick={(e) => e.stopPropagation()}
      onWheel={(e) => e.stopPropagation()}
      className="fixed inset-0 z-[260] overflow-hidden text-white select-none"
    >
      {/* 3D 渲染视口 */}
      <div
        className="relative h-full w-full cursor-grab active:cursor-grabbing"
        onPointerDown={(event) => {
          if (webglReady) return;
          const mode = event.button === 2 || event.button === 1 ? 'pan' : 'rotate';
          event.currentTarget.setPointerCapture(event.pointerId);
          dragRef.current = {
            mode,
            startX: event.clientX,
            startY: event.clientY,
            yaw: fallbackTransform.yaw,
            pitch: fallbackTransform.pitch,
            panX: fallbackTransform.panX,
            panY: fallbackTransform.panY,
          };
        }}
        onPointerMove={(event) => {
          const drag = dragRef.current;
          if (!drag || webglReady) return;
          const dx = event.clientX - drag.startX;
          const dy = event.clientY - drag.startY;
          if (drag.mode === 'pan') {
            setFallbackTransform((prev) => ({ ...prev, panX: drag.panX + dx, panY: drag.panY + dy }));
          } else {
            setFallbackTransform((prev) => ({
              ...prev,
              yaw: drag.yaw + dx * 0.45,
              pitch: Math.max(-65, Math.min(65, drag.pitch - dy * 0.35)),
            }));
          }
        }}
        onPointerUp={() => {
          dragRef.current = null;
        }}
        onContextMenu={(e) => e.preventDefault()}
        onWheel={(event) => {
          if (webglReady) return;
          const delta = event.deltaY < 0 ? 1.08 : 0.92;
          setFallbackTransform((prev) => ({
            ...prev,
            scale: Math.max(0.4, Math.min(2.8, Number((prev.scale * delta).toFixed(3)))),
          }));
        }}
      >
        <div ref={stageHostRef} className={`h-full w-full ${webglReady ? 'block' : 'hidden'}`} />
        {!webglReady && (
          <div
            className="flex h-full w-full items-center justify-center"
            style={{ perspective: '1100px' }}
          >
            {previewImgUrl ? (
              <img
                ref={fallbackImgRef}
                src={previewImgUrl}
                alt={node.title || t('canvasNodes.threeD.viewer')}
                crossOrigin="anonymous"
                draggable={false}
                style={{
                  transform: `translate3d(${fallbackTransform.panX}px, ${fallbackTransform.panY}px, 0) scale(${fallbackTransform.scale}) rotateX(${fallbackTransform.pitch}deg) rotateY(${fallbackTransform.yaw}deg)`,
                  filter: `brightness(${brightnessFilter}) drop-shadow(0 28px 48px rgba(0,0,0,0.65))`,
                }}
                className="max-h-[72vh] max-w-[72vw] object-contain transition-transform duration-75 pointer-events-none"
              />
            ) : (
              <div
                style={{
                  transform: `translate3d(${fallbackTransform.panX}px, ${fallbackTransform.panY}px, 0) scale(${fallbackTransform.scale}) rotateX(${fallbackTransform.pitch}deg) rotateY(${fallbackTransform.yaw}deg)`,
                }}
                className="flex h-56 w-56 items-center justify-center rounded-3xl border border-white/20 bg-gradient-to-br from-zinc-700/60 via-zinc-800/80 to-zinc-950 shadow-2xl"
              >
                <span className="text-sm font-semibold text-white/75">{node.title || t('canvasNodes.threeD.model')}</span>
              </div>
            )}
          </div>
        )}
      </div>

      {/* 顶部栏：关闭按钮 + 拖拽旋转提示胶囊 */}
      <div className="pointer-events-none absolute inset-x-3 top-3 z-20 flex items-center justify-between gap-3">
        <button
          type="button"
          onClick={onClose}
          aria-label={viewfinderActive ? t('canvasNodes.threeD.closeViewfinder') : t('common.close')}
          className="pointer-events-auto inline-flex h-8 w-8 items-center justify-center rounded-full border border-white/15 bg-black/55 text-white/75 backdrop-blur-md transition hover:bg-white/14 hover:text-white cursor-pointer"
        >
          <X size={15} />
        </button>
        <div className="rounded-full border border-white/10 bg-black/50 px-3 py-1 text-[11px] text-white/60 backdrop-blur-md">
          {t('canvasNodes.threeD.viewerHint')}
        </div>
        <div className="w-8" />
      </div>

      {/* 取景器遮罩与比例拍照栏 */}
      {viewfinderActive && (
        <ViewfinderOverlay
          ratio={ratio}
          capturing={capturing}
          onRatioChange={setRatio}
          onCapture={(rect) => void handleCapture(rect)}
        />
      )}

      {/* 光源调节弹窗 */}
      {lightOpen && (
        <LightControlPopover
          lights={lights}
          onChange={setLights}
          onReset={() => setLights(DEFAULT_THREE_D_LIGHTS)}
          onClose={() => setLightOpen(false)}
        />
      )}

      {/* 底部控制栏 */}
      <div className="pointer-events-none absolute inset-x-3 bottom-3 z-20 flex items-center justify-between gap-2">
        <button
          type="button"
          onClick={handleResetView}
          aria-label={t('canvasNodes.threeD.resetView')}
          title={t('canvasNodes.threeD.resetView')}
          className="pointer-events-auto inline-flex h-9 w-9 items-center justify-center rounded-full border border-white/15 bg-black/65 text-white/80 backdrop-blur-md transition hover:bg-white/14 hover:text-white cursor-pointer"
        >
          <RotateCcw size={15} />
        </button>

        <div className="pointer-events-auto flex items-center gap-2">
          <button
            type="button"
            onClick={() => setViewfinderActive((v) => !v)}
            className={`inline-flex items-center gap-1.5 rounded-full border px-3.5 py-2 text-xs font-medium backdrop-blur-md transition cursor-pointer ${
              viewfinderActive
                ? 'border-white/30 bg-white/16 text-white'
                : 'border-white/15 bg-black/65 text-white/85 hover:bg-white/12'
            }`}
          >
            {viewfinderActive ? <EyeOff size={14} /> : <Eye size={14} />}
            {t('canvasNodes.threeD.viewfinder')}
          </button>

          <button
            type="button"
            data-three-d-light-toggle=""
            onClick={() => setLightOpen((v) => !v)}
            className={`inline-flex items-center gap-1.5 rounded-full border px-3.5 py-2 text-xs font-medium backdrop-blur-md transition cursor-pointer ${
              lightOpen
                ? 'border-white/30 bg-white/16 text-white'
                : 'border-white/15 bg-black/65 text-white/85 hover:bg-white/12'
            }`}
          >
            <Sun size={14} />
            {t('canvasNodes.threeD.lights')}
          </button>

          <button
            type="button"
            onClick={() => {
              onImportToDirector();
              onClose();
            }}
            className="inline-flex items-center gap-1.5 rounded-full border border-white/18 bg-black/70 px-3.5 py-2 text-xs font-medium text-white/90 backdrop-blur-md transition hover:border-white/30 hover:bg-white/14 cursor-pointer"
          >
            {t('canvasNodes.threeD.importDirector')}
          </button>
        </div>

        <div className="w-9" />
      </div>
    </div>
  );

  return typeof document !== 'undefined' ? createPortal(modalContent, document.body) : modalContent;
}
