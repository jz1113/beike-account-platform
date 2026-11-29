import { assistantSkillTitle } from '@client/shared/skills/model/skillTypes';
import { useI18n } from '@client/shared/i18n';
import { describeServiceError, formatServiceError, type ServiceMessage } from '@client/shared/i18n/serviceError';
import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { useAppStore } from '@client/store';
import { useAppTheme } from '@client/shared/hooks/useAppTheme';
import { useToast } from '@client/shared/hooks/useToast';
import { apiFetch } from '@client/shared/api/apiClient';
import { announceSkillLibraryChange, setLibrarySkillFavorite } from '@client/shared/api/skillLibrary';
import { confirmAction } from '@client/shared/utils/confirmAction';
import type { BaseStyleSkill } from '@client/shared/modals/style-extract/RecipeEditorPanel';
import { BUILTIN_ASSISTANT_SKILLS, mergeAssistantSkills, type AssistantSkill } from '@shared/domain/assistant/skills';
import { isBuiltinVideoPromptSkill } from '@shared/domain/assistant/skills/builtin';
import { skillEntryKey, type SkillLibrary, type SkillLibraryEntry, type SkillRuntime, type WorkshopSkill } from '@shared/domain/skills/library';
import { buildSkillFromStudio, studioStateFromSkill, type SkillStudioPayload } from '@client/shared/skills/model/buildSkillFromStudio';
import { parseLocalSkillFiles } from '@client/shared/skills/model/skillPackageParser';
import type { GeneratedSkillResult } from '@client/shared/skills/model/agentSkillGenerator';
import type { SkillFileNode } from '@client/shared/skills/model/skillFileTree';
import { skillActivationPrompt } from '@client/shared/skills/model/creationSkillFlows';
import { filterSkills, librarySkillItem, skillCategories } from '@client/shared/skills/model/libraryView';
import { loadSkillFavorites, saveSkillFavorites, type SkillDraftData, type SkillItem, type SkillMainTab } from '@client/shared/skills/model/skillTypes';

export interface Props {
  initialRuntime?: SkillRuntime | 'all';
  onApplyWorkshopSkill: (skill: WorkshopSkill, brief?: string, referenceImages?: string[]) => void;
}

function useSkillLibraryData() {
  const [library, setLibrary] = useState<SkillLibrary>({ skills: [], hiddenOfficialRecipes: [] });
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<ServiceMessage>();
  const epoch = useRef(0);
  const invalidate = useCallback(() => {
    ++epoch.current;
  }, []);
  const reload = useCallback(async () => {
    const request = ++epoch.current;
    setLoading(true);
    try {
      const data = await useAppStore.getState().refreshAssistantSkills();
      if (epoch.current === request) {
        setLibrary(data);
        setError(undefined);
      }
    } catch (error) {
      if (epoch.current === request) setError(describeServiceError(error, 'skills.studio.library.loadFailed'));
    } finally {
      if (epoch.current === request) setLoading(false);
    }
  }, []);
  useEffect(() => {
    void reload();
    const changed = () => {
      void reload();
    };
    window.addEventListener('skill-library-changed', changed);
    return () => {
      invalidate();
      window.removeEventListener('skill-library-changed', changed);
    };
  }, [reload, invalidate]);
  return { library, loading, error, reload };
}

function useLibrarySkillStudio(showToast: (message: string) => void) {
  const { t } = useI18n();
  const [open, setOpen] = useState(false);
  const [files, setFiles] = useState<SkillFileNode[] | null>(null);
  const [draft, setDraft] = useState<Partial<SkillDraftData> | null>(null);
  const [editing, setEditing] = useState<AssistantSkill | null>(null);
  const start = (files: SkillFileNode[] | null, draft: Partial<SkillDraftData> | null, editing: AssistantSkill | null = null) => {
    setFiles(files);
    setDraft(draft);
    setEditing(editing);
    setOpen(true);
  };
  return {
    open,
    files,
    draft,
    editing,
    close: () => setOpen(false),
    create: () => start(null, { kind: 'creation' }),
    edit: (skill: AssistantSkill) => {
      const state = studioStateFromSkill(skill);
      start(state.files, state.draft, skill);
    },
    duplicate: (skill: AssistantSkill) => {
      const state = studioStateFromSkill(skill);
      const suffixLength = t('skills.studio.library.duplicate', { name: '' }).length;
      const title = t('skills.studio.library.duplicate', { name: state.draft.title.slice(0, 20 - suffixLength) });
      start(state.files, { ...state.draft, title });
    },
    generated: (result: GeneratedSkillResult) => start(result.files, result.draft),
    upload: async (selected: FileList) => {
      try {
        const result = await parseLocalSkillFiles(selected);
        start(result.files, { ...result.draft, kind: result.draft.kind || 'creation' });
        if (result.warnings[0]) showToast(result.warnings[0]);
      } catch (error) {
        showToast(error instanceof Error ? error.message : '技能文件解析失败');
      }
    },
    save: async (payload: SkillStudioPayload) => {
      const skill = buildSkillFromStudio(payload, editing ? { id: editing.id, createdAt: editing.createdAt } : undefined);
      if (editing) await useAppStore.getState().updateAssistantSkill(editing.id, { ...skill, libraryVersion: editing.libraryVersion });
      else await useAppStore.getState().addAssistantSkill(skill);
      showToast(t('skills.studio.saved'));
    },
  };
}

export function useSkillsWorkspace({ initialRuntime = 'all', onApplyWorkshopSkill }: Props) {
  const { t } = useI18n();
  const { backgroundStyle = 'clean' } = useAppTheme();
  const { library, loading, error, reload } = useSkillLibraryData();
  const activeAssistantSkillId = useAppStore((s) => s.activeAssistantSkillId);
  const disabledBuiltinSkillIds = useAppStore((s) => s.disabledBuiltinSkillIds);
  const canManagePlatformSkills = useAppStore((s) => s.canManagePlatformSkills);
  const quickPrompt = useAppStore((s) => s.quickPrompt);
  const { message, show: showToast } = useToast(3500);
  const studio = useLibrarySkillStudio(showToast);
  const [runtime, setRuntime] = useState<SkillRuntime | 'all'>(initialRuntime);
  const [tab, setTab] = useState<SkillMainTab>('all');
  const [query, setQuery] = useState('');
  const [category, setCategory] = useState('全部');
  const [agentOpen, setAgentOpen] = useState(false);
  const [filesLocationOpen, setFilesLocationOpen] = useState(false);
  const [extractOpen, setExtractOpen] = useState(false);
  const [feedSkill, setFeedSkill] = useState<BaseStyleSkill | undefined>();
  const [workshopEditor, setWorkshopEditor] = useState<WorkshopSkill | null>(null);
  const [detail, setDetail] = useState<SkillLibraryEntry | null>(null);
  const [agentDetail, setAgentDetail] = useState<AssistantSkill | null>(null);
  const [localFavorites, setLocalFavorites] = useState<Set<string>>(() => loadSkillFavorites());
  const fileInput = useRef<HTMLInputElement>(null);
  const folderInput = useRef<HTMLInputElement>(null);
  const pending = useRef(new Set<string>());

  const mergedEntries = useMemo<SkillLibraryEntry[]>(() => {
    const customAssistants = library.skills.flatMap((entry) => entry.kind === 'assistant' ? [entry.content] : []);
    const disabledSet = new Set(disabledBuiltinSkillIds);
    const enabledBuiltins = BUILTIN_ASSISTANT_SKILLS.filter((skill) => !disabledSet.has(skill.id));
    const allAssistants = mergeAssistantSkills(customAssistants, enabledBuiltins)
      .filter(skill => !isBuiltinVideoPromptSkill(skill.id));
    const workshops = library.skills.filter((entry): entry is Extract<SkillLibraryEntry, { kind: 'workshop' }> => entry.kind === 'workshop');
    return [...allAssistants.map((content): SkillLibraryEntry => ({ kind: 'assistant', content })), ...workshops];
  }, [library.skills, disabledBuiltinSkillIds]);

  const entries = useMemo(() => new Map(mergedEntries.map((entry) => [skillEntryKey(entry), entry])), [mergedEntries]);
  const allItems = useMemo(() => mergedEntries.map(entry => librarySkillItem(entry, t)), [mergedEntries, t]);
  const categories = useMemo(
    () => skillCategories(allItems.filter(item => runtime === 'all' || item.runtime === runtime)),
    [allItems, runtime],
  );
  const favorites = useMemo(() => {
    const set = new Set<string>(localFavorites);
    for (const item of allItems) {
      if (item.isFavorite || (item.runtime === 'assistant' && localFavorites.has(item.id.slice('assistant:'.length)))) set.add(item.id);
    }
    return set;
  }, [allItems, localFavorites]);

  const filteredSkills = filterSkills(allItems, { runtime, scope: tab, category, query }, favorites);
  const filteredByUser = tab !== 'all' || query.trim().length > 0 || category !== '全部' || runtime !== 'all';
  const resetFilters = () => {
    setTab('all');
    setQuery('');
    setCategory('全部');
    setRuntime('all');
  };
  const myLibraryEmpty = tab === 'my' && !query.trim() && category === '全部' && runtime === 'all';
  const duplicateSkill = (skill: AssistantSkill) => {
    studio.duplicate(skill);
    setDetail(null);
  };

  const openSkillDetail = (item: SkillItem) => {
    const entry = entries.get(item.id);
    if (!entry) return;
    if (item.presentation === 'agent' && entry.kind === 'assistant') {
      setAgentDetail(entry.content);
    } else {
      setDetail(entry);
    }
  };

  const run = async (key: string, action: () => Promise<void>) => {
    if (pending.current.has(key)) return;
    pending.current.add(key);
    try {
      await action();
    } catch (err) {
      showToast(formatServiceError(err, t, 'skills.studio.library.operationFailed'));
    } finally {
      pending.current.delete(key);
    }
  };

  const requestStyle = async (method: string, body?: object, search = '') => {
    const response = await apiFetch(`/api/catalog/styles${search}`, {
      method,
      headers: { 'Content-Type': 'application/json' },
      body: body ? JSON.stringify(body) : undefined,
    });
    const result = await response.json();
    if (!response.ok || !result.success) throw new Error(result.error || '电商图文技能操作失败');
    announceSkillLibraryChange();
  };

  const tryAgentSkill = (skill: AssistantSkill, initialPromptOverride?: string, referenceImages?: string[]) => {
    const store = useAppStore.getState();
    const title = assistantSkillTitle(skill, t);
    if (referenceImages !== undefined) store.invalidatePromptAttachments();
    if (referenceImages !== undefined) store.setQuickRefImages([...referenceImages]);
    store.setActiveAssistantSkillId(skill.id);
    store.setQuickGenMode('agent');
    store.setQuickPrompt(skillActivationPrompt(skill.displayName || skill.name, store.quickPrompt || '', initialPromptOverride));
    if (store.currentView === 'canvas') {
      store.setIsAssistantOpen(true);
    } else {
      const activeSession = store.sessions.find((s) => s.id === store.currentSessionId);
      store.setCurrentView(activeSession?.tasks?.length ? 'generate' : 'home');
    }
    setAgentDetail(null);
    showToast(t(referenceImages !== undefined ? 'skills.studio.library.useExample' : 'skills.studio.library.useSkill', { name: title }));
  };

  const toggleAgentSkill = (skill: AssistantSkill) => {
    const store = useAppStore.getState();
    const nextId = store.activeAssistantSkillId === skill.id ? null : skill.id;
    store.setActiveAssistantSkillId(nextId);
    const title = assistantSkillTitle(skill, t);
    showToast(t(nextId ? 'skills.select' : 'skills.unselectAuto', { title }));
  };

  const askAgentToCreate = (idea: string) => {
    const store = useAppStore.getState();
    store.invalidatePromptAttachments();
    store.setActiveAssistantSkillId(null);
    store.setQuickGenMode('agent');
    store.setQuickPrompt(t('skills.studio.agentCreate.request', {
      kind: t('skills.studio.agentCreate.creationKind'),
      idea,
    }));
    if (store.currentView === 'canvas') {
      store.setIsAssistantOpen(true);
    } else {
      store.setCurrentView('home');
    }
    showToast(t('skills.studio.agentCreate.prepared'));
  };

  const toggleFavoriteByKey = (key: string) => {
    const entry = entries.get(key);
    if (!entry) return;
    const nextFav = !favorites.has(key);
    if (entry.kind === 'assistant' && entry.content.isBuiltin) {
      const next = new Set(localFavorites);
      if (nextFav) {
        next.add(key);
      } else {
        next.delete(key);
        next.delete(entry.content.id);
      }
      setLocalFavorites(next);
      saveSkillFavorites(next);
      return;
    }
    void run(key, () => setLibrarySkillFavorite(entry, nextFav));
  };

  const applySkill = (item: SkillItem, initialPromptOverride?: string, referenceImages?: string[]) => {
    const entry = entries.get(item.id);
    if (!entry) return;
    if (entry.kind === 'assistant') {
      tryAgentSkill(entry.content, initialPromptOverride, referenceImages);
      return;
    }
    onApplyWorkshopSkill(entry.content, initialPromptOverride, referenceImages);
    showToast(t('skills.studio.library.appliedWorkshop', { name: item.title }));
  };

  const edit = (item: SkillItem) => {
    const entry = entries.get(item.id);
    if (entry?.kind === 'assistant' && entry.content.source?.kind !== 'platform') studio.edit(entry.content);
    else if (entry?.kind === 'workshop') setWorkshopEditor(entry.content);
  };

  const feed = (item: SkillItem) => {
    const entry = entries.get(item.id);
    if (entry?.kind !== 'workshop') return;
    setFeedSkill(entry.content);
    setExtractOpen(true);
  };

  const removeAssistant = async (skill: AssistantSkill) => {
    if (skill.isBuiltin || skill.source?.kind === 'platform') return;
    if (!await confirmAction({
      title: t('skills.studio.library.uninstall'),
      description: t('skills.studio.library.uninstallDescription', { name: assistantSkillTitle(skill, t) }),
      confirmText: t('skills.studio.library.uninstallButton'),
      danger: true,
    })) return;
    await useAppStore.getState().deleteAssistantSkill(skill.id);
    showToast(t('skills.uninstalled'));
  };

  const remove = (item: SkillItem) => {
    void run(item.id, async () => {
      const entry = entries.get(item.id);
      if (!entry) return;
      if (entry.kind === 'assistant' && entry.content.source?.kind === 'platform') return;
      if (!await confirmAction({
        title: t(item.isOfficial ? 'skills.studio.library.removeOfficial' : 'skills.studio.library.remove'),
        description: t(item.isOfficial ? 'skills.studio.library.hideDescription' : 'skills.studio.library.removeDescription', { name: item.title }),
        confirmText: t(item.isOfficial ? 'common.hide' : 'common.delete'),
        danger: true,
      })) return;
      if (entry.kind === 'assistant') await useAppStore.getState().deleteAssistantSkill(entry.content.id);
      else {
        const query = new URLSearchParams({ id: entry.content.id, version: entry.content.libraryVersion || '' });
        await requestStyle('DELETE', undefined, `?${query}`);
      }
      showToast(t(item.isOfficial ? 'skills.studio.library.hidden' : 'skills.studio.library.removed'));
    });
  };

  return {
    backgroundStyle, fileInput, studio, t, tab, setTab,
    setCategory, allItems, runtime, setRuntime, filteredByUser, resetFilters, category,
    categories, setFilesLocationOpen, query, setQuery, loading,
    reload, setAgentOpen, setExtractOpen, setWorkshopEditor, agentOpen,
    askAgentToCreate, showToast, error, filteredSkills, library, activeAssistantSkillId, favorites,
    setAgentDetail, toggleAgentSkill, toggleFavoriteByKey, openSkillDetail, applySkill, edit, feed,
    remove, setDetail, entries, duplicateSkill, myLibraryEmpty, run, requestStyle,
    folderInput, filesLocationOpen, workshopEditor, feedSkill, extractOpen, detail, quickPrompt,
    agentDetail, tryAgentSkill, removeAssistant, message, canManagePlatformSkills,
  };
}
