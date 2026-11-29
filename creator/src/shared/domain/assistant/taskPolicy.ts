/** Explicit execution boundaries and reference scope; the model still plans the actual work. */
export type AssistantRunMode = 'auto' | 'plan' | 'act';
export type ReferenceScope = 'auto' | 'sample' | 'all' | 'none';
export interface AssistantTaskState {
  mode: 'plan' | 'act'; goal: string; deliverable: 'storyboard' | 'selection' | 'reply';
  referenceScope: 'sample' | 'all' | 'explicit' | 'none';
  totalReferences: number; references: Array<{ number: number; label: string; url: string }>;
  status: 'running' | 'completed' | 'failed' | 'cancelled';
  stage: string;
}
