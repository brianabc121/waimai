// What floats at the edge of the screen gives way in one order
// (docs/HELPER_DESIGN.md §6.2): a dialog > the keyboard > a bar along the
// bottom (the bottom menu, the cart, a form's save bar) > the call's bubble >
// an upload's bar > the messages' window > the helper. The helper is last:
// it hides while a dialog or the keyboard is up, and stands above whatever is
// at the bottom of its column, found by looking at what is there rather than
// by a list of pages. Something that floats but cannot be pointed at says so
// with data-dock-avoid.

const inside = (own: Element | null, el: Element) => !!own && own.contains(el)

function shows(el: Element): boolean {
  if (!el.getClientRects().length) return false
  const s = getComputedStyle(el)
  return s.visibility !== 'hidden' && s.display !== 'none' && Number(s.opacity) > 0.05
}

// floating: the element, or the one around it, that is fixed to the screen
function floating(el: Element | null): HTMLElement | null {
  for (let e = el; e && e !== document.body && e !== document.documentElement; e = e.parentElement) {
    const p = getComputedStyle(e).position
    if (p === 'fixed' || p === 'sticky') return e as HTMLElement
  }
  return null
}

// lift: how far from the bottom of the screen the helper keeps clear, in
// pixels, at column x (the middle of its button)
export function lift(x: number, own: Element | null): number {
  const h = window.innerHeight
  let clear = 0
  let y = h - 6
  for (let n = 0; n < 4 && y > h * 0.4; n++) {
    let top = Infinity
    for (const el of document.elementsFromPoint(x, y)) {
      if (inside(own, el)) continue
      const f = floating(el)
      if (!f || inside(own, f)) continue
      const r = f.getBoundingClientRect()
      // a whole screen fixed in place (a desk, the side menu, a dialog) is not a bar
      if (r.height > h * 0.45 || r.top >= y) continue
      top = Math.min(top, r.top)
    }
    if (top === Infinity) break
    clear = Math.max(clear, h - top)
    y = top - 6
  }
  for (const el of document.querySelectorAll('[data-dock-avoid]')) {
    if (inside(own, el) || !shows(el)) continue
    const r = el.getBoundingClientRect()
    if (r.left > x + 40 || r.right < x - 40 || r.bottom < h * 0.6) continue
    clear = Math.max(clear, h - r.top)
  }
  return clear
}

// what a finger or the mouse can press there
const PRESS = 'a[href], button, input:not([type="hidden"]), select, textarea, label, summary, [contenteditable="true"], [contenteditable=""], ' +
  '[role="button"], [role="link"], [role="tab"], [role="checkbox"], [role="switch"], [role="menuitem"], [tabindex]:not([tabindex="-1"])'
const pressable = (el: Element): Element | null => el.closest(PRESS) ?? (getComputedStyle(el).cursor === 'pointer' ? el : null)

// stuck: scrolling cannot take el from under the button: it is fixed, or at
// the end of what scrolls, or on a page that does not scroll (a chat's input
// bar laid out at the bottom, the last card's 结账)
function stuck(el: Element): boolean {
  for (let e: Element | null = el; e && e !== document.body && e !== document.documentElement; e = e.parentElement) {
    const s = getComputedStyle(e)
    if (s.position === 'fixed' || s.position === 'sticky') return true
    if (e !== el && /auto|scroll|overlay/.test(s.overflowY) && e.scrollHeight > e.clientHeight + 1) return e.scrollTop + e.clientHeight >= e.scrollHeight - 2
  }
  const d = document.scrollingElement ?? document.documentElement
  return d.scrollTop + window.innerHeight >= d.scrollHeight - 2
}

// free: how far from the bottom of the screen the button (size pixels, its
// middle at column x) stands so that it covers nothing to press that the page
// cannot scroll away (ZS1): from bottom, up past what it would cover, no
// higher than half the screen. When that is not enough (one card to press
// over another), it stays above the first thing it would cover: the last
// thing on a page (发送, 结账, 保存) matters more than what is above it.
export function free(x: number, bottom: number, size: number, own: Element | null): number {
  const h = window.innerHeight
  let b = bottom
  let first = 0
  for (let n = 0; n < 6; n++) {
    let top = Infinity
    const y = h - b - size
    for (const dx of [-0.35, 0, 0.35]) {
      for (const dy of [0.15, 0.5, 0.85]) {
        for (const el of document.elementsFromPoint(x + dx * size, y + dy * size)) {
          if (inside(own, el)) continue
          const p = pressable(el)
          if (p && !inside(own, p) && stuck(p)) top = Math.min(top, p.getBoundingClientRect().top)
          break
        }
      }
    }
    if (top === Infinity) return b
    b = Math.round(h - top + 8)
    if (b + size > h / 2) return first || bottom
    if (!first) first = b
  }
  return first || bottom
}

const DIALOGS = '[role="dialog"], [aria-modal="true"], dialog[open], [class*="-mask"]'
const typing = () => {
  const a = document.activeElement as HTMLElement | null
  if (!a) return null
  return a.isContentEditable || /^(INPUT|TEXTAREA|SELECT)$/.test(a.tagName) && !/^(checkbox|radio|button|submit|range|color|file)$/.test((a as HTMLInputElement).type) ? a : null
}
const touch = () => typeof window.matchMedia === 'function' && window.matchMedia('(pointer: coarse)').matches

// covered: something over the page comes first (ZS7): a dialog, the
// keyboard on a phone, something full screen (a video, the camera)
export function covered(own: Element | null): boolean {
  if (document.fullscreenElement) return true
  const a = typing()
  if (a && touch() && !inside(own, a)) return true
  for (const el of document.querySelectorAll(DIALOGS)) {
    if (!inside(own, el) && shows(el)) return true
  }
  return false
}
