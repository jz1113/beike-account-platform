import { assistantSkillDescription, assistantSkillTitle } from '@client/shared/skills/model/skillTypes';
import { useI18n } from '@client/shared/i18n';
import { useState, useRef, useEffect, useMemo, type ChangeEvent, type RefObject } from 'react';
import { createPortal } from 'react-dom';
import { Film, Layers, RefreshCw, Search, X } from 'lucide-react';
import { usePromptBarBindings } from '@client/shared/prompt-bar/PromptBarProvider';
import { CreationSkillDetailModal } from '@client/shared/skills/components/CreationSkillDetailModal';
import { SkillCard } from '@client/shared/skills/components/SkillCard';
import { librarySkillItem, skillPresentation } from '@client/shared/skills/model/libraryView';
import { CodexAgentSkillSection } from '@client/shared/skills/components/CodexAgentSkillSection';
import { CodexSkillDetailModal } from '@client/shared/skills/components/CodexSkillDetailModal';
import { loadSkillFavorites, saveSkillFavorites } from '@client/shared/skills/model/skillTypes';
import { BUILTIN_ASSISTANT_SKILLS, mergeAssistantSkills, type AssistantSkill } from '@shared/domain/assistant/skills';
import { loraCardToSkillItem } from './preferences/h3LoraCatalog';
import {
  LORA_SCALE_PRESETS,
  LoraDetailModal,
} from './PromptBarLoraDetailModal';
import {
  LoraFavoriteKey,
  PromptBarLoraTabPanel,
  buildLoraCards,
  usePromptBarLoraState,
} from './PromptBarLoraTabPanel';

const SKILL_TABS = [
  { key: 'all', label: 'sidebar.skills' },
  { key: 'lora', label: 'skills.lora' },
  { key: 'my', label: 'skills.personal' },
  { key: 'favorite', label: 'skills.favorites' },
] as const;

export type SkillTabKey = (typeof SKILL_TABS)[number]['key'];

interface PromptBarSkillsModalProps {
  isOpen: boolean;
  initialTab?: SkillTabKey;
  loraBaseUrl?: string;
  onClose: () => void;
  triggerRef: RefObject<HTMLElement | null>;
  isUp?: boolean;
  onUseSkill: (skill: { id: string; title: string }, initialPromptOverride?: string, referenceImages?: readonly string[]) => void;
  onClearCreationSkill?: () => void;
  onApplyLora?: (loraAlias: string, scale: number, examplePrompt?: string) => void;
  onAgentCreate: () => void;
  onManualCreate: () => void;
  onUploadFiles: (files: File[]) => void;
}

export default function PromptBarSkillsModal({
  isOpen,
  initialTab,
  loraBaseUrl,
  onClose,
  onUseSkill,
  onClearCreationSkill,
  onApplyLora,
  onAgentCreate,
  onManualCreate,
  onUploadFiles,
}: PromptBarSkillsModalProps) {
  const promptBar = usePromptBarBindings();
  const { t } = useI18n();
  const createMenuRef = useRef<HTMLDivElement>(null);
  const uploadFileInputRef = useRef<HTMLInputElement>(null);

  const [preferredPresentation, setPresentation] = useState<'agent' | 'creation'>('creation');
  const [selectedTab, setSelectedTab] = useState<SkillTabKey>(initialTab ?? 'all');
  const [searchQuery, setSearchQuery] = useState('');
  const [selectedSkillId, setSelectedSkillId] = useState<string | null>(null);
  const [showCreateMenu, setShowCreateMenu] = useState(false);
  const [favorites, setFavorites] = useState<Set<string>>(() => loadSkillFavorites());
  const [toastMsg, setToastMsg] = useState<string | null>(null);

  const customSkills = promptBar.useSelection((s) => s.assistantCustomSkills);
  const disabledBuiltinSkillIds = promptBar.useSelection((s) => s.disabledBuiltinSkillIds);
  const activeAssistantSkillId = promptBar.useSelection((s) => s.activeAssistantSkillId);
  const setActiveAssistantSkillId = promptBar.useSelection((s) => s.setActiveAssistantSkillId);
  const deleteAssistantSkill = promptBar.useSelection((s) => s.deleteAssistantSkill);

  const skills = useMemo(() => {
    const disabled = new Set(disabledBuiltinSkillIds || []);
    const enabledBuiltins = BUILTIN_ASSISTANT_SKILLS.filter((skill) => !disabled.has(skill.id));
    return mergeAssistantSkills(customSkills, enabledBuiltins);
  }, [customSkills, disabledBuiltinSkillIds]);
  const hasAgentSkills = skills.some(skill => skillPresentation(skill) === 'agent');
  const presentation = hasAgentSkills ? preferredPresentation : 'creation';

  const showToast = (msg: string) => {
    setToastMsg(msg);
    window.setTimeout(() => setToastMsg(null), 2400);
  };

  const loraState = usePromptBarLoraState({
    isOpen,
    loraBaseUrl,
    favorites,
    setFavorites,
    saveFavorites: saveSkillFavorites,
    onApplyLora,
    onClose,
    showToast,
  });

  useEffect(() => {
    if (!isOpen) {
      setShowCreateMenu(false);
      setSelectedSkillId(null);
      return;
    }
    if (initialTab) setSelectedTab(initialTab);
    void promptBar.readState().refreshAssistantSkills().catch(() => {});
  }, [isOpen, initialTab, promptBar]);

  useEffect(() => {
    if (!showCreateMenu) return;
    const handleOutside = (event: globalThis.MouseEvent) => {
      if (!createMenuRef.current?.contains(event.target as Node)) setShowCreateMenu(false);
    };
    document.addEventListener('mousedown', handleOutside);
    return () => document.removeEventListener('mousedown', handleOutside);
  }, [showCreateMenu]);

  const { detailAlias: loraDetailAlias, setDetailAlias: setLoraDetailAlias } = loraState;

  useEffect(() => {
    if (!isOpen) return;
    const handleEscape = (event: KeyboardEvent) => {
      if (event.key === 'Escape') {
        if (loraDetailAlias) {
          event.stopPropagation();
          setLoraDetailAlias(null);
        } else if (selectedSkillId) {
          event.stopPropagation();
          setSelectedSkillId(null);
        } else onClose();
      }
    };
    window.addEventListener('keydown', handleEscape);
    return () => window.removeEventListener('keydown', handleEscape);
  }, [isOpen, onClose, selectedSkillId, loraDetailAlias, setLoraDetailAlias]);

  if (!isOpen) return null;

  const q = searchQuery.trim().toLowerCase();
  const filteredSkills = skills.filter((skill) => {
    if (selectedTab === 'lora') return false;
    if (skillPresentation(skill) !== presentation) return false;
    if (selectedTab === 'my' && skill.isBuiltin) return false;
    if (selectedTab === 'favorite' && !favorites.has(skill.id) && !favorites.has(`assistant:${skill.id}`) && !skill.isFavorite) {
      return false;
    }
    if (!q) return true;
    const title = assistantSkillTitle(skill, t).toLowerCase();
    return (
      title.includes(q) ||
      skill.name.toLowerCase().includes(q) ||
      Boolean(skill.category && skill.category.toLowerCase().includes(q)) ||
      assistantSkillDescription(skill, t).toLowerCase().includes(q) || skill.description.toLowerCase().includes(q)
    );
  });

  const favoriteLoraCards = selectedTab === 'favorite' ? loraState.favoriteCards(searchQuery) : [];
  const hasFavoriteLoras = favoriteLoraCards.length > 0;
  const selectedLoraCard = loraState.detailAlias
    ? buildLoraCards(loraState.options, loraState.activeLora).find((c) => c.alias === loraState.detailAlias) || null
    : null;

  const selectedSkill = selectedSkillId ? skills.find((s) => s.id === selectedSkillId) || null : null;

  const handleToggleFavorite = (skill: AssistantSkill) => {
    const key = `assistant:${skill.id}`;
    const next = new Set(favorites);
    if (next.has(key) || next.has(skill.id)) {
      next.delete(key);
      next.delete(skill.id);
    } else next.add(key);
    setFavorites(next);
    saveSkillFavorites(next);
  };

  const handleToggleActive = (skill: AssistantSkill) => {
    const nextId = activeAssistantSkillId === skill.id ? null : skill.id;
    if (nextId) promptBar.readState().setQuickGenMode('agent');
    setActiveAssistantSkillId(nextId);
    const title = assistantSkillTitle(skill, t);
    showToast(t(nextId ? 'skills.select' : 'skills.unselect', { title }));
  };

  const handleTryNow = (skill: AssistantSkill, initialPromptOverride?: string, referenceImages?: readonly string[]) => {
    onUseSkill({ id: skill.id, title: skill.displayName || skill.name }, initialPromptOverride, referenceImages);
    setSelectedSkillId(null);
    onClose();
  };

  const handleUploadLocalSkill = (event: ChangeEvent<HTMLInputElement>) => {
    const files = event.target.files ? Array.from(event.target.files) : [];
    event.target.value = '';
    if (files.length === 0) return;
    setShowCreateMenu(false);
    onClose();
    onUploadFiles(files);
  };

  return createPortal(
    <div
      role="dialog"
      aria-modal="true"
      aria-label={t('sidebar.skills')}
      className="fixed inset-0 z-[110] flex items-center justify-center bg-slate-950/20 p-4 backdrop-blur-[2px] animate-fade-in select-none dark:bg-black/50"
      onMouseDown={(event) => {
        if (event.target === event.currentTarget) onClose();
      }}
    >
      <input type="file" ref={uploadFileInputRef} accept=".md,.zip,.txt,text/markdown,application/zip" multiple className="hidden" onChange={handleUploadLocalSkill} />

      <div className="relative flex h-[min(760px,88vh)] w-full max-w-[1040px] flex-col overflow-hidden rounded-[24px] border border-slate-200/80 bg-[#F7F8FA] text-slate-900 shadow-[0_24px_60px_-24px_rgba(15,23,42,0.35)] dark:border-white/10 dark:bg-[#161618] dark:text-[#EDEDED] dark:shadow-[0_24px_60px_rgba(0,0,0,0.65)]">
        <div className="flex shrink-0 flex-wrap items-center justify-between gap-3 border-b border-slate-200/70 px-6 pt-5 pb-4 dark:border-white/[0.07]">
          {hasAgentSkills ? <nav aria-label={t('skills.types')} className="flex items-center rounded-full bg-slate-200/70 p-1 dark:bg-white/[0.06]">
            {([
              ['creation', t('skills.creation'), Film],
              ['agent', t('skills.agent'), Layers],
            ] as const).map(([kind, label, Icon]) => {
              const active = presentation === kind;
              return (
                <button
                  type="button"
                  key={kind}
                  aria-pressed={active}
                  onClick={() => setPresentation(kind)}
                  className={`flex cursor-pointer items-center gap-1.5 rounded-full px-3.5 py-1.5 text-xs font-semibold transition ${
                    active
                      ? 'bg-white text-slate-950 shadow-2xs dark:bg-[#252830] dark:text-white'
                      : 'text-slate-500 hover:text-slate-800 dark:text-slate-400 dark:hover:text-slate-200'
                  }`}
                >
                  <Icon size={13} />
                  <span>{label}</span>
                </button>
              );
            })}
          </nav> : <h2 className="font-semibold">{t('sidebar.skills')}</h2>}

          <div className="flex items-center gap-2.5">
            <div className="flex h-9 w-48 items-center gap-2 rounded-full border border-slate-200/80 bg-white px-3.5 transition-colors focus-within:border-slate-300 sm:w-56 dark:border-white/10 dark:bg-white/[0.04] dark:focus-within:border-white/25">
              <Search className="h-3.5 w-3.5 shrink-0 text-slate-400 dark:text-slate-500" />
              <input
                type="text"
                value={searchQuery}
                onChange={(e) => setSearchQuery(e.target.value)}
                aria-label={t('skills.search')} placeholder={t('skills.search')}
                className="w-full bg-transparent text-xs text-slate-800 outline-none placeholder:text-slate-400 dark:text-slate-100 dark:placeholder:text-slate-500"
              />
            </div>

            <div className="relative" ref={createMenuRef}>
              <button
                type="button"
                onClick={() => setShowCreateMenu((prev) => !prev)}
                className="flex h-9 cursor-pointer items-center justify-center rounded-full bg-slate-900 px-4 text-xs font-semibold text-white transition-all hover:bg-slate-800 active:scale-[0.98] dark:bg-white dark:text-slate-900 dark:hover:bg-slate-100"
              >
                <span>{t('skills.create')}</span>
              </button>

              {showCreateMenu && (
                <div className="absolute right-0 top-[calc(100%+10px)] z-50 w-44 rounded-[22px] border border-slate-200/80 bg-white/95 p-2 shadow-[0_16px_40px_rgba(15,23,42,0.12)] backdrop-blur-xl dark:border-white/10 dark:bg-[#22242A]/95 dark:shadow-[0_18px_44px_rgba(0,0,0,0.55)]">
                  {([
                    [t('skills.createWithAgent'), () => { setShowCreateMenu(false); onClose(); onAgentCreate(); }],
                    [t('skills.upload'), () => uploadFileInputRef.current?.click()],
                    [t('skills.createManually'), () => { setShowCreateMenu(false); onClose(); onManualCreate(); }],
                  ] as const).map(([label, handler]) => (
                    <button
                      key={label}
                      type="button"
                      onClick={handler}
                      className="flex w-full cursor-pointer items-center rounded-xl px-4 py-2.5 text-left text-[13px] font-medium text-slate-600 transition-colors hover:bg-slate-100/90 hover:text-slate-950 dark:text-slate-300 dark:hover:bg-white/[0.08] dark:hover:text-white"
                    >
                      <span>{label}</span>
                    </button>
                  ))}
                </div>
              )}
            </div>

            <button
              type="button"
              onClick={onClose}
              aria-label={t('skills.closePicker')}
              className="cursor-pointer rounded-full p-1.5 text-slate-400 transition-colors hover:bg-slate-200/70 hover:text-slate-700 dark:hover:bg-white/10 dark:hover:text-white"
            >
              <X className="h-4 w-4" />
            </button>
          </div>
        </div>

        <div className="shrink-0 px-6 pt-3 pb-2">
          <div className="flex items-center gap-1.5">
            {SKILL_TABS.map((tab) => (
              <button
                key={tab.key}
                type="button"
                aria-pressed={selectedTab === tab.key}
                onClick={() => setSelectedTab(tab.key)}
                className={`inline-flex cursor-pointer items-center gap-1.5 rounded-full px-3.5 py-1.5 text-xs font-medium transition-colors ${
                  selectedTab === tab.key
                    ? 'bg-slate-200/90 font-semibold text-slate-900 dark:bg-white/15 dark:text-white'
                    : 'text-slate-500 hover:bg-slate-200/50 hover:text-slate-800 dark:text-slate-400 dark:hover:bg-white/5 dark:hover:text-slate-200'
                }`}
              >
                <span>{t(tab.label)}</span>
                {tab.key === 'lora' && loraState.activeLora && (
                  <span className="h-1.5 w-1.5 rounded-full bg-blue-500" aria-hidden="true" />
                )}
              </button>
            ))}
            {selectedTab === 'lora' ? (
              <div className="ml-auto flex flex-wrap items-center gap-1.5">
                <div className="hidden items-center gap-1 rounded-full bg-slate-200/70 p-0.5 sm:flex dark:bg-white/[0.06]">
                  <span className="pl-2 pr-1 text-[11px] text-slate-500 dark:text-slate-400">强度</span>
                  {LORA_SCALE_PRESETS.map((preset) => (
                    <button
                      key={preset}
                      type="button"
                      onClick={() => loraState.setScale(preset)}
                      className={`cursor-pointer rounded-full px-2 py-0.5 text-[11px] font-medium transition-colors ${
                        Math.abs(loraState.loraScale - preset) < 0.01
                          ? 'bg-white text-slate-950 shadow-2xs dark:bg-[#252830] dark:text-white'
                          : 'text-slate-500 hover:text-slate-800 dark:text-slate-400 dark:hover:text-slate-200'
                      }`}
                    >
                      {preset.toFixed(1)}
                    </button>
                  ))}
                </div>
                <button
                  type="button"
                  onClick={loraState.refresh}
                  disabled={loraState.loading}
                  aria-label="刷新 LoRA 列表"
                  title="刷新云端 LoRA 列表"
                  className="flex h-7 w-7 cursor-pointer items-center justify-center rounded-full text-slate-500 transition hover:bg-slate-200/70 hover:text-slate-800 disabled:opacity-50 dark:text-slate-400 dark:hover:bg-white/10 dark:hover:text-white"
                >
                  <RefreshCw className={`h-3.5 w-3.5 ${loraState.loading ? 'animate-spin' : ''}`} />
                </button>
                {loraState.activeLora && (
                  <button
                    type="button"
                    onClick={loraState.clear}
                    className="cursor-pointer rounded-full px-3 py-1.5 text-xs text-slate-600 hover:bg-slate-100 dark:text-slate-300 dark:hover:bg-white/10"
                  >
                    {t('skills.stopUsing')}
                  </button>
                )}
              </div>
            ) : presentation === 'creation' && onClearCreationSkill && (
              <button
                type="button"
                onClick={() => {
                  onClose();
                  onClearCreationSkill();
                }}
                className="ml-auto cursor-pointer rounded-full px-3 py-1.5 text-xs text-slate-600 hover:bg-slate-100 dark:text-slate-300 dark:hover:bg-white/10"
              >
                {t('skills.stopUsing')}
              </button>
            )}
          </div>
        </div>

        <div className="min-h-0 flex-1 overflow-y-auto px-6 pt-2 pb-6">
          {selectedTab === 'lora' ? (
            <PromptBarLoraTabPanel
              options={loraState.options}
              loading={loraState.loading}
              warning={loraState.warning}
              searchQuery={searchQuery}
              activeLora={loraState.activeLora}
              favorites={favorites}
              onRefresh={loraState.refresh}
              onToggleFavorite={loraState.toggleFavorite}
              onSelectLora={loraState.select}
              onClearLora={loraState.clear}
              onOpenDetail={(alias) => loraState.setDetailAlias(alias)}
            />
          ) : presentation === 'creation' ? (
            <div className="grid grid-cols-1 gap-x-5 gap-y-6 sm:grid-cols-2 lg:grid-cols-3">
              {filteredSkills.map((skill) => {
                const item = librarySkillItem({ kind: 'assistant', content: skill }, t);
                const isFav = favorites.has(`assistant:${skill.id}`) || favorites.has(skill.id) || Boolean(skill.isFavorite);
                return (
                  <SkillCard
                    key={skill.id}
                    skill={item}
                    isFavorite={isFav}
                    onToggleFavorite={() => handleToggleFavorite(skill)}
                    onUseSkill={(_, example) =>
                      handleTryNow(skill, example ? item.example?.prompt : undefined, example ? item.example?.referenceImages : undefined)
                    }
                    onDetail={() => setSelectedSkillId(skill.id)}
                    onEdit={() => setSelectedSkillId(skill.id)}
                    onDelete={() => { void deleteAssistantSkill(skill.id); }}
                    onFeed={() => {}}
                  />
                );
              })}
              {favoriteLoraCards.map((card) => (
                <SkillCard
                  key={`lora:${card.alias}`}
                  skill={loraCardToSkillItem(card)}
                  isActive={loraState.activeLora === card.alias}
                  isFavorite={favorites.has(LoraFavoriteKey(card.alias))}
                  onToggleFavorite={() => loraState.toggleFavorite(card.alias)}
                  onUseSkill={(_, example) => {
                    if (!example && loraState.activeLora === card.alias) {
                      loraState.clear();
                      return;
                    }
                    loraState.select(card.alias, example ? card.examplePrompt : undefined);
                  }}
                  onDetail={() => loraState.setDetailAlias(card.alias)}
                  onEdit={() => loraState.setDetailAlias(card.alias)}
                  onDelete={() => {}}
                  onFeed={() => {}}
                />
              ))}
              {!filteredSkills.length && !hasFavoriteLoras && (
                <p className="col-span-full py-10 text-center text-xs text-slate-500">{t('skills.noMatchingCreative')}</p>
              )}
            </div>
          ) : (
            <CodexAgentSkillSection
              skills={filteredSkills}
              activeSkillId={activeAssistantSkillId}
              favorites={favorites}
              grouped={!q && selectedTab === 'all'}
              onSelectSkill={(skill) => setSelectedSkillId(skill.id)}
              onQuickToggleSkill={handleToggleActive}
              onToggleFavorite={handleToggleFavorite}
            />
          )}
        </div>

        {selectedSkill && skillPresentation(selectedSkill) === 'creation' ? (
          <CreationSkillDetailModal
            key={selectedSkill.id}
            item={librarySkillItem({ kind: 'assistant', content: selectedSkill }, t)}
            draftPrompt={promptBar.readState().quickPrompt}
            isFavorite={favorites.has(`assistant:${selectedSkill.id}`) || favorites.has(selectedSkill.id) || Boolean(selectedSkill.isFavorite)}
            onClose={() => setSelectedSkillId(null)}
            onToggleFavorite={() => handleToggleFavorite(selectedSkill)}
            onUse={(initialPromptOverride, referenceImages) => handleTryNow(selectedSkill, initialPromptOverride, referenceImages)}
            showToast={showToast}
          />
        ) : (
          <CodexSkillDetailModal
            usePortal={false}
            skill={selectedSkill}
            isActive={Boolean(selectedSkill && activeAssistantSkillId === selectedSkill.id)}
            onClose={() => setSelectedSkillId(null)}
            onToggleActive={handleToggleActive}
            onTryNow={handleTryNow}
            onDelete={async (skill) => {
              await deleteAssistantSkill(skill.id);
              showToast(t('skills.uninstalled'));
            }}
            showToast={showToast}
          />
        )}

        {selectedLoraCard && (
          <LoraDetailModal
            card={selectedLoraCard}
            selected={loraState.activeLora === selectedLoraCard.alias}
            loraScale={loraState.loraScale}
            isFavorite={favorites.has(LoraFavoriteKey(selectedLoraCard.alias))}
            onClose={() => loraState.setDetailAlias(null)}
            onToggleFavorite={() => loraState.toggleFavorite(selectedLoraCard.alias)}
            onLoraScaleChange={loraState.setScale}
            onUse={(examplePrompt) => loraState.select(selectedLoraCard.alias, examplePrompt)}
            onClear={loraState.clear}
            showToast={showToast}
          />
        )}

        {toastMsg && (
          <div role="status" className="pointer-events-none absolute bottom-5 left-1/2 z-40 -translate-x-1/2 rounded-full bg-slate-900 px-4 py-2 text-xs font-medium text-white shadow-lg dark:bg-white dark:text-slate-900">
            {toastMsg}
          </div>
        )}
      </div>
    </div>,
    document.body,
  );
}
