import AssistantSessionMenu from './panels/AssistantSessionMenu';
import { useEffect, useId, useRef } from 'react';
import { ChevronDown, ChevronRight } from 'lucide-react';
import { useI18n } from '@client/shared/i18n';

interface Props {
  sessionTitle: string;
  projectId?: string;
  sessionsCount: number;
  isWorking?: boolean;
  onCreateSession: () => void;
  isCreatingDisabled?: boolean;
  isHistoryOpen: boolean;
  onToggleHistory: () => void;
  onCloseHistory: () => void;
  onCloseAssistant: () => void;
}

export default function AssistantDrawerHeader(props: Props) {
  const { t } = useI18n();
  const historyRef = useRef<HTMLDivElement>(null);
  const titleRef = useRef<HTMLButtonElement>(null);
  const historyId = useId();
  const { isHistoryOpen, onCloseHistory } = props;

  const closeHistory = () => {
    props.onCloseHistory();
    titleRef.current?.focus();
  };

  useEffect(() => {
    if (!isHistoryOpen) return;
    const outside = (e: MouseEvent) => {
      if (!historyRef.current?.contains(e.target as Node)) onCloseHistory();
    };
    document.addEventListener('mousedown', outside);
    return () => document.removeEventListener('mousedown', outside);
  }, [isHistoryOpen, onCloseHistory]);

  return (
    <header className="agent-header">
      <div
        className="agent-identity agent-history-anchor"
        ref={historyRef}
        onBlur={(e) => {
          if (e.relatedTarget && !e.currentTarget.contains(e.relatedTarget)) {
            props.onCloseHistory();
          }
        }}
        onKeyDown={(e) => {
          if (e.key === 'Escape' && props.isHistoryOpen) {
            e.stopPropagation();
            e.preventDefault();
            closeHistory();
          }
        }}
      >
        <button
          ref={titleRef}
          type="button"
          className="agent-session-button"
          onClick={props.onToggleHistory}
          aria-expanded={props.isHistoryOpen}
          aria-haspopup="dialog"
          aria-controls={props.isHistoryOpen ? historyId : undefined}
          title={t('assistant.historyCount', { count: props.sessionsCount })}
          aria-label={t('assistant.history')}
        >
          <span>{props.sessionTitle || t('assistant.newTitle')}</span>
          <ChevronDown size={13} strokeWidth={1.8} />
        </button>
        {props.isHistoryOpen && (
          <AssistantSessionMenu
            id={historyId}
            onClose={closeHistory}
            projectId={props.projectId}
            onCreateSession={props.onCreateSession}
            isCreatingDisabled={props.isCreatingDisabled}
          />
        )}
        {props.isWorking && (
          <span className="agent-status working" role="status">
            {t('assistant.working')}
          </span>
        )}
      </div>
      <button
        type="button"
        className="agent-icon-button"
        onClick={props.onCloseAssistant}
        title={t('assistant.collapseHint')}
        aria-label={t('assistant.collapse')}
      >
        <ChevronRight size={17} strokeWidth={1.8} />
      </button>
    </header>
  );
}
