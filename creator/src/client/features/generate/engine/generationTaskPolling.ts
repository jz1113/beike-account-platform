import { gatewayFetch } from '@client/shared/api/modelRequests';
import { getGatewayClientHeaders } from '@client/shared/api/gatewayClient';
import { peekDepthSubmit } from '@client/shared/api/generation/depthGeneration';
import { accumulateTransientPollFailure,classifyGenerationPollResult,isTransientPollError } from '@client/shared/api/generation/generationErrors';
import { GENERATION_QUERY_RETRY_HINT,SUBMISSION_RECOVERY_HINT } from '@client/shared/api/generation/generationRecovery';
import { storageConfigHeaders } from '@client/shared/api/storagePreferences';
import { readReportedUsage,recordMediaTaskUsage } from '@client/shared/utils/modelUsage';
import { useAppStore,type GenerationTask } from '@client/store';
import { isImageTaskActive } from '@shared/domain/core/taskStatus';
import { formatUserError } from "@shared/domain/models/upstreamErrors";
import { isSandVideoModel } from '@shared/domain/media/video';
import {
forgetSubmissionRequestError,
getMaxPollCount,
isDepthImageTask,
isDepthVideoTask,
isSubmissionInFlight,
isVideoTask,
nextSubmissionRecovery,
SLOW_POLL_HINT,
submissionRequestError,
} from './generationTaskSubmitter';
import type { TaskUpdater } from './recoverAgentTurn';

const pollingTaskIds = new Set<string>();
const probingTaskIds = new Set<string>();

/** Sand shares a read quota across an organization's tasks. Serve the oldest due receipt first. */
function dueGenerationPolls(tasks: GenerationTask[], counts: Record<string, number>) {
  const sand = tasks.filter(task => isSandVideoModel(task.model));
  if (!sand.length) return tasks;
  const due = tasks.filter(task => !isSandVideoModel(task.model));
  const now = Date.now();
  if (now - (counts._sandLastRead ?? -Infinity) < 4_000) return due;
  const lastRead = (task: GenerationTask) => counts[`_sandRead_${task.id}`] ?? -Infinity;
  const oldest = sand.filter(task => !pollingTaskIds.has(task.id) && !isSubmissionInFlight(task.id))
    .reduce<GenerationTask | undefined>((previous, task) => !previous || lastRead(task) < lastRead(previous) ? task : previous, undefined);
  if (oldest && now - lastRead(oldest) >= 10_000) {
    counts._sandLastRead = now;
    counts[`_sandRead_${oldest.id}`] = now;
    due.push(oldest);
  }
  return due;
}

export const FAILED_TASK_PROBE_MAX_ATTEMPTS = {
  timeout: 12,
  other: 4,
} as const;

function pollRequestSignal(ms: number, signal?: AbortSignal): AbortSignal | undefined {
  const timeout = typeof AbortSignal !== 'undefined' && typeof AbortSignal.timeout === 'function'
    ? AbortSignal.timeout(ms)
    : undefined;
  if (!signal) return timeout;
  if (!timeout) return signal;
  if (typeof AbortSignal.any === 'function') {
    return AbortSignal.any([signal, timeout]);
  }
  const combined = new AbortController();
  const forward = (source: AbortSignal) => () => {
    if (!combined.signal.aborted) combined.abort(source.reason);
  };
  if (signal.aborted) combined.abort(signal.reason);
  else if (timeout.aborted) combined.abort(timeout.reason);
  else {
    signal.addEventListener('abort', forward(signal), { once: true });
    timeout.addEventListener('abort', forward(timeout), { once: true });
  }
  return combined.signal;
}

function recordFinishedTaskUsage(task: GenerationTask, data: { taskId?: unknown; recordId?: unknown; usage?: unknown } | null, complete = false) {
  if (!task.usageScope || (!complete && !readReportedUsage(data?.usage))) return;
  const reportedId = typeof data?.taskId === 'string' ? data.taskId : '';
  recordMediaTaskUsage({
    localTaskId: task.id,
    recordId: typeof data?.recordId === 'string' ? data.recordId : task.dbId,
    scope: task.usageScope,
    taskId: reportedId || task.taskId,
    modelId: task.model || 'unknown',
    type: task.mediaType === 'audio' ? 'audio' : isVideoTask(task) ? 'video' : 'image',
    mediaCount: complete ? 1 : 0,
    success: complete,
    billableCount: 1,
    duration: task.videoDuration,
    resolution: isVideoTask(task) ? task.videoResolution : undefined,
    usage: data?.usage,
  });
}

export async function pollTasksOnce(
  tasks: GenerationTask[],
  update: TaskUpdater,
  pollCounts: Record<string, number>,
  slowPollIds: Set<string>,
  options?: {
    skipTimeout?: boolean;
    skipCountIncrement?: boolean;
    location?: string;
    pollFailureCounts?: Record<string, number>;
    signal?: AbortSignal;
  },
) {
  const noPersist = { persist: false as const };
  const pollFailureCounts = options?.pollFailureCounts || {};
  const signal = options?.signal;
  if (signal?.aborted) return;

  await Promise.allSettled(
    dueGenerationPolls(tasks, pollCounts).map(async (t) => {
      if (signal?.aborted) return;
      if (t.mediaType === 'agent' || t.id.startsWith('agent-task-')) return;
      if (pollingTaskIds.has(t.id)) return;
      pollingTaskIds.add(t.id);
      try {
      const depthVideo = isDepthVideoTask(t);
      const video = isVideoTask(t);
      const maxCount = getMaxPollCount(t);
      const recovering = Boolean(t.submissionRecoveryRequired && !t.taskId);
      const requiresClosure = !depthVideo && !isDepthImageTask(t) && !video;
      let count = pollCounts[t.id] || 0;

      // 原请求还在飞时不要累计核对次数。同步出图可能要几分钟，记录要等提交返回后才写入。
      if (recovering && isSubmissionInFlight(t.id)) return;

      if (!recovering && !options?.skipCountIncrement) {
        count += 1;
        pollCounts[t.id] = count;
      }

      if (!recovering && !options?.skipTimeout && count > maxCount) {
        slowPollIds.add(t.id);
        update(
          t.id,
          {
            status: 'IN_PROGRESS',
            progress: '97%',
            failReason: SLOW_POLL_HINT,
          },
          noPersist,
        );
        return;
      }

      if (recovering && !t.submissionUnconfirmed) {
        update(t.id, { failReason: SUBMISSION_RECOVERY_HINT }, noPersist);
      } else if (!recovering && options?.skipTimeout) {
        update(t.id, { progress: '97%', failReason: SLOW_POLL_HINT }, noPersist);
      } else if (!recovering) {
        const dynamicProgress = Math.min(97, Math.floor(15 + (count / maxCount) * 82));
        update(t.id, { progress: `${dynamicProgress}%`, failReason: undefined }, noPersist);
      }

      try {
        const isAudio = t.mediaType === 'audio';
        const pollEndpoint = depthVideo
          ? '/api/generate/depth-video'
          : isDepthImageTask(t)
            ? '/api/generate/depth-image'
          : video
            ? '/api/generate/video'
          : isAudio
            ? '/api/generate/audio'
            : '/api/generate/image';
        const queryParams = new URLSearchParams(recovering ? { taskKey: t.id, model: t.model } : { taskId: t.taskId!, model: t.model });
        if (recovering && (video || requiresClosure)) queryParams.set('closeMissing', 'true');
        if (t.canvasProjectId && !video && !isAudio && !isDepthImageTask(t) && !depthVideo) queryParams.set('requireRoute', 'true');
        const taskGatewayHeaders = getGatewayClientHeaders(t.modelRouteKey || t.model, pollEndpoint === '/api/generate/image' ? 'image' : undefined);

        const res = await gatewayFetch(`${pollEndpoint}?${queryParams.toString()}`, {
          headers: {
            ...taskGatewayHeaders,
            ...(t.dbId ? { 'x-task-record-id': t.dbId } : {}),
            ...storageConfigHeaders(),
          },
          signal: pollRequestSignal(20_000, signal),
        });
        if (signal?.aborted) return;

        const data = await res.json().catch(() => null);
        if (signal?.aborted) return;
        if (data?.usage) recordFinishedTaskUsage(t, data);
        if (data?.code === 'task_route_changed' || data?.code === 'task_route_unavailable') {
          update(t.id, { routeQueryBlock: String(data.error || '无法核对原任务渠道，请恢复原渠道后继续查询') }, noPersist);
          return;
        }

        if (res.ok && t.routeQueryBlock) update(t.id, { routeQueryBlock: undefined }, noPersist);

        if (recovering && data?.submissionPending === true) {
          delete pollCounts[t.id];
          update(t.id, {
            status: 'IN_PROGRESS',
            progress: '15%',
            submissionRecoveryRequired: true,
              submissionUnconfirmed: false,
            failReason: SUBMISSION_RECOVERY_HINT,
          }, noPersist);
          return;
        }
        if (recovering && res.ok && isUnrecordedSubmission(data)) {
          const decision = nextSubmissionRecovery(pollCounts[t.id] || 0, 'missing', submissionRequestError(t.id));
          if (decision.abandon && !requiresClosure) {
            forgetSubmissionRequestError(t.id);
            slowPollIds.delete(t.id);
            delete pollCounts[t.id];
            delete pollFailureCounts[t.id];
            update(t.id, {
              status: 'FAILURE',
              progress: '0%',
              failReason: decision.reason,
              submissionRecoveryRequired: false,
            });
            return;
          }
          pollCounts[t.id] = decision.count;
          update(t.id, { failReason: SUBMISSION_RECOVERY_HINT }, noPersist);
          return;
        }
        const recoveredTaskId = recovering && (!isAudio || data?.submissionUnknown !== true) && typeof data?.taskId === 'string' && data.taskId && !String(data.taskId).startsWith('pending_') ? data.taskId : undefined;
        let outcome = classifyGenerationPollResult(data, { httpOk: res.ok, httpStatus: res.status });
        // Authentication/query errors cannot prove that an unknown POST was rejected.
        if (recovering && outcome === 'failure' && !recoveredTaskId && data?.submissionRejected !== true && !isStoredSubmissionFailure(data)) outcome = 'pending';
        const recordLink = typeof data?.recordId === 'string' && !t.dbId ? { dbId: data.recordId } : {};
        const recoveredLink = {
          ...recordLink,
          ...(recoveredTaskId ? { taskId: recoveredTaskId, submissionRecoveryRequired: false } : {}),
          ...(recovering && typeof data?.model === 'string' && data.model ? { model: data.model } : {}),
          ...(t.submissionUnconfirmed ? { submissionUnconfirmed: false } : {}),
        };

        if (outcome === 'success') {
          forgetSubmissionRequestError(t.id);
          slowPollIds.delete(t.id);
          delete pollCounts[t.id];
          delete pollCounts[`_start_${t.id}`];
          delete pollCounts[`_sandRead_${t.id}`];
          delete pollFailureCounts[t.id];
          recordFinishedTaskUsage(t, data, true);
          update(t.id, {
            status: 'SUCCESS',
            resultUrl: data.resultUrl,
            progress: '100%',
            failReason: undefined,
            submissionRecoveryRequired: false,
            ...recoveredLink,
          });
        } else if (outcome === 'failure') {
          forgetSubmissionRequestError(t.id);
          slowPollIds.delete(t.id);
          delete pollCounts[t.id];
          delete pollCounts[`_start_${t.id}`];
          delete pollCounts[`_sandRead_${t.id}`];
          delete pollFailureCounts[t.id];
          update(t.id, {
            status: 'FAILURE',
            progress: '0%',
            failReason: formatUserError(String(data?.failReason || data?.error || (depthVideo ? '深度动作捕捉生成失败' : '模型渲染失败'))),
            submissionRecoveryRequired: false,
            ...recoveredLink,
          });
        } else {
          delete pollFailureCounts[t.id];
          if (recoveredTaskId) {
            delete pollCounts[t.id];
            update(t.id, { ...recoveredLink, failReason: undefined });
          } else if (recovering && (t.mediaType === 'image' || !t.mediaType) && pollEndpoint === '/api/generate/image'
            && res.ok && data?.submissionUnknown === true && data.retryable === false) {
            const reason = typeof data.error === 'string' && data.error ? data.error : SUBMISSION_RECOVERY_HINT;
            if (!t.submissionUnconfirmed || t.failReason !== reason || recordLink.dbId) {
              update(t.id, { ...recordLink, submissionUnconfirmed: true, failReason: reason });
            }
          } else if (recordLink.dbId) {
            update(t.id, recordLink);
          } else if (!t.submissionUnconfirmed && (recovering || !res.ok || data?.retryable === true || data?.status === 'QUERY_FAILED')) {
            update(t.id, { failReason: data?.submissionUnknown && typeof data.error === 'string' ? data.error : recovering ? SUBMISSION_RECOVERY_HINT : GENERATION_QUERY_RETRY_HINT }, noPersist);
          } else if (depthVideo && data?.progress) {
            update(t.id, { progress: String(data.progress) }, noPersist);
          }
        }
      } catch (e) {
        if (signal?.aborted) return;
        if (recovering) {
          update(t.id, { failReason: SUBMISSION_RECOVERY_HINT }, noPersist);
          return;
        }
        if (!isTransientPollError(e)) {
          slowPollIds.delete(t.id);
          delete pollCounts[t.id];
          delete pollFailureCounts[t.id];
          update(t.id, {
            status: 'FAILURE',
            progress: '0%',
            failReason: e instanceof Error ? e.message : (depthVideo ? '深度动作捕捉生成失败' : '模型渲染失败'),
          });
          return;
        }
        const failuresFatal = accumulateTransientPollFailure(pollFailureCounts, t.id);
        console.warn(`[generationEngine] 轮询任务 ${t.id} 失败 (${options?.location || 'poll'}):`, e);
        if (failuresFatal) {
          update(t.id, {
            failReason: GENERATION_QUERY_RETRY_HINT,
          }, noPersist);
        }
      }
      } finally { pollingTaskIds.delete(t.id); }
    }),
  );
}

function isUnrecordedSubmission(data: { status?: unknown; submissionPending?: unknown; submissionUnknown?: unknown; taskId?: unknown } | null): boolean {
  if (!data || data.submissionPending === true || data.submissionUnknown === true) return false;
  // An uncertain receipt can already contain the real upstream ID. Poll that original task.
  if (typeof data.taskId === 'string' && data.taskId && !data.taskId.startsWith('pending_')) return false;
  return typeof data.status === 'string' && data.status.toUpperCase() === 'QUERY_FAILED';
}

function isStoredSubmissionFailure(data: { status?: unknown } | null): boolean {
  const status = typeof data?.status === 'string' ? data.status.trim().toUpperCase() : '';
  return status === 'FAILURE' || status === 'FAILED' || status === 'ERROR';
}

export function getOngoingGenerationTasks(): GenerationTask[] {
  return useAppStore
    .getState()
    .generationTasks.filter((t) => t.mediaType !== 'agent' && !t.id.startsWith('agent-task-') && isImageTaskActive(t.status) && (t.taskId || t.submissionRecoveryRequired) && !t.resultUrl);
}

export function isLocalUnsubmittedTask(t: GenerationTask): boolean {
  if (t.submissionRecoveryRequired || !isImageTaskActive(t.status) || t.taskId || t.resultUrl) return false;
  // A refreshed local depth task restores its exact File asynchronously in the submitter.
  if (isDepthImageTask(t) || isDepthVideoTask(t)) {
    return !t.dbId || t.id.startsWith('hub-gen-') || Boolean(peekDepthSubmit(t.id));
  }

  // 排除来自数据库历史同步的常规图文任务，绝不自动重新提交
  if (t.dbId && !t.id.startsWith('hub-gen-')) return false;

  return true;
}

export function getUnsubmittedGenerationTasks(): GenerationTask[] {
  return useAppStore.getState().generationTasks.filter(isLocalUnsubmittedTask);
}

export function failedTaskPollEndpoint(task: GenerationTask): string {
  if (isDepthVideoTask(task)) return '/api/generate/depth-video';
  if (isDepthImageTask(task)) return '/api/generate/depth-image';
  if (isVideoTask(task)) return '/api/generate/video';
  if (task.mediaType === 'audio') return '/api/generate/audio';
  return '/api/generate/image';
}

function isTerminalProbeRejection(res: Response, data: Record<string, unknown> | null): boolean {
  if (res.status === 400 || res.status === 404) return true;
  if (data?.submissionRejected === true) return true;
  const errCode = typeof data?.errorCode === 'string' ? data.errorCode : typeof data?.code === 'string' ? data.code : '';
  return errCode.startsWith('task_route_');
}

export async function probeFailedTasks(
  tasks: GenerationTask[],
  update: TaskUpdater,
  recoveredOnce: Set<string>,
  slowPollIds: Set<string>,
  options?: { probeCounts?: Record<string, number>; maxAttempts?: number; signal?: AbortSignal },
) {
  const probeCounts = options?.probeCounts;
  const maxAttempts = options?.maxAttempts;
  const signal = options?.signal;
  if (signal?.aborted) return;
  await Promise.allSettled(
    tasks.map(async (t) => {
      if (signal?.aborted) return;
      if (t.mediaType === 'agent' || t.id.startsWith('agent-task-')) return;
      if (recoveredOnce.has(t.id) || probingTaskIds.has(t.id)) return;
      if (probeCounts && maxAttempts !== undefined && (probeCounts[t.id] ?? 0) >= maxAttempts) return;
      probingTaskIds.add(t.id);
      if (probeCounts) {
        probeCounts[t.id] = (probeCounts[t.id] ?? 0) + 1;
      }
      try {
        const pollEndpoint = failedTaskPollEndpoint(t);
        const queryParams = new URLSearchParams({ taskId: t.taskId!, model: t.model, recheck_failed: '1' });
        if (t.canvasProjectId && pollEndpoint === '/api/generate/image') queryParams.set('requireRoute','true');
        const taskGatewayHeaders = getGatewayClientHeaders(t.modelRouteKey || t.model, pollEndpoint === '/api/generate/image' ? 'image' : undefined);

        const res = await gatewayFetch(`${pollEndpoint}?${queryParams.toString()}`, {
          headers: {
            ...taskGatewayHeaders,
            ...(t.dbId ? { 'x-task-record-id': t.dbId } : {}),
            ...storageConfigHeaders(),
          },
          signal: pollRequestSignal(20_000, signal),
        }).catch(() => null);

        if (!res || signal?.aborted) return;
        const data = await res.json().catch(() => null);
        if (signal?.aborted) return;
        if (data?.usage) recordFinishedTaskUsage(t, data);
        if (classifyGenerationPollResult(data, { httpOk: res.ok, httpStatus: res.status }) === 'success') {
          recoveredOnce.add(t.id);
          slowPollIds.delete(t.id);
          recordFinishedTaskUsage(t, data, true);
          update(t.id, {
            status: 'SUCCESS',
            resultUrl: data.resultUrl,
            progress: '100%',
            failReason: undefined,
          });
          return;
        }
        if (probeCounts && maxAttempts !== undefined && isTerminalProbeRejection(res, data)) {
          probeCounts[t.id] = maxAttempts;
        }
      } catch {
        /* ignore */
      } finally {
        probingTaskIds.delete(t.id);
      }
    }),
  );
}
