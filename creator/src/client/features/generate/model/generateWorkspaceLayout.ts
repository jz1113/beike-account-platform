import type { GenerationTask } from '@client/store/appStoreTypes';
import { generationTaskTimestamp, groupTasksIntoBatches as groupTasksCore } from '@client/shared/utils/taskBatchGrouping';
import { isGenerationVideoTask } from '@client/shared/media/generationAttempt';

export interface TaskBatchGroup {
  batchId: string;
  prompt: string;
  title?: string;
  model: string;
  size: string;
  quality?: string;
  referenceImageUrl?: string;
  createdAt: number;
  tasks: GenerationTask[];
}

export interface DateBatchGroup {
  dateLabel: string;
  batches: TaskBatchGroup[];
}

export interface FlatBatchItem {
  dateLabel: string;
  batch: TaskBatchGroup;
  bIdx: number;
}

export function isGenerateVideoTask(task: GenerationTask): boolean {
  return isGenerationVideoTask(task);
}

export function isAgentTurnTask(task: GenerationTask): boolean {
  return task.mediaType === 'agent' || task.id.startsWith('agent-task-');
}

export function groupTasksIntoBatches(filteredTasks: GenerationTask[]): TaskBatchGroup[] {
  const batches = groupTasksCore(filteredTasks, {
    bySubmissionOnly: true,
    isVideoTask: isGenerateVideoTask,
    resolveQuality: (task, isVideo) =>
      isVideo
        ? task.quality === 'high' || !task.quality
          ? task.videoResolution || '720P'
          : task.quality
        : task.quality || 'medium',
  }).map((batch) => ({
    batchId: batch.batchId,
    prompt: batch.prompt,
    title: batch.title,
    model: batch.model,
    size: batch.size || (isGenerateVideoTask(batch.tasks[0]) ? '16:9' : '3:4'),
    quality: batch.quality,
    referenceImageUrl: batch.tasks[0]?.referenceImageUrl,
    createdAt:
      typeof batch.createdAt === 'number'
        ? batch.createdAt
        : generationTaskTimestamp(batch.createdAt) || Date.now(),
    // Core grouping already orders by shotNo (then title sequence for legacy tasks).
    // Re-sorting by timestamp here undoes that order after async task updates.
    tasks: (batch.tasks as GenerationTask[]).slice(),
  }));

  // 任务按时间正序。
  return batches.sort((a, b) => a.createdAt - b.createdAt);
}

export function groupBatchesByDate(taskBatches: TaskBatchGroup[]): DateBatchGroup[] {
  const groups: DateBatchGroup[] = [];
  const now = new Date();
  const todayStr = now.toDateString();
  const yDay = new Date();
  yDay.setDate(yDay.getDate() - 1);
  const yesterdayStr = yDay.toDateString();

  taskBatches.forEach((batch) => {
    const d = new Date(batch.createdAt || Date.now());
    let label = '更早';
    if (d.toDateString() === todayStr) {
      label = '今天';
    } else if (d.toDateString() === yesterdayStr) {
      label = '昨天';
    } else {
      label = `${d.getMonth() + 1}月${d.getDate()}日`;
    }

    const lastGroup = groups[groups.length - 1];
    if (lastGroup && lastGroup.dateLabel === label) {
      lastGroup.batches.push(batch);
    } else {
      groups.push({ dateLabel: label, batches: [batch] });
    }
  });

  return groups;
}

export function flattenDateBatches(dateGroupedBatches: DateBatchGroup[]): FlatBatchItem[] {
  const out: FlatBatchItem[] = [];
  dateGroupedBatches.forEach((group) => {
    group.batches.forEach((batch, bIdx) => {
      out.push({ dateLabel: group.dateLabel, batch, bIdx });
    });
  });
  return out;
}
