import { useId, useMemo, useState } from 'react';
import { useI18n } from '@client/shared/i18n';
import { formatServiceError } from '@client/shared/i18n/serviceError';
import { assistantSkillDescription, assistantSkillTitle, skillAuthorLabel, skillCategoryLabel } from '../model/skillTypes';
import { createPortal } from 'react-dom';
import { ArrowUpRight, Copy, Download, Ellipsis, FileText, FolderOpen, MessageCircle, PenTool, Trash2, X, Zap } from 'lucide-react';
import { AssistantSkillCardIcon } from '@client/shared/icons/assistant/AssistantIcons';
import { useModalDialog } from '@client/shared/hooks/useModalDialog';
import MarkdownBody from '@client/shared/ui/markdown/MarkdownBody';
import { toolDisplayName } from '@shared/domain/assistant/tools/resultPresentation';
import type { AssistantSkill } from '@shared/domain/assistant/skills/types';
import { exportSkillPackage, skillPackageFiles, skillFilePreview, skillSourceLocation } from '../model/buildSkillFromStudio';
import { SkillPackageReader } from './SkillPackageReader';

export interface CodexSkillDetailModalProps {
  skill: AssistantSkill | null;
  isActive: boolean;
  onClose: () => void;
  onToggleActive: (skill: AssistantSkill) => void;
  onTryNow: (skill: AssistantSkill) => void;
  onEdit?: (skill: AssistantSkill) => void;
  onDelete?: (skill: AssistantSkill) => Promise<void> | void;
  showToast?: (message: string) => void;
  usePortal?: boolean;
}

function SkillDetail({ skill, isActive, onClose, onToggleActive, onTryNow, onEdit, onDelete, showToast, usePortal = true }: CodexSkillDetailModalProps & { skill: AssistantSkill }) {
  const { t } = useI18n();
  const dialogRef = useModalDialog(true, onClose);
  const uid = useId();
  const [tab, setTab] = useState<'guide' | 'files' | 'capabilities'>('guide');
  const [exporting, setExporting] = useState(false);
  const [deleting, setDeleting] = useState(false);
  const files = useMemo(() => skillPackageFiles(skill), [skill]);
  const title = assistantSkillTitle(skill, t);
  const location = skill.isBuiltin ? skillSourceLocation(skill) : t('skills.studio.runtime.workspace');
  const author = skill.author ? skillAuthorLabel(skill.author, skill.isBuiltin, t)
    : t(skill.isBuiltin ? 'skills.studio.runtime.official' : 'skills.studio.library.customAuthor');
  const availableTools = skill.runtimeTools ?? skill.tools;
  const copyText = async (text: string): Promise<boolean> => {
    try {
      await navigator.clipboard.writeText(text);
      showToast?.(t('assistant.messageUi.copied'));
      return true;
    } catch {
      showToast?.(t('skills.detail.copyFailed'));
      return false;
    }
  };
  const exportPackage = async () => {
    setExporting(true);
    try {
      await exportSkillPackage(skill);
      showToast?.(t('skills.studio.runtime.downloaded'));
    } catch (error) {
      showToast?.(formatServiceError(error, t, 'skills.studio.runtime.exportFailed'));
    } finally {
      setExporting(false);
    }
  };
  const tabs = [
    { key: 'guide', label: t('skills.studio.runtime.guide'), icon: FileText },
    { key: 'files', label: t('skills.studio.runtime.files', { count: files.length }), icon: FolderOpen },
    { key: 'capabilities', label: t('skills.studio.runtime.capabilities'), icon: Zap },
  ] as const;
  return (
    <div
      className={`${usePortal ? 'fixed inset-0 z-[130]' : 'absolute inset-0 z-20'} flex items-center justify-center bg-slate-950/25 p-3 backdrop-blur-[3px] dark:bg-black/60 sm:p-6`}
      onMouseDown={(event) => {
        if (event.target === event.currentTarget) onClose();
      }}
    >
      <div
        ref={dialogRef}
        tabIndex={-1}
        role="dialog"
        aria-modal="true"
        aria-label={t('skills.studio.runtime.dialog', { name: title })}
        aria-describedby={`${uid}-description`}
        className={`flex h-[min(740px,calc(100dvh-2rem))] w-full ${tab === 'files' ? 'max-w-[900px]' : 'max-w-[640px]'} flex-col overflow-hidden rounded-[24px] border border-slate-200/80 bg-white text-slate-900 shadow-[0_28px_100px_-24px_rgba(15,23,42,0.35)] outline-none dark:border-white/10 dark:bg-[#1b1d20] dark:text-slate-100`}
      >
        <header className="shrink-0 px-5 pt-5 sm:px-6 sm:pt-6">
          <div className="flex items-start justify-between gap-4">
            <AssistantSkillCardIcon skill={skill} size="md" />
            <div className="flex shrink-0 items-center gap-1.5">
              <button
                type="button"
                role="switch"
                aria-checked={isActive}
                aria-label={t('skills.studio.runtime.picker', { name: title })}
                aria-describedby={`${uid}-selection-help`}
                onClick={() => onToggleActive(skill)}
                title={t('skills.studio.runtime.selectHint')}
                className="flex h-8 items-center gap-2 rounded-lg px-1 text-[11px] text-slate-500 focus-visible:outline-2 focus-visible:outline-blue-500 dark:text-slate-400"
              >
                <span>{t('skills.studio.runtime.select')}</span>
                <span
                  aria-hidden="true"
                  className={`flex h-5 w-8 items-center rounded-full p-0.5 transition-colors ${isActive ? 'bg-blue-500' : 'bg-slate-300 dark:bg-slate-600'}`}
                >
                  <span
                    className={`h-4 w-4 rounded-full bg-white shadow-sm transition-transform motion-reduce:transition-none ${isActive ? 'translate-x-3' : 'translate-x-0'}`}
                  />
                </span>
              </button>
              <details
                className="relative"
                onBlur={(event) => {
                  if (!event.currentTarget.contains(event.relatedTarget as Node | null)) {
                    event.currentTarget.open = false;
                  }
                }}
              >
                <summary
                  aria-label={t('skills.studio.runtime.more')}
                  title={t('common.moreActions')}
                  className="flex h-8 w-8 cursor-pointer list-none items-center justify-center rounded-lg text-slate-400 hover:bg-slate-100 focus-visible:outline-2 focus-visible:outline-blue-500 dark:hover:bg-white/10 [&::-webkit-details-marker]:hidden"
                >
                  <Ellipsis size={17} />
                </summary>
                <div
                  className="absolute right-0 top-10 z-10 w-44 rounded-xl border border-slate-200 bg-white p-1.5 shadow-lg dark:border-white/10 dark:bg-[#27292d]"
                  onClick={(event) => {
                    const menu = event.currentTarget.closest('details');
                    if (menu) {
                      menu.open = false;
                      menu.querySelector('summary')?.focus();
                    }
                  }}
                >
                  <button
                    type="button"
                    onClick={() => void copyText(files[0].content)}
                    className="flex w-full items-center gap-2 rounded-lg px-3 py-2 text-left text-xs hover:bg-slate-100 dark:hover:bg-white/5"
                  >
                    <Copy size={13} />
                    {t('skills.studio.runtime.copyMain')}
                  </button>
                  <button
                    type="button"
                    onClick={() => void copyText(skill.id)}
                    className="flex w-full items-center gap-2 rounded-lg px-3 py-2 text-left text-xs hover:bg-slate-100 dark:hover:bg-white/5"
                  >
                    <Copy size={13} />
                    {t('skills.studio.runtime.copyId')}
                  </button>
                  {!skill.isBuiltin && skill.source?.kind !== 'platform' && onEdit && (
                    <button
                      type="button"
                      onClick={() => onEdit(skill)}
                      className="flex w-full items-center gap-2 rounded-lg px-3 py-2 text-left text-xs hover:bg-slate-100 dark:hover:bg-white/5"
                    >
                      <PenTool size={13} />
                      {t('skills.cards.edit')}
                    </button>
                  )}
                </div>
              </details>
              <button
                type="button"
                onClick={onClose}
                aria-label={t('skills.detail.close')}
                className="rounded-full p-2 text-slate-400 hover:bg-slate-100 hover:text-slate-700 dark:hover:bg-white/10 dark:hover:text-white"
              >
                <X size={17} />
              </button>
            </div>
          </div>
          <h2 className="mt-4 text-xl font-semibold tracking-tight">
            {title}
            <span className="ml-2 text-base font-normal text-slate-400">{t('sidebar.skills')}</span>
          </h2>
          <p id={`${uid}-description`} className="mt-1.5 text-sm leading-6 text-slate-500 dark:text-slate-400">
            {assistantSkillDescription(skill, t)}
          </p>
          {skill.source && (
            <p className="mt-2 text-xs leading-6 text-slate-500 dark:text-slate-400">
              {skill.source.kind === 'platform' ? (
                <span>平台统一主控 · {author}</span>
              ) : (
                <a className="underline focus-visible:outline-2" href={skill.source.url} target="_blank" rel="noreferrer">
                  {t(`skills.detail.${skill.source.kind}`)} · {author}
                </a>
              )}
              {' · '}
              {skill.source.revision}
              <br />
              {skill.source.license}
            </p>
          )}
          <p id={`${uid}-selection-help`} className="sr-only">
            {t('skills.studio.runtime.selectHint')}
          </p>
          <nav aria-label={t('skills.studio.runtime.details')} className="mt-5 flex gap-5" role="tablist">
            {tabs.map(({ key, label, icon: Icon }) => (
              <button
                type="button"
                key={key}
                id={`${uid}-tab-${key}`}
                role="tab"
                aria-selected={tab === key}
                aria-controls={`${uid}-content`}
                tabIndex={tab === key ? 0 : -1}
                onClick={() => setTab(key)}
                onKeyDown={(event) => {
                  if (event.nativeEvent.isComposing || !['ArrowLeft', 'ArrowRight', 'Home', 'End'].includes(event.key)) return;
                  event.preventDefault();
                  const i = tabs.findIndex((item) => item.key === key);
                  const next =
                    event.key === 'Home'
                      ? tabs[0]
                      : event.key === 'End'
                        ? tabs[2]
                        : tabs[(i + (event.key === 'ArrowRight' ? 1 : 2)) % 3];
                  setTab(next.key);
                  document.getElementById(`${uid}-tab-${next.key}`)?.focus();
                }}
                className={`relative flex items-center gap-1.5 pb-3 text-xs focus-visible:outline-2 focus-visible:outline-blue-500 ${tab === key ? 'font-semibold text-slate-900 after:absolute after:inset-x-0 after:bottom-0 after:h-0.5 after:rounded-full after:bg-slate-900 dark:text-white dark:after:bg-white' : 'text-slate-400 hover:text-slate-700 dark:hover:text-slate-200'}`}
              >
                <Icon size={13} />
                {label}
              </button>
            ))}
          </nav>
        </header>
        <div
          id={`${uid}-content`}
          role="tabpanel"
          aria-labelledby={`${uid}-tab-${tab}`}
          tabIndex={0}
          className="mx-4 flex min-h-0 flex-1 flex-col overflow-hidden rounded-2xl border border-slate-200/70 bg-slate-50/50 outline-offset-2 focus-visible:outline-2 focus-visible:outline-blue-500 sm:mx-6 dark:border-white/[0.07] dark:bg-white/[0.025]"
        >
          {tab === 'guide' && (
            <div className="min-h-0 flex-1 overflow-y-auto overscroll-contain p-4 sm:p-5">
              <MarkdownBody content={skill.usageGuide || skillFilePreview(files[0]).body} className="text-[13px] leading-7" />
              <button
                type="button"
                onClick={() => setTab('files')}
                className="mt-6 flex items-center gap-2 rounded-xl border border-slate-200 px-4 py-3 text-xs text-slate-500 hover:bg-white dark:border-white/10 dark:text-slate-400 dark:hover:bg-white/5"
              >
                <FolderOpen size={14} />
                {t(skill.source?.kind === 'official' ? 'skills.studio.runtime.openOfficial' : 'skills.studio.runtime.openFiles')}
                <ArrowUpRight size={13} />
              </button>
            </div>
          )}
          {tab === 'files' && <SkillPackageReader files={files} onCopy={copyText} />}
          {tab === 'capabilities' && (
            <div className="min-h-0 flex-1 space-y-6 overflow-y-auto overscroll-contain p-5 text-[13px] sm:p-8">
              <section>
                <h3 className="mb-2 font-semibold">{t('skills.studio.runtime.info')}</h3>
                <p className="text-slate-500 dark:text-slate-400">
                  {[
                    author,
                    skill.version ? `v${skill.version}` : '',
                    skill.category ? skillCategoryLabel(skill.category, t) : '',
                    t('skills.studio.runtime.fileCount', { count: files.length }),
                  ]
                    .filter(Boolean)
                    .join(' · ')}
                </p>
              </section>
              <section>
                <h3 className="mb-2 font-semibold">{t('skills.studio.runtime.use')}</h3>
                <p className="text-slate-500 dark:text-slate-400">
                  {t('skills.studio.runtime.help')}
                </p>
              </section>
              {skill.requires?.length ? (
                <section>
                  <h3 className="mb-2 font-semibold">{t('skills.studio.runtime.required')}</h3>
                  <div className="flex flex-wrap gap-2">
                    {skill.requires.map((input) => (
                      <span key={input} className="rounded-lg bg-slate-100 px-3 py-1.5 text-xs text-slate-500 dark:bg-white/5 dark:text-slate-400">
                        {t(`skills.studio.runtime.input.${input}`)}
                      </span>
                    ))}
                  </div>
                </section>
              ) : null}
              <section>
                <h3 className="mb-2 font-semibold">{t('skills.studio.runtime.tools')}</h3>
                {availableTools?.length ? (
                  <div className="flex flex-wrap gap-2">
                    {availableTools.map((tool) => (
                      <span
                        key={tool}
                        title={tool}
                        className="rounded-lg border border-slate-200 px-3 py-1.5 text-xs text-slate-500 dark:border-white/10 dark:text-slate-400"
                      >
                        {toolDisplayName(tool)}
                      </span>
                    ))}
                  </div>
                ) : (
                  <p className="text-slate-500 dark:text-slate-400">
                    {t(skill.runtimeTools ? 'skills.studio.runtime.noExtraTools' : 'skills.studio.runtime.inheritTools')}
                  </p>
                )}
                <p className="mt-3 text-xs leading-6 text-slate-400">
                  {t('skills.studio.runtime.referencesNote')}
                </p>
              </section>
              <section>
                <h3 className="mb-2 font-semibold">{t('skills.studio.runtime.location')}</h3>
                <div className="flex items-center gap-2 rounded-xl bg-slate-50 p-3 dark:bg-black/15">
                  <code className="min-w-0 flex-1 break-all text-xs text-slate-500 dark:text-slate-400">{location}</code>
                  <button
                    type="button"
                    onClick={() => void copyText(location)}
                    aria-label={t('skills.studio.runtime.copyLocation')}
                    className="shrink-0 rounded-md p-1.5 text-slate-400 hover:bg-slate-200/50 dark:hover:bg-white/10"
                  >
                    <Copy size={14} />
                  </button>
                </div>
                <p className="mt-2 text-xs leading-6 text-slate-400">{t('skills.studio.runtime.exportHelp')}</p>
              </section>
              <section className="flex flex-wrap gap-3">
                <button type="button" onClick={() => void copyText(skill.id)} className="text-xs text-slate-500 hover:underline">
                  {t('skills.studio.runtime.copyId')}
                </button>
                <button type="button" onClick={() => void copyText(files[0].content)} className="text-xs text-slate-500 hover:underline">
                  {t('skills.studio.runtime.copyMain')}
                </button>
                {!skill.isBuiltin && skill.source?.kind !== 'platform' && onEdit && (
                  <button type="button" onClick={() => onEdit(skill)} className="flex items-center gap-1 text-xs text-slate-500 hover:underline">
                    <PenTool size={12} />
                    {t('skills.cards.edit')}
                  </button>
                )}
                {!skill.isBuiltin && skill.source?.kind !== 'platform' && onDelete && (
                  <button
                    type="button"
                    disabled={deleting}
                    onClick={async () => {
                      setDeleting(true);
                      try {
                        await onDelete(skill);
                        onClose();
                      } catch (error) {
                        showToast?.(formatServiceError(error, t, 'skills.studio.library.operationFailed'));
                      } finally {
                        setDeleting(false);
                      }
                    }}
                    className="flex items-center gap-1 text-xs text-rose-500 disabled:opacity-50"
                  >
                    <Trash2 size={12} />
                    {t(deleting ? 'skills.studio.runtime.deleting' : 'skills.studio.library.uninstall')}
                  </button>
                )}
              </section>
            </div>
          )}
        </div>
        <footer className="flex shrink-0 items-center justify-between gap-3 px-5 py-4 sm:px-6">
          <button
            type="button"
            onClick={() => void exportPackage()}
            disabled={exporting}
            className="inline-flex items-center gap-1.5 rounded-full px-2 py-2 text-xs text-slate-500 transition hover:text-slate-900 disabled:opacity-50 dark:text-slate-400 dark:hover:text-white"
          >
            <Download size={14} />
            {t(exporting ? 'skills.studio.runtime.exporting' : 'skills.studio.runtime.export')}
          </button>
          <button
            type="button"
            onClick={() => onTryNow(skill)}
            title={t('skills.studio.runtime.start')}
            className="inline-flex items-center gap-2 rounded-full bg-slate-900 px-4 py-2.5 text-xs font-medium text-white transition hover:bg-slate-700 dark:bg-white dark:text-slate-900 dark:hover:bg-slate-200"
          >
            <MessageCircle size={14} />
            {t('skills.detail.useNow')}
            <ArrowUpRight size={13} />
          </button>
        </footer>
      </div>
    </div>
  );
}

export function CodexSkillDetailModal(props: CodexSkillDetailModalProps) {
  if (!props.skill) return null;
  const content = <SkillDetail key={props.skill.id} {...props} skill={props.skill} />;
  return props.usePortal === false ? content : createPortal(content, document.body);
}
