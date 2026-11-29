import { useEffect, useMemo, useRef, useState, type PointerEvent } from 'react';
import { useAppTheme } from '@client/shared/hooks/useAppTheme';
import { getModelLogoDataUri } from '@client/shared/ui/ModelIcons';

export const SPHERE_MODELS = [
  { id: 'gpt-6.2-sol', name: 'OpenAI GPT-6.2 Sol' },
  { id: 'gemini-4-neon', name: 'Google Gemini 4 Neon' },
  { id: 'claude-fable-5-2', name: 'Anthropic Claude Fable 5.2' },
  { id: 'seedream-v5.5', name: '即梦 Seedream 5.5' },
  { id: 'kling-4.0', name: '可灵 Kling 4.0' },
  { id: 'qwen3.8-max', name: '阿里通义千问 / 万相 3.0' },
  { id: 'deepseek-v4.1-flash-1017', name: 'DeepSeek V4.1' },
  { id: 'magi-2', name: 'Sand AI MAGI-2' },
  { id: 'doubao-seedance-2.5', name: '即梦 Seedance 2.5' },
  { id: 'gemini-nano-banana-2.1', name: 'Nano Banana 2.1' },
  { id: 'gpt-image-2.6-flare', name: 'GPT-Image-2.6 Flare' },
  { id: 'viduq4-preview', name: '生数 Vidu Q4' },
  { id: 'minimax-h3-max', name: '海螺 MiniMax-H3' },
  { id: 'kimi-k3.1-pro', name: 'Kimi K3.1 Pro' },
  { id: 'glm-5.3', name: '智谱 GLM-5.3' },
  { id: 'grok-4.7', name: 'xAI Grok 4.7' },
] as const;

interface SpherePoint {
  x: number;
  y: number;
  z: number;
  name: string;
  src: string;
}

interface PortalModelSphereProps {
  onSelectModel?: (modelName: string) => void;
  showCaption?: boolean;
  variant?: 'plain' | 'framed';
}

/** 16+ 主流多模态模型 3D 交互旋转球体（沿用站内亮暗渐变 SVG 规范）。 */
export default function PortalModelSphere({
  onSelectModel,
  showCaption = true,
  variant = 'plain',
}: PortalModelSphereProps) {
  const { isDark } = useAppTheme();
  const stageRef = useRef<HTMLDivElement>(null);
  const nodeRefs = useRef<Array<HTMLButtonElement | null>>([]);
  const [hoveredIndex, setHoveredIndex] = useState<number | null>(null);
  const [toastMsg, setToastMsg] = useState<string | null>(null);

  const physicsRef = useRef({
    rotX: 0.22,
    rotY: 0.45,
    velX: 0.0014,
    velY: 0.0036,
    dragging: false,
    hovered: false,
    dragDistance: 0,
    lastX: 0,
    lastY: 0,
  });

  const points: SpherePoint[] = useMemo(() => {
    const total = SPHERE_MODELS.length;
    const goldenAngle = Math.PI * (3 - Math.sqrt(5));
    return SPHERE_MODELS.map((item, idx) => {
      const y = 1 - (idx / (total - 1)) * 2;
      const r = Math.sqrt(Math.max(0, 1 - y * y));
      const theta = goldenAngle * idx;
      const src = getModelLogoDataUri(item.id, isDark) || '';
      return {
        x: Math.cos(theta) * r,
        y,
        z: Math.sin(theta) * r,
        name: item.name,
        src,
      };
    });
  }, [isDark]);

  useEffect(() => {
    let rafId = 0;
    const renderFrame = () => {
      const p = physicsRef.current;
      if (!p.dragging) {
        const factor = p.hovered ? 0.22 : 1;
        p.rotY += p.velY * factor;
        p.rotX += p.velX * factor;
        p.velY = p.velY * 0.96 + 0.0036 * 0.04;
        p.velX = p.velX * 0.96 + 0.0014 * 0.04;
      }

      const stageWidth = stageRef.current?.clientWidth || 480;
      const radius = Math.max(115, Math.min(182, stageWidth * 0.36));
      const cosX = Math.cos(p.rotX);
      const sinX = Math.sin(p.rotX);
      const cosY = Math.cos(p.rotY);
      const sinY = Math.sin(p.rotY);

      for (let i = 0; i < points.length; i += 1) {
        const el = nodeRefs.current[i];
        if (!el) continue;
        const pt = points[i];
        const x1 = pt.x * cosY + pt.z * sinY;
        const z1 = -pt.x * sinY + pt.z * cosY;
        const y2 = pt.y * cosX - z1 * sinX;
        const z2 = pt.y * sinX + z1 * cosX;
        const depth = (z2 + 1) / 2;
        const scale = 0.68 + depth * 0.5;
        const minAlpha = variant === 'framed' ? 0.34 : 0.5;
        const alpha = Math.max(minAlpha, Math.min(1, minAlpha + depth * (1 - minAlpha)));
        el.style.transform = `translate(-50%, -50%) translate3d(${(x1 * radius).toFixed(1)}px, ${(y2 * radius).toFixed(1)}px, 0) scale(${scale.toFixed(3)})`;
        el.style.opacity = alpha.toFixed(2);
        el.style.zIndex = String(Math.round((z2 + 1.5) * 100));
        if (variant === 'framed') {
          el.style.filter = depth < 0.42 ? `blur(${((0.42 - depth) * 2.2).toFixed(2)}px)` : 'none';
        } else {
          el.style.filter = '';
        }
      }
      rafId = requestAnimationFrame(renderFrame);
    };
    rafId = requestAnimationFrame(renderFrame);
    return () => cancelAnimationFrame(rafId);
  }, [points, variant]);

  useEffect(() => {
    if (!toastMsg) return;
    const timer = window.setTimeout(() => setToastMsg(null), 2600);
    return () => window.clearTimeout(timer);
  }, [toastMsg]);

  const handlePointerDown = (e: PointerEvent<HTMLDivElement>) => {
    const p = physicsRef.current;
    p.dragging = true;
    p.dragDistance = 0;
    p.lastX = e.clientX;
    p.lastY = e.clientY;
    e.currentTarget.setPointerCapture(e.pointerId);
  };

  const handlePointerMove = (e: PointerEvent<HTMLDivElement>) => {
    const p = physicsRef.current;
    if (!p.dragging) return;
    const dx = e.clientX - p.lastX;
    const dy = e.clientY - p.lastY;
    p.dragDistance += Math.hypot(dx, dy);
    p.rotY += dx * 0.0065;
    p.rotX -= dy * 0.0065;
    p.velY = dx * 0.0018;
    p.velX = -dy * 0.0018;
    p.lastX = e.clientX;
    p.lastY = e.clientY;
  };

  const endDrag = () => {
    physicsRef.current.dragging = false;
  };

  const handleSelectNode = (modelName: string) => {
    if (physicsRef.current.dragDistance > 6) return;
    if (onSelectModel) {
      onSelectModel(modelName);
      return;
    }
    setToastMsg(`已支持原生调用 ${modelName}，登录后可在工作台一键切换`);
  };

  return (
    <div className="flex flex-col items-center gap-3">
      <div
        ref={stageRef}
        aria-label="支持的主流多模态模型 Logo 球（可拖拽旋转）"
        onMouseEnter={() => {
          physicsRef.current.hovered = true;
        }}
        onMouseLeave={() => {
          physicsRef.current.hovered = false;
          setHoveredIndex(null);
        }}
        onPointerDown={handlePointerDown}
        onPointerMove={handlePointerMove}
        onPointerUp={endDrag}
        onPointerCancel={endDrag}
        className="relative mx-auto h-[340px] w-full max-w-[580px] cursor-grab select-none touch-none active:cursor-grabbing sm:h-[430px] lg:h-[470px]"
      >
        {variant === 'framed' && (
          <div className="pointer-events-none absolute inset-0 flex items-center justify-center" aria-hidden="true">
            <div className="h-[280px] w-[280px] rounded-full bg-zinc-900/[0.025] blur-3xl dark:bg-white/[0.035] sm:h-[360px] sm:w-[360px]" />
            <div className="absolute h-[230px] w-[230px] rounded-full border border-zinc-200/65 dark:border-white/[0.06] sm:h-[290px] sm:w-[290px]" />
            <div className="absolute h-[340px] w-[340px] rounded-full border border-zinc-200/40 dark:border-white/[0.04] sm:h-[410px] sm:w-[410px]" />
          </div>
        )}
        {points.map((pt, idx) => (
          <button
            key={pt.name}
            ref={(el) => {
              nodeRefs.current[idx] = el;
            }}
            type="button"
            title={pt.name}
            onMouseEnter={() => setHoveredIndex(idx)}
            onMouseLeave={() => setHoveredIndex((cur) => (cur === idx ? null : cur))}
            onClick={(e) => {
              e.stopPropagation();
              handleSelectNode(pt.name);
            }}
            className={
              variant === 'framed'
                ? 'absolute left-1/2 top-1/2 flex h-12 w-12 items-center justify-center rounded-2xl border border-black/[0.05] bg-white/92 p-2.5 shadow-[0_10px_26px_-8px_rgba(0,0,0,0.12)] backdrop-blur-md outline-none will-change-[transform,opacity,filter] dark:border-white/[0.09] dark:bg-zinc-900/88 dark:shadow-[0_12px_28px_-8px_rgba(0,0,0,0.65)] sm:h-[52px] sm:w-[52px]'
                : 'absolute left-1/2 top-1/2 flex h-11 w-11 items-center justify-center border-0 bg-transparent p-0 shadow-none outline-none will-change-[transform,opacity] sm:h-12 sm:w-12'
            }
          >
            {pt.src ? (
              <img
                src={pt.src}
                alt={pt.name}
                style={
                  variant === 'plain'
                    ? {
                        filter: isDark
                          ? 'drop-shadow(0 6px 14px rgba(0,0,0,0.45))'
                          : 'drop-shadow(0 6px 14px rgba(15,23,42,0.12))',
                      }
                    : undefined
                }
                className="pointer-events-none block h-full w-full object-contain transition-transform duration-200"
              />
            ) : (
              <span className="text-xs font-semibold text-zinc-600 dark:text-zinc-300">
                {pt.name.slice(0, 2)}
              </span>
            )}
            <span
              className={`pointer-events-none absolute -bottom-7 left-1/2 -translate-x-1/2 whitespace-nowrap rounded-full bg-zinc-900 px-2.5 py-0.5 text-[11px] font-medium text-zinc-50 shadow-md transition-opacity duration-150 dark:bg-zinc-50 dark:text-zinc-950 ${
                hoveredIndex === idx ? 'opacity-100' : 'opacity-0'
              }`}
            >
              {pt.name}
            </span>
          </button>
        ))}
      </div>

      {showCaption && (
        <p className="text-center text-xs tracking-[0.01em] text-zinc-500/90 dark:text-zinc-400/90">
          拖拽旋转球体 · 16+ 主流多模态模型原生接入
        </p>
      )}

      {toastMsg && (
        <div
          role="status"
          className="fixed bottom-5 right-5 z-[100] rounded-[10px] bg-zinc-900 px-4 py-2.5 text-[13px] font-medium text-zinc-50 shadow-xl dark:bg-zinc-50 dark:text-zinc-950"
        >
          {toastMsg}
        </div>
      )}
    </div>
  );
}
