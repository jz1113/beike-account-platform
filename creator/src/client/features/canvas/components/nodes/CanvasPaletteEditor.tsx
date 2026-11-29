import { useI18n } from '@client/shared/i18n';
import { ImagePlus, Palette, Plus, Star, X } from 'lucide-react';
import { useEffect, useRef, useState } from 'react';
import { extractCanvasImagePalette } from '../../application/canvasPaletteLibrary';
import { normalizeCustomPalette, normalizePaletteHex, PALETTE_MAX_COLORS, PALETTE_MIN_COLORS } from '../../model/canvasPhotography';
import type { CanvasCustomPalette } from '../../model/types';
import { CanvasPaletteColorWheel } from './CanvasPaletteColorWheel';

const extraColors = ['#E7CCB7', '#829FAB', '#1C2936', '#FFAC66', '#BDD3BE', '#4C547B', '#F2D56B',
  '#734E6E', '#F1958D', '#F8F1E8', '#C64C35', '#85834F'];

export function CanvasPaletteEditor({ initial, onBack, onSave }: {
  initial: CanvasCustomPalette;
  onBack: () => void;
  onSave: (palette: CanvasCustomPalette) => boolean;
}) {
  const { t } = useI18n();
  const [draft, setDraft] = useState(initial);
  const [mode, setMode] = useState<'custom' | 'image'>('custom');
  const [activeIndex, setActiveIndex] = useState(0);
  const [sampleUrl, setSampleUrl] = useState<string>();
  const [extracting, setExtracting] = useState(false);
  const [error, setError] = useState('');
  const fileInput = useRef<HTMLInputElement>(null);
  const request = useRef(0);
  useEffect(() => () => { request.current++; }, []);
  useEffect(() => () => { if (sampleUrl) URL.revokeObjectURL(sampleUrl); }, [sampleUrl]);

  const palette = normalizeCustomPalette(draft);
  const colors = draft.colors.map(normalizePaletteHex);
  const validColors = colors.filter(color => color !== undefined);
  const invalidColors = validColors.length !== colors.length || validColors.length !== new Set(validColors).size;
  const changeColors = (next: string[]) => setDraft(current => ({ ...current, colors: next }));
  const changeColor = (index: number, hex: string) => {
    changeColors(draft.colors.map((color, i) => i === index ? hex : color));
  };
  const addColor = () => {
    const color = extraColors.find(hex => !validColors.includes(hex));
    if (!color) return;
    changeColors([...draft.colors, color]);
    setActiveIndex(draft.colors.length);
  };
  const removeColor = (index: number) => {
    changeColors(draft.colors.filter((_, i) => i !== index));
    setActiveIndex(current => Math.min(current > index ? current - 1 : current, draft.colors.length - 2));
  };
  const makePrimary = (index: number) => {
    changeColors([draft.colors[index], ...draft.colors.filter((_, i) => i !== index)]);
    setActiveIndex(0);
  };
  const extract = async (file: File) => {
    const id = ++request.current;
    setMode('image');
    setExtracting(true);
    setError('');
    try {
      const extracted = await extractCanvasImagePalette(file);
      if (id !== request.current) return;
      if (!extracted.length) throw new Error();
      changeColors(extracted);
      setActiveIndex(0);
      setSampleUrl(URL.createObjectURL(file));
    } catch {
      if (id === request.current) setError(t('canvasFields.photography.imageError'));
    } finally {
      if (id === request.current) setExtracting(false);
    }
  };

  return (
    <form className="canvas-palette-editor" onSubmit={event => {
      event.preventDefault();
      if (palette && !extracting && !onSave(palette)) setError(t('canvasFields.photography.saveError'));
    }}>
      <div className="canvas-palette-editor-body">
        <label className="canvas-photography-field">
          {t('canvasFields.photography.paletteName')}
          <input className="canvas-photography-input" data-photography-palette-name value={draft.name} maxLength={48}
            onChange={event => setDraft(current => ({ ...current, name: event.target.value }))} />
        </label>

        <div className="canvas-palette-editor-layout">
          <section className="canvas-palette-editor-source">
            <div className="canvas-photography-tabs canvas-palette-modes" role="group" aria-label={t('canvasFields.photography.paletteUi.editorMode')}>
              <button type="button" aria-pressed={mode === 'custom'} onClick={() => setMode('custom')}>
                <Palette size={15} aria-hidden="true" />{t('canvasFields.photography.paletteUi.custom')}
              </button>
              <button type="button" aria-pressed={mode === 'image'} onClick={() => setMode('image')}>
                <ImagePlus size={15} aria-hidden="true" />{t('canvasFields.photography.paletteUi.fromImage')}
              </button>
            </div>
            <input ref={fileInput} type="file" accept="image/*" hidden aria-label={t('canvasFields.photography.extract')}
              onChange={event => {
                const file = event.currentTarget.files?.[0];
                event.currentTarget.value = '';
                if (file) void extract(file);
              }} />
            {mode === 'custom' ? (
              <CanvasPaletteColorWheel key={activeIndex} colors={colors} activeIndex={activeIndex} onChange={hex => changeColor(activeIndex, hex)} />
            ) : (
              <div className="canvas-palette-image-panel">
                {sampleUrl ? <img src={sampleUrl} alt={t('canvasFields.photography.paletteUi.imagePreview')} />
                  : <ImagePlus size={35} strokeWidth={1.4} aria-hidden="true" />}
                <button type="button" className="canvas-photography-button" disabled={extracting} onClick={() => fileInput.current?.click()}>
                  {t(extracting ? 'canvasFields.photography.extracting' : 'canvasFields.photography.extract')}
                </button>
              </div>
            )}
          </section>

          <section className="canvas-palette-editor-colors">
            <div className="canvas-photography-colors-header">
              <h3>{t('canvasFields.photography.swatches')}</h3>
              <span>{draft.colors.length} / {PALETTE_MAX_COLORS}</span>
            </div>
            <div className="canvas-photography-color-editor-grid">
              {draft.colors.map((value, index) => {
                const picked = colors[index];
                const slot = { index: index + 1 };
                return (
                  <div key={index} className="canvas-photography-color-editor" data-active={index === activeIndex || undefined}>
                    <button type="button" className="canvas-palette-swatch-select" style={{ backgroundColor: picked }}
                      aria-label={t('canvasFields.photography.pickColor', slot)} aria-pressed={index === activeIndex}
                      onClick={() => setActiveIndex(index)}>
                      {index === 0 && <span>{t('canvasFields.photography.primary')}</span>}
                    </button>
                    <input type="text" className="canvas-photography-input canvas-photography-hex" value={value} maxLength={7}
                      placeholder="#RRGGBB" aria-label={t('canvasFields.photography.hex', slot)} aria-invalid={!picked}
                      onFocus={() => setActiveIndex(index)} onChange={event => changeColor(index, event.target.value)} />
                    <div className="canvas-photography-color-actions">
                      {index !== 0 && <button type="button" className="canvas-photography-icon" title={t('canvasFields.photography.makePrimary', slot)}
                        aria-label={t('canvasFields.photography.makePrimary', slot)} onClick={() => makePrimary(index)}>
                        <Star size={14} aria-hidden="true" />
                      </button>}
                      <button type="button" className="canvas-photography-icon" disabled={draft.colors.length <= PALETTE_MIN_COLORS}
                        title={t('canvasFields.photography.removeColor', slot)} aria-label={t('canvasFields.photography.removeColor', slot)}
                        onClick={() => removeColor(index)}><X size={14} aria-hidden="true" /></button>
                    </div>
                  </div>
                );
              })}
              {draft.colors.length < PALETTE_MAX_COLORS && (
                <button type="button" className="canvas-photography-add-color" onClick={addColor}>
                  <Plus size={18} aria-hidden="true" />{t('canvasFields.photography.addColor')}
                </button>
              )}
            </div>
          </section>
        </div>

        {invalidColors && <p role="status" className="canvas-photography-error">{t('canvasFields.photography.invalidColors')}</p>}
        {error && <p role="alert" className="canvas-photography-error">{error}</p>}
      </div>
      <div className="canvas-photography-footer canvas-palette-editor-footer">
        <button type="button" className="canvas-photography-button" onClick={onBack}>{t('common.cancel')}</button>
        <button type="submit" className="canvas-photography-button is-primary" disabled={!palette || extracting}>
          {t('canvasFields.photography.savePalette')}
        </button>
      </div>
    </form>
  );
}
