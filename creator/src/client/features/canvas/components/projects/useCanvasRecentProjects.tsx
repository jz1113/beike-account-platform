import { useI18n } from '@client/shared/i18n';
import { describeServiceError, type ServiceMessage } from '@client/shared/i18n/serviceError';
import { confirmAction } from '@client/shared/utils/confirmAction';
import { AssetHeaderSlotContext } from '@client/shared/hooks/useSafeTimeout';
import { useCanvasHydrated } from '../../hooks/useCanvasGenerationSync';
import { isBuiltInCanvasProject, visibleCanvasProjects } from '../../store/canvasProjectDefaults';
import React, { useState, useEffect, useMemo, useRef, useLayoutEffect, useContext } from 'react';
import { Plus, Search, X, FolderUp } from 'lucide-react';
import { deleteCanvasProject, useCanvasStore } from '../../store/useCanvasStore';
import { filterCanvasProjects, type CanvasProjectOrder, type CanvasProjectPeriod } from "../../model/canvasProjectList";
import type { CanvasProject } from '../../model/types';
import type { CanvasProjectScope } from "./CanvasProjectPreviews";

export interface CanvasRecentProjectsProps {
  variant: 'recent' | 'library';
  onEnterCanvas?: (projectId: string) => void;
  onOpenAll?: () => void;
}

export function useCanvasRecentProjects({
  variant,
  onEnterCanvas,
  onOpenAll,
}: CanvasRecentProjectsProps) {
  const assetView = variant === 'library';
  const { t, locale } = useI18n();
  const hydrated = useCanvasHydrated();
  const [importOpen,setImportOpen] = useState(false);
  const { projects:allProjects, createProject, selectProject, updateProjectTitle, duplicateProject } = useCanvasStore();
  const projects=useMemo(()=>visibleCanvasProjects(allProjects),[allProjects]);
  const [editingId, setEditingId] = useState<string | null>(null);
  const [editingTitle, setEditingTitle] = useState('');
  const editingMenuButton = useRef<HTMLButtonElement>(null);
  const searchBox = useRef<HTMLInputElement>(null);
  const allProjectsButton = useRef<HTMLButtonElement>(null);
  const [menuOpenId, setMenuOpenId] = useState<string | null>(null);
  const projectMenu = useRef<HTMLDivElement>(null);
  useLayoutEffect(() => {
    if (menuOpenId) projectMenu.current?.querySelector<HTMLButtonElement>('[role="menuitem"]')?.focus();
  }, [menuOpenId]);
  const [busyId, setBusyId] = useState<string | null>(null);
  const [operationError, setOperationError] = useState<ServiceMessage>();
  const operationLock = useRef(false);
  const restoreProjectFocus = (trigger?: HTMLButtonElement | null) => {
    requestAnimationFrame(() => (trigger?.isConnected ? trigger : searchBox.current ?? allProjectsButton.current)?.focus());
  };

  useEffect(() => {
    if (!menuOpenId) return;
    const handleClickOutside = () => setMenuOpenId(null);
    window.addEventListener('click', handleClickOutside);
    return () => window.removeEventListener('click', handleClickOutside);
  }, [menuOpenId]);

  const handleStartRename = (project: CanvasProject, e: React.MouseEvent) => {
    e.stopPropagation();
    editingMenuButton.current = e.currentTarget.closest('[data-project-card-menu]')?.querySelector('button') ?? null;
    setEditingId(project.id);
    setEditingTitle(project.title);
    setMenuOpenId(null);
  };

  const handleSaveRename = (id: string) => {
    if (editingTitle.trim()) {
      updateProjectTitle(id, editingTitle.trim());
    }
    setEditingId(null);
  };

  const handleDelete = async (id: string, e: React.MouseEvent) => {
    e.stopPropagation();
    if (operationLock.current) return;
    operationLock.current = true;
    setBusyId(id); setOperationError(undefined);
    const trigger = e.currentTarget.closest('[data-project-card-menu]')?.querySelector<HTMLButtonElement>('button');
    setMenuOpenId(null);
    const project = allProjects.find(item => item.id === id);
    try { if (project && await confirmAction({
      title: t('canvasNodes.localProject.deleteTitle'),
      description: t('canvasNodes.localProject.deleteDescription', { name: project.title }),
      confirmText: t('canvasNodes.localProject.deleteConfirm'), cancelText: t('common.cancel'), danger: true,
    })) await deleteCanvasProject(id);
    } catch (error) { setOperationError(describeServiceError(error, 'canvasNodes.localProject.deleteFailed')); }
    finally {
      operationLock.current = false; setBusyId(null);
      restoreProjectFocus(trigger);
    }
  };

  const handleDuplicate = async (project: CanvasProject, e: React.MouseEvent) => {
    e.stopPropagation();
    if (operationLock.current) return;
    const trigger = e.currentTarget.closest('[data-project-card-menu]')?.querySelector<HTMLButtonElement>('button');
    operationLock.current = true; setBusyId(project.id); setOperationError(undefined); setMenuOpenId(null);
    try { await duplicateProject(project.id); }
    catch (error) { setOperationError(describeServiceError(error, 'canvasNodes.localProject.duplicateFailed')); }
    finally { operationLock.current = false; setBusyId(null); restoreProjectFocus(trigger); }
  };

  const handleCreateNew = () => {
    if (!hydrated) return;
    const newProj = createProject();
    onEnterCanvas?.(newProj.id);
  };

  const handleSelectCard = (id: string) => {
    if (!hydrated) return;
    selectProject(id);
    onEnterCanvas?.(id);
  };

  const [searchOpen, setSearchOpen] = useState(false);
  const [query, setQuery] = useState('');
  const [scope, setScope] = useState<CanvasProjectScope>('all');
  const [order, setOrder] = useState<CanvasProjectOrder>('updated');
  const [period, setPeriod] = useState<CanvasProjectPeriod>('all');
  const headerSlot = useContext(AssetHeaderSlotContext);
  const search = query.trim().toLocaleLowerCase();
  const scopedProjects = useMemo(
    () => (scope === 'all'
      ? projects
      : projects.filter(proj => (scope === 'builtin' ? isBuiltInCanvasProject(proj.id) : !isBuiltInCanvasProject(proj.id)))),
    [projects, scope],
  );
  const filteredProjects = filterCanvasProjects(scopedProjects, { query, order, period });
  const displayedProjects = assetView ? filteredProjects : filteredProjects.slice(0, 3);
  const hasRecentProjects = projects.length > 0;

  const createCard = (
    <div className="relative">
    <button
      type="button"
      disabled={!hydrated}
      onClick={handleCreateNew}
      aria-label={t('canvas.newProject')}
      className={`group/new flex aspect-video w-full flex-col items-center justify-center gap-2 border text-slate-700 transition-colors focus-visible:outline-2 focus-visible:outline-offset-4 focus-visible:outline-sky-400 disabled:cursor-wait disabled:opacity-60 dark:text-white ${assetView ? 'rounded-[8px] border-slate-200/70 bg-slate-100 hover:bg-slate-200/80 dark:border-white/[0.04] dark:bg-[#ffffff0a] dark:hover:bg-[#ffffff14]' : 'rounded-2xl border-slate-200 bg-slate-50 bg-[radial-gradient(circle,#cbd5e1_1px,transparent_1px)] [background-size:22px_22px] hover:border-slate-400 dark:border-white/[0.08] dark:bg-[#1c1c1e] dark:bg-[radial-gradient(circle,#ffffff12_1px,transparent_1px)] dark:hover:border-white/25'}`}
    >
      <span className={`flex h-9 w-9 items-center justify-center transition-transform group-hover/new:scale-110 ${assetView ? 'text-slate-600 dark:text-[#b4b4bc]' : 'rounded-xl bg-white text-slate-900 shadow-sm'}`}>
        <Plus className={assetView ? 'h-6 w-6' : 'h-5 w-5'} strokeWidth={assetView ? 1.75 : 2} />
      </span>
      {!assetView && <span className="text-sm font-medium">{t('canvas.newProject')}</span>}
    </button>
    </div>
  );
  const scopeOptions = [
    { value: 'all', label: t('assets.scopeAll') },
    { value: 'builtin', label: t('assets.scopeBuiltin') },
    { value: 'personal', label: t('assets.scopePersonal') },
  ];
  const periodOptions = [
    { value: 'all', label: t('canvas.allTime') },
    { value: 'week', label: t('canvas.lastDays', { days: 7 }) },
    { value: 'month', label: t('canvas.lastDays', { days: 30 }) },
  ];
  const sortOptions = [
    { value: 'updated', label: t('canvas.recentlyEdited') },
    { value: 'created', label: t('canvas.recentlyCreated') },
    { value: 'title', label: t('canvas.nameSort') },
  ];

  const assetOperateControls = (
    <div className="inline-flex h-9 items-center gap-1 rounded-lg border border-slate-200/80 bg-slate-100/90 p-1 dark:border-white/[0.06] dark:bg-[#272727b8]">
      {searchOpen || query ? (
        <div className="flex items-center gap-1 pl-1.5 pr-0.5">
          <Search className="h-3.5 w-3.5 shrink-0 text-slate-400 dark:text-[#9A9AA0]" />
          <input
            ref={searchBox}
            autoFocus={searchOpen}
            type="search"
            aria-label={t('canvas.searchProjects')}
            placeholder={t('canvas.searchCanvases')}
            value={query}
            onChange={event => setQuery(event.target.value)}
            onKeyDown={event => {
              if (event.key === 'Escape' && !event.nativeEvent.isComposing) {
                if (query) setQuery('');
                else setSearchOpen(false);
              }
            }}
            className="h-7 w-32 sm:w-44 bg-transparent text-xs text-slate-800 placeholder-slate-400 outline-none dark:text-[#EDEDED] dark:placeholder-[#787880]"
          />
          <button
            type="button"
            aria-label={query ? t('common.clearSearch') : t('common.close')}
            onClick={() => {
              if (query) { setQuery(''); searchBox.current?.focus(); }
              else setSearchOpen(false);
            }}
            className="flex h-6 w-6 items-center justify-center rounded-md text-slate-400 hover:bg-black/[0.05] hover:text-slate-800 dark:text-[#9A9AA0] dark:hover:bg-white/[0.08] dark:hover:text-white cursor-pointer"
          >
            <X className="h-3.5 w-3.5" />
          </button>
        </div>
      ) : (
        <button
          type="button"
          onClick={() => setSearchOpen(true)}
          title={t('canvas.searchProjects')}
          aria-label={t('canvas.searchProjects')}
          className="flex h-7 w-7 items-center justify-center rounded-[6px] text-slate-600 transition-colors hover:bg-black/[0.05] hover:text-slate-950 dark:text-[#ffffffb2] dark:hover:bg-white/[0.08] dark:hover:text-white cursor-pointer"
        >
          <Search className="h-[15px] w-[15px]" strokeWidth={1.9} />
        </button>
      )}
      <span className="h-2.5 w-px bg-slate-300/80 dark:bg-white/[0.12]" aria-hidden="true" />
      <button
        type="button"
        disabled={!hydrated}
        title={t('canvas.importProject')}
        aria-label={t('canvas.importProject')}
        onClick={() => setImportOpen(true)}
        className="flex h-7 w-7 items-center justify-center rounded-[6px] text-slate-600 transition-colors hover:bg-black/[0.05] hover:text-slate-950 disabled:opacity-50 dark:text-[#ffffffb2] dark:hover:bg-white/[0.08] dark:hover:text-white cursor-pointer"
      >
        <FolderUp className="h-[15px] w-[15px]" strokeWidth={1.9} />
      </button>
    </div>
  );

  return {
    t, onOpenAll, allProjectsButton, assetView, scope,
    scopeOptions, setScope, period, periodOptions, setPeriod, order, sortOptions,
    setOrder, headerSlot, assetOperateControls, importOpen, setImportOpen, selectProject, onEnterCanvas,
    operationError, hydrated, hasRecentProjects, search, displayedProjects, createCard, editingId,
    menuOpenId, handleSelectCard, editingTitle, setEditingTitle, handleSaveRename, editingMenuButton, setEditingId,
    restoreProjectFocus, locale, setMenuOpenId, busyId, projectMenu, handleStartRename, handleDuplicate,
    handleDelete,
  };
}
