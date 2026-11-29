import { useCanvasNodeIssue } from '../CanvasNodeIssue';
import { useI18n } from '@client/shared/i18n';
import { type ServiceMessage } from '@client/shared/i18n/serviceError';
import { canvasNodeTitle } from "../../application/canvasNodeTitle";
import { useEffect, useRef, useState } from 'react';
import { Camera, Globe2, Grid2X2 } from 'lucide-react';
import { proxyMediaUrl } from '@client/shared/api/apiClient';
import { mediaData } from "../../application/canvasNodeFactory";
import { useCanvasStore } from '../../store/useCanvasStore';
import type { CanvasNode } from '../../model/types';

export const specializedButton = 'rounded-lg border border-black/10 px-2.5 py-1.5 text-xs hover:bg-black/5 disabled:opacity-40 dark:border-white/10 dark:hover:bg-white/10';
export const specializedSurface = 'flex flex-col gap-2 rounded-xl border border-black/10 bg-white p-3 text-slate-800 dark:border-white/10 dark:bg-[#202022] dark:text-zinc-200';

export type PriorityNodeProps = {
  node: CanvasNode;
  sources: CanvasNode[];
  projectId: string;
  selected?: boolean;
  onChange: (patch: Partial<CanvasNode>) => void;
};

export const imageData = (url: string, signal: AbortSignal) => mediaData(url, 'image', signal);

export function CanvasModelPreview({ url, className = '' }: { url: string; className?: string }) {
  const { t } = useI18n();
  const surface = useRef<HTMLDivElement>(null);
  const [status, setStatus] = useState<'loading' | 'ready' | 'error'>('loading');

  useEffect(() => {
    const target = surface.current;
    if (!target || !/^https:\/\//i.test(url)) return;
    const controller = new AbortController();
    const { signal } = controller;
    let cleanup: (() => void) | undefined;
    setStatus('loading');
    const setup = async () => {
      const [three, { GLTFLoader }, { OrbitControls }] = await Promise.all([
        import('three'), import('three/addons/loaders/GLTFLoader.js'), import('three/addons/controls/OrbitControls.js'),
      ]);
      signal.throwIfAborted();
      const response = await fetch(url, { signal, credentials: 'omit', redirect: 'error' });
      if (!response.ok) throw new Error('模型文件无法读取');
      const length = Number(response.headers.get('content-length'));
      if (length > 64 * 1024 * 1024) throw new Error('模型文件太大');
      const buffer = await response.arrayBuffer();
      if (buffer.byteLength > 64 * 1024 * 1024 || new DataView(buffer).getUint32(0, true) !== 0x46546c67) throw new Error('GLB 文件无效或过大');
      signal.throwIfAborted();
      const manager = new three.LoadingManager();
      manager.setURLModifier(asset => {
        if (!/^(blob:|data:)/i.test(asset)) throw new Error('GLB 包含外部资源');
        return asset;
      });
      const gltf = await new GLTFLoader(manager).parseAsync(buffer, '');
      const releaseModel = () => gltf.scene.traverse(object => {
        if (!(object instanceof three.Mesh)) return;
        object.geometry.dispose();
        const materials = Array.isArray(object.material) ? object.material : [object.material];
        for (const material of materials) {
          for (const texture of Object.values(material)) if (texture instanceof three.Texture) texture.dispose();
          material.dispose();
        }
      });
      cleanup = releaseModel;
      signal.throwIfAborted();
      const bounds = new three.Box3().setFromObject(gltf.scene);
      const scale = bounds.getSize(new three.Vector3()).length();
      if (!Number.isFinite(scale) || scale <= 0) throw new Error('GLB 中无可显示的网格');
      const renderer = new three.WebGLRenderer({ antialias: true });
      renderer.setPixelRatio(Math.min(window.devicePixelRatio || 1, 2));
      renderer.setClearColor('#18191c');
      renderer.domElement.className = 'block size-full touch-none';
      const scene = new three.Scene();
      scene.add(gltf.scene, new three.HemisphereLight(0xffffff, 0x7b7391, 2.2));
      const light = new three.DirectionalLight(0xffffff, 2.3);
      light.position.set(3, 5, 4);
      scene.add(light);
      const center = bounds.getCenter(new three.Vector3());
      const camera = new three.PerspectiveCamera(36, 1, scale / 100, scale * 100);
      camera.position.copy(center).add(new three.Vector3(scale, scale * 0.6, scale * 1.6));
      const controls = new OrbitControls(camera, renderer.domElement);
      controls.target.copy(center);
      controls.update();
      const draw = () => renderer.render(scene, camera);
      const resize = () => {
        const width = Math.max(1, target.clientWidth);
        const height = Math.max(1, target.clientHeight);
        renderer.setSize(width, height, false);
        camera.aspect = width / height;
        camera.updateProjectionMatrix();
        draw();
      };
      target.append(renderer.domElement);
      controls.addEventListener('change', draw);
      const observer = new ResizeObserver(resize);
      observer.observe(target);
      cleanup = () => {
        observer.disconnect();
        controls.dispose();
        releaseModel();
        renderer.dispose();
        renderer.forceContextLoss();
        renderer.domElement.remove();
      };
      resize();
      setStatus('ready');
    };
    void setup().catch(() => {
      cleanup?.();
      cleanup = undefined;
      if (!signal.aborted) setStatus('error');
    });
    return () => { controller.abort(); cleanup?.(); cleanup = undefined; };
  }, [url]);

  return <div className={`relative min-h-28 shrink-0 overflow-hidden rounded-lg bg-[#18191c] text-white ${className}`} data-model-status={status}
    onMouseDown={event => event.stopPropagation()} onWheel={event => event.stopPropagation()}>
    <div ref={surface} role="img" aria-label={t('canvasNodes.tools.rotatePreview')} className="absolute inset-0" />
    {status !== 'ready' && <p className="absolute inset-0 grid place-items-center px-2 text-center text-[11px] text-white/65">{status === 'loading' ? t('canvasNodes.tools.loadModel') : t('canvasNodes.tools.modelUnavailable')}</p>}
  </div>;
}

const rad = Math.PI / 180;

function renderView(canvas: HTMLCanvasElement, source: ImageData, yaw: number, pitch: number, fov: number) {
  const context = canvas.getContext('2d');
  if (!context) return;
  const { width, height } = canvas;
  const frame = context.createImageData(width, height);
  const focal = width / (2 * Math.tan(fov * rad / 2));
  const sinPitch = Math.sin(pitch * rad), cosPitch = Math.cos(pitch * rad);
  for (let y = 0; y < height; y++) {
    const vertical = (height / 2 - y - 0.5) / focal;
    const worldY = vertical * cosPitch + sinPitch;
    const worldZ = cosPitch - vertical * sinPitch;
    for (let x = 0; x < width; x++) {
      const worldX = (x + 0.5 - width / 2) / focal;
      const longitude = Math.atan2(worldX, worldZ) + yaw * rad;
      const latitude = Math.atan2(worldY, Math.hypot(worldX, worldZ));
      const u = ((longitude / (2 * Math.PI) + 0.5) % 1 + 1) % 1;
      const v = Math.min(source.height - 1, Math.floor((0.5 - latitude / Math.PI) * source.height));
      const input = (v * source.width + Math.floor(u * source.width)) * 4;
      const output = (y * width + x) * 4;
      frame.data[output] = source.data[input];
      frame.data[output + 1] = source.data[input + 1];
      frame.data[output + 2] = source.data[input + 2];
      frame.data[output + 3] = source.data[input + 3];
    }
  }
  context.putImageData(frame, 0, 0);
}

export function CanvasPanoramaNode({ node, sources, projectId, onChange }: PriorityNodeProps) {
  const { t } = useI18n();
  const [pixels, setPixels] = useState<ImageData>();
  const [failure, setError] = useState<ServiceMessage>();
  const error = failure ? t(failure.key, failure.params) : '';
  useCanvasNodeIssue(failure);
  const [draft, setDraft] = useState<{ yaw: number; pitch: number }>();
  const canvas = useRef<HTMLCanvasElement>(null);
  const drag = useRef<{ x: number; y: number; yaw: number; pitch: number; next?: { yaw: number; pitch: number } }>(null);
  const source = sources.find(item => item.imageUrl && !item.missingMedia)?.imageUrl;
  const settings = node.specialized;
  const yaw = draft?.yaw ?? settings?.yaw ?? 0;
  const pitch = draft?.pitch ?? settings?.pitch ?? 0;
  const fov = settings?.fov ?? 80;

  useEffect(() => {
    setPixels(undefined);
    setError(undefined);
    if (!source) return;
    let alive = true;
    const image = new Image();
    image.crossOrigin = 'anonymous';
    image.src = proxyMediaUrl(source);
    void image.decode().then(() => {
      if (!alive) return;
      const texture = document.createElement('canvas');
      const scale = Math.min(1, 4096 / Math.max(image.naturalWidth, image.naturalHeight));
      texture.width = Math.max(1, Math.round(image.naturalWidth * scale));
      texture.height = Math.max(1, Math.round(image.naturalHeight * scale));
      const context = texture.getContext('2d', { willReadFrequently: true });
      if (!context) throw new Error('全景画布不可用');
      context.drawImage(image, 0, 0, texture.width, texture.height);
      setPixels(context.getImageData(0, 0, texture.width, texture.height));
    }).catch(() => { if (alive) setError({ key: 'serviceErrors.panoramaRead' }); });
    return () => { alive = false; };
  }, [source]);

  useEffect(() => {
    if (!pixels || !canvas.current) return;
    const frame = requestAnimationFrame(() => {
      if (canvas.current) renderView(canvas.current, pixels, yaw, pitch, fov);
    });
    return () => cancelAnimationFrame(frame);
  }, [pixels, yaw, pitch, fov]);

  const saveViews = (four: boolean) => {
    if (!pixels || node.layerLocked) return;
    const output = document.createElement('canvas');
    output.width = 640;
    output.height = 360;
    const state = useCanvasStore.getState();
    const urls = (four ? [0, 90, 180, 270] : [0]).map(offset => {
      renderView(output, pixels, yaw + offset, pitch, fov);
      return output.toDataURL('image/png');
    });
    onChange({ imageUrl: urls[0], resultWidth: 640, resultHeight: 360 });
    urls.forEach((imageUrl, index) => state.addNode(projectId, {
      type: 'image', title: four ? `全景 · 角${index + 1}` : '全景截图', imageUrl,
      x: node.x + node.width + 64 + (index % 2) * 290, y: node.y + Math.floor(index / 2) * 190,
      width: 256, height: 144, resultWidth: 640, resultHeight: 360, referenceNodeIds: [node.id],
    }));
  };

  const finish = () => {
    if (drag.current?.next) onChange({ specialized: { ...settings, ...drag.current.next } });
    drag.current = null;
    setDraft(undefined);
  };

  return <section aria-label={canvasNodeTitle(node, t)} className={specializedSurface} style={{ height: node.height }}>
    <header className="flex items-center gap-2 text-xs font-semibold"><Globe2 size={15} className="text-[#d2987a]" />{canvasNodeTitle(node, t)}</header>
    <div className="relative flex min-h-0 flex-1 items-center justify-center overflow-hidden rounded-lg bg-[#19191c] text-xs text-zinc-300">
      {pixels ? <canvas ref={canvas} width={400} height={225} role="img" aria-label={t('canvasNodes.tools.panorama')}
        className="h-full w-full touch-none cursor-grab object-contain active:cursor-grabbing"
        onMouseDown={event => event.stopPropagation()}
        onPointerDown={event => {
          if (event.button !== 0 || node.layerLocked) return;
          event.stopPropagation();
          event.currentTarget.setPointerCapture(event.pointerId);
          drag.current = { x: event.clientX, y: event.clientY, yaw, pitch };
        }}
        onPointerMove={event => {
          const start = drag.current;
          if (!start) return;
          const next = {
            yaw: ((start.yaw + (start.x - event.clientX) * 0.5) % 360 + 360) % 360,
            pitch: Math.max(-85, Math.min(85, start.pitch + (event.clientY - start.y) * 0.5)),
          };
          start.next = next;
          setDraft(next);
        }}
        onLostPointerCapture={finish} /> : <span>{error || (source ? t('canvasNodes.tools.panoramaLoading') : t('canvasNodes.tools.panoramaSource'))}</span>}
    </div>
    {pixels && <p className="text-[11px] opacity-65">{Math.abs(pixels.width / pixels.height - 2) > 0.1 ? t('canvasNodes.tools.panoramaAspect') : t('canvasNodes.tools.panoramaDrag')}</p>}
    <label className="flex items-center gap-2 text-xs">{t('canvasNodes.tools.fieldOfView')} <input aria-label={t('canvasNodes.tools.panoramaField')} type="range" className="accent-neutral-700 dark:accent-neutral-300" min={35} max={110} value={fov} disabled={node.layerLocked} onChange={event => onChange({ specialized: { ...settings, fov: Number(event.target.value) } })} />{fov}°</label>
    <div className="flex gap-2">
      <button type="button" className={`${specializedButton} flex items-center gap-1`} disabled={!pixels || node.layerLocked} onClick={() => saveViews(false)}><Camera size={14} />{t('canvasNodes.tools.panoramaCapture')}</button>
      <button type="button" className={`${specializedButton} flex items-center gap-1`} disabled={!pixels || node.layerLocked} onClick={() => saveViews(true)}><Grid2X2 size={14} />{t('canvasNodes.tools.exportAngles')}</button>
    </div>
  </section>;
}

export function mediaPatch(output: { url: string; extension: string }) {
  const extension = output.extension.toLowerCase().replace(/^\./, '') || new URL(output.url).pathname.split('.').pop()?.toLowerCase() || '';
  return {
    imageUrl: /^(image|png|jpe?g|gif|webp|avif)$/.test(extension) ? output.url : undefined,
    videoUrl: /^(video|mp4|mov|webm)$/.test(extension) ? output.url : undefined,
    audioUrl: /^(audio|mp3|wav|ogg|m4a|flac)$/.test(extension) ? output.url : undefined,
  };
}
