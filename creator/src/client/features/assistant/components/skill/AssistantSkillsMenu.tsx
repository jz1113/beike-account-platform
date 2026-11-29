import { useI18n } from '@client/shared/i18n';
import { formatServiceError } from '@client/shared/i18n/serviceError';
import { useModalDialog } from '@client/shared/hooks/useModalDialog';
import { useEffect, useRef, useState } from 'react';
import { Check, ChevronDown, FileSpreadsheet, FolderOpen, ImagePlus, Plus, Search, Upload } from 'lucide-react';
import { AssistantSkillIcon } from '@client/shared/icons/assistant/AssistantIcons';
import { useShallow } from 'zustand/react/shallow';
import { useAppStore } from '@client/store';
import type { AssistantSkill } from '@shared/domain/assistant/skills/types';
import { isBuiltinVideoPromptSkill } from '@shared/domain/assistant/skills/builtin';
import { ManualSkillStudioModal } from '@client/shared/skills/components/ManualSkillStudioModal';
import { buildSkillFromStudio, type SkillStudioPayload } from '@client/shared/skills/model/buildSkillFromStudio';
import type { SkillFileNode } from '@client/shared/skills/model/skillFileTree';
import { parseLocalSkillFiles } from '@client/shared/skills/model/skillPackageParser';
import { assistantSkillDescription, assistantSkillTitle, type SkillDraftData } from '@client/shared/skills/model/skillTypes';

const skillStrokeWidth = 2.2;

interface Props {
  showToast: (msg: string) => void;
  onUploadFiles: () => void;
  enableBatchImport?: boolean;
  onSelectFolderFiles?: (files: FileList | File[]) => void;
  onSelectSheetFiles?: (files: FileList | File[]) => void;
  onSkillSelected?: (skill: AssistantSkill | null) => void;
}

export default function AssistantSkillsMenu({
  showToast,
  onUploadFiles,
  enableBatchImport = false,
  onSelectFolderFiles,
  onSelectSheetFiles,
  onSkillSelected,
}: Props) {
  const { t } = useI18n();
  const store = useAppStore(
    useShallow((s) => ({
      activeId: s.activeAssistantSkillId,
      setActive: s.setActiveAssistantSkillId,
      getSkills: s.getAllAssistantSkills,
      customSkills: s.assistantCustomSkills,
      error: s.assistantSkillsError,
      add: s.addAssistantSkill,
    })),
  );
  const [open, setOpen] = useState(false);
  const [plusMenuOpen, setPlusMenuOpen] = useState(false);
  const [query, setQuery] = useState('');
  const [createOpen, setCreateOpen] = useState(false);
  const [studioOpen, setStudioOpen] = useState(false);
  const [studioFiles, setStudioFiles] = useState<SkillFileNode[] | null>(null);
  const [studioDraft, setStudioDraft] = useState<Partial<SkillDraftData> | null>(null);
  const rootRef = useRef<HTMLDivElement>(null);
  const plusRootRef = useRef<HTMLDivElement>(null);
  const triggerRef = useRef<HTMLButtonElement>(null);
  const createRootRef = useRef<HTMLDivElement>(null);
  const createTriggerRef = useRef<HTMLButtonElement>(null);
  const dismissMenu = () => {
    setQuery('');
    setCreateOpen(false);
    setOpen(false);
  };
  const popoverRef = useModalDialog(open, () => {
    if (createOpen) {
      setCreateOpen(false);
      createTriggerRef.current?.focus();
    } else {
      dismissMenu();
      triggerRef.current?.focus();
    }
  }, { initialFocusSelector: 'input' });
  const fileRef = useRef<HTMLInputElement>(null);
  const folderInputRef = useRef<HTMLInputElement>(null);
  const sheetInputRef = useRef<HTMLInputElement>(null);

  const search = query.trim().toLowerCase().replace(/^\//, '');
  const filtered = store.getSkills()
    .filter((skill) => !isBuiltinVideoPromptSkill(skill.id))
    .map((skill) => ({ skill, title: assistantSkillTitle(skill, t), description: assistantSkillDescription(skill, t) }))
    .filter(({ skill, title, description }) =>
      `${title} ${skill.name} ${description} ${skill.description}`.toLowerCase().includes(search),
    );
  const openStudio = (
    files: SkillFileNode[] | null,
    draft: Partial<SkillDraftData> | null,
  ) => {
    setStudioFiles(files);
    setStudioDraft(draft);
    setStudioOpen(true);
  };
  const saveStudio = async (payload: SkillStudioPayload) => {
    const skill = buildSkillFromStudio(payload);
    await store.add(skill);
    store.setActive(skill.id);
    showToast(t('assistant.skillCreated'));
  };

  useEffect(() => {
    if (!open) return;
    void useAppStore.getState().refreshAssistantSkills().catch(() => {});
    const outside = (event: MouseEvent) => {
      const target = event.target as Node;
      if (!rootRef.current?.contains(target)) dismissMenu();
      else if (!createRootRef.current?.contains(target)) setCreateOpen(false);
    };
    document.addEventListener('mousedown', outside);
    return () => document.removeEventListener('mousedown', outside);
  }, [open]);

  useEffect(() => {
    if (!plusMenuOpen) return;
    const outside = (event: MouseEvent) => {
      if (!plusRootRef.current?.contains(event.target as Node)) setPlusMenuOpen(false);
    };
    const onEscape = (event: KeyboardEvent) => {
      if (event.key === 'Escape') setPlusMenuOpen(false);
    };
    document.addEventListener('mousedown', outside);
    document.addEventListener('keydown', onEscape);
    return () => {
      document.removeEventListener('mousedown', outside);
      document.removeEventListener('keydown', onEscape);
    };
  }, [plusMenuOpen]);

  return (
    <>
      <div className="relative shrink-0" ref={plusRootRef}>
        <button
          type="button"
          className="agent-attachment-button"
          aria-expanded={enableBatchImport ? plusMenuOpen : undefined}
          onClick={() => {
            dismissMenu();
            if (enableBatchImport) {
              setPlusMenuOpen((prev) => !prev);
            } else {
              onUploadFiles();
            }
          }}
          aria-label={t('assistant.upload')}
          title={t('assistant.uploadHint')}
        >
          <Plus size={16} strokeWidth={1.9} aria-hidden="true" />
        </button>
        {enableBatchImport && plusMenuOpen && (
          <div className="agent-popover agent-plus-menu" role="menu">
            <button
              type="button"
              role="menuitem"
              onClick={() => {
                setPlusMenuOpen(false);
                onUploadFiles();
              }}
            >
              <ImagePlus size={14} aria-hidden="true" />
              <span>{t('assistant.upload')}</span>
            </button>
            <button
              type="button"
              role="menuitem"
              title={t('assistant.workflowBar.importFolderHint')}
              onClick={() => {
                setPlusMenuOpen(false);
                folderInputRef.current?.click();
              }}
            >
              <FolderOpen size={14} aria-hidden="true" />
              <span>{t('assistant.workflowBar.importFolder')}</span>
            </button>
            <button
              type="button"
              role="menuitem"
              title={t('assistant.workflowBar.importSheetHint')}
              onClick={() => {
                setPlusMenuOpen(false);
                sheetInputRef.current?.click();
              }}
            >
              <FileSpreadsheet size={14} aria-hidden="true" />
              <span>{t('assistant.workflowBar.importSheet')}</span>
            </button>
          </div>
        )}
      </div>

      <span className="agent-composer-divider" aria-hidden="true" />

      <div className="agent-skills-root" ref={rootRef}>
        <button
          ref={triggerRef}
          type="button"
          className="agent-composer-action"
          aria-label={t('assistant.chooseSkill')}
          aria-expanded={open}
          data-active={Boolean(store.activeId)}
          onClick={() => {
            setPlusMenuOpen(false);
            if (open) dismissMenu();
            else setOpen(true);
          }}
        >
          <AssistantSkillIcon className="h-3.5 w-3.5 shrink-0" strokeWidth={skillStrokeWidth} />
          <span>{t('sidebar.skills')}</span>
          <ChevronDown size={12} strokeWidth={1.8} aria-hidden="true" />
        </button>
        {open && (
          <section ref={popoverRef} role="dialog" aria-modal="false" tabIndex={-1} className="agent-popover agent-skills-panel" aria-label={t('assistant.chooseSkill')}>
            <header className="agent-skills-heading">
              <span>{t('sidebar.skills')}</span>
              <div className="agent-skills-create" ref={createRootRef}>
                <button
                  ref={createTriggerRef}
                  type="button"
                  className="agent-skills-create-trigger"
                  aria-expanded={createOpen}
                  aria-label={t('skills.createMethod')}
                  onClick={() => setCreateOpen((value) => !value)}
                >
                  <Plus size={14} aria-hidden="true" />
                  <span>{t('assistant.skillCreate')}</span>
                  <ChevronDown size={12} aria-hidden="true" />
                </button>
                {createOpen && (
                  <div className="agent-popover agent-skills-create-menu" role="group" aria-label={t('skills.createMethod')}>
                    <button type="button" onClick={() => {
                      dismissMenu();
                      openStudio(null, null);
                    }}>
                      <Plus size={15} aria-hidden="true" />
                      {t('assistant.skillCreate')}
                    </button>
                    <button type="button" title={t('assistant.skillImportHint')} onClick={() => fileRef.current?.click()}>
                      <Upload size={15} aria-hidden="true" />
                      {t('assistant.skillUpload')}
                    </button>
                  </div>
                )}
              </div>
            </header>
            <div className="agent-skills-filters">
              <label className="agent-search">
                <Search size={14} className="shrink-0" aria-hidden="true" />
                <input
                  aria-label={t('skills.search')}
                  placeholder={t('skills.search')}
                  value={query}
                  onChange={(e) => setQuery(e.target.value)}
                />
              </label>
            </div>
            <div className="agent-skills-list">
              {store.error && (
                <p role="alert" className="agent-empty-result">
                  {t('assistant.skillLoadFailed')}
                </p>
              )}
              {filtered.map(({ skill, title, description }) => (
                <button
                  type="button"
                  key={skill.id}
                  className="agent-skill-option"
                  title={`${title}\n${description}`}
                  aria-pressed={store.activeId === skill.id}
                  onClick={() => {
                    const nextSkill = store.activeId === skill.id ? null : skill;
                    store.setActive(nextSkill ? nextSkill.id : null);
                    dismissMenu();
                    if (onSkillSelected) {
                      onSkillSelected(nextSkill);
                    } else {
                      triggerRef.current?.focus();
                    }
                  }}
                >
                  <span className="agent-skill-option-icon">
                    <AssistantSkillIcon size={16} strokeWidth={skillStrokeWidth} />
                  </span>
                  <span className="agent-skill-option-copy">
                    <span className="agent-skill-option-heading">
                      <strong>{title}</strong>
                      <code>/{skill.name}</code>
                    </span>
                    {description && <span className="agent-skill-option-description">{description}</span>}
                  </span>
                  {store.activeId === skill.id && <Check size={14} className="shrink-0" aria-hidden="true" />}
                </button>
              ))}
              {!filtered.length && <p className="agent-empty-result">{t('assistant.noSkills')}</p>}
            </div>
          </section>
        )}
      </div>

      {enableBatchImport && (
        <>
          <input
            ref={folderInputRef}
            type="file"
            multiple
            // @ts-expect-error webkitdirectory 为主流浏览器标准目录选择属性
            webkitdirectory=""
            className="hidden"
            onChange={(e) => {
              if (e.target.files?.length) onSelectFolderFiles?.(e.target.files);
              e.target.value = '';
            }}
          />
          <input
            ref={sheetInputRef}
            type="file"
            accept=".xlsx,.csv,.tsv"
            className="hidden"
            onChange={(e) => {
              if (e.target.files?.length) onSelectSheetFiles?.(e.target.files);
              e.target.value = '';
            }}
          />
        </>
      )}

      <input
        ref={fileRef}
        type="file"
        multiple
        accept=".md,.txt,.zip,text/markdown,application/zip"
        className="hidden"
        onChange={async (e) => {
          const selected = Array.from(e.target.files ?? []);
          e.target.value = '';
          if (!selected.length) return;
          try {
            const parsed = await parseLocalSkillFiles(selected);
            openStudio(parsed.files, parsed.draft);
            dismissMenu();
            if (parsed.warnings[0]) showToast(parsed.warnings[0]);
          } catch (error) {
            showToast(formatServiceError(error, t, 'assistant.skillImportFailed'));
          }
        }}
      />
      <ManualSkillStudioModal
        isOpen={studioOpen}
        onClose={() => setStudioOpen(false)}
        showToast={showToast}
        initialFiles={studioFiles}
        initialDraft={studioDraft}
        heading={t('assistant.skillCreate')}
        onSave={saveStudio}
        saveLabel={t('assistant.skillSaveUse')}
      />
    </>
  );
}
