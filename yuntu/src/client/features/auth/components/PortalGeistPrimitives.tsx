import type { ReactNode } from 'react';

/** 首屏同心几何星轨背景（复刻 Vercel Design 暗房天文仪轨道环与微星芒）。 */
export function HeroOrbitalBackdrop() {
  return (
    <div
      aria-hidden="true"
      className="pointer-events-none absolute inset-0 overflow-hidden select-none"
    >
      {/* 中心柔和舞台聚光晕 */}
      <div className="absolute left-1/2 top-[24%] h-[560px] w-[560px] -translate-x-1/2 -translate-y-1/2 rounded-full bg-[radial-gradient(circle,rgba(24,24,27,0.05)_0%,rgba(24,24,27,0.012)_48%,transparent_72%)] dark:bg-[radial-gradient(circle,rgba(255,255,255,0.075)_0%,rgba(255,255,255,0.018)_46%,transparent_72%)] sm:h-[760px] sm:w-[760px]" />

      {/* 三层 1px 同心几何轨道圆环与轨道星芒 */}
      <svg
        viewBox="0 0 1000 1000"
        className="absolute left-1/2 top-[25%] h-[620px] w-[620px] -translate-x-1/2 -translate-y-1/2 text-zinc-900/[0.08] dark:text-white/[0.11] sm:h-[820px] sm:w-[820px] lg:h-[940px] lg:w-[940px]"
        fill="none"
      >
        <defs>
          <radialGradient id="hero-orbit-fade" cx="50%" cy="50%" r="50%">
            <stop offset="40%" stopColor="white" stopOpacity="1" />
            <stop offset="100%" stopColor="white" stopOpacity="0.12" />
          </radialGradient>
          <mask id="hero-orbit-mask">
            <rect width="1000" height="1000" fill="url(#hero-orbit-fade)" />
          </mask>
        </defs>
        <g mask="url(#hero-orbit-mask)">
          <circle cx="500" cy="500" r="220" stroke="currentColor" strokeWidth="1" />
          <circle cx="500" cy="500" r="340" stroke="currentColor" strokeWidth="1" />
          <circle cx="500" cy="500" r="460" stroke="currentColor" strokeWidth="1" strokeDasharray="3 7" />

          {/* 轨道十字与星芒节点 */}
          <path d="M352 336V348M346 342H358" stroke="currentColor" strokeWidth="1.25" strokeOpacity="0.9" />
          <path d="M674 366L678 370M678 366L674 370" stroke="currentColor" strokeWidth="1.2" strokeOpacity="0.85" />
          <path d="M500 151V169M491 160H509" stroke="currentColor" strokeWidth="1.25" strokeOpacity="0.95" />
          <circle cx="242" cy="596" r="2.2" fill="currentColor" fillOpacity="0.65" />
          <circle cx="776" cy="574" r="2.2" fill="currentColor" fillOpacity="0.65" />
        </g>
      </svg>
    </div>
  );
}

interface GeistSectionHeaderProps {
  indexLabel?: string;
  titleLine1: ReactNode;
  titleLine2: ReactNode;
  description: string;
  action?: ReactNode;
  tone?: 'auto' | 'dark';
}

/** 统一章节左对齐双行排印头部（可选编号 + 双行紧凑标题 + 44ch 限宽导语 + 右侧操作槽）。 */
export function GeistSectionHeader({
  indexLabel,
  titleLine1,
  titleLine2,
  description,
  action,
  tone = 'auto',
}: GeistSectionHeaderProps) {
  const isForcedDark = tone === 'dark';
  return (
    <div className="flex flex-col justify-between gap-6 lg:flex-row lg:items-end">
      <div className="min-w-0">
        {indexLabel ? (
          <div
            className={`portal-geist-mono mb-3.5 inline-flex items-center gap-2 text-[0.75rem] uppercase tracking-[0.14em] ${
              isForcedDark ? 'text-white/50' : 'text-zinc-400 dark:text-white/45'
            }`}
          >
            <span className="inline-block h-px w-4 bg-current opacity-60" aria-hidden="true" />
            <span>{indexLabel}</span>
          </div>
        ) : null}

        <h2
          style={{ textWrap: 'balance' }}
          className={`text-[clamp(1.65rem,1.15rem+1.85vw,2.65rem)] font-semibold leading-[1.18] tracking-[-0.036em] ${
            isForcedDark ? 'text-white' : 'text-zinc-950 dark:text-white'
          }`}
        >
          <span className="block">{titleLine1}</span>
          <span className="mt-0.5 flex flex-wrap items-center gap-x-2 gap-y-1">{titleLine2}</span>
        </h2>

        <p
          style={{ textWrap: 'pretty' }}
          className={`mt-4 max-w-[44ch] text-[0.9375rem] leading-[1.68] ${
            isForcedDark ? 'text-white/62' : 'text-zinc-500 dark:text-zinc-400'
          }`}
        >
          {description}
        </p>
      </div>

      {action && <div className="shrink-0">{action}</div>}
    </div>
  );
}
