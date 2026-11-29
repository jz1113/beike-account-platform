import type { AppState } from '@client/store';
import type { CanvasNode } from '../model/types';

type TaskState = Pick<AppState, 'generationTasks' | 'sessions'>;

export function findCanvasGenerationTask(state: TaskState, taskKey: string) {
  const matches = (task: TaskState['generationTasks'][number]) => task.id === taskKey || task.taskId === taskKey;
  const current = state.generationTasks.find(matches);
  if (current) return current;
  for (const session of state.sessions) {
    const saved = session.tasks.find(matches);
    if (saved) return saved;
  }
}

export function canRemoveCanvasNode(node: CanvasNode, state: TaskState): boolean {
  if (node.layerLocked) return false;
  if (node.status !== 'generating') return true;
  const task = findCanvasGenerationTask(state, node.taskId || node.id);
  // Removing a canvas node still leaves the original submission available for receipt recovery.
  return Boolean(task?.submissionRecoveryRequired && task.submissionUnconfirmed);
}

export function canvasGenerationRollback(current: CanvasNode | undefined, previous: CanvasNode, pending: Partial<CanvasNode>) {
  if (!current || current.taskId !== pending.taskId || current.status !== 'generating') return;
  const keys = Object.keys(pending) as (keyof CanvasNode)[];
  return Object.fromEntries(keys.filter(key => current[key] === pending[key]).map(key => [key, previous[key]]));
}
