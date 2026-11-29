import { browserStorage } from '@client/shared/config/runtime';
import { DEFAULT_CATEGORIES, type CategoryItem } from '@shared/domain/prompts/vision';


export function getMergedCategories(): CategoryItem[] {
  const storage = browserStorage();
  if (!storage) return DEFAULT_CATEGORIES;
  const saved = storage.getItem('custom_categories');
  if (!saved) return DEFAULT_CATEGORIES;
  try {
    const custom: unknown = JSON.parse(saved);
    if (Array.isArray(custom)) {
      const merged = [...DEFAULT_CATEGORIES];
      const knownIds = new Set(merged.map(category => category.id));
      for (const category of custom) {
        if (!category || typeof category !== 'object') continue;
        const candidate = category as Partial<CategoryItem>;
        if (typeof candidate.id !== 'string' || !candidate.id.trim()
          || typeof candidate.name !== 'string' || !candidate.name.trim()
          || knownIds.has(candidate.id)) continue;
        merged.push(candidate as CategoryItem);
        knownIds.add(candidate.id);
      }
      return merged;
    }
  } catch {}
  return DEFAULT_CATEGORIES;
}


export function saveCategoriesList(list: CategoryItem[]): CategoryItem[] {
  const storage = browserStorage();
  if (!storage) return list;
  try {
    storage.setItem('custom_categories', JSON.stringify(list));
  } catch {}
  return list;
}


export function deleteCategoryItem(catId: string): CategoryItem[] {
  const current = getMergedCategories();
  const updated = current.filter(c => c.id !== catId);
  return saveCategoriesList(updated);
}


export function resetCategoriesToDefault(): CategoryItem[] {
  return saveCategoriesList(DEFAULT_CATEGORIES);
}