import type { Channel, Layout, StoreTheme } from './types'

// themeVars turns a colour into the CSS variables the customer pages are
// painted with. Set on a page's root element, it themes everything inside,
// including sheets.
export function brandVars(hex?: unknown): Record<string, string> {
  if (typeof hex !== 'string' || !/^#[0-9a-f]{6}$/i.test(hex)) return {}
  const [r, g, b] = [1, 3, 5].map(i => parseInt(hex.slice(i, i + 2), 16))
  const mix = (c: number, to: number, w: number) => Math.round(c + (to - c) * w)
  const rgb = (to: number, w: number) => `rgb(${mix(r, to, w)}, ${mix(g, to, w)}, ${mix(b, to, w)})`
  return { '--brand': hex, '--brand-dark': rgb(0, 0.18), '--brand-soft': rgb(255, 0.9) }
}

// themeVars paints a page with its template's colour scheme
// (docs/STORE_THEME_DESIGN.md §6.3; the first batch's classic has its main
// colour only).
export const themeVars = (theme?: StoreTheme | null) => brandVars(theme?.tokens?.brand)

// layoutOf is how the classic template lists the goods on a channel: the
// owner's setting, else the template's default.
export function layoutOf(theme: StoreTheme | null | undefined, channel: Channel): Layout {
  const v = theme?.settings?.layout
  return v === 'list' || v === 'featured' || v === 'grid' ? v : channel === 'ipad' ? 'grid' : 'list'
}
