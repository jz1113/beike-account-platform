// One delegated listener also covers dialogs and asynchronously rendered buttons.
export function installSpecularButtons() {
  const reducedMotion = window.matchMedia('(prefers-reduced-motion: reduce)')
  let rects = new WeakMap<HTMLButtonElement, DOMRect>()
  let frame = 0
  let pending: {button: HTMLButtonElement, x: number, y: number} | null = null
  const apply = () => {
    frame = 0
    const next = pending
    pending = null
    if (!next) return
    const rect = rects.get(next.button) ?? next.button.getBoundingClientRect()
    rects.set(next.button, rect)
    const angle = Math.atan2(next.y - rect.top - rect.height / 2, next.x - rect.left - rect.width / 2) * 180 / Math.PI + 90
    next.button.style.setProperty('--sb-angle', `${angle}deg`)
  }
  const buttonFrom = (event: Event) => event.target instanceof Element ? event.target.closest('button') : null
  const onPointerMove = (event: PointerEvent) => {
    if (reducedMotion.matches || event.pointerType === 'touch') return
    const button = buttonFrom(event)
    if (!button || button.disabled) return
    pending = {button, x: event.clientX, y: event.clientY}
    if (!frame) frame = requestAnimationFrame(apply)
  }
  const onPointerOver = (event: PointerEvent) => {
    const button = buttonFrom(event)
    if (!button || (event.relatedTarget instanceof Node && button.contains(event.relatedTarget))) return
    rects.set(button, button.getBoundingClientRect())
  }
  const onPointerOut = (event: PointerEvent) => {
    const button = buttonFrom(event)
    if (!button || (event.relatedTarget instanceof Node && button.contains(event.relatedTarget))) return
    rects.delete(button)
  }
  const onScroll = () => { rects = new WeakMap() }
  document.addEventListener('pointermove', onPointerMove, {passive: true})
  document.addEventListener('pointerover', onPointerOver, {passive: true})
  document.addEventListener('pointerout', onPointerOut, {passive: true})
  window.addEventListener('scroll', onScroll, {capture: true, passive: true})
  if (import.meta.hot) import.meta.hot.dispose(() => {
    if (frame) cancelAnimationFrame(frame)
    document.removeEventListener('pointermove', onPointerMove)
    document.removeEventListener('pointerover', onPointerOver)
    document.removeEventListener('pointerout', onPointerOut)
    window.removeEventListener('scroll', onScroll, {capture: true})
  })
}
