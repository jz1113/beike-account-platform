import { type KeyboardEvent } from 'react';
import { ArrowUp, Square } from 'lucide-react';
import { MediaAttachment, useAppStore } from '@client/store';
import AssistantModelPicker from '@client/shared/ui/model-picker/ModelPicker';
import { FILE_ACCEPT } from '@client/shared/api/assistantDocuments';
import AssistantSkillsMenu from '@client/features/assistant/components/skill/AssistantSkillsMenu';
import { type AssistantSkillInputRequirement } from '@shared/domain/assistant/skills/types';
import { stripSkillPromptDirectives } from '@client/shared/skills/model/creationSkillFlows';
import { PromptBarSkillSlots } from '@client/shared/prompt-bar/controls/PromptBarSkillSlots';
import { AssistantAttachmentPreviewStrip, AssistantComposerPopovers, AssistantPendingFollowChips, AssistantStagedBatchBar } from './AssistantComposerOverlays';
import { RichPromptInput, type DeletedPillInfo } from '@client/shared/prompt-bar/RichPromptInput';
import { SKILL_MENTION_REGEX } from '@client/shared/prompt-bar/promptMentionDom';
import { useAssistantInput, buildCanvasNodeSubject } from "./useAssistantInput";
import type { AssistantInputAreaProps } from "./useAssistantInput";
export type { AssistantInputFocusHandle, AssistantInputAreaProps } from "./useAssistantInput";

function removeMention(text: string, name?: string) {
  if (!name || !/^(?:图片|节点)\d+$/.test(name)) return text;
  return text.replace(new RegExp(`@${name}(?![\\p{L}\\p{N}_]) ?`, 'gu'), '');
}

function getMissingRequirements(
  requires: AssistantSkillInputRequirement[] | undefined,
  attachments: MediaAttachment[],
  inputContent: string,
): AssistantSkillInputRequirement[] {
  if (!requires || requires.length === 0) return [];
  const missing: AssistantSkillInputRequirement[] = [];
  const hasImage = attachments.some((a) => a.type === 'image' || a.type === 'video');
  const hasDoc = attachments.some((a) => a.type === 'document');
  const hasUrl = /https?:\/\/[^\s]+/i.test(inputContent);

  for (const req of requires) {
    if (req === 'image' && !hasImage) missing.push('image');
    if (req === 'document' && !hasDoc) missing.push('document');
    if (req === 'url' && !hasUrl) missing.push('url');
  }
  return missing;
}

export default function AssistantInputArea(props: AssistantInputAreaProps) {
  const {
    inputContent, activeSkill, setActiveAssistantSkillId, setInputContent, canvasContext, atQuery, setAtQuery,
    mentionOptions, setAtActiveIdx, safeAtActiveIdx, selectMentionOption, slashQuery, setSlashQuery, slashOptions,
    setSlashActiveIdx, safeSlashActiveIdx, activateSkillInline, isSending, handleKeyDown, stagedBatch, assistantAttachments,
    pendingFollowRefs, unavailableLabel, richInputRef, sessionId, composerRef, resolveAssistantMediaSrc, setChatPreview,
    removeAssistantAttachment, t, handleFiles, allSubjects, quickRefImages, allSkills, locale,
    mentionMenuRef, fileInputRef, slashMenuRef, showToast, workflowStatus, handleFolderFiles, handleSheetFiles,
    creationSkill, creationModifiable, availableAssistantModels, assistantModel, currentModelObj, setAssistantModel,
    reasoningEffort, onReasoningEffortChange, showModelMenu, setShowModelMenu, modelMenuRef, isSendingCurrent, handleStopGeneration,
    handleSendMessage,
  } = useAssistantInput(props);

  const handleRichChange = (next: string) => {
    const hadSkill = /#\[skill:[^\]]+\]/i.test(inputContent);
    const hasSkillNow = /#\[skill:[^\]]+\]/i.test(next);
    if (activeSkill && hadSkill && !hasSkillNow) {
      setActiveAssistantSkillId(null);
      setInputContent(stripSkillPromptDirectives(next));
      return;
    }
    setInputContent(next);
  };

  const handleDeletePill = (info: DeletedPillInfo) => {
    if (info.kind === 'skill') {
      setActiveAssistantSkillId(null);
      return;
    }
    if (info.kind === 'mention' && /^节点\d+$/.test(info.name)) {
      // 若删除该胶囊后草稿中不再包含此节点 token，则同步从本轮显式引用中移除
      requestAnimationFrame(() => {
        const latestDraft = useAppStore.getState().assistantInputDraft || '';
        if (!new RegExp(`@${info.name}(?![0-9])`).test(latestDraft)) {
          canvasContext?.removeByMentionName(info.name);
        }
      });
    }
  };

  const handleKeyDownInternal = (e: KeyboardEvent<HTMLDivElement>) => {
    if (e.nativeEvent.isComposing || e.keyCode === 229) return;

    // @ 候选菜单键盘导航
    if (atQuery !== null) {
      if (e.key === 'Escape') {
        e.preventDefault();
        e.stopPropagation();
        setAtQuery(null);
        return;
      }
      if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
        e.preventDefault();
        if (mentionOptions.length > 0) {
          setAtActiveIdx(
            (safeAtActiveIdx + (e.key === 'ArrowDown' ? 1 : -1) + mentionOptions.length) %
              mentionOptions.length,
          );
        }
        return;
      }
      if ((e.key === 'Enter' && !e.shiftKey && mentionOptions.length > 0) || (e.key === 'Tab' && mentionOptions.length > 0)) {
        e.preventDefault();
        e.stopPropagation();
        if (mentionOptions[safeAtActiveIdx]) {
          selectMentionOption(mentionOptions[safeAtActiveIdx]);
        }
        return;
      }
    }

    // / 技能快捷菜单键盘导航
    if (slashQuery !== null) {
      if (e.key === 'Escape') {
        e.preventDefault();
        e.stopPropagation();
        setSlashQuery(null);
        return;
      }
      if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
        e.preventDefault();
        if (slashOptions.length > 0) {
          setSlashActiveIdx(
            (safeSlashActiveIdx + (e.key === 'ArrowDown' ? 1 : -1) + slashOptions.length) %
              slashOptions.length,
          );
        }
        return;
      }
      if ((e.key === 'Enter' && !e.shiftKey && slashOptions.length > 0) || (e.key === 'Tab' && slashOptions.length > 0)) {
        e.preventDefault();
        e.stopPropagation();
        if (slashOptions[safeSlashActiveIdx]) {
          activateSkillInline(slashOptions[safeSlashActiveIdx]);
        }
        return;
      }
    }

    if (e.key === 'Enter' && !e.shiftKey && isSending) {
      e.preventDefault();
      return;
    }
    handleKeyDown(e);
  };

  const strippedDraft = inputContent.replace(SKILL_MENTION_REGEX, '').trim();
  const canSend =
    Boolean(strippedDraft) ||
    Boolean(activeSkill) ||
    Boolean(stagedBatch) ||
    assistantAttachments.length > 0;

  const missingRequirements = getMissingRequirements(
    activeSkill?.requires,
    assistantAttachments,
    strippedDraft,
  );

  const pendingFollowSlot =
    pendingFollowRefs.length > 0 ? (
      <AssistantPendingFollowChips
        refs={pendingFollowRefs}
        unavailableLabel={unavailableLabel}
        onInclude={(ref) => {
          const assigned = canvasContext?.include(ref.id);
          if (assigned) {
            const sub = buildCanvasNodeSubject(ref.id, assigned, ref.node, unavailableLabel, false);
            richInputRef.current?.insertMention(sub);
          }
        }}
      />
    ) : undefined;

  return (
    <div className="agent-composer-wrap">
      {canvasContext && stagedBatch && (
        <AssistantStagedBatchBar sessionId={sessionId} stagedBatch={stagedBatch} />
      )}

      <div
        ref={composerRef}
        className="agent-composer"
        onClick={(e) => {
          if (
            !(e.target as HTMLElement).closest(
              'button, input, select, label, a, [contenteditable="true"], .inline-mention-pill, .inline-skill-pill',
            )
          ) {
            richInputRef.current?.focus();
          }
        }}
      >
        {/* 本地上传的媒体/文档附件预览条（画布节点引用已直接在正文内联渲染胶囊，不再重复置顶） */}
        <AssistantAttachmentPreviewStrip
          attachments={assistantAttachments}
          resolveAssistantMediaSrc={resolveAssistantMediaSrc}
          onPreview={(preview) => setChatPreview(preview)}
          onRemove={(idx, mentionName) => {
            setInputContent(removeMention(inputContent, mentionName));
            removeAssistantAttachment(idx);
          }}
        />

        {/* 富文本内联胶囊编辑区（支持 @节点内联胶囊、#[skill:...] 技能内联胶囊、方向键选中/移动与拖拽移动） */}
        <div
          className="relative min-h-[54px] min-w-0 cursor-text"
          onClick={(e) => {
            if (e.target === e.currentTarget) {
              richInputRef.current?.focus();
            }
          }}
        >
          <RichPromptInput
            ref={richInputRef}
            dataAssistantInput
            ariaLabel={t('assistant.message')}
            variant="compact"
            value={inputContent}
            onChange={handleRichChange}
            onKeyDown={handleKeyDownInternal}
            onPasteFiles={(files) => handleFiles(files)}
            placeholder={
              pendingFollowRefs.length > 0
                ? ''
                : t(
                    stagedBatch
                      ? 'assistant.workflowBar.batchDraftPlaceholder'
                      : activeSkill
                        ? 'assistant.skillDraft'
                        : canvasContext
                          ? 'assistant.canvasDraft'
                          : 'assistant.draft',
                  )
            }
            allSubjects={allSubjects}
            quickRefImages={quickRefImages}
            skills={allSkills}
            leadingSlot={pendingFollowSlot}
            onHoverMention={(info) => {
              const nodeId = info
                ? info.mentionId?.startsWith('assistant-canvas-node:')
                  ? info.mentionId.slice('assistant-canvas-node:'.length)
                  : canvasContext?.references.find((r) => r.mentionName === info.mentionName)?.id || null
                : null;
              window.dispatchEvent(new CustomEvent('canvas:highlight-ref-node', { detail: { nodeId } }));
            }}
            onActivateMention={(info) => {
              const nodeId = info.mentionId?.startsWith('assistant-canvas-node:')
                ? info.mentionId.slice('assistant-canvas-node:'.length)
                : canvasContext?.references.find((r) => r.mentionName === info.mentionName)?.id || null;
              if (nodeId) {
                window.dispatchEvent(
                  new CustomEvent('canvas:focus-node', {
                    detail: { projectId: canvasContext?.projectId, nodeId },
                  }),
                );
              }
            }}
            onTriggerAtMenu={(_pos, query) => {
              setSlashQuery(null);
              setAtQuery(query ?? '');
              setAtActiveIdx(0);
            }}
            onCloseAtMenu={() => setAtQuery(null)}
            onTriggerSlashMenu={(query) => {
              setAtQuery(null);
              if (slashQuery === query) return;
              setSlashQuery(query);
              setSlashActiveIdx(0);
            }}
            onCloseSlashMenu={() => setSlashQuery(null)}
            onDeletePill={handleDeletePill}
          />
        </div>

        {missingRequirements.length > 0 && (
          <p className="text-[10px] text-slate-400 mt-1">
            {t('assistant.recommendedInputs', {
              items: new Intl.ListFormat(locale).format(
                missingRequirements.map((value) =>
                  t(({ image: 'assistant.media', document: 'assistant.document', url: 'assistant.link' } as const)[value]),
                ),
              ),
            })}
          </p>
        )}

        <AssistantComposerPopovers
          hasCanvasContext={Boolean(canvasContext)}
          atQuery={atQuery}
          mentionMenuRef={mentionMenuRef}
          mentionOptions={mentionOptions}
          safeAtActiveIdx={safeAtActiveIdx}
          setAtActiveIdx={setAtActiveIdx}
          onSelectMention={selectMentionOption}
          hasImageAttachment={assistantAttachments.some((a) => a.type === 'image')}
          onAddImages={() => {
            setAtQuery(null);
            fileInputRef.current?.click();
          }}
          resolveAssistantMediaSrc={resolveAssistantMediaSrc}
          slashQuery={slashQuery}
          slashMenuRef={slashMenuRef}
          slashOptions={slashOptions}
          safeSlashActiveIdx={safeSlashActiveIdx}
          setSlashActiveIdx={setSlashActiveIdx}
          onSelectSkill={(skill) => activateSkillInline(skill)}
        />

        <div className="agent-composer-toolbar">
          <div className="agent-composer-tools">
            <AssistantSkillsMenu
              showToast={showToast}
              onUploadFiles={() => fileInputRef.current?.click()}
              enableBatchImport={workflowStatus?.kind === 'poster'}
              onSelectFolderFiles={handleFolderFiles}
              onSelectSheetFiles={handleSheetFiles}
              onSkillSelected={(skill) => activateSkillInline(skill)}
            />
            {creationSkill && creationModifiable && creationModifiable.slots.length > 0 && (
              <PromptBarSkillSlots
                skillTitle={creationSkill.displayName || creationSkill.name}
                slots={creationModifiable.slots}
                quickPrompt={inputContent}
                onUpdatePrompt={setInputContent}
                isUp={true}
                variant="assistant"
              />
            )}
          </div>
          <div className="agent-composer-submit">
            <AssistantModelPicker
              models={availableAssistantModels}
              model={assistantModel}
              current={currentModelObj}
              onModelChange={setAssistantModel}
              onConnectSettings={section => useAppStore.getState().navigateToSettings(section)}
              effort={reasoningEffort}
              onEffortChange={onReasoningEffortChange}
              open={showModelMenu}
              onOpenChange={setShowModelMenu}
              menuRef={modelMenuRef}
            />

            {isSendingCurrent ? (
              <button
                type="button"
                onClick={handleStopGeneration}
                className="agent-send-button group/stop"
                aria-label={t('assistant.stop')}
                title={t('assistant.stop')}
              >
                <Square className="w-3 h-3 fill-current text-white group-hover/stop:scale-110 transition-transform" />
              </button>
            ) : (
              <button
                type="button"
                onClick={() => handleSendMessage()}
                disabled={isSending || !canSend}
                className="agent-send-button"
                aria-label={t('assistant.send')}
                title={`${t('assistant.send')} (Enter)`}
              >
                <ArrowUp className="w-4 h-4 stroke-[2.5]" />
              </button>
            )}
          </div>
        </div>
      </div>

      <input
        type="file"
        ref={fileInputRef}
        onChange={(e) => {
          if (e.target.files) handleFiles(e.target.files);
          e.target.value = '';
        }}
        accept={FILE_ACCEPT}
        multiple
        className="hidden"
      />
    </div>
  );
}
