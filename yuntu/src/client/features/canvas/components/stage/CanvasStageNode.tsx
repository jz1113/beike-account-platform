import { CanvasNodeIssueContext, type CanvasNodeIssue } from '../CanvasNodeIssue';
import { describeServiceError } from '@client/shared/i18n/serviceError';
import ErrorNotice from '@client/shared/ui/ErrorNotice';
import AIGeneratingCard from '@client/shared/ui/AIGeneratingCard';
import type { CanvasStageNodeWithRendererProps as Props } from './canvasFeatureNodeRenderer';
import { useI18n } from '@client/shared/i18n';
import { lazy, memo, Suspense, useEffect, useRef, useState } from 'react';
import { CanvasStageNodeMedia } from './CanvasStageNodeMedia';
import { releaseCanvasPlayers } from './releaseCanvasMedia';
import { CanvasStageNodeToolbar } from './CanvasStageNodeToolbar';
import { CoverWorkflowNode } from '../cover/CoverWorkflowNodes';
import { coverWorkflowRole } from '../../model/coverBatch';
import { drawingGeometry } from '../../model/canvasNodeGeometry';
import { useAppTheme } from '@client/shared/hooks/useAppTheme';
import { CanvasImageInlineCropOverlay } from "./CanvasImageInlineCropOverlay";
import { CanvasImageDepthProgressPanel } from "./CanvasImageDepthProgressPanel";

const CanvasSmartEditModal = lazy(async () => ({
  default: (await import('./CanvasSmartEditModal')).CanvasSmartEditModal,
}));

function resizeMedia(width: number, height: number, dx: number, dy: number, zoom: number) {
  const scale = 1 + (dx * width + dy * height) / (Math.max(zoom, 0.01) * (width * width + height * height));
  const bounded = Math.max(80 / Math.min(width, height), Math.min(2400 / Math.max(width, height), scale));
  return {width: width * bounded, height: height * bounded};
}

function CanvasResizeHandle({width, height, zoom, onResize}: {
  width: number; height: number; zoom: number; onResize: (size: {width: number; height: number}) => void;
}) {
  const { t } = useI18n();
  const drag = useRef<{x: number; y: number; width: number; height: number; edge: string} | null>(null);
  // Invisible hit areas stay centered on the border and remain usable when zoomed out.
  const hit = 10 / Math.max(zoom, 0.1);
  const cornerHit = 22 / Math.max(zoom, 0.1);
  return <>{(['right', 'bottom', 'corner'] as const).map(edge => <button key={edge} type="button" aria-label={edge === 'corner' ? t('canvasFields.resize') : edge === 'right' ? t('canvasFields.resizeRight') : t('canvasFields.resizeBottom')} title={t('canvasFields.resizeHint')}
    className={`pointer-events-auto absolute z-40 touch-none border-0 bg-transparent p-0 focus-visible:outline-2 focus-visible:outline-neutral-500 dark:focus-visible:outline-neutral-400 ${edge === 'corner' ? 'cursor-nwse-resize' : edge === 'right' ? 'cursor-ew-resize' : 'cursor-ns-resize'}`}
    style={edge === 'corner' ? {right: -cornerHit / 2, bottom: -cornerHit / 2, width: cornerHit, height: cornerHit} : edge === 'right' ? {right: -hit / 2, top: hit, bottom: cornerHit / 2, width: hit} : {bottom: -hit / 2, left: hit, right: cornerHit / 2, height: hit}}
    onMouseDown={event => event.stopPropagation()} onClick={event => event.stopPropagation()}
    onPointerDown={event => {
      if (event.button !== 0) return;
      event.preventDefault(); event.stopPropagation();
      drag.current = {x:event.clientX, y:event.clientY, width, height, edge};
      event.currentTarget.setPointerCapture(event.pointerId);
    }}
    onPointerMove={event => {
      if (!drag.current) return;
      event.stopPropagation();
      const start = drag.current;
      let dx = event.clientX - start.x;
      let dy = event.clientY - start.y;
      if (start.edge === 'right') dy = dx * start.height / start.width;
      if (start.edge === 'bottom') dx = dy * start.width / start.height;
      onResize(resizeMedia(start.width, start.height, dx, dy, zoom));
    }}
    onPointerUp={event => {event.stopPropagation(); drag.current = null; if (event.currentTarget.hasPointerCapture(event.pointerId)) event.currentTarget.releasePointerCapture(event.pointerId);}}
    onPointerCancel={() => {drag.current = null;}}
    onLostPointerCapture={() => {drag.current = null;}}
    onKeyDown={event => {
      event.stopPropagation();
      if (!['ArrowUp','ArrowDown','ArrowLeft','ArrowRight'].includes(event.key)) return;
      event.preventDefault();
      const step = (event.shiftKey ? 40 : 10) * (['ArrowUp','ArrowLeft'].includes(event.key) ? -1 : 1);
      onResize(resizeMedia(width, height, step, step * height / width, 1));
    }}>
    {edge === 'corner' && (
      <span aria-hidden="true" className="pointer-events-none absolute bottom-1/2 right-1/2 size-[35%] rounded-br-sm border-b-2 border-r-2 border-white drop-shadow-[0_0_2px_#000]" />
    )}
  </button>)}</>;
}

function areCanvasStageNodePropsEqual(prev: Props, next: Props) {
  if (
    prev.node !== next.node
    || prev.nodes !== next.nodes
    || prev.projectId !== next.projectId
    || prev.zoom !== next.zoom
    || prev.isSelected !== next.isSelected
    || prev.isPrimarySelected !== next.isPrimarySelected
    || prev.isRefHighlighted !== next.isRefHighlighted
    || prev.multiSelected !== next.multiSelected
    || prev.renderFeatureNode !== next.renderFeatureNode
  ) {
    return false;
  }

  const prevDraggingSelf = prev.draggingNodeId === prev.node.id;
  const nextDraggingSelf = next.draggingNodeId === next.node.id;
  if (prevDraggingSelf !== nextDraggingSelf) return false;
  if (
    nextDraggingSelf
    && (prev.draggingNodePos?.x !== next.draggingNodePos?.x || prev.draggingNodePos?.y !== next.draggingNodePos?.y)
  ) {
    return false;
  }

  const prevEditingTitleSelf = prev.editingNodeTitleId === prev.node.id;
  const nextEditingTitleSelf = next.editingNodeTitleId === next.node.id;
  if (prevEditingTitleSelf !== nextEditingTitleSelf) return false;
  if (nextEditingTitleSelf && prev.tempNodeTitle !== next.tempNodeTitle) return false;

  const prevDrawingState =
    prev.editingDrawingId === prev.node.id ? 2 : prev.isSelected && prev.editingDrawingId === null ? 1 : 0;
  const nextDrawingState =
    next.editingDrawingId === next.node.id ? 2 : next.isSelected && next.editingDrawingId === null ? 1 : 0;
  if (prevDrawingState !== nextDrawingState) return false;

  return (
    prev.handleNodeClick === next.handleNodeClick
    && prev.onNodeContextMenu === next.onNodeContextMenu
    && prev.drawingPress === next.drawingPress
    && prev.fileInputRef === next.fileInputRef
    && prev.replacementNodeRef === next.replacementNodeRef
    && prev.setSelectedNodeId === next.setSelectedNodeId
    && prev.setEditingDrawingId === next.setEditingDrawingId
    && prev.setTempNodeTitle === next.setTempNodeTitle
    && prev.setEditingNodeTitleId === next.setEditingNodeTitleId
    && prev.handleNodeDragStart === next.handleNodeDragStart
    && prev.handleStartEditNodeTitle === next.handleStartEditNodeTitle
    && prev.handleSaveNodeTitle === next.handleSaveNodeTitle
    && prev.handleAddNodeToComposer === next.handleAddNodeToComposer
    && prev.setPreviewMedia === next.setPreviewMedia
    && prev.updateNode === next.updateNode
    && prev.deleteNode === next.deleteNode
    && prev.onRegenerate === next.onRegenerate
  );
}

function CanvasStageNodeInner(props: Props) {
  const {
    node, projectId, zoom, isSelected, draggingNodeId, draggingNodePos,
    editingDrawingId, drawingPress, setSelectedNodeId, setEditingDrawingId,
    handleNodeDragStart, updateNode,
  } = props;
  const { t } = useI18n();
  const { isDark } = useAppTheme();
  const isCurrentDragging = draggingNodeId === node.id;
  const [audioPanelDismissed, setAudioPanelDismissed] = useState(false);
  const [drawingPanelDismissed, setDrawingPanelDismissed] = useState(false);
  const [transientIssue, setTransientIssue] = useState<CanvasNodeIssue>();
  useEffect(() => {
    if (node.type === 'audio' && isCurrentDragging) setAudioPanelDismissed(true);
  }, [node.type, isCurrentDragging]);
  useEffect(() => {
    if (!isSelected) setDrawingPanelDismissed(false);
  }, [isSelected]);
  if (node.layerHidden) return null;
  const coverRole = coverWorkflowRole(node);
  const hasCoverPanel = coverRole === 'layout' || coverRole === 'review';
  const imageTool = node.type === 'image' || (node.type === 'drawing' && node.generationKind !== 'video')
    ? node.activeUploadTool : null;
  const retiredLayerTask = node.type === 'image' && (node.layerTask || node.id.startsWith('layer-task-'))
    && !node.imageUrl && !node.videoUrl && !node.audioUrl;
  const isGenerating = !retiredLayerTask && node.status === 'generating' && !node.imageUrl && !node.videoUrl;
  const canResize = isSelected && !node.layerLocked && imageTool !== 'cropSelect'
    && node.studioSubType !== 'jimeng-super-resolution' && !isGenerating && !node.missingMedia;
  const drawingSize = canResize && node.type === 'drawing' && (!node.studioSubType || node.studioSubType === 'motion-control')
    && !hasCoverPanel && (node.generationKind === 'video' ? node.videoUrl : node.imageUrl) && node.status !== 'generating'
    ? drawingGeometry(node) : undefined;
  const textAnalyzing = node.status === 'generating' && node.type === 'prompt' &&
    (node.studioRaw?.settings as Record<string, unknown> | undefined)?.textNodeIsAnalyzing === true;
  const promptFailure = node.studioRaw?.beikePromptOptimizationError === true;
  const nodeIssue = !retiredLayerTask && !textAnalyzing && (transientIssue || (node.status === 'error'
    ? describeServiceError(node.errorMessage || node.content,
      promptFailure ? 'canvasNodes.optimizer.skillFailed' : 'serviceErrors.canvasGenerationFailed')
    : undefined));
  const hasExistingOutput = Boolean(node.imageUrl || node.videoUrl || node.audioUrl || node.modelUrl ||
    (node.type === 'prompt' || node.type === 'note') && node.content?.trim());
  const generationIssue = ['drawing', 'image', 'video', 'audio', 'prompt'].includes(node.type)
    && !retiredLayerTask && !node.textRecoveryRequired
    && (typeof nodeIssue !== 'object' || !['serviceErrors.receiptPending', 'serviceErrors.submissionUnconfirmedHint'].includes(nodeIssue.key));
  const outputOverlay = generationIssue && hasExistingOutput;
  const insetIssue = outputOverlay || !generationIssue;
  const titleKey = generationIssue && nodeIssue && typeof nodeIssue === 'object'
    ? nodeIssue.titleKey || (promptFailure ? 'canvasNodes.optimizer.failed' : undefined)
    : undefined;
  const issueHeight = node.type === 'drawing' && !hasCoverPanel && !node.missingMedia
    && (!node.studioSubType || node.studioSubType === 'motion-control') ? drawingGeometry(node).height : node.height;
  const displayX = isCurrentDragging && draggingNodePos ? draggingNodePos.x : node.x;
  const displayY = isCurrentDragging && draggingNodePos ? draggingNodePos.y : node.y;

  return (
    <div
      key={node.id}
      ref={releaseCanvasPlayers}
      data-canvas-node-id={node.id}
      data-canvas-node-context={props.onNodeContextMenu ? '' : undefined}
      data-canvas-group-id={node.groupId}
      data-beike-theme={isDark ? 'dark' : 'light'}
      tabIndex={-1}
      data-node-kind={node.type}
      data-studio-subtype={node.studioSubType}
      data-node-selected={isSelected}
      data-node-multi-selected={isSelected && props.multiSelected ? '' : undefined}
      data-highlighted={node.highlighted || props.isRefHighlighted ? 'true' : undefined}
      className={`node-wrapper canvas-node-card outline-none [&:has([data-drawing-image-unavailable])_.canvas-node-toolbar]:hidden [&:has(>[data-layer-editor])_.canvas-node-toolbar]:invisible absolute flex flex-col group rounded-2xl select-none ${!node.missingMedia && node.type === 'drawing' && (!node.studioSubType || node.studioSubType === 'motion-control') ? 'pointer-events-none' : 'pointer-events-auto'} ${isSelected ? 'z-20' : 'z-10'} ${isCurrentDragging ? 'cursor-grabbing' : ''}`}
      style={{
        zIndex: node.type === 'frame' ? 1 : undefined,
        left: 0,
        top: 0,
        transform: `translate3d(${displayX}px, ${displayY}px, 0)`,
        width: `${node.width}px`,
        transition: isCurrentDragging ? 'none' : 'outline 0.15s, box-shadow 0.15s',
        willChange: isCurrentDragging ? 'transform' : undefined,
      }}
      onContextMenu={(e) => {
        const target = e.target;
        if (!(target instanceof Node) || !e.currentTarget.contains(target)) return;
        if (target instanceof HTMLElement && target.closest('input, textarea, [contenteditable]:not([contenteditable="false"]), [role="textbox"]')) return;
        if (props.onNodeContextMenu) {
          e.preventDefault();
          e.stopPropagation();
          props.onNodeContextMenu(node, e);
        }
      }}
      onFocusCapture={(event) => {
        if (!isSelected && (event.target as HTMLElement).closest('input,textarea,select,button') &&
            event.currentTarget.contains(event.target as Node)) {
          setSelectedNodeId(node.id);
          setEditingDrawingId(null);
        }
      }}
      onMouseDown={(e) => {
        // Dragging prevents the browser's default focus change; leave text editing explicitly.
        if (e.button === 0 && !(e.target as HTMLElement).closest('button,input,textarea,select,a,video,audio,[contenteditable]:not([contenteditable="false"]),[tabindex="0"]')) {
          e.currentTarget.focus({ preventScroll: true });
        }
        if (e.button === 0 && node.type === 'drawing') drawingPress.current = { x: e.clientX, y: e.clientY };
        handleNodeDragStart(node, e);
      }}
      onClick={(e) => {
        e.stopPropagation();
        const selectedByClick = props.handleNodeClick ? props.handleNodeClick(node, e) : true;
        if (!props.handleNodeClick) setSelectedNodeId(node.id);
        if (node.type === 'audio' && selectedByClick) setAudioPanelDismissed(false);
        if (node.type === 'drawing') {
          if (selectedByClick) setDrawingPanelDismissed(false);
          const press = drawingPress.current;
          setEditingDrawingId(!node.layerLocked && !node.groupId && !e.shiftKey && (!press || Math.hypot(e.clientX - press.x, e.clientY - press.y) < 5) ? node.id : null);
          drawingPress.current = null;
        } else {
          setEditingDrawingId(null);
        }
      }}
      onDoubleClick={event => {
        if (node.type !== 'drawing' || node.layerLocked || (event.target as HTMLElement).closest('button,input,textarea,video,audio')) return;
        event.stopPropagation();
        setDrawingPanelDismissed(false);
        setEditingDrawingId(node.id);
      }}
    >
      {canResize && ['image', 'video', 'prompt', 'note', 'frame', 'compare', 'preview'].includes(node.type) && (
        <CanvasResizeHandle width={node.width} height={node.height} zoom={zoom} onResize={(size) => updateNode(projectId, node.id, size)} />
      )}
      {drawingSize && (
        <div className="pointer-events-none absolute left-1/2 top-0 z-40 -translate-x-1/2" style={drawingSize}>
          <CanvasResizeHandle {...drawingSize} zoom={zoom} onResize={size => {
            setDrawingPanelDismissed(true);
            updateNode(projectId, node.id, {
              ...size,
              x: node.x + (node.width - drawingSize.width) / 2,
              drawingManuallySized: true,
            });
          }} />
        </div>
      )}
      {(props.editingNodeTitleId === node.id || (
        !['prompt', 'note', 'frame'].includes(node.type) && (node.studioSubType !== 'jimeng-super-resolution' || Boolean(node.imageUrl))
      )) && <CanvasStageNodeToolbar {...props} isSelected={isSelected} isGenerating={isGenerating} />}
      {imageTool === 'cropSelect' && node.imageUrl && (
        <CanvasImageInlineCropOverlay
          node={node}
          projectId={projectId}
          updateNode={updateNode}
          setSelectedNodeId={setSelectedNodeId}
        />
      )}
      {imageTool === 'depth' && node.imageUrl && (
        <CanvasImageDepthProgressPanel
          node={node}
          projectId={projectId}
          updateNode={updateNode}
          setSelectedNodeId={setSelectedNodeId}
        />
      )}
      {imageTool === 'smartEdit' && node.imageUrl && <Suspense fallback={null}>
        <CanvasSmartEditModal
          node={node}
          projectId={projectId}
          updateNode={updateNode}
          setSelectedNodeId={setSelectedNodeId}
          setEditingDrawingId={setEditingDrawingId}
        />
      </Suspense>}
      <CanvasNodeIssueContext.Provider value={setTransientIssue}>
        {hasCoverPanel
          ? <CoverWorkflowNode node={node} nodes={props.nodes}
              onPreview={url => props.setPreviewMedia({ url, type: 'image' })} />
          : <CanvasStageNodeMedia {...props} isSelected={isSelected} isGenerating={isGenerating} retiredLayerTask={retiredLayerTask}
              isCurrentDragging={isCurrentDragging} audioPanelDismissed={audioPanelDismissed}
              drawingPanelDismissed={drawingPanelDismissed} editingDrawingId={editingDrawingId} />}
      </CanvasNodeIssueContext.Provider>
      {textAnalyzing && (
        <div className="pointer-events-none absolute inset-x-0 top-0 z-10 overflow-hidden rounded-2xl" style={{ height: node.height }}>
          <AIGeneratingCard embedded statusText={t('canvasNodes.promptNode.analyzing')} />
        </div>
      )}
      {nodeIssue && (
        <div
          data-canvas-node-error=""
          className={`pointer-events-none absolute inset-x-0 top-0 z-10 grid overflow-hidden rounded-2xl ${insetIssue ? `justify-items-center px-2 py-1.5 ${!generationIssue && hasExistingOutput ? 'items-start' : 'items-center'}` : ''}`}
          style={{ height: issueHeight }}
        >
          <ErrorNotice
            size={generationIssue ? 'generation' : 'node'}
            compact
            title={titleKey ? t(titleKey) : undefined}
            issue={typeof nodeIssue === 'string' ? undefined : nodeIssue}
            reason={typeof nodeIssue === 'string' ? nodeIssue : undefined}
            fallbackTitle="canvasNodes.promptNode.generationFailed"
            className={outputOverlay ? 'max-h-full w-full max-w-xs' : insetIssue ? 'max-h-full max-w-full w-fit' : 'size-full'}
          />
        </div>
      )}
    </div>
  );
}

export const CanvasStageNode = memo(CanvasStageNodeInner, areCanvasStageNodePropsEqual);
