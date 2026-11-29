import { useState, useSyncExternalStore } from 'react';
import { type AssistantMessage } from '@client/store';
import { Crosshair, Download, RotateCcw, Square } from 'lucide-react';
import { proxyMediaUrl } from '@client/shared/api/apiClient';
import { useI18n } from '@client/shared/i18n';
import { formatServiceError } from '@client/shared/i18n/serviceError';
import {
  downloadCanvasWorkflowBatch,
  focusCanvasWorkflowNode,
  getCanvasWorkflowRun,
  retryCanvasWorkflowBatchFailed,
  stopCanvasWorkflowRun,
  subscribeCanvasWorkflowRuns,
  useCanvasWorkflowStatus,
} from '@client/shared/workspace/canvasWorkspace';
import { canvasWorkflowActionSchema, type CanvasWorkflowAction } from '@shared/contracts/assistant';

const workflowStageLabel = {
  queued: 'assistant.execution.queued',
  prompting: 'assistant.execution.prompting',
  rendering: 'assistant.execution.rendering',
  done: 'assistant.execution.finished',
  error: 'assistant.execution.incomplete',
  stopped: 'assistant.execution.workflowStopped',
} as const;

const workflowKindTitleKey = {
  poster: 'assistant.workflowBar.kindPoster',
  workshop: 'assistant.workflowBar.kindWorkshop',
  sales: 'assistant.workflowBar.kindSales',
} as const;

function CanvasWorkflowRunCard({
  action,
  showToast,
  onPreviewMedia,
}: {
  action: CanvasWorkflowAction;
  showToast: (msg: string) => void;
  onPreviewMedia?: (url: string, type: 'image' | 'video') => void;
}) {
  const { t } = useI18n();
  const [busyAction, setBusyAction] = useState<'zip' | 'retry' | null>(null);
  const run = useSyncExternalStore(subscribeCanvasWorkflowRuns, () => getCanvasWorkflowRun(action.operationId));
  const projectId = run?.projectId ?? action.projectId;
  const isBatchStage = Boolean(action.stage?.startsWith('batch_'));
  const hostStatus = useCanvasWorkflowStatus(isBatchStage && !run ? projectId : undefined);
  const persistedBatch = !run && isBatchStage ? hostStatus?.batch : undefined;
  const stage = run?.stage
    ?? (persistedBatch?.running
      ? 'rendering'
      : persistedBatch
        ? persistedBatch.completed === 0 && persistedBatch.failed > 0
          ? 'error'
          : 'done'
        : undefined);
  const kind = run?.kind ?? action.kind ?? 'poster';
  const isActive = stage === 'queued' || stage === 'prompting' || stage === 'rendering';
  const batchTotal = run?.batchTotal ?? persistedBatch?.total ?? 0;
  const batchDone = run?.batchDone ?? persistedBatch?.completed ?? 0;
  const batchFailed = run?.batchFailed ?? persistedBatch?.failed ?? 0;
  const canDownloadZip = Boolean(run ? run.canDownloadZip : (persistedBatch?.completed ?? 0) > 0);
  const isBatch = batchTotal > 0;
  const displayName =
    run?.title || persistedBatch?.name || action.title || action.brief?.slice(0, 36) || t('assistant.execution.defaultCover');
  const statusLabel = run?.stepLabel || t(stage ? workflowStageLabel[stage] : 'assistant.execution.coverOnCanvas');
  const settledCount = batchDone + batchFailed;
  const progressPct = isBatch && batchTotal ? Math.min(100, Math.round((settledCount / batchTotal) * 100)) : 0;

  return (
    <section
      aria-label={t('assistant.execution.coverProgress')}
      className="agent-canvas-draft agent-workflow-run"
      data-stage={stage ?? 'unknown'}
    >
      <div className="agent-workflow-head">
        <div className="agent-workflow-title">
          <strong>
            {t(workflowKindTitleKey[kind])} · {displayName}
          </strong>
          <span>{statusLabel}</span>
        </div>
        <div className="agent-workflow-controls">
          <button
            type="button"
            className="agent-workflow-btn"
            onClick={() => focusCanvasWorkflowNode(projectId, run?.focusNodeId)}
            title={t('assistant.workflowBar.focusNode')}
          >
            <Crosshair size={12} aria-hidden="true" />
            <span>{t('assistant.workflowBar.focusShort')}</span>
          </button>
          {isActive && (
            <button
              type="button"
              className="agent-workflow-btn"
              data-danger="true"
              onClick={() => stopCanvasWorkflowRun(action.operationId, projectId)}
            >
              <Square size={10} className="fill-current" aria-hidden="true" />
              <span>{t('assistant.workflowBar.stopRun')}</span>
            </button>
          )}
        </div>
      </div>

      {isBatch && (
        <div className="agent-workflow-batch">
          <div className="agent-workflow-progress-track" aria-hidden="true">
            <div className="agent-workflow-progress-fill" style={{ width: `${progressPct}%` }} />
          </div>
          <div className="agent-workflow-batch-meta">
            <span>
              {t('assistant.workflowBar.batchSummary', {
                done: batchDone,
                failed: batchFailed,
                total: batchTotal,
              })}
            </span>
            <span>{progressPct}%</span>
          </div>
          {run?.previewUrls && run.previewUrls.length > 0 && (
            <div className="agent-workflow-thumbs">
              {run.previewUrls.map((url, idx) => (
                <button
                  key={`${url}-${idx}`}
                  type="button"
                  onClick={() => onPreviewMedia?.(url, 'image')}
                  title={t('assistant.previewImage')}
                >
                  <img src={proxyMediaUrl(url, { thumb: true, width: 240 })} alt="" />
                </button>
              ))}
            </div>
          )}
          {!isActive && (batchFailed > 0 || (canDownloadZip && batchDone > 0)) && (
            <div className="agent-workflow-batch-actions">
              {batchFailed > 0 && (
                <button
                  type="button"
                  className="agent-workflow-btn"
                  disabled={busyAction !== null}
                  onClick={() => {
                    setBusyAction('retry');
                    void retryCanvasWorkflowBatchFailed(action.operationId, projectId)
                      .catch((err: unknown) => showToast(err instanceof Error ? err.message : t('assistant.execution.toolFailed')))
                      .finally(() => setBusyAction(null));
                  }}
                >
                  <RotateCcw size={12} aria-hidden="true" />
                  <span>{t('assistant.workflowBar.retryFailed', { count: batchFailed })}</span>
                </button>
              )}
              {canDownloadZip && batchDone > 0 && (
                <button
                  type="button"
                  className="agent-workflow-btn"
                  data-primary="true"
                  disabled={busyAction !== null}
                  onClick={() => {
                    setBusyAction('zip');
                    void downloadCanvasWorkflowBatch(projectId)
                      .catch((err: unknown) => showToast(err instanceof Error ? err.message : t('assistant.execution.toolFailed')))
                      .finally(() => setBusyAction(null));
                  }}
                >
                  <Download size={12} aria-hidden="true" />
                  <span>{t('assistant.workflowBar.downloadZip', { count: batchDone })}</span>
                </button>
              )}
            </div>
          )}
        </div>
      )}

      {!isBatch && run?.videoUrl && (
        <video
          src={proxyMediaUrl(run.videoUrl, { asVideo: true })}
          poster={run.resultUrl ? proxyMediaUrl(run.resultUrl) : undefined}
          controls
          playsInline
          preload="metadata"
          className="agent-workflow-video"
        />
      )}
      {!isBatch && !run?.videoUrl && run?.resultUrl && (
        <button
          type="button"
          className="agent-workflow-media-btn"
          onClick={() => onPreviewMedia?.(run.resultUrl!, 'image')}
          title={t('assistant.previewImage')}
        >
          <img src={proxyMediaUrl(run.resultUrl)} alt={t('assistant.execution.generatedCover')} />
        </button>
      )}
      {run?.audioUrl && (
        <audio src={proxyMediaUrl(run.audioUrl)} controls preload="metadata" className="agent-workflow-audio" />
      )}
      {run?.textExcerpt && <p className="agent-workflow-excerpt">{run.textExcerpt}</p>}
      {run?.error && (
        <p role="alert" className="agent-workflow-error">
          {formatServiceError(run.error, t, 'assistant.execution.coverFailed')}
        </p>
      )}
    </section>
  );
}

/** 助手调度的画布工作流运行进度；生图/短片/批量任务在后台继续，不阻塞对话流。 */
export function CanvasWorkflowRunCards({
  message,
  showToast,
  onPreviewMedia,
}: {
  message: AssistantMessage;
  showToast: (msg: string) => void;
  onPreviewMedia?: (url: string, type: 'image' | 'video') => void;
}) {
  const runs = (message.items ?? []).flatMap(item => {
    if (item.kind !== 'toolCall' && item.kind !== 'toolResult') return [];
    const parsed = canvasWorkflowActionSchema.safeParse(item.action);
    return parsed.success ? [parsed.data] : [];
  });
  return runs.map(run => (
    <CanvasWorkflowRunCard
      key={run.operationId}
      action={run}
      showToast={showToast}
      onPreviewMedia={onPreviewMedia}
    />
  ));
}
