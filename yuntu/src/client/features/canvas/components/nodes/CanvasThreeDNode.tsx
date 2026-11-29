import { useCanvasNodeIssue } from '../CanvasNodeIssue';
import { renderCanvasThreeDControls } from "./CanvasThreeDControls";
import { type Translator } from '@client/shared/i18n';
import { lazy, Suspense } from 'react';
import { Box, Download, Loader2, Maximize2, Plus, Tag } from 'lucide-react';
import { CanvasDrawingEditor, CanvasEditorExpandButton } from '../editor/CanvasNodeMenu';
import { proxyMediaUrl } from '@client/shared/api/apiClient';
import { useCanvasThreeDNode } from "./useCanvasThreeDNode";
export { resolveThreeDModelId, resolveThreeDMaterial } from "./useCanvasThreeDNode";
import type { ThreeDModelId, CanvasThreeDNodeProps } from "./useCanvasThreeDNode";

const CanvasThreeDViewerModal = lazy(async () => ({
  default: (await import('./CanvasThreeDViewerModal')).CanvasThreeDViewerModal,
}));

const THREE_D_AMBIENT_HALO_STYLE = {
  background:
    'radial-gradient(ellipse 75% 92% at center, rgba(255,255,255,0.09) 0%, rgba(255,255,255,0.06) 24%, rgba(255,255,255,0.028) 52%, rgba(255,255,255,0.012) 72%, rgba(255,255,255,0.004) 88%, rgba(255,255,255,0) 100%)',
} as const;

const MULTIVIEW_BADGES = ['front', 'back', 'left', 'right', 'top', 'bottom', 'frontLeft', 'frontRight'] as const;

function getModelHint(modelId: ThreeDModelId, t: Translator): string {
  switch (modelId) {
    case 'hunyuan-3d-smart-topology-fal':
      return t('canvasNodes.threeD.topologyModelHint');
    case 'hunyuan-3d-rapid-fal':
      return t('canvasNodes.threeD.rapidHint');
    case 'tripo-h3':
      return t('canvasNodes.threeD.tripoHint');
    case 'hunyuan-3d-v3.1-huya':
    case 'hunyuan-3d-v3.0-huya':
    case 'tripo-3d-v3.1-huya':
      return t('canvasNodes.threeD.huyaHint');
    default:
      return t('canvasNodes.threeD.proHint');
  }
}

export function CanvasThreeDNode(props: CanvasThreeDNodeProps) {
  const {
    editorAnchor, node, cardHeight, hasContent, selected, setViewerOpen, t,
    setEditingLabel, editingLabel, labelDraft, setLabelDraft, onChange, pointerDownPosRef, ModelPreview,
    state, busy, viewerOpen, handleCaptureToCanvas, handleImportToDirector, showPromptPanel, panelRef,
    fileInputRef, handleUploadReferenceImage, isTopology, locked, uploadingRef, imageSources, modelSources,
    textFromSources, error, setOpenPopover, activeMenuItem, openPopover, modelId, patchState,
    isHunyuanFalFamily, activeMaterialOption, material, onPoll, disabled, onStart,
  } = useCanvasThreeDNode(props);
  useCanvasNodeIssue(error);

  return (
    <div
      ref={editorAnchor}
      role="region" aria-label={node.title || '3D'}
      className="pointer-events-auto relative w-full select-none"
      style={{ height: cardHeight }}
    >
      {/* 顶部选中悬浮工具栏：预览 | 标签 | 下载 */}
      {hasContent && selected && (
        <div
          data-three-d-node-toolbar=""
          data-tapnow-float-toolbar=""
          onMouseDown={(e) => e.stopPropagation()}
          onClick={(e) => e.stopPropagation()}
          className="pointer-events-auto absolute -top-16 left-1/2 z-30 flex -translate-x-1/2 items-center gap-0.5 rounded-full border border-white/10 bg-[#1a1a1a]/95 px-2 py-1 text-xs text-white/90 shadow-2xl backdrop-blur-md whitespace-nowrap"
        >
          <button
            type="button"
            onClick={() => setViewerOpen(true)}
            className="inline-flex items-center gap-1 rounded-full px-2.5 py-1 text-white/85 transition hover:bg-white/10 hover:text-white cursor-pointer"
          >
            <Maximize2 size={13} />
            <span>{t('canvasNodes.threeD.preview')}</span>
          </button>
          <button
            type="button"
            onClick={() => setEditingLabel((v) => !v)}
            className="inline-flex items-center gap-1 rounded-full px-2.5 py-1 text-white/85 transition hover:bg-white/10 hover:text-white cursor-pointer"
          >
            <Tag size={13} />
            <span>{t('canvasNodes.threeD.tags')}</span>
          </button>
          {node.modelUrl ? (
            <a
              href={node.modelUrl}
              target="_blank"
              rel="noreferrer"
              download
              className="inline-flex items-center gap-1 rounded-full px-2.5 py-1 text-white/85 transition hover:bg-white/10 hover:text-white cursor-pointer"
            >
              <Download size={13} />
              <span>{t('canvasNodes.threeD.downloadGlb')}</span>
            </a>
          ) : (
            <a
              href={node.imageUrl}
              target="_blank"
              rel="noreferrer"
              download
              className="inline-flex items-center gap-1 rounded-full px-2.5 py-1 text-white/85 transition hover:bg-white/10 hover:text-white cursor-pointer"
            >
              <Download size={13} />
              <span>{t('canvasNodes.threeD.download')}</span>
            </a>
          )}
        </div>
      )}

      <div className="absolute -top-6 left-0.5 z-20 flex items-center gap-1.5 text-xs text-zinc-400">
        <Box size={14} className="shrink-0 text-zinc-400" />
        {editingLabel ? (
          <input
            type="text"
            aria-label={t('canvasNodes.threeD.editName')}
            value={labelDraft}
            autoFocus
            onMouseDown={(e) => e.stopPropagation()}
            onClick={(e) => e.stopPropagation()}
            onChange={(e) => setLabelDraft(e.target.value)}
            onBlur={() => {
              if (labelDraft.trim() && labelDraft.trim() !== (node.title || '3D')) onChange({ title: labelDraft.trim(), defaultTitleKind: null });
              setEditingLabel(false);
            }}
            onKeyDown={(e) => {
              if (e.key === 'Enter') {
                if (labelDraft.trim() && labelDraft.trim() !== (node.title || '3D')) onChange({ title: labelDraft.trim(), defaultTitleKind: null });
                setEditingLabel(false);
              } else if (e.key === 'Escape') {
                setLabelDraft(node.title || '3D');
                setEditingLabel(false);
              }
            }}
            className="w-28 rounded border border-white/25 bg-[#1b1b1e] px-1.5 py-0.5 text-xs text-white outline-none"
          />
        ) : (
          <span className="pointer-events-none font-medium text-zinc-300">{node.title || '3D'}</span>
        )}
      </div>

      <div
        data-testid="drawing-preview"
        style={{ height: cardHeight }}
        onPointerDown={(event) => {
          pointerDownPosRef.current = { x: event.clientX, y: event.clientY };
        }}
        onClick={(event) => {
          if (!hasContent) return;
          const start = pointerDownPosRef.current;
          pointerDownPosRef.current = null;
          if (start && Math.hypot(event.clientX - start.x, event.clientY - start.y) > 5) return;
          if ((event.target as HTMLElement).closest('a,button,input')) return;
          setViewerOpen(true);
        }}
        className={`pointer-events-auto relative flex w-full flex-col items-center justify-center overflow-hidden rounded-2xl border border-white/[0.14] text-zinc-400 shadow-[0_8px_28px_rgba(0,0,0,0.45)] transition-colors ${
          hasContent ? 'bg-[#0D0D0D] cursor-pointer' : 'bg-[#1f1f1f] cursor-grab active:cursor-grabbing'
        }`}
      >
        {hasContent && (
          <div
            aria-hidden="true"
            data-testid="three-d-node-ambient-halo"
            style={THREE_D_AMBIENT_HALO_STYLE}
            className="pointer-events-none absolute inset-0"
          />
        )}

        {node.imageUrl ? (
          <div className="relative z-[1] flex h-full w-full items-center justify-center">
            <img
              alt={t('canvasNodes.threeD.generatePreview')}
              src={proxyMediaUrl(node.imageUrl) || node.imageUrl}
              draggable={false}
              className="h-full w-full object-contain p-[10%] drop-shadow-[0_16px_26px_rgba(0,0,0,0.34)] pointer-events-none select-none"
            />
          </div>
        ) : node.modelUrl ? (
          <div className="relative z-[1] h-full w-full">
            <ModelPreview url={node.modelUrl} className="h-full w-full rounded-none bg-transparent" />
            <div
              className="absolute right-2.5 top-2.5 z-20 flex items-center gap-1.5"
              onMouseDown={(e) => e.stopPropagation()}
              onClick={(e) => e.stopPropagation()}
            >
              <button
                type="button"
                onClick={() => setViewerOpen(true)}
                className="inline-flex items-center gap-1 rounded-lg border border-white/15 bg-black/65 px-2.5 py-1 text-[11px] font-medium text-white/90 backdrop-blur-md hover:bg-black/85 cursor-pointer"
              >
                <Maximize2 size={12} />
                {t('canvasNodes.threeD.fullscreen')}
              </button>
              <a
                href={node.modelUrl}
                target="_blank"
                rel="noreferrer"
                className="inline-flex items-center gap-1 rounded-lg border border-white/15 bg-black/65 px-2.5 py-1 text-[11px] font-medium text-white/90 backdrop-blur-md hover:bg-black/85"
              >
                <Download size={12} />
                {t('canvasNodes.threeD.downloadGlb')}
              </a>
              {state.outputs
                ?.filter((output) => output.url !== node.modelUrl)
                .map((output, index) => (
                  <a
                    key={index}
                    href={output.url}
                    target="_blank"
                    rel="noreferrer"
                    className="inline-flex items-center rounded-lg border border-white/15 bg-black/65 px-2 py-1 text-[11px] text-white/80 backdrop-blur-md hover:bg-black/85"
                  >
                    {output.extension ? output.extension.toUpperCase() : t('canvasNodes.threeD.output', { index: index + 1 })}
                  </a>
                ))}
            </div>
          </div>
        ) : state.taskStatus === 'pending' || busy ? (
          <div className="pointer-events-none flex flex-col items-center gap-2.5 text-xs text-zinc-300">
            <Loader2 size={26} className="animate-spin text-white/80" />
            <span>{t('canvasNodes.threeD.generating')}</span>
          </div>
        ) : (
          <div className="pointer-events-none flex flex-col items-center justify-center text-zinc-500">
            <Box size={40} strokeWidth={1.6} className="text-zinc-500/85" />
          </div>
        )}
      </div>

      {/* 全屏 3D 模型检视器（取景器 + 光源调节 + 导入 3D 导演台） */}
      {viewerOpen && <Suspense fallback={null}>
        <CanvasThreeDViewerModal
          node={node}
          onClose={() => setViewerOpen(false)}
          onCaptureToCanvas={handleCaptureToCanvas}
          onImportToDirector={handleImportToDirector}
        />
      </Suspense>}

      {/* 悬浮 3D 提示词与 Fal 模型参数面板 */}
      {showPromptPanel && (
        <CanvasDrawingEditor
          anchor={editorAnchor}
          panelRef={panelRef}
          preferredWidth={680}
          data-gen-prompt-panel="true"
          data-three-d-prompt-panel="true"
          aria-label={t('canvasNodes.threeD.prompt')}
          onMouseDown={(e) => e.stopPropagation()}
          onClick={(e) => e.stopPropagation()}
          className="pointer-events-auto rounded-[22px] border border-white/[0.08] bg-[#1b1b1e]/98 px-5 pt-4 pb-3.5 text-zinc-100 shadow-[0_20px_50px_rgba(0,0,0,0.75)] backdrop-blur-xl"
        >
          {/* 顶部参考图 / 上游 3D 模型栏 */}
          <div className="mb-2.5 flex flex-wrap items-center gap-2">
            <input
              ref={fileInputRef}
              type="file"
              accept="image/png,image/jpeg,image/webp"
              className="hidden"
              onChange={(event) => {
                void handleUploadReferenceImage(event.target.files?.[0]);
                event.target.value = '';
              }}
            />
            {!isTopology && (
              <button
                type="button"
                disabled={locked || uploadingRef}
                title={t('canvasNodes.threeD.uploadReference')}
                aria-label={t('canvasNodes.threeD.addReference')}
                onClick={() => fileInputRef.current?.click()}
                className="flex h-11 w-11 shrink-0 items-center justify-center rounded-[12px] border border-white/[0.08] bg-[#2a2a2e] text-zinc-300 transition-colors hover:border-white/20 hover:bg-[#333338] hover:text-white disabled:opacity-40 cursor-pointer"
              >
                {uploadingRef ? <Loader2 size={16} className="animate-spin" /> : <Plus size={17} />}
              </button>
            )}
            {imageSources.map((srcNode, idx) => (
              <div
                key={srcNode.id}
                className="relative h-11 w-11 shrink-0 overflow-hidden rounded-[12px] border border-white/15 bg-zinc-800"
                title={`${MULTIVIEW_BADGES[idx] ? t(`canvasNodes.threeD.${MULTIVIEW_BADGES[idx]}`) : t('canvasNodes.threeD.referenceNumber', { index: idx + 1 })}: ${srcNode.title || t('canvasNodes.threeD.referenceImage')}`}
              >
                <img
                  src={proxyMediaUrl(srcNode.imageUrl) || srcNode.imageUrl}
                  alt={srcNode.title || t('canvasNodes.threeD.referenceImage')}
                  draggable={false}
                  className="h-full w-full object-cover"
                />
                <span className="absolute inset-x-0 bottom-0 bg-black/65 text-center text-[8px] leading-tight text-white/90">
                  {MULTIVIEW_BADGES[idx] ? t(`canvasNodes.threeD.${MULTIVIEW_BADGES[idx]}`) : `#${idx + 1}`}
                </span>
              </div>
            ))}
            {isTopology && (
              <span className="text-xs text-zinc-400">
                {modelSources.length > 0
                  ? t('canvasNodes.threeD.linked3d', { name: modelSources[0].title || t('canvasNodes.threeD.glbModel') })
                  : t('canvasNodes.threeD.topologyReference')}
              </span>
            )}
            <CanvasEditorExpandButton />
          </div>

          {/* 中部提示词输入区 */}
          <textarea
            data-canvas-editor-body=""
            aria-label={t('canvasNodes.threeD.prompt')}
            value={node.textPrompt || ''}
            maxLength={1024}
            disabled={locked || isTopology}
            placeholder={
              isTopology
                ? t('canvasNodes.threeD.topologyHint')
                : textFromSources || t('canvasNodes.threeD.enterPrompt')
            }
            onChange={(event) => onChange({ textPrompt: event.target.value })}
            onWheel={(event) => event.stopPropagation()}
            className="min-h-[78px] w-full resize-none bg-transparent text-[14.5px] leading-relaxed text-zinc-100 placeholder:text-zinc-500 outline-none disabled:opacity-50"
          />

          {/* 底部控制栏：模型选择 | Pro/Rapid | 几何/纹理/PBR | ...  右侧 ↑ */}
          {renderCanvasThreeDControls({
            locked, t, setOpenPopover, activeMenuItem, openPopover, modelId, patchState,
            isHunyuanFalFamily, isTopology, activeMaterialOption, material, state, onPoll, disabled,
            onStart, getModelHint,
          })}
        </CanvasDrawingEditor>
      )}
    </div>
  );
}
