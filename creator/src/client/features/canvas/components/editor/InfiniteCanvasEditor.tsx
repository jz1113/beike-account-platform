import type { CanvasFeatureNodeRenderer } from '../stage/canvasFeatureNodeRenderer';
import { useI18n } from '@client/shared/i18n';
import { formatServiceError, LocalizedServiceError } from '@client/shared/i18n/serviceError';
import { useCanvasHistory } from '../../hooks/useCanvasHistory';
import { useCanvasSelectionActions } from '../../hooks/useCanvasSelectionActions';
import { CanvasEditorChrome, CanvasProjectBar } from './CanvasEditorChrome';
import { CanvasArchiveDialog } from '../projects/CanvasRecentProjects';
import { CanvasPublishDialog } from '../projects/CanvasPublishDialog';
import { CanvasEditorBoard } from './CanvasEditorBoard';
import { NativeStudioHostOverlays } from './NativeStudioHostOverlays';
import { CanvasImagePreviewProvider } from "../../hooks/useCanvasImagePreview";
import { releaseCanvasPlayer } from '../stage/releaseCanvasMedia';
import { retryCanvasGeneration, useCanvasFileDrop, useCanvasGenerationSync } from '../../hooks/useCanvasGenerationSync';
import { useCanvasNodeActions } from '../../hooks/useCanvasNodeActions';
import { useCanvasGestures } from '../../hooks/useCanvasGestures';
import { canvasSaveError, hasCanvasSaveFailure } from '../../store/canvasProjectDefaults';
import React, { useState, useRef, useEffect, useMemo } from 'react';
import { useCanvasImageDisplayNodes } from './useCanvasImageDisplayNodes';
import { createPortal } from 'react-dom';
import { X } from 'lucide-react';
import { proxyMediaUrl } from '@client/shared/api/apiClient';
import { saveCanvasProjects, useCanvasStore } from '../../store/useCanvasStore';
import { useAppStore } from '@client/store';


function CanvasBootSplash() {
  const { t } = useI18n();
  const [phase, setPhase] = useState<'playing' | 'leaving' | 'done'>('playing');
  useEffect(() => {
    if (window.matchMedia('(prefers-reduced-motion: reduce)').matches) {
      setPhase('done');
      return;
    }
    const fade = window.setTimeout(() => setPhase('leaving'), 1800);
    const finish = window.setTimeout(() => setPhase('done'), 2100);
    return () => {
      window.clearTimeout(fade);
      window.clearTimeout(finish);
    };
  }, []);
  if (phase === 'done') return null;

  return (
    <div className="canvas-boot" data-phase={phase} role="status" aria-label={t('canvasNodes.editor.loading')}>
      <div className="canvas-boot-brand">
        <div className="canvas-boot-mark">
          <div className="canvas-boot-dots" aria-hidden="true" />
          <span className="canvas-boot-logo" aria-hidden="true">
            <img src="/app_logo.png" alt="" draggable={false} />
          </span>
        </div>
        <span>{t('app.brand')}</span>
      </div>
    </div>
  );
}

interface CanvasEditorOverlaysProps {
  previewMedia: { url: string; type: 'image' | 'video' } | null;
  setPreviewMedia: (media: { url: string; type: 'image' | 'video' } | null) => void;
}

function CanvasEditorOverlays(p: CanvasEditorOverlaysProps) {
  const { t } = useI18n();
  return (
    <>
      {p.previewMedia && createPortal(
        <dialog
          ref={dialog => { if (dialog && !dialog.open) dialog.showModal(); }}
          aria-label={t('canvasNodes.editor.mediaPreview')}
          className="fixed inset-0 m-0 h-dvh max-h-none w-screen max-w-none bg-black/85 p-6 text-white backdrop:bg-black/85 open:grid open:place-items-center"
          onCancel={(event) => { event.preventDefault(); p.setPreviewMedia(null); }}
          onClick={(event) => { if (event.target === event.currentTarget) p.setPreviewMedia(null); }}
        >
          {p.previewMedia.type === 'video' ? (
            <video ref={releaseCanvasPlayer} src={proxyMediaUrl(p.previewMedia.url, { asVideo: true })} controls autoPlay className="max-w-full max-h-[85dvh] rounded-2xl" />
          ) : (
            <img src={proxyMediaUrl(p.previewMedia.url)} alt={t('canvasNodes.editor.mediaPreview')} className="max-w-full max-h-[85dvh] object-contain rounded-2xl shadow-2xl select-none" />
          )}
          <button type="button" onClick={() => p.setPreviewMedia(null)} className="absolute right-4 top-4 grid size-10 place-items-center rounded-full bg-white/20 hover:bg-white/30" aria-label={t('canvasNodes.editor.closePreview')} title={t('canvasNodes.editor.closePreview')}>
            <X className="size-5" />
          </button>
        </dialog>,
        document.body,
      )}
    </>
  );
}

interface InfiniteCanvasEditorProps {
  renderFeatureNode: CanvasFeatureNodeRenderer;
  onHome: () => void;
  onOpenProjects: () => void;
  projectId: string;
}

export const InfiniteCanvasEditor: React.FC<InfiniteCanvasEditorProps> = ({ projectId, onHome, onOpenProjects, renderFeatureNode }) => {
  const { t } = useI18n();
  const { projects, selectProject, selectNodes, addNode, updateNode, deleteNode } =
    useCanvasStore();
  const currentProject = projects.find((p) => p.id === projectId);
  const projectDisplayNodes = useCanvasImageDisplayNodes();
  const displayNodes = useMemo(() => projectDisplayNodes(currentProject?.nodes ?? []), [projectDisplayNodes, currentProject?.nodes]);
  const canvasViewportRef = useRef<HTMLDivElement>(null);
  const assistantOpen = useAppStore((s) => s.isAssistantOpen);
  const [canvasSaveFailed, setCanvasSaveFailed] = useState(hasCanvasSaveFailure);
  const [minimapVisible, setMinimapVisible] = useState(true);
  const [archiveMode, setArchiveMode] = useState<'export' | 'import' | null>(null);
  const [publishOpen, setPublishOpen] = useState(false);
  const [showStudioTasks, setShowStudioTasks] = useState(false);
  const [historyHost, setHistoryHost] = useState<HTMLDivElement | null>(null);
  const isCover = currentProject?.nativeCommerce?.kind === 'poster';
  const openAssistant = () => useAppStore.getState().openCanvasAssistant(projectId);

  const history = useCanvasHistory(projectId);
  const {
    centerAt, panForPrompt, pan, zoom, readView, isPanning, isHandMode, draggingNodeId, draggingNodePos, selectedNodeId, setSelectedNodeId,
    handleZoom, setZoom, handleResetView, handleWheel, handleMouseDownCanvas, handleNodeDragStart, handleNodeClick,
    handTool, setHandTool, selectedNodeIds, setSelectedNodeIds, dragPositions, selectionBox, alignmentGuides,
  } = useCanvasGestures(currentProject, displayNodes, projectDisplayNodes, () => {
    setEditingDrawingId(null);
  }, canvasViewportRef);

  const selectionActions = useCanvasSelectionActions(projectId, selectedNodeIds, setSelectedNodeIds, history);
  useEffect(() => {
    selectNodes(projectId, selectedNodeIds);
  }, [projectId, selectedNodeIds, selectNodes]);

  useEffect(() => {
    const onSelectNode = (event: Event) => {
      const nodeId = (event as CustomEvent<{ nodeId?: string }>).detail?.nodeId;
      if (nodeId) setSelectedNodeId(nodeId);
    };
    window.addEventListener('canvas:select-node', onSelectNode);
    return () => window.removeEventListener('canvas:select-node', onSelectNode);
  }, [setSelectedNodeId]);

  useEffect(() => {
    let pulseTimer: number | undefined;
    const onFocusDraft = (event: Event) => {
      const detail = (event as CustomEvent<{ projectId?: string; nodeId: string; preserveSelection?: boolean }>).detail;
      if (!detail?.nodeId || (detail.projectId && detail.projectId !== projectId)) return;
      const projectState = useCanvasStore.getState().projects.find((project) => project.id === projectId);
      const node = projectState?.nodes.find((item) => item.id === detail.nodeId);
      if (!node) return;
      if (!detail.preserveSelection) {
        setSelectedNodeId(node.id);
      }
      requestAnimationFrame(() => {
        const viewportEl = canvasViewportRef.current;
        const drawerEl = document.querySelector<HTMLElement>('.agent-panel');
        let worldOffsetX = 0;
        if (viewportEl && drawerEl && getComputedStyle(drawerEl).visibility !== 'hidden') {
          const vpRect = viewportEl.getBoundingClientRect();
          const drRect = drawerEl.getBoundingClientRect();
          const overlapW = Math.max(0, Math.min(vpRect.right, drRect.right) - Math.max(vpRect.left, drRect.left));
          const liveZoom = readView().zoom || 1;
          if (overlapW > 0 && overlapW < vpRect.width - 120) {
            worldOffsetX = (overlapW / 2) / liveZoom;
          }
        }
        centerAt(node.x + node.width / 2 + worldOffsetX, node.y + node.height / 2);
        window.dispatchEvent(new CustomEvent('canvas:highlight-ref-node', { detail: { nodeId: node.id } }));
        window.clearTimeout(pulseTimer);
        pulseTimer = window.setTimeout(() => {
          window.dispatchEvent(new CustomEvent('canvas:highlight-ref-node', { detail: { nodeId: null } }));
        }, 1300);
      });
    };
    window.addEventListener('canvas:focus-node', onFocusDraft);
    return () => {
      window.clearTimeout(pulseTimer);
      window.removeEventListener('canvas:focus-node', onFocusDraft);
    };
  }, [projectId, setSelectedNodeId, centerAt, readView]);

  useEffect(() => {
    const openHistory = (event: Event) => {
      if ((event as CustomEvent<{ projectId: string }>).detail?.projectId === projectId) setShowStudioTasks(true);
    };
    window.addEventListener('canvas:open-history', openHistory);
    return () => window.removeEventListener('canvas:open-history', openHistory);
  }, [projectId]);

  useEffect(() => {
    const onSaveError = () => { setCanvasSaveFailed(true); };
    const onSaveComplete = () => { setCanvasSaveFailed(false); };
    window.addEventListener('canvas-save-error', onSaveError);
    window.addEventListener('canvas-save-complete', onSaveComplete);
    return () => {
      window.removeEventListener('canvas-save-error', onSaveError);
      window.removeEventListener('canvas-save-complete', onSaveComplete);
    };
  }, []);

  useCanvasGenerationSync(currentProject, updateNode);
  const canvasFileDrop = useCanvasFileDrop(projectId, readView);

  const actions = useCanvasNodeActions({
    currentProject, readView, canvasViewportRef, selectedNodeId, setSelectedNodeId,
    draggingNodeId, addNode, updateNode, deleteNode,
  });
  const { setEditingDrawingId } = actions;
  useEffect(() => {
    if (selectedNodeIds.length > 1) setEditingDrawingId(null);
  }, [selectedNodeIds.length, setEditingDrawingId]);

  if (!currentProject) {
    return (
      <div className="flex-1 flex flex-col items-center justify-center p-8 text-slate-500 dark:text-slate-400">
        <p className="text-base font-semibold mb-3">{t('canvasNodes.editor.missingProject')}</p>
        <button
          onClick={onHome}
          className="px-4 py-2 rounded-xl bg-slate-900 text-white text-xs font-semibold hover:bg-slate-800 cursor-pointer dark:bg-white dark:text-slate-950 dark:hover:bg-slate-200"
        >
          {t('canvas.returnHome')}
        </button>
      </div>
    );
  }

  return (
    <div className={`relative flex h-full min-h-0 w-full flex-1 flex-col overflow-hidden bg-[#f5f5f7] select-none dark:bg-[#191919] ${isCover ? '' : 'rounded-[18px] border border-black/10 dark:border-white/10'}`}>
      <CanvasProjectBar title={currentProject.title} onHome={onHome} onOpenProjects={onOpenProjects} />
      <div className="relative flex min-h-0 flex-1 overflow-hidden">
      {showStudioTasks && <div ref={setHistoryHost}
        className={`absolute inset-y-0 left-0 z-[64] flex w-[260px] max-w-[85%] shrink-0 sm:relative sm:z-auto max-sm:top-14 sm:pt-14`} />}
      <div className="relative flex min-w-0 flex-1 flex-col overflow-hidden">
        {canvasSaveFailed && createPortal(
          <div role="alert" className="fixed bottom-5 left-4 right-4 z-[90] w-fit rounded-xl border border-amber-200 bg-white px-4 py-3 text-sm text-slate-700 shadow-sm dark:text-slate-200 dark:bg-[#18191c] sm:left-20">
            {formatServiceError(canvasSaveError(), t, 'canvasNodes.editor.unsaved')}
            <button type="button" className="ml-3 text-neutral-700 underline underline-offset-2 dark:text-neutral-200" onClick={() => {
              void saveCanvasProjects().catch(() => {});
            }}>{t('canvasMedia.retrySave')}</button>
            <button type="button" className="ml-3 text-neutral-700 underline underline-offset-2 dark:text-neutral-200" onClick={() => setArchiveMode('export')}>{t('canvasNodes.localProject.exportEdits')}</button>
          </div>, document.body,
        )}
        <input ref={actions.fileInputRef} type="file" accept="image/*,video/*,audio/*" onChange={actions.handleFileChange} className="hidden" />
        {archiveMode && <CanvasArchiveDialog mode={archiveMode} snapshot={() => {
          const project = useCanvasStore.getState().projects.find(item => item.id === projectId);
          if (!project) throw new LocalizedServiceError({ key: 'canvasNodes.archive.projectUnavailable' });
          return project;
        }} onClose={() => setArchiveMode(null)} onRestored={project => selectProject(project.id)} />}
        {publishOpen && <CanvasPublishDialog project={currentProject} onClose={() => setPublishOpen(false)} />}
        <CanvasBootSplash />
        <CanvasEditorChrome
          onAddNode={() => {
            const bounds = canvasViewportRef.current?.getBoundingClientRect();
            if (bounds) actions.openNodeMenuAt(bounds.left + bounds.width / 2, bounds.top + bounds.height / 2, true);
          }}
          minimapVisible={minimapVisible}
          onToggleMinimap={() => setMinimapVisible(value => !value)}
          onFitContent={handleResetView}
          onArchive={setArchiveMode}
          onPublish={() => setPublishOpen(true)}
          onOpenTasks={() => setShowStudioTasks((v) => !v)}
          tasksOpen={showStudioTasks}
          handTool={handTool} setHandTool={setHandTool}
          setZoom={setZoom}
          handleZoom={handleZoom}
          zoom={zoom}
        />
        <CanvasImagePreviewProvider>
        <NativeStudioHostOverlays
          project={currentProject}
          onFocusNode={(nodeId) => {
            setSelectedNodeId(nodeId);
            const targetNode = currentProject.nodes.find((n) => n.id === nodeId);
            if (targetNode) centerAt(targetNode.x + targetNode.width / 2, targetNode.y + targetNode.height / 2);
          }}
          historyHost={historyHost}
          onCloseTasks={() => setShowStudioTasks(false)}
        >
        <CanvasEditorBoard
          renderFeatureNode={renderFeatureNode}
          minimapVisible={minimapVisible}
          alignmentGuides={alignmentGuides}
          selectedNodeIds={selectedNodeIds} setSelectedNodeIds={setSelectedNodeIds} dragPositions={dragPositions} selectionBox={selectionBox}
          centerAt={centerAt} panForPrompt={panForPrompt} handleNodeClick={handleNodeClick}
          onRegenerate={node => { void retryCanvasGeneration(projectId, node).catch(error => {
            window.alert(formatServiceError(error, t, 'serviceErrors.canvasGenerationFailed'));
          }); }}
          canvasViewportRef={canvasViewportRef}
          canvasFileDrop={canvasFileDrop}
          handleMouseDownCanvas={handleMouseDownCanvas}
          closeNodeMenu={actions.closeNodeMenu}
          duplicateNodes={selectionActions.duplicate}
          removeNodes={selectionActions.remove}
          handleWheel={handleWheel}
          openNodeMenuAt={actions.openNodeMenuAt}
          isPanning={isPanning}
          isHandMode={isHandMode}
          pan={pan}
          zoom={zoom}
          nodeMenu={actions.nodeMenu}
          handleCreateQuickNode={actions.handleCreateQuickNode}
          nodes={displayNodes}
          currentProject={currentProject}
          draggingNodeId={draggingNodeId}
          draggingNodePos={draggingNodePos}
          handleCreateStarterNode={actions.handleCreateStarterNode}
          replacementNodeRef={actions.replacementNodeRef}
          fileInputRef={actions.fileInputRef}
          setSelectedNodeId={setSelectedNodeId}
          editingDrawingId={actions.editingDrawingId}
          editingNodeTitleId={actions.editingNodeTitleId}
          tempNodeTitle={actions.tempNodeTitle}
          drawingPress={actions.drawingPress}
          setEditingDrawingId={actions.setEditingDrawingId}
          setTempNodeTitle={actions.setTempNodeTitle}
          setEditingNodeTitleId={actions.setEditingNodeTitleId}
          handleNodeDragStart={handleNodeDragStart}
          handleStartEditNodeTitle={actions.handleStartEditNodeTitle}
          handleSaveNodeTitle={actions.handleSaveNodeTitle}
          handleAddNodeToComposer={actions.handleAddNodeToComposer}
          setPreviewMedia={actions.setPreviewMedia}
          updateNode={updateNode}
          deleteNode={deleteNode}
        />
        </NativeStudioHostOverlays>
        </CanvasImagePreviewProvider>
        {!assistantOpen && <button
          type="button"
          onClick={openAssistant}
          aria-label={t('canvasNodes.editor.showAssistant')}
          data-testid="ai-assistant-button"
          title={t('canvasNodes.editor.openAssistant')}
          className="canvas-fixed-ui absolute bottom-4 right-4 z-40 grid size-9 cursor-pointer place-items-center rounded-full bg-[#edb699] text-[#19191b] hover:bg-[#f4c7ae] focus-visible:outline-2 focus-visible:outline-offset-4"
        >
          <span className="flex items-center gap-0.5" aria-hidden="true">
            {[6, 10, 14, 10, 6].map((height, index) => <i key={index} className="w-0.5 rounded-full bg-current" style={{ height }} />)}
          </span>
        </button>}
        <CanvasEditorOverlays
          previewMedia={actions.previewMedia}
          setPreviewMedia={actions.setPreviewMedia}
        />
      </div>
      </div>
    </div>
  );
};

export default InfiniteCanvasEditor;
