import { announceSkillLibraryChange } from '@client/shared/api/skillLibrary';
import StyleExtractModal from '@client/shared/modals/StyleExtractModal';
import { skillEntryKey, type SkillRuntime } from '@shared/domain/skills/library';
import { librarySkillItem } from '@client/shared/skills/model/libraryView';
import { AgentCreateSkillBar } from '@client/shared/skills/components/AgentCreateSkillBar';
import { CodexSkillDetailModal } from '@client/shared/skills/components/CodexSkillDetailModal';
import { ManualSkillStudioModal } from '@client/shared/skills/components/ManualSkillStudioModal';
import { CreationSkillDetailModal } from '@client/shared/skills/components/CreationSkillDetailModal';
import { SkillsTopNav } from './components/SkillsTopNav';
import { WorkshopSkillEditor } from './components/WorkshopSkillEditor';
import { useSkillsWorkspace } from "./useSkillsWorkspace";
import type { Props } from "./useSkillsWorkspace";
import { SkillsCategoryFilter, SkillsCardGrid, SkillFilesLocationDialog } from "./SkillsWorkspacePanels";

/** Both global navigation and the workshop open this same library. */
function SkillsWorkspaceView(props: Props) {
  const {
    backgroundStyle, fileInput, studio, t, tab, setTab,
    setCategory, allItems, runtime, setRuntime, filteredByUser, resetFilters, category,
    categories, setFilesLocationOpen, query, setQuery, loading,
    reload, setAgentOpen, setExtractOpen, setWorkshopEditor, agentOpen,
    askAgentToCreate, showToast, error, filteredSkills, library, activeAssistantSkillId, favorites,
    setAgentDetail, toggleAgentSkill, toggleFavoriteByKey, openSkillDetail, applySkill, edit, feed,
    remove, setDetail, entries, duplicateSkill, myLibraryEmpty, run, requestStyle,
    folderInput, filesLocationOpen, workshopEditor, feedSkill, extractOpen, detail, quickPrompt,
    agentDetail, tryAgentSkill, removeAssistant, message, canManagePlatformSkills,
  } = useSkillsWorkspace(props);

  return (
    <div className={`flex h-full min-h-0 flex-1 flex-col overflow-hidden text-slate-900 dark:text-slate-100 ${backgroundStyle === 'clean' ? 'bg-[#f8fafc] dark:bg-[#121214]' : 'bg-transparent'}`}>
      <input ref={fileInput} type="file" multiple accept=".md,.zip,.txt,text/markdown,application/zip" className="hidden" onChange={(event) => {
        if (event.target.files?.length) void studio.upload(event.target.files);
        event.target.value = '';
      }} />
      <SkillsTopNav
        scopeControls={
          <div className="flex min-w-0 flex-wrap items-center gap-x-6 gap-y-2">
            <div role="group" aria-label={t('skills.scope')} className="flex items-center gap-6">
              {([['all', 'assets.all'], ['my', 'skills.mine'], ['favorite', 'skills.favorites']] as const).map(([value, label]) => (
                <button
                  key={value}
                  type="button"
                  aria-pressed={tab === value}
                  onClick={() => {
                    setTab(value);
                    setCategory('全部');
                  }}
                  className={`relative cursor-pointer pb-2 text-sm transition-colors ${tab === value ? 'font-medium text-slate-950 after:absolute after:inset-x-0 after:bottom-0 after:h-0.5 after:rounded-full after:bg-slate-950 dark:text-white dark:after:bg-white' : 'font-medium text-slate-500 hover:text-slate-800 dark:text-slate-400 dark:hover:text-slate-200'}`}
                >
                  {t(label)}
                </button>
              ))}
            </div>

            <div className="flex flex-wrap items-center gap-2.5">
              {(allItems.some((item) => item.runtime === 'workshop') || runtime === 'workshop') && (
                <select
                  aria-label={t('skills.scene')}
                  value={runtime}
                  onChange={(event) => {
                    setRuntime(event.target.value as SkillRuntime | 'all');
                    setCategory('全部');
                  }}
                  className="h-8 rounded-full border border-slate-200 bg-white px-3 text-xs text-slate-600 dark:border-white/10 dark:bg-[#202226] dark:text-slate-300"
                >
                  <option value="all">{t('skills.allScenes')}</option>
                  <option value="assistant">{t('skills.assistantScene')}</option>
                  <option value="workshop">{t('skills.workshopScene')}</option>
                </select>
              )}
              {filteredByUser && (
                <button
                  type="button"
                  onClick={resetFilters}
                  className="cursor-pointer rounded-full px-2.5 py-1 text-xs text-slate-500 hover:bg-slate-200/60 dark:text-slate-400 dark:hover:bg-white/5"
                >
                  {t('common.resetFilters')}
                </button>
              )}
            </div>
          </div>
        }
        categoryControls={<SkillsCategoryFilter selectedCategory={category} onSelectCategory={setCategory} categories={categories} />}
        onFilesLocation={() => setFilesLocationOpen(true)}
        onOpenPlatformControl={canManagePlatformSkills ? () => window.location.assign('/manage/datacenter/skills') : undefined}
        searchQuery={query}
        onSearchChange={setQuery}
        loading={loading}
        onRefresh={() => {
          void reload();
        }}
        onSelectAgentCreate={() => setAgentOpen(true)}
        onSelectLocalUpload={() => fileInput.current?.click()}
        onSelectManualCreate={studio.create}
      />

      <AgentCreateSkillBar
        isOpen={agentOpen}
        onClose={() => setAgentOpen(false)}
        onAskAgent={askAgentToCreate}
        onGenerated={(result) => {
          studio.generated({ ...result, draft: { ...result.draft, kind: 'creation' } });
          setAgentOpen(false);
        }}
        showToast={showToast}
      />

      <section aria-label={t('sidebar.skills')} className="min-h-0 flex-1 overflow-y-auto px-5 pb-10 pt-5 sm:px-8" aria-busy={loading}>
        <div className="w-full space-y-6">
          {error && (
            <div role="alert" className="flex flex-wrap items-center justify-between gap-3 rounded-xl border border-red-200 bg-red-50 p-4 text-sm text-red-700 dark:border-red-500/20 dark:bg-red-500/10 dark:text-red-300">
              <p>{t(error.key, error.params)}</p>
              <button
                type="button"
                onClick={() => {
                  void reload();
                }}
                className="font-semibold underline underline-offset-4"
              >
                {t('common.reload')}
              </button>
            </div>
          )}
          {loading && library.skills.length === 0 ? (
            <div role="status" className="grid gap-5 sm:grid-cols-2 lg:grid-cols-3 xl:grid-cols-4">
              <span className="sr-only">{t('skills.loading')}</span>
              {[1, 2, 3, 4].map((i) => (
                <div key={i} className="aspect-[16/11] animate-pulse rounded-2xl bg-slate-200/60 dark:bg-white/[0.04]" />
              ))}
            </div>
          ) : (
            <SkillsCardGrid
              skills={filteredSkills}
              favorites={favorites}
              activeSkillKey={activeAssistantSkillId ? `assistant:${activeAssistantSkillId}` : undefined}
              onUseSkill={(item, example) =>
                applySkill(item, example ? item.example?.prompt : undefined, example ? item.example?.referenceImages : undefined)
              }
              onEdit={edit}
              onFeed={feed}
              onDelete={remove}
              onDetail={openSkillDetail}
              onToggleFavorite={toggleFavoriteByKey}
              onDuplicate={(item) => {
                const entry = entries.get(item.id);
                if (entry?.kind === 'assistant') duplicateSkill(entry.content);
              }}
              emptyMessage={t(error ? 'skills.studio.library.loadFailed' : myLibraryEmpty ? 'skills.studio.library.emptyMine'
                : tab === 'favorite' && !query.trim() ? 'skills.studio.library.emptyFavorites'
                : filteredByUser ? 'skills.noSkills' : 'skills.studio.library.empty')}
              onEmptyAction={myLibraryEmpty || !filteredByUser ? studio.create : resetFilters}
              emptyActionLabel={t(myLibraryEmpty ? 'skills.studio.library.createMine' : tab === 'favorite' || filteredByUser
                ? 'skills.studio.library.browse' : 'skills.studio.library.create')}
            />
          )}
          {library.hiddenOfficialRecipes.length > 0 && (
            <details className="rounded-xl border border-slate-200 p-4 text-xs text-slate-500 dark:border-white/10 dark:text-slate-400">
              <summary className="cursor-pointer">{t('skills.studio.library.hiddenCount', { count: library.hiddenOfficialRecipes.length })}</summary>
              <div className="mt-4 flex flex-wrap gap-3">
                {library.hiddenOfficialRecipes.map((skill) => (
                  <button
                    type="button"
                    key={skill.id}
                    className="rounded-lg border border-slate-200 px-3 py-2 dark:border-white/10"
                    onClick={() => {
                      void run(`restore:${skill.id}`, () => requestStyle('POST', { id: skill.id }, '?action=restore'));
                    }}
                  >
                    {t('skills.studio.library.restore', { name: skill.name })}
                  </button>
                ))}
              </div>
            </details>
          )}
        </div>
      </section>

      <input
        ref={(element) => {
          folderInput.current = element;
          element?.setAttribute('webkitdirectory', '');
        }}
        type="file"
        multiple
        className="hidden"
        onChange={(event) => {
          if (event.target.files?.length) void studio.upload(event.target.files);
          event.target.value = '';
        }}
      />
      {filesLocationOpen && (
        <SkillFilesLocationDialog onClose={() => setFilesLocationOpen(false)} onImportFolder={() => folderInput.current?.click()} />
      )}
      <ManualSkillStudioModal
        isOpen={studio.open}
        onClose={studio.close}
        showToast={showToast}
        initialFiles={studio.files}
        initialDraft={studio.draft}
        mode={studio.editing ? 'edit' : 'create'}
        onSave={studio.save}
      />
      {workshopEditor && (
        <WorkshopSkillEditor
          key={workshopEditor.id}
          skill={workshopEditor}
          onClose={() => setWorkshopEditor(null)}
          onSaved={() => showToast(t('skills.studio.workshop.saved'))}
        />
      )}
      <StyleExtractModal
        key={feedSkill?.id || 'new'}
        baseSkill={feedSkill}
        initialImages={[]}
        isOpen={extractOpen}
        onClose={() => setExtractOpen(false)}
        onRecipeCreated={() => {
          announceSkillLibraryChange();
          showToast(t('skills.studio.workshop.saved'));
        }}
      />
      {detail && (
        <CreationSkillDetailModal
          useOnly
          key={skillEntryKey(detail)}
          item={librarySkillItem(detail, t)}
          draftPrompt={quickPrompt}
          isFavorite={favorites.has(skillEntryKey(detail))}
          onClose={() => setDetail(null)}
          onToggleFavorite={() => toggleFavoriteByKey(skillEntryKey(detail))}
          onUse={(initialPromptOverride, referenceImages) => {
            applySkill(librarySkillItem(detail, t), initialPromptOverride, referenceImages);
            setDetail(null);
          }}
          showToast={showToast}
        />
      )}
      <CodexSkillDetailModal
        skill={agentDetail}
        isActive={Boolean(agentDetail && activeAssistantSkillId === agentDetail.id)}
        onClose={() => setAgentDetail(null)}
        onToggleActive={toggleAgentSkill}
        onTryNow={tryAgentSkill}
        onEdit={(skill) => {
          setAgentDetail(null);
          studio.edit(skill);
        }}
        onDelete={removeAssistant}
        showToast={showToast}
      />
      {message && (
        <div role="status" className="fixed bottom-10 left-1/2 z-[150] max-w-[90vw] -translate-x-1/2 rounded-full bg-slate-900 px-5 py-2.5 text-xs text-white dark:bg-white dark:text-slate-900">
          {message}
        </div>
      )}
    </div>
  );
}

export default SkillsWorkspaceView;
