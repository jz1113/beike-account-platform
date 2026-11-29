import { createElement } from 'react';
import { useI18n } from '@client/shared/i18n';
import './canvasLoadingSurface.css';

export function CanvasLoadingSurface() {
  const { t } = useI18n();
  return createElement(
    'div',
    { className: 'canvas-loading-surface', role: 'status', 'aria-busy': 'true' },
    createElement('span', { className: 'canvas-loading-label' }, t('canvas.loading')),
    createElement('span', { className: 'canvas-loading-indicator', 'aria-hidden': 'true' }),
  );
}
