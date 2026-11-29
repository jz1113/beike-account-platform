import { useState } from 'react';
import { createPortal } from 'react-dom';
import { File as FileIcon, FileAudio, FileSpreadsheet, FileText, FileTypeCorner, Layers2, Presentation, X } from 'lucide-react';
import { useModalDialog } from '@client/shared/hooks/useModalDialog';
import { useI18n } from '@client/shared/i18n';
import { agentFileLabel, readAgentAttachment, type AgentFileKind } from './agentAttachments';
import { PromptBarAddRefCard } from './media/PromptBarRefImageStack';

const agentFileAppearance = {
  sheet: { icon: FileSpreadsheet, color: 'border-emerald-200 bg-emerald-50 text-emerald-800' },
  word: { icon: FileTypeCorner, color: 'border-blue-200 bg-blue-50 text-blue-800' },
  pdf: { icon: FileText, color: 'border-rose-200 bg-rose-50 text-rose-800' },
  ppt: { icon: Presentation, color: 'border-orange-200 bg-orange-50 text-orange-800' },
  audio: { icon: FileAudio, color: 'border-violet-200 bg-violet-50 text-violet-800' },
  text: { icon: FileText, color: 'border-slate-200 bg-slate-50 text-slate-700' },
  file: { icon: FileIcon, color: 'border-slate-200 bg-slate-50 text-slate-700' },
} satisfies Record<AgentFileKind, { icon: typeof FileIcon; color: string }>;

export function PromptBarAgentDocuments({ documents, onRemove, onFocusPrompt, onAdd }: {
  documents: Array<{ url: string; index: number }>;
  onRemove: (index: number) => void;
  onFocusPrompt: () => void;
  onAdd?: () => void;
}) {
  const { t } = useI18n();
  const [showAll, setShowAll] = useState(false);
  const close = () => {
    setShowAll(false);
    if (documents.length <= 2) onFocusPrompt();
  };
  const dialogRef = useModalDialog(showAll, close);
  const files = documents.map(({ url, index }) => {
    const attachment = readAgentAttachment(url);
    return { url, index, kind: attachment?.kind ?? 'file', name: attachment?.name || t('promptBar.attachment') };
  });

  return (
    <div className="prompt-ref-deck prompt-ref-documents" role="group" aria-label={t('promptBar.documents')}>
      <ul role="list" className="flex items-center">
        {files.slice(0, 2).map(({ url, index, kind, name }) => {
          const { icon: Icon, color } = agentFileAppearance[kind];
          return (
            <li key={url} className="prompt-ref-slot" title={name}>
              <div className="prompt-ref-tile relative">
                <div className={`flex size-full flex-col items-center justify-center gap-1 rounded-[7px] border shadow-sm ${color}`}>
                  <Icon size={21} strokeWidth={1.8} aria-hidden="true" />
                  <span className="text-[10px] leading-3 font-semibold">{agentFileLabel(kind)}</span>
                </div>
                <button type="button" aria-label={t('promptBar.removeNamedAttachment', { name })} title={t('promptBar.removeAttachment')}
                  className="prompt-ref-action prompt-ref-remove"
                  onClick={() => { onRemove(index); onFocusPrompt(); }}>
                  <X size={12} aria-hidden="true" />
                </button>
              </div>
              <span className="prompt-ref-document-name block truncate text-xs leading-4 text-slate-700 dark:text-slate-300">{name}</span>
            </li>
          );
        })}
      </ul>
      {files.length > 2 && (
        <button type="button" className="prompt-ref-action prompt-ref-gallery" aria-label={t('promptBar.viewAllDocuments')}
          title={t('promptBar.viewDocumentCount', { count: files.length })} onClick={() => setShowAll(true)}>
          <Layers2 size={13} aria-hidden="true" />
        </button>
      )}
      {onAdd && <PromptBarAddRefCard label={t('promptBar.addReference')} onUploadClick={onAdd} />}
      {showAll && createPortal(
        <div className="fixed inset-0 z-[110] flex items-center justify-center bg-black/40 p-4" onClick={close}>
          <div ref={dialogRef} tabIndex={-1} role="dialog" aria-modal="true" aria-label={t('promptBar.documents')}
            className="flex max-h-[80dvh] w-full max-w-md flex-col rounded-2xl border border-slate-200 bg-white p-4 shadow-xl dark:border-white/10 dark:bg-[#18191c]"
            onClick={event => event.stopPropagation()}>
            <div className="mb-2 flex items-center justify-between">
              <h2 className="text-sm font-semibold text-slate-900 dark:text-slate-100">{t('promptBar.documentCount', { count: files.length })}</h2>
              <button type="button" aria-label={t('promptBar.closeDocuments')} onClick={close}
                className="grid size-8 cursor-pointer place-items-center rounded-lg text-slate-600 hover:bg-slate-100 focus-visible:outline-2 focus-visible:outline-sky-500 dark:text-slate-300 dark:hover:bg-white/10">
                <X size={16} aria-hidden="true" />
              </button>
            </div>
            <ul role="list" className="min-h-0 space-y-1 overflow-y-auto">
              {files.map(({ url, index, kind, name }) => {
                const { icon: Icon, color } = agentFileAppearance[kind];
                return (
                  <li key={url} className="flex items-center gap-2 rounded-lg px-1 py-1.5">
                    <span className={`grid size-8 shrink-0 place-items-center rounded-md border ${color}`}>
                      <Icon size={16} aria-hidden="true" />
                    </span>
                    <span className="min-w-0 flex-1 text-xs [overflow-wrap:anywhere] text-slate-800 dark:text-slate-200">
                      {name}
                      <span className="block text-slate-600 dark:text-slate-400">{agentFileLabel(kind)}</span>
                    </span>
                    <button type="button" aria-label={t('promptBar.removeNamedAttachment', { name })}
                      className="grid size-8 shrink-0 cursor-pointer place-items-center rounded-lg text-slate-600 hover:bg-slate-100 focus-visible:outline-2 focus-visible:outline-sky-500 dark:text-slate-300 dark:hover:bg-white/10"
                      onClick={() => {
                        onRemove(index);
                        if (files.length === 1) onFocusPrompt();
                        else dialogRef.current?.querySelector('button')?.focus();
                      }}>
                      <X size={14} aria-hidden="true" />
                    </button>
                  </li>
                );
              })}
            </ul>
          </div>
        </div>,
        document.body,
      )}
    </div>
  );
}
