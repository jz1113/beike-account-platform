import { canvasNodeTitle } from "../../application/canvasNodeTitle";
import { isRetiredModel } from '@shared/domain/model-registry/modelRegistry';
import { computePromptDiff, PROMPT_SKILL_CATALOG } from '../../model/promptSkillCatalog';
import { useMemo } from 'react';
import {
  ArrowRight, ArrowUp, BookOpen, Check, ChevronDown, Columns2, Copy,
  FileDiff, FileText, Loader2, RotateCcw, Sparkles,
} from 'lucide-react';
import { AssistantSkillCardIcon, AssistantSkillIcon } from '@client/shared/icons/assistant/AssistantIcons';
import { PromptBarReasoningPill } from '@client/shared/prompt-bar/controls/PromptBarReasoningPill';
import { resolveVideoPromptSkill, videoPromptSkill } from '@shared/domain/assistant/skills/videoPromptSkills';
import { buildQuickCanvasNode } from "../../application/canvasQuickNode";
import { useCanvasStore } from '../../store/useCanvasStore';
import { CanvasDrawingEditor, CanvasEditorExpandButton } from '../editor/CanvasNodeMenu';
import { CanvasPromptInput } from '../prompt/CanvasPromptInput';
import { CanvasDrawingReferenceBar } from './CanvasDrawingReferenceBar';
import { CanvasModelPicker } from '../tools/CanvasModelControls';
import { CanvasUnifiedVideoControls } from '../video/CanvasVideoPlayer';
import { VideoPromptSkillDetails } from '../video/StudioStoryboardDialog';
import { useCanvasPromptSkill } from "./useCanvasPromptSkill";
import type { Props } from "./useCanvasPromptSkill";

export function CanvasPromptSkillNode(props: Props) {
  const {
    node, onChange, finalPrompt, mediaSources, downstreamVideoNodes, projectId, activeSkillItem, compilerRoute, compilerSkills, scriptCompiler, skillLabel,
    videoResolution, videoAspect, videoDuration, videoMode, videoAudio, hasOptimized, beforePrompt,
    skillMenuOpen, t, updateSkillConfig, setSkillMenuOpen, anchor, setEditingCard, selected,
    editingCard, setCompareTab, compareTab, setCopied, copied, busy, resolvedSkill,
    sources, optimizedPrompt, uploadingReferences, fileInputRef, mediaReferenceUrls, mediaSlots, textSources,
    availableCanvasNodes, handleUploadFiles, promptInputRef, handleRemoveMediaByUrl, handleReorderMediaSource, removeSource, setGuideOpen,
    guideOpen, mediaReferenceTitles, mediaReferenceVideoFlags, mixedReferenceOrder, textReferenceOptions, canvasCandidates, upstreamText,
    handleRunSkillOptimize, modelOptions, llmModel, matchedLlm, skillMenuRef,
  } = useCanvasPromptSkill(props);

  const handleFinalPromptEdit = (nextFinal: string) => {
    if (node.promptOptimization) {
      onChange({
        content: nextFinal,
        promptOptimization: { ...node.promptOptimization, draft: nextFinal, submitted: nextFinal },
      });
    } else {
      onChange({ content: nextFinal });
    }
  };

  const selectTargetNode = (targetId: string) => {
    useCanvasStore.getState().selectNode(targetId);
    window.dispatchEvent(new CustomEvent('canvas:select-node', { detail: { nodeId: targetId } }));
  };

  const handleSendToVideoNode = () => {
    const state = useCanvasStore.getState();
    const promptToSend = finalPrompt.trim();
    const mediaIds = mediaSources.map((s) => s.id);
    const mediaUrls = mediaSources.map((s) => s.videoUrl || s.imageUrl).filter(Boolean) as string[];

    if (downstreamVideoNodes.length > 0) {
      for (const vidNode of downstreamVideoNodes) {
        const mergedRefIds = [...new Set([...(vidNode.referenceNodeIds || []), node.id, ...mediaIds])];
        state.updateNode(projectId, vidNode.id, {
          referenceNodeIds: mergedRefIds,
          drawing: {
            ...(vidNode.drawing || { model: activeSkillItem.id, quality: videoResolution, aspect: videoAspect, count: 1, references: [] }),
            model: vidNode.drawing?.model || activeSkillItem.id,
            aspect: videoAspect, duration: videoDuration, quality: videoResolution,
            refMode: videoMode, audio: videoAudio, optimizePrompt: false,
            references: [...new Set([...(vidNode.drawing?.references || []), ...mediaUrls])],
          },
        });
      }
      selectTargetNode(downstreamVideoNodes[0].id);
      return;
    }

    const newVideoNode = buildQuickCanvasNode(
      'video-generation',
      { x: node.x + node.width + 290, y: node.y + Math.round(node.height / 2) },
      { referenceNodeIds: [node.id, ...mediaIds] },
    );
    newVideoNode.drawing = {
      model: activeSkillItem.id, quality: videoResolution, aspect: videoAspect,
      count: 1, duration: videoDuration, refMode: videoMode, audio: videoAudio,
      optimizePrompt: false, references: mediaUrls,
    };
    if (promptToSend && !node.content?.trim()) onChange({ content: promptToSend });
    state.addNode(projectId, newVideoNode);
    state.addEdge(projectId, { sourceNodeId: node.id, targetNodeId: newVideoNode.id });
    for (const mediaId of mediaIds) state.addEdge(projectId, { sourceNodeId: mediaId, targetNodeId: newVideoNode.id });
    selectTargetNode(newVideoNode.id);
  };

  const diffTokens = useMemo(
    () => (hasOptimized ? computePromptDiff(beforePrompt, finalPrompt) : []),
    [hasOptimized, beforePrompt, finalPrompt],
  );
  const deltaChars = finalPrompt.length - beforePrompt.length;
  const hasAnyPrompt = Boolean(beforePrompt.trim() || finalPrompt.trim());

  const skillDropdownList = skillMenuOpen && (
    <div
      role="listbox"
      aria-label={t('canvasNodes.optimizer.skillsList')}
      className="w-72 max-h-72 overflow-y-auto rounded-2xl border border-zinc-200 dark:border-white/10 bg-white dark:bg-[#1B1B1E] p-1.5 shadow-[0_20px_50px_rgba(0,0,0,0.65)]"
    >
      <div className="px-2.5 py-1 text-[10px] font-medium text-zinc-400">{t('canvasNodes.optimizer.switchSkill')}</div>
      {(scriptCompiler
        ? compilerSkills.map(route => ({ id: route.id, modelId: route.modelId, defaultMode: 'omni' as const, label: route.label, tag: '', skillId: '' }))
        : PROMPT_SKILL_CATALOG.filter(item => !isRetiredModel(item.modelId)).map(item => ({ ...item, label: t(item.labelKey), tag: t(item.tagKey) }))).map((item) => {
        const isCurrent = item.id === (scriptCompiler ? compilerRoute?.id : activeSkillItem.id);
        const itemSkill = videoPromptSkill(item.modelId, item.defaultMode) || resolveVideoPromptSkill(item.skillId, item.modelId, item.defaultMode);
        if (!itemSkill) return null;
        return (
          <button
            key={item.id}
            type="button"
            role="option"
            aria-selected={isCurrent}
            onClick={() => {
              updateSkillConfig({ model: item.id, refMode: item.defaultMode });
              setSkillMenuOpen(false);
            }}
            className={`flex w-full items-center gap-2 rounded-xl px-2.5 py-1.5 text-left text-xs transition-colors cursor-pointer ${
              isCurrent
                ? 'bg-black/[0.06] dark:bg-white/[0.12] text-zinc-900 dark:text-white font-medium'
                : 'text-zinc-700 hover:bg-zinc-100 dark:text-zinc-300 dark:hover:bg-white/[0.06]'
            }`}
          >
            <AssistantSkillCardIcon skill={itemSkill} className="!h-4 !w-4 !rounded !p-0 shrink-0" />
            <span className="flex-1 truncate">{item.label}</span>
            {item.tag && <span className="rounded bg-black/5 dark:bg-white/[0.08] px-1.5 py-0.5 text-[10px] text-zinc-500 dark:text-zinc-400">{item.tag}</span>}
            {isCurrent && <Check size={12} className="shrink-0 text-emerald-400" />}
          </button>
        );
      })}
    </div>
  );

  return (
    <div
      ref={anchor}
      data-testid="drawing-preview"
      data-prompt-skill-node="true"
      style={{ height: node.height || 260 }}
      onDoubleClick={() => { if (!node.layerLocked) setEditingCard(true); }}
      className={`relative flex w-full flex-col rounded-[18px] border ${selected ? 'border-zinc-400 dark:border-white/45' : 'border-zinc-200 dark:border-white/[0.08]'} bg-white dark:bg-[#1f1f1f] text-zinc-800 dark:text-zinc-100 select-none ${editingCard ? 'cursor-text' : 'cursor-grab active:cursor-grabbing'}`}
    >
      {/* 节点上方极简标题（与文本、图片、视频节点完全一致） */}
      <div className="pointer-events-none absolute -top-6 left-0 right-0 z-20 flex items-center gap-1.5 px-0.5 text-xs font-medium text-zinc-600 dark:text-[rgba(245,245,245,0.6)] select-none">
        <AssistantSkillIcon size={14} className="shrink-0 text-zinc-400" />
        <span className="truncate">{canvasNodeTitle(node, t) || t('canvas.nodeMenu.promptSkills')}</span>
      </div>

      {/* 选中时上方悬浮胶囊工具栏（与文本、图片、视频节点顶部胶囊工具栏完全统一） */}
      {selected && (
        <div
          role="toolbar" aria-label={t('canvasNodes.optimizer.toolbar')} data-tapnow-float-toolbar=""
          className="canvas-node-toolbar pointer-events-auto absolute left-1/2 bottom-full z-[120] mb-9 inline-flex h-11 -translate-x-1/2 items-center gap-1 rounded-full border border-zinc-200 dark:border-white/10 bg-[#f6f6f6] dark:bg-[#262626]/90 px-2 py-1 whitespace-nowrap shadow-[0_8px_24px_rgba(15,23,42,0.12)] dark:shadow-[0_12px_32px_rgba(0,0,0,0.55)] backdrop-blur-md select-none"
          onMouseDown={(e) => { e.preventDefault(); e.stopPropagation(); }} onPointerDown={(e) => e.stopPropagation()} onClick={(e) => e.stopPropagation()}
        >
          <div className="inline-flex items-center gap-0.5 rounded-full bg-black/[0.05] dark:bg-white/[0.06] p-0.5">
            {([
              { id: 'diff', label: 'canvasNodes.optimizer.compare', Icon: FileDiff },
              { id: 'split', label: 'canvasNodes.optimizer.columns', Icon: Columns2 },
              { id: 'final', label: 'canvasNodes.optimizer.final', Icon: FileText },
            ] as const).map(({ id, label, Icon }) => (
              <button
                key={id} type="button" onClick={() => setCompareTab(id)}
                className={`inline-flex h-7 items-center gap-1 rounded-full px-2.5 text-xs font-medium transition-colors cursor-pointer ${compareTab === id ? 'bg-white dark:bg-white/[0.16] text-zinc-900 dark:text-white shadow-2xs' : 'text-zinc-500 hover:text-zinc-800 dark:text-zinc-400 dark:hover:text-zinc-200'}`}
              >
                <Icon size={11} /><span>{t(label)}</span>
              </button>
            ))}
          </div>

          <span className="mx-1 h-4 w-px shrink-0 bg-black/10 dark:bg-white/10" />

          <button
            type="button" disabled={!finalPrompt} title={t('canvasNodes.optimizer.copyFinal')} aria-label={t('canvasNodes.optimizer.copyFinal')}
            onClick={() => { if (!finalPrompt) return; void navigator.clipboard?.writeText(finalPrompt); setCopied(true); setTimeout(() => setCopied(false), 1800); }}
            className="inline-flex h-8 w-8 items-center justify-center rounded-full text-zinc-500 hover:bg-black/5 hover:text-zinc-800 dark:text-zinc-300 dark:hover:bg-white/[0.08] dark:hover:text-white disabled:opacity-35 transition-colors cursor-pointer"
          >
            {copied ? <Check size={14} className="text-emerald-400" /> : <Copy size={14} />}
          </button>

          <button
            type="button" onClick={(e) => { e.stopPropagation(); handleSendToVideoNode(); }}
            title={downstreamVideoNodes.length > 0 ? t('canvasNodes.optimizer.syncVideo') : t('canvasNodes.optimizer.createVideo')}
            className="inline-flex h-8 items-center gap-1 rounded-full bg-zinc-900/90 hover:bg-zinc-900 dark:bg-white/[0.12] dark:hover:bg-white/[0.2] px-3 text-xs font-medium text-white transition-colors cursor-pointer"
          >
            <span>{downstreamVideoNodes.length > 0 ? t('canvasNodes.optimizer.videoLinked') : t('canvasNodes.optimizer.sendVideo')}</span><ArrowRight size={12} />
          </button>
        </div>
      )}

      {/* 节点画布卡片主体（单击拖拽移动节点，双击进入文本微调） */}
      {busy ? (
        <div className="pointer-events-none flex flex-1 flex-col items-center justify-center gap-2.5 p-4 text-xs text-zinc-400">
          <Loader2 size={24} className="animate-spin text-zinc-300" />
          <span>{t('canvasNodes.optimizer.optimizing', { skill: skillLabel })}</span>
        </div>
      ) : !hasAnyPrompt ? (
        <div className="pointer-events-none relative flex flex-1 flex-col justify-between px-4 py-3.5">
          <span className="text-sm text-slate-400 dark:text-zinc-500">{t('canvasNodes.optimizer.connectSource')}</span>
          <div className="flex flex-1 items-center justify-center">
            <AssistantSkillIcon size={32} strokeWidth={1.6} className="text-zinc-300 dark:text-white/[0.14]" />
          </div>
          <div className="flex items-center justify-between text-[11px] text-zinc-400 dark:text-zinc-500">
            <span className="inline-flex items-center gap-1.5 truncate">
              <AssistantSkillCardIcon skill={resolvedSkill} className="!h-3.5 !w-3.5 !rounded !p-0 shrink-0 opacity-80" />
              <span className="truncate">{skillLabel}</span>
            </span>
            <span className="shrink-0">{sources.length > 0 ? t('canvasNodes.optimizer.linkedCount', { count: sources.length }) : `${videoAspect} · ${videoDuration}s`}</span>
          </div>
        </div>
      ) : (
        <div className="flex flex-1 min-h-0 flex-col justify-between px-4 py-3.5">
          <div className="flex-1 min-h-0 overflow-y-auto pr-0.5">
            {compareTab === 'diff' ? (
              hasOptimized ? (
                <div className="space-y-2.5">
                  {beforePrompt && (
                    <div className="rounded-xl bg-zinc-100/80 dark:bg-white/[0.04] px-2.5 py-2 text-xs leading-relaxed text-zinc-500 dark:text-zinc-400">
                      <span className="mr-1.5 inline-block rounded bg-black/[0.06] dark:bg-white/[0.08] px-1.5 py-0.5 text-[10px] font-medium text-zinc-500 dark:text-zinc-400">{t('canvasNodes.optimizer.before')}</span>
                      <span className="whitespace-pre-wrap break-words">{beforePrompt}</span>
                    </div>
                  )}
                  <div className="whitespace-pre-wrap break-words text-sm leading-6 text-zinc-800 dark:text-zinc-100">
                    <span className="mr-1.5 inline-block rounded bg-emerald-500/15 px-1.5 py-0.5 text-[10px] font-medium text-emerald-600 dark:text-emerald-300">{t('canvasNodes.optimizer.after')}</span>
                    {diffTokens.map((tok, idx) =>
                      tok.type === 'added' ? <mark key={idx} className="rounded bg-emerald-500/18 px-0.5 text-emerald-700 dark:text-emerald-300 font-normal">{tok.text}</mark>
                      : tok.type === 'removed' ? <del key={idx} className="px-0.5 text-zinc-400 dark:text-zinc-500 line-through">{tok.text}</del>
                      : <span key={idx}>{tok.text}</span>
                    )}
                  </div>
                </div>
              ) : (
                <p className="whitespace-pre-wrap break-words text-sm leading-6 text-zinc-800 dark:text-zinc-100">{beforePrompt || finalPrompt}</p>
              )
            ) : compareTab === 'split' ? (
              <div className="grid h-full min-h-0 grid-cols-2 gap-2.5 divide-x divide-black/[0.06] dark:divide-white/[0.06]">
                <div className="flex h-full min-h-0 flex-col overflow-y-auto pr-1">
                  <span className="mb-1 text-[10px] font-medium text-zinc-400">{t('canvasNodes.optimizer.original')}</span>
                  <div className="whitespace-pre-wrap break-words text-xs leading-5 text-zinc-500 dark:text-zinc-400">{beforePrompt || t('canvasNodes.optimizer.noOriginal')}</div>
                </div>
                <div className="flex h-full min-h-0 flex-col pl-2.5">
                  <span className="mb-1 text-[10px] font-medium text-emerald-400">{t('canvasNodes.optimizer.optimized')}{editingCard ? t('canvasNodes.optimizer.editing') : t('canvasNodes.optimizer.doubleClickHint')}</span>
                  {editingCard ? (
                    <textarea autoFocus aria-label={t('canvasNodes.optimizer.editFinal')} value={finalPrompt} readOnly={node.layerLocked} onBlur={() => setEditingCard(false)} onMouseDown={(e) => e.stopPropagation()} onKeyDown={(e) => { e.stopPropagation(); if (e.key === 'Escape') setEditingCard(false); }} onChange={(e) => handleFinalPromptEdit(e.target.value)} placeholder={t('canvasNodes.optimizer.optimizedPlaceholder')} className="flex-1 w-full resize-none bg-transparent text-xs leading-5 text-zinc-800 dark:text-zinc-100 outline-none" />
                  ) : (
                    <div className="flex-1 overflow-y-auto whitespace-pre-wrap break-words text-xs leading-5 text-zinc-800 dark:text-zinc-100">{finalPrompt || t('canvasNodes.optimizer.editPlaceholder')}</div>
                  )}
                </div>
              </div>
            ) : (
              <div className="flex h-full min-h-0 flex-col">
                <div className="mb-1 flex items-center justify-between text-[10px] text-zinc-400">
                  <span>{t('canvasNodes.optimizer.finalSummary', { count: finalPrompt.length, action: t(editingCard ? 'canvasNodes.optimizer.finishEdit' : 'canvasNodes.optimizer.doubleClick') })}</span>
                  <div className="flex items-center gap-1">
                    {hasOptimized && beforePrompt && <button type="button" onMouseDown={(e) => e.stopPropagation()} onClick={() => handleFinalPromptEdit(beforePrompt)} className="inline-flex items-center gap-0.5 rounded px-1.5 py-0.5 text-[10px] text-zinc-400 hover:bg-black/5 dark:hover:bg-white/[0.08] dark:hover:text-white cursor-pointer"><RotateCcw size={10} /><span>{t('canvasNodes.optimizer.restoreOriginal')}</span></button>}
                    {hasOptimized && optimizedPrompt && finalPrompt !== optimizedPrompt && <button type="button" onMouseDown={(e) => e.stopPropagation()} onClick={() => handleFinalPromptEdit(optimizedPrompt)} className="inline-flex items-center gap-0.5 rounded px-1.5 py-0.5 text-[10px] text-zinc-400 hover:bg-black/5 dark:hover:bg-white/[0.08] dark:hover:text-white cursor-pointer"><Sparkles size={10} /><span>{t('canvasNodes.optimizer.restoreOptimized')}</span></button>}
                  </div>
                </div>
                {editingCard ? (
                  <textarea autoFocus aria-label={t('canvasNodes.optimizer.output')} value={finalPrompt} readOnly={node.layerLocked} onBlur={() => setEditingCard(false)} onMouseDown={(e) => e.stopPropagation()} onKeyDown={(e) => { e.stopPropagation(); if (e.key === 'Escape') setEditingCard(false); }} onChange={(e) => handleFinalPromptEdit(e.target.value)} placeholder={t('canvasNodes.optimizer.outputPlaceholder')} className="flex-1 w-full resize-none bg-transparent text-sm leading-6 text-zinc-800 dark:text-zinc-100 outline-none" />
                ) : (
                  <div className="flex-1 overflow-y-auto whitespace-pre-wrap break-words text-sm leading-6 text-zinc-800 dark:text-zinc-100">{finalPrompt || t('canvasNodes.optimizer.doubleClickFinal')}</div>
                )}
              </div>
            )}
          </div>

          <div className="pointer-events-none mt-2 flex items-center justify-between pt-1.5 text-[11px] text-zinc-400 dark:text-zinc-500">
            <span className="inline-flex items-center gap-1.5 truncate">
              <AssistantSkillCardIcon skill={resolvedSkill} className="!h-3.5 !w-3.5 !rounded !p-0 shrink-0 opacity-80" />
              <span className="truncate">{skillLabel}</span>
            </span>
            {hasOptimized ? <span className="shrink-0 text-emerald-500 dark:text-emerald-400">{t('canvasNodes.optimizer.delta', { count: deltaChars >= 0 ? `+${deltaChars}` : deltaChars })}</span> : <span className="shrink-0">{t('canvasNodes.optimizer.runHint')}</span>}
          </div>
        </div>
      )}

      {/* 选中时下方悬浮编辑面板（通过 CanvasDrawingEditor Portal 挂载到视口，不阻挡节点拖拽与画布缩放） */}
      {selected && (
        <CanvasDrawingEditor
          anchor={anchor}
          aria-label={t('canvasNodes.optimizer.inputLabel')}
          className="pointer-events-auto rounded-[22px] border border-slate-200/90 dark:border-white/[0.08] bg-white/98 dark:bg-[#1b1b1e]/98 px-5 pt-4 pb-3.5 shadow-[0_18px_48px_rgba(15,23,42,0.14)] dark:shadow-[0_20px_50px_rgba(0,0,0,0.75)] text-slate-700 dark:text-zinc-100 backdrop-blur-xl"
          onMouseDown={(e) => e.stopPropagation()}
          onClick={(e) => e.stopPropagation()}
          onKeyDown={(e) => e.stopPropagation()}
          onWheel={(e) => e.stopPropagation()}
        >
          {/* 统一顶部参考栏与快捷功能胶囊（上传 / 画布参考 / 角色库 / 特效 / 运镜 / 写法指南 + 圆形序号缩略图拖拽重排） */}
          <CanvasDrawingReferenceBar
            isVideo={true}
            videoMode={videoMode}
            uploading={uploadingReferences}
            disabled={busy || node.layerLocked}
            fileInputRef={fileInputRef}
            refs={mediaReferenceUrls}
            referenceNames={mediaSlots.map((s) => s.name)}
            linkedNodes={mediaSources}
            linkedTextNodes={textSources}
            availableCanvasMediaNodes={availableCanvasNodes}
            onUploadFiles={(files) => { void handleUploadFiles(files); }}
            onConnectCanvasNode={(sourceNodeId) => {
              useCanvasStore.getState().addEdge(projectId, { sourceNodeId, targetNodeId: node.id });
            }}
            onOpenCharacterLibrary={() =>
              window.postMessage({ kind: 'canvas:library-open', connectToNodeId: node.id }, location.origin)
            }
            onInsertMediaRef={(idx) => promptInputRef.current?.insertReference(idx)}
            onInsertTextRef={(token) => promptInputRef.current?.insertToken(token)}
            onRemoveMediaRef={handleRemoveMediaByUrl}
            onSwapFirstLast={() => handleReorderMediaSource(0, 1)}
            onMoveMediaRef={(idx, dir) => handleReorderMediaSource(idx, idx + dir)}
            onReorderMediaRef={handleReorderMediaSource}
            onDisconnectTextNode={(id) => removeSource(id)}
            rightSlot={
              <>
                {resolvedSkill && (
                  <button
                    type="button"
                    title={t('canvasNodes.optimizer.guideModel')}
                    aria-label={t('canvasNodes.optimizer.viewGuide')}
                    onClick={() => setGuideOpen((v) => !v)}
                    className={`inline-flex h-7 items-center gap-1 rounded-lg px-2 text-[11px] transition-colors cursor-pointer ${
                      guideOpen
                        ? 'bg-black/[0.06] dark:bg-white/[0.12] text-zinc-900 dark:text-white'
                        : 'text-zinc-400 hover:bg-black/5 hover:text-zinc-700 dark:hover:bg-white/[0.08] dark:hover:text-white'
                    }`}
                  >
                    <BookOpen size={12} />
                    <span>{t('canvasNodes.optimizer.guide')}</span>
                  </button>
                )}
                <CanvasEditorExpandButton />
              </>
            }
          />

          {guideOpen && resolvedSkill && (
            <VideoPromptSkillDetails
              skillId={resolvedSkill.id}
              model={activeSkillItem.modelId}
              onClose={() => setGuideOpen(false)}
            />
          )}

          {/* 提示词与 @ 引用输入框 */}
          <CanvasPromptInput
            ref={promptInputRef}
            projectId={projectId}
            ariaLabel={t('canvasNodes.optimizer.inputLabel')}
            value={node.textPrompt || ''}
            references={mediaReferenceUrls}
            referenceNodeIds={mediaSources.map((s) => s.id)}
            referenceTitles={mediaReferenceTitles}
            referenceVideoFlags={mediaReferenceVideoFlags}
            mixedReferenceOrder={mixedReferenceOrder}
            textReferences={textReferenceOptions}
            canvasCandidates={canvasCandidates}
            disabled={busy || node.layerLocked}
            placeholder={
              upstreamText
                ? t('canvasNodes.optimizer.inputLinked')
                : t('canvasNodes.optimizer.input')
            }
            onChange={(nextValue) => onChange({ textPrompt: nextValue })}
            onSubmit={() => { if (!busy && !node.layerLocked) void handleRunSkillOptimize(); }}
            onConnectCandidate={(cand) => { useCanvasStore.getState().addEdge(projectId, { sourceNodeId: cand.nodeId, targetNodeId: node.id }); }}
            onRequestUpload={() => fileInputRef.current?.click()}
          />


          {/* 底部控制栏：大模型选择器 | 目标模型 Skill 选择器 | 目标视频参数 | 圆形提交按钮 ↑ */}
          <div className="mt-1 flex items-center justify-between gap-1.5 pt-1 whitespace-nowrap">
            <div className="flex min-w-0 flex-1 items-center gap-1.5">
              <CanvasModelPicker modality="chat"
                models={modelOptions}
                value={llmModel}
                onChange={(nextModel) => onChange({ textModel: nextModel })}
                disabled={busy || node.layerLocked}
                label={t('canvasNodes.optimizer.languageModel')}
              />
              <PromptBarReasoningPill
                assistantModel={matchedLlm?.modelId || llmModel}
                isUp={true}
                disabled={busy || node.layerLocked}
                value={node.textReasoningEffort}
                onChange={(nextEffort) => onChange({ textReasoningEffort: nextEffort })}
              />

              <span className="qiaodoumayi-gen-model-size-divider" aria-hidden="true" />

              <div ref={skillMenuRef} className="relative">
                <button
                  type="button" aria-label={t('canvasNodes.optimizer.chooseSkill')} onClick={() => setSkillMenuOpen((v) => !v)}
                  className="node-dropdown-button inline-flex items-center gap-1.5 rounded-[9px] px-2 py-1 text-[12px] font-medium text-zinc-700 dark:text-zinc-200 hover:bg-black/[0.06] dark:hover:bg-white/[0.08] transition-colors cursor-pointer"
                >
                  <AssistantSkillCardIcon skill={resolvedSkill} className="!h-3.5 !w-3.5 !rounded !p-0" />
                  <span className="max-w-[140px] truncate">{skillLabel}</span>
                  <ChevronDown size={12} className="opacity-65" />
                </button>

                {skillMenuOpen && (
                  <div className="absolute bottom-full left-0 z-[180] mb-2">
                    {skillDropdownList}
                  </div>
                )}
              </div>

              <span className="qiaodoumayi-gen-model-size-divider" aria-hidden="true" />

              <CanvasUnifiedVideoControls
                model={compilerRoute?.route || activeSkillItem.id}
                config={{ model: activeSkillItem.id, quality: videoResolution, aspect: videoAspect, count: 1, duration: videoDuration, refMode: videoMode, audio: videoAudio, references: mediaReferenceUrls }}
                onChange={(patch) => updateSkillConfig(patch)}
              />
            </div>

            <div className="ml-2 flex shrink-0 items-center">
              <button
                type="button" aria-label={t('canvasNodes.optimizer.run')} title={hasOptimized ? t('canvasNodes.optimizer.rerun') : t('canvasNodes.optimizer.run')} disabled={busy || node.layerLocked} onClick={() => void handleRunSkillOptimize()}
                className="flex h-9 min-w-9 items-center justify-center rounded-full bg-slate-900 dark:bg-white px-2 text-xs font-medium text-white dark:text-zinc-900 hover:bg-slate-800 dark:hover:bg-zinc-200 disabled:bg-slate-200 dark:disabled:bg-white/15 disabled:text-slate-400 dark:disabled:text-zinc-500 transition-colors cursor-pointer"
              >
                {busy ? <Loader2 size={15} className="animate-spin" /> : <ArrowUp size={17} strokeWidth={2.4} />}
              </button>
            </div>
          </div>
        </CanvasDrawingEditor>
      )}
    </div>
  );
}

export default CanvasPromptSkillNode;
