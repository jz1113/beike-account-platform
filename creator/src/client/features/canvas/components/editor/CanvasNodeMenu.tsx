import { useI18n } from '@client/shared/i18n';
import { createContext, useContext, useCallback, useEffect, useLayoutEffect, useRef, useState, type HTMLAttributes, type RefObject } from 'react';
import { createPortal } from 'react-dom';
import { AlignLeft, AudioLines, Box, ChevronRight, Film, GitCompare, Image as ImageIcon, Maximize2, Minimize2, Table2, Upload, Video } from 'lucide-react';
import { AssistantSkillIcon } from '@client/shared/icons/assistant/AssistantIcons';
import type { CanvasNode, CanvasPortType, CanvasQuickNodeType } from '../../model/types';
import './canvasRichText.css';
import './canvasDrawingEditor.css';
import type { Entry } from "./CanvasRichTextEditor";

export { CanvasRichTextEditor } from "./CanvasRichTextEditor";

export type { CanvasQuickNodeType } from '../../model/types';

export const CanvasPromptPanContext = createContext<(x: number, y: number) => void>(() => {});

const CanvasEditorExpansion = createContext({ expanded: false, toggle: () => {} });

export function CanvasEditorExpandButton() {
  const { t } = useI18n();
  const { expanded, toggle } = useContext(CanvasEditorExpansion);
  const label = t(expanded ? 'canvasNodes.drawing.collapseInput' : 'canvasNodes.drawing.expandInput');
  const Icon = expanded ? Minimize2 : Maximize2;
  return <button type="button" data-canvas-editor-expand="" aria-expanded={expanded}
    aria-label={label} title={label} onClick={toggle}
    className="ml-auto flex h-7 w-7 shrink-0 cursor-pointer items-center justify-center rounded-lg text-zinc-500 hover:bg-black/[0.06] hover:text-zinc-800 focus-visible:outline-2 focus-visible:outline-neutral-500 dark:focus-visible:outline-neutral-400 dark:text-zinc-400 dark:hover:bg-white/[0.08] dark:hover:text-white"
  ><Icon size={14} aria-hidden="true" /></button>;
}

/** Keep the editor below its node and make room at the bottom of the viewport. */
export function CanvasDrawingEditor({ anchor, panelRef, preferredWidth = 760, generationComposer, ...props }: HTMLAttributes<HTMLDivElement> & {
  anchor: RefObject<HTMLDivElement | null>;
  panelRef?: RefObject<HTMLDivElement | null>;
  preferredWidth?: number;
  generationComposer?: RefObject<HTMLDivElement | null>;
}) {
  const { t } = useI18n();
  const panCanvas = useContext(CanvasPromptPanContext);
  const internalPanel = useRef<HTMLDivElement>(null);
  const panel = panelRef ?? internalPanel;
  const [expanded, setExpanded] = useState(false);
  const wasExpanded = useRef(false);
  const [placement, setPlacement] = useState<{ center: number; top: number; width: number; maxHeight?: number }>();
  const position = useCallback(() => {
    if (expanded) return;
    const root = anchor.current;
    const viewport = root?.closest('[data-testid="canvas-viewport"]')?.getBoundingClientRect();
    const node = (root?.querySelector('[data-testid="drawing-preview"]') ?? root)?.getBoundingClientRect();
    if (!viewport?.width || !viewport.height || !node || !panel.current) {
      setPlacement(undefined);
      return;
    }
    let top = node.bottom + 14;
    const center = node.left + node.width / 2;
    const width = Math.min(preferredWidth, Math.max(1, viewport.width - 32));
    const border = panel.current.offsetHeight - panel.current.clientHeight;
    const height = panel.current.scrollHeight + border;
    const composer = generationComposer?.current;
    const roomAboveNode = Math.max(0, Math.floor(node.top - (viewport.top + 72)));
    const roomBelowNode = Math.floor(viewport.bottom - 16 - top);
    const viewportLimit = Math.max(1, viewport.height - 32);
    // Keep the prompt and submit controls visible together; extra settings can scroll.
    const maxHeight = composer
      ? Math.min(viewportLimit, Math.max(composer.offsetHeight + border, roomAboveNode + roomBelowNode))
      : viewportLimit;
    const panelHeight = composer ? Math.min(height, maxHeight) : height;
    const overflow = top + panelHeight - (viewport.bottom - 16);
    const canPanBelow = overflow > 0 && (composer || Math.ceil(overflow) <= roomAboveNode);
    const minCenter = viewport.left + 16 + width / 2;
    const maxCenter = viewport.right - 16 - width / 2;
    const boundedCenter = Math.max(minCenter, Math.min(maxCenter, center));
    if (root?.closest('[data-node-selected="true"]')) {
      const shiftX = boundedCenter - center;
      if (Math.abs(shiftX) > 0.5 || canPanBelow) panCanvas(shiftX, canPanBelow ? -Math.ceil(overflow) : 0);
    }
    if (overflow > 0 && !composer) top = Math.max(viewport.top + 16, viewport.bottom - 16 - Math.min(height, maxHeight));
    const limit = height > maxHeight ? maxHeight : undefined;
    setPlacement(previous =>
      previous?.center === boundedCenter && previous.top === top && previous.width === width && previous.maxHeight === limit
        ? previous : { center: boundedCenter, top, width, maxHeight: limit },
    );
  }, [anchor, panel, panCanvas, preferredWidth, generationComposer, expanded]);
  useLayoutEffect(position);
  useLayoutEffect(() => {
    if (expanded) return;
    const root = anchor.current;
    const observer = new ResizeObserver(position);
    for (const element of [panel.current, generationComposer?.current, root?.querySelector('[data-testid="drawing-preview"]') ?? root, root?.closest('[data-testid="canvas-viewport"]')]) {
      if (element) observer.observe(element);
    }
    const world = root?.closest('[data-native-canvas-world]');
    const transformObserver = new MutationObserver(position);
    if (world) transformObserver.observe(world, { attributes: true, attributeFilter: ['style'] });
    window.addEventListener('resize', position);
    return () => {
      observer.disconnect();
      transformObserver.disconnect();
      window.removeEventListener('resize', position);
    };
  }, [anchor, panel, generationComposer, position, expanded]);
  useLayoutEffect(() => {
    const editor = panel.current;
    const toggle = editor?.querySelector<HTMLButtonElement>('[data-canvas-editor-expand]');
    if (expanded) {
      const input = editor?.querySelector<HTMLElement>(
        'textarea[data-canvas-editor-body]:enabled, [data-canvas-editor-body] :is(textarea:enabled, [contenteditable="true"])',
      );
      (input ?? toggle)?.focus({ preventScroll: true });
    } else if (wasExpanded.current) {
      toggle?.focus({ preventScroll: true });
    }
    wasExpanded.current = expanded;
  }, [expanded, panel]);

  return createPortal(
    <CanvasEditorExpansion.Provider value={{ expanded, toggle: () => setExpanded(value => !value) }}>
      {expanded && <div data-canvas-editor-backdrop="" aria-hidden="true"
        onPointerDown={event => event.stopPropagation()}
        onMouseDown={event => event.stopPropagation()}
        onWheel={event => event.stopPropagation()}
        onClick={event => { event.stopPropagation(); setExpanded(false); }} />}
      <div {...props} data-canvas-node-editor ref={panel}
        data-canvas-editor-expanded={expanded ? '' : undefined}
        role={expanded ? 'dialog' : props.role}
        aria-modal={expanded ? true : undefined}
        aria-label={props['aria-label'] ?? (expanded ? t('canvasNodes.drawing.expandInput') : undefined)}
        onKeyDown={event => {
          props.onKeyDown?.(event);
          if (!expanded) return;
          event.stopPropagation();
          if (event.defaultPrevented || event.nativeEvent.isComposing) return;
          if (event.key === 'Escape') {
            event.preventDefault();
            setExpanded(false);
          }
          if (event.key === 'Tab' && event.currentTarget.contains(event.target as Node)) {
            const controls = Array.from(event.currentTarget.querySelectorAll<HTMLElement>(
              'button, input, textarea, select, a[href], [contenteditable="true"], [tabindex]',
            )).filter(control => control.tabIndex >= 0 && !control.matches(':disabled') && control.checkVisibility({ visibilityProperty: true }));
            const edge = event.shiftKey ? controls[0] : controls.at(-1);
            if (event.target === edge) {
              event.preventDefault();
              (event.shiftKey ? controls.at(-1) : controls[0])?.focus();
            }
          }
        }}
        onWheel={event => {
          props.onWheel?.(event);
          if (expanded) event.stopPropagation();
        }}
        style={expanded ? undefined : {
          position: 'fixed', zIndex: 45, visibility: placement ? 'visible' : 'hidden',
          width: placement?.width ?? preferredWidth,
          left: placement && placement.center - placement.width / 2,
          top: placement?.top,
          maxHeight: placement?.maxHeight,
          overflowY: placement?.maxHeight === undefined ? undefined : 'auto',
          overscrollBehavior: placement?.maxHeight === undefined ? undefined : 'contain',
        }}
      />
    </CanvasEditorExpansion.Provider>,
    document.body,
  );
}

const visual = ['image', 'any'] as const;
const context = ['prompt', 'image', 'video', 'audio', 'any'] as const;
const upload: Entry = { id: 'input-image', type: 'file', label: 'canvas.nodeMenu.upload.label', Icon: Upload, description: 'canvas.nodeMenu.upload.description' };
const textEntry: Entry = { id: 'text-node', type: 'prompt', label: 'canvas.nodeMenu.text.label', Icon: AlignLeft, description: 'canvas.nodeMenu.text.description', accepts: context };
const storyboardEntry: Entry = { id: 'storyboard-node', type: 'storyboard-node', label: 'canvasNodes.titles.storyboardTable', Icon: Film, description: 'canvas.nodeMenu.storyboard.description' };
const tableEditorEntry: Entry = { id: 'table-editor-node', type: 'table-editor-node', label: 'canvas.nodeMenu.table.label', Icon: Table2, description: 'canvas.nodeMenu.table.description', accepts: context };
const imageGenEntry: Entry = { id: 'gen-image', type: 'image-generation', label: 'settings.nav.image', Icon: ImageIcon, description: 'canvas.nodeMenu.image.description', accepts: context };
const videoGenEntry: Entry = { id: 'gen-video', type: 'video-generation', label: 'assets.video', Icon: Video, description: 'canvas.nodeMenu.video.description', accepts: context };
const threeDEntry: Entry = { id: 'gen-3d', type: 'gen-3d', label: 'canvas.nodeMenu.threeD.label', Icon: Box, description: 'canvas.nodeMenu.threeD.description', accepts: context };
const audioEntry: Entry = { id: 'gen-music', type: 'audio', label: 'assets.audio', Icon: AudioLines, description: 'canvas.nodeMenu.audio.description', accepts: context };
const coverPromptEntry: Entry = { id: 'cover-prompt-writer', type: 'cover-prompt-writer', label: 'canvas.nodeMenu.cover.label', Icon: AssistantSkillIcon, description: 'canvas.nodeMenu.cover.description', accepts: ['prompt', ...visual] };
const compareEntry: Entry = { id: 'image-compare', type: 'compare', label: 'canvas.nodeMenu.compare.label', Icon: GitCompare, description: 'canvas.nodeMenu.compare.description', accepts: visual };

const textConnectionEntries: Entry[] = [
  textEntry,
  coverPromptEntry,
  tableEditorEntry,
  imageGenEntry,
  videoGenEntry,
  threeDEntry,
  audioEntry,
];
const imageConnectionEntries: Entry[] = [
  textEntry,
  coverPromptEntry,
  imageGenEntry,
  videoGenEntry,
  audioEntry,
  compareEntry,
];
const legacyOptimizerConnectionEntries: Entry[] = [videoGenEntry, imageGenEntry, textEntry, audioEntry];
const tableConnectionEntries: Entry[] = [textEntry, coverPromptEntry, imageGenEntry, videoGenEntry];
const common: Entry[] = [upload, textEntry, coverPromptEntry, storyboardEntry, imageGenEntry, videoGenEntry, threeDEntry, audioEntry, compareEntry];

function resolveMenuEntries(sourcePortType?: CanvasPortType, sourceNode?: CanvasNode): Entry[] {
  if (!sourcePortType) return common;
  if (sourceNode?.studioSubType === 'video-prompt-optimizer') return legacyOptimizerConnectionEntries;
  if (sourceNode?.studioSubType === 'table-editor-node') return tableConnectionEntries;
  if (sourcePortType === 'prompt' || sourceNode?.type === 'prompt' || sourceNode?.type === 'note') {
    return textConnectionEntries;
  }
  return imageConnectionEntries;
}

interface CanvasNodeMenuProps {
  x: number;
  y: number;
  onSelect: (type: CanvasQuickNodeType) => void;
  onClose: () => void;
  sourcePortType?: CanvasPortType;
  sourceNodeTitle?: string;
  sourceNode?: CanvasNode;
  direction?: 'output' | 'input';
}

export function CanvasNodeMenu({ x, y, onSelect, onClose, sourcePortType, sourceNode }: CanvasNodeMenuProps) {
  const { t } = useI18n();
  const menu = useRef<HTMLDivElement>(null);
  useEffect(() => {
    const previous = document.activeElement as HTMLElement | null;
    menu.current?.focus({ preventScroll: true });
    const outside = (event: PointerEvent) => {
      if (!menu.current?.contains(event.target as Node)) onClose();
    };
    document.addEventListener('pointerdown', outside);
    return () => {
      document.removeEventListener('pointerdown', outside);
      previous?.focus({ preventScroll: true });
    };
  }, [onClose]);

  const [skillPosition, setSkillPosition] = useState<{ left: number; top: number }>();
  const openSkills = (button: HTMLButtonElement) => {
    const row = button.getBoundingClientRect();
    const panel = menu.current?.getBoundingClientRect() ?? row;
    const right = panel.right - 8;
    setSkillPosition({
      left: right + 216 <= window.innerWidth ? right : Math.max(8, panel.left - 208),
      top: Math.max(8, Math.min(row.top, window.innerHeight - 68)),
    });
  };
  const entries = resolveMenuEntries(sourcePortType, sourceNode).filter(
    entry => entry !== coverPromptEntry || !sourcePortType || entry.accepts?.includes(sourcePortType),
  );
  const entryButton = 'group flex min-h-[46px] w-full items-center gap-3 rounded-[12px] px-2.5 py-1.5 text-left text-[13px] font-semibold text-zinc-800 transition-colors hover:bg-black/[0.05] focus-visible:bg-black/[0.05] focus-visible:outline-none dark:text-[#f4f4f5] dark:hover:bg-white/[0.08] dark:focus-visible:bg-white/[0.08] disabled:opacity-50';

  return createPortal(
    <div ref={menu} tabIndex={-1} role="dialog" aria-label={t('canvas.addNode')}
      data-command-menu={!sourcePortType ? 'true' : undefined}
      data-connection-drop-menu={sourcePortType ? 'true' : undefined}
      data-testid="canvas-context-command-menu"
      onMouseDown={event => event.stopPropagation()}
      onDoubleClick={event => event.stopPropagation()}
      onWheelCapture={event => event.stopPropagation()}
      onKeyDown={event => {
        event.stopPropagation();
        if (event.key === 'Escape') { event.preventDefault(); onClose(); }
        if (event.key === 'ArrowDown' || event.key === 'ArrowUp') {
          const buttons = Array.from(menu.current?.querySelectorAll<HTMLButtonElement>('button:not(:disabled)') || []);
          if (!buttons.length) return;
          event.preventDefault();
          const index = buttons.indexOf(document.activeElement as HTMLButtonElement);
          const next = index < 0 ? (event.key === 'ArrowDown' ? 0 : buttons.length - 1) :
            (index + (event.key === 'ArrowDown' ? 1 : -1) + buttons.length) % buttons.length;
          buttons[next]?.focus();
        }
      }}
      className="canvas-node-menu fixed z-[200] w-[232px] max-w-[calc(100vw-16px)] overflow-y-auto overscroll-contain rounded-[16px] border border-black/10 bg-white p-1.5 text-zinc-800 shadow-[0_20px_50px_rgba(0,0,0,0.45)] outline-none dark:border-white/[0.08] dark:bg-[#1b1b1e] dark:text-[#f4f4f5] dark:shadow-[0_24px_60px_rgba(0,0,0,0.72)]"
      style={{ left: Math.max(8, Math.min(x, window.innerWidth - 244)), top: Math.max(8, Math.min(y, window.innerHeight - 460)), maxHeight: 'min(560px, calc(100dvh - 16px))' }}>
      <div role="menu" aria-label={t('canvas.nodeTypes')} className="space-y-0.5">
        {entries.map(({ id, type, label, description, Icon }) => id === coverPromptEntry.id ? (
          <button key={id} role="menuitem" type="button" className={entryButton}
            aria-haspopup="menu" aria-expanded={Boolean(skillPosition)}
            onMouseEnter={event => openSkills(event.currentTarget)} onClick={event => openSkills(event.currentTarget)}>
            <span className="grid size-8 shrink-0 place-items-center"><Icon size={16} /></span>
            <span className="flex-1">{t('canvas.nodeMenu.promptSkills')}</span><ChevronRight size={14} />
          </button>
        ) : (
          <button key={id} role="menuitem" type="button" title={t(description)}
            data-testid={`canvas-context-menu-item-${type}`} className={entryButton} onMouseEnter={() => setSkillPosition(undefined)} onClick={() => onSelect(type)}>
            <span className="grid size-8 shrink-0 place-items-center rounded-[9px] bg-black/[0.05] text-zinc-700 transition-colors group-hover:bg-black/[0.08] dark:bg-white/[0.06] dark:text-zinc-200 dark:group-hover:bg-white/[0.1]"><Icon size={16} strokeWidth={1.75} /></span>
            <span className="min-w-0 flex-1">
              <span className="block truncate leading-tight">{t(label)}</span>
              <span className="mt-0.5 hidden truncate text-[11px] font-normal leading-tight text-zinc-500 group-hover:block group-focus-visible:block dark:text-zinc-400">{t(description)}</span>
            </span>
          </button>
        ))}
      </div>
      {skillPosition && (
        <div role="menu" aria-label={t('canvas.nodeMenu.promptSkills')} style={skillPosition}
          className="fixed w-[216px] rounded-[14px] border border-black/10 bg-white p-1.5 shadow-xl dark:border-white/10 dark:bg-[#202022]">
          <button role="menuitem" type="button" title={t(coverPromptEntry.description)}
            data-testid={`canvas-context-menu-item-${coverPromptEntry.type}`} className={entryButton} onClick={() => onSelect(coverPromptEntry.type)}>
            <AssistantSkillIcon size={16} />{t(coverPromptEntry.label)}
          </button>
        </div>
      )}
    </div>,
    document.body,
  );
}
