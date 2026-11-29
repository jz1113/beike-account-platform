import { useI18n } from '@client/shared/i18n';
import { Check, Search } from 'lucide-react';
import { useState } from 'react';
import { PHOTOGRAPHY_COMPOSITIONS } from '../../model/canvasPhotographyCatalog';
import { CanvasPhotographyDialog } from './CanvasPhotographyDialog';
import { PhotographyPreview } from './CanvasPhotographyPreview';

export function PhotographyActions({ selection, clear, apply, cancel, canApply = Boolean(selection) }: {
  selection?: string;
  clear: () => void;
  apply: () => void;
  cancel: () => void;
  canApply?: boolean;
}) {
  const { t } = useI18n();
  return <>
    <span className="canvas-photography-selection" role="status">
      {selection ? t('canvasFields.photography.selected', { name: selection }) : t('canvasFields.photography.none')}
    </span>
    {selection && <button type="button" className="canvas-photography-button is-subtle" onClick={clear}>{t('canvasFields.lighting.clear')}</button>}
    <button type="button" className="canvas-photography-button" onClick={cancel}>{t('common.cancel')}</button>
    <button type="button" className="canvas-photography-button is-primary" disabled={!canApply} onClick={apply}>
      {t('canvasFields.photography.apply')}
    </button>
  </>;
}

export function PhotographySearch({ value, setValue, label }: { value: string; setValue: (query: string) => void; label?: string }) {
  const { t } = useI18n();
  const searchLabel = label ?? t('canvasFields.photography.search');
  return (
    <label className="canvas-photography-search">
      <Search size={16} aria-hidden="true" />
      <input type="search" data-photography-focus value={value} onChange={event => setValue(event.target.value)}
        placeholder={searchLabel} aria-label={searchLabel} />
    </label>
  );
}

export function matchesPhotographySearch(value: string, query: string) {
  return value.toLocaleLowerCase().includes(query.trim().toLocaleLowerCase());
}

export function CanvasPhotographyCompositionPicker({ value, onApply, onClose }: {
  value?: string;
  onApply: (id?: string) => void;
  onClose: () => void;
}) {
  const { t } = useI18n();
  const [query, setQuery] = useState('');
  const options = PHOTOGRAPHY_COMPOSITIONS;
  const [selected, setSelected] = useState(options.find(item => item.id === value)?.id);
  const named = options.map(item => ({ ...item, name: t(`canvasFields.photography.presets.${item.id}`) }));
  const filtered = named.filter(item => matchesPhotographySearch(`${item.name} ${item.prompt}`, query));
  return (
    <CanvasPhotographyDialog title={t('canvasFields.photography.composition')} onClose={onClose} footer={
      <PhotographyActions selection={named.find(item => item.id === selected)?.name} clear={() => setSelected(undefined)}
        cancel={onClose} apply={() => onApply(selected)} canApply={Boolean(selected || value)} />
    }>
      <div className="canvas-photography-tools"><PhotographySearch value={query} setValue={setQuery} /></div>
      <div className="canvas-photography-grid">
        {filtered.map(item => (
          <div key={item.id} className="canvas-photography-card">
            <button type="button" className="canvas-photography-card-choice" data-photography-preset={item.id}
              aria-pressed={item.id === selected} onClick={() => setSelected(item.id)}>
              <PhotographyPreview tile={item.tile} guide={item.guide} />
              <span className="canvas-photography-card-label">
                {item.name}{item.id === selected && <Check size={16} aria-hidden="true" />}
              </span>
            </button>
          </div>
        ))}
      </div>
      {!filtered.length && <p className="canvas-photography-empty">{t('canvasFields.photography.noResults')}</p>}
    </CanvasPhotographyDialog>
  );
}
