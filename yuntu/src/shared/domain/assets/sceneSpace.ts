import type { SalesSceneCandidate } from '../sales';

export type SalesSceneSpace = 'indoor' | 'outdoor';

export function classifySceneSpace(scene: Pick<SalesSceneCandidate, 'title' | 'description' | 'spatialType' | 'tags' | 'category'>): SalesSceneSpace {
  const spatialType = scene.spatialType.trim().toLowerCase();
  if (/^indoor(?:_|$)/.test(spatialType) || spatialType === '室内') return 'indoor';
  if (/^outdoor(?:_|$)/.test(spatialType) || spatialType === '户外' || spatialType === '室外') return 'outdoor';
  const tags = scene.tags.split(/[,，、]/).map(tag => tag.trim());
  if (tags.includes('室内') && !tags.includes('户外')) return 'indoor';
  if (tags.includes('户外') && !tags.includes('室内')) return 'outdoor';
  const text = `${scene.spatialType} ${scene.title} ${scene.category} ${scene.tags} ${scene.description}`.toLowerCase();
  if (/outdoor|street|park|garden|beach|nature|户外|室外|街|公园|草坪|海边|外景|露营|阳台外/.test(text)) {
    return 'outdoor';
  }
  return 'indoor';
}
