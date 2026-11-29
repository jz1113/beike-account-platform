import { useEffect, useRef, useState } from 'react';
import { createPortal } from 'react-dom';
import { X } from 'lucide-react';
import type { AuthSessionPayload } from '@client/shared/api/authClient';
import { useModalDialog } from '@client/shared/hooks/useModalDialog';
import { useScrollLock } from '@client/shared/hooks/useSafeTimeout';
import AuthFormCard, { type AuthFormMode } from './AuthFormCard';

export type AuthTabMode = 'register' | 'password' | 'login' | 'reset';

interface AuthDialogProps {
  open: boolean;
  initialMode?: AuthTabMode;
  onClose: () => void;
  onSuccess?: (session: AuthSessionPayload) => void;
}

const SHOWCASE_SLIDES = [
  {
    title: '春日初摘 · 三倍绿意商业视觉',
    poster: '/inspirations/insp_10.jpg',
  },
  {
    title: '七夕丝绸喜鹊 · 东方美学海报',
    poster: '/inspirations/insp_21.jpg',
  },
  {
    title: '复古港风 · 商业杂志多元素拼贴',
    poster: '/inspirations/insp_13.jpg',
  },
  {
    title: '商业 3D · 电影感联名海报',
    poster: '/inspirations/thumbnails/gen_meituan_fish.jpg',
  },
] as const;

function toAuthFormMode(mode?: AuthTabMode): AuthFormMode {
  if (mode === 'register') return 'register';
  if (mode === 'reset') return 'reset';
  return 'login';
}

/**
 * 全局统一账号认证弹窗（一体化双栏圆角卡片 + 右上角内嵌悬浮关闭按钮 + 防误触遮罩）：
 * 左侧为 3:4 精选视觉橱窗，右侧为极简账号认证面板。
 */
export default function AuthDialog({
  open,
  initialMode = 'login',
  onClose,
  onSuccess,
}: AuthDialogProps) {
  const [mode, setMode] = useState<AuthFormMode>(() => toAuthFormMode(initialMode));
  const [slideIdx, setSlideIdx] = useState(0);
  const [slidePaused, setSlidePaused] = useState(false);
  const backdropPressedRef = useRef(false);

  const dialogRef = useModalDialog(open, onClose, {
    initialFocusSelector: '#auth-email',
  });
  useScrollLock(open, 'body');

  useEffect(() => {
    if (open) {
      setMode(toAuthFormMode(initialMode));
    }
  }, [open, initialMode]);

  useEffect(() => {
    if (!open || slidePaused) return;
    const timer = window.setInterval(() => {
      setSlideIdx((prev) => (prev + 1) % SHOWCASE_SLIDES.length);
    }, 5200);
    return () => window.clearInterval(timer);
  }, [open, slidePaused]);

  if (!open || typeof document === 'undefined') return null;

  const activeSlide = SHOWCASE_SLIDES[slideIdx] || SHOWCASE_SLIDES[0];

  return createPortal(
    <div
      className="fixed inset-0 z-[100] flex items-center justify-center overflow-y-auto overscroll-contain bg-black/68 p-4 backdrop-blur-md sm:p-6"
      onPointerDown={(e) => {
        backdropPressedRef.current = e.target === e.currentTarget;
      }}
      onClick={(e) => {
        if (backdropPressedRef.current && e.target === e.currentTarget) {
          onClose();
        }
        backdropPressedRef.current = false;
      }}
    >
      <div
        ref={dialogRef}
        role="dialog"
        aria-modal="true"
        aria-label="贝壳AGI账号登录与注册"
        tabIndex={-1}
        className="relative grid w-full max-w-[780px] grid-cols-1 overflow-hidden overscroll-contain rounded-[24px] bg-white shadow-[0_32px_90px_-20px_rgba(0,0,0,0.62)] ring-1 ring-black/[0.08] outline-none md:grid-cols-[348px_minmax(0,1fr)] dark:bg-[#0C0C0F] dark:ring-white/[0.12]"
      >
        <button
          type="button"
          onClick={onClose}
          aria-label="关闭登录弹窗"
          className="absolute right-4 top-4 z-20 inline-flex min-h-8 min-w-8 items-center justify-center rounded-full border border-zinc-200/80 bg-zinc-100/75 p-1.5 text-zinc-500 backdrop-blur-md transition-all duration-200 hover:scale-105 hover:border-zinc-300 hover:bg-zinc-200/80 hover:text-zinc-950 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-zinc-900/20 active:scale-95 dark:border-white/10 dark:bg-white/[0.06] dark:text-zinc-400 dark:hover:border-white/20 dark:hover:bg-white/[0.12] dark:hover:text-white dark:focus-visible:ring-white/25"
        >
          <X className="h-4 w-4" strokeWidth={1.9} />
        </button>

        {/* 左栏：严格 3:4 竖屏纯净作品橱窗 */}
        <div
          onMouseEnter={() => setSlidePaused(true)}
          onMouseLeave={() => setSlidePaused(false)}
          className="hidden p-3.5 pr-0 md:flex md:items-center"
        >
          <div className="relative aspect-[3/4] w-full overflow-hidden rounded-[18px] bg-zinc-900 select-none">
            <img
              key={activeSlide.poster}
              src={activeSlide.poster}
              alt={activeSlide.title}
              className="h-full w-full object-cover transition-opacity duration-700"
            />

            <div
              aria-hidden="true"
              className="pointer-events-none absolute inset-x-0 bottom-0 h-20 bg-gradient-to-t from-black/55 to-transparent"
            />

            {/* 底部轻量轮播点 */}
            <div className="absolute inset-x-0 bottom-3.5 z-10 flex items-center justify-center gap-1.5">
              {SHOWCASE_SLIDES.map((slide, idx) => (
                <button
                  key={slide.poster}
                  type="button"
                  aria-label={`查看作品：${slide.title}`}
                  onClick={() => setSlideIdx(idx)}
                  className={`h-1.5 rounded-full transition-all duration-300 ${
                    idx === slideIdx
                      ? 'w-5 bg-white shadow-xs'
                      : 'w-1.5 bg-white/45 hover:bg-white/75'
                  }`}
                />
              ))}
            </div>
          </div>
        </div>

        {/* 右栏：认证表单面板 */}
        <AuthFormCard
          mode={mode}
          onModeChange={setMode}
          onSuccess={(session) => {
            onSuccess?.(session);
            onClose();
          }}
        />
      </div>
    </div>,
    document.body,
  );
}
