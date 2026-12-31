// stayAt brings a part of the page to the top, and keeps it there while the
// parts above it are still being read and grow: scrolled to once, it was
// pushed off the screen by them. It ends at the reader's first touch, or
// after `ms`.
export function stayAt(el: Element | null, ms = 4000) {
  if (!el) return
  const go = () => el.scrollIntoView({ block: 'start' })
  go()
  const grown = new ResizeObserver(go)
  grown.observe(el.parentElement ?? el)
  const signs = ['wheel', 'touchstart', 'pointerdown', 'keydown'] as const
  const stop = () => {
    grown.disconnect()
    window.clearTimeout(timer)
    signs.forEach(e => window.removeEventListener(e, stop, true))
  }
  const timer = window.setTimeout(stop, ms)
  signs.forEach(e => window.addEventListener(e, stop, { capture: true, passive: true }))
}
