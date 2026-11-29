import { getAssetTime, matchesAssetTime } from '@client/shared/utils/assetTaskData';
import { getAssetMediaKind, isPureAgentDialogue, type MergedAssetTask } from './agentAssetFilter';
import { getCurrentLocale, getTranslations, type SupportedLocale } from '@client/shared/i18n';

type Task = MergedAssetTask;

export interface TimelineGroup {
  key: string;
  label: string;
  order: number;
  tasks: Task[];
}

export interface MaterialFilterOptions {
  sourceType: 'ai' | 'uploaded';
  mediaCategory: 'all' | 'image' | 'video' | 'audio' | 'document';
  statusFilter?: 'all' | 'completed' | 'in_progress';
  aspectFilter?: string;
  timeFilter?: 'all' | 'today' | 'yesterday' | '7days' | '30days';
  searchInput: string;
  sortOrder: 'newest' | 'oldest' | 'name';
}

export function filterMaterialTasks(tasks: Task[], opts: MaterialFilterOptions, locale = getCurrentLocale(), now = new Date()): Task[] {
  let list = tasks.filter((t) => t.status !== 'FAILURE' && !isPureAgentDialogue(t));
  // A reference attached to a generation is not an independent uploaded asset.
  list = list.filter((task) => opts.sourceType === 'uploaded' ? task.isUploaded === true : !task.isUploaded);
  if (opts.mediaCategory !== 'all') {
    list = list.filter((t) => getAssetMediaKind(t) === opts.mediaCategory);
  }
  if (opts.statusFilter === 'completed') {
    list = list.filter((t) => Boolean(t.resultUrl) || getAssetMediaKind(t) === 'document');
  } else if (opts.statusFilter === 'in_progress') {
    list = list.filter((t) => !t.resultUrl && (t.status === 'PENDING' || t.status === 'IN_PROGRESS'));
  }
  if (opts.aspectFilter && opts.aspectFilter !== 'all') {
    list = list.filter((t) => t.aspectRatio === opts.aspectFilter);
  }
  list = list.filter((task) => matchesAssetTime(task.createdAt, opts.timeFilter || 'all', now));
  const kw = opts.searchInput.trim().toLocaleLowerCase(locale);
  if (kw) {
    list = list.filter((t) => [t.title, t.prompt].some(text => text?.toLocaleLowerCase(locale).includes(kw)));
  }
  return list.sort((a, b) => {
    if (opts.sortOrder === 'name') {
      const titleA = a.title || a.prompt || '';
      const titleB = b.title || b.prompt || '';
      return titleA.localeCompare(titleB, locale);
    }
    const timeA = getAssetTime(a.createdAt);
    const timeB = getAssetTime(b.createdAt);
    return opts.sortOrder === 'oldest' ? timeA - timeB : timeB - timeA;
  });
}

export function formatTimelineDate(
  timestamp: unknown,
  locale: SupportedLocale = getCurrentLocale(),
  now = new Date(),
): { key: string; label: string; order: number } {
  const t = getTranslations(locale).assets.timeline;

  const d = new Date(timestamp as string | number);
  if (isNaN(d.getTime())) {
    return { key: 'earlier', label: t.earlier, order: 0 };
  }

  const todayStart = new Date(now.getFullYear(), now.getMonth(), now.getDate()).getTime();
  const yesterday = new Date(now.getFullYear(), now.getMonth(), now.getDate() - 1);
  const yesterdayStart = yesterday.getTime();
  const time = d.getTime();

  if (time >= todayStart) {
    return { key: 'today', label: t.today, order: todayStart };
  }
  if (time >= yesterdayStart) {
    return { key: 'yesterday', label: t.yesterday, order: yesterdayStart };
  }

  const isSameYear = d.getFullYear() === now.getFullYear();
  const key = `${d.getFullYear()}-${d.getMonth() + 1}-${d.getDate()}`;
  const label = d.toLocaleDateString(locale, isSameYear ? { month: 'short', day: 'numeric' } : { year: 'numeric', month: 'short', day: 'numeric' });
  const order = new Date(d.getFullYear(), d.getMonth(), d.getDate()).getTime();

  return { key, label, order };
}

export function groupTasksByTimeline(
  tasks: Task[],
  sortOrder: 'newest' | 'oldest' | 'name',
  locale?: SupportedLocale,
  now = new Date(),
): TimelineGroup[] {
  if (sortOrder === 'name') {
    return tasks.length ? [{ key: 'name', label: '', order: 0, tasks }] : [];
  }
  const map = new Map<string, { label: string; order: number; tasks: Task[] }>();

  for (const task of tasks) {
    const { key, label, order } = formatTimelineDate(task.createdAt, locale, now);
    if (!map.has(key)) {
      map.set(key, { label, order, tasks: [] });
    }
    map.get(key)!.tasks.push(task);
  }

  return Array.from(map.entries())
    .map(([key, group]) => ({ key, ...group }))
    .sort((a, b) => (sortOrder === 'oldest' ? a.order - b.order : b.order - a.order));
}
