import type { BatchPreferenceState } from './AgentBatchProvider';
import { currentBatchSettings, readGenerationBatchDraft } from './dispatchGenerationBatch';
import type { GenerationPromptSource } from './generationBatchSources';
import type { BatchGenerationSettings, BatchPromptDraft } from './buildGenerationPromptBatch';

export function initialBatchDraft(source: GenerationPromptSource, readPreferences: () => BatchPreferenceState) {
  const lockedAspect = source.lockedImageAspect;
  const lockEntries = <T extends BatchPromptDraft>(entries: T[]): T[] =>
    lockedAspect
      ? entries.map(entry => entry.mediaType === 'image' ? { ...entry, aspect: lockedAspect } : entry)
      : entries;
  const lockSettings = (s: BatchGenerationSettings): BatchGenerationSettings =>
    lockedAspect ? { ...s, imageAspect: lockedAspect } : s;

  try {
    const saved = readGenerationBatchDraft(source);
    if (saved) {
      const drafts = source.entries.map(entry => {
        const edit = saved.entries.find(item => item.id === entry.id);
        if (!edit) return entry;
        const restored = { ...edit, defaultTitleNumber: entry.defaultTitleNumber };
        return entry.frameIndexes
          ? { ...restored, mediaType: 'video' as const, frameIndexes: edit.frameIndexes ?? entry.frameIndexes }
          : restored;
      });
      return { drafts: lockEntries(drafts), settings: lockSettings(saved.settings), error: '' };
    }
    const base = currentBatchSettings(readPreferences());
    const firstImageAspect = lockedAspect || source.entries.find(entry => entry.mediaType === 'image' && entry.aspect)?.aspect;
    const firstVideoAspect = source.entries.find(entry => entry.mediaType === 'video' && entry.aspect)?.aspect;
    const firstVideoDuration = source.entries.find(entry => entry.mediaType === 'video' && typeof entry.duration === 'number')?.duration;
    return {
      drafts: lockEntries(source.entries),
      settings: lockSettings({
        ...base,
        ...(firstImageAspect ? { imageAspect: firstImageAspect } : {}),
        ...(firstVideoAspect ? { videoAspect: firstVideoAspect } : {}),
        ...(firstVideoDuration !== undefined ? { videoDuration: firstVideoDuration } : {}),
      }),
      error: '',
    };
  } catch (error) {
    return { drafts: lockEntries(source.entries), settings: lockSettings(currentBatchSettings(readPreferences())), error: error instanceof Error ? error.message : '草稿读取失败' };
  }
}
