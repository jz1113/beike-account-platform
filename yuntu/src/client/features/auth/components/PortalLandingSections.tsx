import { useEffect, useMemo, useRef, useState } from 'react';
import { createPortal } from 'react-dom';
import { X } from 'lucide-react';
import { useModalDialog } from '@client/shared/hooks/useModalDialog';
import { GeistSectionHeader } from './PortalGeistPrimitives';
import PortalModelSphere from './PortalModelSphere';
import { MODEL_ECOSYSTEM_CATEGORIES, PORTAL_INFO_DOCS, THEATER_WORKS, type PortalInfoDocKey } from './PortalLandingData';
import { usePortalVideoActive } from './usePortalVideoActive';

export { PortalCanvasSection } from './PortalCanvasSection';

type TheaterFilter = 'all' | 'image' | 'video';

/** 第 3 屏：精选作品展映舞台（Geist 等宽章节头 + 全出血横屏巨幕 / 竖版无损画框）。 */
export function PortalTheaterSection({ paused = false }: { paused?: boolean }) {
  const [theaterFilter, setTheaterFilter] = useState<TheaterFilter>('all');
  const [theaterIndex, setTheaterIndex] = useState(0);
  const [theaterPaused, setTheaterPaused] = useState(false);
  const sectionRef = useRef<HTMLElement>(null);
  const videoActive = usePortalVideoActive(sectionRef, paused);

  const works = useMemo(
    () => (theaterFilter === 'all' ? THEATER_WORKS : THEATER_WORKS.filter((w) => w.kind === theaterFilter)),
    [theaterFilter],
  );
  const safeIdx = works.length > 0 ? ((theaterIndex % works.length) + works.length) % works.length : 0;
  const activeWork = works[safeIdx] || THEATER_WORKS[0];
  const isPortraitWork = activeWork.orientation === 'portrait';

  useEffect(() => {
    setTheaterIndex(0);
  }, [theaterFilter]);

  useEffect(() => {
    if (theaterPaused || paused || !videoActive || works.length <= 1) return;
    const timer = window.setInterval(() => {
      setTheaterIndex((prev) => (prev + 1) % works.length);
    }, 5200);
    return () => window.clearInterval(timer);
  }, [theaterPaused, paused, videoActive, works.length]);

  return (
    <section
      ref={sectionRef}
      id="works"
      onMouseEnter={() => setTheaterPaused(true)}
      onMouseLeave={() => setTheaterPaused(false)}
      className="relative flex h-screen min-h-[720px] w-full flex-col justify-between overflow-hidden border-t border-white/[0.08] bg-[#050507] text-white"
    >
      {activeWork.kind === 'video' && activeWork.video && videoActive ? (
        <video
          key={activeWork.video}
          src={activeWork.video}
          poster={activeWork.poster}
          autoPlay
          muted
          loop
          playsInline
          preload="metadata"
          className="absolute inset-0 h-full w-full object-cover"
        />
      ) : isPortraitWork ? (
        <img
          key={`${activeWork.poster}-bg`}
          src={activeWork.poster}
          alt=""
          aria-hidden="true"
          className="absolute inset-0 h-full w-full scale-110 object-cover opacity-42 blur-3xl transition-all duration-700"
        />
      ) : (
        <img key={activeWork.poster} src={activeWork.poster} alt={activeWork.title} className="absolute inset-0 h-full w-full object-cover" />
      )}

      <div className="pointer-events-none absolute inset-0 bg-gradient-to-t from-black/90 via-black/28 to-black/62" />
      <div className="pointer-events-none absolute inset-0 bg-gradient-to-r from-black/72 via-transparent to-black/35" />

      {/* 顶部左对齐结构化标题与筛选胶囊栏 */}
      <div className="relative z-20 mx-auto flex w-full max-w-[1320px] flex-col justify-between gap-4 px-5 pt-24 sm:flex-row sm:items-end sm:px-8 lg:px-12">
        <div>
          <h2 style={{ textWrap: 'balance' }} className="text-[clamp(1.4rem,1.05rem+1.35vw,2.15rem)] font-semibold leading-[1.2] tracking-[-0.03em] text-white">
            真实商业场景 · 原生高动态成片展映
          </h2>
        </div>

        <div className="inline-flex self-start items-center gap-1 rounded-full border border-white/15 bg-black/50 p-1 backdrop-blur-md sm:self-auto">
          {(
            [
              { id: 'all', label: '全部精选' },
              { id: 'video', label: '视频成片' },
              { id: 'image', label: '图片作品' },
            ] as const
          ).map((opt) => (
            <button
              key={opt.id}
              type="button"
              onClick={() => setTheaterFilter(opt.id)}
              className={`rounded-full px-4 py-1 text-xs font-medium leading-[1.2] transition ${
                theaterFilter === opt.id ? 'bg-white text-zinc-950' : 'text-white/75 hover:text-white'
              }`}
            >
              {opt.label}
            </button>
          ))}
        </div>
      </div>

      {/* 竖版商业海报居中无损展映画框 */}
      {isPortraitWork && (
        <div className="relative z-10 my-auto flex min-h-0 flex-1 items-center justify-center px-6 py-4">
          <img
            key={activeWork.poster}
            src={activeWork.poster}
            alt={activeWork.title}
            className="max-h-[calc(100vh-19rem)] w-auto rounded-2xl object-contain shadow-[0_32px_90px_rgba(0,0,0,0.82)] ring-1 ring-white/18 transition-all duration-500"
          />
        </div>
      )}

      {/* 底部作品信息与缩略图切换器 */}
      <div className="relative z-20 mx-auto flex w-full max-w-[1320px] flex-col items-start justify-between gap-6 px-5 pb-10 sm:px-8 lg:flex-row lg:items-end lg:px-12">
        <div className="min-w-0 flex-1">
          <span className="portal-geist-mono mb-2 inline-block rounded-md border border-white/15 bg-black/45 px-2.5 py-0.5 text-[0.72rem] tracking-[0.06em] text-white/80 backdrop-blur">
            {activeWork.model}
          </span>
          <h3 style={{ textWrap: 'balance' }} className="text-[clamp(1.4rem,1.05rem+1.6vw,2.25rem)] font-semibold leading-[1.22] tracking-[-0.03em] text-white">
            {activeWork.title}
          </h3>
          <p style={{ textWrap: 'pretty' }} className="mt-1.5 max-w-[46ch] text-[0.875rem] leading-[1.6] text-white/76">
            {activeWork.subtitle}
          </p>
        </div>

        <div className="flex shrink-0 items-center gap-2">
          {works.map((w, idx) => (
            <button
              key={w.title}
              type="button"
              onClick={() => setTheaterIndex(idx)}
              title={w.title}
              className={`relative h-12 w-20 overflow-hidden rounded-lg border transition-all ${
                idx === safeIdx ? 'scale-105 border-white ring-2 ring-white/40' : 'border-white/25 opacity-60 hover:opacity-100'
              }`}
            >
              <img src={w.poster} alt={w.title} className="h-full w-full object-cover" />
            </button>
          ))}
          <button
            type="button"
            onClick={() => setTheaterIndex((i) => (i + 1) % works.length)}
            aria-label="下一部作品"
            className="inline-flex h-12 w-8 items-center justify-center rounded-lg border border-white/20 bg-black/40 text-sm text-white backdrop-blur transition hover:bg-white/20"
          >
            ›
          </button>
        </div>
      </div>
    </section>
  );
}

/** 第 4 屏：模型生态矩阵 + 3D 交互旋转球。 */
export function PortalEcosystemSection({
  onSelectModel,
}: {
  onSelectModel: (modelName: string) => void;
}) {
  const [activeCatKey, setActiveCatKey] = useState<string>(MODEL_ECOSYSTEM_CATEGORIES[0].key);
  const activeCat =
    MODEL_ECOSYSTEM_CATEGORIES.find((c) => c.key === activeCatKey) || MODEL_ECOSYSTEM_CATEGORIES[0];

  return (
    <section
      id="ecosystem"
      className="relative w-full border-t border-zinc-200/80 bg-[#FAFAFA] transition-colors dark:border-white/[0.08] dark:bg-[#050507]"
    >
      <div className="relative mx-auto w-full max-w-[1320px] px-5 py-20 sm:px-8 lg:px-12 lg:py-24">
        <div className="grid grid-cols-1 items-center gap-12 lg:grid-cols-[1.02fr_1fr]">
          <div>
            <GeistSectionHeader
              titleLine1="我们持续集成"
              titleLine2="全球多模态旗舰模型。"
              description="告别多平台频繁切换。在对话与无限画布中统一接入全球 16+ 主流多模态大模型，支持平台统一算力结算与个人自有 API Key 直连双模式。"
            />

            {/* 2x2 轻量生态分类矩阵 */}
            <div className="mt-8 grid grid-cols-2 gap-2.5">
              {MODEL_ECOSYSTEM_CATEGORIES.map((cat) => {
                const selected = cat.key === activeCatKey;
                return (
                  <button
                    key={cat.key}
                    type="button"
                    onClick={() => setActiveCatKey(cat.key)}
                    className={`flex items-center justify-between rounded-xl px-4 py-3.5 text-left transition-colors ${
                      selected
                        ? 'bg-zinc-950 text-white dark:bg-white/[0.12] dark:text-white'
                        : 'bg-zinc-100/85 text-zinc-700 hover:bg-zinc-200/70 dark:bg-white/[0.04] dark:text-zinc-300 dark:hover:bg-white/[0.08]'
                    }`}
                  >
                    <span className="text-[0.90625rem] font-semibold tracking-[-0.02em]">{cat.label}</span>
                  </button>
                );
              })}
            </div>

            <p
              style={{ textWrap: 'pretty' }}
              className="mt-4 min-h-[44px] max-w-[44ch] text-[0.875rem] leading-[1.65] text-zinc-600 dark:text-zinc-300"
            >
              {activeCat.detail}。支持在对话与同一张节点画布内按需自由切换模型。
            </p>
          </div>

          <PortalModelSphere variant="framed" showCaption onSelectModel={onSelectModel} />
        </div>
      </div>
    </section>
  );
}

/** 正式软件服务条款 / 隐私政策 / 接入指南弹窗。 */
export function PortalInfoModal({
  docKey,
  onClose,
}: {
  docKey: PortalInfoDocKey | null;
  onClose: () => void;
}) {
  const isOpen = docKey !== null;
  const dialogRef = useModalDialog(isOpen, onClose);
  const doc = docKey ? PORTAL_INFO_DOCS[docKey] : null;
  if (!doc || typeof document === 'undefined') return null;

  return createPortal(
    <div
      className="fixed inset-0 z-[95] flex items-center justify-center overscroll-contain bg-black/70 p-4 backdrop-blur-sm"
      onClick={(e) => {
        if (e.target === e.currentTarget) onClose();
      }}
    >
      <div
        ref={dialogRef}
        role="dialog"
        aria-modal="true"
        tabIndex={-1}
        className="flex max-h-[84vh] w-full max-w-[680px] flex-col overflow-hidden rounded-2xl border border-zinc-200 bg-white text-zinc-900 shadow-2xl outline-none dark:border-zinc-800 dark:bg-zinc-900 dark:text-zinc-100"
      >
        <div className="flex items-start justify-between gap-4 border-b border-zinc-200/80 px-6 py-5 dark:border-zinc-800">
          <div>
            <h3 className="text-[17px] font-semibold text-zinc-950 dark:text-zinc-50">{doc.title}</h3>
            <p className="portal-geist-mono mt-1 text-xs text-zinc-500 dark:text-zinc-400">{doc.updatedAt}</p>
          </div>
          <button
            type="button"
            onClick={onClose}
            aria-label="关闭"
            className="inline-flex h-8 w-8 items-center justify-center rounded-lg text-zinc-400 transition hover:bg-zinc-100 hover:text-zinc-900 dark:hover:bg-zinc-800 dark:hover:text-zinc-100"
          >
            <X className="h-4 w-4" />
          </button>
        </div>

        <div className="space-y-4 overflow-y-auto px-6 py-5 text-[13.5px] leading-relaxed text-zinc-600 dark:text-zinc-300">
          {doc.sections.map((section) => (
            <div key={section.heading} className="space-y-1.5">
              <div className="font-semibold text-zinc-900 dark:text-zinc-100">{section.heading}</div>
              <p style={{ textWrap: 'pretty' }}>{section.body}</p>
            </div>
          ))}
        </div>

        <div className="flex justify-end border-t border-zinc-200/80 px-6 py-3.5 dark:border-zinc-800">
          <button
            type="button"
            onClick={onClose}
            className="inline-flex min-h-9 items-center rounded-full bg-zinc-950 px-5 py-1.5 text-[13px] font-medium leading-[1.2] text-white transition hover:bg-zinc-800 dark:bg-white dark:text-zinc-950 dark:hover:bg-zinc-200"
          >
            我已知晓
          </button>
        </div>
      </div>
    </div>,
    document.body,
  );
}
