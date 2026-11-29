import { Suspense, useState, type ReactNode } from 'react';
import { isVideoMediaUrl } from '@client/shared/media/mediaHelper';
import { registerRefMediaKind, registerRefMediaName } from '@client/shared/media/refMediaRegistry';
import { AssetHeaderSlotContext } from '@client/shared/hooks/useSafeTimeout';
import { useAppTheme } from '@client/shared/hooks/useAppTheme';
import { useI18n } from '@client/shared/i18n';
import { useAppStore } from '@client/store';
import { lazyWithRetry } from '../routes';
import type { LibraryMedia } from './mediaIndex';

const CanvasRecentProjects = lazyWithRetry(() => import('@client/features/canvas/components/projects/CanvasRecentProjects'));
const MediaLibrary = lazyWithRetry(() => import('./MediaLibrary'));
export type AssetWorkspaceTab = 'history' | 'canvas' | 'media';
const tabs = [
  { id: 'history', label: 'sidebar.generationHistory', href: '/history' },
  { id: 'canvas', label: 'assets.canvas', href: '/history?tab=canvas' },
  { id: 'media', label: 'canvas.mediaLibrary', href: '/library' },
] as const;

/** Keep the draft and add the original asset, including the selected angle of a scene. */
function addLibraryReference(item: LibraryMedia) {
  if (item.kind === 'audio') return;
  const state = useAppStore.getState();
  const video = state.quickGenMode === 'video';
  registerRefMediaKind(item.url, item.kind);
  registerRefMediaName(item.url, item.name);
  if (video && item.kind === 'image' && state.quickVideoRefMode === 'first_last_frame') {
    const { quickVideoFirstFrame: first, quickVideoLastFrame: last } = state;
    if (first === item.url || last === item.url) return;
    if (!first) return state.setQuickVideoFirstFrame(item.url);
    if (!last) return state.setQuickVideoLastFrame(item.url);
    throw new Error('首帧和尾帧都已有素材，请先在首页移除一帧。');
  }
  if (video && item.kind === 'image' && state.quickVideoRefMode === 'multi_frame') {
    state.setQuickVideoMultiFrames([...new Set([...state.quickVideoMultiFrames, item.url])]);
    return;
  }
  const frames = !video ? [] : state.quickVideoRefMode === 'first_last_frame'
    ? [state.quickVideoFirstFrame, state.quickVideoLastFrame].filter((url): url is string => Boolean(url))
    : state.quickVideoRefMode === 'multi_frame' ? state.quickVideoMultiFrames : [];
  const refs = [...new Set([...state.quickRefImages, ...frames, item.url])];
  const useVideo = video || refs.some(isVideoMediaUrl);
  useAppStore.setState({
    quickGenMode: useVideo ? 'video' : 'image',
    quickRefImage: refs[0], quickRefImages: refs,
    ...(useVideo && (item.kind === 'video' || !video || state.quickVideoRefMode === 'text') && { quickVideoRefMode: 'omni' }),
  });
}

function ProjectMediaLibrary({ onOpenHome }: { onOpenHome: () => void }) {
  const { t } = useI18n();
  return (
    <MediaLibrary
      title={t('canvas.mediaLibrary')}
      onUseReference={media => { addLibraryReference(media); onOpenHome(); }}
    />
  );
}

export default function AssetWorkspace({ tab, onTabChange, onEnterCanvas, onOpenHome, children }: {
  tab: AssetWorkspaceTab;
  onTabChange: (tab: AssetWorkspaceTab) => void;
  onEnterCanvas: (id: string) => void;
  onOpenHome: () => void;
  children?: ReactNode;
}) {
  const { t } = useI18n();
  const { backgroundStyle = 'clean' } = useAppTheme();
  const title = t('sidebar.assetWorkspace');
  const [headerSlot, setHeaderSlot] = useState<HTMLDivElement | null>(null);
  return (
    <section aria-label={title} className={`flex min-h-0 flex-1 flex-col text-slate-900 dark:text-[#EDEDED] ${backgroundStyle === 'clean' ? 'bg-white dark:bg-[#111111]' : 'bg-transparent'}`}>
      <div className="flex shrink-0 flex-wrap items-center justify-between gap-3 px-4 pt-3.5 pb-2 sm:px-8">
        <nav aria-label={title} className="flex flex-wrap items-center gap-1.5">
          {tabs.map(item => (
            <a
              key={item.id}
              href={item.href}
              aria-current={tab === item.id ? 'page' : undefined}
              onClick={event => {
                if (event.button !== 0 || event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return;
                event.preventDefault();
                onTabChange(item.id);
              }}
              className={`inline-flex h-9 items-center rounded-full px-4 text-[13px] font-medium leading-[22px] transition-colors focus-visible:outline-2 focus-visible:outline-sky-400 ${
                tab === item.id
                  ? 'bg-slate-900/[0.07] text-slate-950 dark:bg-white/[0.08] dark:text-white'
                  : 'text-slate-500 hover:text-slate-950 dark:text-[#ffffffb2] dark:hover:text-white'
              }`}
            >
              {t(item.label)}
            </a>
          ))}
        </nav>
        <div ref={setHeaderSlot} className="ml-auto flex min-w-0 max-w-full items-center justify-end" />
      </div>
      {tab === 'canvas' ? (
        <AssetHeaderSlotContext.Provider value={headerSlot}>
          <div className="min-h-0 flex-1 overflow-y-auto px-4 pt-1 pb-12 sm:px-8">
            <Suspense fallback={<p role="status" className="py-8 text-sm text-stone-500">{t('canvas.loadingProjects')}</p>}>
              <CanvasRecentProjects variant="library" onEnterCanvas={onEnterCanvas} />
            </Suspense>
          </div>
        </AssetHeaderSlotContext.Provider>
      ) : tab === 'media' ? (
        <div className="flex min-h-0 flex-1 flex-col overflow-hidden">
          <Suspense fallback={<p role="status" className="px-4 py-8 text-sm text-stone-500 sm:px-8">{t('assets.loadingMedia')}</p>}>
            <ProjectMediaLibrary onOpenHome={onOpenHome} />
          </Suspense>
        </div>
      ) : (
        <AssetHeaderSlotContext.Provider value={headerSlot}>
          {children}
        </AssetHeaderSlotContext.Provider>
      )}
    </section>
  );
}
