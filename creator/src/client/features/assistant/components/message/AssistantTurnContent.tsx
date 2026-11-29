import { useI18n } from '@client/shared/i18n';
import { isArchivedImageGallery } from '@client/shared/agent/productWidget';
import { AssistantSkillCardIcon } from '@client/shared/icons/assistant/AssistantIcons';
import React, { useMemo } from 'react';
import { FileText, Play } from 'lucide-react';
import { AssistantMessage, useAppStore } from '@client/store';
import { ApprovalCard } from './AssistantTurnList';
import type { PendingApproval, ApprovalDecision, ToolActivityEntry } from '@client/features/assistant/model/assistantTurnTypes';
import type { AssistantTaskState } from '@shared/domain/assistant/taskPolicy';
import AssistantExecution from './AssistantExecution';

export function AssistantLiveStatus({ message }: { message?: string }) {
  return <AssistantExecution isSending message={message} />;
}

export function AssistantWelcome() {
  const { t } = useI18n();
  return (
    <div className="agent-canvas-welcome">
      <h2>{t('assistant.welcome')}</h2>
    </div>
  );
}

function renderInlineRefBadge(
  key: string,
  label: string,
  media?: {
    url?: string;
    thumbnailUrl?: string;
    isVideo?: boolean;
    nodeId?: string;
    projectId?: string;
    locateTitle?: string;
  },
  resolveAssistantMediaSrc?: (rawUrl?: string | null, asVideo?: boolean) => string,
) {
  const thumbSrc = media?.thumbnailUrl || (!media?.isVideo ? media?.url : undefined);
  const inner = (
    <>
      {thumbSrc && resolveAssistantMediaSrc ? (
        <span className="relative inline-flex size-4 shrink-0 overflow-hidden rounded-[4px] bg-black/20">
          <img
            src={resolveAssistantMediaSrc(thumbSrc, false)}
            alt=""
            referrerPolicy="no-referrer"
            className="size-4 object-cover"
          />
          {media?.isVideo && (
            <span className="absolute inset-0 flex items-center justify-center bg-black/35 text-white">
              <Play className="size-2.5 fill-current" />
            </span>
          )}
        </span>
      ) : media?.isVideo && media.url && resolveAssistantMediaSrc ? (
        <span className="relative inline-flex size-4 shrink-0 overflow-hidden rounded-[4px] bg-black/35">
          <video
            src={resolveAssistantMediaSrc(media.url, true)}
            muted
            playsInline
            preload="metadata"
            className="size-4 object-cover"
          />
          <span className="absolute inset-0 flex items-center justify-center bg-black/35 text-white">
            <Play className="size-2.5 fill-current" />
          </span>
        </span>
      ) : (
        <span className="inline-flex size-4 shrink-0 items-center justify-center rounded-[4px] bg-slate-200/80 text-slate-600 dark:bg-white/12 dark:text-zinc-300">
          <FileText className="size-3" aria-hidden="true" />
        </span>
      )}
      <span className="truncate pr-0.5">{label}</span>
    </>
  );

  const badgeClass =
    'mx-0.5 inline-flex h-6 max-w-[180px] items-center gap-1.5 rounded-[8px] border border-slate-300/80 bg-white/75 px-1.5 align-middle text-[12.5px] leading-4 text-slate-800 dark:border-[#525252] dark:bg-white/[0.04] dark:text-[#ececec] relative -top-px';

  if (media?.nodeId) {
    const targetNodeId = media.nodeId;
    return (
      <button
        key={key}
        type="button"
        data-assistant-ref-node-id={targetNodeId}
        title={media.locateTitle ? `${label} · ${media.locateTitle}` : label}
        onMouseEnter={() =>
          window.dispatchEvent(new CustomEvent('canvas:highlight-ref-node', { detail: { nodeId: targetNodeId } }))
        }
        onMouseLeave={() =>
          window.dispatchEvent(new CustomEvent('canvas:highlight-ref-node', { detail: { nodeId: null } }))
        }
        onClick={(e) => {
          e.stopPropagation();
          window.dispatchEvent(
            new CustomEvent('canvas:focus-node', {
              detail: { projectId: media.projectId, nodeId: targetNodeId },
            }),
          );
        }}
        className={`${badgeClass} cursor-pointer transition-colors hover:border-sky-400 hover:bg-sky-500/10 dark:hover:border-sky-400/70 dark:hover:bg-sky-400/12`}
      >
        {inner}
      </button>
    );
  }

  return (
    <span key={key} className={badgeClass}>
      {inner}
    </span>
  );
}

export function UserMessageRichContent({
  msg,
  resolveAssistantMediaSrc,
}: {
  msg: AssistantMessage;
  resolveAssistantMediaSrc: (rawUrl?: string | null, asVideo?: boolean) => string;
}) {
  const { t } = useI18n();
  const customSkills = useAppStore((s) => s.assistantCustomSkills);
  const usedSkillObj = useMemo(() => {
    if (!msg.usedSkill) return null;
    const matched = customSkills.find(
      (s) => (msg.usedSkill?.skillId && s.id === msg.usedSkill.skillId) || s.name === msg.usedSkill?.name,
    );
    return matched || { id: msg.usedSkill.skillId, name: msg.usedSkill.name };
  }, [customSkills, msg.usedSkill]);
  const snapshotProjectId = msg.workspaceSnapshot?.projectId;
  const locateTitle = t('assistant.locateCanvasNode');
  const refsByMention = new Map<
    string,
    {
      label: string;
      url?: string;
      thumbnailUrl?: string;
      isVideo?: boolean;
      nodeId?: string;
      projectId?: string;
      locateTitle?: string;
    }
  >();
  const attByMention = new Map(
    (msg.attachments || [])
      .filter((a) => Boolean(a.mentionName))
      .map((a) => [a.mentionName!, a]),
  );

  for (const ref of msg.workspaceSnapshot?.references || []) {
    if (!ref.mentionName) continue;
    const matchedAtt = attByMention.get(ref.mentionName);
    refsByMention.set(ref.mentionName, {
      label: ref.title || ref.mentionName,
      url: matchedAtt?.url,
      thumbnailUrl: matchedAtt?.thumbnailUrl || (matchedAtt?.type === 'image' ? matchedAtt.url : undefined),
      isVideo: matchedAtt?.type === 'video' || ref.mediaType === 'video',
      nodeId: ref.id,
      projectId: snapshotProjectId,
      locateTitle,
    });
  }
  for (const att of msg.attachments || []) {
    if (!att.mentionName || refsByMention.has(att.mentionName)) continue;
    refsByMention.set(att.mentionName, {
      label: att.name || att.mentionName,
      url: att.url,
      thumbnailUrl: att.thumbnailUrl || (att.type === 'image' ? att.url : undefined),
      isVideo: att.type === 'video',
    });
  }

  const content = msg.content || '';
  const mentionedInBody = new Set<string>();
  const parts: React.ReactNode[] = [];
  const tokenRe = /@((?:节点|图片)\d+)(?![0-9])/g;
  let lastIdx = 0;
  let match: RegExpExecArray | null;
  while ((match = tokenRe.exec(content)) !== null) {
    if (match.index > lastIdx) {
      parts.push(content.slice(lastIdx, match.index));
    }
    const mentionName = match[1];
    const meta = refsByMention.get(mentionName);
    if (meta) {
      mentionedInBody.add(mentionName);
      parts.push(
        renderInlineRefBadge(
          `inline-${mentionName}-${match.index}`,
          meta.label,
          meta,
          resolveAssistantMediaSrc,
        ),
      );
    } else {
      parts.push(match[0]);
    }
    lastIdx = match.index + match[0].length;
  }
  if (lastIdx < content.length) {
    parts.push(content.slice(lastIdx));
  }

  const unmentionedRefs = (msg.workspaceSnapshot?.references || []).filter(
    (ref) => ref.mentionName && !mentionedInBody.has(ref.mentionName),
  );

  return (
    <div className="whitespace-pre-wrap break-all leading-relaxed">
      {usedSkillObj && (
        <span
          title={t('assistant.usedSkill', { name: usedSkillObj.name })}
          className="relative -top-px mr-1.5 inline-flex h-[25px] max-w-full items-center gap-1.5 rounded-[8px] border border-slate-200/95 bg-slate-100/90 pl-1.5 pr-2 align-middle text-[12.5px] font-medium leading-4 text-slate-800 shadow-[0_1px_1px_rgba(15,23,42,0.03)] dark:border-white/[0.12] dark:bg-white/[0.08] dark:text-[#f0f0f2] dark:shadow-none"
        >
          <AssistantSkillCardIcon
            skill={usedSkillObj}
            size="sm"
            logoPaddingClass="p-[1.5px]"
            className="!h-[18px] !w-[18px] !rounded-[5px] shrink-0"
          />
          <span className="truncate">{usedSkillObj.name}</span>
        </span>
      )}
      {unmentionedRefs.map((ref) => {
        const meta = ref.mentionName ? refsByMention.get(ref.mentionName) : undefined;
        return renderInlineRefBadge(
          `lead-${ref.id}`,
          ref.title || ref.mentionName || '',
          meta,
          resolveAssistantMediaSrc,
        );
      })}
      {unmentionedRefs.length > 0 && parts.length > 0 ? ' ' : null}
      {parts}
    </div>
  );
}

interface TurnTimelineProps {
  toolActivity: ToolActivityEntry[];
  thinking?: string;
  task?: AssistantTaskState;
  startedAt?: number;
  streamingStatus?: string;
  hasReply?: boolean;
  pendingApprovals: PendingApproval[];
  onApprovalDecision: (approvalId: string, decision: ApprovalDecision) => void;
  isSending?: boolean;
}

export function TurnTimeline({
  toolActivity,
  thinking,
  task,
  startedAt,
  streamingStatus,
  hasReply,
  pendingApprovals,
  onApprovalDecision,
  isSending,
}: TurnTimelineProps) {
  return (
    <div className="agent-turn-content">
      <AssistantExecution
        legacy={toolActivity}
        thinking={thinking}
        task={task}
        startedAt={startedAt}
        message={streamingStatus}
        isSending={isSending}
        active={Boolean(isSending && (!hasReply || toolActivity.some((item) => item.status === 'running')))}
        awaitingApproval={Boolean(isSending && pendingApprovals.length > 0)}
      />
      {pendingApprovals.map((approval) => (
        <ApprovalCard
          key={approval.approvalId}
          approval={approval}
          onDecision={(decision) => onApprovalDecision(approval.approvalId, decision)}
          disabled={!isSending}
        />
      ))}
    </div>
  );
}

/** Presentation-only deduplication: keep original messages and reference numbering intact. */
export function duplicateCollectionCards(messages: AssistantMessage[]): Set<string> {
  const seen = new Set<string>();
  const hidden = new Set<string>();
  for (const message of messages) {
    const widget = message.productWidget;
    if (!widget || !isArchivedImageGallery(widget)) continue;
    const images = [...new Set((widget.allImages || []).filter(Boolean))].sort();
    if (!images.length) continue;
    const key = JSON.stringify([widget.platform, images]);
    if (seen.has(key)) hidden.add(message.id);
    else seen.add(key);
  }
  return hidden;
}
