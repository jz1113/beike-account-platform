import { describe, expect, it } from 'vitest';
import { appendConfiguredModalityModel } from './modalityModelStorage';

describe('manually configured models', () => {
  it('keeps the supplied ID and infers the maker independently of the relay', () => {
    const id = 'openai/claude-example';
    const [model] = appendConfiguredModalityModel([], 'chat', {
      modelId: ` ${id} `, name: ' Custom Claude ', channelId: 'soonstudio', channelName: 'Soon studio',
    });
    expect(model).toMatchObject({
      modelId: id, name: 'Custom Claude', namePinned: true, channelId: 'soonstudio', vendor: 'anthropic', isCustom: true,
    });
  });

  it('rejects duplicates in one channel and retains the same ID on different channels', () => {
    const entry = { modelId: 'vendor/unknown-model', name: '', channelId: '', channelName: 'Global default' };
    const global = appendConfiguredModalityModel([], 'image', entry);
    expect(appendConfiguredModalityModel(global, 'image', entry)).toBe(global);
    const other = appendConfiguredModalityModel(global, 'image', { ...entry, channelId: 'fal', channelName: 'Fal' });
    expect(other).toHaveLength(2);
    expect(other[0]).toMatchObject({ modelId: entry.modelId, name: 'vendor/unknown-model · Fal', channelId: 'fal', vendor: 'other' });
    expect(other[1]).toBe(global[0]);
  });
});
