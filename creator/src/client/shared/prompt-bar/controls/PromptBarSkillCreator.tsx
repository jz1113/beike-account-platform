import { creationSkillFlow, skillActivationPrompt, stripSkillStrongDirectives } from '@client/shared/skills/model/creationSkillFlows';
import { useState, type RefObject } from 'react';
import { createPortal } from 'react-dom';
import { usePromptBarBindings } from '@client/shared/prompt-bar/PromptBarProvider';
import { useToast } from '@client/shared/hooks/useToast';
import { useI18n } from '@client/shared/i18n';
import type { RichPromptInputRef } from '@client/shared/prompt-bar/RichPromptInput';
import { AgentCreateSkillBar } from '@client/shared/skills/components/AgentCreateSkillBar';
import { ManualSkillStudioModal } from '@client/shared/skills/components/ManualSkillStudioModal';
import { buildSkillFromStudio, type SkillStudioPayload } from '@client/shared/skills/model/buildSkillFromStudio';
import type { SkillFileNode } from '@client/shared/skills/model/skillFileTree';
import { parseLocalSkillFiles } from '@client/shared/skills/model/skillPackageParser';
import type { GeneratedSkillResult } from '@client/shared/skills/model/agentSkillGenerator';
import type { SkillDraftData } from '@client/shared/skills/model/skillTypes';

export function usePromptBarSkillCreator(richInputRef: RefObject<RichPromptInputRef | null>) {
  const promptBar = usePromptBarBindings();
  const { t } = useI18n();
  const { message, show } = useToast();
  const addAssistantSkill = promptBar.useSelection((state) => state.addAssistantSkill);
  const setActiveAssistantSkillId = promptBar.useSelection((state) => state.setActiveAssistantSkillId);
  const [agentOpen, setAgentOpen] = useState(false);
  const [studioOpen, setStudioOpen] = useState(false);
  const [studioFiles, setStudioFiles] = useState<SkillFileNode[] | null>(null);
  const [studioDraft, setStudioDraft] = useState<Partial<SkillDraftData> | null>(null);

  const openStudio = (files: SkillFileNode[] | null, draft: Partial<SkillDraftData> | null) => {
    setStudioFiles(files);
    setStudioDraft(draft);
    setStudioOpen(true);
  };

  return {
    toastMessage: message,
    overlayOpen: agentOpen || studioOpen,
    openAgentCreate: () => setAgentOpen(true),
    openManualCreate: () => openStudio(null, null),
    useSkill: (skill: { id: string; title: string }, initialPromptOverride?: string, referenceImages?: readonly string[]) => {
      const store = promptBar.readState();
      store.setQuickGenMode('agent');
      setActiveAssistantSkillId(skill.id);
      if (referenceImages !== undefined) {
        store.invalidatePromptAttachments();
        store.setQuickRefImages([...referenceImages]);
      }
      if (initialPromptOverride !== undefined || creationSkillFlow(skill.id)) {
        store.setQuickPrompt(skillActivationPrompt(skill.title, store.quickPrompt || '', initialPromptOverride));
        richInputRef.current?.focus();
      } else if (richInputRef.current) {
        const prev = store.quickPrompt || '';
        const cleaned = stripSkillStrongDirectives(prev);
        if (cleaned !== prev.trim()) store.setQuickPrompt(cleaned);
        richInputRef.current.insertSkill(skill.title);
      } else {
        const current = store.quickPrompt || '';
        const token = `#[skill:${skill.title}]`;
        if (!current.includes(token)) {
          const stripped = current.replace(/#\[skill:[^\]]+\]\s*/gi, '').trim();
          store.setQuickPrompt(stripped ? `${token} ${stripped}` : `${token} `);
        }
      }
    },
    uploadFiles: async (files: File[]) => {
      try {
        const parsed = await parseLocalSkillFiles(files);
        openStudio(parsed.files, parsed.draft);
        show(parsed.warnings[0] || '已提取技能元数据并载入工作室');
      } catch (error) {
        show(error instanceof Error ? error.message : '技能文件解析失败');
      }
    },
    agentOpen,
    closeAgent: () => setAgentOpen(false),
    onAgentGenerated: (result: GeneratedSkillResult) => openStudio(result.files, result.draft),
    studioOpen,
    closeStudio: () => setStudioOpen(false),
    studioFiles,
    studioDraft,
    show,
    saveSkill: async (payload: SkillStudioPayload) => {
      const skill = buildSkillFromStudio(payload);
      await addAssistantSkill(skill);
      promptBar.readState().setQuickGenMode('agent');
      setActiveAssistantSkillId(skill.id);
      richInputRef.current?.insertSkill(skill.displayName || skill.name);
      show(t('skills.studio.activated', { name: payload.title }));
    },
  };
}

export function PromptBarSkillCreatorHost({
  creator,
}: {
  creator: ReturnType<typeof usePromptBarSkillCreator>;
}) {
  const { t } = useI18n();
  return (
    <>
      {creator.agentOpen && createPortal(
        <div
          className="fixed inset-0 z-[120] flex items-start justify-center bg-black/40 px-4 pt-[18vh]"
          onClick={creator.closeAgent}
        >
          <div className="w-full max-w-3xl" onClick={(event) => event.stopPropagation()}>
            <AgentCreateSkillBar
              isOpen
              onClose={creator.closeAgent}
              onGenerated={creator.onAgentGenerated}
              showToast={creator.show}
            />
          </div>
        </div>,
        document.body,
      )}
      <ManualSkillStudioModal
        isOpen={creator.studioOpen}
        onClose={creator.closeStudio}
        showToast={creator.show}
        initialFiles={creator.studioFiles}
        initialDraft={creator.studioDraft}
        onSave={creator.saveSkill}
        saveLabel={t('assistant.skillSaveUse')}
      />
      {creator.toastMessage && createPortal(
        <div className="pointer-events-none fixed bottom-6 left-1/2 z-[140] -translate-x-1/2 rounded-2xl bg-slate-900 px-4 py-2.5 text-xs font-medium text-white shadow-xl dark:bg-white dark:text-slate-950">
          {creator.toastMessage}
        </div>,
        document.body,
      )}
    </>
  );
}
