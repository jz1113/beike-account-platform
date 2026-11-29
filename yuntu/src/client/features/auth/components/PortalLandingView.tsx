import { useCallback, useEffect, useRef, useState } from 'react';
import { ExternalLink, Moon, Sun } from 'lucide-react';
import { resolveAigcManageBaseUrl, resolveAigcManageEntryPath, type AuthUserSummary } from '@client/shared/api/authClient';
import { useAppTheme } from '@client/shared/hooks/useAppTheme';
import PortalHeroStage from './PortalHeroStage';
import { MODEL_ECOSYSTEM_CATEGORIES, type PortalInfoDocKey } from './PortalLandingData';
import { PortalCanvasSection, PortalEcosystemSection, PortalInfoModal, PortalTheaterSection } from './PortalLandingSections';

interface PortalLandingViewProps {
  authenticated: boolean;
  user: AuthUserSummary | null;
  enterpriseMode?: boolean;
  mediaPaused?: boolean;
  onOpenAuth: (mode: 'login' | 'register', draftPrompt?: string) => void;
  onEnterWorkspace: (draftPrompt?: string) => void;
}

type SectionId = 'top' | 'canvas-engine' | 'works' | 'ecosystem' | 'footer';

const NAV_ITEMS: Array<{ id: Exclude<SectionId, 'footer'>; label: string }> = [
  { id: 'top', label: '创作舞台' },
  { id: 'canvas-engine', label: '画布引擎' },
  { id: 'works', label: '精选展映' },
  { id: 'ecosystem', label: '模型生态' },
];

/** 官网门户首页（Vercel Design / Geist 建筑网格与黑白交错排印：同心星轨首屏、无限节点画布、影院作品展映、模型生态与互动点阵页脚）。 */
export default function PortalLandingView({
  authenticated,
  user,
  enterpriseMode = false,
  mediaPaused = false,
  onOpenAuth,
  onEnterWorkspace,
}: PortalLandingViewProps) {
  const { isDark, toggleTheme } = useAppTheme();
  const [activeSection, setActiveSection] = useState<SectionId>('top');
  const [infoDocKey, setInfoDocKey] = useState<PortalInfoDocKey | null>(null);
  const [toastMessage, setToastMessage] = useState<string | null>(null);
  const toastTimerRef = useRef<number | null>(null);
  const halftoneCanvasRef = useRef<HTMLCanvasElement>(null);
  const backgroundPaused = Boolean(mediaPaused || infoDocKey !== null);

  const displayName = user?.nickname || user?.email?.split('@')[0] || '创作者';
  const avatarInitial = displayName.trim().charAt(0).toUpperCase() || 'B';

  const showToast = useCallback((message: string) => {
    setToastMessage(message);
    if (toastTimerRef.current !== null) window.clearTimeout(toastTimerRef.current);
    toastTimerRef.current = window.setTimeout(() => setToastMessage(null), 2600);
  }, []);

  useEffect(() => {
    return () => {
      if (toastTimerRef.current !== null) window.clearTimeout(toastTimerRef.current);
    };
  }, []);

  const scrollToSection = useCallback((id: SectionId) => {
    setActiveSection(id);
    document.getElementById(id)?.scrollIntoView({ behavior: 'smooth', block: 'start' });
  }, []);

  useEffect(() => {
    const ids: SectionId[] = ['top', 'canvas-engine', 'works', 'ecosystem', 'footer'];
    const handleScroll = () => {
      let current: SectionId = 'top';
      for (const id of ids) {
        const el = document.getElementById(id);
        if (el && el.getBoundingClientRect().top <= 84) {
          current = id;
        }
      }
      setActiveSection(current);
    };
    window.addEventListener('scroll', handleScroll, { passive: true });
    window.addEventListener('scrollend', handleScroll, { passive: true });
    document.addEventListener('scroll', handleScroll, { capture: true, passive: true });
    document.addEventListener('scrollend', handleScroll, { capture: true, passive: true });
    window.addEventListener('resize', handleScroll, { passive: true });
    handleScroll();
    return () => {
      window.removeEventListener('scroll', handleScroll);
      window.removeEventListener('scrollend', handleScroll);
      document.removeEventListener('scroll', handleScroll, true);
      document.removeEventListener('scrollend', handleScroll, true);
      window.removeEventListener('resize', handleScroll);
    };
  }, []);

  useEffect(() => {
    if (backgroundPaused) return;
    const canvas = halftoneCanvasRef.current;
    if (!canvas) return;
    const ctx = canvas.getContext('2d');
    if (!ctx) return;
    let rafId = 0;
    let time = 0;
    const mouse = { x: -9999, y: -9999 };

    const resize = () => {
      const dpr = Math.min(2, window.devicePixelRatio || 1);
      canvas.width = canvas.clientWidth * dpr;
      canvas.height = canvas.clientHeight * dpr;
    };
    resize();
    window.addEventListener('resize', resize);

    const onMove = (e: PointerEvent) => {
      const rect = canvas.getBoundingClientRect();
      const dpr = Math.min(2, window.devicePixelRatio || 1);
      mouse.x = (e.clientX - rect.left) * dpr;
      mouse.y = (e.clientY - rect.top) * dpr;
    };
    const onLeave = () => {
      mouse.x = -9999;
      mouse.y = -9999;
    };
    canvas.addEventListener('pointermove', onMove);
    canvas.addEventListener('pointerleave', onLeave);

    const draw = () => {
      time += 0.022;
      const w = canvas.width;
      const h = canvas.height;
      ctx.clearRect(0, 0, w, h);
      const step = Math.max(12, Math.floor(w / 96));
      const cx = w * 0.5;
      const cy = h * 0.92;

      for (let x = step / 2; x < w; x += step) {
        for (let y = step / 2; y < h; y += step) {
          const dx = x - cx;
          const dy = (y - cy) * 1.45;
          const dist = Math.hypot(dx, dy);
          const angle = Math.atan2(dy, dx);
          const fan = Math.cos(angle * 11) * 0.5 + 0.5;
          const shellMask = Math.max(0, 1 - dist / Math.min(w * 0.42, h * 1.15));
          const wave = Math.sin(dist * 0.032 - time) * 0.25 + 0.75;
          const md = Math.hypot(x - mouse.x, y - mouse.y);
          const boost = md < step * 8 ? (1 - md / (step * 8)) * 0.7 : 0;
          const intensity = Math.min(1, shellMask * (0.3 + fan * 0.7) * wave + boost * 0.45);
          if (intensity < 0.06) continue;
          const r = Math.max(0.8, intensity * step * 0.3);
          ctx.fillStyle = isDark
            ? `rgba(244, 244, 245, ${0.09 + intensity * 0.48})`
            : `rgba(24, 24, 27, ${0.07 + intensity * 0.38})`;
          ctx.beginPath();
          ctx.arc(x, y, r, 0, Math.PI * 2);
          ctx.fill();
        }
      }
      rafId = requestAnimationFrame(draw);
    };
    rafId = requestAnimationFrame(draw);

    return () => {
      cancelAnimationFrame(rafId);
      window.removeEventListener('resize', resize);
      canvas.removeEventListener('pointermove', onMove);
      canvas.removeEventListener('pointerleave', onLeave);
    };
  }, [isDark, backgroundPaused]);

  const headerOverDark = isDark || activeSection === 'works';

  const handleStartAction = useCallback(
    (draftPrompt?: unknown) => {
      const normalizedDraft = typeof draftPrompt === 'string' ? draftPrompt : undefined;
      if (authenticated) onEnterWorkspace(normalizedDraft);
      else onOpenAuth('login', normalizedDraft);
    },
    [authenticated, onEnterWorkspace, onOpenAuth],
  );

  const handleSelectModel = useCallback(
    (name: string) => {
      showToast(
        authenticated
          ? `已支持原生调用 ${name}，进入工作台即可切换`
          : `已支持原生调用 ${name}，登录后可在工作台一键切换`,
      );
    },
    [authenticated, showToast],
  );

  return (
    <div className="portal-geist-root min-h-screen bg-[#FAFAFA] text-zinc-950 transition-colors dark:bg-[#050507] dark:text-zinc-50">
      {/* 极简 1px 建筑细线毛玻璃顶栏（随章节明暗无缝切换） */}
      <header
        className={`fixed left-0 right-0 top-0 z-50 border-b backdrop-blur-md transition-colors duration-300 ${
          headerOverDark
            ? 'border-white/[0.08] bg-[#050507]/72'
            : 'border-zinc-200/80 bg-[#FAFAFA]/80'
        }`}
      >
        <div className="mx-auto flex min-h-16 w-full max-w-[1320px] items-center justify-between gap-6 px-5 sm:px-8 lg:px-12">
          <button
            type="button"
            onClick={() => scrollToSection('top')}
            className={`inline-flex items-center gap-2.5 text-[1rem] font-semibold tracking-[-0.02em] transition-colors ${
              headerOverDark ? 'text-white' : 'text-zinc-950'
            }`}
          >
            <img src="/app_logo.png" alt="贝壳AGI" className="h-6 w-6 rounded-[6px] object-contain" />
            <span>贝壳AGI</span>
          </button>

          <nav className="hidden items-center gap-7 text-[0.84375rem] md:flex">
            {NAV_ITEMS.map((item) => {
              const active = activeSection === item.id;
              return (
                <a
                  key={item.id}
                  href={`#${item.id}`}
                  onClick={(e) => {
                    e.preventDefault();
                    scrollToSection(item.id);
                  }}
                  className={`transition-colors ${
                    headerOverDark
                      ? active
                        ? 'font-medium text-white'
                        : 'text-white/55 hover:text-white'
                      : active
                        ? 'font-medium text-zinc-950'
                        : 'text-zinc-500 hover:text-zinc-950'
                  }`}
                >
                  {item.label}
                </a>
              );
            })}
          </nav>

          <div className="flex items-center gap-2.5">
            {authenticated && user?.canAccessManage && (
              <button
                type="button"
                onClick={(e) => {
                  const target = `${resolveAigcManageBaseUrl()}${resolveAigcManageEntryPath(user)}`;
                  if (e.metaKey || e.ctrlKey) {
                    window.open(target, '_blank', 'noopener,noreferrer');
                    return;
                  }
                  window.location.assign(target);
                }}
                className={`hidden min-h-8 items-center gap-1 rounded-full px-3 py-1 text-[0.8125rem] font-medium leading-[1.2] transition sm:inline-flex ${
                  headerOverDark
                    ? 'text-white/80 hover:bg-white/10 hover:text-white'
                    : 'text-zinc-600 hover:bg-zinc-950/5 hover:text-zinc-950'
                }`}
              >
                <span>{user.isSupplier ? '交稿工作台' : '管理中心'}</span>
                <ExternalLink className="h-3.5 w-3.5" />
              </button>
            )}
            <button
              type="button"
              onClick={toggleTheme}
              aria-label={isDark ? '切换浅色主题' : '切换深色主题'}
              className={`inline-flex h-8.5 w-8.5 items-center justify-center rounded-full transition-colors ${
                headerOverDark
                  ? 'text-white/75 hover:bg-white/10 hover:text-white'
                  : 'text-zinc-600 hover:bg-zinc-950/5 hover:text-zinc-950'
              }`}
            >
              {isDark ? <Sun className="h-4 w-4" /> : <Moon className="h-4 w-4" />}
            </button>

            {authenticated ? (
              <>
                <div
                  className={`hidden min-h-8 items-center gap-2 rounded-full py-1 pl-1.5 pr-3 text-[0.8125rem] leading-[1.2] sm:inline-flex ${
                    headerOverDark ? 'bg-white/15 text-white backdrop-blur-md' : 'bg-zinc-950/5 text-zinc-900'
                  }`}
                >
                  <span className="inline-flex h-5 w-5 items-center justify-center rounded-full bg-zinc-950 text-[11px] font-semibold text-white dark:bg-white dark:text-zinc-950">
                    {avatarInitial}
                  </span>
                  <span className="max-w-[100px] truncate font-medium">{displayName}</span>
                </div>
                {enterpriseMode && user?.canAccessManage && user?.yuntuEnabled === false ? (
                  <button
                    type="button"
                    onClick={() => window.location.assign(`${resolveAigcManageBaseUrl()}${resolveAigcManageEntryPath(user)}`)}
                    className={`inline-flex min-h-9 items-center rounded-full px-5 py-1.5 text-[0.84375rem] font-medium leading-[1.2] transition-opacity hover:opacity-90 ${
                      headerOverDark ? 'bg-white text-zinc-950' : 'bg-zinc-950 text-white'
                    }`}
                  >
                    {user.isSupplier ? '进入交稿工作台' : '进入管理中心'}
                  </button>
                ) : (
                  <button
                    type="button"
                    onClick={() => onEnterWorkspace()}
                    className={`inline-flex min-h-9 items-center rounded-full px-5 py-1.5 text-[0.84375rem] font-medium leading-[1.2] transition-opacity hover:opacity-90 ${
                      headerOverDark ? 'bg-white text-zinc-950' : 'bg-zinc-950 text-white'
                    }`}
                  >
                    进入工作台
                  </button>
                )}
              </>
            ) : (
              <button
                type="button"
                onClick={() => onOpenAuth('login')}
                className={`inline-flex min-h-9 items-center rounded-full px-5 py-1.5 text-[0.84375rem] font-medium leading-[1.2] transition-opacity hover:opacity-90 ${
                  headerOverDark ? 'bg-white text-zinc-950' : 'bg-zinc-950 text-white'
                }`}
              >
                登录
              </button>
            )}
          </div>
        </div>
      </header>

      <main>
        <PortalHeroStage
          isDark={isDark}
          authenticated={authenticated}
          paused={backgroundPaused}
          onStartAction={handleStartAction}
          onNotify={showToast}
        />

        <PortalCanvasSection
          isDark={isDark}
          authenticated={authenticated}
          paused={backgroundPaused}
          onStartAction={handleStartAction}
        />

        <PortalTheaterSection paused={backgroundPaused} />

        <PortalEcosystemSection onSelectModel={handleSelectModel} />
      </main>

      {/* 随主题切换 + 互动波浪点阵页脚 */}
      <footer
        id="footer"
        className="border-t border-zinc-200/80 bg-[#FAFAFA] text-zinc-600 transition-colors dark:border-white/[0.08] dark:bg-[#050507] dark:text-zinc-300"
      >
        <div className="relative mx-auto w-full max-w-[1320px] px-5 pt-16 sm:px-8 lg:px-12">

          <div className="grid grid-cols-1 gap-10 md:grid-cols-2 lg:grid-cols-[1.6fr_1fr_1fr_1fr] lg:gap-12">
            <div>
              <button
                type="button"
                onClick={() => scrollToSection('top')}
                className="inline-flex items-center gap-2.5 text-[0.96875rem] font-semibold tracking-[-0.02em] text-zinc-950 dark:text-white"
              >
                <img src="/app_logo.png" alt="贝壳AGI" className="h-7 w-7 rounded-[7px] object-contain" />
                <span>贝壳AGI</span>
              </button>
              <p style={{ textWrap: 'pretty' }} className="mt-3 max-w-[34ch] text-[0.84375rem] leading-[1.65] text-zinc-500 dark:text-zinc-400">
                一站式 AI 多模态视觉创作工作台，服务设计师、电商团队与独立内容创作者。
              </p>
            </div>

            <div>
              <h4 className="portal-geist-mono mb-3.5 text-[0.75rem] uppercase tracking-[0.12em] text-zinc-950 dark:text-white">
                工作空间
              </h4>
              <ul className="space-y-2.5 text-[0.84375rem] text-zinc-500 dark:text-zinc-400">
                <li>
                  <button type="button" onClick={() => scrollToSection('top')} className="transition hover:text-zinc-950 dark:hover:text-white">智能对话创作</button>
                </li>
                <li>
                  <button type="button" onClick={() => scrollToSection('canvas-engine')} className="transition hover:text-zinc-950 dark:hover:text-white">无限节点画布</button>
                </li>
                <li>
                  <button type="button" onClick={() => scrollToSection('works')} className="transition hover:text-zinc-950 dark:hover:text-white">精选作品展示</button>
                </li>
              </ul>
            </div>

            <div>
              <h4 className="portal-geist-mono mb-3.5 text-[0.75rem] uppercase tracking-[0.12em] text-zinc-950 dark:text-white">
                模型生态
              </h4>
              <ul className="space-y-2.5 text-[0.84375rem] text-zinc-500 dark:text-zinc-400">
                {MODEL_ECOSYSTEM_CATEGORIES.map((cat) => (
                  <li key={cat.key}>
                    <button type="button" onClick={() => showToast(`${cat.label}：${cat.detail}`)} className="transition hover:text-zinc-950 dark:hover:text-white">
                      {cat.label}
                    </button>
                  </li>
                ))}
              </ul>
            </div>

            <div>
              <h4 className="portal-geist-mono mb-3.5 text-[0.75rem] uppercase tracking-[0.12em] text-zinc-950 dark:text-white">
                支持与协议
              </h4>
              <ul className="space-y-2.5 text-[0.84375rem] text-zinc-500 dark:text-zinc-400">
                <li>
                  <button type="button" onClick={() => setInfoDocKey('guide')} className="transition hover:text-zinc-950 dark:hover:text-white">帮助与接入指南</button>
                </li>
                <li>
                  <a href="/privacy" target="_blank" rel="noopener noreferrer" className="transition hover:text-zinc-950 dark:hover:text-white">隐私政策</a>
                </li>
                <li>
                  <a href="/terms" target="_blank" rel="noopener noreferrer" className="transition hover:text-zinc-950 dark:hover:text-white">服务条款</a>
                </li>
              </ul>
            </div>
          </div>

          <div className="relative mt-8 h-[180px] w-full sm:h-[210px]">
            <canvas ref={halftoneCanvasRef} className="h-full w-full cursor-crosshair" />
          </div>

          <div className="portal-geist-mono flex flex-wrap items-center justify-between gap-3 border-t border-zinc-200/80 py-5 text-[0.75rem] text-zinc-500 dark:border-white/[0.08]">
            <span>© 2026 贝壳AGI</span>
          </div>
        </div>
      </footer>

      <PortalInfoModal docKey={infoDocKey} onClose={() => setInfoDocKey(null)} />

      {toastMessage && (
        <div
          role="status"
          aria-live="polite"
          className="fixed bottom-6 left-1/2 z-[120] -translate-x-1/2 rounded-full border border-zinc-700 bg-zinc-950 px-4 py-2 text-[13px] font-medium text-white shadow-xl dark:border-zinc-200 dark:bg-white dark:text-zinc-950"
        >
          {toastMessage}
        </div>
      )}
    </div>
  );
}
