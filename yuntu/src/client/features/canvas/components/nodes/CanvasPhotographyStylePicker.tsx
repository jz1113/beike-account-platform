import { useI18n } from '@client/shared/i18n';
import { ArrowLeft, Check, Eye, SlidersHorizontal, Star } from 'lucide-react';
import { useLayoutEffect, useRef, useState } from 'react';
import { readCanvasStyleLibrary, saveCanvasStyleLibrary } from '../../application/canvasStyleLibrary';
import { PHOTOGRAPHY_STYLES } from '../../model/canvasPhotographyCatalog';
import { CanvasPhotographyDialog } from './CanvasPhotographyDialog';
import { PhotographyActions, PhotographySearch } from './CanvasPhotographyPicker';
import { PhotographyPreview } from './CanvasPhotographyPreview';
import './canvasPhotographyStylePicker.css';

const sections = ['library', 'favorites', 'recent'] as const;
const categories = ['all', 'liveAction', 'animation', 'artDesign'] as const;

type Style = (typeof PHOTOGRAPHY_STYLES)[number] & { name: string };

function FavoriteStyle({ name, starred, onClick }: { name: string; starred: boolean; onClick: () => void }) {
  const { t } = useI18n();
  const label = t('canvasFields.photography.favorite', { name });
  return (
    <button type="button" className="canvas-style-favorite" aria-label={label} title={label} aria-pressed={starred} onClick={onClick}>
      <Star size={16} fill={starred ? 'currentColor' : 'none'} aria-hidden="true" />
    </button>
  );
}

export function CanvasPhotographyStylePicker({ value, onApply, onClose }: {
  value?: string;
  onApply: (id?: string) => void;
  onClose: () => void;
}) {
  const { t } = useI18n();
  const [library, setLibrary] = useState(readCanvasStyleLibrary);
  const [section, setSection] = useState<(typeof sections)[number]>('library');
  const [category, setCategory] = useState<(typeof categories)[number]>('all');
  const [query, setQuery] = useState('');
  const [selected, setSelected] = useState(PHOTOGRAPHY_STYLES.find(style => style.id === value)?.id);
  const [detailId, setDetailId] = useState<string>();
  const [notice, setNotice] = useState('');
  const detailTrigger = useRef<HTMLButtonElement | null>(null);
  const backButton = useRef<HTMLButtonElement>(null);

  const styles = PHOTOGRAPHY_STYLES.map(style => ({ ...style, name: t(`canvasFields.photography.presets.${style.id}`) }));
  const byId = new Map<string, Style>(styles.map(style => [style.id, style]));
  const results = section === 'library' ? styles : library[section].flatMap(id => byId.get(id) ?? []);
  const term = query.trim().toLocaleLowerCase();
  const visible = results.filter(style => (
    (category === 'all' || style.category === category) &&
    `${style.name} ${style.prompt}`.toLocaleLowerCase().includes(term)
  ));
  const detail = detailId ? byId.get(detailId) : undefined;
  const back = () => setDetailId(undefined);

  useLayoutEffect(() => {
    if (detailId) backButton.current?.focus({ preventScroll: true });
    else if (detailTrigger.current) {
      detailTrigger.current.focus({ preventScroll: true });
      detailTrigger.current = null;
    }
  }, [detailId]);

  const favorite = (id: string) => {
    try {
      setLibrary(saveCanvasStyleLibrary(current => ({
        ...current,
        favorites: current.favorites.includes(id) ? current.favorites.filter(item => item !== id) : [id, ...current.favorites],
      })));
      setNotice('');
    } catch {
      setNotice(t('canvasFields.photography.styles.saveError'));
    }
  };

  const apply = (id?: string) => {
    if (id) {
      try {
        saveCanvasStyleLibrary(current => ({ ...current, recent: [id, ...current.recent.filter(item => item !== id)] }));
      } catch { /* Applying a node's style works independently of local recents. */ }
    }
    onApply(id);
  };

  return (
    <CanvasPhotographyDialog
      title={detail?.name ?? t('canvasFields.photography.styles.title')}
      onClose={detail ? back : onClose}
      className={detail ? 'canvas-style-library is-detail' : 'canvas-style-library'}
      footer={detail ? (
        <>
          <button ref={backButton} type="button" className="canvas-photography-button is-subtle" onClick={back}>
            <ArrowLeft size={15} aria-hidden="true" />{t('canvasFields.photography.styles.back')}
          </button>
          <FavoriteStyle name={detail.name} starred={library.favorites.includes(detail.id)} onClick={() => favorite(detail.id)} />
          <button type="button" className="canvas-photography-button is-primary" onClick={() => apply(detail.id)}>
            {t('canvasFields.photography.apply')}
          </button>
        </>
      ) : (
        <PhotographyActions selection={selected ? byId.get(selected)?.name : undefined} clear={() => setSelected(undefined)}
          cancel={onClose} apply={() => apply(selected)} canApply={Boolean(selected || value)} />
      )}
    >
      <div className="canvas-style-browser" hidden={Boolean(detail)}>
        <div className="canvas-style-toolbar">
          <div className="canvas-style-sections" role="group" aria-label={t('canvasFields.photography.styles.title')}>
            {sections.map(id => (
              <button key={id} type="button" aria-pressed={section === id} onClick={() => setSection(id)}>
                {t(`canvasFields.photography.styles.${id}`)}
              </button>
            ))}
          </div>
          <div className="canvas-style-filters">
            <PhotographySearch value={query} setValue={setQuery} label={t('canvasFields.photography.styles.search')} />
            <label className="canvas-style-filter">
              <SlidersHorizontal size={15} aria-hidden="true" />
              <select value={category} aria-label={t('canvasFields.photography.styles.category')}
                onChange={event => setCategory(event.target.value as typeof category)}>
                {categories.map(id => <option key={id} value={id}>{t(`canvasFields.photography.styles.${id}`)}</option>)}
              </select>
            </label>
          </div>
          {notice && !detail && <p className="canvas-photography-error" role="alert">{notice}</p>}
        </div>
        <div className="canvas-style-results">
          {visible.length ? (
            <div className="canvas-style-grid">
              {visible.map(style => (
                <article key={style.id} className="canvas-style-card">
                  <div className="canvas-style-card-media">
                    <button type="button" className="canvas-style-card-choice" aria-label={style.name} aria-pressed={selected === style.id}
                      data-photography-preset={style.id} onClick={() => setSelected(style.id)}>
                      <PhotographyPreview image={style.image} />
                    </button>
                    <FavoriteStyle name={style.name} starred={library.favorites.includes(style.id)} onClick={() => favorite(style.id)} />
                    <button type="button" className="canvas-style-view"
                      aria-label={t('canvasFields.photography.styles.viewNamed', { name: style.name })}
                      onClick={event => { detailTrigger.current = event.currentTarget; setDetailId(style.id); }}>
                      <Eye size={14} aria-hidden="true" />{t('canvasFields.photography.styles.view')}
                    </button>
                  </div>
                  <div className="canvas-style-name" aria-hidden="true">
                    <span>{style.name}</span>{selected === style.id && <Check size={15} />}
                  </div>
                </article>
              ))}
            </div>
          ) : (
            <p className="canvas-photography-empty" role="status">
              {t(!term && !results.length && section !== 'library'
                ? `canvasFields.photography.styles.empty.${section}` : 'canvasFields.photography.noResults')}
            </p>
          )}
        </div>
      </div>
      {detail && <>
        <figure className="canvas-style-cover" aria-label={detail.name}>
          <PhotographyPreview image={detail.image} />
        </figure>
        <div className="canvas-style-description">
          <h3>{t('canvasFields.photography.styles.description')}</h3>
          <p>{detail.prompt}</p>
          {notice && <p className="canvas-photography-error" role="alert">{notice}</p>}
        </div>
      </>}
    </CanvasPhotographyDialog>
  );
}
