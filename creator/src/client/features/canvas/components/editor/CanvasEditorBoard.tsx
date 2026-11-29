import { useMemo } from 'react';
import { createPortal } from 'react-dom';
import { useAppStore } from '@client/store';
import { CanvasSelectionToolbar } from './CanvasSelectionToolbar';
import {
  AtSign, Copy, Edit3, Lock, PlusSquare, Trash2, Unlock,
} from 'lucide-react';
import { CanvasNodeMenu, CanvasPromptPanContext } from './CanvasNodeMenu';
import { DotGrid } from '@client/shared/media/widgets/DotGrid';
import { CanvasConnections } from './CanvasConnections';
import { CanvasStudioFreeformLayer } from './CanvasStudioFreeformLayer';
import { CanvasStageNode } from '../stage/CanvasStageNode';
import { CanvasMinimap } from "./CanvasMinimap";
import { useCanvasEditorBoard } from "./useCanvasEditorBoard";
import type { CanvasEditorBoardProps } from "./useCanvasEditorBoard";
export type { CanvasEditorBoardProps } from "./useCanvasEditorBoard";
import { canvasSelectedGroupId } from '../../application/canvasAlignment';
import { canRemoveDrawingResult, removeDrawingResult, saveDrawingResultAsNode } from '../../application/canvasDrawingResultActions';
import { canRemoveCanvasNode } from '../../application/canvasTaskState';
import { canvasEnclosingBounds, canvasGroupFrames } from '../../model/canvasGroupAppearance';
import { isCanvasNodeVisible, nodeBounds } from '../../model/canvasGraph';
import './canvasSelection.css';

export function CanvasEditorBoard(props: CanvasEditorBoardProps) {
  const {
    p, canvasViewportRef, canvasFileDrop, t, openNodeMenuAt, setContextMenu, handleMouseDownCanvas,
    isPanning, isHandMode, pan, zoom, isDark, nodeMenu, handleCreateQuickNode,
    contextNode, contextRun, contextMenuRef, handleAddNodeToComposer, handleStartEditNodeTitle, updateNode, currentProject, alignmentGuides,
    nodes, coverWorkflow, visibleBounds, effectiveNodes, handlePreviewFrame, handleSelectCreatedNode, visibleNodes,
    selectedIds, highlightedRefNodeId, stableNodeHandlers, draggingNodeId, draggingNodePos, editingDrawingId, editingNodeTitleId,
    tempNodeTitle, drawingPress, fileInputRef, replacementNodeRef, setSelectedNodeId, setEditingDrawingId, setTempNodeTitle,
    setEditingNodeTitleId, setPreviewMedia, deleteNode, viewportSize,
  } = useCanvasEditorBoard(props);
  const canRemoveContextNode = useAppStore(state => Boolean(contextNode && canRemoveCanvasNode(contextNode, state)));
  const groupFrames = useMemo(() => canvasGroupFrames(effectiveNodes), [effectiveNodes]);
  const selection = useMemo(() => {
    if (p.selectedNodeIds.length < 2 || p.selectionBox || isHandMode) return;
    const groupId = canvasSelectedGroupId(nodes, p.selectedNodeIds);
    const group = groupFrames.find(frame => frame.id === groupId);
    if (group) return { bounds: group.bounds, group, count: group.count };

    const selected = effectiveNodes.filter(node => selectedIds.has(node.id) && !node.layerHidden);
    if (selected.length < 2) return;
    const raw = canvasEnclosingBounds(selected.filter(isCanvasNodeVisible).map(nodeBounds));
    const includedFrames = groupFrames.filter(frame => frame.nodeIds.every(id => selectedIds.has(id)));
    const bounds = canvasEnclosingBounds([
      ...(raw ? [{ x: raw.x - 12, y: raw.y - 32, width: raw.width + 24, height: raw.height + 44 }] : []),
      ...includedFrames.map(frame => frame.bounds),
    ]);
    if (bounds) return { bounds, count: selected.length };
  }, [effectiveNodes, groupFrames, isHandMode, nodes, p.selectedNodeIds, p.selectionBox, selectedIds]);

  return (
    <CanvasPromptPanContext.Provider value={p.panForPrompt}>
      <div
        ref={canvasViewportRef}
        {...canvasFileDrop.dropProps}
        data-testid="canvas-viewport"
        data-canvas-context-menu
        tabIndex={0}
        aria-label={t('canvasNodes.editor.workspace')}
        onBlur={event => {
          if (event.target === event.currentTarget) delete event.currentTarget.dataset.canvasEntryFocus;
        }}
        onKeyDown={event => {
          if (event.key !== 'Enter' || event.target !== event.currentTarget) return;
          event.preventDefault();
          const bounds = event.currentTarget.getBoundingClientRect();
          openNodeMenuAt(bounds.left + bounds.width / 2, bounds.top + bounds.height / 2, true);
        }}
        onMouseDown={(e) => {
          setContextMenu(null);
          handleMouseDownCanvas(e);
        }}
        onContextMenu={(event) => {
          if (event.target instanceof HTMLElement && event.target.closest('input, textarea, [contenteditable]:not([contenteditable="false"]), [role="textbox"]')) return;
          event.preventDefault();
          setContextMenu(null);
        }}
        onDoubleClick={(event) => {
          if (
            event.defaultPrevented ||
            event.button !== 0 ||
            (event.target as HTMLElement).closest('.canvas-node-card, button, input, textarea, select, a, .canvas-fixed-ui')
          ) {
            return;
          }
          openNodeMenuAt(event.clientX, event.clientY);
        }}
        className={`flex-1 w-full h-full relative overflow-clip focus-visible:outline-2 focus-visible:outline-offset-[-2px] focus-visible:outline-zinc-500 data-[canvas-entry-focus]:focus-visible:outline-0 ${
          isPanning ? 'cursor-grabbing' : isHandMode ? 'cursor-grab' : 'cursor-default'
        }`}
      >
        <DotGrid
          variant="canvas"
          animated={false}
          pan={pan}
          zoom={zoom}
          dotSize={1}
          gap={19}
          baseColor={isDark ? '#ffffff40' : '#91919a'}
        />

        {nodeMenu && (
          <CanvasNodeMenu
            x={nodeMenu.screenX}
            y={nodeMenu.screenY}
            onClose={p.closeNodeMenu}
            onSelect={handleCreateQuickNode}
          />
        )}

        {contextNode && createPortal(
          <div
            ref={contextMenuRef}
            role="menu"
            aria-label={t('canvasNodes.editor.nodeMenu')}
            data-canvas-context-menu
            onMouseDown={(e) => e.stopPropagation()}
            onContextMenu={(e) => { e.preventDefault(); e.stopPropagation(); }}
            onBlur={(event) => {
              if (event.relatedTarget && !event.currentTarget.contains(event.relatedTarget)) setContextMenu(null);
            }}
            onKeyDown={(event) => {
              if (!['ArrowUp', 'ArrowDown', 'Home', 'End'].includes(event.key)) return;
              event.preventDefault();
              const items = Array.from(event.currentTarget.querySelectorAll<HTMLButtonElement>('button:not(:disabled)'));
              const index = items.indexOf(document.activeElement as HTMLButtonElement);
              const step = event.key === 'ArrowUp' ? -1 : 1;
              const next = event.key === 'Home' ? 0 : event.key === 'End' ? items.length - 1 : (index + step + items.length) % items.length;
              items[next]?.focus();
            }}
            className="canvas-fixed-ui fixed z-[200] max-h-[calc(100dvh-16px)] w-44 max-w-[calc(100vw-16px)] overflow-y-auto rounded-xl border border-slate-200/90 dark:border-white/10 bg-white/95 dark:bg-[#202024]/95 p-1.5 text-xs text-slate-700 dark:text-zinc-200 shadow-2xl"
          >
            {contextRun ? <>
              <button
                type="button"
                onClick={() => {
                  const title = contextNode.title || t(contextNode.generationKind === 'video' ? 'assets.video' : 'assets.image');
                  const version = (contextNode.runs?.indexOf(contextRun) ?? -1) + 1;
                  saveDrawingResultAsNode(currentProject.id, contextNode, contextRun, `${title} · v${version}`);
                  setContextMenu(null);
                }}
                className="flex w-full items-center gap-2 rounded-lg px-2.5 py-1.5 hover:bg-slate-100 dark:hover:bg-white/10 cursor-pointer"
              >
                <PlusSquare size={13} />
                <span>{t('canvasNodes.drawing.saveAsNode')}</span>
              </button>
              {canRemoveDrawingResult(contextNode, contextRun) && (
                <button
                  type="button"
                  onClick={() => { removeDrawingResult(currentProject.id, contextNode, contextRun); setContextMenu(null); }}
                  className="flex w-full items-center gap-2 rounded-lg px-2.5 py-1.5 text-rose-600 dark:text-rose-400 hover:bg-rose-50 dark:hover:bg-rose-950/30 cursor-pointer"
                >
                  <Trash2 size={13} />
                  <span>{t('canvasNodes.drawing.removeResult')}</span>
                </button>
              )}
            </> : <>
              <button
                type="button"
                onClick={() => { handleAddNodeToComposer(contextNode); setContextMenu(null); }}
                className="flex w-full items-center gap-2 rounded-lg px-2.5 py-1.5 hover:bg-slate-100 dark:hover:bg-white/10 cursor-pointer"
              >
                <AtSign size={13} />
                <span>{t('canvasNodes.editor.mentionAssistant')}</span>
              </button>
              <button
                type="button"
                onClick={() => {
                  p.duplicateNodes([contextNode.id]);
                  setContextMenu(null);
                }}
                className="flex w-full items-center gap-2 rounded-lg px-2.5 py-1.5 hover:bg-slate-100 dark:hover:bg-white/10 cursor-pointer"
              >
                <Copy size={13} />
                <span>{t('canvasNodes.editor.copyNode')}</span>
              </button>
              <button
                type="button"
                onClick={() => {
                  handleStartEditNodeTitle(contextNode);
                  setContextMenu(null);
                }}
                className="flex w-full items-center gap-2 rounded-lg px-2.5 py-1.5 hover:bg-slate-100 dark:hover:bg-white/10 cursor-pointer"
              >
                <Edit3 size={13} />
                <span>{t('common.rename')}</span>
              </button>
              <button
                type="button"
                onClick={() => {
                  updateNode(currentProject.id, contextNode.id, { layerLocked: !contextNode.layerLocked });
                  setContextMenu(null);
                }}
                className="flex w-full items-center gap-2 rounded-lg px-2.5 py-1.5 hover:bg-slate-100 dark:hover:bg-white/10 cursor-pointer"
              >
                {contextNode.layerLocked ? <Unlock size={13} /> : <Lock size={13} />}
                <span>{contextNode.layerLocked ? t('canvasNodes.editor.unlockNode') : t('canvasNodes.editor.lockNode')}</span>
              </button>
              <div className="my-1 border-t border-slate-100 dark:border-white/10" />
              <button
                type="button"
                disabled={!canRemoveContextNode}
                onClick={() => {
                  p.removeNodes([contextNode.id]);
                  setContextMenu(null);
                }}
                className="flex w-full items-center gap-2 rounded-lg px-2.5 py-1.5 text-rose-600 dark:text-rose-400 hover:bg-rose-50 dark:hover:bg-rose-950/30 disabled:opacity-40 cursor-pointer"
              >
                <Trash2 size={13} />
                <span>{t('canvasNodes.tools.removeNode')}</span>
              </button>
            </>}
          </div>,
          document.body,
        )}

        {canvasFileDrop.pending > 0 && (
          <div role="status" className="pointer-events-none absolute right-4 top-4 z-50 rounded-xl border border-slate-200 bg-white px-4 py-2 text-xs text-slate-600 shadow-sm dark:text-slate-300 dark:border-white/10 dark:bg-[#18191c]">
            {t('canvasMedia.uploadPending', { count: canvasFileDrop.pending })}
          </div>
        )}
        {canvasFileDrop.errors.length > 0 && (
          <div role="alert" className="absolute right-4 top-16 z-50 max-h-48 max-w-sm overflow-auto rounded-xl border border-red-100 bg-white p-3 text-xs text-red-600 shadow-sm dark:bg-[#18191c]">
            {canvasFileDrop.errors.map(({ name, message }, index) => <p key={index}>{t('canvasMedia.fileIssue', { name, error: t(message.key, message.params) })}</p>)}
            <button type="button" onClick={canvasFileDrop.dismissErrors} className="mt-2 text-slate-500 dark:text-slate-400">{t('common.close')}</button>
          </div>
        )}

        <div
          data-native-canvas-world
          className="absolute inset-0 origin-top-left pointer-events-none"
          style={{
            transform: `translate(${pan.x}px, ${pan.y}px) scale(${zoom})`,
          }}
        >
          {alignmentGuides && alignmentGuides.length > 0 && (
            <svg className="pointer-events-none absolute left-0 top-0 h-px w-px overflow-visible z-40" aria-label={t('canvasNodes.editor.alignGuides')}>
              {alignmentGuides.map((guide, idx) => {
                if (guide.type === 'vertical') {
                  return (
                    <line
                      key={`snap-v-${idx}-${guide.coordinate}`}
                      x1={guide.coordinate}
                      y1={guide.start}
                      x2={guide.coordinate}
                      y2={guide.end}
                      stroke="var(--canvas-guide-stroke)"
                      strokeWidth={1.5}
                      strokeDasharray="4 4"
                      vectorEffect="non-scaling-stroke"
                    />
                  );
                }
                return (
                  <line
                    key={`snap-h-${idx}-${guide.coordinate}`}
                    x1={guide.start}
                    y1={guide.coordinate}
                    x2={guide.end}
                    y2={guide.coordinate}
                    stroke="var(--canvas-guide-stroke)"
                    strokeWidth={1.5}
                    strokeDasharray="4 4"
                    vectorEffect="non-scaling-stroke"
                  />
                );
              })}
            </svg>
          )}

          <CanvasStudioFreeformLayer project={currentProject} nodes={nodes} groupFrames={groupFrames}
            activeGroupId={selection?.group?.id} onSelectGroup={p.setSelectedNodeIds} />
          {selection && !selection.group && (
            <div aria-hidden="true" data-canvas-selection-frame="" className="canvas-selection-frame pointer-events-none absolute"
              style={{ left: selection.bounds.x, top: selection.bounds.y, width: selection.bounds.width, height: selection.bounds.height }} />
          )}
          <CanvasConnections
            projectId={currentProject.id}
            coverWorkflow={coverWorkflow}
            zoom={zoom}
            selectedNodeIds={p.selectedNodeIds}
            groupFrames={groupFrames}
            visibleBounds={visibleBounds}
            nodes={effectiveNodes}
            onPreviewFrame={handlePreviewFrame}
            onSelectCreatedNode={handleSelectCreatedNode}
          />
          {p.selectionBox && (
            <div
              className="canvas-selection-frame pointer-events-none absolute z-50"
              style={{
                left: p.selectionBox.x,
                top: p.selectionBox.y,
                width: p.selectionBox.width,
                height: p.selectionBox.height,
              }}
            />
          )}
          {visibleNodes.map((node) => (
            <CanvasStageNode
              renderFeatureNode={p.renderFeatureNode}
              key={node.id}
              node={node}
              isSelected={selectedIds.has(node.id)}
              isPrimarySelected={p.selectedNodeIds.at(-1) === node.id}
              isRefHighlighted={highlightedRefNodeId === node.id}
              multiSelected={p.selectedNodeIds.length > 1}
              handleNodeClick={stableNodeHandlers.handleNodeClick}
              onNodeContextMenu={stableNodeHandlers.onNodeContextMenu}
              nodes={nodes}
              projectId={currentProject.id}
              zoom={zoom}
              draggingNodeId={draggingNodeId}
              draggingNodePos={draggingNodePos}
              editingDrawingId={editingDrawingId}
              editingNodeTitleId={editingNodeTitleId}
              tempNodeTitle={tempNodeTitle}
              drawingPress={drawingPress}
              fileInputRef={fileInputRef}
              replacementNodeRef={replacementNodeRef}
              setSelectedNodeId={setSelectedNodeId}
              setEditingDrawingId={setEditingDrawingId}
              setTempNodeTitle={setTempNodeTitle}
              setEditingNodeTitleId={setEditingNodeTitleId}
              handleNodeDragStart={stableNodeHandlers.handleNodeDragStart}
              handleStartEditNodeTitle={stableNodeHandlers.handleStartEditNodeTitle}
              handleSaveNodeTitle={stableNodeHandlers.handleSaveNodeTitle}
              handleAddNodeToComposer={stableNodeHandlers.handleAddNodeToComposer}
              setPreviewMedia={setPreviewMedia}
              updateNode={updateNode}
              deleteNode={deleteNode}
              onRegenerate={stableNodeHandlers.onRegenerate}
            />
          ))}
        </div>
        {selection && (
          <CanvasSelectionToolbar
            projectId={currentProject.id}
            nodes={nodes}
            selectedIds={p.selectedNodeIds}
            selection={selection}
            onSelect={p.setSelectedNodeIds}
            pan={pan}
            zoom={zoom}
            viewportRef={canvasViewportRef}
          />
        )}
      </div>

      {!editingDrawingId && p.minimapVisible && <CanvasMinimap nodes={nodes} pan={pan} zoom={zoom} viewportSize={viewportSize} selectedNodeIds={p.selectedNodeIds} onCenter={p.centerAt} />}
    </CanvasPromptPanContext.Provider>
  );
}
