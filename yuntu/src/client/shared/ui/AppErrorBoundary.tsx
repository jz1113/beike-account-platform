
import { Component, type ErrorInfo, type ReactNode } from 'react';
import { describeServiceError, type ServiceMessage } from '@client/shared/i18n/serviceError';
import ErrorNotice from './ErrorNotice';

export interface AgentDocumentPayload {
  filename: string;
  content: string;
  createdAt?: number;
}

type AgentDocumentListener = (document: AgentDocumentPayload | null) => void;
const agentDocumentListeners = new Set<AgentDocumentListener>();

export function openAgentDocument(document: AgentDocumentPayload) {
  agentDocumentListeners.forEach((listener) => listener(document));
}

export function subscribeAgentDocument(listener: AgentDocumentListener) {
  agentDocumentListeners.add(listener);
  return () => {
    agentDocumentListeners.delete(listener);
  };
}

interface Props {
  children: ReactNode;
  title?: string;
  size?: 'page' | 'inline';
  className?: string;
}

interface State {
  issue?: ServiceMessage;
}

export default class AppErrorBoundary extends Component<Props, State> {
  state: State = {};

  static getDerivedStateFromError(error: Error): State {
    return { issue: describeServiceError(error, 'serviceErrors.pageFailedReason') };
  }

  componentDidCatch(error: Error, info: ErrorInfo) {
    console.warn('[AppErrorBoundary]', error?.message, info?.componentStack);
  }

  render() {
    if (this.state.issue) {
      return <ErrorNotice
        issue={this.state.issue}
        title={this.props.title}
        fallbackTitle="serviceErrors.pageFailedTitle"
        size={this.props.size ?? 'page'}
        className={this.props.className}
      />;
    }
    return this.props.children;
  }
}
