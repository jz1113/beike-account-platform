import type { JSX } from 'react';
import { type SVGProps } from 'react';
import { Aperture, Film, Layers as LayersIcon, Loader2, MoreHorizontal, PenLine, UserRound } from 'lucide-react';
import {
  CanvasGridSkillsSubmenu,
  CanvasQuickSplitSubmenu,
} from './CanvasImageToolSubmenus';
import { useCanvasStageToolbar } from "./useCanvasStageToolbar";

type renderCanvasStageImageToolsProps = Pick<ReturnType<typeof useCanvasStageToolbar>,
  "hasActiveTool" | "toolsLabel" | "toolsMenuOpen" | "setPinMenuOpen" | "setToolsMenuOpen" | "extracting" | "isVideo" |
  "videoUrl" | "studioCommands" | "closeAllMenus" | "createDepthVideo" | "t" | "handleExtractSingleFrame" | "toolbarRef" |
  "node" | "personMaskStatus" | "isImage" | "settings" | "toggleInlineTool" | "handleSpawnDownstream" | "projectId" |
  "setSelectedNodeId" | "setEditingDrawingId"
> & {
  floatBtnClass: (active?: boolean) => string;
  menuItemClass: (active?: boolean) => string;
  LightingIcon: ({ className, ...props }: SVGProps<SVGSVGElement>) => JSX.Element;
};

export function renderCanvasStageImageTools({
  hasActiveTool, toolsLabel, toolsMenuOpen, setPinMenuOpen, setToolsMenuOpen, extracting, isVideo,
  videoUrl, studioCommands, closeAllMenus, createDepthVideo, t, handleExtractSingleFrame, toolbarRef,
  node, personMaskStatus, isImage, settings, toggleInlineTool, handleSpawnDownstream, projectId,
  setSelectedNodeId, setEditingDrawingId, floatBtnClass, menuItemClass, LightingIcon,
}: renderCanvasStageImageToolsProps) {
  return (
    <div className="flex items-center gap-1">
      <div className="relative flex items-center">
        <button
          type="button"
          className={floatBtnClass(hasActiveTool)}
          data-toolbar-active={hasActiveTool ? 'true' : 'false'}
          data-tip={toolsLabel}
          aria-label={toolsLabel}
          aria-expanded={toolsMenuOpen}
          onClick={(e) => {
            e.stopPropagation();
            setPinMenuOpen(false);
            setToolsMenuOpen((v) => !v);
          }}
        >
          {extracting ? <Loader2 size={16} className="animate-spin" /> : <MoreHorizontal size={16} />}
        </button>
        {toolsMenuOpen && (
          <div
            data-input-image-tools-menu="true"
            className="absolute left-1/2 top-full mt-2 -translate-x-1/2 z-[140] inline-flex min-w-[144px] w-max flex-col overflow-hidden rounded-2xl border border-slate-200 dark:border-white/10 bg-white dark:bg-[#1a1a1e] py-1.5 shadow-[0_16px_40px_rgba(0,0,0,0.55)]"
          >
            {isVideo && videoUrl && (
              <>
                {(['480p', '720p'] as const).map(resolution => (
                  <button key={resolution} type="button" disabled={!studioCommands} className={menuItemClass()} onClick={() => {
                    closeAllMenus(); createDepthVideo(resolution);
                  }}>
                    <LayersIcon size={14} className="shrink-0 opacity-85" />{t('canvasMedia.toolbar.depthVideo', { resolution })}
                  </button>
                ))}
                <button type="button" disabled={extracting} className={menuItemClass()} onClick={() => { closeAllMenus(); void handleExtractSingleFrame(0, '首帧'); }}>
                  <Film size={14} className="shrink-0 opacity-85" />{t('canvasMedia.toolbar.firstFrame')}
                </button>
                <button type="button" disabled={extracting} className={menuItemClass()} onClick={() => {
                  const current = toolbarRef.current?.closest('[data-canvas-node-id]')?.querySelector('video')?.currentTime ?? 0;
                  closeAllMenus(); void handleExtractSingleFrame(current, '当前帧');
                }}>
                  <Film size={14} className="shrink-0 opacity-85" />{t('canvasMedia.toolbar.currentFrame')}
                </button>
                <button type="button" disabled={extracting} className={menuItemClass()} onClick={() => {
                  closeAllMenus();
                  window.postMessage({ kind: 'studio:storyboard', nodeId: node.id }, window.location.origin);
                }}>
                  <Film size={14} className="shrink-0 opacity-85" />{t('canvasMedia.toolbar.extractStoryboard')}
                </button>
              </>
            )}
            {personMaskStatus && (
              <button type="button" className={menuItemClass()} disabled={node.layerLocked}
                aria-label={t('canvasMedia.toolbar.personMask')} onClick={() => {
                  closeAllMenus();
                  window.postMessage({ kind: 'studio:person-reference-mask', nodeId: node.id }, window.location.origin);
                }}>
                <svg width="14" height="14" viewBox="0 0 16 16" fill="currentColor" aria-hidden="true" className="shrink-0">
                  <path d="M1 1h4v4H1zm10 0h4v4h-4zM6 6h4v4H6zm-5 5h4v4H1zm10 0h4v4h-4z" />
                  <path opacity=".45" d="M6 1h4v4H6zM1 6h4v4H1zm10 0h4v4h-4zm-5 5h4v4H6z" />
                </svg>
                <span>{t('canvasMedia.toolbar.personMask')}</span>
                <span className="ml-auto text-[11px] text-zinc-500 dark:text-zinc-400">{personMaskStatus}</span>
              </button>
            )}
            {isImage && Boolean(settings?.beikeStoryboardSourceId) && (
              <button type="button" className={menuItemClass()} onClick={() => {
                closeAllMenus();
                window.postMessage({ kind: 'studio:storyboard-mask', nodeId: node.id }, window.location.origin);
              }}>
                <PenLine size={14} className="shrink-0 opacity-85" />{t('canvasMedia.toolbar.faceMask')}
              </button>
            )}
            {isImage && (
              <>
                <button
                  type="button"
                  data-tool-id="imageDepth"
                  className={menuItemClass(node.activeUploadTool === 'depth')}
                  onClick={() => toggleInlineTool('depth')}
                >
                  <Aperture size={14} className="shrink-0 opacity-85" />
                  <span>{t('canvasMedia.toolbar.depth')}</span>
                </button>
                <button
                  type="button"
                  data-tool-id="portraitTexture"
                  className={menuItemClass(false)}
                  onClick={() => {
                    closeAllMenus();
                    handleSpawnDownstream('portrait-texture');
                  }}
                >
                  <UserRound size={14} className="shrink-0 opacity-85" />
                  <span>{t('canvasNodes.drawing.portrait')}</span>
                </button>
                <button
                  type="button"
                  data-tool-id="relight"
                  className={menuItemClass(node.activeUploadTool === 'lighting')}
                  onClick={() => toggleInlineTool('lighting')}
                >
                  <LightingIcon className="w-3.5 h-3.5 shrink-0 opacity-85" />
                  <span>{t('canvasMedia.toolbar.lighting')}</span>
                </button>
                <CanvasGridSkillsSubmenu
                  node={node}
                  projectId={projectId}
                  onRequestClose={closeAllMenus}
                  setSelectedNodeId={setSelectedNodeId}
                  setEditingDrawingId={setEditingDrawingId}
                />
                <CanvasQuickSplitSubmenu
                  node={node}
                  projectId={projectId}
                  onRequestClose={closeAllMenus}
                />
              </>
            )}
          </div>
        )}
      </div>
    </div>
  );
}
