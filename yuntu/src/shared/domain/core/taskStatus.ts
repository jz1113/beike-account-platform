type CanonicalTaskStatus = 'queued' | 'running' | 'succeeded' | 'failed' | 'cancelled' | 'expired';

const IMAGE_TASK_MAP: Record<string, CanonicalTaskStatus> = {
  PENDING: 'queued',
  IDLE: 'queued',
  NOT_START: 'queued',
  SUBMITTED: 'queued',
  QUEUED: 'queued',
  IN_PROGRESS: 'running',
  PROCESSING: 'running',
  SUCCESS: 'succeeded',
  SUCCEEDED: 'succeeded',
  COMPLETED: 'succeeded',
  FAILURE: 'failed',
  FAILED: 'failed',
  ERROR: 'failed',
  CANCELLED: 'cancelled',
  CANCELED: 'cancelled',
  EXPIRED: 'expired',
};

export function fromImageTaskStatus(status: string | null | undefined): CanonicalTaskStatus {
  if (!status) return 'queued';
  return IMAGE_TASK_MAP[status] || IMAGE_TASK_MAP[status.toUpperCase()] || 'running';
}

type UiGenerationStatus = 'IDLE' | 'IN_PROGRESS' | 'SUCCESS' | 'FAILURE';

export function toUiGenerationStatus(status: string | null | undefined): UiGenerationStatus {
  switch (fromImageTaskStatus(status)) {
    case 'queued':
      return 'IDLE';
    case 'running':
      return 'IN_PROGRESS';
    case 'succeeded':
      return 'SUCCESS';
    default:
      return 'FAILURE';
  }
}

export function isImageTaskActive(status: string | null | undefined): boolean {
  const canonical = fromImageTaskStatus(status);
  return canonical === 'queued' || canonical === 'running';
}

export function isImageTaskFailed(status: string | null | undefined): boolean {
  const canonical = fromImageTaskStatus(status);
  return canonical === 'failed' || canonical === 'cancelled' || canonical === 'expired';
}

export function isImageTaskSucceeded(status: string | null | undefined): boolean {
  return fromImageTaskStatus(status) === 'succeeded';
}
