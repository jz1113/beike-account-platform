import type { CanvasFeatureNodeRenderer } from './canvasFeatureNodeRenderer';
import { useI18n } from '@client/shared/i18n';
import { canvasNodeTitle } from "../../application/canvasNodeTitle";
import ErrorNotice from '@client/shared/ui/ErrorNotice';
import { buildLightingDerivedNode, buildMultiAngleDerivedNode } from "../../application/canvasNodeFactory";
import { queueCanvasMediaMeasurement } from '../../application/canvasMediaMeasurements';
import { useCanvasStore } from '../../store/useCanvasStore';
import { canvasWorkflowUploadAccept, canvasWorkflowUploadSlot } from "../../model/videoWorkflowMigrations";
import { lazy, Suspense, useState, type ReactNode } from 'react';
import { CanvasVideoPlayer } from '../video/CanvasVideoPlayer';
import { extractVideoFrame } from "../../application/canvasVideoFrame";
import { enqueueCanvasImageTool } from '../../hooks/useCanvasGenerationSync';
import { CanvasGenerationPreview } from '../CanvasGenerationPreview';
import { proxyMediaUrl } from '@client/shared/api/apiClient';
import { Frame, ImageOff, Loader2, StickyNote, Type } from 'lucide-react';
import type { CanvasNode } from '../../model/types';
import { CanvasFileNode } from './CanvasFileNode';
import { useCanvasImagePreview } from "../../hooks/useCanvasImagePreview";
import type { CanvasStageNodeProps } from './CanvasStageNodeToolbar';

const CanvasLightingModal = lazy(() => import('../tools/CanvasLightingModal'));
const CanvasMultiAngleModal = lazy(() => import('@client/shared/modals/multi-angle/CanvasMultiAngleModal'));

function CanvasTextNode({ node, onChange }: { node: CanvasNode; onChange: (patch: Partial<CanvasNode>) => void }) {
  const { t } = useI18n();
  const note = node.type === 'note';
  const frame = node.type === 'frame';
  const Icon = frame ? Frame : note ? StickyNote : Type;
  return <div style={{ height: node.height }} className={`flex h-full flex-col rounded-2xl border p-4 ${frame ? 'border-slate-300 dark:border-white/10 bg-slate-100/40 dark:bg-white/5' : note ? 'border-amber-200/70 dark:border-amber-800/50 bg-[#fff9e8] dark:bg-amber-950/30 shadow-sm' : 'border-slate-200 dark:border-white/10 bg-white dark:bg-[#1B1B1E] shadow-[0_6px_24px_rgba(71,85,105,0.06)] dark:shadow-none'}`}>
    <div className="mb-3 flex items-center gap-2 text-xs font-medium text-slate-500 dark:text-slate-400"><Icon size={15} /><input aria-label={t(frame ? 'canvasMedia.frameName' : note ? 'canvasMedia.noteName' : 'canvasMedia.promptName')} readOnly={node.layerLocked} value={node.title || ''} onChange={e => onChange({title:e.target.value, defaultTitleKind: null})} className="min-w-0 flex-1 bg-transparent text-slate-800 dark:text-slate-200 outline-none" /><span className="ml-auto text-[10px] font-normal text-slate-400 dark:text-slate-500">{frame ? t('canvasMedia.dragTitle') : note ? t('canvasMedia.takeNotes') : t('canvasMedia.connectGeneration')}</span></div>
    {frame ? <p className="text-xs text-slate-400 dark:text-slate-500">{node.content || t('canvasMedia.groupNodes')}</p> : <textarea aria-label={note ? t('canvasMedia.noteContent') : t('canvasMedia.promptContent')} readOnly={node.layerLocked} value={node.content || ''} onChange={event => onChange({ content: event.target.value })} onWheel={event => event.stopPropagation()} placeholder={note ? t('canvasMedia.notePlaceholder') : t('canvasMedia.promptPlaceholder')} className={`min-h-0 flex-1 resize-none bg-transparent text-sm leading-7 outline-none ${note ? 'text-slate-800 dark:text-amber-100 placeholder:text-amber-700/50 dark:placeholder:text-amber-500/50' : 'text-slate-700 dark:text-slate-200 placeholder:text-slate-400 dark:placeholder:text-slate-500'}`} />}
  </div>;
}

interface Props extends CanvasStageNodeProps {
  renderFeatureNode: CanvasFeatureNodeRenderer;
  isSelected: boolean;
  isGenerating: boolean;
  retiredLayerTask: boolean;
  isCurrentDragging: boolean;
  audioPanelDismissed: boolean;
  drawingPanelDismissed: boolean;
}

export function CanvasStageNodeMedia({
  node,
  nodes,
  projectId,
  multiSelected,
  isGenerating,
  retiredLayerTask,
  isSelected,
  isPrimarySelected,
  isCurrentDragging,
  audioPanelDismissed,
  drawingPanelDismissed,
  editingDrawingId,
  fileInputRef,
  replacementNodeRef,
  setPreviewMedia,
  updateNode,
  deleteNode,
  onRegenerate,
  renderFeatureNode,
}: Props) {
  const { t } = useI18n();
  const mediaUpload = (children?: ReactNode, tools?: ReactNode) => <CanvasFileNode node={node} tools={tools} slot={canvasWorkflowUploadSlot(useCanvasStore.getState().projects.find(project => project.id === projectId), node.id)} onUpload={media => {
    const current = useCanvasStore.getState().projects.find(project => project.id === projectId)?.nodes.find(item => item.id === node.id);
    if (current && !current.layerLocked) {
      updateNode(projectId, node.id, {
        ...media,
        ...(current.studioRaw?.settings && (current.studioRaw.settings as Record<string, unknown>).beikeCoverSharedInput === true
          ? { title: current.title } : {}),
        mediaUpload: true,
        ...(current.type !== media.type && { activeUploadTool: null }),
      });
    }
  }}>{children}</CanvasFileNode>;

  if (node.missingMedia) {
    return (
      <div
        className="rounded-2xl bg-slate-100 dark:bg-white/5 border border-slate-200/80 dark:border-white/10 p-5 text-center text-sm text-slate-600 dark:text-slate-300"
        style={{ minHeight: node.height }}
      >
        <ErrorNotice size="node" reason={t('canvasMedia.lostFile')} />
        <button
          type="button"
          className="mt-3 rounded-lg bg-slate-900 dark:bg-white text-white dark:text-slate-900 px-3 py-2 text-xs font-semibold hover:bg-slate-800 dark:hover:bg-slate-200 cursor-pointer"
          onClick={(e) => {
            e.stopPropagation();
            replacementNodeRef.current = node.id;
            const input = fileInputRef.current;
            if (input) {
              const project = useCanvasStore.getState().projects.find(item => item.id === projectId);
              input.accept = canvasWorkflowUploadAccept(canvasWorkflowUploadSlot(project, node.id));
              input.click();
            }
          }}
        >
          {t('canvasMedia.reselectFile')}
        </button>
      </div>
    );
  }
  const primaryMedia = node.videoUrl || node.audioUrl || node.imageUrl;
  if (primaryMedia?.startsWith('local-asset://')) {
    return <div role="status" className="grid place-items-center rounded-2xl bg-slate-100 p-5 text-xs text-slate-600 dark:bg-white/5 dark:text-slate-300"
      style={{ minHeight: node.height }}>{t('canvasMedia.readingLocal')}</div>;
  }

  const featureProps = {
    node, nodes, projectId, isSelected, isPrimarySelected, isCurrentDragging, multiSelected, editingDrawingId,
    audioPanelDismissed, drawingPanelDismissed, updateNode, setPreviewMedia, t,
  };
  const primaryNode = renderFeatureNode('primary', featureProps);
  if (primaryNode) return primaryNode;
  if (retiredLayerTask) {
    const sourceId = node.layerSourceNodeId || node.referenceNodeIds?.[0];
    const referenceImage = node.referenceImageUrl || nodes.find(candidate => candidate.id === sourceId)?.imageUrl;
    return (
      <div
        className="relative grid place-items-center overflow-hidden rounded-2xl border border-slate-200/80 bg-slate-100 dark:border-white/10 dark:bg-white/5"
        style={{ height: node.height }}
      >
        {referenceImage && (
          <img src={proxyMediaUrl(referenceImage)} alt="" className="absolute inset-0 h-full w-full scale-110 object-cover blur-xl opacity-60" />
        )}
        <span role="status" className="relative rounded-xl bg-white/90 px-3 py-1.5 text-xs text-slate-700 dark:bg-[#1B1B1E]/90 dark:text-slate-200">
          {t('canvasMedia.layerRetired')}
        </span>
      </div>
    );
  }
  if (node.status === 'error' && !primaryMedia) {
    return (
      <div className="relative w-full rounded-2xl border border-zinc-200 bg-zinc-100 dark:border-white/10 dark:bg-[#202023]"
        style={{ minHeight: node.height || 260 }}>
        {isSelected && !node.layerLocked && (
          <div role="toolbar" aria-label={t('canvasMedia.toolbar.actions')}
            className="absolute bottom-full right-0 z-20 mb-1 flex gap-2 rounded-lg border border-zinc-200 bg-white px-2 py-1 text-[11px] text-zinc-700 dark:border-white/10 dark:bg-[#252527] dark:text-zinc-200"
            onMouseDown={event => event.stopPropagation()}
            onClick={event => event.stopPropagation()}>
            <button type="button" onClick={() => onRegenerate(node)}>{t('canvasMedia.retryGenerate')}</button>
            <button type="button" onClick={() => deleteNode(projectId, node.id)}>{t('canvasMedia.remove')}</button>
          </div>
        )}
      </div>
    );
  }
  if (isGenerating) {
    if (node.specialized?.operation === 'quick-split') {
      return (
        <div
          data-quick-split-pending="true"
          className="relative flex w-full flex-col items-center justify-center rounded-2xl border border-slate-200 dark:border-white/10 bg-zinc-100 dark:bg-[#1c1c1f] text-zinc-600 dark:text-white/65 select-none"
          style={{ height: `${node.height || 180}px` }}
        >
          <Loader2 className="h-6 w-6 animate-spin text-zinc-500 dark:text-white/75" />
          <span className="mt-2.5 text-xs font-medium">{t('canvasNodes.imageTools.splitting')}</span>
        </div>
      );
    }
    return (
      <div className="relative w-full rounded-2xl overflow-hidden border border-slate-300 dark:border-white/15" style={{ height: `${node.height || 360}px` }}>
        <CanvasGenerationPreview
          embedded
          taskKey={node.taskId || node.id}
          progressNumber={node.progress}
          showProgressBadge
          statusText={t(node.type === 'video' ? 'canvasNodes.imageTools.generatingStoryboard' : 'canvasNodes.imageTools.generatingImage')}
        />
      </div>
    );
  }
  if (node.type === 'file') return mediaUpload();
  const secondaryNode = renderFeatureNode('secondary', featureProps);
  if (secondaryNode) return secondaryNode;
  if (node.type === 'audio') {
    if (node.mediaUpload && node.audioUrl) return mediaUpload(
      <div className="flex h-[86px] items-center rounded-2xl bg-zinc-100 px-2 dark:bg-[#1f1f1f]">
        <audio key={node.audioUrl} controls preload="metadata" aria-label={canvasNodeTitle(node, t) || t('canvasMedia.audioAsset')}
          src={proxyMediaUrl(node.audioUrl) || node.audioUrl} className="w-full" />
      </div>
    );
  }
  if (node.type === 'image') {
    const image = <CanvasStageImage key={node.imageUrl} node={node} projectId={projectId} setPreviewMedia={setPreviewMedia} />;
    const tools = (
      <>
        {node.activeUploadTool === 'multiAngle' && (
          <div className="absolute left-1/2 top-full z-[130] mt-3 -translate-x-1/2">
            <Suspense fallback={null}>
              <CanvasMultiAngleModal
                isOpen
                inline
                onClose={() => updateNode(projectId, node.id, { activeUploadTool: null })}
                node={node}
                onSubmit={(params, options) => enqueueCanvasImageTool(projectId, buildMultiAngleDerivedNode(node, params, options))}
              />
            </Suspense>
          </div>
        )}
        {node.activeUploadTool === 'lighting' && (
          <div className="absolute left-1/2 top-full z-[130] mt-3 -translate-x-1/2">
            <Suspense fallback={null}>
              <CanvasLightingModal
                isOpen
                inline
                onClose={() => updateNode(projectId, node.id, { activeUploadTool: null })}
                node={node}
                onSubmit={(params, options) => enqueueCanvasImageTool(projectId, buildLightingDerivedNode(node, params, options))}
              />
            </Suspense>
          </div>
        )}
      </>
    );
    return node.mediaUpload ? mediaUpload(image, tools) : <>{image}{tools}</>;
  }
  if (node.type === 'video') {
    const video = (
      <>
        <div className="canvas-media-surface w-full overflow-hidden rounded-2xl ring-1 ring-slate-200 dark:ring-white/10 cursor-grab active:cursor-grabbing">
          <CanvasVideoPlayer
            key={node.videoUrl}
            videoUrl={node.videoUrl || ''}
            poster={node.imageUrl}
            height={node.height}
            onLoadedMetadata={({ videoWidth, videoHeight }) => {
              if (node.videoUrl) queueCanvasMediaMeasurement(projectId, node, {
                kind: 'video', url: node.videoUrl, width: videoWidth, height: videoHeight,
              });
            }}
            onExtractFrame={(timeSec) => {
              if (!node.videoUrl) return;
              void extractVideoFrame(node.videoUrl, timeSec).then(({ dataUrl, width, height }) => {
                const w = Math.min(width || 280, 320);
                const h = Math.round(w * ((height || 280) / (width || 280)));
                useCanvasStore.getState().addNode(projectId, {
                  type: 'image',
                  title: `${node.title || '视频'}-当前帧`,
                  imageUrl: dataUrl,
                  x: node.x + node.width + 64,
                  y: node.y,
                  width: w,
                  height: h,
                  resultWidth: width,
                  resultHeight: height,
                  referenceNodeIds: [node.id],
                });
              });
            }}
          />
        </div>
      </>
    );
    return node.mediaUpload ? mediaUpload(video) : video;
  }
  if (['prompt', 'note', 'frame'].includes(node.type)) {
    return <CanvasTextNode node={node} onChange={(patch) => updateNode(projectId, node.id, patch)} />;
  }
  return null;
}

function CanvasStageImage({
  node,
  projectId,
  setPreviewMedia,
}: Pick<CanvasStageNodeProps, 'node' | 'projectId' | 'setPreviewMedia'>) {
  const { t } = useI18n();
  const [broken, setBroken] = useState(false);
  const { preview, ready } = useCanvasImagePreview(node.imageUrl);

  if (broken) {
    return (
      <div
        className="relative w-full overflow-hidden rounded-2xl shadow-sm select-none bg-slate-100 dark:bg-white/5 border border-slate-200 dark:border-white/10 flex flex-col items-center justify-center text-center px-4"
        style={{ minHeight: `${node.height || 240}px` }}
      >
        <div className="w-10 h-10 rounded-2xl bg-white dark:bg-[#1B1B1E] border border-slate-200 dark:border-white/10 flex items-center justify-center text-slate-400 dark:text-slate-500 mb-2">
          <ImageOff className="w-5 h-5" />
        </div>
        <span className="text-xs font-semibold text-slate-700 dark:text-slate-200">{t('canvasMedia.imageLoad')}</span>
        <p className="text-[11px] text-slate-500 mt-1 dark:text-slate-400">{t('canvasMedia.invalidLink')}</p>
      </div>
    );
  }

  return (
    <div
      onDoubleClick={(event) => {
        event.preventDefault();
        event.stopPropagation();
        if (node.imageUrl) setPreviewMedia({ url: node.imageUrl, type: 'image' });
      }}
      className="relative w-full overflow-hidden canvas-media-surface rounded-2xl ring-1 ring-slate-200 dark:ring-white/10 select-none group/media cursor-grab active:cursor-grabbing"
    >
      {!ready && <div style={{ height: node.height }} />}
      {ready && <img
        key={node.imageUrl}
        decoding="async"
        src={preview?.url || proxyMediaUrl(node.imageUrl) || node.imageUrl}
        alt={canvasNodeTitle(node, t) || t('canvasMedia.imageAsset')}
        className="block w-full h-auto rounded-2xl select-none pointer-events-none transition-opacity duration-300"
        draggable={false}
        onLoad={(event) => {
          setBroken(false);
          if (node.imageUrl) queueCanvasMediaMeasurement(projectId, node, {
            kind: 'image', url: node.imageUrl,
            width: preview?.width ?? event.currentTarget.naturalWidth,
            height: preview?.height ?? event.currentTarget.naturalHeight,
          });
        }}
        onError={(event) => {
          const target = event.currentTarget;
          if (!target.dataset.triedOriginal && node.imageUrl && target.src !== node.imageUrl) {
            target.dataset.triedOriginal = 'true';
            target.src = node.imageUrl;
            return;
          }
          setBroken(true);
        }}
      />}
    </div>
  );
}
