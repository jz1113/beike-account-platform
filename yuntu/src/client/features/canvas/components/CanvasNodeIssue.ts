import { createContext, useContext, useEffect } from 'react';
import type { ServiceMessage } from '@client/shared/i18n/serviceError';

export type CanvasNodeIssue = ServiceMessage | string;

/** Transient validation and request errors share the card's persisted error surface. */
export const CanvasNodeIssueContext = createContext<((message?: CanvasNodeIssue) => void) | null>(null);

export function useCanvasNodeIssue(message?: CanvasNodeIssue) {
  const report = useContext(CanvasNodeIssueContext);
  useEffect(() => {
    if (!report || !message) return;
    report(message);
    return () => report();
  }, [report, message]);
}
