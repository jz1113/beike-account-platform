import { useSyncExternalStore } from 'react';
import { type AssistantMessage } from '@client/store';
import { Crosshair, Square } from 'lucide-react';
import { proxyMediaUrl } from '@client/shared/api/apiClient';
import { useI18n } from '@client/shared/i18n';
import { formatServiceError } from '@client/shared/i18n/serviceError';
import {
  focusCanvasWorkflowNode,
  getCanvasWorkflowRun,
  stopCanvasWorkflowRun,
  subscribeCanvasWorkflowRuns,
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
  workshop: 'assistant.workflowBar.kindWorkshop',
  sales: 'assistant.workflowBar.kindSales',
} as const;

function CanvasWorkflowRunCard({
  action,
  onPreviewMedia,
}: {
  action: CanvasWorkflowAction;
  onPreviewMedia?: (url: string, type: 'image' | 'video') => void;
}) {
  const { t } = useI18n();
  const run = useSyncExternalStore(subscribeCanvasWorkflowRuns, () => getCanvasWorkflowRun(action.operationId));
  const projectId = run?.projectId ?? action.projectId;
  const stage = run?.stage;
  const kind = (run?.kind ?? action.kind) === 'sales' ? 'sales' : 'workshop';
  const isActive = stage === 'queued' || stage === 'prompting' || stage === 'rendering';
  const displayName = run?.title || action.title || action.brief?.slice(0, 36);
  const statusLabel = run?.stepLabel || t(stage ? workflowStageLabel[stage] : 'assistant.execution.resultOnCanvas');
  return (
    <section
      aria-label={t('assistant.execution.workflowProgress')}
      className="agent-canvas-draft agent-workflow-run"
      data-stage={stage ?? 'unknown'}
    >
      <div className="agent-workflow-head">
        <div className="agent-workflow-title">
          <strong>
            {t(workflowKindTitleKey[kind])}{displayName && ` · ${displayName}`}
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

      {run?.videoUrl && (
        <video
          src={proxyMediaUrl(run.videoUrl, { asVideo: true })}
          poster={run.resultUrl ? proxyMediaUrl(run.resultUrl) : undefined}
          controls
          playsInline
          preload="metadata"
          className="agent-workflow-video"
        />
      )}
      {!run?.videoUrl && run?.resultUrl && (
        <button
          type="button"
          className="agent-workflow-media-btn"
          onClick={() => onPreviewMedia?.(run.resultUrl!, 'image')}
          title={t('assistant.previewImage')}
        >
          <img src={proxyMediaUrl(run.resultUrl)} alt={t('assistant.execution.generatedImage')} />
        </button>
      )}
      {run?.audioUrl && (
        <audio src={proxyMediaUrl(run.audioUrl)} controls preload="metadata" className="agent-workflow-audio" />
      )}
      {run?.textExcerpt && <p className="agent-workflow-excerpt">{run.textExcerpt}</p>}
      {run?.error && (
        <p role="alert" className="agent-workflow-error">
          {formatServiceError(run.error, t, 'assistant.execution.workflowFailed')}
        </p>
      )}
    </section>
  );
}

/** 助手调度的画布工作流运行进度；生图和短片任务在后台继续，不阻塞对话流。 */
export function CanvasWorkflowRunCards({
  message,
  onPreviewMedia,
}: {
  message: AssistantMessage;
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
      onPreviewMedia={onPreviewMedia}
    />
  ));
}
