import { useEffect, useMemo, useRef } from 'react';
import { useAppStore, type GenerationTask } from '@client/store';
import { useDocumentHidden } from '@client/shared/hooks/useSafeTimeout';
import { formatUserError } from '@shared/domain/models/upstreamErrors';
import { isImageTaskActive } from '@shared/domain/core/taskStatus';
import { isSandVideoModel } from '@shared/domain/media/video';
import {
  SLOW_POLL_HINT,
  isDepthVideoTask,
  isDepthImageTask,
  isVideoTask,
  getMaxPollCount,
  submitSingleGenerationTask,
} from '../engine/generationTaskSubmitter';
import {
  FAILED_TASK_PROBE_MAX_ATTEMPTS,
  pollTasksOnce,
  probeFailedTasks,
  getOngoingGenerationTasks,
  getUnsubmittedGenerationTasks,
} from '../engine/generationTaskPolling';
import { getGenerationSubmissionLane } from '../engine/generationSubmissionQueue';
import {
  generationSubmissionQueue,
  restoreStoredAgentTask,
  type TaskUpdater,
} from '../engine/recoverAgentTurn';
import { GENERATION_CANCELLED_MESSAGE, isGenerationCancelled } from '@client/shared/api/generation/generationAbort';

const MAX_STORED_AGENT_RECOVERY_ROUNDS = 8;

function canProbeFailedTask(task: GenerationTask) {
  return task.status === 'FAILURE' && Boolean(task.taskId) && !task.resultUrl?.trim()
    && task.mediaType !== 'agent' && !task.id.startsWith('agent-task-') && !isSandVideoModel(task.model);
}

function useStoredAgentRecovery(tasks: GenerationTask[], ready: boolean, update: TaskUpdater) {
  const key = JSON.stringify(ready ? tasks.filter(task => (
    (task.mediaType === 'agent' || task.id.startsWith('agent-task-')) && isImageTaskActive(task.status) &&
    task.submissionRecoveryRequired && (task.agentTurn?.turnId || task.taskId)
  )).map(task => task.id) : []);
  useEffect(() => {
    const ids = JSON.parse(key) as string[];
    const cleanups = ids.map(id => {
      const controller = new AbortController();
      let timer: ReturnType<typeof setTimeout> | undefined;
      let attempts = 0;
      const recover = async () => {
        const task = useAppStore.getState().generationTasks.find(task => task.id === id);
        if (controller.signal.aborted || !task || !task.submissionRecoveryRequired || !isImageTaskActive(task.status)) return;
        try {
          if (await restoreStoredAgentTask(task, update, controller.signal)) return;
        } catch { if (controller.signal.aborted) return; }
        if (controller.signal.aborted) return;
        if (++attempts >= MAX_STORED_AGENT_RECOVERY_ROUNDS) {
          update(id, {
            status: 'FAILURE',
            progress: '0%',
            submissionRecoveryRequired: false,
            failReason: '暂时无法恢复原对话结果，请重试',
          });
          return;
        }
        update(id, { failReason: '暂时无法核对原对话结果，正在重连；不会重复提交' }, { persist: false });
        timer = setTimeout(() => { void recover(); }, 15_000);
      };
      void recover();
      return () => { controller.abort(); clearTimeout(timer); };
    });
    return () => cleanups.forEach(cleanup => cleanup());
  }, [key, update]);
}

export {
  isDepthVideoTask,
  isDepthImageTask,
  isVideoTask,
  getMaxPollCount,
};

export function GenerationEngineHost() {
  useGenerationEngine();
  return null;
}

/**
 * 全局生图/视频任务引擎：与视图解耦，挂在 page 级即可在切页后继续提交与轮询。
 * 电商图文批量生图由 useBatchWorkshopRunner 自行轮询 per-item tasks，不在此处理。
 */
// 所有批次与组件挂载共享分通道队列；最后一个引擎卸载时才中止请求。
let generationEngineUsers = 0;

export function useGenerationEngine() {
  const generationTasks = useAppStore((s) => s.generationTasks);
  const generationHistoryReady = useAppStore((s) => s.generationHistoryReady);
  const updateGenerationTask = useAppStore((s) => s.updateGenerationTask);
  useStoredAgentRecovery(generationTasks, generationHistoryReady, updateGenerationTask);
  const currentView = useAppStore((s) => s.currentView);
  const documentHidden = useDocumentHidden();

  // 轮询计数：任务 ID -> 已轮询次数
  const pollCountsRef = useRef<Record<string, number>>({});
  const pollFailureCountsRef = useRef<Record<string, number>>({});
  // 达到上限后转入慢速轮询的任务 ID
  const homeSlowPollIdsRef = useRef<Set<string>>(new Set());
  // 记录上一轮任务状态，用于检测重试
  const prevGenerationTaskStateRef = useRef<Map<string, { status?: string; failReason?: string }>>(new Map());
  // 避免对同一个超时失败任务反复探测
  const recoveredOnceRef = useRef<Set<string>>(new Set());
  const probeCountsRef = useRef<Record<string, number>>({});

  useEffect(() => {
    generationEngineUsers += 1;
    // Store subscriptions run synchronously, including when a task is deleted during media preparation.
    const unsubscribe = useAppStore.subscribe((state, previous) => {
      if (state.generationTasks === previous.generationTasks) return;
      generationSubmissionQueue.retain(new Set(state.generationTasks.map(task => task.id)));
    });
    return () => {
      unsubscribe();
      generationEngineUsers -= 1;
      if (generationEngineUsers === 0) generationSubmissionQueue.cancel();
    };
  }, []);

  // 后台标签页/非生成相关页面：拉长轮询间隔，减少无谓的网络与 CPU 消耗
  const isInHubView = currentView === 'generate' || currentView === 'home';
  const isThrottled = documentHidden || !isInHubView;
  const pollIntervalFast = isThrottled ? 5000 : 2000;
  const pollIntervalSlow = isThrottled ? 12000 : 5000;
  const probeIntervalFast = isThrottled ? 12000 : 5000;
  const probeIntervalSlow = isThrottled ? 60000 : 30000;

  const unsubmittedTasksKey = useMemo(
    () =>
      generationHistoryReady ? generationTasks
        .filter((t) => isImageTaskActive(t.status) && !t.taskId && !t.resultUrl && !t.submissionRecoveryRequired)
        .map((t) => t.id)
        .join(',') : '',
    [generationTasks, generationHistoryReady],
  );

  const ongoingTasksKey = useMemo(
    () =>
      generationHistoryReady ? generationTasks
        .filter(
          (t) =>
            t.mediaType !== 'agent' &&
            !t.id.startsWith('agent-task-') &&
            isImageTaskActive(t.status) &&
            (t.taskId || t.submissionRecoveryRequired) &&
            !t.resultUrl &&
            !homeSlowPollIdsRef.current.has(t.id) &&
            t.failReason !== SLOW_POLL_HINT,
        )
        .map((t) => t.id)
        .join(',') : '',
    [generationTasks, generationHistoryReady],
  );

  const homeSlowPollTasksKey = useMemo(
    () =>
      generationHistoryReady ? generationTasks
        .filter(
          (t) =>
            t.mediaType !== 'agent' &&
            !t.id.startsWith('agent-task-') &&
            isImageTaskActive(t.status) &&
            t.taskId &&
            !t.resultUrl &&
            (homeSlowPollIdsRef.current.has(t.id) || t.failReason === SLOW_POLL_HINT),
        )
        .map((t) => t.id)
        .join(',') : '',
    [generationTasks, generationHistoryReady],
  );

  const homeTimeoutFailureKey = useMemo(
    () =>
      generationHistoryReady ? generationTasks
        .filter(
          (t) =>
            canProbeFailedTask(t) &&
            (t.failReason || '').includes('渲染超时'),
        )
        .map((t) => t.id)
        .join(',') : '',
    [generationTasks, generationHistoryReady],
  );

  const homeOtherFailureKey = useMemo(
    () =>
      generationHistoryReady ? generationTasks
        .filter(
          (t) =>
            canProbeFailedTask(t) &&
            !(t.failReason || '').includes('渲染超时'),
        )
        .map((t) => t.id)
        .join(',') : '',
    [generationTasks, generationHistoryReady],
  );

  // 重试时重置 poll 计数（FAILURE → IN_PROGRESS 且 failReason 已清空）
  useEffect(() => {
    generationTasks.forEach((t) => {
      const prev = prevGenerationTaskStateRef.current.get(t.id);
      if (prev?.status === 'FAILURE' && t.status === 'IN_PROGRESS' && !t.failReason) {
        delete pollCountsRef.current[t.id];
        delete pollFailureCountsRef.current[t.id];
        delete probeCountsRef.current[t.id];
        homeSlowPollIdsRef.current.delete(t.id);
        recoveredOnceRef.current.delete(t.id);
      }
      prevGenerationTaskStateRef.current.set(t.id, { status: t.status, failReason: t.failReason });
    });
  }, [generationTasks]);

  // 每批只将任务 ID 加入全局队列，真正派发时重新检查当前任务，避免提交已删除的快照。
  useEffect(() => {
    if (!unsubmittedTasksKey) return;
    const jobs = getUnsubmittedGenerationTasks().map(({ id, mediaType }) => ({
      id,
      lane: getGenerationSubmissionLane(mediaType || (id.startsWith('agent-task-') ? 'agent' : undefined)),
      run: async (signal: AbortSignal) => {
        if (!useAppStore.getState().generationHistoryReady) return;
        const task = getUnsubmittedGenerationTasks().find((t) => t.id === id);
        if (!task || signal.aborted) return;
        try {
          await submitSingleGenerationTask(
            task,
            updateGenerationTask,
            pollCountsRef.current,
            homeSlowPollIdsRef.current,
            signal,
          );
        } catch (err: unknown) {
          if (isGenerationCancelled(err, signal)) {
            updateGenerationTask(id, {
              status: 'FAILURE',
              failReason: GENERATION_CANCELLED_MESSAGE,
            });
          } else {
            const message = err instanceof Error ? err.message : String(err);
            console.warn(`[generationEngine] 任务 ${id} 失败:`, message);
            updateGenerationTask(id, {
              status: 'FAILURE',
              failReason: formatUserError(err, '网络连接异常或模型接口错误'),
            });
          }
        }
      },
    }));
    generationSubmissionQueue.enqueue(jobs);
  }, [unsubmittedTasksKey, updateGenerationTask]);

  // 轮询进行中 Hub 任务
  useEffect(() => {
    if (!ongoingTasksKey) return;
    const controller = new AbortController();
    const { signal } = controller;
    let timer: ReturnType<typeof setTimeout> | undefined;
    const safeUpdate: TaskUpdater = (id, patch, opts) => {
      if (!signal.aborted) updateGenerationTask(id, patch, opts);
    };

    const schedule = async () => {
      if (signal.aborted) return;
      const tasks = getOngoingGenerationTasks().filter((t) => !homeSlowPollIdsRef.current.has(t.id));
      if (tasks.length > 0) {
        await pollTasksOnce(tasks, safeUpdate, pollCountsRef.current, homeSlowPollIdsRef.current, {
          location: 'home',
          pollFailureCounts: pollFailureCountsRef.current,
          signal,
        });
      }
      if (signal.aborted) return;
      timer = setTimeout(() => { void schedule(); }, pollIntervalFast);
    };

    void schedule();
    return () => {
      controller.abort();
      if (timer) clearTimeout(timer);
    };
  }, [ongoingTasksKey, updateGenerationTask, pollIntervalFast]);

  // Hub 软超时任务：上一轮结束后再慢轮询
  useEffect(() => {
    if (!homeSlowPollTasksKey) return;
    const controller = new AbortController();
    const { signal } = controller;
    let timer: ReturnType<typeof setTimeout> | undefined;
    const safeUpdate: TaskUpdater = (id, patch, opts) => {
      if (!signal.aborted) updateGenerationTask(id, patch, opts);
    };

    const schedule = async () => {
      if (signal.aborted) return;
      const tasks = getOngoingGenerationTasks().filter(
        (t) => homeSlowPollIdsRef.current.has(t.id) || t.failReason === SLOW_POLL_HINT,
      );
      tasks.forEach((t) => homeSlowPollIdsRef.current.add(t.id));
      if (tasks.length > 0) {
        await pollTasksOnce(tasks, safeUpdate, pollCountsRef.current, homeSlowPollIdsRef.current, {
          skipTimeout: true,
          skipCountIncrement: true,
          location: 'home-slow',
          pollFailureCounts: pollFailureCountsRef.current,
          signal,
        });
      }
      if (signal.aborted) return;
      timer = setTimeout(() => { void schedule(); }, pollIntervalSlow);
    };

    void schedule();
    return () => {
      controller.abort();
      if (timer) clearTimeout(timer);
    };
  }, [homeSlowPollTasksKey, updateGenerationTask, pollIntervalSlow]);

  // 加速 recovery：「渲染超时」失败任务探测
  useEffect(() => {
    if (!homeTimeoutFailureKey) return;
    const controller = new AbortController();
    const { signal } = controller;
    let timer: ReturnType<typeof setTimeout> | undefined;
    const safeUpdate: TaskUpdater = (id, patch, opts) => {
      if (!signal.aborted) updateGenerationTask(id, patch, opts);
    };
    const maxAttempts = FAILED_TASK_PROBE_MAX_ATTEMPTS.timeout;
    const isEligible = (t: (typeof generationTasks)[number]) =>
      canProbeFailedTask(t) &&
      (t.failReason || '').includes('渲染超时') &&
      !recoveredOnceRef.current.has(t.id) &&
      (probeCountsRef.current[t.id] ?? 0) < maxAttempts &&
      !(typeof t.createdAt === 'number' && t.createdAt > 1e12 && Date.now() - t.createdAt > 86_400_000);

    const schedule = async () => {
      if (signal.aborted) return;
      const timeoutTasks = useAppStore.getState().generationTasks.filter(isEligible);
      if (timeoutTasks.length === 0) return;
      await probeFailedTasks(timeoutTasks, safeUpdate, recoveredOnceRef.current, homeSlowPollIdsRef.current, {
        probeCounts: probeCountsRef.current,
        maxAttempts,
        signal,
      });
      if (signal.aborted) return;
      if (useAppStore.getState().generationTasks.some(isEligible)) {
        timer = setTimeout(() => { void schedule(); }, probeIntervalFast);
      }
    };

    void schedule();
    return () => {
      controller.abort();
      if (timer) clearTimeout(timer);
    };
  }, [homeTimeoutFailureKey, updateGenerationTask, probeIntervalFast]);

  // 其他 Hub 失败任务探测
  useEffect(() => {
    if (!homeOtherFailureKey) return;
    const controller = new AbortController();
    const { signal } = controller;
    let timer: ReturnType<typeof setTimeout> | undefined;
    const safeUpdate: TaskUpdater = (id, patch, opts) => {
      if (!signal.aborted) updateGenerationTask(id, patch, opts);
    };
    const maxAttempts = FAILED_TASK_PROBE_MAX_ATTEMPTS.other;
    const isEligible = (t: (typeof generationTasks)[number]) =>
      canProbeFailedTask(t) &&
      !(t.failReason || '').includes('渲染超时') &&
      !recoveredOnceRef.current.has(t.id) &&
      (probeCountsRef.current[t.id] ?? 0) < maxAttempts &&
      !(typeof t.createdAt === 'number' && t.createdAt > 1e12 && Date.now() - t.createdAt > 86_400_000);

    const schedule = async () => {
      if (signal.aborted) return;
      const failedTasks = useAppStore.getState().generationTasks.filter(isEligible);
      if (failedTasks.length === 0) return;
      await probeFailedTasks(failedTasks, safeUpdate, recoveredOnceRef.current, homeSlowPollIdsRef.current, {
        probeCounts: probeCountsRef.current,
        maxAttempts,
        signal,
      });
      if (signal.aborted) return;
      if (useAppStore.getState().generationTasks.some(isEligible)) {
        timer = setTimeout(() => { void schedule(); }, probeIntervalSlow);
      }
    };

    void schedule();
    return () => {
      controller.abort();
      if (timer) clearTimeout(timer);
    };
  }, [homeOtherFailureKey, updateGenerationTask, probeIntervalSlow]);
}
