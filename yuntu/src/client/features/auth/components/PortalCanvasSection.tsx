import { useEffect, useRef, useState } from 'react';
import {
  ArrowUp,
  ChevronDown,
  Download,
  Image as ImageIcon,
  Maximize2,
  MoreHorizontal,
  Pause,
  Plus,
  Sparkles,
  Video as VideoIcon,
  Volume2,
} from 'lucide-react';
import { getModelLogoDataUri } from '@client/shared/ui/ModelIcons';
import { GeistSectionHeader } from './PortalGeistPrimitives';
import { CANVAS_WORKFLOW_CASES } from './PortalLandingData';
import { usePortalVideoActive } from './usePortalVideoActive';

interface CanvasSectionProps {
  isDark: boolean;
  authenticated: boolean;
  paused?: boolean;
  onStartAction: () => void;
}

/** 门户第 2 屏：无限节点画布工程编排演示（沿用 Vercel 1px 建筑导轨与 Geist 左对齐章节头）。 */
export function PortalCanvasSection({
  isDark,
  authenticated,
  paused = false,
  onStartAction,
}: CanvasSectionProps) {
  const [caseIdx, setCaseIdx] = useState(0);
  const currentCase = CANVAS_WORKFLOW_CASES[caseIdx] || CANVAS_WORKFLOW_CASES[0];
  const [activeRefId, setActiveRefId] = useState<string>(currentCase.refs[0].id);
  const sectionRef = useRef<HTMLElement>(null);
  const videoActive = usePortalVideoActive(sectionRef, paused);

  useEffect(() => {
    setActiveRefId(currentCase.refs[0].id);
  }, [currentCase]);

  const modelLogo = getModelLogoDataUri(currentCase.output.modelId, isDark);

  const dotBg = {
    backgroundImage: isDark
      ? 'radial-gradient(rgba(255,255,255,0.08) 1.15px, transparent 1.15px)'
      : 'radial-gradient(rgba(15,23,42,0.085) 1.15px, transparent 1.15px)',
    backgroundSize: '20px 20px',
  };

  return (
    <section
      ref={sectionRef}
      id="canvas-engine"
      className="relative w-full border-t border-zinc-200/80 bg-white transition-colors dark:border-white/[0.08] dark:bg-[#08080A]"
    >
      <div className="relative mx-auto w-full max-w-[1320px] px-5 py-20 sm:px-8 lg:px-12 lg:py-24">
        <GeistSectionHeader
          titleLine1="自由编排每一处"
          titleLine2="视觉节点与推理链路。"
          description="将多张参考图、内联 @ 引用提示词与生成节点自由连线编排，每一次推理路径和参数迭代清晰可追溯。"
          action={
            <div className="inline-flex items-center gap-1 rounded-full border border-zinc-200/90 bg-zinc-100/80 p-1 dark:border-white/10 dark:bg-white/[0.04]">
              {CANVAS_WORKFLOW_CASES.map((item, idx) => {
                const selected = idx === caseIdx;
                return (
                  <button
                    key={item.id}
                    type="button"
                    onClick={() => setCaseIdx(idx)}
                    className={`rounded-full px-4 py-1.5 text-[0.78125rem] font-medium leading-[1.2] transition-all ${
                      selected
                        ? 'bg-white text-zinc-950 shadow-xs dark:bg-zinc-900 dark:text-white'
                        : 'text-zinc-500 hover:text-zinc-900 dark:text-zinc-400 dark:hover:text-white'
                    }`}
                  >
                    {item.tabLabel}
                  </button>
                );
              })}
            </div>
          }
        />

        {/* 真实无限画布视窗 */}
        <div
          style={dotBg}
          className="relative mt-10 overflow-hidden rounded-[22px] border border-zinc-200/90 bg-[#F4F5F7] px-5 py-10 shadow-[0_24px_70px_-34px_rgba(15,23,42,0.14)] sm:px-10 sm:py-12 dark:border-white/[0.09] dark:bg-[#0D0D10]"
        >
          <div className="relative mx-auto grid max-w-[1200px] grid-cols-1 items-center gap-8 lg:grid-cols-[256px_132px_minmax(0,1fr)] lg:gap-0">
            {/* 左列：3 个参考图片节点 */}
            <div className="grid grid-cols-3 gap-3.5 sm:gap-5 lg:grid-cols-1 lg:gap-6">
              {currentCase.refs.map((refNode) => {
                const active = activeRefId === refNode.id;
                return (
                  <div
                    key={refNode.id}
                    role="button"
                    tabIndex={0}
                    onClick={() => setActiveRefId(refNode.id)}
                    onKeyDown={(e) => {
                      if (e.key === 'Enter' || e.key === ' ') {
                        e.preventDefault();
                        setActiveRefId(refNode.id);
                      }
                    }}
                    className="group relative cursor-pointer text-left focus:outline-none"
                  >
                    <div className="mb-1.5 flex items-center justify-between gap-2 px-1 text-[11px] text-slate-500 dark:text-zinc-400">
                      <span className="inline-flex min-w-0 items-center gap-1.5 font-medium text-slate-700 dark:text-zinc-200">
                        <ImageIcon className="h-3.5 w-3.5 shrink-0 text-slate-400 dark:text-zinc-500" />
                        <span className="truncate">{refNode.title}</span>
                      </span>
                      <span className="portal-geist-mono hidden shrink-0 text-[10px] text-slate-400 sm:inline dark:text-zinc-500">
                        {refNode.resolution}
                      </span>
                    </div>

                    <div
                      className={`relative overflow-hidden rounded-2xl bg-white transition-all duration-200 dark:bg-[#18181B] ${
                        active
                          ? 'ring-2 ring-blue-500 shadow-[0_14px_32px_-12px_rgba(59,130,246,0.32)]'
                          : 'ring-1 ring-black/[0.08] shadow-[0_6px_20px_-8px_rgba(15,23,42,0.12)] hover:ring-black/[0.18] dark:ring-white/[0.10] dark:hover:ring-white/[0.22]'
                      }`}
                    >
                      <img
                        src={refNode.src}
                        alt={refNode.title}
                        className="aspect-[16/10] w-full object-cover transition-transform duration-500 group-hover:scale-[1.03]"
                      />
                    </div>

                    <span
                      aria-hidden="true"
                      className={`absolute -right-1.5 top-[58%] z-10 hidden h-3 w-3 -translate-y-1/2 rounded-full border-2 bg-white transition-colors lg:block dark:bg-[#18181B] ${
                        active
                          ? 'scale-110 border-blue-500 shadow-xs'
                          : 'border-slate-300 dark:border-zinc-600'
                      }`}
                    />
                  </div>
                );
              })}
            </div>

            <div className="relative hidden h-[430px] w-full lg:block" aria-hidden="true">
              <svg viewBox="0 0 132 430" className="h-full w-full overflow-visible" fill="none">
                {currentCase.refs.map((refNode, idx) => {
                  const yStart = idx === 0 ? 76 : idx === 1 ? 215 : 354;
                  const yEnd = 162;
                  const active = activeRefId === refNode.id;
                  const d = `M 0 ${yStart} C 66 ${yStart}, 66 ${yEnd}, 132 ${yEnd}`;
                  return (
                    <path
                      key={refNode.id}
                      d={d}
                      stroke={active ? '#3B82F6' : isDark ? 'rgba(255,255,255,0.18)' : 'rgba(100,116,139,0.28)'}
                      strokeWidth={active ? 2.2 : 1.5}
                    />
                  );
                })}
                <circle cx={132} cy={162} r={5} fill="#FFFFFF" stroke="#3B82F6" strokeWidth={2.5} />
              </svg>
            </div>

            <div className="relative">
              <div className="mb-2 flex items-center justify-between gap-2 px-1">
                <span className="inline-flex min-w-0 items-center gap-1.5 text-xs font-medium text-slate-700 dark:text-zinc-200">
                  {currentCase.output.kind === 'video' ? (
                    <VideoIcon className="h-3.5 w-3.5 shrink-0 text-blue-500" />
                  ) : (
                    <ImageIcon className="h-3.5 w-3.5 shrink-0 text-blue-500" />
                  )}
                  <span className="truncate">{currentCase.output.nodeTitle}</span>
                  <span className="portal-geist-mono ml-1 text-[11px] font-normal text-slate-400 dark:text-zinc-500">
                    {currentCase.output.resolution}
                  </span>
                </span>

                <div className="inline-flex items-center gap-1 rounded-full border border-black/[0.07] bg-white/90 px-2 py-1 text-slate-500 shadow-2xs backdrop-blur dark:border-white/10 dark:bg-[#1E1E22] dark:text-zinc-300">
                  <button
                    type="button"
                    onClick={onStartAction}
                    title="在画布中查看"
                    aria-label="在画布中查看"
                    className="rounded-full p-1 transition hover:bg-black/5 hover:text-slate-900 dark:hover:bg-white/10 dark:hover:text-white"
                  >
                    <Download className="h-3.5 w-3.5" />
                  </button>
                  <button
                    type="button"
                    onClick={onStartAction}
                    title="全屏预览"
                    aria-label="全屏预览"
                    className="rounded-full p-1 transition hover:bg-black/5 hover:text-slate-900 dark:hover:bg-white/10 dark:hover:text-white"
                  >
                    <Maximize2 className="h-3.5 w-3.5" />
                  </button>
                </div>
              </div>

              <div className="relative rounded-2xl bg-zinc-950 shadow-[0_22px_55px_-18px_rgba(15,23,42,0.28)]">
                <div className="relative aspect-video w-full overflow-hidden rounded-2xl">
                  {currentCase.output.kind === 'video' && currentCase.output.video ? (
                    <>
                      {videoActive ? (
                        <video
                          key={currentCase.output.video}
                          src={currentCase.output.video}
                          poster={currentCase.output.poster}
                          autoPlay
                          muted
                          loop
                          playsInline
                          preload="metadata"
                          className="h-full w-full object-cover"
                        />
                      ) : (
                        <img src={currentCase.output.poster} alt={currentCase.output.nodeTitle} className="h-full w-full object-cover" />
                      )}
                      <div className="pointer-events-none absolute inset-x-0 bottom-0 flex items-center gap-3 bg-gradient-to-t from-black/75 via-black/25 to-transparent px-4 pt-6 pb-2.5 text-white">
                        <Pause className="h-3.5 w-3.5 shrink-0 fill-current opacity-90" />
                        <span className="portal-geist-mono text-[11px] text-white/85">
                          0:02 / {currentCase.output.durationText || '0:05'}
                        </span>
                        <div className="h-1 flex-1 overflow-hidden rounded-full bg-white/25">
                          <div className="h-full w-2/5 rounded-full bg-white" />
                        </div>
                        <Volume2 className="h-3.5 w-3.5 shrink-0 opacity-85" />
                      </div>
                    </>
                  ) : (
                    <div className="relative flex h-full w-full items-center justify-center overflow-hidden bg-zinc-900 py-3">
                      <img src={currentCase.output.poster} alt="" aria-hidden="true" className="absolute inset-0 h-full w-full scale-110 object-cover opacity-40 blur-2xl" />
                      <img
                        key={currentCase.output.poster}
                        src={currentCase.output.poster}
                        alt={currentCase.output.nodeTitle}
                        className="relative z-10 h-full w-auto rounded-xl object-contain shadow-2xl ring-1 ring-white/15"
                      />
                    </div>
                  )}
                </div>
              </div>

              <div className="mt-3 rounded-2xl border border-black/[0.1] bg-white px-3.5 pt-3 pb-2.5 text-slate-700 shadow-[0_12px_32px_-8px_rgba(0,0,0,0.14)] dark:border-zinc-800 dark:bg-[#19191C] dark:text-zinc-200">
                <div className="mb-2 flex items-center justify-between gap-2">
                  <div className="flex flex-wrap items-center gap-2">
                    <button
                      type="button"
                      onClick={onStartAction}
                      aria-label="添加参考图"
                      title="添加本地或画布参考节点"
                      className="flex size-[38px] items-center justify-center rounded-[10px] border border-zinc-200 bg-zinc-100 text-zinc-500 transition hover:bg-zinc-200/80 hover:text-zinc-800 dark:border-white/[0.1] dark:bg-white/[0.08] dark:text-white/60 dark:hover:bg-white/[0.14] dark:hover:text-white"
                    >
                      <Plus className="h-[18px] w-[18px]" strokeWidth={1.75} />
                    </button>

                    {currentCase.refs.map((refNode) => {
                      const selected = activeRefId === refNode.id;
                      return (
                        <button
                          key={refNode.id}
                          type="button"
                          onClick={() => setActiveRefId(refNode.id)}
                          title={refNode.title}
                          className={`group relative size-[38px] overflow-hidden rounded-[10px] border transition ${
                            selected
                              ? 'border-blue-500 ring-2 ring-blue-500/25'
                              : 'border-black/10 opacity-85 hover:opacity-100 dark:border-white/15'
                          }`}
                        >
                          <img src={refNode.src} alt={refNode.mention} className="h-full w-full object-cover" />
                          <span className="absolute inset-x-0 bottom-0 bg-black/60 py-0.2 text-center text-[9.5px] font-medium leading-tight text-white">
                            {refNode.shortTag}
                          </span>
                        </button>
                      );
                    })}
                  </div>

                  <button
                    type="button"
                    onClick={onStartAction}
                    aria-label="展开输入框"
                    className="flex h-6 w-6 items-center justify-center rounded-lg text-slate-400 transition hover:bg-slate-100 hover:text-slate-700 dark:text-zinc-400 dark:hover:bg-white/[0.08] dark:hover:text-white"
                  >
                    <Maximize2 className="h-3.5 w-3.5" />
                  </button>
                </div>

                <div className="py-1 text-[0.8125rem] leading-[1.8] text-slate-700 dark:text-zinc-200">
                  {currentCase.output.segments.map((seg, idx) => {
                    if (seg.type === 'text') return <span key={idx}>{seg.value}</span>;
                    const ref = currentCase.refs[seg.refIndex];
                    if (!ref) return null;
                    const highlighted = activeRefId === ref.id;
                    return (
                      <button
                        key={idx}
                        type="button"
                        onClick={() => setActiveRefId(ref.id)}
                        className={`mx-0.5 inline-flex items-center gap-1 rounded-md border px-1.5 py-0.5 align-baseline text-xs font-medium transition ${
                          highlighted
                            ? 'border-blue-400/80 bg-blue-50 text-blue-700 dark:border-blue-400/50 dark:bg-blue-500/20 dark:text-blue-200'
                            : 'border-slate-200 bg-slate-100 text-slate-700 hover:bg-slate-200/70 dark:border-white/12 dark:bg-white/[0.08] dark:text-zinc-200'
                        }`}
                      >
                        <img src={ref.src} alt="" className="h-3.5 w-3.5 rounded-[3px] object-cover" />
                        <span>@{ref.mention}</span>
                      </button>
                    );
                  })}
                </div>

                <div className="mt-2.5 flex flex-wrap items-center justify-between gap-2 border-t border-black/[0.06] pt-2 dark:border-white/[0.08]">
                  <div className="flex min-w-0 flex-wrap items-center gap-1 text-xs">
                    <button
                      type="button"
                      onClick={onStartAction}
                      className="inline-flex min-h-7 items-center gap-1.5 rounded-lg px-2 py-1 font-medium text-zinc-800 transition hover:bg-black/5 dark:text-zinc-100 dark:hover:bg-white/[0.08]"
                    >
                      {modelLogo && <img src={modelLogo} alt={currentCase.output.modelLabel} className="h-3.5 w-3.5 shrink-0 object-contain" />}
                      <span>{currentCase.output.modelLabel}</span>
                      <ChevronDown className="h-3 w-3 opacity-60" />
                    </button>

                    <span className="mx-0.5 h-3.5 w-px bg-black/10 dark:bg-white/12" aria-hidden="true" />

                    <button
                      type="button"
                      onClick={onStartAction}
                      className="portal-geist-mono inline-flex min-h-7 items-center rounded-lg px-2 py-1 text-xs text-zinc-600 transition hover:bg-black/5 dark:text-zinc-300 dark:hover:bg-white/[0.08]"
                    >
                      {currentCase.output.paramsLabel}
                    </button>

                    <span className="mx-0.5 h-3.5 w-px bg-black/10 dark:bg-white/12" aria-hidden="true" />

                    <button
                      type="button"
                      onClick={onStartAction}
                      aria-label="更多参数"
                      className="flex h-7 w-7 items-center justify-center rounded-lg text-zinc-500 transition hover:bg-black/5 hover:text-zinc-800 dark:text-white/70 dark:hover:bg-white/[0.08] dark:hover:text-white"
                    >
                      <MoreHorizontal className="h-4 w-4" />
                    </button>
                  </div>

                  <div className="ml-auto flex items-center gap-1.5">
                    <button
                      type="button"
                      onClick={onStartAction}
                      title={authenticated ? '进入画布开启提示词优化' : '登录体验提示词优化'}
                      aria-label="提示词自动优化"
                      className="flex h-7 w-7 items-center justify-center rounded-full bg-indigo-500/12 text-indigo-600 transition hover:bg-indigo-500/20 dark:bg-white/[0.12] dark:text-amber-300"
                    >
                      <Sparkles className="h-3.5 w-3.5" strokeWidth={1.85} />
                    </button>

                    <button
                      type="button"
                      onClick={onStartAction}
                      title={authenticated ? '在画布中运行此工作流' : '登录体验无限节点画布'}
                      aria-label={authenticated ? '在画布中运行此工作流' : '登录体验无限节点画布'}
                      className="inline-flex h-7 w-7 items-center justify-center rounded-full bg-zinc-900 text-white transition hover:bg-black active:scale-95 dark:bg-[#ECECEF] dark:text-[#262629] dark:hover:bg-white"
                    >
                      <ArrowUp className="h-[15px] w-[15px]" strokeWidth={2.2} />
                    </button>
                  </div>
                </div>
              </div>
            </div>
          </div>
        </div>
      </div>
    </section>
  );
}
