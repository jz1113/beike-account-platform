import { createPortal } from 'react-dom';
import GlideSelect from '@client/shared/ui/GlideSelect';
import { isBuiltInCanvasProject, studioCover } from '../../store/canvasProjectDefaults';
import React from 'react';
import { MoreHorizontal, Trash2, Edit2, Copy, LayoutGrid, Hash } from 'lucide-react';
import { type CanvasProjectOrder, type CanvasProjectPeriod } from "../../model/canvasProjectList";
import { CanvasArchiveDialog, CanvasScenePreview, formatCanvasModifiedDate, CanvasSaveStatus } from "./CanvasProjectPreviews";
import type { CanvasProjectScope } from "./CanvasProjectPreviews";
import { useCanvasRecentProjects } from "./useCanvasRecentProjects";
import type { CanvasRecentProjectsProps } from "./useCanvasRecentProjects";

export { CanvasSaveStatus, CanvasArchiveDialog } from "./CanvasProjectPreviews";

const CanvasRecentProjects: React.FC<CanvasRecentProjectsProps> = (props: CanvasRecentProjectsProps) => {
  const {
    t, onOpenAll, allProjectsButton, assetView, scope,
    scopeOptions, setScope, period, periodOptions, setPeriod, order, sortOptions,
    setOrder, headerSlot, assetOperateControls, importOpen, setImportOpen, selectProject, onEnterCanvas,
    operationError, hydrated, hasRecentProjects, search, displayedProjects, createCard, editingId,
    menuOpenId, handleSelectCard, editingTitle, setEditingTitle, handleSaveRename, editingMenuButton, setEditingId,
    restoreProjectFocus, locale, setMenuOpenId, busyId, projectMenu, handleStartRename, handleDuplicate,
    handleDelete,
  } = useCanvasRecentProjects(props);

  return (
    <section aria-label={t(assetView ? 'canvas.allProjectsLabel' : 'canvas.recentProjects')} className="relative w-full space-y-4 select-none">
      {!assetView && onOpenAll && <div className="flex items-center justify-between">
        <h2 className="text-sm font-medium text-slate-700 dark:text-stone-300">{t('canvas.recentProjects')}</h2>
        <button ref={allProjectsButton} type="button" onClick={onOpenAll} className="min-h-9 rounded-lg px-3 text-xs text-slate-600 hover:bg-slate-200/60 hover:text-slate-900 focus-visible:outline-2 focus-visible:outline-sky-400 dark:text-stone-400 dark:hover:bg-white/10 dark:hover:text-white">{t('canvas.allProjects')}</button>
      </div>}
      {assetView && (
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div className="flex flex-wrap items-center gap-0.5">
            <span className="inline-flex h-9 items-center pr-2 text-[14px] font-medium leading-[22px] text-slate-950 dark:text-white">
              {t('assets.canvas')}
            </span>
            <span className="mx-1.5 hidden sm:inline-block h-2.5 w-px bg-slate-300/80 dark:bg-white/[0.14]" aria-hidden="true" />
            <GlideSelect
              ariaLabel={t('assets.filterLabel')}
              align="left"
              size="sm"
              variant="ghost"
              menuWidth={140}
              value={scope}
              active={scope !== 'all'}
              triggerLabel={scope === 'all' ? t('assets.filterLabel') : undefined}
              options={scopeOptions}
              onChange={(next) => setScope(next as CanvasProjectScope)}
            />
            <GlideSelect
              ariaLabel={t('canvas.timeRange')}
              align="left"
              size="sm"
              variant="ghost"
              menuWidth={140}
              value={period}
              active={period !== 'all'}
              triggerLabel={period === 'all' ? t('canvas.time') : undefined}
              options={periodOptions}
              onChange={(next) => setPeriod(next as CanvasProjectPeriod)}
            />
            <GlideSelect
              ariaLabel={t('canvas.projectSort')}
              align="left"
              size="sm"
              variant="ghost"
              menuWidth={148}
              value={order}
              active={order !== 'updated'}
              triggerLabel={order === 'updated' ? t('assets.sort') : undefined}
              options={sortOptions}
              onChange={(next) => setOrder(next as CanvasProjectOrder)}
            />
          </div>
          {headerSlot && typeof document !== 'undefined'
            ? createPortal(assetOperateControls, headerSlot)
            : assetOperateControls}
        </div>
      )}
      {importOpen && <CanvasArchiveDialog mode="import" onClose={()=>setImportOpen(false)} onRestored={project=>{
        selectProject(project.id); onEnterCanvas?.(project.id);
      }}/>}
      {operationError && <p role="alert" className="break-words text-sm text-red-600">{t(operationError.key, operationError.params)}</p>}
      {!hydrated && <p role="status" className="text-sm text-slate-500">{t('canvas.readingLocalProjects')}</p>}
      {(search || period !== 'all' || scope !== 'all') && hasRecentProjects && !displayedProjects.length && <p role="status" className="text-sm text-slate-500">{t('canvas.noMatchingProjects')}</p>}
      <div className={assetView ? 'grid grid-cols-1 items-start gap-x-2 gap-y-4 sm:grid-cols-2 md:grid-cols-3 lg:grid-cols-5' : 'grid grid-cols-1 items-start gap-2 sm:grid-cols-2 lg:grid-cols-4'}>
        {assetView ? <div className="group/card flex min-w-0 flex-col rounded-xl p-1.5 transition-colors hover:bg-slate-100/80 dark:hover:bg-white/[0.04]">{createCard}<span className="mt-2 px-0.5 text-[13px] font-medium leading-5 text-slate-900 dark:text-[#EDEDED]">{t('canvas.newProjectLabel')}</span></div> : createCard}
        {displayedProjects.map((proj) => {
          const builtInCover = {
            'canvas-proj-a714dcc3-884f-4d7e-8506-75bb9f236d51': 'cover-generation.jpg',
            'canvas-proj-48b418d5-2107-4be4-aecf-15550440a32a': 'commerce-images.jpg',
            'canvas-proj-ae2b76ea-4b54-486d-b93b-553972331709': 'commerce-video.jpg',
          }[proj.id];
          const cover = builtInCover ? `${import.meta.env.BASE_URL}canvas-covers/${builtInCover}`
            : studioCover(proj.studioScene) || proj.thumbnail;
          const coverSrcSet = builtInCover ? `${import.meta.env.BASE_URL}canvas-covers-640/${builtInCover} 1x, ${cover} 2x` : undefined;
          const nodeCount = proj.studioScene?.nodes.length ?? proj.nodes.length;
          const detail = nodeCount ? t('canvas.nodeCount', { count: nodeCount }) : t(proj.studioScene?.strokes?.length ? 'canvas.drawingCanvas' : proj.studioScene?.textBoxes?.length ? 'canvas.textCanvas' : 'canvas.projectCanvas');
          const isEditing = editingId === proj.id;
          const isMenuOpen = menuOpenId === proj.id;
          const isBuiltIn = isBuiltInCanvasProject(proj.id);

          return (
            <div
              key={proj.id}
              onClick={() => {
                if (!isEditing) handleSelectCard(proj.id);
              }}
              className={`group/card relative flex min-w-0 cursor-pointer flex-col ${assetView ? 'rounded-xl p-1.5 transition-colors hover:bg-slate-100/80 dark:hover:bg-white/[0.04]' : 'gap-2'}`}
            >
              {/* 卡片封面预览视口 */}
              <button type="button" aria-label={t('canvas.openProject', { title: proj.title })} aria-description={detail} className={`${assetView ? 'rounded-[8px] border border-slate-200/60 bg-slate-100 dark:border-white/[0.04] dark:bg-[#ffffff0a]' : 'rounded-2xl border border-slate-200/80 bg-slate-100 shadow-2xs group-hover/card:shadow-md dark:border-white/10 dark:bg-[#14171D]'} relative aspect-video w-full overflow-hidden transition-all duration-200`}>
                {proj.studioScene?.nodes.length ? <>
                  <CanvasScenePreview scene={proj.studioScene} />
                </> : <span className="flex h-full flex-col items-center justify-center gap-2 text-sm text-slate-400 dark:text-white/35">
                  {assetView ? <Hash aria-hidden="true" className="h-5 w-5" /> : <LayoutGrid aria-hidden="true" className="h-6 w-6" />}
                </span>}
                {cover && <img key={cover} src={cover} srcSet={coverSrcSet} loading="lazy" alt=""
                  onError={event => {
                    const image = event.currentTarget;
                    if (image.srcset && image.currentSrc !== image.src) image.removeAttribute('srcset');
                    else image.hidden = true;
                  }}
                  className="absolute inset-0 w-full h-full object-cover object-center transition-transform duration-300"
                />}
              </button>

              {/* 首页标题叠在封面底部；完整项目列表展示修改日期。 */}
              <div className={assetView ? 'relative flex items-start justify-between gap-1.5 px-0.5 pt-2' : 'absolute inset-x-0 bottom-0 flex items-end justify-between gap-1.5 rounded-b-2xl bg-gradient-to-t from-black/85 to-transparent px-3 pb-2 pt-10 text-white'}>
                <div className="flex-1 min-w-0 flex flex-col gap-0.5">
                  {isEditing ? (
                    <input
                      aria-label={t('canvas.projectName')}
                      maxLength={40}
                      onFocus={event => event.currentTarget.select()}
                      autoFocus
                      type="text"
                      value={editingTitle}
                      onChange={(e) => setEditingTitle(e.target.value)}
                      onBlur={() => handleSaveRename(proj.id)}
                      onKeyDown={(e) => {
                        if (e.nativeEvent.isComposing || (e.key !== 'Enter' && e.key !== 'Escape')) return;
                        e.preventDefault();
                        const trigger = editingMenuButton.current;
                        if (e.key === 'Enter') handleSaveRename(proj.id);
                        else setEditingId(null);
                        restoreProjectFocus(trigger);
                      }}
                      onClick={(e) => e.stopPropagation()}
                      className="w-full text-xs sm:text-[13px] font-semibold text-slate-900 dark:text-white px-1.5 py-0.5 rounded border border-indigo-400 bg-white dark:bg-[#1B1B1E] focus:outline-none"
                    />
                  ) : (
                    <div className="flex min-w-0 items-center gap-1.5">
                      <span className={`truncate text-xs font-medium transition-colors sm:text-[13px] leading-5 ${assetView ? 'text-slate-900 dark:text-[#EDEDED] group-hover/card:text-slate-950 dark:group-hover/card:text-white' : 'text-white'}`}>
                        {proj.title}
                      </span>
                      {isBuiltIn && <span className={`shrink-0 rounded px-1.5 py-0.5 text-[10px] leading-none ${assetView ? 'bg-black/[0.05] text-slate-500 dark:bg-white/[0.08] dark:text-white/50' : 'bg-slate-500/15 text-slate-600 dark:text-stone-300'}`}>{t('canvas.internal')}</span>}
                    </div>
                  )}
                  {assetView && <span className="text-[12px] leading-5 font-normal text-slate-500 dark:text-[#ffffff99]">
                    {t('canvas.lastModified', { date: formatCanvasModifiedDate(proj.updatedAt, locale) })}
                  </span>}
                </div>

                {/* 标题右侧横向三点操作按钮 */}
                <div data-project-card-menu className="relative shrink-0 pt-0.5"
                  onBlur={event => {
                    if (isMenuOpen && !event.currentTarget.contains(event.relatedTarget)) setMenuOpenId(null);
                  }}
                  onKeyDown={event => {
                    if (isMenuOpen && ['ArrowDown','ArrowUp','Home','End'].includes(event.key)) {
                      event.preventDefault();
                      const items = [...event.currentTarget.querySelectorAll<HTMLButtonElement>('[role="menuitem"]')];
                      const index = items.indexOf(document.activeElement as HTMLButtonElement);
                      const next = event.key === 'Home' ? 0 : event.key === 'End' ? items.length-1
                        : (index + (event.key === 'ArrowUp' ? -1 : 1) + items.length) % items.length;
                      items[next]?.focus(); return;
                    }
                    if (event.key !== 'Escape' || !isMenuOpen) return;
                    event.preventDefault();
                    setMenuOpenId(null);
                    event.currentTarget.querySelector('button')?.focus();
                  }}>
                  <button
                    type="button"
                    onClick={(e) => {
                      e.stopPropagation();
                      if (busyId) return;
                      setMenuOpenId(isMenuOpen ? null : proj.id);
                    }}
                                        className={`flex h-7 w-7 items-center justify-center rounded-lg transition-all ${!isMenuOpen && !isEditing ? '[@media(hover:hover)]:opacity-0 [@media(hover:hover)]:group-hover/card:opacity-100 [@media(hover:hover)]:group-focus-within/card:opacity-100' : ''} ${!assetView ? 'text-white/80 hover:bg-white/15 hover:text-white' : 'text-slate-500 dark:text-white/45 hover:text-slate-900 dark:hover:text-white hover:bg-slate-200/70 dark:hover:bg-white/10'}`}
                    title={t('common.moreActions')}
                    aria-label={t('canvas.projectMore', { title: proj.title })}
                    aria-expanded={isMenuOpen}
                    aria-haspopup="menu"
                    disabled={!hydrated}
                    aria-disabled={Boolean(busyId)}
                  >
                    <MoreHorizontal className="w-4 h-4" />
                  </button>

                  {/* 下拉操作菜单 (重命名 / 删除) */}
                  {isMenuOpen && (
                    <div
                      ref={projectMenu}
                      role="menu" aria-label={t('canvas.projectActions', { title: proj.title })}
                      onClick={(e) => e.stopPropagation()}
                      className="absolute right-0 top-full mt-1.5 w-32 p-1 rounded-2xl bg-white dark:bg-[#1B1B1E] border border-slate-100 dark:border-white/10 shadow-[0_8px_30px_rgb(0,0,0,0.12)] dark:shadow-[0_16px_36px_rgba(0,0,0,0.6)] z-30 flex flex-col text-xs text-slate-800 dark:text-[#EDEDED] animate-in fade-in zoom-in-95 duration-100"
                    >
                      <button
                        role="menuitem"
                        type="button"
                        onClick={(e) => handleStartRename(proj, e)}
                        className="flex items-center gap-2.5 px-3 py-2 rounded-xl hover:bg-slate-50 dark:hover:bg-white/10 text-left font-medium text-slate-800 dark:text-[#EDEDED] transition-colors"
                      >
                        <Edit2 className="w-3.5 h-3.5 text-slate-700 dark:text-[#C7C7CC]" />
                        <span>{t('common.rename')}</span>
                      </button>
                      <button type="button" role="menuitem" onClick={e=>void handleDuplicate(proj,e)}
                        className="flex items-center gap-2.5 rounded-xl px-3 py-2 text-left hover:bg-slate-50 dark:hover:bg-white/10">
                        <Copy className="h-3.5 w-3.5"/><span>{t('canvas.duplicateProject')}</span>
                      </button>
                      {!isBuiltIn && <button
                        role="menuitem"
                        type="button"
                        onClick={(e) => handleDelete(proj.id, e)}
                        className="flex items-center gap-2.5 px-3 py-2 rounded-xl hover:bg-slate-50 dark:hover:bg-white/10 text-left font-medium text-slate-800 dark:text-[#EDEDED] transition-colors"
                      >
                        <Trash2 className="w-3.5 h-3.5 text-slate-700 dark:text-[#C7C7CC]" />
                        <span>{t('common.delete')}</span>
                      </button>}
                    </div>
                  )}
                </div>
              </div>
            </div>
          );
        })}
      </div>
      <CanvasSaveStatus failuresOnly />
    </section>
  );
};

export default CanvasRecentProjects;
