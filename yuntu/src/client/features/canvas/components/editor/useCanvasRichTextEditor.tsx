import { useI18n } from '@client/shared/i18n';
import { useCallback, useEffect, useLayoutEffect, useRef, useState } from 'react';
import { Bold, Italic, List, ListOrdered, Minus, Pilcrow } from 'lucide-react';
import type { CanvasNode } from '../../model/types';
import { asRecord } from '../../model/studioNodeValues';
import { canvasTextHtml } from './canvasTextFormatting';

/** Persist only editor formatting; never restore executable or externally loaded markup. */
function cleanTextHtml(html: string) {
  const source = new DOMParser().parseFromString(html, 'text/html');
  const output = document.createElement('div');
  const allowed = new Set(['P', 'DIV', 'BR', 'H1', 'H2', 'H3', 'STRONG', 'B', 'EM', 'I', 'UL', 'OL', 'LI', 'HR', 'SPAN', 'FONT', 'BLOCKQUOTE', 'PRE', 'CODE']);
  const copy = (node: Node, parent: HTMLElement) => {
    if (node.nodeType === Node.TEXT_NODE) { parent.append(document.createTextNode(node.textContent || '')); return; }
    if (!(node instanceof HTMLElement) || ['SCRIPT', 'STYLE', 'IFRAME', 'OBJECT'].includes(node.tagName)) return;
    const target = allowed.has(node.tagName) ? document.createElement(node.tagName === 'FONT' ? 'span' : node.tagName.toLowerCase()) : parent;
    if (target !== parent) {
      const color = node.style.color || node.getAttribute('color');
      if (color && CSS.supports('color', color)) target.style.color = color;
      if (node.style.fontWeight === 'bold' || Number(node.style.fontWeight) >= 600) target.style.fontWeight = 'bold';
      if (node.style.fontStyle === 'italic') target.style.fontStyle = 'italic';
      if (target instanceof HTMLOListElement && node instanceof HTMLOListElement && node.start !== 1) target.start = node.start;
      parent.append(target);
    }
    node.childNodes.forEach(child => copy(child, target));
  };
  source.body.childNodes.forEach(child => copy(child, output));
  return output.innerHTML;
}

export const TEXT_BG_OPTIONS = [
  { value: '', swatch: '#202022', label: 'canvasNodes.richText.defaultColor' },
  { value: '#372626', swatch: '#964243', label: 'canvasNodes.richText.darkRed' },
  { value: '#33281D', swatch: '#834915', label: 'canvasNodes.richText.brown' },
  { value: '#363323', swatch: '#8F8030', label: 'canvasNodes.richText.olive' },
  { value: '#253027', swatch: '#3D7344', label: 'canvasMedia.toolbar.green' },
  { value: '#233033', swatch: '#337282', label: 'canvasMedia.toolbar.cyan' },
  { value: '#222933', swatch: '#2B5284', label: 'canvasMedia.toolbar.blue' },
  { value: '#312434', swatch: '#763886', label: 'canvasMedia.toolbar.purple' },
] as const;

export const TEXT_PIN_OPTIONS = [
  { color: '#F0606B', label: 'canvasMedia.toolbar.red' },
  { color: '#F4A14B', label: 'canvasMedia.toolbar.orange' },
  { color: '#EDC63D', label: 'canvasMedia.toolbar.yellow' },
  { color: '#4FC978', label: 'canvasMedia.toolbar.green' },
  { color: '#4EA8FF', label: 'canvasMedia.toolbar.blue' },
  { color: '#A55CF0', label: 'canvasMedia.toolbar.purple' },
] as const;

function HeadingIcon({ level }: { level: 1 | 2 | 3 }) {
  const numPath =
    level === 1
      ? 'M19 18v-8l-2 2'
      : level === 2
        ? 'M17 12a2 2 0 1 1 4 0c0 .591 -.417 1.318 -.816 1.858l-3.184 4.143l4 0'
        : 'M19 14a2 2 0 1 0 -2 -2M17 16a2 2 0 1 0 2 -2';
  return (
    <svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
      <path d={numPath} />
      <path d="M4 6v12M12 6v12M11 18h2M3 18h2M4 12h8M3 6h2M11 6h2" />
    </svg>
  );
}

export type CanvasRichTextEditorProps = {
  node: CanvasNode; referenceStyle?: boolean; selected: boolean; busy: boolean; onChange: (patch: Partial<CanvasNode>) => void; onMessage: (message: string) => void;
};

export function useCanvasRichTextEditor({node, selected, busy, onChange, onMessage, referenceStyle = false}: {
  node: CanvasNode; referenceStyle?: boolean; selected: boolean; busy: boolean; onChange: (patch: Partial<CanvasNode>) => void; onMessage: (message: string) => void;
}) {
  const { t, locale } = useI18n();
  const editor = useRef<HTMLDivElement>(null);
  const toolbarRef = useRef<HTMLDivElement>(null);
  const range = useRef<Range | null>(null);
  const [editing, setEditing] = useState(false);
  const [fullscreen, setFullscreen] = useState(false);
  const [popover, setPopover] = useState<'bg' | 'pin' | 'format' | null>(null);
  const [active, setActive] = useState<Record<string, boolean>>({ p: true });
  const lastHtml = useRef('');
  const lastText = useRef('');
  const renderedEditor = useRef<HTMLDivElement | null>(null);
  const generated = Boolean(node.textOperationId || asRecord(node.studioRaw?.settings).aiGenerated === true);
  const locked = Boolean(node.layerLocked || busy);
  const syncActiveState = useCallback(() => {
    const root = editor.current;
    const selection = window.getSelection();
    if (!root || !selection?.rangeCount || !root.contains(selection.anchorNode)) {
      setActive({ p: true });
      return;
    }
    const anchorEl = selection.anchorNode instanceof HTMLElement ? selection.anchorNode : selection.anchorNode?.parentElement;
    const inRoot = (selector: string) => {
      const found = anchorEl?.closest(selector);
      return Boolean(found && root.contains(found));
    };
    const blockCmd = (document.queryCommandValue('formatBlock') || '').toLowerCase().replace(/[<>]/g, '');
    const isH1 = inRoot('h1') || blockCmd === 'h1';
    const isH2 = inRoot('h2') || blockCmd === 'h2';
    const isH3 = inRoot('h3') || blockCmd === 'h3';
    const list = anchorEl?.closest('ul, ol');
    const listTag = list && root.contains(list) ? list.tagName : undefined;
    const isUl = listTag === 'UL';
    const isOl = listTag === 'OL';
    setActive({
      h1: isH1,
      h2: isH2,
      h3: isH3,
      p: !isH1 && !isH2 && !isH3 && !isUl && !isOl,
      bold: inRoot('strong, b') || document.queryCommandState('bold'),
      italic: inRoot('em, i') || document.queryCommandState('italic'),
      insertUnorderedList: isUl,
      insertOrderedList: isOl,
    });
  }, []);
  const save = () => {
    if (!editor.current) return;
    const html = cleanTextHtml(editor.current.innerHTML);
    const text = editor.current.innerText.replace(/\n{3,}/g, '\n\n');
    const content = generated && text === lastText.current ? node.content : text;
    lastHtml.current = html;
    lastText.current = text;
    onChange({ textHtml: html, content });
    syncActiveState();
  };
  useLayoutEffect(() => {
    const html = node.textHtml ? cleanTextHtml(node.textHtml) : canvasTextHtml(node.content || '', generated);
    if (editor.current && (editor.current !== renderedEditor.current || html !== lastHtml.current)) {
      renderedEditor.current = editor.current;
      editor.current.innerHTML = html;
      lastHtml.current = html;
      lastText.current = editor.current.innerText.replace(/\n{3,}/g, '\n\n');
      range.current = null;
    }
  }, [node.textHtml, node.content, fullscreen, generated]);
  useEffect(() => {
    const remember = () => {
      const selection = window.getSelection();
      if (!selection?.rangeCount || !editor.current?.contains(selection.anchorNode) || !editor.current.contains(selection.focusNode)) return;
      range.current = selection.getRangeAt(0).cloneRange();
      syncActiveState();
    };
    document.addEventListener('selectionchange', remember);
    return () => document.removeEventListener('selectionchange', remember);
  }, [syncActiveState]);
  useEffect(() => {
    if (!selected || locked) {
      setEditing(false);
      setPopover(null);
    }
  }, [selected, locked]);
  useEffect(() => {
    if (!popover) return;
    const onOutside = (e: PointerEvent) => {
      if (!toolbarRef.current?.contains(e.target as Node)) setPopover(null);
    };
    document.addEventListener('pointerdown', onOutside, true);
    return () => document.removeEventListener('pointerdown', onOutside, true);
  }, [popover]);
  useEffect(() => {
    if (!selected || editing || fullscreen) return;
    const onKeyDown = (e: KeyboardEvent) => {
      if (!((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'c')) return;
      if (window.getSelection()?.toString().trim()) return;
      const target = e.target as HTMLElement | null;
      if (target && (target.tagName === 'INPUT' || target.tagName === 'TEXTAREA' || target.isContentEditable)) return;
      const text = (node.content || editor.current?.innerText || '').trim();
      if (!text) return;
      e.preventDefault();
      navigator.clipboard?.writeText(text).then(() => onMessage(t('common.copied')), () => undefined);
    };
    window.addEventListener('keydown', onKeyDown, true);
    return () => window.removeEventListener('keydown', onKeyDown, true);
  }, [selected, editing, fullscreen, node.content, onMessage, t]);
  const focusEditorAtEnd = (root: HTMLDivElement) => {
    root.focus({ preventScroll: true });
    const sel = window.getSelection();
    if (!sel) return;
    const r = document.createRange();
    r.selectNodeContents(root);
    r.collapse(false);
    sel.removeAllRanges();
    sel.addRange(r);
    range.current = r.cloneRange();
  };
  const command = (name: string, value?: string) => {
    const root = editor.current;
    if (!root || locked) return;
    setEditing(true);
    const saved = range.current?.cloneRange();
    root.contentEditable = 'true';
    root.focus({ preventScroll: true });
    const selection = window.getSelection();
    if (saved && root.contains(saved.commonAncestorContainer)) {
      selection?.removeAllRanges();
      selection?.addRange(saved);
    } else {
      focusEditorAtEnd(root);
    }
    if (name === 'insertHorizontalRule') {
      if (selection?.rangeCount) {
        const cur = selection.getRangeAt(0);
        if (root.contains(cur.startContainer)) {
          cur.collapse(false);
          selection.removeAllRanges();
          selection.addRange(cur);
        }
      }
      const inserted = document.execCommand('insertHTML', false, '<hr><p><br></p>');
      if (!inserted || !root.querySelector('hr')) {
        const hr = document.createElement('hr');
        const p = document.createElement('p');
        p.append(document.createElement('br'));
        root.append(hr, p);
        const r = document.createRange();
        r.setStart(p, 0);
        r.collapse(true);
        selection?.removeAllRanges();
        selection?.addRange(r);
      }
    } else if (name === 'formatBlock') {
      const nextTag = value || 'p';
      const listCommand = ['insertUnorderedList', 'insertOrderedList'].find(command => document.queryCommandState(command));
      if (listCommand) document.execCommand(listCommand);
      const formatted = document.execCommand('formatBlock', false, nextTag);
      const anchorNode = selection?.anchorNode;
      const anchorEl = anchorNode instanceof HTMLElement ? anchorNode : anchorNode?.parentElement;
      const inTarget = anchorEl?.closest(nextTag);
      if (!formatted && (!inTarget || !root.contains(inTarget))) {
        const block = anchorEl?.closest('p, h1, h2, h3, div');
        const nextEl = document.createElement(nextTag);
        if (block && block !== root && root.contains(block)) {
          while (block.firstChild) nextEl.append(block.firstChild);
          if (!nextEl.firstChild) nextEl.append(document.createElement('br'));
          block.replaceWith(nextEl);
        } else if (!root.textContent?.trim()) {
          nextEl.append(document.createElement('br'));
          root.replaceChildren(nextEl);
        }
        if (root.contains(nextEl)) {
          const r = document.createRange();
          r.selectNodeContents(nextEl);
          r.collapse(false);
          selection?.removeAllRanges();
          selection?.addRange(r);
        }
      }
    } else if (name === 'insertUnorderedList' || name === 'insertOrderedList') {
      if (!document.queryCommandState(name)) {
        if (!document.queryCommandState('insertUnorderedList') && !document.queryCommandState('insertOrderedList')) {
          document.execCommand('formatBlock', false, 'div');
        }
        document.execCommand(name);
      }
    } else {
      document.execCommand(name, false, value);
    }
    save();
    if (selection?.rangeCount) range.current = selection.getRangeAt(0).cloneRange();
  };
  const formatActions = [
    { label: t('canvasNodes.richText.paragraph'), icon: <Pilcrow size={18} />, command: 'formatBlock', value: 'p' },
    { label: t('canvasNodes.richText.headingOne'), icon: <HeadingIcon level={1} />, command: 'formatBlock', value: 'h1' },
    { label: t('canvasNodes.richText.headingTwo'), icon: <HeadingIcon level={2} />, command: 'formatBlock', value: 'h2' },
    { label: t('canvasNodes.richText.headingThree'), icon: <HeadingIcon level={3} />, command: 'formatBlock', value: 'h3' },
    { label: t('canvasNodes.richText.numberedList'), icon: <ListOrdered size={18} />, command: 'insertOrderedList' },
    { label: t('canvasNodes.richText.bulletList'), icon: <List size={18} />, command: 'insertUnorderedList' },
  ];
  const inlineActions = [
    { label: t('canvasNodes.richText.bold'), icon: <Bold size={18} />, command: 'bold' },
    { label: t('canvasNodes.richText.italic'), icon: <Italic size={18} />, command: 'italic' },
    { label: t('canvasNodes.richText.rule'), icon: <Minus size={18} />, command: 'insertHorizontalRule' },
  ];
  const activeBgSwatch = TEXT_BG_OPTIONS.find(opt => opt.value === (node.textBackground || ''))?.swatch || node.textBackground || '#ffffff';
  const showFormatTools = !referenceStyle || editing || fullscreen;
  const activePins = node.colorPins || [];
  const activePinNames = activePins.map(color => {
    const pin = TEXT_PIN_OPTIONS.find(p => p.color.toLowerCase() === color.toLowerCase());
    return pin ? t(pin.label) : color;
  });
  const pinTooltip = activePinNames.length > 0
    ? t('canvasNodes.richText.activeTags', { colors: new Intl.ListFormat(locale).format(activePinNames) })
    : t('canvasNodes.richText.addTag');
  const hasRichStructure = Boolean(node.textHtml && /<(hr|ul|ol|h1|h2|h3)\b/i.test(node.textHtml));
  const btnClass = (isActive = false, showLabel = false) =>
    `text-node-rich-toolbar-btn h-10 ${showLabel ? 'gap-1.5 px-2.5' : 'w-10 p-2'} inline-flex shrink-0 items-center justify-center rounded-full text-xs cursor-pointer disabled:opacity-40 disabled:pointer-events-none ${
      isActive ? 'text-node-rich-toolbar-btn--active' : ''
    }`;
  const groupClass = 'flex items-center gap-[2px]';
  const dividerEl = <span data-toolbar-divider="" className="w-px h-[18px] mx-1 shrink-0 self-center bg-black/10 dark:bg-white/10" />;
  const handleCopyAll = () => {
    const text = (node.content || editor.current?.innerText || '').trim();
    navigator.clipboard.writeText(text).then(
      () => onMessage(t('common.copied')),
      () => onMessage(t('assistant.copyFailed')),
    );
  };

  return {
    toolbarRef, t, fullscreen, referenceStyle, groupClass, popover, locked,
    setPopover, btnClass, node, activeBgSwatch, onChange, command, showFormatTools,
    dividerEl, formatActions, active, inlineActions, pinTooltip, activePins, handleCopyAll,
    setFullscreen, setEditing, editor, focusEditorAtEnd, selected, syncActiveState, hasRichStructure,
    editing, save,
  };
}
