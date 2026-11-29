export type LegalDocKey = 'terms' | 'privacy';

export type LegalSpan =
  | { type: 'text'; text: string }
  | { type: 'bold'; text: string }
  | { type: 'copy'; text: string };

export type LegalBlock =
  | { type: 'paragraph'; spans: LegalSpan[] }
  | { type: 'list'; items: LegalSpan[][] }
  | {
      type: 'table';
      id: string;
      caption: string;
      columns: [string, string, string, string];
      rows: Array<[string, string, string, string]>;
    };

export interface LegalSection {
  id: string;
  heading: string;
  blocks: LegalBlock[];
}

export interface LegalDocument {
  key: LegalDocKey;
  tabLabel: string;
  pageTitle: string;
  mainTitle: string;
  dateLabel: string;
  publishedAt: string;
  effectiveAt: string;
  welcome: string;
  leadParagraphs: LegalSpan[][];
  directoryTitle: string;
  sections: LegalSection[];
  signOff: string;
}

export const txt = (text: string): LegalSpan => ({ type: 'text', text });
export const bold = (text: string): LegalSpan => ({ type: 'bold', text });
export const copy = (text: string): LegalSpan => ({ type: 'copy', text });
export const p = (...spans: LegalSpan[]): LegalBlock => ({ type: 'paragraph', spans });
export const list = (...items: LegalSpan[][]): LegalBlock => ({ type: 'list', items });
