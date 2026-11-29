import { useEffect, useRef, useState } from 'react';
import {
  ArrowUp,
  Check,
  ChevronDown,
  ChevronLeft,
  ChevronRight,
  Film,
  Image as ImageIcon,
  MessageSquare,
  Plus,
} from 'lucide-react';
import { AssistantSkillIcon } from '@client/shared/icons/assistant/AssistantIcons';
import { getModelLogoDataUri } from '@client/shared/ui/ModelIcons';
import { HeroOrbitalBackdrop } from './PortalGeistPrimitives';
import { HERO_COMPOSER_MODES, HERO_STAGE_SLIDES } from './PortalLandingData';
import { usePortalVideoActive } from './usePortalVideoActive';

interface PortalHeroStageProps {
  isDark: boolean;
  authenticated: boolean;
  paused?: boolean;
  onStartAction: (draftPrompt?: string) => void;
  onNotify: (message: string) => void;
}

/** 门户首屏：Vercel Design 同心星轨背景、极简中文排印、创作框与精选动态舞台。 */
export default function PortalHeroStage({
  isDark,
  authenticated,
  paused = false,
  onStartAction,
  onNotify,
}: PortalHeroStageProps) {
  const [slideIdx, setSlideIdx] = useState(0);
  const [stagePaused, setStagePaused] = useState(false);
  const [modeIdx, setModeIdx] = useState(1);
  const [modelIdx, setModelIdx] = useState(0);
  const [promptText, setPromptText] = useState('');
  const [openMenu, setOpenMenu] = useState<'mode' | 'model' | null>(null);
  const sectionRef = useRef<HTMLElement>(null);
  const composerRef = useRef<HTMLDivElement>(null);
  const inputRef = useRef<HTMLInputElement>(null);
  const videoActive = usePortalVideoActive(sectionRef, paused);

  useEffect(() => {
    if (stagePaused || paused || !videoActive) return;
    const timer = window.setInterval(() => {
      setSlideIdx((i) => (i + 1) % HERO_STAGE_SLIDES.length);
    }, 5600);
    return () => window.clearInterval(timer);
  }, [stagePaused, paused, videoActive]);

  useEffect(() => {
    if (!openMenu) return;
    const handleOutside = (e: PointerEvent) => {
      if (composerRef.current && !composerRef.current.contains(e.target as Node)) {
        setOpenMenu(null);
      }
    };
    window.addEventListener('pointerdown', handleOutside);
    return () => window.removeEventListener('pointerdown', handleOutside);
  }, [openMenu]);

  const totalSlides = HERO_STAGE_SLIDES.length;
  const currentSlide = HERO_STAGE_SLIDES[slideIdx] || HERO_STAGE_SLIDES[0];
  const prevSlide = HERO_STAGE_SLIDES[(slideIdx - 1 + totalSlides) % totalSlides];
  const nextSlide = HERO_STAGE_SLIDES[(slideIdx + 1) % totalSlides];
  const activeMode = HERO_COMPOSER_MODES[modeIdx] || HERO_COMPOSER_MODES[0];
  const activeModel = activeMode.models[modelIdx] || activeMode.models[0];
  const activeModelLogo = getModelLogoDataUri(activeModel.id, isDark);
  const ModeIcon = activeMode.id === 'agent' ? MessageSquare : activeMode.id === 'video' ? Film : ImageIcon;

  const submitPrompt = () => {
    const trimmed = promptText.trim();
    onStartAction(trimmed || undefined);
  };

  return (
    <section
      ref={sectionRef}
      id="top"
      className="relative w-full overflow-hidden bg-[#FAFAFA] text-zinc-950 transition-colors dark:bg-[#050507] dark:text-white"
    >
      <HeroOrbitalBackdrop />

      {/* 居中主容器 */}
      <div className="relative z-10 mx-auto w-full max-w-[1320px] pt-24 pb-12 sm:pt-28 sm:pb-16">
        {/* 上部：极简中文排印标题 + 反色导语 + Prompt 输入框 */}
        <div className="mx-auto flex w-full max-w-[880px] flex-col items-center px-5 text-center sm:px-8">
          <h1
            style={{ textWrap: 'balance' }}
            className="text-[clamp(1.9rem,1.25rem+2.35vw,3.35rem)] font-semibold leading-[1.2] tracking-[-0.04em] text-zinc-950 dark:text-white"
          >
            <span className="block">连接每一份创意灵感与无限画布</span>
            <span className="mt-2 block text-zinc-700 dark:text-white/85">对话构思与即刻成片。</span>
          </h1>

          <p
            style={{ textWrap: 'pretty' }}
            className="mt-6 max-w-[44ch] text-[0.9375rem] leading-[1.7] text-zinc-500 dark:text-white/60"
          >
            <span className="mr-1.5 inline-block rounded-[2px] bg-zinc-950 px-1.5 py-0.5 text-[0.8125rem] font-semibold leading-[1.2] text-white dark:bg-white dark:text-zinc-950">
              贝壳AGI
            </span>
            汇聚全球 16+ 多模态旗舰模型，将对话构思、节点编排与商业视觉成片融于同一创作工作台。
          </p>

          {/* 精炼 Prompt 交互创作栏 */}
          <div ref={composerRef} className="relative z-30 mt-7 w-full max-w-[740px] text-left">
            {openMenu === 'mode' && (
              <div className="absolute bottom-full left-16 z-40 mb-2 w-48 rounded-2xl border border-zinc-200 bg-white p-1.5 shadow-[0_16px_40px_rgba(15,23,42,0.12)] backdrop-blur-xl dark:border-white/10 dark:bg-[#121316] dark:shadow-[0_20px_50px_rgba(0,0,0,0.75)]">
                {HERO_COMPOSER_MODES.map((m, idx) => {
                  const selected = idx === modeIdx;
                  const Icon = m.id === 'agent' ? MessageSquare : m.id === 'video' ? Film : ImageIcon;
                  return (
                    <button
                      key={m.id}
                      type="button"
                      onClick={() => {
                        setModeIdx(idx);
                        setModelIdx(0);
                        setOpenMenu(null);
                      }}
                      className={`flex w-full items-center justify-between gap-2 rounded-xl px-3 py-2 text-left text-[0.8125rem] font-medium leading-[1.2] transition ${
                        selected
                          ? 'bg-zinc-100 text-zinc-950 dark:bg-white/10 dark:text-white'
                          : 'text-zinc-600 hover:bg-zinc-50 hover:text-zinc-950 dark:text-zinc-300 dark:hover:bg-white/[0.06] dark:hover:text-white'
                      }`}
                    >
                      <span className="inline-flex items-center gap-2">
                        <Icon className="h-3.5 w-3.5 opacity-80" />
                        <span>{m.label}</span>
                      </span>
                      {selected && <Check className="h-3.5 w-3.5 text-zinc-950 dark:text-white" />}
                    </button>
                  );
                })}
              </div>
            )}

            {openMenu === 'model' && (
              <div className="absolute bottom-full right-12 z-40 mb-2 w-60 rounded-2xl border border-zinc-200 bg-white p-1.5 shadow-[0_16px_40px_rgba(15,23,42,0.12)] backdrop-blur-xl dark:border-white/10 dark:bg-[#121316] dark:shadow-[0_20px_50px_rgba(0,0,0,0.75)]">
                <div className="portal-geist-mono px-2.5 py-1 text-[0.6875rem] text-zinc-400">选择当前模式模型</div>
                {activeMode.models.map((m, idx) => {
                  const selected = idx === modelIdx;
                  const logo = getModelLogoDataUri(m.id, isDark);
                  return (
                    <button
                      key={m.id}
                      type="button"
                      onClick={() => {
                        setModelIdx(idx);
                        setOpenMenu(null);
                      }}
                      className={`flex w-full items-center justify-between gap-2 rounded-xl px-2.5 py-2 text-left text-[0.8125rem] leading-[1.2] transition ${
                        selected
                          ? 'bg-zinc-100 font-medium text-zinc-950 dark:bg-white/10 dark:text-white'
                          : 'text-zinc-600 hover:bg-zinc-50 hover:text-zinc-950 dark:text-zinc-300 dark:hover:bg-white/[0.06] dark:hover:text-white'
                      }`}
                    >
                      <span className="inline-flex min-w-0 items-center gap-2">
                        {logo && <img src={logo} alt={m.name} className="h-3.5 w-3.5 shrink-0 object-contain" />}
                        <span className="truncate">{m.name}</span>
                      </span>
                      {selected && <Check className="h-3.5 w-3.5 shrink-0 text-zinc-950 dark:text-white" />}
                    </button>
                  );
                })}
              </div>
            )}

            <form
              onSubmit={(e) => {
                e.preventDefault();
                submitPrompt();
              }}
              className="flex w-full flex-col gap-3 rounded-[20px] border border-zinc-200/90 bg-white/95 px-4 pt-3.5 pb-2.5 shadow-[0_12px_40px_-14px_rgba(15,23,42,0.08)] backdrop-blur-xl transition-colors hover:border-zinc-300 focus-within:border-zinc-400 dark:border-white/[0.12] dark:bg-[#111215]/92 dark:shadow-[0_16px_48px_rgba(0,0,0,0.55)] dark:hover:border-white/22 dark:focus-within:border-white/30"
            >
              <input
                ref={inputRef}
                type="text"
                value={promptText}
                onChange={(e) => setPromptText(e.target.value)}
                placeholder={activeMode.placeholder}
                aria-label="输入创作提示词"
                className="w-full bg-transparent px-0.5 py-1 text-[0.90625rem] leading-[1.5] text-zinc-900 placeholder-zinc-400 outline-none dark:text-zinc-100 dark:placeholder-zinc-500"
              />

              <div className="flex flex-wrap items-center gap-1.5 pt-0.5 sm:gap-2">
                <button
                  type="button"
                  aria-label="上传素材"
                  title="上传素材"
                  onClick={() =>
                    onNotify(
                      authenticated
                        ? '进入工作台即可上传本地参考图片、视频或音频'
                        : '登录后可上传本地参考素材或从资产库选择',
                    )
                  }
                  className="flex h-8 w-8 shrink-0 items-center justify-center rounded-full text-zinc-500 transition hover:bg-zinc-100 hover:text-zinc-900 dark:text-zinc-300 dark:hover:bg-white/10 dark:hover:text-white"
                >
                  <Plus className="h-4 w-4 stroke-[2.1]" />
                </button>

                <button
                  type="button"
                  aria-label="引用角色与素材"
                  title="引用角色与素材"
                  onClick={() => {
                    setPromptText((prev) => (prev.endsWith('@') ? prev : `${prev}@`));
                    inputRef.current?.focus();
                  }}
                  className="flex h-8 w-8 shrink-0 items-center justify-center rounded-full text-zinc-600 transition hover:bg-zinc-100 hover:text-zinc-900 dark:text-zinc-200 dark:hover:bg-white/10 dark:hover:text-white"
                >
                  <span className="portal-geist-mono text-[0.9375rem] font-medium leading-none">@</span>
                </button>

                <button
                  type="button"
                  onClick={() => setOpenMenu((cur) => (cur === 'mode' ? null : 'mode'))}
                  className="inline-flex min-h-8 items-center gap-1.5 rounded-lg bg-zinc-100 px-2.5 py-1 text-[0.8125rem] font-medium leading-[1.2] text-zinc-900 transition hover:bg-zinc-200/80 dark:bg-white/[0.08] dark:text-zinc-100 dark:hover:bg-white/[0.14]"
                >
                  <ModeIcon className="h-3.5 w-3.5 shrink-0" />
                  <span>{activeMode.label}</span>
                  <ChevronDown className="h-3 w-3 opacity-70" />
                </button>

                <button
                  type="button"
                  onClick={() =>
                    onNotify(
                      authenticated
                        ? '进入工作台即可调用内置与自定义创作技能'
                        : '登录后可使用内置创作技能与自定义工作流技能',
                    )
                  }
                  className="hidden min-h-8 items-center gap-1 rounded-lg px-2 py-1 text-[0.8125rem] font-medium leading-[1.2] text-zinc-700 transition hover:bg-zinc-100 hover:text-zinc-950 sm:inline-flex dark:text-zinc-200 dark:hover:bg-white/10 dark:hover:text-white"
                >
                  <AssistantSkillIcon className="h-3.5 w-3.5 shrink-0" />
                  <span>技能</span>
                  <ChevronDown className="h-3 w-3 opacity-70" />
                </button>

                <div className="ml-auto flex items-center gap-1.5">
                  <button
                    type="button"
                    onClick={() => setOpenMenu((cur) => (cur === 'model' ? null : 'model'))}
                    className="inline-flex min-h-8 items-center gap-1.5 rounded-lg px-2 py-1 text-[0.8125rem] font-medium leading-[1.2] text-zinc-800 transition hover:bg-zinc-100 dark:text-zinc-100 dark:hover:bg-white/10"
                  >
                    {activeModelLogo && (
                      <img src={activeModelLogo} alt={activeModel.name} className="h-3.5 w-3.5 shrink-0 object-contain" />
                    )}
                    <span className="max-w-[130px] truncate">{activeModel.name}</span>
                    <ChevronDown className="h-3 w-3 shrink-0 opacity-70" />
                  </button>

                  <button
                    type="button"
                    onClick={() => submitPrompt()}
                    className="portal-geist-mono hidden min-h-8 items-center rounded-lg px-2 py-1 text-[0.75rem] leading-[1.2] text-zinc-500 transition hover:bg-zinc-100 hover:text-zinc-900 md:inline-flex dark:text-zinc-400 dark:hover:bg-white/10 dark:hover:text-white"
                  >
                    {activeMode.paramPill}
                  </button>

                  <button
                    type="submit"
                    aria-label={authenticated ? '进入工作台发送' : '登录并开始创作'}
                    title={authenticated ? '进入工作台开始生成' : '登录并开始创作'}
                    className="ml-1 flex h-8 w-8 shrink-0 items-center justify-center rounded-full bg-zinc-950 text-white shadow-sm transition hover:bg-zinc-800 active:scale-95 dark:bg-white dark:text-zinc-950 dark:hover:bg-zinc-200"
                  >
                    <ArrowUp className="h-4 w-4 stroke-[2.3]" />
                  </button>
                </div>
              </div>
            </form>
          </div>
        </div>

        {/* 中层：16:9 演示视频主舞台 + 左右 3D 透视侧翼 */}
        <div
          onMouseEnter={() => setStagePaused(true)}
          onMouseLeave={() => setStagePaused(false)}
          className="group/stage relative mx-auto mt-10 w-full px-5 sm:px-8"
        >
          <div className="relative flex items-center justify-center gap-4 lg:gap-6" style={{ perspective: '1200px' }}>
            <button
              type="button"
              tabIndex={-1}
              aria-label="上一幅舞台作品"
              onClick={() => setSlideIdx((i) => (i - 1 + totalSlides) % totalSlides)}
              style={{ transform: 'rotateY(20deg) scale(0.92)' }}
              className="relative hidden aspect-video h-[176px] shrink-0 cursor-pointer overflow-hidden rounded-2xl border border-black/[0.08] opacity-42 transition-opacity duration-500 hover:opacity-75 xl:block dark:border-white/[0.08] dark:opacity-32 dark:hover:opacity-55"
            >
              <img src={prevSlide.poster} alt="" className="h-full w-full object-cover" />
              <div className="pointer-events-none absolute inset-0 bg-gradient-to-r from-[#FAFAFA]/90 via-transparent to-transparent dark:from-[#050507]/85" />
            </button>

            <div className="relative aspect-video w-full max-w-[660px] overflow-hidden rounded-2xl border border-black/[0.08] bg-black shadow-[0_24px_65px_-20px_rgba(15,23,42,0.22)] dark:border-white/[0.12] dark:shadow-[0_28px_80px_-24px_rgba(0,0,0,0.9)]">
              <div className="portal-geist-mono pointer-events-none absolute left-3 top-3 z-20 rounded-md border border-white/15 bg-black/55 px-2.5 py-1 text-[0.6875rem] text-white/85 backdrop-blur-md">
                {currentSlide.engine}
              </div>

              {videoActive ? (
                <video
                  key={currentSlide.video}
                  src={currentSlide.video}
                  poster={currentSlide.poster}
                  autoPlay
                  muted
                  loop
                  playsInline
                  preload="metadata"
                  className="h-full w-full object-contain"
                />
              ) : (
                <img src={currentSlide.poster} alt={currentSlide.engine} className="h-full w-full object-contain" />
              )}

              <button
                type="button"
                aria-label="上一幕"
                onClick={() => setSlideIdx((i) => (i - 1 + totalSlides) % totalSlides)}
                className="absolute left-3.5 top-1/2 z-20 hidden h-8.5 w-8.5 -translate-y-1/2 items-center justify-center rounded-full border border-white/20 bg-black/45 text-white/85 opacity-0 backdrop-blur-md transition group-hover/stage:opacity-100 hover:bg-black/70 hover:text-white sm:inline-flex"
              >
                <ChevronLeft className="h-4 w-4" />
              </button>
              <button
                type="button"
                aria-label="下一幕"
                onClick={() => setSlideIdx((i) => (i + 1) % totalSlides)}
                className="absolute right-3.5 top-1/2 z-20 hidden h-8.5 w-8.5 -translate-y-1/2 items-center justify-center rounded-full border border-white/20 bg-black/45 text-white/85 opacity-0 backdrop-blur-md transition group-hover/stage:opacity-100 hover:bg-black/70 hover:text-white sm:inline-flex"
              >
                <ChevronRight className="h-4 w-4" />
              </button>

              <div className="absolute inset-x-0 bottom-3 z-20 flex items-center justify-center gap-2">
                {HERO_STAGE_SLIDES.map((s, idx) => (
                  <button
                    key={s.engine}
                    type="button"
                    aria-label={s.engine}
                    onClick={() => setSlideIdx(idx)}
                    className={`h-1.5 rounded-full transition-all duration-300 ${
                      idx === slideIdx ? 'w-6 bg-white shadow-sm' : 'w-1.5 bg-white/45 hover:bg-white/80'
                    }`}
                  />
                ))}
              </div>
            </div>

            <button
              type="button"
              tabIndex={-1}
              aria-label="下一幅舞台作品"
              onClick={() => setSlideIdx((i) => (i + 1) % totalSlides)}
              style={{ transform: 'rotateY(-20deg) scale(0.92)' }}
              className="relative hidden aspect-video h-[176px] shrink-0 cursor-pointer overflow-hidden rounded-2xl border border-black/[0.08] opacity-42 transition-opacity duration-500 hover:opacity-75 xl:block dark:border-white/[0.08] dark:opacity-32 dark:hover:opacity-55"
            >
              <img src={nextSlide.poster} alt="" className="h-full w-full object-cover" />
              <div className="pointer-events-none absolute inset-0 bg-gradient-to-l from-[#FAFAFA]/90 via-transparent to-transparent dark:from-[#050507]/85" />
            </button>
          </div>

          <div
            aria-hidden="true"
            className={`pointer-events-none mx-auto -mt-3 h-10 max-w-[560px] rounded-full blur-3xl transition-colors duration-700 ${currentSlide.glowClass}`}
          />
        </div>
      </div>
    </section>
  );
}
