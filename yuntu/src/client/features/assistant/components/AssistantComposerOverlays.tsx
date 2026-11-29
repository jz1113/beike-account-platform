import { type RefObject, useId } from 'react';
import { FileSpreadsheet, FileText, Film, FolderOpen, Image as ImageIcon, PanelsTopLeft, Play, X } from 'lucide-react';
import { useI18n } from '@client/shared/i18n';
import { AssistantSkillCardIcon } from '@client/shared/icons/assistant/AssistantIcons';
import type { MediaAttachment } from '@client/store';
import { proxyMediaUrl } from '@client/shared/api/apiClient';
import { isVideoMediaUrl } from '@client/shared/media/mediaHelper';
import type { AssistantSkill } from '@shared/domain/assistant/skills/types';
import { skillDisplayDescription } from '@shared/domain/assistant/skills/skillDisplay';
import {
  clearActiveStagedCanvasBatch,
  setStagedCanvasFolderRatio,
  type StagedCanvasBatch,
} from '@client/shared/workspace/canvasBatchStaging';
import type { CanvasReferenceCandidate } from '@client/shared/workspace/canvasWorkspace';

export type AssistantMentionOption = {
  id: string;
  name?: string;
  source: string;
  mentionName?: string;
  url?: string;
  thumbnailUrl?: string;
  node?: CanvasReferenceCandidate;
};

export const assistantNodeIcons = {
  text: FileText,
  image: ImageIcon,
  video: Film,
  node: PanelsTopLeft,
};

export function AssistantAttachmentPreviewStrip({
  attachments,
  resolveAssistantMediaSrc,
  onPreview,
  onRemove,
}: {
  attachments: MediaAttachment[];
  resolveAssistantMediaSrc: (rawUrl?: string | null, asVideo?: boolean) => string;
  onPreview: (preview: { url: string; type: 'image' | 'video'; poster?: string }) => void;
  onRemove: (index: number, mentionName?: string) => void;
}) {
  const { t } = useI18n();
  if (attachments.length === 0) return null;

  return (
    <div className="flex items-center gap-2 overflow-x-auto pb-2 mb-2 animate-fade-in">
      {attachments.map((att, idx) => (
        <div
          key={idx}
          className="relative w-16 h-16 rounded-xl overflow-hidden border border-slate-200 shrink-0 bg-slate-100 group/att shadow-2xs dark:bg-white/10 dark:border-white/10"
        >
          {att.type === 'document' ? (
            <div className="w-full h-full flex flex-col items-center justify-center gap-0.5 bg-indigo-50 px-1 dark:bg-indigo-950/40">
              <FileText className="w-4 h-4 text-indigo-600 dark:text-indigo-300" />
              <span className="text-[9px] text-indigo-800 dark:text-indigo-200 font-medium truncate max-w-full px-0.5">
                {att.name || t('assistant.document')}
              </span>
            </div>
          ) : (
            <button
              type="button"
              className="absolute inset-0 w-full h-full cursor-pointer"
              title={t(att.type === 'video' ? 'assistant.previewVideo' : 'assistant.previewImage')}
              onClick={() => {
                if (att.type === 'video' && att.url) {
                  onPreview({ url: att.url, type: 'video', poster: att.thumbnailUrl });
                } else if (att.url || att.thumbnailUrl) {
                  onPreview({ url: att.url || att.thumbnailUrl || '', type: 'image' });
                }
              }}
            >
              {att.type === 'video' && (!att.thumbnailUrl || isVideoMediaUrl(att.thumbnailUrl)) ? (
                <video
                  src={resolveAssistantMediaSrc(att.url, true)}
                  muted
                  playsInline
                  preload="metadata"
                  className="w-full h-full object-cover pointer-events-none"
                />
              ) : (
                <img
                  src={resolveAssistantMediaSrc(att.thumbnailUrl || att.url, false)}
                  alt=""
                  referrerPolicy="no-referrer"
                  onError={(e) => {
                    const target = e.currentTarget;
                    const u = att.thumbnailUrl || att.url;
                    if (
                      !target.dataset.hasRetried &&
                      u &&
                      !u.startsWith('data:') &&
                      !u.startsWith('blob:')
                    ) {
                      target.dataset.hasRetried = 'true';
                      target.src = proxyMediaUrl(u);
                    }
                  }}
                  className="w-full h-full object-cover"
                />
              )}
              {att.type === 'video' && (
                <div className="absolute inset-0 bg-black/40 flex items-center justify-center pointer-events-none">
                  <Play className="w-3.5 h-3.5 text-white fill-white" />
                </div>
              )}
            </button>
          )}
          <button
            type="button"
            aria-label={t('promptBar.removeNamedAttachment', { name: att.name || idx + 1 })}
            onClick={(e) => {
              e.stopPropagation();
              onRemove(idx, att.mentionName);
            }}
            className="absolute top-1 right-1 w-4 h-4 rounded-full bg-slate-900/80 hover:bg-red-500 text-white flex items-center justify-center transition-colors shadow-2xs z-10 cursor-pointer"
          >
            <X className="w-2.5 h-2.5" />
          </button>
        </div>
      ))}
    </div>
  );
}

export function AssistantComposerPopovers({
  hasCanvasContext,
  atQuery,
  mentionMenuRef,
  mentionOptions,
  safeAtActiveIdx,
  setAtActiveIdx,
  onSelectMention,
  hasImageAttachment,
  onAddImages,
  resolveAssistantMediaSrc,
  slashQuery,
  slashMenuRef,
  slashOptions,
  safeSlashActiveIdx,
  setSlashActiveIdx,
  onSelectSkill,
}: {
  hasCanvasContext: boolean;
  atQuery: string | null;
  mentionMenuRef: RefObject<HTMLDivElement | null>;
  mentionOptions: AssistantMentionOption[];
  safeAtActiveIdx: number;
  setAtActiveIdx: (idx: number) => void;
  onSelectMention: (option: AssistantMentionOption) => void;
  hasImageAttachment: boolean;
  onAddImages: () => void;
  resolveAssistantMediaSrc: (rawUrl?: string | null, asVideo?: boolean) => string;
  slashQuery: string | null;
  slashMenuRef: RefObject<HTMLDivElement | null>;
  slashOptions: AssistantSkill[];
  safeSlashActiveIdx: number;
  setSlashActiveIdx: (idx: number) => void;
  onSelectSkill: (skill: AssistantSkill) => void;
}) {
  const { t } = useI18n();
  const mentionListId = useId();
  const slashListId = useId();

  return (
    <>
      {atQuery !== null && (
        <div
          ref={mentionMenuRef}
          className="agent-popover agent-image-mentions"
          onMouseDown={(e) => e.preventDefault()}
        >
          <div className="agent-popover-heading">
            <span>{t(hasCanvasContext ? 'assistant.mentionCanvas' : 'assistant.mentionImage')}</span>
            <span>{t('assistant.mentionKeys')}</span>
          </div>
          <div
            role="listbox"
            id={`${mentionListId}-images`}
            aria-label={t(hasCanvasContext ? 'assistant.mentionOptions' : 'assistant.mentionImageOptions')}
            className="agent-image-mention-list"
          >
            {mentionOptions.map((item, index) => {
              const Icon = assistantNodeIcons[item.node?.kind || 'node'];
              const nodeImageUrl = item.node?.imageUrl;
              const nodeVideoUrl = item.node?.videoUrl;
              return (
                <button
                  key={item.id}
                  type="button"
                  role="option"
                  id={`${mentionListId}-image-${index}`}
                  aria-selected={index === safeAtActiveIdx}
                  onMouseMove={() => setAtActiveIdx(index)}
                  onClick={() => onSelectMention(item)}
                >
                  {item.node ? (
                    nodeImageUrl ? (
                      <span className="agent-mention-thumb">
                        <img
                          src={proxyMediaUrl(nodeImageUrl, { thumb: true, width: 96 })}
                          alt=""
                          referrerPolicy="no-referrer"
                        />
                        {nodeVideoUrl && (
                          <span className="agent-mention-video-badge">
                            <Play size={10} className="fill-current" />
                          </span>
                        )}
                      </span>
                    ) : nodeVideoUrl ? (
                      <span className="agent-mention-thumb">
                        <video
                          src={proxyMediaUrl(nodeVideoUrl, { asVideo: true })}
                          muted
                          playsInline
                          preload="metadata"
                        />
                        <span className="agent-mention-video-badge">
                          <Play size={10} className="fill-current" />
                        </span>
                      </span>
                    ) : (
                      <span className="agent-mention-node">
                        <Icon size={15} aria-hidden="true" />
                      </span>
                    )
                  ) : (
                    <img
                      src={resolveAssistantMediaSrc(item.thumbnailUrl || item.url, false)}
                      alt=""
                      referrerPolicy="no-referrer"
                    />
                  )}
                  <span>
                    <strong>{item.name || t('assistant.unnamedImage')}</strong>
                    <small>
                      {item.mentionName ? `@${item.mentionName} · ` : ''}
                      {item.source}
                    </small>
                  </span>
                </button>
              );
            })}
          </div>
          {!mentionOptions.length && (
            <p className="agent-empty-result">
              {t(
                hasCanvasContext
                  ? 'assistant.noCanvasReferences'
                  : hasImageAttachment
                    ? 'assistant.noImageReferences'
                    : 'assistant.addImagesFirst',
              )}
            </p>
          )}
          <button
            type="button"
            className="agent-mention-upload"
            onClick={onAddImages}
          >
            ＋ {t('assistant.addImages')}
          </button>
        </div>
      )}

      {slashQuery !== null && (
        <div
          ref={slashMenuRef}
          className="agent-popover agent-image-mentions"
          onMouseDown={(e) => e.preventDefault()}
        >
          <div className="agent-popover-heading">
            <span>{t('assistant.slashSkills')}</span>
            <span>{t('assistant.mentionKeys')}</span>
          </div>
          <div
            role="listbox"
            id={slashListId}
            aria-label={t('assistant.chooseSkill')}
            className="agent-image-mention-list"
          >
            {slashOptions.map((skill, idx) => (
              <button
                key={skill.id}
                type="button"
                role="option"
                aria-selected={idx === safeSlashActiveIdx}
                onMouseMove={() => setSlashActiveIdx(idx)}
                onClick={() => onSelectSkill(skill)}
              >
                <AssistantSkillCardIcon skill={skill} size="sm" logoPaddingClass="p-[3px]" className="!h-6 !w-6 !rounded-[7px] shrink-0" />
                <span>
                  <strong>{skill.displayName || skill.name}</strong>
                  <small>{skillDisplayDescription(skill)}</small>
                </span>
              </button>
            ))}
          </div>
          {!slashOptions.length && (
            <p className="agent-empty-result">{t('assistant.noSkills')}</p>
          )}
        </div>
      )}
    </>
  );
}

export function AssistantPendingFollowChips({
  refs,
  unavailableLabel,
  onInclude,
}: {
  refs: ReadonlyArray<{ id: string; mentionName: string; node?: CanvasReferenceCandidate }>;
  unavailableLabel: string;
  onInclude: (ref: { id: string; mentionName: string; node?: CanvasReferenceCandidate }) => void;
}) {
  const { t } = useI18n();
  if (refs.length === 0) return null;

  return (
    <>
      {refs.map((ref) => {
        const Icon = assistantNodeIcons[ref.node?.kind || 'node'];
        const coverUrl = ref.node?.imageUrl;
        const videoUrl = ref.node?.videoUrl;
        return (
          <button
            key={ref.id}
            type="button"
            data-canvas-pending="true"
            title={`${t('assistant.followSelection')} · ${ref.node?.title || ref.mentionName}`}
            onClick={(e) => {
              e.stopPropagation();
              onInclude(ref);
            }}
            className="inline-flex h-6 max-w-[180px] shrink-0 items-center gap-1.5 rounded-[8px] border border-dashed border-slate-300/90 bg-white/60 px-1.5 text-[13px] text-slate-700 opacity-65 hover:border-[#0690ae] hover:opacity-100 dark:border-[#525252] dark:bg-transparent dark:text-[#ececec] dark:hover:border-[#07b8dd] transition-all cursor-pointer"
          >
            {coverUrl ? (
              <span className="relative inline-flex size-4 shrink-0 overflow-hidden rounded-[4px] bg-black/25">
                <img src={proxyMediaUrl(coverUrl, { thumb: true, width: 64 })} alt="" className="size-4 object-cover" />
                {videoUrl && (
                  <span className="absolute inset-0 flex items-center justify-center bg-black/35 text-white">
                    <Play className="size-2.5 fill-current" />
                  </span>
                )}
              </span>
            ) : videoUrl ? (
              <span className="relative inline-flex size-4 shrink-0 overflow-hidden rounded-[4px] bg-black/35">
                <video src={proxyMediaUrl(videoUrl, { asVideo: true })} muted playsInline preload="metadata" className="size-4 object-cover" />
                <span className="absolute inset-0 flex items-center justify-center bg-black/35 text-white">
                  <Play className="size-2.5 fill-current" />
                </span>
              </span>
            ) : (
              <span className="inline-flex size-4 shrink-0 items-center justify-center rounded-[4px] bg-slate-200/80 text-slate-600 dark:bg-white/12 dark:text-zinc-300">
                <Icon size={11} aria-hidden="true" />
              </span>
            )}
            <span className="truncate leading-[16px]">{ref.node?.title || unavailableLabel}</span>
          </button>
        );
      })}
    </>
  );
}

export function AssistantStagedBatchBar({
  sessionId,
  stagedBatch,
}: {
  sessionId: string;
  stagedBatch: StagedCanvasBatch;
}) {
  const { t } = useI18n();
  const count = stagedBatch.sourceKind === 'folder' ? stagedBatch.files.length : stagedBatch.rows.length;
  const isFolder = stagedBatch.sourceKind === 'folder';

  return (
    <div className="agent-workflow-bar" data-staged="true" role="region" aria-label={t('assistant.workflowBar.stagedLabel')}>
      <span className="agent-workflow-bar-main">
        {isFolder ? <FolderOpen size={13} aria-hidden="true" /> : <FileSpreadsheet size={13} aria-hidden="true" />}
        <strong title={stagedBatch.name}>{stagedBatch.name}</strong>
        <small>· {t('assistant.workflowBar.batchCount', { count })}</small>
      </span>
      <span className="agent-workflow-bar-actions">
        {isFolder ? (
          <button
            type="button"
            className="agent-workflow-chip"
            title={t('assistant.workflowBar.toggleFolderRatioHint')}
            onClick={() =>
              setStagedCanvasFolderRatio(sessionId, stagedBatch.ratioMode === '4:3' ? '3:4' : '4:3')
            }
          >
            {t(
              stagedBatch.ratioMode === '4:3'
                ? 'assistant.workflowBar.ratioLandscape'
                : 'assistant.workflowBar.ratioPortrait',
            )}
          </button>
        ) : (
          <span className="agent-workflow-chip" data-readonly="true" title={t('assistant.workflowBar.followSheetHint')}>
            {t('assistant.workflowBar.followSheet')}
          </span>
        )}
        <button
          type="button"
          className="agent-workflow-icon-btn"
          aria-label={t('assistant.workflowBar.clearBatch')}
          title={t('assistant.workflowBar.clearBatch')}
          onClick={() => clearActiveStagedCanvasBatch(sessionId, true)}
        >
          <X size={13} />
        </button>
      </span>
    </div>
  );
}
