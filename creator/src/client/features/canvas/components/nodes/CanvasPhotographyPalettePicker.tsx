import { useI18n } from '@client/shared/i18n';
import { Check, Ellipsis, Plus, Star } from 'lucide-react';
import { useCallback, useLayoutEffect, useRef, useState } from 'react';
import { readCanvasPaletteLibrary, saveCanvasPaletteLibrary } from '../../application/canvasPaletteLibrary';
import { PHOTOGRAPHY_PALETTES } from '../../model/canvasPhotographyCatalog';
import type { CanvasCustomPalette, CanvasPaletteSelection } from '../../model/types';
import { CanvasPaletteEditor } from './CanvasPaletteEditor';
import { CanvasPhotographyDialog } from './CanvasPhotographyDialog';
import { matchesPhotographySearch, PhotographyActions, PhotographySearch } from './CanvasPhotographyPicker';
import { PhotographyPreview } from './CanvasPhotographyPreview';
import './canvasPhotographyPalettePicker.css';

type PaletteCard = { id: string; name: string; colors: readonly string[]; tile?: number };

function PaletteMenu({ anchor, canFavorite, starred, onApply, onEdit, onFavorite, onClose }: {
  anchor: HTMLButtonElement;
  canFavorite: boolean;
  starred: boolean;
  onApply: () => void;
  onEdit: () => void;
  onFavorite: () => void;
  onClose: (restoreFocus: boolean) => void;
}) {
  const { t } = useI18n();
  const menu = useRef<HTMLDivElement>(null);
  useLayoutEffect(() => {
    const element = menu.current;
    if (!element) return;
    const bounds = anchor.closest('dialog')?.getBoundingClientRect();
    const rect = anchor.getBoundingClientRect();
    const right = Math.min(bounds?.right ?? window.innerWidth, window.innerWidth) - 8;
    const bottom = Math.min(bounds?.bottom ?? window.innerHeight, window.innerHeight) - 8;
    element.style.left = Math.max((bounds?.left ?? 0) + 8, Math.min(rect.right, right) - element.offsetWidth) + 'px';
    element.style.top = Math.max((bounds?.top ?? 0) + 8,
      rect.bottom + 5 + element.offsetHeight <= bottom ? rect.bottom + 5 : rect.top - 5 - element.offsetHeight) + 'px';
    element.querySelector('button')?.focus({ preventScroll: true });
    const outside = (event: PointerEvent) => {
      if (event.target instanceof Node && !element.contains(event.target) && !anchor.contains(event.target)) onClose(false);
    };
    const dismiss = () => onClose(true);
    document.addEventListener('pointerdown', outside, true);
    document.addEventListener('scroll', dismiss, true);
    window.addEventListener('resize', dismiss);
    return () => {
      document.removeEventListener('pointerdown', outside, true);
      document.removeEventListener('scroll', dismiss, true);
      window.removeEventListener('resize', dismiss);
    };
  }, [anchor, onClose]);

  return (
    <div ref={menu} className="canvas-palette-menu" role="menu" aria-label={t('canvasFields.photography.paletteUi.actions')}
      onBlur={event => {
        if (!event.currentTarget.contains(event.relatedTarget) && event.relatedTarget !== anchor) onClose(false);
      }}
      onKeyDown={event => {
        if (event.key === 'Escape') {
          event.preventDefault();
          event.stopPropagation();
          onClose(true);
        }
        if (event.key === 'ArrowDown' || event.key === 'ArrowUp') {
          event.preventDefault();
          const buttons = [...event.currentTarget.querySelectorAll('button')];
          const index = buttons.indexOf(document.activeElement as HTMLButtonElement);
          buttons[(index + buttons.length + (event.key === 'ArrowDown' ? 1 : -1)) % buttons.length]?.focus();
        }
      }}>
      <button type="button" role="menuitem" onClick={onApply}>{t('canvasFields.photography.apply')}</button>
      <button type="button" role="menuitem" onClick={onEdit}>{t('canvasFields.photography.paletteUi.edit')}</button>
      {canFavorite && <button type="button" role="menuitemcheckbox" aria-checked={starred} onClick={onFavorite}>
        {t(starred ? 'canvasFields.photography.paletteUi.unfavorite' : 'canvasFields.photography.paletteUi.favorite')}
      </button>}
    </div>
  );
}

export function CanvasPhotographyPalettePicker({ value, onApply, onClose }: {
  value?: CanvasPaletteSelection;
  onApply: (next?: CanvasPaletteSelection) => void;
  onClose: () => void;
}) {
  const { t } = useI18n();
  const [selection, setSelection] = useState(value);
  const [library, setLibrary] = useState(readCanvasPaletteLibrary);
  const [tab, setTab] = useState<'presets' | 'mine'>(value && 'custom' in value ? 'mine' : 'presets');
  const [query, setQuery] = useState('');
  const [editing, setEditing] = useState<CanvasCustomPalette>();
  const [menu, setMenu] = useState<{ item: PaletteCard; anchor: HTMLButtonElement }>();
  const [notice, setNotice] = useState('');
  const editor = useRef<HTMLDivElement>(null);
  const tools = useRef<HTMLDivElement>(null);
  const returnFocus = useRef<HTMLButtonElement | null>(null);
  const editWasOpen = useRef(false);
  const menuAnchor = useRef<HTMLButtonElement | null>(null);
  const closeMenu = useCallback((restoreFocus: boolean) => {
    const anchor = menuAnchor.current;
    menuAnchor.current = null;
    setMenu(undefined);
    if (restoreFocus) anchor?.focus({ preventScroll: true });
  }, []);

  useLayoutEffect(() => {
    if (editing) editor.current?.querySelector<HTMLElement>('[data-photography-palette-name]')?.focus({ preventScroll: true });
    else if (editWasOpen.current) {
      const target = returnFocus.current?.isConnected ? returnFocus.current : tools.current?.querySelector('input[type="search"]');
      (target as HTMLElement | null)?.focus({ preventScroll: true });
      returnFocus.current = null;
    }
    editWasOpen.current = Boolean(editing);
  }, [editing]);

  const builtIn = PHOTOGRAPHY_PALETTES.map(item => ({ ...item, name: t(`canvasFields.photography.presets.${item.id}`) }));
  const selectedId = selection && ('custom' in selection ? selection.custom.id : selection.presetId);
  const selectedPalette = selection && ('custom' in selection ? selection.custom : builtIn.find(item => item.id === selection.presetId));
  const custom = selection && 'custom' in selection && !library.custom.some(item => item.id === selection.custom.id)
    ? [selection.custom, ...library.custom] : library.custom;
  const visible: PaletteCard[] = (tab === 'presets' ? builtIn : [...custom, ...builtIn.filter(item => library.favorites.includes(item.id))])
    .filter(item => matchesPhotographySearch(`${item.name} ${item.colors.join(' ')}`, query));
  const closeEditor = () => setEditing(undefined);
  const pick = (item: PaletteCard): CanvasPaletteSelection => item.tile === undefined
    ? { custom: { id: item.id, name: item.name, colors: [...item.colors] } }
    : { presetId: item.id };

  const beginEdit = (anchor: HTMLButtonElement, item?: PaletteCard) => {
    setNotice('');
    closeMenu(false);
    returnFocus.current = anchor;
    setEditing({
      id: item && item.tile === undefined ? item.id : crypto.randomUUID(),
      name: item?.tile !== undefined ? t('canvasFields.photography.paletteCopy', { name: item.name }) : item?.name ?? '',
      colors: item ? [...item.colors] : ['#1C2936', '#829FAB', '#E7CCB7'],
    });
  };
  const save = (palette: CanvasCustomPalette) => {
    try {
      setLibrary(saveCanvasPaletteLibrary(current => ({
        ...current, custom: [palette, ...current.custom.filter(item => item.id !== palette.id)],
      })));
      returnFocus.current = null;
      setSelection({ custom: palette });
      setTab('mine');
      setQuery('');
      closeEditor();
      return true;
    } catch { return false; }
  };
  const favorite = (id: string) => {
    try {
      setLibrary(saveCanvasPaletteLibrary(current => ({
        ...current, favorites: current.favorites.includes(id)
          ? current.favorites.filter(item => item !== id) : [...current.favorites, id],
      })));
      setNotice('');
    } catch { setNotice(t('canvasFields.photography.saveError')); }
  };

  return (
    <CanvasPhotographyDialog
      title={t(editing ? 'canvasFields.photography.editPalette' : 'canvasFields.photography.paletteUi.title')}
      className={editing ? 'canvas-palette-library is-editing' : 'canvas-palette-library'}
      onClose={editing ? closeEditor : onClose}
      footer={editing ? null : <PhotographyActions selection={selectedPalette?.name} clear={() => setSelection(undefined)}
        cancel={onClose} apply={() => onApply(selection)} canApply={Boolean(selection || value)} />}
    >
      <div className="canvas-palette-browser" hidden={Boolean(editing)}>
        <div className="canvas-palette-toolbar" ref={tools}>
          <div className="canvas-palette-tabs" role="group" aria-label={t('canvasFields.photography.paletteUi.title')}>
            <button type="button" aria-pressed={tab === 'presets'} onClick={() => setTab('presets')}>{t('canvasFields.photography.builtIn')}</button>
            <button type="button" aria-pressed={tab === 'mine'} onClick={() => setTab('mine')}>{t('canvasFields.photography.mine')}</button>
          </div>
          <div className="canvas-palette-search-row">
            <PhotographySearch value={query} setValue={setQuery} label={t('canvasFields.photography.paletteUi.search')} />
            <button type="button" className="canvas-photography-button is-primary" onClick={event => beginEdit(event.currentTarget)}>
              <Plus size={16} aria-hidden="true" />{t('canvasFields.photography.create')}
            </button>
          </div>
          {notice && <p role="alert" className="canvas-photography-error">{notice}</p>}
        </div>
        <div className="canvas-palette-results">
          <div className="canvas-palette-grid">
            {visible.map(item => {
              const builtin = item.tile !== undefined;
              const starred = library.favorites.includes(item.id);
              const selected = selectedId === item.id;
              const label = t('canvasFields.photography.paletteUi.cardActions', { name: item.name });
              return (
                <article key={item.id} className="canvas-palette-card">
                  <button type="button" className="canvas-palette-choice" data-photography-preset={item.id}
                    aria-pressed={selected} onClick={() => setSelection(pick(item))}>
                    <PhotographyPreview tile={item.tile} colors={item.colors} />
                    <span className="canvas-palette-name">{item.name}{selected && <Check size={15} aria-hidden="true" />}</span>
                  </button>
                  {builtin && <button type="button" className="canvas-photography-icon canvas-palette-favorite" aria-pressed={starred}
                    aria-label={t('canvasFields.photography.favorite', { name: item.name })} onClick={() => favorite(item.id)}>
                    <Star size={15} fill={starred ? 'currentColor' : 'none'} aria-hidden="true" />
                  </button>}
                  <button type="button" className="canvas-photography-icon canvas-palette-more" aria-label={label} title={label}
                    aria-haspopup="menu" aria-expanded={menu?.item.id === item.id}
                    onClick={event => {
                      if (menu?.item.id === item.id) closeMenu(false);
                      else {
                        menuAnchor.current = event.currentTarget;
                        setMenu({ item, anchor: event.currentTarget });
                      }
                    }}>
                    <Ellipsis size={17} aria-hidden="true" />
                  </button>
                </article>
              );
            })}
          </div>
          {!visible.length && <p className="canvas-photography-empty" role="status">
            {t(tab === 'mine' && !query ? 'canvasFields.photography.emptyLibrary' : 'canvasFields.photography.noResults')}
          </p>}
        </div>
        {menu && <PaletteMenu anchor={menu.anchor} onClose={closeMenu} canFavorite={menu.item.tile !== undefined}
          starred={library.favorites.includes(menu.item.id)}
          onApply={() => onApply(pick(menu.item))} onEdit={() => beginEdit(menu.anchor, menu.item)}
          onFavorite={() => { favorite(menu.item.id); closeMenu(true); }} />}
      </div>
      {editing && <div className="canvas-palette-editor-host" ref={editor}>
        <CanvasPaletteEditor initial={editing} onBack={closeEditor} onSave={save} />
      </div>}
    </CanvasPhotographyDialog>
  );
}
