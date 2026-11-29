import type React from 'react';
import type { AssistantSkill } from '@shared/domain/assistant/skills/types';
import type { SubjectItem } from './promptBarConstants';
import type { DeletedPillInfo } from './promptMentionDom';

export interface RichPromptInputProps {
  ariaLabel?: string;
  ariaControls?: string;
  ariaActiveDescendant?: string;
  value: string;
  onChange: (value: string) => void;
  onKeyDown?: (e: React.KeyboardEvent<HTMLDivElement>) => void;
  onFocus?: () => void;
  onBlur?: (e: React.FocusEvent<HTMLDivElement>) => void;
  onPasteFiles?: (files: File[]) => void;
  placeholder?: string;
  suggestion?: string;
  allSubjects: SubjectItem[];
  quickRefImages: string[];
  skills?: readonly Partial<AssistantSkill>[];
  onTriggerAtMenu?: (pos: number, query?: string) => void;
  onCloseAtMenu?: () => void;
  onTriggerSlashMenu?: (query: string) => void;
  onCloseSlashMenu?: () => void;
  onDeletePill?: (info: DeletedPillInfo) => void;
  enableMentionSwap?: boolean;
  onRequestSwapMention?: (pillEl: HTMLElement, currentMentionName: string) => void;
  onClickMention?: (pillEl: HTMLElement, mentionName: string, mentionId?: string) => void;
  onHoverMention?: (info: { mentionName: string; mentionId?: string } | null) => void;
  onActivateMention?: (info: { mentionName: string; mentionId?: string }) => void;
  leadingSlot?: React.ReactNode;
  dataAssistantInput?: boolean;
  variant?: 'default' | 'composer' | 'compact';
  expanded?: boolean;
  singleLine?: boolean;
  wrapAroundReferences?: boolean;
}

export interface RichPromptInputRef {
  focus: () => void;
  getSelectionStart: () => number;
  insertMention: (subject: SubjectItem) => void;
  insertSkill: (skillName: string) => void;
  removeSkillPill: () => void;
  replaceMentionAtElement: (pillEl: HTMLElement, nextSubject: SubjectItem) => void;
  insertAtSymbol: () => void;
  insertPlainText: (text: string) => void;
  setCursorToEnd: () => void;
}
