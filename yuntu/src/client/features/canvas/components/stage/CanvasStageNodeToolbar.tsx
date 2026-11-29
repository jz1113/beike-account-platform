import { renderCanvasStageImageTools } from "./CanvasStageImageTools";
import { type SVGProps } from 'react';
import { drawingGeometry, calculateDisplayResolution } from "../../model/canvasNodeGeometry";
import '../../canvasMediaToolbar.css';
import { downloadMediaOrOpen } from '@client/shared/media/downloadMedia';
import { coverBatchFileName } from '../../model/coverBatch';
import { AudioLines, Ban, Check, ChevronLeft, ChevronRight, Crop, Download, Eye, GitCompare, Highlighter, Image as ImageIcon, ImagePlus, Maximize2, PenLine, Upload, Video as VideoIcon } from 'lucide-react';
import { SeedanceComplianceBadge } from '@client/shared/ui/SeedanceComplianceBadge';
import { useCanvasStore } from '../../store/useCanvasStore';
import { canvasWorkflowUploadAccept, canvasWorkflowUploadSlot } from "../../model/videoWorkflowMigrations";
import { useCanvasStageToolbar } from "./useCanvasStageToolbar";
import type { Props } from "./useCanvasStageToolbar";
export type { CanvasStageNodeProps } from "./useCanvasStageToolbar";

function MultiAngleIcon({ className = '', ...props }: SVGProps<SVGSVGElement>) {
  return (
    <svg xmlns="http://www.w3.org/2000/svg" width={16} height={16} viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth={1.75} strokeLinecap="round" strokeLinejoin="round" aria-hidden="true" className={className} {...props}>
      <path d="M4.5 9.5 12 5.5l7.5 4v8L12 21.5l-7.5-4v-8Z" />
      <path d="M4.5 9.5 12 13.5 19.5 9.5" />
      <path d="M12 13.5V21.5" />
      <path d="M13.8 3.6c1.7.15 3.2 1.15 3.95 2.7" />
      <path d="m16.55 4.55 1.35 2.05-2.2.55" />
    </svg>
  );
}

function LightingIcon({ className = '', ...props }: SVGProps<SVGSVGElement>) {
  return (
    <svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16" width="1em" height="1em" fill="currentColor" aria-hidden="true" className={className} {...props}>
      <path d="M8 11.73c.33 0 .6.27.6.6V14a.6.6 0 0 1-1.2 0v-1.67c0-.33.27-.6.6-.6m-4.02-1.55a.6.6 0 0 1 .85.84l-.94.94a.6.6 0 0 1-.85-.85zm7.2 0a.6.6 0 0 1 .85 0l.93.93a.6.6 0 0 1-.85.85l-.93-.94a.6.6 0 0 1 0-.84m-.51-3.78c.33 0 .6.27.6.6a3.27 3.27 0 0 1-6.54 0 .6.6 0 1 1 1.2 0 2.07 2.07 0 1 0 4.14 0c0-.33.27-.6.6-.6m-8 0a.6.6 0 0 1 0 1.2H1.33a.6.6 0 0 1 0-1.2zm12 0a.6.6 0 0 1 0 1.2h-1.34a.6.6 0 0 1 0-1.2zm0-2.67a.6.6 0 0 1 0 1.2H1.33a.6.6 0 0 1 0-1.2zM12 1.4a.6.6 0 0 1 0 1.2H4a.6.6 0 0 1 0-1.2z" />
    </svg>
  );
}

const PIN_SWATCHES = [
  { color: '#ffffff', label: 'canvasMedia.toolbar.white' },
  { color: '#ef4444', label: 'canvasMedia.toolbar.red' },
  { color: '#f97316', label: 'canvasMedia.toolbar.orange' },
  { color: '#eab308', label: 'canvasMedia.toolbar.yellow' },
  { color: '#22c55e', label: 'canvasMedia.toolbar.green' },
  { color: '#06b6d4', label: 'canvasMedia.toolbar.cyan' },
  { color: '#3b82f6', label: 'canvasMedia.toolbar.blue' },
  { color: '#8b5cf6', label: 'canvasMedia.toolbar.purple' },
] as const;

const floatBtnClass = (active = false) =>
  `relative flex h-10 w-10 shrink-0 items-center justify-center rounded-full transition-colors cursor-pointer disabled:opacity-40 disabled:pointer-events-none ${
    active ? 'text-white dark:text-white' : 'text-zinc-700 hover:text-zinc-900 dark:text-white/90 dark:hover:text-white'
  }`;

const menuItemClass = (active = false) =>
  `flex w-full items-center gap-2.5 whitespace-nowrap px-3.5 py-2 text-left transition-colors cursor-pointer disabled:opacity-50 ${
    active
      ? 'bg-zinc-100 text-zinc-900 dark:bg-[#362923] dark:text-[#f5b895]'
      : 'text-zinc-800 hover:bg-zinc-100 dark:text-zinc-100 dark:hover:bg-[#362923] dark:hover:text-[#f5b895]'
  }`;

export function CanvasStageNodeToolbar(props: Props) {
  const {
    editingNodeTitleId, node, isGenerating, isSelected, t, tempNodeTitle, setTempNodeTitle,
    handleSaveNodeTitle, setEditingNodeTitleId, isVideo, mediaRole, handleStartEditNodeTitle, displayTitle, activePins,
    totalRuns, activeRun, switchNodeRun, projectId, precheckRequested, hasMedia, mediaPrecheck,
    imageTool, toolbarRef, isImage, closeAllMenus, updateNode, toggleInlineTool,
    handleSpawnDownstream, hasActiveTool, toolsLabel, toolsMenuOpen, setPinMenuOpen, setToolsMenuOpen, extracting,
    videoUrl, studioCommands, createDepthVideo, handleExtractSingleFrame, personMaskStatus, settings, setSelectedNodeId,
    setEditingDrawingId, pinMenuOpen, handleTogglePinColor, replacementNodeRef, fileInputRef, mediaUrl, setPreviewMedia,
  } = useCanvasStageToolbar(props);

  return (
    <>
      {(editingNodeTitleId === node.id || (
        (!isGenerating || node.specialized?.operation === 'quick-split') && node.type !== 'file' &&
        node.type !== 'prompt' && node.studioSubType !== 'table-editor-node'
      )) && (
        <div
          style={node.type === 'drawing' && !node.studioSubType ? { left: '50%', right: 'auto', width: drawingGeometry(node).width, transform: 'translateX(-50%)' } : undefined}
          className={`absolute -top-6 left-0 right-0 flex items-center justify-between text-xs select-none px-0.5 transition-opacity duration-150 ${editingNodeTitleId === node.id ? 'z-30' : 'z-20'} ${
            ['image', 'video', 'audio', 'compare', 'preview'].includes(node.type) || isSelected || editingNodeTitleId === node.id
              ? 'opacity-100 pointer-events-auto'
              : 'opacity-0 pointer-events-none group-hover:opacity-100 group-hover:pointer-events-auto'
          }`}
          onClick={(e) => e.stopPropagation()}
        >
          {editingNodeTitleId === node.id ? (
            <div className="flex items-center gap-1 bg-white dark:bg-[#1B1B1E] shadow-xs border border-zinc-400 dark:border-white/25 rounded px-1.5 py-0.5 z-30">
              <input
                autoFocus type="text" aria-label={t('canvasNodes.editor.renameNode')} value={tempNodeTitle}
                onChange={(e) => setTempNodeTitle(e.target.value)}
                onBlur={() => handleSaveNodeTitle(node.id)}
                onKeyDown={(e) => {
                  if (e.key === 'Enter') handleSaveNodeTitle(node.id);
                  if (e.key === 'Escape') setEditingNodeTitleId(null);
                }}
                className="text-xs text-slate-800 dark:text-white bg-transparent focus:outline-none w-28"
              />
              <button type="button" onClick={() => handleSaveNodeTitle(node.id)} className="p-0.5 text-zinc-600 dark:text-zinc-200 cursor-pointer" title={t('common.save')}>
                <Check className="w-3 h-3" />
              </button>
            </div>
          ) : (
            <div className="flex min-w-0 items-center gap-1.5 text-zinc-600 dark:text-[rgba(245,245,245,0.6)]">
              {isGenerating && node.specialized?.operation === 'quick-split' ? (
                <Upload className="w-3.5 h-3.5 shrink-0 text-zinc-400" />
              ) : isVideo ? (
                <VideoIcon className="w-3.5 h-3.5 shrink-0 text-zinc-400" />
              ) : node.type === 'audio' ? (
                <AudioLines className="w-3.5 h-3.5 shrink-0 text-zinc-400" />
              ) : node.type === 'compare' ? (
                <GitCompare className="w-3.5 h-3.5 shrink-0 text-zinc-400" />
              ) : node.type === 'preview' ? (
                <Eye className="w-3.5 h-3.5 shrink-0 text-zinc-400" />
              ) : node.type === 'drawing' ? (
                <ImageIcon className="w-3.5 h-3.5 shrink-0 text-zinc-400" />
              ) : (
                <ImageIcon className="w-3.5 h-3.5 shrink-0 text-zinc-400" />
              )}
              {mediaRole && (
                <span title={mediaRole} className="max-w-[70%] shrink-0 truncate font-medium text-zinc-700 dark:text-zinc-200">{mediaRole}</span>
              )}
              <span
                onClick={(e) => handleStartEditNodeTitle(node, e)}
                title={displayTitle ? t('canvasNodes.titles.renameTitle', { title: displayTitle }) : t('canvasNodes.titles.rename')}
                className="font-medium truncate max-w-[160px] cursor-text hover:text-zinc-900 dark:hover:text-white transition-colors"
              >
                {displayTitle || t(isVideo ? 'assets.video' : 'assets.image')}
              </span>
              {activePins.length > 0 && (
                <span className="inline-flex items-center gap-1 ml-0.5">
                  {activePins.map((color) => (
                    <span
                      key={color}
                      className="h-2 w-2 rounded-full border border-black/15 dark:border-white/25"
                      style={{ backgroundColor: color }}
                    />
                  ))}
                </span>
              )}
              {totalRuns > 1 && (
                <div className="flex items-center gap-1 ml-1.5 px-1.5 py-0.5 rounded-md bg-slate-100 dark:bg-white/10 text-[10px] text-slate-600 dark:text-slate-300">
                  <button type="button" disabled={activeRun >= totalRuns - 1} onClick={() => switchNodeRun(projectId, node.id, activeRun + 1)} className="disabled:opacity-30 cursor-pointer" title={t('canvasMedia.toolbar.previousVersion')}>
                    <ChevronLeft size={12} />
                  </button>
                  <span className="font-mono">v{totalRuns - activeRun}/{totalRuns}</span>
                  <button type="button" disabled={activeRun <= 0} onClick={() => switchNodeRun(projectId, node.id, activeRun - 1)} className="disabled:opacity-30 cursor-pointer" title={t('canvasMedia.toolbar.nextVersion')}>
                    <ChevronRight size={12} />
                  </button>
                </div>
              )}
            </div>
          )}
          <div className="ml-auto flex shrink-0 items-center gap-1.5 whitespace-nowrap text-[9px] font-light tabular-nums text-zinc-500 dark:text-zinc-200">
            {precheckRequested && hasMedia && (
              <SeedanceComplianceBadge entry={mediaPrecheck} mediaType={isVideo ? 'video' : 'image'} compact />
            )}
            <span>{(node.type !== 'drawing' || node.imageUrl || node.videoUrl) && !(isGenerating && node.specialized?.operation === 'quick-split') ? calculateDisplayResolution(node, t('canvasNodes.video.autoFit')) : ''}</span>
          </div>
        </div>
      )}

      {!props.multiSelected && !isGenerating && (['image', 'video'].includes(node.type) || (node.type === 'drawing' && hasMedia)) && !node.missingMedia &&
        !['multiAngle', 'lighting', 'cropSelect', 'smartEdit', 'depth'].includes(imageTool ?? '') && (
        <div
          ref={toolbarRef}
          data-input-image-toolbar="true"
          data-input-image-video-toolbar={isVideo ? 'true' : undefined}
          className={`canvas-node-toolbar absolute left-1/2 bottom-full mb-[52px] -translate-x-1/2 z-[120] transition-all duration-150 select-none ${
            isSelected ? 'opacity-100 translate-y-0 pointer-events-auto' : 'opacity-0 translate-y-1 pointer-events-none'
          }`}
          role="toolbar"
          aria-label={t('canvasMedia.toolbar.actions')}
          onMouseDown={(e) => e.stopPropagation()}
          onPointerDown={(e) => e.stopPropagation()}
          onClick={(e) => e.stopPropagation()}
          onDoubleClick={(e) => { e.preventDefault(); e.stopPropagation(); }}
        >
          <div
            data-canvas-pin-toolbar=""
            data-tapnow-float-toolbar=""
            className="inline-flex h-12 items-center gap-1 rounded-full border border-zinc-200 dark:border-zinc-800 bg-[#f6f6f6] dark:bg-zinc-900 p-1 text-zinc-700 dark:text-white/90 shadow-[0_8px_24px_rgba(15,23,42,0.12)] dark:shadow-[0_12px_32px_rgba(0,0,0,0.55)] whitespace-nowrap"
          >
            {/* 左侧功能区：图片节点（多角度调整 -> 裁剪 -> 高清 -> 智能改图 -> 其他工具） */}
            {isImage && (
              <>
                <button
                  type="button"
                  className={floatBtnClass(node.activeUploadTool === 'multiAngle')}
                  data-toolbar-active={node.activeUploadTool === 'multiAngle' ? 'true' : 'false'}
                  data-tip={t('canvasMedia.toolbar.angle')}
                  aria-label={t('canvasMedia.toolbar.angle')}
                  onClick={(e) => {
                    e.stopPropagation();
                    closeAllMenus();
                    updateNode(projectId, node.id, {
                      activeUploadTool: node.activeUploadTool === 'multiAngle' ? null : 'multiAngle',
                    });
                  }}
                >
                  <MultiAngleIcon className="w-4 h-4" />
                </button>
                <button
                  type="button"
                  className={floatBtnClass(node.activeUploadTool === 'cropSelect')}
                  data-toolbar-active={node.activeUploadTool === 'cropSelect' ? 'true' : 'false'}
                  data-tip={t('canvasMedia.toolbar.crop')}
                  aria-label={t('canvasMedia.toolbar.crop')}
                  onClick={(e) => {
                    e.stopPropagation();
                    toggleInlineTool('cropSelect');
                  }}
                >
                  <Crop size={16} />
                </button>
                <button
                  type="button"
                  className={floatBtnClass(false)}
                  data-tip={t('canvasMedia.toolbar.upscale')}
                  aria-label={t('canvasMedia.toolbar.upscale')}
                  onClick={() => { closeAllMenus(); handleSpawnDownstream('hd'); }}
                >
                  <span className="text-xs font-semibold tracking-tight">HD</span>
                </button>
                <button
                  type="button"
                  className={floatBtnClass(node.activeUploadTool === 'smartEdit')}
                  data-toolbar-active={node.activeUploadTool === 'smartEdit' ? 'true' : 'false'}
                  data-tip={t('canvasMedia.toolbar.editImage')}
                  aria-label={t('canvasMedia.toolbar.editImage')}
                  onClick={(e) => {
                    e.stopPropagation();
                    toggleInlineTool('smartEdit');
                  }}
                >
                  <PenLine size={16} />
                </button>
              </>
            )}

            {/* 工具菜单（⋯） */}
            {renderCanvasStageImageTools({
              hasActiveTool, toolsLabel, toolsMenuOpen, setPinMenuOpen, setToolsMenuOpen, extracting, isVideo,
              videoUrl, studioCommands, closeAllMenus, createDepthVideo, t, handleExtractSingleFrame, toolbarRef,
              node, personMaskStatus, isImage, settings, toggleInlineTool, handleSpawnDownstream, projectId,
              setSelectedNodeId, setEditingDrawingId, floatBtnClass, menuItemClass, LightingIcon,
            })}

            {/* 分割线 */}
            <div data-toolbar-divider="" className="w-px h-[18px] mx-1.5 shrink-0 self-center bg-black/10 dark:bg-white/12" />

            {/* 通用素材操作 */}
            <button
              type="button"
              data-tool-id="highlight"
              className={floatBtnClass(Boolean(node.highlighted))}
              data-toolbar-active={node.highlighted ? 'true' : 'false'}
              data-tip={t('canvasMedia.toolbar.highlight')}
              aria-label={t('canvasMedia.toolbar.highlight')}
              aria-pressed={Boolean(node.highlighted)}
              onClick={() => {
                closeAllMenus();
                updateNode(projectId, node.id, { highlighted: !node.highlighted });
              }}
            >
              <Highlighter size={16} />
            </button>

            <div className="relative flex items-center" data-canvas-pin-ui="root">
              <button
                type="button"
                data-canvas-pin-ui="trigger"
                data-pin-popover-open={pinMenuOpen ? 'true' : 'false'}
                className={floatBtnClass(pinMenuOpen)}
                data-tip={t('canvasMedia.toolbar.selectTag')}
                aria-label={t('canvasMedia.toolbar.selectTag')}
                onClick={(e) => {
                  e.stopPropagation();
                  setToolsMenuOpen(false);
                  setPinMenuOpen((v) => !v);
                }}
              >
                <svg aria-hidden="true" width="16" height="16" viewBox="0 0 16 16" fill="none">
                  <path d="M2.4 8.85 8.85 2.4A1.6 1.6 0 0 1 10 2h3.2A.8.8 0 0 1 14 2.8V6a1.6 1.6 0 0 1-.4 1.15L7.15 13.6a1.2 1.2 0 0 1-1.7 0L2.4 10.55a1.2 1.2 0 0 1 0-1.7Z" stroke="currentColor" strokeWidth="1.4" strokeLinejoin="round" />
                  <circle cx="11.15" cy="4.85" r="0.85" fill="currentColor" />
                </svg>
                {activePins.length > 0 && (
                  <span
                    className="absolute right-1.5 bottom-1.5 h-2 w-2 rounded-full border border-black/20 dark:border-white/40"
                    style={{ backgroundColor: activePins[0] }}
                  />
                )}
              </button>
              {pinMenuOpen && (
                <div
                  data-canvas-pin-ui="popover"
                  role="dialog"
                  aria-label={t('canvasMedia.toolbar.colorLabel')}
                  className="absolute left-1/2 top-full mt-2 -translate-x-1/2 z-[140] flex items-center gap-1.5 rounded-full border border-slate-200 dark:border-white/10 bg-white dark:bg-[#1a1a1e] px-2.5 py-1.5 shadow-[0_16px_40px_rgba(0,0,0,0.55)]"
                >
                  <button
                    type="button"
                    title={t('canvasMedia.toolbar.clearTag')}
                    aria-label={t('canvasMedia.toolbar.clearTag')}
                    disabled={activePins.length === 0}
                    onClick={() => updateNode(projectId, node.id, { colorPins: [] })}
                    className="flex h-5 w-5 items-center justify-center rounded-full border border-zinc-300 dark:border-white/20 text-zinc-500 dark:text-zinc-300 disabled:opacity-35 cursor-pointer"
                  >
                    <Ban size={11} />
                  </button>
                  {PIN_SWATCHES.map((swatch) => {
                    const selected = activePins.includes(swatch.color);
                    return (
                      <button
                        key={swatch.color}
                        type="button"
                        title={t(swatch.label)}
                        aria-label={t(swatch.label)}
                        onClick={() => handleTogglePinColor(swatch.color)}
                        className={`h-5 w-5 rounded-full border transition-transform hover:scale-110 cursor-pointer ${
                          selected ? 'scale-110 ring-2 ring-white/80 border-white' : 'border-black/15 dark:border-white/25'
                        }`}
                        style={{ backgroundColor: swatch.color }}
                      />
                    );
                  })}
                </div>
              )}
            </div>

            <button
              type="button"
              className={floatBtnClass(false)}
              data-tip={t('canvasMedia.toolbar.replaceMedia')}
              aria-label={t('canvasMedia.toolbar.replaceMedia')}
              onClick={(e) => {
                e.stopPropagation();
                closeAllMenus();
                replacementNodeRef.current = node.id;
                const input = fileInputRef.current;
                if (input) {
                  const project = useCanvasStore.getState().projects.find(item => item.id === projectId);
                  input.accept = canvasWorkflowUploadAccept(canvasWorkflowUploadSlot(project, node.id));
                  input.click();
                }
              }}
            >
              {isVideo ? <Upload size={16} /> : <ImagePlus size={16} />}
            </button>

            <button
              type="button"
              className={floatBtnClass(false)}
              data-tip={t('canvasNodes.threeD.download')}
              aria-label={t('canvasNodes.tools.downloadMedia')}
              onClick={() => {
                closeAllMenus();
                const originalTitle = (node.studioRaw?.settings as Record<string, unknown> | undefined)?.beikeCoverTitle;
                const name = !isVideo && typeof originalTitle === 'string'
                  ? coverBatchFileName(originalTitle) : `${node.title || '画布素材'}.${isVideo ? 'mp4' : 'png'}`;
                void downloadMediaOrOpen(mediaUrl, name).catch(console.error);
              }}
            >
              <Download size={16} />
            </button>

            <button
              type="button"
              data-input-image-open-lightbox="true"
              className={floatBtnClass(false)}
              data-tip={t('canvasNodes.tools.full')}
              aria-label={t('canvasMedia.toolbar.previewMedia')}
              onClick={() => {
                closeAllMenus();
                setPreviewMedia({ url: mediaUrl, type: isVideo ? 'video' : 'image' });
              }}
            >
              <Maximize2 size={16} />
            </button>
          </div>
        </div>
      )}
    </>
  );
}
