// The kitchen screen (docs/KITCHEN_SCREEN_DESIGN.md): what it shows and in
// which order, kept free of Vue and the words so the tests read it. The page
// is views/kitchen/KitchenScreen.vue.
import type { Order, OrderItem } from './types'

// ---- this screen's settings (§11), kept on the device ----

export type FontSize = 'm' | 'l' | 'xl'
export interface KsSettings {
  // 中 / 大 / 特大 (KS18, KS26)
  font: FontSize
  // columns: 0 is as many as fit
  cols: number
  // 'auto' is the screen's own default: light for the all-in-one screen (Q5)
  theme: 'auto' | 'light' | 'dark'
  // a good's name in the screen's language only, or both (Q4)
  names: 'one' | 'two'
  // taps to mark a line made: 1, or 2 (started first) (KS13, Q3)
  taps: 1 | 2
  // the sounds (KS22, Q10)
  fresh: boolean
  rush: boolean
  void: boolean
}

export const KS_DEFAULTS: KsSettings = { font: 'l', cols: 0, theme: 'auto', names: 'one', taps: 1, fresh: true, rush: true, void: true }

// readSettings makes whatever was kept into settings: a field missing or not
// one of its values is the default; a screen narrower than 1280 starts on 中
// (an iPad, KS26).
export function readSettings(kept: unknown, width = 1920): KsSettings {
  const k = (kept && typeof kept === 'object' ? kept : {}) as Record<string, unknown>
  const one = <T>(v: unknown, ok: readonly T[], d: T): T => ok.includes(v as T) ? v as T : d
  return {
    font: one(k.font, ['m', 'l', 'xl'] as const, width < 1280 ? 'm' : KS_DEFAULTS.font),
    cols: one(k.cols, [0, 3, 4, 5, 6], 0),
    theme: one(k.theme, ['auto', 'light', 'dark'] as const, 'auto'),
    names: one(k.names, ['one', 'two'] as const, 'one'),
    taps: one(k.taps, [1, 2] as const, 1),
    fresh: typeof k.fresh === 'boolean' ? k.fresh : true,
    rush: typeof k.rush === 'boolean' ? k.rush : true,
    void: typeof k.void === 'boolean' ? k.void : true,
  }
}

// ---- lines and tickets ----

export type StationPick = 'all' | 'none' | number

// live: the lines still in the order and not at the table yet (dine-in).
export const liveLines = (o: Order) => o.items.filter(i => i.prep_status !== 'cancelled' && !i.served_at)
// open: a line the kitchen still has to make.
export const isOpen = (i: OrderItem) => i.needs_prep && (i.prep_status === 'pending' || i.prep_status === 'preparing')

// atStation: whether a line is for the station picked; "none" is a line to
// make that no station has.
export function atStation(i: OrderItem, st: StationPick): boolean {
  if (st === 'all') return true
  if (st === 'none') return i.needs_prep && i.station_id === null
  return i.station_id === st
}

// ticketLines: the lines a ticket shows on this screen.
export const ticketLines = (o: Order, st: StationPick) => liveLines(o).filter(i => atStation(i, st))

const ms = (s: string | null | undefined) => s ? new Date(s).getTime() : NaN

// timerStart (KS4): a delivery or a pickup counts from when it reached the
// kitchen (accepted; a scheduled order when it is due to start, release_at),
// an add-on does not start it again; a table from the earliest round still
// being made (the lines given, those of the screen).
export function timerStart(o: Order, lines: OrderItem[]): number {
  if (o.service_type === 'dine_in') {
    const open = lines.filter(isOpen)
    const times = (open.length ? open : lines).map(i => ms(i.kitchen_at ?? i.batch_at)).filter(n => !Number.isNaN(n))
    if (times.length) return Math.min(...times)
    return ms(o.created_at)
  }
  for (const s of [o.release_at, o.accepted_at, o.created_at]) {
    const n = ms(s)
    if (!Number.isNaN(n)) return n
  }
  return Date.now()
}

export type Tone = 'ok' | 'warn' | 'late'
// tone (KS3): yellow from two thirds of the store's cooking target, red past
// it (the progress page's rule, timerClass, by the second).
export function tone(elapsedMs: number, targetMin: number): Tone {
  const s = Math.max(0, elapsedMs) / 1000, target = targetMin * 60
  if (s > target) return 'late'
  if (s * 3 >= target * 2) return 'warn'
  return 'ok'
}

// clock writes minutes:seconds, "14:05"; past 100 minutes the minutes only.
export function clock(elapsedMs: number): string {
  const s = Math.max(0, Math.floor(elapsedMs / 1000))
  const m = Math.floor(s / 60)
  if (m >= 100) return `${m}′`
  return `${String(m).padStart(2, '0')}:${String(s % 60).padStart(2, '0')}`
}

// rushedAt: the earliest rush of a line still to make on this screen.
export function rushedAt(lines: OrderItem[]): number | null {
  const r = lines.filter(i => isOpen(i) && i.rush_at).map(i => ms(i.rush_at)).filter(n => !Number.isNaN(n))
  return r.length ? Math.min(...r) : null
}

export interface SortKey { id: number; cancelled: boolean; rush: number | null; start: number; seq: number }
// byDue (KS15): cancelled ones first (stop making them), then the rushed by
// when they were rushed, then by when they are due (one target for the
// store, so by when their timer started), then by the day's number.
export function byDue(a: SortKey, b: SortKey): number {
  if (a.cancelled !== b.cancelled) return a.cancelled ? -1 : 1
  if ((a.rush === null) !== (b.rush === null)) return a.rush === null ? 1 : -1
  if (a.rush !== null && b.rush !== null && a.rush !== b.rush) return a.rush - b.rush
  if (a.start !== b.start) return a.start - b.start
  return a.seq - b.seq || a.id - b.id
}

// ---- how a line reads (KS6, KS7) ----

// changeWord: a choice that asks for something other than the usual is in
// red: 不要 / 少 / 去 / 多 / 加 (and the like), no / less / extra.
const CHANGE = /^(不要|不加|不放|少|去|多|加|免|走|别|無|无)|^(no|less|extra|without|hold|add|more)\b/i
export const changeWord = (s: string) => CHANGE.test(s.trim())

export interface Bit { text: string; red: boolean; note?: boolean }
export interface BitWords {
  option: (o: { name: string; name_en: string }) => string
  // an extra: "加 珍珠"
  extra: (name: string) => string
}

// lineBits: what was chosen with a line, the values only ("中辣", not
// "辣度 中辣"): specs and tags first, extras after, the notes last (the order
// itemRows.ts keeps); a change and a note in red, a note marked as one.
export function lineBits(it: Pick<OrderItem, 'options' | 'note' | 'note_tags'>, w: BitWords): Bit[] {
  const plain: Bit[] = [], extras: Bit[] = [], notes: Bit[] = []
  for (const o of it.options) {
    const name = w.option(o)
    if (o.topping) {
      const q = o.qty ?? 1
      extras.push({ text: w.extra(q > 1 && !name.endsWith(` ×${q}`) ? `${name} ×${q}` : name), red: true })
    } else plain.push({ text: name, red: changeWord(name) })
  }
  for (const x of it.note_tags ?? []) {
    if (x.note) notes.push({ text: x.name, red: true, note: true })
    else plain.push({ text: x.name, red: changeWord(x.name) })
  }
  if (it.note?.trim()) notes.push({ text: it.note.trim(), red: true, note: true })
  return [...plain, ...extras, ...notes]
}

// ---- the summary under the tickets (KS19, KS21) ----

// summary counts the servings still to make, by good, most first: the lines
// given are those of the tickets on the screen.
export function summary(lines: OrderItem[], name: (i: OrderItem) => string): { name: string; qty: number }[] {
  const by = new Map<string, number>()
  for (const i of lines) if (isOpen(i)) by.set(name(i), (by.get(name(i)) ?? 0) + i.qty)
  return [...by].map(([n, qty]) => ({ name: n, qty })).sort((a, b) => b.qty - a.qty || a.name.localeCompare(b.name))
}

// ---- columns (KS18) ----

export const COL_GAP = 12
const MIN_COL: Record<FontSize, number> = { m: 290, l: 330, xl: 410 }
// columns: as many as fit (1920 wide on 大 is 5, an iPad on 中 is 3), or the
// number set.
export function columns(width: number, font: FontSize, set: number): number {
  if (set) return set
  return Math.max(1, Math.min(8, Math.floor((width + COL_GAP) / (MIN_COL[font] + COL_GAP))))
}
