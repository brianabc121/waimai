// The columns of a document written as a grid (docs/INVENTORY_FORM_DESIGN.md
// §14, StockGrid.vue). A column reads and writes its cell of a row; the
// form keeps the rows and what they are worth.
import { onBeforeUnmount, ref } from 'vue'

export type Cell = string | number | boolean | null

export interface GridCol {
  key: string
  label: string
  // its width (css); its text to the right (numbers)
  width?: string; right?: boolean
  // item: a stock item found by typing (its id); num: a number (calc: a sum
  // like 3×12); text, date, check, select; show: worked out, not written
  kind: 'item' | 'num' | 'text' | 'date' | 'check' | 'select' | 'show'
  calc?: boolean
  // on the Enter route (the cells to write, row after row); a row may say
  // (the stock item of a row not filled in yet)
  stop?: boolean | ((row: any, i: number) => boolean)
  get: (row: any, i: number) => Cell
  set?: (row: any, v: Cell, i: number) => void
  // not to be written on this row (shown grey)
  ro?: (row: any, i: number) => boolean
  options?: (row: any) => { value: Cell; label: string }[]
  // what a cell is marked with: warn, bad, ok
  mark?: (row: any, i: number) => string
  // shown in a cell nobody writes (else what get gives)
  text?: (row: any, i: number) => string
  ph?: (row: any, i: number) => string
  test?: string
}

// whether the screen is wide enough for a grid (a computer, a tablet on its side)
export function useWide(min = 1024) {
  const q = typeof window !== 'undefined' && window.matchMedia ? window.matchMedia(`(min-width: ${min}px)`) : null
  const wide = ref(!!q?.matches)
  const on = (e: MediaQueryListEvent) => { wide.value = e.matches }
  q?.addEventListener('change', on)
  onBeforeUnmount(() => q?.removeEventListener('change', on))
  return wide
}

// the grid or the cards, as this computer last chose (kc.grid)
const PREF = 'kc.grid'
export function gridPrefer(): boolean {
  try { return localStorage.getItem(PREF) !== 'cards' } catch { return true }
}
export function setGridPrefer(grid: boolean) {
  try { localStorage.setItem(PREF, grid ? 'grid' : 'cards') } catch { /* private mode */ }
}
