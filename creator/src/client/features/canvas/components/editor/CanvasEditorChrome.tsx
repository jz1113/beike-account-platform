import { openCanvasMediaLibrary } from '@client/shared/workspace/canvasWorkspace';
import { useEffect, useId, useRef, useState } from 'react';
import {
  Ellipsis, Plus, ZoomIn, ZoomOut,
  Download, FolderOpen, History, GalleryHorizontalEnd,
  Sun, Moon, Library, X, Map as MapIcon, Scan, ChevronDown, House,
} from 'lucide-react';
import { useI18n } from '@client/shared/i18n';
import { useAppTheme } from '@client/shared/hooks/useAppTheme';
import { canvasZoomMin, canvasZoomMax } from '../../hooks/useCanvasGestures';

function CanvasBrandMark() {
  return <span aria-hidden="true" className="size-7 shrink-0 bg-current [mask:url('/app_logo.png')_center/contain_no-repeat]" />;
}

export interface CanvasEditorChromeProps {
  onAddNode: () => void;
  onArchive: (mode: 'export' | 'import') => void;
  onPublish: () => void;
  onOpenTasks?: () => void;
  tasksOpen: boolean;
  handTool: boolean;
  setHandTool: (value: boolean) => void;
  minimapVisible: boolean;
  onToggleMinimap: () => void;
  onFitContent: () => void;
  setZoom: (zoom: number) => void;
  handleZoom: (delta: number) => void;
  zoom: number;
}

export function CanvasProjectBar({ title, onHome, onOpenProjects }: {
  title: string;
  onHome: () => void;
  onOpenProjects: () => void;
}) {
  const { t } = useI18n();
  const [open, setOpen] = useState(false);
  const menu = useRef<HTMLDivElement>(null);
  const trigger = useRef<HTMLButtonElement>(null);
  const menuId = useId();

  useEffect(() => {
    if (!open) return;
    const dismiss = (event: PointerEvent) => {
      if (event.target instanceof Node && !menu.current?.contains(event.target)) setOpen(false);
    };
    document.addEventListener('pointerdown', dismiss);
    return () => document.removeEventListener('pointerdown', dismiss);
  }, [open]);

  const groupSurface = 'flex h-9 rounded-[10px] border border-zinc-200 bg-zinc-50 p-0.5 dark:border-white/10 dark:bg-[#222222]';

  return <header className="canvas-fixed-ui absolute left-4 top-2 z-[70] flex max-w-[calc(100%-2rem)] items-center gap-2 text-zinc-900 dark:text-zinc-100">
    <div ref={menu} className={`${groupSurface} relative min-w-0 items-center`}
      onBlur={event => { if (!event.currentTarget.contains(event.relatedTarget)) setOpen(false); }}
      onKeyDown={event => {
        if (!open || event.key !== 'Escape') return;
        event.stopPropagation();
        setOpen(false);
        trigger.current?.focus();
      }}>
      <button ref={trigger} type="button" aria-label={t('canvas.projectMenu')} aria-expanded={open} aria-controls={open ? menuId : undefined}
        title={t('canvas.projectMenu')} onClick={() => setOpen(value => !value)}
        className={`flex shrink-0 cursor-pointer items-center gap-1 rounded-[7px] px-2 self-stretch focus-visible:outline-2 focus-visible:outline-offset-[-2px] focus-visible:outline-neutral-500 dark:focus-visible:outline-neutral-400 ${open ? 'bg-zinc-200 dark:bg-white/12' : 'hover:bg-zinc-200 dark:hover:bg-white/10'}`}>
        <CanvasBrandMark />
        <ChevronDown size={11} aria-hidden="true" className={`shrink-0 opacity-70 ${open ? 'rotate-180' : ''}`} />
      </button>
      <h1 title={title} className="max-w-64 truncate border-l border-zinc-200 px-2.5 text-[13px] font-medium dark:border-white/10 sm:px-3">{title}</h1>
      {open && <nav id={menuId} aria-label={t('canvas.projectNavigation')} className="absolute left-0 top-[calc(100%+6px)] w-44 rounded-xl border border-zinc-200 bg-white p-1 text-sm shadow-lg dark:border-white/10 dark:bg-[#242424]">
        {([{ label: t('canvas.returnHome'), Icon: House, run: onHome }, { label: t('canvas.allProjectMenu'), Icon: FolderOpen, run: onOpenProjects }]).map(({ label, Icon, run }) =>
          <button key={label} type="button" onClick={() => { setOpen(false); run(); }}
            className="flex min-h-11 w-full cursor-pointer items-center gap-2 rounded-lg px-2.5 text-left hover:bg-zinc-100 focus-visible:outline-2 focus-visible:outline-offset-[-2px] focus-visible:outline-neutral-500 dark:focus-visible:outline-neutral-400 dark:hover:bg-white/10">
            <Icon size={16} aria-hidden="true" />{label}
          </button>)}
      </nav>}
    </div>
  </header>;
}

export function CanvasEditorChrome(p: CanvasEditorChromeProps) {
  const { t } = useI18n();
  const { isDark, toggleTheme } = useAppTheme();
  const [toolsOpen, setToolsOpen] = useState(false);
  const [zoomOpen, setZoomOpen] = useState(false);
  const zoomControl = useRef<HTMLDivElement>(null);
  const zoomButton = useRef<HTMLButtonElement>(null);
  useEffect(() => {
    if (!zoomOpen) return;
    const dismiss = (event: PointerEvent) => {
      if (event.target instanceof Node && !zoomControl.current?.contains(event.target)) setZoomOpen(false);
    };
    const closeOnEscape = (event: KeyboardEvent) => {
      if (event.key !== 'Escape') return;
      setZoomOpen(false);
      zoomButton.current?.focus();
    };
    window.addEventListener('pointerdown', dismiss);
    window.addEventListener('keydown', closeOnEscape);
    return () => {
      window.removeEventListener('pointerdown', dismiss);
      window.removeEventListener('keydown', closeOnEscape);
    };
  }, [zoomOpen]);
  const tools = useRef<HTMLDivElement>(null);
  const plusButton = useRef<HTMLButtonElement>(null);
  useEffect(() => {
    if (!toolsOpen) return;
    const dismiss = (event: PointerEvent) => {
      if (event.target instanceof Node && !tools.current?.contains(event.target)) setToolsOpen(false);
    };
    const key = (event: KeyboardEvent) => { if (event.key === 'Escape') { setToolsOpen(false); plusButton.current?.focus(); } };
    window.addEventListener('pointerdown', dismiss);
    window.addEventListener('keydown', key);
    return () => {
      window.removeEventListener('pointerdown', dismiss);
      window.removeEventListener('keydown', key);
    };
  }, [toolsOpen]);

  const { handTool, setHandTool } = p;
  useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.ctrlKey || e.metaKey || e.altKey || e.isComposing) return;
      const target = e.target as HTMLElement | null;
      if (target?.closest('input, textarea, select, [contenteditable="true"], [role="dialog"]')) return;
      const key = e.key.toLowerCase();
      if (key === 'v') { e.preventDefault(); setHandTool(false); }
      else if (key === 'h') { e.preventDefault(); setHandTool(true); }
      else if (e.key === 'Escape' && handTool) setHandTool(false);
    };
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, [handTool, setHandTool]);

  const button =
    'flex h-9 w-9 shrink-0 items-center justify-center rounded-xl text-slate-500 dark:text-zinc-400 transition hover:bg-slate-100 dark:hover:bg-white/10 hover:text-slate-900 dark:hover:text-white disabled:opacity-25 cursor-pointer';
  const toolLabel = "relative after:pointer-events-none after:absolute after:left-full after:ml-3 after:translate-x-1 after:whitespace-nowrap after:rounded-full after:bg-zinc-900 after:px-3 after:py-1 after:text-xs after:font-medium after:text-white after:opacity-0 after:shadow-md after:content-[attr(aria-label)] hover:after:translate-x-0 hover:after:opacity-100 focus-visible:after:translate-x-0 focus-visible:after:opacity-100 motion-safe:after:transition motion-safe:after:duration-150 dark:after:bg-[#333336]";
  const railButton = `${button} ${toolLabel} rounded-full hover:ring-1 hover:ring-inset hover:ring-zinc-400/50 focus-visible:ring-1 focus-visible:ring-zinc-400`;
  const activeBtn =
    'bg-emerald-500/15 text-emerald-600 dark:text-emerald-400 ring-1 ring-emerald-500/35 font-semibold';
  const surface =
    'rounded-2xl border border-slate-200/80 dark:border-white/10 bg-white/95 dark:bg-[#202024]/95 shadow-[0_6px_28px_rgba(15,23,42,0.08)] dark:shadow-[0_12px_36px_rgba(0,0,0,0.55)]';

  return (
    <>
      <div
        ref={tools}
        role="toolbar"
        aria-label={t('canvas.tools')}
        className="canvas-fixed-ui absolute left-4 top-[clamp(150px,50%,calc(100%-315px))] z-30 flex w-[50px] -translate-y-1/2 flex-col items-center gap-2 rounded-[24px] border border-black/10 bg-white py-[11px] dark:border-white/10 dark:bg-[#202022]"
      >
        <button type="button" aria-label={t('canvas.addNode')} aria-haspopup="dialog" onClick={p.onAddNode}
          className={`grid size-[34px] cursor-pointer place-items-center rounded-full bg-[#edb699] text-[#19191b] hover:bg-[#f4c7ae] focus-visible:outline-2 focus-visible:outline-neutral-500 dark:focus-visible:outline-neutral-400 ${toolLabel}`}>
          <Plus size={19} aria-hidden="true" />
        </button>
        <button
          type="button"
          className={railButton}
          ref={plusButton}
          aria-label={t('canvas.moreTools')}
          aria-expanded={toolsOpen}
          onClick={() => setToolsOpen(open => !open)}
        >
          {toolsOpen ? <X size={17} /> : <Ellipsis size={19} />}
        </button>
        <button type="button" className={railButton} aria-label={t('canvas.mediaLibrary')} onClick={() => openCanvasMediaLibrary()}>
          <Library size={17} />
        </button>
        <button type="button" className={railButton} aria-label={t('canvas.publishToGallery')} onClick={p.onPublish}>
          <GalleryHorizontalEnd size={17} />
        </button>
        {p.onOpenTasks && (
          <button type="button" data-tool-id="beike-tasks" className={`${railButton} ${p.tasksOpen ? activeBtn : ""}`} aria-label={t('canvas.generationHistory')} aria-expanded={p.tasksOpen} onClick={p.onOpenTasks}>
            <History size={17} />
          </button>
        )}
        {toolsOpen && (
          <div role="dialog" data-canvas-tools-menu aria-label={t('canvas.moreTools')} onWheel={event => event.stopPropagation()}
            className="absolute bottom-0 left-full ml-1.5 max-h-[min(346px,calc(100dvh-16px))] w-[196px] overflow-y-auto overscroll-contain rounded-[15px] border border-black/10 bg-white p-2 text-xs text-zinc-700 sm:bottom-auto sm:top-2 dark:border-white/10 dark:bg-[#202022] dark:text-zinc-200">
            <div className="px-2 py-1 text-zinc-500 dark:text-zinc-400">{t('canvas.projectBackup')}</div>
            {[
              { label: t('canvas.exportProject'), icon: Download, action: () => p.onArchive('export') },
              { label: t('canvas.importProject'), icon: FolderOpen, action: () => p.onArchive('import') },
            ].map(({ label, icon: Icon, action }) => (
              <button key={label} type="button" className="flex w-full cursor-pointer items-center gap-2 rounded-md px-2 py-1.5 text-left hover:bg-black/5 dark:hover:bg-white/10" onClick={() => { setToolsOpen(false); action(); }}>
                <Icon size={15} />{label}
              </button>
            ))}
          </div>
        )}
      </div>
      <div data-canvas-viewport-bar="true" className="canvas-fixed-ui absolute bottom-2 left-4 z-40 text-zinc-600 dark:text-zinc-400">
        <div className="flex h-9 items-center gap-1 rounded-xl border border-black/10 bg-white px-1 dark:border-white/10 dark:bg-[#202022]">
          <button type="button" onClick={toggleTheme} className="grid size-7 cursor-pointer place-items-center rounded-md hover:bg-black/5 dark:hover:bg-white/10"
            title={t(isDark ? 'canvas.useLight' : 'canvas.useDark')} aria-label={t('canvas.toggleTheme')}>
            {isDark ? <Sun size={16} /> : <Moon size={16} />}
          </button>
          <button type="button" onClick={p.onToggleMinimap} aria-label={t('canvas.minimapLabel')} aria-expanded={p.minimapVisible}
            title={t(p.minimapVisible ? 'canvas.hideMinimap' : 'canvas.showMinimap')}
            className="grid size-7 cursor-pointer place-items-center rounded-md hover:bg-black/5 dark:hover:bg-white/10"><MapIcon size={16}/></button>
          <button type="button" onClick={p.onFitContent} title={t('canvas.fitHint')}
            className="flex h-7 cursor-pointer items-center gap-1 rounded-md px-1.5 text-xs font-medium hover:bg-black/5 dark:hover:bg-white/10">
            <Scan size={15} />{t('canvas.fitNodes')}
          </button>
          <span className="h-4 w-px bg-black/10 dark:bg-white/15" />
          <div ref={zoomControl}>
            <button ref={zoomButton} type="button" aria-label={t('canvas.zoomPercent', { percent: Math.round(p.zoom * 100) })}
              aria-expanded={zoomOpen} title={t('canvas.adjustZoom')} onClick={() => setZoomOpen(open => !open)}
              className="h-7 min-w-12 cursor-pointer rounded-md px-1 text-xs font-medium tabular-nums hover:bg-black/5 dark:hover:bg-white/10">{Math.round(p.zoom * 100)}%</button>
            {zoomOpen && <div role="group" aria-label={t('canvas.zoomControls')} className={`absolute bottom-full left-0 mb-2 flex items-center gap-1.5 px-1.5 py-1 ${surface}`}>
              <button type="button" className={button} aria-label={t('canvas.zoomOut')} disabled={p.zoom <= canvasZoomMin} onClick={() => p.handleZoom(-0.1)}><ZoomOut size={16}/></button>
              <input type="range" aria-label={t('canvas.zoomLevel')} aria-valuetext={`${Math.round(p.zoom * 100)}%`}
                min={canvasZoomMin * 100} max={canvasZoomMax * 100} value={Math.round(p.zoom * 100)}
                onChange={event => p.setZoom(event.currentTarget.valueAsNumber / 100)}
                className="w-24 cursor-pointer accent-neutral-600 dark:accent-neutral-300" />
              <span className="w-10 text-right text-xs font-medium tabular-nums">{Math.round(p.zoom * 100)}%</span>
              <button type="button" className={button} aria-label={t('canvas.zoomIn')} disabled={p.zoom >= canvasZoomMax} onClick={() => p.handleZoom(0.1)}><ZoomIn size={16}/></button>
              <button type="button" className="h-7 rounded-md px-1.5 text-xs hover:bg-black/5 dark:hover:bg-white/10"
                onClick={() => p.setZoom(1)} aria-label={t('canvas.resetZoom100')}>100%</button>
              <button type="button" className={button} aria-label={t('canvas.closeZoom')} onClick={() => {setZoomOpen(false);zoomButton.current?.focus();}}><X size={16}/></button>
            </div>}
          </div>
        </div>
      </div>
    </>
  );
}
