import { expect, it, vi } from 'vitest';
import { buildImageEditTask } from './smartEditTypes';

vi.mock('@shared/domain/models/workflowModels', () => ({
  readWorkflowModelsFromStorage: () => ({}),
  getEnabledImageModelsFromSettings: () => [{ id: 'gpt-image-2', name: 'GPT Image 2' }],
  getEnabledVideoModelsFromSettings: () => [],
}));

it('accepts blob URLs as image edit sources', () => {
  const task = buildImageEditTask(
    {
      kind: 'smart_edit',
      source: 'blob:http://localhost:5173/1234-5678',
      prompt: '修复细节',
      model: 'gpt-image-2',
      quality: '1K',
    },
    {
      imageModel: 'gpt-image-2',
      videoModel: '',
      imageQuality: 'low',
      imageAspect: '1:1',
      videoResolution: '720P',
      videoAspect: '16:9',
      videoDuration: 5,
      videoRefMode: 'first_frame',
    },
  );
  expect(task.sourceImageUrl).toBe('blob:http://localhost:5173/1234-5678');
  expect(task.referenceImages).toEqual(['blob:http://localhost:5173/1234-5678']);
});
