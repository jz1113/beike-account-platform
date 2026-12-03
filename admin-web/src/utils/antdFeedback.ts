import type { MessageInstance } from 'antd/es/message/interface';
import type { NotificationInstance } from 'antd/es/notification/interface';

export interface AntdFeedbackInstance {
  message: MessageInstance;
  notification: NotificationInstance;
}

type PendingTask = (instance: AntdFeedbackInstance) => void;
type MessageMethod =
  | 'open'
  | 'success'
  | 'error'
  | 'info'
  | 'warning'
  | 'loading';
type NotificationMethod = 'open' | 'success' | 'error' | 'info' | 'warning';

const MAX_PENDING_TASKS = 20;
const FALLBACK_FLUSH_DELAY_MS = 1200;
const FALLBACK_TOAST_DURATION_MS = 3200;

let activeFeedback: AntdFeedbackInstance | null = null;
let pendingTasks: {
  task: PendingTask;
  fallbackText: string;
  level: 'error' | 'warning' | 'info';
}[] = [];
let fallbackTimer: ReturnType<typeof setTimeout> | null = null;

function extractFeedbackText(args: unknown[]): string {
  const first = args[0];
  if (typeof first === 'string' || typeof first === 'number') {
    return String(first);
  }
  if (first && typeof first === 'object') {
    const obj = first as Record<string, unknown>;
    const content = obj.content ?? obj.message ?? obj.title ?? obj.description;
    if (typeof content === 'string' || typeof content === 'number') {
      return String(content);
    }
  }
  return '';
}

function showDomToastFallback(
  text: string,
  level: 'error' | 'warning' | 'info',
): void {
  if (!text) return;
  if (typeof document === 'undefined' || !document.body) {
    if (level === 'error') {
      console.error('[antdFeedback]', text);
    } else {
      console.warn('[antdFeedback]', text);
    }
    return;
  }
  const el = document.createElement('div');
  el.setAttribute('role', 'alert');
  el.textContent = text;
  const bg =
    level === 'error' ? '#ff4d4f' : level === 'warning' ? '#faad14' : '#1677ff';
  Object.assign(el.style, {
    position: 'fixed',
    top: '16px',
    left: '50%',
    transform: 'translateX(-50%)',
    zIndex: '2000',
    padding: '8px 16px',
    borderRadius: '8px',
    color: '#ffffff',
    backgroundColor: bg,
    fontSize: '14px',
    boxShadow: '0 6px 16px rgba(0, 0, 0, 0.16)',
    maxWidth: '80vw',
  });
  document.body.appendChild(el);
  setTimeout(() => {
    el.remove();
  }, FALLBACK_TOAST_DURATION_MS);
}

function clearFallbackTimer(): void {
  if (fallbackTimer !== null) {
    clearTimeout(fallbackTimer);
    fallbackTimer = null;
  }
}

function scheduleFallbackFlush(): void {
  if (fallbackTimer !== null) return;
  fallbackTimer = setTimeout(() => {
    fallbackTimer = null;
    if (activeFeedback || pendingTasks.length === 0) return;
    const queued = pendingTasks;
    pendingTasks = [];
    for (const item of queued) {
      showDomToastFallback(item.fallbackText, item.level);
    }
  }, FALLBACK_FLUSH_DELAY_MS);
}

function runOrQueue(
  task: PendingTask,
  fallbackText: string,
  level: 'error' | 'warning' | 'info',
): void {
  if (activeFeedback) {
    task(activeFeedback);
    return;
  }
  if (typeof document === 'undefined') {
    showDomToastFallback(fallbackText, level);
    return;
  }
  if (pendingTasks.length >= MAX_PENDING_TASKS) {
    pendingTasks.shift();
  }
  pendingTasks.push({ task, fallbackText, level });
  scheduleFallbackFlush();
}

/**
 * 绑定来自 App.useApp() 的全局 message 与 notification 实例，
 * 供请求拦截器等非组件上下文复用当前 ConfigProvider 主题与上下文。
 */
export function bindAntdFeedback(instance: AntdFeedbackInstance): () => void {
  activeFeedback = instance;
  clearFallbackTimer();
  if (pendingTasks.length > 0) {
    const queued = pendingTasks;
    pendingTasks = [];
    for (const item of queued) {
      item.task(instance);
    }
  }
  return () => {
    if (activeFeedback === instance) {
      activeFeedback = null;
    }
  };
}

function invokeMessage(method: MessageMethod, args: unknown[]): void {
  const level =
    method === 'warning' ? 'warning' : method === 'error' ? 'error' : 'info';
  runOrQueue(
    (inst) => {
      (inst.message[method] as (...params: unknown[]) => unknown)(...args);
    },
    extractFeedbackText(args),
    level,
  );
}

function invokeNotification(method: NotificationMethod, args: unknown[]): void {
  const level =
    method === 'warning' ? 'warning' : method === 'error' ? 'error' : 'info';
  runOrQueue(
    (inst) => {
      (inst.notification[method] as (...params: unknown[]) => unknown)(...args);
    },
    extractFeedbackText(args),
    level,
  );
}

export const feedbackMessage = {
  open: (...args: Parameters<MessageInstance['open']>) =>
    invokeMessage('open', args),
  success: (...args: Parameters<MessageInstance['success']>) =>
    invokeMessage('success', args),
  error: (...args: Parameters<MessageInstance['error']>) =>
    invokeMessage('error', args),
  info: (...args: Parameters<MessageInstance['info']>) =>
    invokeMessage('info', args),
  warning: (...args: Parameters<MessageInstance['warning']>) =>
    invokeMessage('warning', args),
  warn: (...args: Parameters<MessageInstance['warning']>) =>
    invokeMessage('warning', args),
  loading: (...args: Parameters<MessageInstance['loading']>) =>
    invokeMessage('loading', args),
};

export const feedbackNotification = {
  open: (...args: Parameters<NotificationInstance['open']>) =>
    invokeNotification('open', args),
  success: (...args: Parameters<NotificationInstance['success']>) =>
    invokeNotification('success', args),
  error: (...args: Parameters<NotificationInstance['error']>) =>
    invokeNotification('error', args),
  info: (...args: Parameters<NotificationInstance['info']>) =>
    invokeNotification('info', args),
  warning: (...args: Parameters<NotificationInstance['warning']>) =>
    invokeNotification('warning', args),
  warn: (...args: Parameters<NotificationInstance['warning']>) =>
    invokeNotification('warning', args),
};

export function resetAntdFeedbackForTest(): void {
  activeFeedback = null;
  pendingTasks = [];
  clearFallbackTimer();
}
