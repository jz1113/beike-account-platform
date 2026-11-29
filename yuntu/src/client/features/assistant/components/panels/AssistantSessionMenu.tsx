import { getAssistantMessageText } from '../message/CodexAssistantBubble';
import { assistantSessionTitle } from '../../model/assistantPresentation';
import { useModalDialog } from '@client/shared/hooks/useModalDialog';
import { useEffect, useRef, useState } from 'react';
import { Check, Loader2, Pencil, Plus, Search, Trash2, X } from 'lucide-react';
import { useShallow } from 'zustand/react/shallow';
import { useAppStore } from '@client/store';
import { useI18n } from '@client/shared/i18n';
import { describeServiceError, type ServiceMessage } from '@client/shared/i18n/serviceError';
import { canvasAssistantProjectId } from '@client/shared/workspace/canvasWorkspace';

export default function AssistantSessionMenu({
  id,
  onClose,
  projectId,
  onCreateSession,
  isCreatingDisabled,
}: {
  id: string;
  onClose: () => void;
  projectId?: string;
  onCreateSession?: () => void;
  isCreatingDisabled?: boolean;
}) {
  const { t } = useI18n();
  const { sessions, currentId, select, rename, remove } = useAppStore(
    useShallow((s) => ({
      sessions: s.assistantSessions,
      currentId: s.currentAssistantSessionId,
      select: s.switchAssistantSession,
      rename: s.renameAssistantSession,
      remove: s.deleteAssistantSession,
    })),
  );
  const [query, setQuery] = useState('');
  const [editingId, setEditingId] = useState<string | null>(null);
  const [title, setTitle] = useState('');
  const [confirmId, setConfirmId] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const [feedback, setFeedback] = useState<ServiceMessage>();
  const rootRef = useModalDialog(true, () => {
    if (editingId || confirmId) {
      setEditingId(null);
      if (!busy) setConfirmId(null);
    } else {
      onClose();
    }
  });
  const deleteGuard = useRef(false);
  const editRef = useRef<HTMLInputElement>(null);
  useEffect(() => {
    rootRef.current?.querySelector<HTMLButtonElement>('[aria-current="true"]')?.focus({ preventScroll: true });
  }, [rootRef]);
  useEffect(() => {
    if (editingId) {
      editRef.current?.focus();
      editRef.current?.select();
    }
  }, [editingId]);
  const restoreRowFocus = (sessionId: string) =>
    requestAnimationFrame(() => {
      rootRef.current?.querySelectorAll<HTMLButtonElement>('.agent-session-select').forEach((button) => {
        if (button.dataset.sessionId === sessionId) button.focus({ preventScroll: true });
      });
    });
  const saveTitle = () => {
    if (!editingId || !title.trim()) return;
    rename(editingId, title.trim());
    restoreRowFocus(editingId);
    setEditingId(null);
  };
  const deleteSession = async (sessionId: string) => {
    if (deleteGuard.current) return;
    deleteGuard.current = true;
    setBusy(true);
    setFeedback(undefined);
    try {
      const result = await remove(sessionId);
      if (result.success) setConfirmId(null);
      setFeedback(result.success ? { key: 'assistant.chatDeleted' } : describeServiceError(result.error, 'assistant.chatDeleteFailed'));
    } catch (error) {
      setFeedback(describeServiceError(error, 'assistant.chatDeleteFailed'));
    } finally {
      deleteGuard.current = false;
      setBusy(false);
    }
  };
  const available = sessions.filter(session => !canvasAssistantProjectId(session.id) || canvasAssistantProjectId(session.id) === projectId)
    .sort((a, b) => Number(Boolean(canvasAssistantProjectId(b.id))) - Number(Boolean(canvasAssistantProjectId(a.id))));
  const filtered = available.filter((s) =>
    `${assistantSessionTitle(s, t)} ${s.title} ${s.messages.map(getAssistantMessageText).join(' ')}`.toLowerCase().includes(query.trim().toLowerCase()),
  );
  return (
    <div
      ref={rootRef}
      id={id}
      role="dialog"
      aria-modal="false"
      tabIndex={-1}
      aria-label={t('assistant.history')}
      className="agent-popover agent-session-menu"
      onKeyDown={(event) => {
        if (event.key === 'Escape' && (editingId || confirmId)) {
          event.preventDefault();
          event.stopPropagation();
          const rowId = editingId || confirmId;
          setEditingId(null);
          if (!busy) setConfirmId(null);
          if (rowId) restoreRowFocus(rowId);
        }
      }}
    >
      {onCreateSession && (
        <button
          type="button"
          className="agent-session-new-btn"
          disabled={isCreatingDisabled || busy}
          title={t(isCreatingDisabled ? 'assistant.uploadingWait' : 'assistant.newChat')}
          onClick={() => onCreateSession()}
        >
          <Plus size={14} strokeWidth={2} aria-hidden="true" />
          <span>{t('assistant.newChat')}</span>
        </button>
      )}
      <div className="agent-session-menu-label">{t('assistant.history')}</div>
      {available.length > 6 && (
        <label className="agent-search agent-session-search">
          <Search size={13} />
          <input value={query} onChange={(e) => setQuery(e.target.value)} placeholder={t('assistant.searchChats')} aria-label={t('assistant.searchHistory')} />
        </label>
      )}
      <div className="agent-session-list">
        {filtered.map((session) => {
          const name = assistantSessionTitle(session, t);
          return (
            <div key={session.id} className="agent-session-row" data-current={session.id === currentId}>
              {editingId === session.id ? (
                <form
                  className="agent-session-edit"
                  onSubmit={(e) => {
                    e.preventDefault();
                    saveTitle();
                  }}
                >
                  <input
                    ref={editRef}
                    value={title}
                    onChange={(e) => setTitle(e.target.value)}
                    aria-label={t('assistant.chatName')}
                    maxLength={100}
                    onKeyDown={(e) => {
                      if (e.key === 'Enter' && (e.nativeEvent.isComposing || e.keyCode === 229)) {
                        e.preventDefault();
                      }
                    }}
                  />
                  <button type="submit" className="agent-session-action" aria-label={t('assistant.saveChatName')} disabled={!title.trim()}>
                    <Check size={14} />
                  </button>
                  <button
                    type="button"
                    className="agent-session-action"
                    aria-label={t('assistant.cancelRename')}
                    onClick={() => {
                      setEditingId(null);
                      restoreRowFocus(session.id);
                    }}
                  >
                    <X size={14} />
                  </button>
                </form>
              ) : confirmId === session.id ? (
                <div className="agent-session-confirm">
                  <span>{t(busy ? 'assistant.deleting' : 'assistant.confirmDelete')}</span>
                  <button
                    type="button"
                    disabled={busy}
                    onClick={() => {
                      setConfirmId(null);
                      restoreRowFocus(session.id);
                    }}
                  >
                    {t('common.cancel')}
                  </button>
                  <button type="button" className="agent-session-delete" disabled={busy} onClick={() => void deleteSession(session.id)}>
                    {busy ? <Loader2 size={13} className="animate-spin" /> : t('common.delete')}
                  </button>
                </div>
              ) : (
                <>
                  <button
                    type="button"
                    className="agent-session-select"
                    data-session-id={session.id}
                    aria-current={session.id === currentId ? 'true' : undefined}
                    disabled={busy}
                    title={projectId && !canvasAssistantProjectId(session.id) ? t('assistant.oldChat', { name }) : name}
                    onClick={() => {
                      if (session.id !== currentId) select(session.id);
                      onClose();
                    }}
                  >
                    {name}
                  </button>
                  <button
                    type="button"
                    className="agent-session-action"
                    disabled={busy}
                    aria-label={t('assistant.renameChat', { name })}
                    title={t('common.rename')}
                    onClick={() => {
                      setTitle(name);
                      setEditingId(session.id);
                      setConfirmId(null);
                    }}
                  >
                    <Pencil size={13} />
                  </button>
                  <button
                    type="button"
                    className="agent-session-action agent-session-delete"
                    disabled={busy}
                    aria-label={t('assistant.deleteChat', { name })}
                    title={t('common.delete')}
                    onClick={() => {
                      setConfirmId(session.id);
                      setEditingId(null);
                    }}
                  >
                    <Trash2 size={13} />
                  </button>
                </>
              )}
            </div>
          );
        })}
        {!filtered.length && <p className="agent-session-empty">{t('assistant.noChats')}</p>}
      </div>
      {feedback && (
        <p role="status" className="agent-session-feedback">
          {t(feedback.key, feedback.params)}
        </p>
      )}
    </div>
  );
}
