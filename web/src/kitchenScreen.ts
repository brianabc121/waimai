// The kitchen screen (docs/KITCHEN_SCREEN_DESIGN.md): what it shows and in
// which order, kept free of Vue and the words so the tests read it. The page
// is views/kitchen/KitchenScreen.vue.
import type { Order, OrderItem, OrderVoid } from './types'

// ---- this screen's settings (§11), kept on the device ----

export type FontSize = 'm' | 'l' | 'xl'
// what the screen does (KS1): everything (全能屏), the making of some
// stations (制作屏), or packing, handing over and serving (出餐屏)
export type ScreenKind = 'all' | 'cook' | 'expo'
export interface KsSettings {
  kind: ScreenKind
  // 中 / 大 / 特大 (KS18, KS26)
  font: FontSize
  // columns: 0 is as many as fit
  cols: number
  // 'auto' is the screen's own default: dark for a station's screen, light for the others (Q5)
  theme: 'auto' | 'light' | 'dark'
  // a good's name in the screen's language only, or both (Q4)
  names: 'one' | 'two'
  // taps to mark a line made: 1, or 2 (started first) (KS13, Q3)
  taps: 1 | 2
  // the sounds (KS22, Q10)
  fresh: boolean
  rush: boolean
  void: boolean
  // read out loud as well, by the browser's own voice: off at first (KS22, Q9)
  voice: boolean
}

export const KS_DEFAULTS: KsSettings = { kind: 'all', font: 'l', cols: 0, theme: 'auto', names: 'one', taps: 1, fresh: true, rush: true, void: true, voice: false }

// readSettings makes whatever was kept into settings: a field missing or not
// one of its values is the default; a screen narrower than 1280 starts on 中
// (an iPad, KS26).
export function readSettings(kept: unknown, width = 1920): KsSettings {
  const k = (kept && typeof kept === 'object' ? kept : {}) as Record<string, unknown>
  const one = <T>(v: unknown, ok: readonly T[], d: T): T => ok.includes(v as T) ? v as T : d
  return {
    kind: one(k.kind, ['all', 'cook', 'expo'] as const, 'all'),
    font: one(k.font, ['m', 'l', 'xl'] as const, width < 1280 ? 'm' : KS_DEFAULTS.font),
    cols: one(k.cols, [0, 3, 4, 5, 6], 0),
    theme: one(k.theme, ['auto', 'light', 'dark'] as const, 'auto'),
    names: one(k.names, ['one', 'two'] as const, 'one'),
    taps: one(k.taps, [1, 2] as const, 1),
    fresh: typeof k.fresh === 'boolean' ? k.fresh : true,
    rush: typeof k.rush === 'boolean' ? k.rush : true,
    void: typeof k.void === 'boolean' ? k.void : true,
    voice: k.voice === true,
  }
}

// darkOn: the screen dark, by the setting or by its kind (Q5)
export const darkOn = (s: Pick<KsSettings, 'kind' | 'theme'>) => s.theme === 'dark' || (s.theme === 'auto' && s.kind === 'cook')

// ---- lines and tickets ----

// StationPick: the stations a screen shows (KS1): all, or some; null in the
// list is the lines to make that no station has (没分工位的).
export type StationPick = 'all' | (number | null)[]

// readPick makes what was kept into a pick: an older screen kept one station
// ('none' or its id); a list without a known station is all of them.
export function readPick(kept: unknown, known?: number[]): StationPick {
  const list = kept === 'none' ? [null] : typeof kept === 'number' ? [kept] : Array.isArray(kept) ? kept : []
  const ok = list.filter((v, i): v is number | null => (v === null || (typeof v === 'number' && (!known || known.includes(v)))) && list.indexOf(v) === i)
  return ok.length ? ok : 'all'
}

// live: the lines still in the order and not at the table yet (dine-in).
export const liveLines = (o: Order) => o.items.filter(i => i.prep_status !== 'cancelled' && !i.served_at)
// open: a line the kitchen still has to make.
export const isOpen = (i: OrderItem) => i.needs_prep && (i.prep_status === 'pending' || i.prep_status === 'preparing')

// atStation: whether a line is for the stations picked; null is a line to
// make that no station has.
export function atStation(i: OrderItem, st: StationPick): boolean {
  if (st === 'all') return true
  if (i.station_id === null) return i.needs_prep && st.includes(null)
  return st.includes(i.station_id)
}
export const samePick = (a: StationPick, b: StationPick) => a === 'all' || b === 'all' ? a === b
  : a.length === b.length && a.every(v => b.includes(v))

// ticketLines: the lines a ticket shows on this screen.
export const ticketLines = (o: Order, st: StationPick) => liveLines(o).filter(i => atStation(i, st))

const ms = (s: string | null | undefined) => s ? new Date(s).getTime() : NaN

// timerStart (KS4): a delivery or a pickup counts from when it reached the
// kitchen (accepted; a scheduled order when it is due to start, release_at,
// or when it was accepted after that: the server counts so too), an add-on
// does not start it again; a table from the earliest round still being made
// (the lines given, those of the screen).
export function timerStart(o: Order, lines: OrderItem[]): number {
  if (o.service_type === 'dine_in') {
    const open = lines.filter(isOpen)
    const times = (open.length ? open : lines).map(i => ms(i.kitchen_at ?? i.batch_at)).filter(n => !Number.isNaN(n))
    if (times.length) return Math.min(...times)
    return ms(o.created_at)
  }
  const came = [o.release_at, o.accepted_at].map(ms).filter(n => !Number.isNaN(n))
  return came.length ? Math.max(...came) : ms(o.created_at)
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
// red: 不要 / 少 / 去 / 多 / 加 (and the like), no / less / extra. Not a
// name that only begins with one of them (去骨鸡腿, 多肉葡萄, 加州卷, 加大,
// Extra large): red on those, and nobody looks at the red that matters
// (review 1184f67 F32-25).
const CHANGE = new RegExp('^(不要|不加|不放|少(?!年|林|女|爷|奶)|去(?!骨|壳|殼|核|籽|刺|年)|多(?!肉|多|宝|寶|士|春|拿|力|芒|味|谷|穀|彩|层|層)' +
  '|加(?!州|拿大|多宝|多寶|勒比|大|长|長|厚|宽|寬|吉)|免(?!费|費|洗)|走(?!地|油|马|馬)|别(?!致|样)|[無无](?!骨|刺|籽|核|壳|殼|花果|锡|錫|烟|煙))' +
  '|^(less|extra(?! (large|long|firm|virgin)\\b)|without|hold|add|more)\\b|^no\\b(?!\\.?\\s*\\d)', 'i')
export const changeWord = (s: string) => CHANGE.test(s.trim())

// shared: a note for the whole round or the whole order, not the line's own
export interface Bit { text: string; red: boolean; note?: boolean; allergy?: boolean; shared?: boolean }
export interface BitWords {
  option: (o: { name: string; name_en: string }) => string
  // an extra: "加 珍珠"
  extra: (name: string) => string
}

// ---- allergies (KS8, Q7) ----

// ALLERGY_WORDS: "allergy" in the screen's languages, lower case; a sentence
// with one of them is white on red with ⚠ wherever the kitchen reads it.
export const ALLERGY_WORDS = ['过敏', '過敏', 'allerg', 'alerg', 'аллерг', 'アレルギー', '알레르기', '알러지', 'แพ้', 'dị ứng', 'di ung', 'حساسي', 'ဓာတ်မတည့်', 'អាឡែ']
export const hasAllergy = (s: string) => { const l = s.toLowerCase(); return ALLERGY_WORDS.some(w => l.includes(w)) }
export interface TextPart { text: string; allergy: boolean }
// allergyParts: a note cut into its sentences (at 。；！？ and a new line, not
// at a comma, so "花生，虾过敏" stays one), those of an allergy marked; null
// when none is.
export function allergyParts(s: string): TextPart[] | null {
  if (!hasAllergy(s)) return null
  const out: TextPart[] = []
  // each sentence keeps its mark (no lookbehind: older iPads' Safari has none)
  const pieces = s.match(/[^。；;！!？?\n]+[。；;！!？?\n]*|[。；;！!？?\n]+/g) ?? [s]
  for (const piece of pieces) {
    const allergy = hasAllergy(piece), last = out[out.length - 1]
    if (last && !last.allergy && !allergy) last.text += piece
    else out.push({ text: piece, allergy })
  }
  return out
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
  const all = [...plain, ...extras, ...notes]
  for (const x of all) if (hasAllergy(x.text)) x.allergy = true
  return all
}

// sharedNotes: what was said of a line's whole round and of its whole order,
// as notes of the line, for where it is shown away from its ticket
export const sharedNotes = (it: Pick<OrderItem, 'round_tags'>, order: string): Bit[] =>
  [...it.round_tags ?? [], order.trim()].filter(Boolean).map(text => ({ text, red: true, note: true, shared: true, ...(hasAllergy(text) ? { allergy: true } : {}) }))

// ---- the summary under the tickets (KS19, KS21) ----

// summary counts the servings still to make, by good, most first: the lines
// given are those of the tickets on the screen.
export function summary(lines: OrderItem[], name: (i: OrderItem) => string): { name: string; qty: number }[] {
  const by = new Map<string, number>()
  for (const i of lines) if (isOpen(i)) by.set(name(i), (by.get(name(i)) ?? 0) + i.qty)
  return [...by].map(([n, qty]) => ({ name: n, qty })).sort((a, b) => b.qty - a.qty || a.name.localeCompare(b.name))
}

// cards of the summary view and the breakdown of one good (KS19, KS20):
// the same good with the same choices together, a line with a note of its
// own on its own row (not merged, so it is not missed), those of rounds or
// orders with the same note together, each row with the tickets it comes
// from; most first, the longest waiting first on a tie.
export interface DayRef { order: number; label: string; qty: number; started: boolean }
export interface DayRow { label: string; red: boolean; allergy: boolean; qty: number; refs: DayRef[] }
export interface DayCard { name: string; qty: number; since: number; rows: DayRow[] }
export interface DayTicket { o: Order; lines: OrderItem[]; start: number }
export interface DayWords { name: (i: OrderItem) => string; label: (o: Order) => string; bits: (i: OrderItem, o: Order) => Bit[] }
export function allDay(tks: DayTicket[], w: DayWords): DayCard[] {
  const cards = new Map<string, DayCard>()
  for (const k of tks) for (const i of k.lines) {
    if (!isOpen(i)) continue
    const name = w.name(i), bits = w.bits(i, k.o)
    const label = bits.map(b => b.note ? '✎' + b.text : b.text).join(' '), red = bits.some(b => b.note || b.red)
    let c = cards.get(name)
    if (!c) cards.set(name, c = { name, qty: 0, since: k.start, rows: [] })
    c.qty += i.qty
    c.since = Math.min(c.since, k.start)
    let row = c.rows.find(x => x.label === label && !bits.some(b => b.note && !b.shared))
    if (!row) c.rows.push(row = { label, red, allergy: bits.some(b => b.allergy), qty: 0, refs: [] })
    row.qty += i.qty
    const ref = row.refs.find(x => x.order === k.o.id)
    if (ref) { ref.qty += i.qty; ref.started ||= i.prep_status === 'preparing' }
    else row.refs.push({ order: k.o.id, label: w.label(k.o), qty: i.qty, started: i.prep_status === 'preparing' })
  }
  const list = [...cards.values()]
  for (const c of list) c.rows.sort((a, b) => b.qty - a.qty || Number(a.red) - Number(b.red))
  return list.sort((a, b) => b.qty - a.qty || a.since - b.since || a.name.localeCompare(b.name))
}

// sameOrder: on a screen of some stations, what else the order has (KS13
// 同单还有): the lines still to make elsewhere by station, and those made.
export function sameOrder(o: Order, st: StationPick): { open: { station: number | null; lines: OrderItem[] }[]; made: OrderItem[] } {
  const open: { station: number | null; lines: OrderItem[] }[] = [], made: OrderItem[] = []
  if (st === 'all') return { open, made }
  for (const i of liveLines(o)) {
    if (!i.needs_prep || atStation(i, st)) continue
    if (i.prep_status === 'ready') { made.push(i); continue }
    const g = open.find(x => x.station === i.station_id)
    if (g) g.lines.push(i); else open.push({ station: i.station_id, lines: [i] })
  }
  return { open, made }
}

// recallable (KS14): tickets this screen made last and still in the store:
// every line of it here made, the order not packed (a table's lines not
// served); the latest first, at most 10.
export function recallable(orders: Order[], st: StationPick, max = 10): { o: Order; lines: OrderItem[]; at: number }[] {
  const out: { o: Order; lines: OrderItem[]; at: number }[] = []
  for (const o of orders) {
    if (o.acceptance_status !== 'accepted') continue
    if (o.service_type !== 'dine_in' && o.packing_status !== 'waiting_items' && o.packing_status !== 'ready_to_pack') continue
    const lines = liveLines(o).filter(i => i.needs_prep && atStation(i, st))
    if (!lines.length || lines.some(i => i.prep_status !== 'ready')) continue
    const at = Math.max(...lines.map(i => ms(i.ready_at)).filter(n => !Number.isNaN(n)), 0)
    out.push({ o, lines, at })
  }
  return out.sort((a, b) => b.at - a.at || b.o.id - a.o.id).slice(0, max)
}

// ---- what is new to a screen (§9, KS22) ----

// goneHere: a cancelled order this screen has to say so of: something of it
// was made here or, on a screen with the pass, nothing of it was to be made
// at all (two cans, packed there).
export const goneHere = (o: Order, st: StationPick, pass: boolean) => o.acceptance_status === 'cancelled'
  && (o.items.some(i => i.needs_prep && atStation(i, st)) || (pass && !o.items.some(i => i.needs_prep)))
// voidHere: a good taken off after it was started is said on the screens of
// its station, and on every screen when no screen is that station's: it had
// none, or the station is closed (active: the stations open now).
export const voidHere = (v: OrderVoid, st: StationPick, active: number[]) =>
  st === 'all' || v.station_id === null || v.station_id === undefined || st.includes(v.station_id) || !active.includes(v.station_id)
export const unackedVoids = (orders: Order[]) => orders.flatMap(o => (o.voids ?? []).filter(v => v.needs_ack && !v.ack_at).map(v => ({ o, v })))

// what a new order is: a new one (a table's every round), more on one it has,
// or one sent back to be made again
export type FreshKind = 'new' | 'add' | 'back'
export interface News { fresh: { o: Order; kind: FreshKind }[]; rush: { key: string; o: Order; it: OrderItem }[]; voids: { o: Order; v: OrderVoid }[]; gone: Order[] }

// listener tells what a screen has not been told of yet, board after board.
// It remembers every line, rush, void and cancelled order of the store,
// whichever stations the screen shows: picking other stations tells nothing
// again, and neither does a line made and taken back (review 1184f67 F32-3).
// What is new is counted by the line, so that a table's next round and an
// add-on are told like an order of their own, and an order sent back to the
// kitchen once each time (F32-4, brian 2027-01-01); a line moved here from
// another station too. On a screen with the pass so are goods that need no
// making once nothing holds them back (F32-16). The first board is only
// remembered.
export function listener() {
  let first = true
  const met = new Set<number>(), lines = new Map<number, number | null>(), backs = new Set<string>(), rushes = new Set<string>(), voids = new Set<number>(), gone = new Set<number>()
  return (orders: Order[], st: StationPick, pass: boolean, active: number[]): News => {
    const news: News = { fresh: [], rush: [], voids: [], gone: [] }
    for (const o of orders) {
      if (o.acceptance_status === 'cancelled') {
        if (!gone.has(o.id) && goneHere(o, st, pass)) news.gone.push(o)
        gone.add(o.id)
      }
      if (o.acceptance_status !== 'accepted') continue
      const live = liveLines(o), waits = o.service_type !== 'dine_in' && live.some(isOpen)
      let added = false, moved = false
      for (const i of live) {
        const here = i.needs_prep ? isOpen(i) && atStation(i, st) : pass && !waits
        if (here && !lines.has(i.id)) added = true
        else if (here && lines.get(i.id) !== i.station_id && !atStation({ ...i, station_id: lines.get(i.id) ?? null }, st)) moved = true
        lines.set(i.id, i.station_id)
        if (!i.rush_at) continue
        const key = `${i.id}:${i.rush_at}`
        if (!rushes.has(key) && isOpen(i) && atStation(i, st)) news.rush.push({ key, o, it: i })
        rushes.add(key)
      }
      const back = o.sent_back?.to === 'kitchen' ? `${o.id}:${o.sent_back.at}` : ''
      const again = !!back && !backs.has(back) && live.some(i => isOpen(i) && atStation(i, st))
      if (back) backs.add(back)
      if (added || moved || again) news.fresh.push({ o, kind: again ? 'back' : added && met.has(o.id) && o.service_type !== 'dine_in' ? 'add' : 'new' })
      met.add(o.id)
    }
    for (const x of unackedVoids(orders)) {
      if (!voids.has(x.v.id) && voidHere(x.v, st, active)) news.voids.push(x)
      voids.add(x.v.id)
    }
    if (!first) return news
    first = false
    return { fresh: [], rush: [], voids: [], gone: [] }
  }
}

// ---- the packing counter's screen (§10) ----

export type Dot = 'todo' | 'doing' | 'done'
// stationDots (KS23): a dot for each station the order has lines at: grey
// none started, yellow some started or made, green all made.
export function stationDots(o: Order, stations: number[]): { station: number | null; dot: Dot }[] {
  const lines = liveLines(o).filter(i => i.needs_prep)
  const at = [...stations.filter(id => lines.some(i => i.station_id === id)), ...(lines.some(i => i.station_id === null) ? [null] : [])]
  return at.map(station => {
    const mine = lines.filter(i => i.station_id === station)
    const dot: Dot = mine.every(i => i.prep_status === 'ready') ? 'done' : mine.some(i => i.prep_status !== 'pending') ? 'doing' : 'todo'
    return { station, dot }
  })
}

// what the packer ticked and the bags so far, by order, for the manifest it was done on
export type Checks = Record<number, { manifest: number; ticked: Set<number>; bags: number }>

// expoColumns (KS23–KS25): a delivery or a pickup waits for its goods, then
// is packed, then handed over; a table's goods made wait to be served, the
// tables that were rushed first.
export function expoColumns(orders: Order[]) {
  const mine = orders.filter(o => o.acceptance_status === 'accepted')
  const away = mine.filter(o => o.service_type !== 'dine_in')
  return {
    wait: away.filter(o => o.packing_status === 'waiting_items'),
    pack: away.filter(o => o.packing_status === 'ready_to_pack'),
    hand: away.filter(o => o.packing_status === 'packed'),
    serve: mine.filter(o => o.service_type === 'dine_in' && liveLines(o).some(i => i.prep_status === 'ready'))
      .map(o => ({ o, rush: Math.min(...liveLines(o).filter(i => i.prep_status === 'ready' && i.rush_at).map(i => ms(i.rush_at))) }))
      .sort((a, b) => a.rush === b.rush ? 0 : a.rush - b.rush).map(x => x.o),
  }
}

// nextAfter: where a tap on 超时 goes: the next place with a late ticket
// after this one, from the top again past the last (KS17; review 1184f67
// F32-18: from page 2 it went back to page 1, never on to page 3).
export function nextAfter(places: number[], now: number): number | undefined {
  const all = [...new Set(places)].sort((a, b) => a - b)
  return all.find(p => p > now) ?? all[0]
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

// ---- read out loud (KS22, Q9) ----

// the voice of the screen's language: its language as a browser's voices
// name it, and the closest voice the device has (null when it has none)
export const VOICE_LANG: Record<string, string> = {
  zh: 'zh-CN', 'zh-Hant': 'zh-TW', en: 'en-US', th: 'th-TH', vi: 'vi-VN', fr: 'fr-FR',
  ar: 'ar-SA', es: 'es-ES', ru: 'ru-RU', ja: 'ja-JP', my: 'my-MM', km: 'km-KH',
}
export function pickVoice<V extends { lang: string }>(voices: V[], lang: string): V | null {
  const want = (VOICE_LANG[lang] ?? lang).toLowerCase()
  const norm = (v: V) => v.lang.toLowerCase().replace('_', '-')
  const head = want.split('-')[0]
  // Traditional Chinese: Taiwan's or Hong Kong's, never the Mainland's
  const near = want === 'zh-tw' ? ['zh-tw', 'zh-hk', 'zh-hant'] : want === 'zh-cn' ? ['zh-cn', 'zh-sg', 'zh-hans', 'zh'] : [want]
  for (const n of near) { const v = voices.find(x => norm(x) === n); if (v) return v }
  if (head === 'zh') return null
  return voices.find(x => norm(x).split('-')[0] === head) ?? null
}
// spoken: a number as said, without the "#" a screen writes before it
export const spokenNo = (label: string) => label.replace(/^#\s*/, '')
