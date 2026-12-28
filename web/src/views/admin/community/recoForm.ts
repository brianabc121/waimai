// The small sums behind "推荐规则" (docs/PLAZA_RECO_DESIGN.md §12.2), with
// nothing of the page in them, so they are tested by themselves
// (tests/recoform.test.mjs).

// what a number may be is kept under its own name ("take.city") where it is
// held to more than its table, under the table's name else ("take")
export type Ranges = Record<string, [number, number]>
export const ruleRange = (ranges: Ranges, k: string): [number, number] => ranges[k] ?? ranges[k.split('.')[0]] ?? [0, 1e9]

// why a box cannot be saved: blank (empty or no number), whole (a whole
// number is asked for), range, order (a kind that stays useful longer is
// dropped sooner), widen (past the city after the first day of readers is
// over), zero (a list of shares that are all 0). '': it can.
export type BoxWhy = '' | 'blank' | 'whole' | 'range' | 'order' | 'widen' | 'zero'
export type Boxes = Record<string, number | string | null | undefined>
export function boxWhy(flat: Boxes, k: string, ranges: Ranges, whole: string[]): BoxWhy {
  const v = flat[k]
  if (v === '' || v === null || v === undefined || !Number.isFinite(Number(v))) return 'blank'
  const n = Number(v), head = k.split('.')[0]
  if (whole.includes(head) && !Number.isInteger(n)) return 'whole'
  const [lo, hi] = ruleRange(ranges, k)
  if (n < lo || n > hi) return 'range'
  // what the server asks of several numbers together: both boxes say so
  const at = (x: string) => flat[x] === '' || flat[x] === null || flat[x] === undefined ? NaN : Number(flat[x])
  if (k === 'max_days.fast' && n > at('max_days.normal')) return 'order'
  if (k === 'max_days.normal' && (at('max_days.fast') > n || n > at('max_days.ever'))) return 'order'
  if (k === 'max_days.ever' && at('max_days.normal') > n) return 'order'
  if (k === 'trial_widen' && n > at('trial_hours')) return 'widen'
  if ((head === 'books' || head === 'layers') && [0, 1, 2].every(i => at(`${head}.${i}`) === 0)) return 'zero'
  return ''
}
