import type { CanvasTextRefOption, CanvasMentionCandidate } from './canvasPromptReferenceTypes';
import { renderCanvasPromptContextPanel } from "./CanvasPromptContextPanel";
import { useI18n } from '@client/shared/i18n';
import { forwardRef, type ReactNode, useEffect, useId, useImperativeHandle, useMemo, useRef, useState } from 'react';
import { type RichPromptInputRef, type SubjectItem } from '@client/shared/prompt-bar/RichPromptInput';
import { formatMentionDisplayLabel } from '@client/shared/prompt-bar/promptMentionDom';
import { proxyMediaUrl } from '@client/shared/api/apiClient';
import { mediaReferenceSlots } from '@client/shared/media/videoReferences';
import { isVideoMediaUrl } from '@client/shared/media/mediaHelper';
import { canvasMediaKind, persistCanvasMedia } from "../../application/canvasNodeFactory";
import type { CanvasNode } from '../../model/types';
import { useCanvasStore } from '../../store/useCanvasStore';
import { AlignLeft, AudioLines, FileText, Folder, Image as ImageIcon, Video } from 'lucide-react';

export function CanvasPromptReferenceThumbnail({ url, poster, isVideo }: { url: string; poster?: string; isVideo: boolean }) {
  const [failedUrl, setFailedUrl] = useState<string>();
  const className = 'pointer-events-none block h-full w-full object-cover';
  return (
    <span className="relative block h-full w-full text-slate-500 dark:text-zinc-300">
      {failedUrl === url ? (
        <span className="flex h-full items-center justify-center">
          {isVideo ? <Video size={15} /> : <ImageIcon size={15} />}
        </span>
      ) : isVideo ? (
        <>
          <video
            className={className}
            src={proxyMediaUrl(url, { asVideo: true })}
            poster={poster && proxyMediaUrl(poster)}
            preload={poster ? 'metadata' : 'auto'}
            muted
            playsInline
            onError={() => setFailedUrl(url)}
          />
          <Video size={12} className="absolute bottom-0.5 right-0.5 rounded bg-black/75 p-px text-white" />
        </>
      ) : (
        <img className={className} src={proxyMediaUrl(url, { thumb: true, width: 88 })} alt="" onError={() => setFailedUrl(url)} />
      )}
    </span>
  );
}

export async function uploadCanvasPromptReferences(projectId: string, target: CanvasNode, files: File[]) {
  const settings = target.studioRaw?.settings as Record<string, unknown> | undefined;
  if (settings?.beikeTextResultRequired === true && settings.beikeStoryboardSceneSourceId && files.some((file) => canvasMediaKind(file) === 'video')) {
    throw new Error('05逐镜分析只接受01原片，请在01节点替换视频');
  }
  for (const [index, file] of files.entries()) {
    const media = await persistCanvasMedia(file, target.x - 170, target.y + 100 + index * 180);
    const state = useCanvasStore.getState();
    if (!state.projects.find((project) => project.id === projectId)?.nodes.some((node) => node.id === target.id)) return;
    const id = `node-${crypto.randomUUID()}`;
    state.addNode(projectId, { ...media, x: Math.max(24, media.x), id, mediaUpload: true, status: 'success', createdAt: Date.now() });
    state.addEdge(projectId, { sourceNodeId: id, targetNodeId: target.id });
  }
}

export type { CanvasTextRefOption, CanvasMentionCandidate } from './canvasPromptReferenceTypes';

export interface CanvasPromptInputRef {
  insertReference: (index: number) => void;
  insertToken: (token: string) => void;
  insertText?: (text: string) => void;
  focus?: () => void;
}

export const CanvasPromptInput = forwardRef<
  CanvasPromptInputRef,
  {
    ariaLabel?: string;
    projectId?: string;
    value: string;
    references: string[];
    referenceTitles?: (string | undefined)[];
    referenceVideoFlags?: boolean[];
    mixedReferenceOrder?: boolean;
    referenceNodeIds?: string[];
    textReferences?: CanvasTextRefOption[];
    canvasCandidates?: CanvasMentionCandidate[];
    disabled?: boolean;
    placeholder?: string;
    leadingSlot?: ReactNode;
    onChange: (value: string) => void;
    onSubmit: () => void;
    onConnectCandidate?: (candidate: CanvasMentionCandidate) => void;
    onRequestUpload?: () => void;
  }
>(function CanvasPromptInput(
  {
    ariaLabel,
    projectId,
    value,
    references,
    referenceTitles = [],
    referenceVideoFlags,
    mixedReferenceOrder = false,
    referenceNodeIds,
    textReferences = [],
    canvasCandidates = [],
    disabled = false,
    placeholder,
    leadingSlot,
    onChange,
    onSubmit,
    onConnectCandidate,
    onRequestUpload,
  },
  ref,
) {
  const input = useRef<RichPromptInputRef>(null);
  const { t } = useI18n();
  const root = useRef<HTMLDivElement>(null);
  const [menuTop, setMenuTop] = useState(28);
  const listId = useId();
  const [mention, setMention] = useState<{ query: string } | null>(null);
  const [active, setActive] = useState(0);
  const [swapState, setSwapState] = useState<{
    pillEl: HTMLElement;
    currentName: string;
    left: number;
    top: number;
  } | null>(null);

  useEffect(() => {
    if (!swapState) return;
    const onOutside = (event: PointerEvent) => {
      const target = event.target as Element | null;
      if (!target?.closest('[data-mention-swap-popover="true"]') && !target?.closest('[data-mention-swap-trigger="true"]')) {
        setSwapState(null);
      }
    };
    document.addEventListener('pointerdown', onOutside);
    return () => document.removeEventListener('pointerdown', onOutside);
  }, [swapState]);

  const slots = useMemo(
    () => mediaReferenceSlots(references, referenceVideoFlags, mixedReferenceOrder),
    [references, referenceVideoFlags, mixedReferenceOrder],
  );

  const allSubjects = useMemo<SubjectItem[]>(() => {
    const items: SubjectItem[] = [];
    slots.forEach((slot, idx) => {
      items.push({
        id: referenceNodeIds?.[idx] ? `canvas-node:${referenceNodeIds[idx]}` : `canvas-ref-${idx}`,
        name: slot.name,
        url: slot.url,
        nodeKind: slot.name.startsWith('视频') ? 'video' : 'image',
      });
      const rawTitle = referenceTitles[idx]?.trim();
      if (rawTitle && rawTitle !== slot.name) {
        items.push({
          id: rawTitle,
          name: slot.name,
          url: slot.url,
          nodeKind: slot.name.startsWith('视频') ? 'video' : 'image',
        });
      }
    });
    textReferences.forEach((item, idx) => {
      const cleanName = item.token.replace(/^@/, '');
      items.push({ id: `text-ref-${idx}`, name: cleanName, url: `text:${item.id}`, nodeKind: 'text' });
      const rawTitle = item.title?.trim();
      if (rawTitle && rawTitle !== cleanName) {
        items.push({ id: rawTitle, name: cleanName, url: `text:${item.id}`, nodeKind: 'text' });
      }
    });
    return items;
  }, [slots, referenceTitles, textReferences, referenceNodeIds]);

  const queryLower = (mention?.query || '').trim().toLowerCase();

  const mediaChoices = slots
    .map((item, idx) => {
      const displayName = formatMentionDisplayLabel(item.name);
      const sourceTitle = referenceTitles[idx]?.trim();
      return {
        kind: 'media' as const,
        key: `media-${idx}`,
        name: item.name,
        isVideo: item.name.startsWith('视频'),
        label: displayName,
        subLabel: sourceTitle && sourceTitle !== item.name && sourceTitle !== displayName ? sourceTitle : undefined,
        badge: displayName,
        url: item.url,
        index: idx,
        shortcut: idx < 9 ? idx + 1 : undefined,
      };
    })
    .filter(
      (item) =>
        !queryLower ||
        item.name.toLowerCase().includes(queryLower) ||
        item.label.toLowerCase().includes(queryLower) ||
        (item.subLabel && item.subLabel.toLowerCase().includes(queryLower)),
    );

  const textChoices = textReferences
    .map((item, idx) => {
      const cleanName = item.token.replace(/^@/, '');
      const displayName = formatMentionDisplayLabel(cleanName);
      const sourceTitle = item.title?.trim();
      return {
        kind: 'text' as const,
        key: `text-${item.id}`,
        name: cleanName,
        label: displayName,
        subLabel: sourceTitle && sourceTitle !== cleanName && sourceTitle !== displayName ? sourceTitle : undefined,
        badge: displayName,
        token: item.token,
        id: item.id,
        index: idx,
        shortcut: slots.length + idx < 9 ? slots.length + idx + 1 : undefined,
      };
    })
    .filter(
      (item) =>
        !queryLower ||
        item.label.toLowerCase().includes(queryLower) ||
        item.badge.toLowerCase().includes(queryLower) ||
        (item.subLabel && item.subLabel.toLowerCase().includes(queryLower)),
    );

  const candidateChoices = canvasCandidates
    .map((c, idx) => {
      const nextImgCount = (mixedReferenceOrder ? slots.length : slots.filter((s) => s.name.startsWith('图片')).length) + 1;
      const nextVidCount = (mixedReferenceOrder ? slots.length : slots.filter((s) => s.name.startsWith('视频')).length) + 1;
      const nextTxtCount = textReferences.length + 1;
      const targetName = c.isText
        ? `文本${nextTxtCount}`
        : (c.isVideo ?? isVideoMediaUrl(c.url))
          ? `视频${nextVidCount}`
          : `图片${nextImgCount}`;
      const displayName = formatMentionDisplayLabel(targetName);
      return {
        kind: 'candidate' as const,
        key: `cand-${c.nodeId}-${idx}`,
        candidate: c,
        isVideo: targetName.startsWith('视频'),
        name: targetName,
        label: c.title?.trim() || displayName,
        subLabel: displayName,
        badge: displayName,
        url: c.url,
      };
    })
    .filter(
      (item) =>
        !queryLower ||
        item.label.toLowerCase().includes(queryLower) ||
        item.name.toLowerCase().includes(queryLower) ||
        item.badge.toLowerCase().includes(queryLower),
    );

  const connectedChoices = [...mediaChoices, ...textChoices];
  const allChoices = [...connectedChoices, ...candidateChoices];

  const insertMediaByName = (name: string) => {
    const index = slots.findIndex((item) => item.name === name);
    if (index < 0) return;
    input.current?.insertMention({
      id: referenceNodeIds?.[index] ? `canvas-node:${referenceNodeIds[index]}` : `canvas-ref-${index}`,
      name,
      url: references[index],
      nodeKind: name.startsWith('视频') ? 'video' : 'image',
    });
    setMention(null);
  };

  const insertTextRef = (token: string, id?: string, idx = 0) => {
    const cleanName = token.replace(/^@/, '');
    input.current?.insertMention({
      id: `text-ref-${idx}`,
      name: cleanName,
      url: `text:${id || cleanName}`,
      nodeKind: 'text',
    });
    setMention(null);
  };

  const insertCandidateChoice = (item: (typeof candidateChoices)[number]) => {
    onConnectCandidate?.(item.candidate);
    if (item.candidate.isText) {
      input.current?.insertMention({
        id: `text-ref-${textReferences.length}`,
        name: item.name,
        url: `text:${item.candidate.nodeId}`,
        nodeKind: 'text',
      });
    } else if (item.url) {
      input.current?.insertMention({
        id: referenceNodeIds ? `canvas-node:${item.candidate.nodeId}` : `canvas-ref-${slots.length}`,
        name: item.name,
        url: item.url,
        nodeKind: item.isVideo ? 'video' : 'image',
      });
    }
    setMention(null);
  };

  const selectChoice = (chosen: (typeof allChoices)[number]) => {
    if (chosen.kind === 'media') insertMediaByName(chosen.name);
    else if (chosen.kind === 'text') insertTextRef(chosen.token, chosen.id, chosen.index);
    else insertCandidateChoice(chosen);
  };

  const resolveMentionSourceNodeId = (mentionName: string, mentionId?: string): string | null => {
    if (mentionId?.startsWith('canvas-node:')) {
      return mentionId.slice('canvas-node:'.length) || null;
    }
    const slotIdx = slots.findIndex((item) => item.name === mentionName);
    if (slotIdx >= 0) {
      return referenceNodeIds?.[slotIdx] || null;
    }
    if (mentionId?.startsWith('text-ref-')) {
      const txtIdx = Number(mentionId.slice('text-ref-'.length));
      if (Number.isInteger(txtIdx) && txtIdx >= 0) {
        return textReferences[txtIdx]?.id || null;
      }
    }
    const matchedTxt = textReferences.find(
      (item) => item.token === `@${mentionName}` || item.token.replace(/^@/, '') === mentionName,
    );
    return matchedTxt?.id || null;
  };

  useImperativeHandle(ref, () => ({
    insertReference: (index: number) => {
      if (slots[index]) insertMediaByName(slots[index].name);
    },
    insertToken: (token: string) => {
      const matched = textReferences.findIndex(
        (item) => item.token === token || item.token.replace(/^@/, '') === token.replace(/^@/, ''),
      );
      insertTextRef(token, matched >= 0 ? textReferences[matched].id : undefined, Math.max(0, matched));
    },
    insertText: (text: string) => {
      input.current?.insertPlainText(text);
    },
    focus: () => input.current?.focus(),
  }));

  const categoryRows = [
    { key: '图片', label: t('assets.image'), icon: ImageIcon, hasArrow: true },
    { key: '视频', label: t('assets.video'), icon: Video, hasArrow: true },
    { key: '音频', label: t('assets.audio'), icon: AudioLines, hasArrow: true },
    { key: '文本', label: t('canvas.nodeMenu.text.label'), icon: FileText, hasArrow: true },
    { key: '资产', label: t('canvas.mediaLibrary'), icon: Folder, hasArrow: false },
  ] as const;

  const renderChoiceThumb = (item: (typeof allChoices)[number]) => {
    if (item.kind === 'media' || (item.kind === 'candidate' && !item.candidate.isText)) {
      if (item.url) {
        return (
          <span className="block size-6 shrink-0 overflow-hidden rounded-md bg-slate-100 dark:bg-[#2a2a2e]">
            <CanvasPromptReferenceThumbnail url={item.url} isVideo={item.isVideo} />
          </span>
        );
      }
    }
    return (
      <span className="flex size-6 shrink-0 items-center justify-center rounded-md bg-slate-100 text-slate-600 dark:bg-[#2a2a2e] dark:text-zinc-200">
        <AlignLeft size={13} />
      </span>
    );
  };

  return (
    renderCanvasPromptContextPanel({
      root, disabled, setMention, leadingSlot, ariaLabel, t,
      input, value, onChange, allSubjects, references, slots, resolveMentionSourceNodeId,
      projectId, setSwapState, placeholder, textReferences, setMenuTop, setActive, mention,
      connectedChoices, selectChoice, allChoices, active, onSubmit, swapState, referenceNodeIds,
      CanvasPromptReferenceThumbnail, listId, menuTop, renderChoiceThumb, candidateChoices, categoryRows, onRequestUpload,
    })
  );
});
