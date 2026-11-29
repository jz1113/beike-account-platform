import { renderCanvasDrawingModelControls } from "./CanvasDrawingModelControls";
import { isVideoMediaUrl } from '@client/shared/media/mediaHelper';
import { useId, useRef, useState } from 'react';
import { Clapperboard, LibraryBig, SlidersHorizontal, UserRound, X } from 'lucide-react';
import { CanvasPromptLibraryDialog } from './CanvasPromptLibraryDialog';
import { CanvasDrawingEditor, CanvasEditorExpandButton } from '../editor/CanvasNodeMenu';
import { CanvasDrawingReferenceBar } from './CanvasDrawingReferenceBar';
import { CanvasPhotographyControls } from './CanvasPhotographyControls';
import { isTextSource } from "../../model/canvasGraph";
import { PORTRAIT_TEXTURE_GROUPS } from "../../model/canvasPortraitTexture";
import { formatCanvasNodeReadableTitle } from "../../application/canvasNodeTitle";
import { CanvasPromptInput } from '../prompt/CanvasPromptInput';
import { CanvasGridSkillChip } from '../stage/CanvasImageToolSubmenus';
import { CanvasVideoPromptTools } from '../video/CanvasVideoPromptTools';
import { useCanvasDrawingPromptPanel } from "./useCanvasDrawingPromptPanel";
import type { Props } from "./useCanvasDrawingPromptPanel";
import { asRecord } from '../../model/studioNodeValues';
import { usesStudioDrawingRunner } from '../../model/studioGeneration';
import { acceptsCanvasPromptPreset } from '../../model/canvasPromptPresets';
import { photographyPrompt } from '../../model/canvasPhotography';
import './canvasGenerationComposer.css';

export function CanvasDrawingPromptPanel(props: Props) {
  const {
    editorAnchor, isVideo, t, videoMode, frameUrls, uploading, busy,
    node, fileInput, refs, referenceNames, linkedNodes, linkedTextNodes, availableCanvasMediaNodes,
    showUpstreamTextPreview, setShowUpstreamTextPreview, onUploadFiles, promptInput, onChangeConfig, onMoveMediaRef, onReorderMediaRef,
    addEdge, projectId, updateNode, showPromptLibrary, handleApplyPromptTemplate, disconnectTextReference,
    setShowPromptLibrary, isPortraitTextureMode, portraitPopoverOpen, setPortraitChipHover, setPortraitPopoverOpen, portraitChipHover, portraitTexture,
    activeGridSkill, onGenerate, models, selectedModel, config, duration, isMotionControl,
    optimizing, onCancelOptimize, connectedOptimizer, matchedVideoSkill,
    recovering, matchingOptimization, error, onOptimize,
  } = useCanvasDrawingPromptPanel(props);
  const settings = asRecord(node.studioRaw?.settings);
  const inlineVideoPrompt = settings.beikeInlineVideoPrompt === true;
  const singleWardrobe = settings.beikeWardrobeStage === 'video';
  const peRecord = props.resultOptimization ?? node.promptOptimization;
  const [showPhotography, setShowPhotography] = useState(false);
  const photographyId = useId();
  const generationComposer = useRef<HTMLDivElement>(null);
  const supportsPhotography = !isMotionControl && !settings.beikeOperation;
  const photographyExpanded = supportsPhotography && showPhotography;
  const photographyLabel = t('canvasFields.photography.toggle');
  const presetLabel = t('canvasNodes.presets.title');
  const presetTrigger = useRef<HTMLButtonElement>(null);
  const presetsSupported = acceptsCanvasPromptPreset(node, props.nodes);
  const presetDisabled = busy || Boolean(node.layerLocked);
  const closePromptLibrary = () => {
    setShowPromptLibrary(false);
    presetTrigger.current?.focus();
  };

  return (
    <CanvasDrawingEditor
      anchor={editorAnchor}
      generationComposer={generationComposer}
      data-gen-prompt-panel="true"
      aria-label={isVideo ? t('canvasNodes.drawing.videoPanel') : t('canvasNodes.drawing.imagePanel')}
      onClick={(event) => event.stopPropagation()}
      onMouseDown={(event) => event.stopPropagation()}
      onKeyDown={(event) => event.stopPropagation()}
      onWheel={(event) => event.stopPropagation()}
      className="gen-prompt-panel-enter canvas-generation-dock pointer-events-auto"
    >
      {photographyExpanded && (
        <CanvasPhotographyControls id={photographyId} config={config} disabled={presetDisabled} onChange={onChangeConfig} />
      )}
      <div ref={generationComposer} className="canvas-generation-composer">
        <CanvasDrawingReferenceBar
          compact
          isVideo={isVideo}
          videoMode={videoMode}
          frameUrls={frameUrls}
          uploading={uploading}
          disabled={busy || node.layerLocked}
          linkedMediaOnly={singleWardrobe}
          fileInputRef={fileInput}
          refs={refs}
          referenceNames={referenceNames}
          linkedNodes={linkedNodes}
          linkedTextNodes={linkedTextNodes}
          availableCanvasMediaNodes={availableCanvasMediaNodes}
          showUpstreamTextPreview={showUpstreamTextPreview}
          onToggleUpstreamTextPreview={() => setShowUpstreamTextPreview((v) => !v)}
          onOpenCharacterLibrary={() =>
            window.postMessage({ kind: 'canvas:library-open', connectToNodeId: node.id }, location.origin)
          }
          onUploadFiles={onUploadFiles}
          onInsertMediaRef={(idx) => promptInput.current?.insertReference(idx)}
          onInsertTextRef={(token) => promptInput.current?.insertToken(token)}
          onRemoveMediaRef={(url) => onChangeConfig({ references: refs.filter((item) => item !== url) })}
          onSwapFirstLast={() => onMoveMediaRef(0, 1)}
          onMoveMediaRef={onMoveMediaRef}
          onReorderMediaRef={onReorderMediaRef}
          onConnectCanvasNode={(sourceNodeId) => {
            const cand = availableCanvasMediaNodes.find((n) => n.id === sourceNodeId);
            const isTxt = cand ? isTextSource(cand) : false;
            addEdge(projectId, {
              sourceNodeId,
              sourceHandle: isTxt ? 'output-text' : 'output-image',
              targetNodeId: node.id,
              targetHandle: isTxt ? 'input-prompt' : isVideo ? undefined : 'input-ref-image',
            });
          }}
          onDisconnectTextNode={disconnectTextReference}
          leftSlot={presetsSupported &&
            <button
              ref={presetTrigger}
              type="button"
              disabled={presetDisabled}
              aria-label={presetLabel}
              title={presetLabel}
              aria-haspopup="dialog"
              aria-expanded={showPromptLibrary}
              onClick={() => setShowPromptLibrary((open) => !open)}
              className="canvas-generation-action"
            >
              <LibraryBig size={18} strokeWidth={1.75} aria-hidden="true" />
            </button>
          }
          rightSlot={
            <>
              {supportsPhotography && (
                <button
                  type="button"
                  className="canvas-generation-guidance-toggle"
                  aria-label={photographyLabel}
                  title={photographyLabel}
                  aria-expanded={photographyExpanded}
                  aria-controls={photographyExpanded ? photographyId : undefined}
                  data-photography-configured={Boolean(photographyPrompt(config)) || undefined}
                  onClick={() => setShowPhotography(open => !open)}
                >
                  <Clapperboard size={15} strokeWidth={1.65} aria-hidden="true" />
                </button>
              )}
              <CanvasEditorExpandButton />
            </>
          }
        />

        {showUpstreamTextPreview && linkedTextNodes.length > 0 && (
          <div
            data-upstream-text-preview="true"
            className="mt-2 max-h-28 overflow-y-auto rounded-xl border border-neutral-200 dark:border-white/12 bg-neutral-100/70 dark:bg-white/5 px-3 py-2 text-xs text-slate-700 dark:text-zinc-200 space-y-1.5"
          >
            {linkedTextNodes.map((textNode, idx) => (
              <div key={textNode.id} className="leading-relaxed">
                <span className="mr-1.5 inline-flex items-center rounded bg-neutral-200 px-1.5 py-0.5 text-[10px] font-semibold text-neutral-700 dark:bg-white/10 dark:text-neutral-200">
                  @文本{idx + 1} · {textNode.title || t('canvas.nodeMenu.text.label')}
                </span>
                <span className="text-slate-600 dark:text-zinc-300">
                  {textNode.content?.trim() || t('canvasNodes.drawing.emptyUpstream')}
                </span>
              </div>
            ))}
          </div>
        )}

        <CanvasPromptInput
          ref={promptInput}
          projectId={projectId}
          value={node.content || ''}
          placeholder={
            isPortraitTextureMode
              ? t('canvasNodes.drawing.portraitHint')
              : t('canvasNodes.drawing.composePlaceholder')
          }
          leadingSlot={
            isPortraitTextureMode ? (
              <div className="relative shrink-0" data-portrait-texture-root="true">
                <button
                  type="button"
                  data-portrait-texture-chip="true"
                  aria-expanded={portraitPopoverOpen}
                  onMouseEnter={() => setPortraitChipHover(true)}
                  onMouseLeave={() => setPortraitChipHover(false)}
                  onClick={(e) => {
                    e.stopPropagation();
                    setPortraitPopoverOpen((v) => !v);
                  }}
                  className="inline-flex h-7 items-center gap-1.5 rounded-lg border border-slate-200 dark:border-white/[0.14] bg-slate-100 dark:bg-white/[0.04] px-2.5 text-xs font-medium text-slate-800 dark:text-white/92 hover:bg-slate-200 dark:hover:bg-white/[0.08] transition-colors cursor-pointer select-none"
                >
                  {portraitPopoverOpen || portraitChipHover ? (
                    <span
                      role="button"
                      tabIndex={-1}
                      title={t('canvasNodes.drawing.removePortrait')}
                      onClick={(e) => {
                        e.stopPropagation();
                        setPortraitPopoverOpen(false);
                        onChangeConfig({
                          portraitTexture: {
                            ...portraitTexture,
                            isActive: false,
                          },
                        });
                      }}
                      className="flex h-4 w-4 items-center justify-center rounded-full bg-slate-300 dark:bg-white/[0.14] text-slate-700 dark:text-white/85 hover:bg-slate-400 dark:hover:bg-white/25 transition-colors"
                    >
                      <X size={10} />
                    </span>
                  ) : (
                    <span className="flex h-4 w-4 items-center justify-center rounded-full bg-neutral-700 text-white dark:bg-neutral-200 dark:text-neutral-900">
                      <UserRound size={10} />
                    </span>
                  )}
                  <span>{t('canvasNodes.drawing.portrait')}</span>
                  <SlidersHorizontal size={12} className="text-slate-400 dark:text-white/60" />
                </button>
                {portraitPopoverOpen && (
                  <div
                    data-portrait-texture-popover="true"
                    onMouseDown={(e) => e.stopPropagation()}
                    onClick={(e) => e.stopPropagation()}
                    className="absolute left-12 top-full z-[160] mt-2 w-[288px] rounded-[20px] border border-slate-200 dark:border-white/[0.12] bg-white dark:bg-[#252528]/96 p-4 text-xs text-slate-700 dark:text-zinc-200 shadow-[0_20px_50px_rgba(0,0,0,0.75)] backdrop-blur-xl select-none"
                  >
                    {PORTRAIT_TEXTURE_GROUPS.map((group) => {
                      const selectedVal = portraitTexture[group.key] || group.default;
                      return (
                        <div key={group.key} className="mb-3.5 last:mb-0">
                          <div className="mb-2 text-[13px] font-medium text-slate-500 dark:text-white/55">
                            {group.title}
                          </div>
                          <div className="grid grid-cols-3 gap-2.5">
                            {group.options.map((opt) => {
                              const active = selectedVal === opt;
                              return (
                                <button
                                  key={opt}
                                  type="button"
                                  onClick={() =>
                                    onChangeConfig({
                                      portraitTexture: {
                                        ...portraitTexture,
                                        [group.key]: opt,
                                        isActive: true,
                                      },
                                    })
                                  }
                                  className={`h-8 rounded-[10px] border px-2 text-center text-[12px] transition-colors cursor-pointer ${
                                    active
                                      ? 'border-transparent bg-slate-200 text-slate-900 dark:bg-white/[0.18] dark:text-white font-semibold'
                                      : 'border-slate-200/90 bg-transparent text-slate-600 hover:border-slate-300 hover:bg-slate-50 dark:border-white/[0.14] dark:text-white/85 dark:hover:border-white/25 dark:hover:bg-white/[0.06]'
                                  }`}
                                >
                                  {opt}
                                </button>
                              );
                            })}
                          </div>
                        </div>
                      );
                    })}
                  </div>
                )}
              </div>
            ) : activeGridSkill ? (
              <CanvasGridSkillChip
                preset={activeGridSkill}
                onSelectPreset={(nextPreset) => {
                  updateNode(projectId, node.id, {
                    title: nextPreset.label,
                    content: nextPreset.prompt,
                    specialized: {
                      ...(node.specialized || {}),
                      operation: `skill:${nextPreset.id}`,
                    },
                  });
                  onChangeConfig({ aspect: nextPreset.aspect });
                }}
                onClear={() => {
                  updateNode(projectId, node.id, {
                    title: '图片',
                    specialized: undefined,
                  });
                }}
              />
            ) : undefined
          }
          references={refs}
          referenceNodeIds={refs.map(
            (url) => linkedNodes.find((n) => n.videoUrl === url || n.imageUrl === url)?.id || '',
          )}
          referenceTitles={refs.map((url, idx) => {
            const matched = linkedNodes.find((n) => n.videoUrl === url || n.imageUrl === url);
            return matched
              ? formatCanvasNodeReadableTitle(
                  matched.title,
                  isVideoMediaUrl(url) || Boolean(matched.videoUrl) ? 'video' : 'image',
                  idx + 1,
                )
              : undefined;
          })}
          textReferences={linkedTextNodes.map((item, idx) => ({
            id: item.id,
            token: `@文本${idx + 1}`,
            title: formatCanvasNodeReadableTitle(item.title, 'text', idx + 1),
          }))}
          onRequestUpload={singleWardrobe ? undefined : () => fileInput.current?.click()}
          onChange={(content) => updateNode(projectId, node.id, { content })}
          onSubmit={onGenerate}
        />

        {renderCanvasDrawingModelControls({
          node, isVideo, t, models, selectedModel, config, onChangeConfig, videoMode,
          duration, refs, busy, isMotionControl, recovering, uploading, onGenerate,
          singleOutput: usesStudioDrawingRunner(settings) || linkedNodes.some(item => item.studioSubType === 'cover-prompt-writer'),
          promptTools: isVideo && !isMotionControl && (
            <CanvasVideoPromptTools
              model={selectedModel}
              mode={videoMode}
              disabled={presetDisabled || uploading}
              recovering={recovering}
              optimizing={optimizing}
              onCancel={onCancelOptimize}
              skillName={matchedVideoSkill?.displayName}
              onOptimize={!connectedOptimizer && !settings.beikeOperation && !settings.beikeCompilerSource &&
                (matchedVideoSkill || recovering) ? onOptimize : undefined}
              automatic={!connectedOptimizer && !inlineVideoPrompt && matchedVideoSkill ? config.optimizePrompt !== false : undefined}
              onAutomaticChange={enabled => onChangeConfig({ optimizePrompt: enabled })}
              value={peRecord}
              result={Boolean(props.resultOptimization)}
              historical={Boolean(node.videoUrl) || !matchingOptimization}
            />
          ),
        })}
      </div>

      {showPromptLibrary && presetsSupported && (
        <CanvasPromptLibraryDialog
          currentPrompt={node.content}
          disabled={presetDisabled}
          isVideo={isVideo}
          onApply={handleApplyPromptTemplate}
          onClose={closePromptLibrary}
        />
      )}

      {error && (
        <p role="status" className="mt-1.5 px-1 text-xs text-amber-600 dark:text-amber-400">
          {error}
        </p>
      )}
    </CanvasDrawingEditor>
  );
}
