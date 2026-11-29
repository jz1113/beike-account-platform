import { useI18n } from '@client/shared/i18n';
import type { AssistantModelOption } from '@client/shared/ui/model-picker/ModelPicker';
import {
  useCallback,
  useEffect,
  useLayoutEffect,
  useMemo,
  useRef,
  useState,
  type KeyboardEvent,
} from 'react';
import { MediaAttachment, useAppStore } from '@client/store';
import type { ReasoningEffort } from '@shared/domain/assistant/reasoning';
import { isVideoMediaUrl } from '@client/shared/media/mediaHelper';
import { resolveRefMediaName } from '@client/shared/media/refMediaRegistry';
import { useShallow } from 'zustand/react/shallow';
import { resolveSkillKind, type AssistantSkill } from '@shared/domain/assistant/skills/types';
import { skillShortcutOptions } from '@client/shared/skills/model/skillShortcutOptions';
import { stripSkillPromptDirectives } from '@client/shared/skills/model/creationSkillFlows';
import { resolveCreationSkillModifiableSummary } from '@client/shared/skills/model/creationSkillModifiers';
import type { useAssistantCanvasReferences } from '../hooks/useAssistantCanvasReferences';
import type { StagedCanvasBatch } from '@client/shared/workspace/canvasBatchStaging';
import type { CanvasReferenceCandidate, CanvasWorkflowStatus } from '@client/shared/workspace/canvasWorkspace';
import { type AssistantMentionOption } from './AssistantComposerOverlays';
import { type RichPromptInputRef, type SubjectItem } from '@client/shared/prompt-bar/RichPromptInput';
import { formatMentionDisplayLabel } from '@client/shared/prompt-bar/promptMentionDom';

type CanvasComposerContext = ReturnType<typeof useAssistantCanvasReferences>['composer'];

function nextImageMention(attachments: MediaAttachment[], text: string) {
  const used = new Set(attachments.map((a) => a.mentionName));
  for (const match of text.matchAll(/@(图片\d+)(?!\d)/g)) used.add(match[1]);
  let index = 1;
  while (used.has(`图片${index}`)) index++;
  return `图片${index}`;
}

export function buildCanvasNodeSubject(
  nodeId: string,
  mentionName: string,
  node: CanvasReferenceCandidate | undefined,
  unavailableLabel: string,
  pendingSelection = false,
): SubjectItem {
  const kind = node?.kind || 'node';
  const mediaUrl =
    node?.videoUrl ||
    node?.imageUrl ||
    (kind === 'text' ? `text:${nodeId}` : `node:${nodeId}`);
  return {
    id: `assistant-canvas-node:${nodeId}`,
    name: mentionName,
    displayLabel: node?.title || unavailableLabel,
    url: mediaUrl,
    thumbnailUrl: node?.imageUrl,
    nodeKind: kind,
    pendingSelection,
    plainToken: true,
  };
}

export interface AssistantInputFocusHandle {
  focus: () => void;
}

export interface AssistantInputAreaProps {
  sessionId?: string;
  assistantAttachments: MediaAttachment[];
  removeAssistantAttachment: (idx: number) => void;
  showToast: (msg: string) => void;
  inputContent: string;
  setInputContent: (v: string) => void;
  textareaRef: React.RefObject<AssistantInputFocusHandle | null>;
  handleKeyDown: (e: React.KeyboardEvent<HTMLElement>) => void;
  handlePaste: (e: React.ClipboardEvent) => void;
  handleSendMessage: (overrideContent?: string) => void;
  handleStopGeneration?: () => void;
  isSending: boolean;
  isSendingCurrent: boolean;
  fileInputRef: React.RefObject<HTMLInputElement | null>;
  handleFiles: (files: FileList | File[]) => void;
  handleFolderFiles?: (files: FileList | File[]) => void;
  handleSheetFiles?: (files: FileList | File[]) => void;
  showModelMenu: boolean;
  setShowModelMenu: (v: boolean) => void;
  modelMenuRef: React.RefObject<HTMLDivElement | null>;
  availableAssistantModels: AssistantModelOption[];
  currentModelObj: { name?: string; shortName?: string; id?: string; provider?: string; badge?: string };
  reasoningEffort: ReasoningEffort;
  onReasoningEffortChange: (value: ReasoningEffort) => void;
  assistantModel: string;
  setAssistantModel: (id: string) => void;
  resolveAssistantMediaSrc: (rawUrl?: string | null, asVideo?: boolean) => string;
  setChatPreview: (v: { url: string; type: 'image' | 'video'; poster?: string } | null) => void;
  addAssistantAttachment?: (att: MediaAttachment) => void;
  canvasContext?: CanvasComposerContext;
  workflowStatus?: CanvasWorkflowStatus;
  stagedBatch?: StagedCanvasBatch;
}

export function useAssistantInput({
  sessionId = 'default',
  assistantAttachments,
  removeAssistantAttachment,
  showToast,
  inputContent,
  setInputContent,
  textareaRef,
  handleKeyDown,
  handleSendMessage,
  handleStopGeneration,
  isSending,
  isSendingCurrent,
  fileInputRef,
  handleFiles,
  handleFolderFiles,
  handleSheetFiles,
  showModelMenu,
  setShowModelMenu,
  modelMenuRef,
  availableAssistantModels,
  currentModelObj,
  reasoningEffort,
  onReasoningEffortChange,
  assistantModel,
  setAssistantModel,
  resolveAssistantMediaSrc,
  setChatPreview,
  canvasContext,
  workflowStatus,
  stagedBatch,
}: AssistantInputAreaProps) {
  const { t, locale } = useI18n();
  const composerRef = useRef<HTMLDivElement>(null);
  const richInputRef = useRef<RichPromptInputRef | null>(null);
  const mentionMenuRef = useRef<HTMLDivElement>(null);
  const slashMenuRef = useRef<HTMLDivElement>(null);

  // 将焦点控制桥接给外部 drawer / messageList
  useEffect(() => {
    const mutableRef = textareaRef as React.MutableRefObject<AssistantInputFocusHandle | null>;
    mutableRef.current = {
      focus: () => richInputRef.current?.focus(),
    };
    return () => {
      mutableRef.current = null;
    };
  }, [textareaRef]);

  const { activeSkill, setActiveAssistantSkillId, getAllSkills, quickRefImages } = useAppStore(
    useShallow((s) => ({
      activeSkill: s.getActiveAssistantSkill(),
      setActiveAssistantSkillId: s.setActiveAssistantSkillId,
      getAllSkills: s.getAllAssistantSkills,
      quickRefImages: s.quickRefImages,
    })),
  );

  // ── @ 提及菜单状态 ──
  const [atQuery, setAtQuery] = useState<string | null>(null);
  const [atActiveIdx, setAtActiveIdx] = useState(0);

  // ── / 技能快捷菜单状态 ──
  const [slashQuery, setSlashQuery] = useState<string | null>(null);
  const [slashActiveIdx, setSlashActiveIdx] = useState(0);

  useLayoutEffect(() => {
    const composer = composerRef.current;
    if (!composer) return;
    const measure = () => {
      const panel = composer.closest('.agent-panel');
      const top = composer.getBoundingClientRect().top;
      const panelTop = panel?.getBoundingClientRect().top || 0;
      const pickerTop = composer.querySelector('.agent-model-picker')?.getBoundingClientRect().top ?? top;
      const headerBottom = panel?.querySelector('.agent-header')?.getBoundingClientRect().bottom ?? panelTop;
      composer.style.setProperty('--agent-picker-space', `${Math.max(80, pickerTop - headerBottom - 16)}px`);
    };
    measure();
    const observer = new ResizeObserver(measure);
    observer.observe(composer);
    window.addEventListener('resize', measure);
    return () => {
      observer.disconnect();
      window.removeEventListener('resize', measure);
    };
  }, []);

  // 同步全局激活技能与编辑器内联 #[skill:xxx] 胶囊
  useEffect(() => {
    const skillName = activeSkill ? (activeSkill.displayName || activeSkill.name) : null;
    const expectedToken = skillName ? `#[skill:${skillName}]` : null;
    const hasAnySkillToken = /#\[skill:[^\]]+\]/i.test(inputContent);

    if (expectedToken) {
      if (inputContent.includes(expectedToken)) return;
      const stripped = inputContent.replace(/#\[skill:[^\]]+\]\s*/gi, '');
      setInputContent(`${expectedToken} ${stripped}`);
      requestAnimationFrame(() => {
        richInputRef.current?.setCursorToEnd();
      });
    } else if (hasAnySkillToken) {
      setInputContent(stripSkillPromptDirectives(inputContent));
    }
  }, [activeSkill?.id]); // eslint-disable-line react-hooks/exhaustive-deps

  const creationSkill = activeSkill && resolveSkillKind(activeSkill) === 'creation' ? activeSkill : null;
  const creationModifiable = creationSkill ? resolveCreationSkillModifiableSummary(creationSkill) : null;

  // 构建供 RichPromptInput 渲染内联胶囊的 SubjectItem 集合
  const unavailableLabel = t('assistant.unavailableNode');
  const allSubjects = useMemo<SubjectItem[]>(() => {
    const list: SubjectItem[] = [];
    for (const ref of canvasContext?.references || []) {
      list.push(buildCanvasNodeSubject(ref.id, ref.mentionName, ref.node, unavailableLabel, false));
    }
    assistantAttachments.forEach((att, idx) => {
      if (att.type === 'document') return;
      const mentionName = att.mentionName || `图片${idx + 1}`;
      list.push({
        id: `assistant-att:${mentionName}`,
        name: mentionName,
        displayLabel: att.name || formatMentionDisplayLabel(mentionName),
        url: att.url || '',
        thumbnailUrl: att.thumbnailUrl || (att.type === 'image' ? att.url : undefined),
        nodeKind: att.type === 'video' ? 'video' : 'image',
        plainToken: true,
      });
    });
    return list;
  }, [assistantAttachments, canvasContext?.references, unavailableLabel]);

  // 画布选中自动跟随（尚未显式写入草稿）的半透明待定内联胶囊
  const pendingFollowRefs = useMemo(() => {
    if (!canvasContext?.followsSelection || !canvasContext.references.length) return [];
    return canvasContext.references.filter(
      (ref) => !new RegExp(`@${ref.mentionName}(?![0-9])`).test(inputContent),
    );
  }, [canvasContext?.followsSelection, canvasContext?.references, inputContent]);

  // @ 候选列表
  const imageCandidates = useMemo<Array<MediaAttachment & { source: string }>>(() => {
    const seen = new Set<string>();
    return [
      ...assistantAttachments
        .filter((a) => a.type === 'image')
        .map((a) => ({ ...a, source: t('assistant.turnAttachments') })),
      ...quickRefImages
        .filter((url) => !isVideoMediaUrl(url))
        .map((url, i) => ({
          type: 'image' as const,
          url,
          name: resolveRefMediaName(url) || t('assistant.imageReference', { index: i + 1 }),
          source: t('assistant.currentReferences'),
          mentionName: undefined,
        })),
    ].filter((a) => {
      if (!a.url || seen.has(a.url)) return false;
      seen.add(a.url);
      return true;
    });
  }, [assistantAttachments, quickRefImages, t]);

  const mentionOptions = useMemo<AssistantMentionOption[]>(() => {
    if (atQuery === null) return [];
    const query = atQuery.toLowerCase();
    const canvasItems: AssistantMentionOption[] = [];
    const refs = new Map(canvasContext?.references.map((ref) => [ref.id, ref.mentionName]));
    for (const node of canvasContext?.candidates || []) {
      const mentionName = refs.get(node.id);
      if (!`${node.title} ${mentionName || ''}`.toLowerCase().includes(query)) continue;
      canvasItems.push({
        id: `canvas:${node.id}`,
        node,
        name: node.title,
        mentionName,
        source: t('assistant.canvasNodes'),
      });
      if (canvasItems.length === 40) break;
    }
    return [
      ...canvasItems,
      ...imageCandidates
        .filter((item) => `${item.name || ''} ${item.mentionName || ''}`.toLowerCase().includes(query))
        .map((item) => ({ ...item, id: item.url })),
    ].slice(0, 48);
  }, [atQuery, canvasContext, imageCandidates, t]);

  const safeAtActiveIdx = Math.min(atActiveIdx, Math.max(0, mentionOptions.length - 1));

  // / 技能列表
  const allSkills = getAllSkills();
  const slashOptions = useMemo(() => slashQuery === null ? [] : skillShortcutOptions(allSkills, slashQuery), [allSkills, slashQuery]);

  const safeSlashActiveIdx = Math.min(slashActiveIdx, Math.max(0, slashOptions.length - 1));

  const selectMentionOption = useCallback(
    (candidate: AssistantMentionOption) => {
      let mentionName: string | undefined;
      if (candidate.node) {
        mentionName = canvasContext?.include(candidate.node.id);
      } else if (candidate.url) {
        const state = useAppStore.getState();
        const existing = state.assistantAttachments.find(
          (a) => a.type === 'image' && a.url === candidate.url,
        );
        mentionName = existing?.mentionName || nextImageMention(state.assistantAttachments, inputContent);
        if (existing) {
          state.setAssistantAttachments(
            state.assistantAttachments.map((a) => (a === existing ? { ...a, mentionName } : a)),
          );
        } else {
          state.addAssistantAttachment({
            type: 'image',
            url: candidate.url,
            name: candidate.name,
            mentionName,
          });
        }
      }
      if (!mentionName) return;

      const subject: SubjectItem = candidate.node
        ? buildCanvasNodeSubject(candidate.node.id, mentionName, candidate.node, unavailableLabel, false)
        : {
            id: `assistant-att:${mentionName}`,
            name: mentionName,
            displayLabel: candidate.name || formatMentionDisplayLabel(mentionName),
            url: candidate.url || '',
            thumbnailUrl: candidate.thumbnailUrl || candidate.url,
            nodeKind: 'image',
            plainToken: true,
          };

      setAtQuery(null);
      richInputRef.current?.insertMention(subject);
    },
    [canvasContext, inputContent, unavailableLabel],
  );

  const activateSkillInline = useCallback(
    (skill: AssistantSkill | null) => {
      if (!skill) {
        setActiveAssistantSkillId(null);
        richInputRef.current?.removeSkillPill();
        setSlashQuery(null);
        requestAnimationFrame(() => richInputRef.current?.focus());
        return;
      }
      const label = skill.displayName || skill.name;
      setActiveAssistantSkillId(skill.id);
      setSlashQuery(null);
      richInputRef.current?.insertSkill(label);
    },
    [setActiveAssistantSkillId],
  );

  useEffect(() => {
    if (atQuery === null && slashQuery === null) return;
    const outside = (event: MouseEvent) => {
      const target = event.target as Node;
      if (
        !mentionMenuRef.current?.contains(target) &&
        !slashMenuRef.current?.contains(target) &&
        !composerRef.current?.contains(target)
      ) {
        setAtQuery(null);
        setSlashQuery(null);
      }
    };
    document.addEventListener('mousedown', outside);
    return () => document.removeEventListener('mousedown', outside);
  }, [atQuery, slashQuery]);

  useEffect(() => {
    if (atQuery !== null) {
      mentionMenuRef.current?.querySelector('[aria-selected="true"]')?.scrollIntoView({ block: 'nearest' });
    }
  }, [atQuery, safeAtActiveIdx]);

  useEffect(() => {
    if (slashQuery !== null) {
      slashMenuRef.current?.querySelector('[aria-selected="true"]')?.scrollIntoView({ block: 'nearest' });
    }
  }, [slashQuery, safeSlashActiveIdx]);

  return {
    inputContent, activeSkill, setActiveAssistantSkillId, setInputContent, canvasContext, atQuery, setAtQuery,
    mentionOptions, setAtActiveIdx, safeAtActiveIdx, selectMentionOption, slashQuery, setSlashQuery, slashOptions,
    setSlashActiveIdx, safeSlashActiveIdx, activateSkillInline, isSending, handleKeyDown, stagedBatch, assistantAttachments,
    pendingFollowRefs, unavailableLabel, richInputRef, sessionId, composerRef, resolveAssistantMediaSrc, setChatPreview,
    removeAssistantAttachment, t, handleFiles, allSubjects, quickRefImages, allSkills, locale,
    mentionMenuRef, fileInputRef, slashMenuRef, showToast, workflowStatus, handleFolderFiles, handleSheetFiles,
    creationSkill, creationModifiable, availableAssistantModels, assistantModel, currentModelObj, setAssistantModel,
    reasoningEffort, onReasoningEffortChange, showModelMenu, setShowModelMenu, modelMenuRef, isSendingCurrent, handleStopGeneration,
    handleSendMessage,
  };
}
