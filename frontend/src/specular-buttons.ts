// One delegated listener also covers dialogs and asynchronously rendered buttons.
export function installSpecularButtons() {
  const reducedMotion = window.matchMedia('(prefers-reduced-motion: reduce)')
  const onPointerMove = (event: PointerEvent) => {
    if (reducedMotion.matches || event.pointerType === 'touch') return
    const button = event.target instanceof Element ? event.target.closest('button') : null
    if (!button || button.disabled) return
    const rect = button.getBoundingClientRect()
    const angle = Math.atan2(event.clientY - rect.top - rect.height / 2, event.clientX - rect.left - rect.width / 2) * 180 / Math.PI + 90
    button.style.setProperty('--sb-angle', `${angle}deg`)
  }
  document.addEventListener('pointermove', onPointerMove, { passive: true })
  if (import.meta.hot) import.meta.hot.dispose(() => document.removeEventListener('pointermove', onPointerMove))
}
