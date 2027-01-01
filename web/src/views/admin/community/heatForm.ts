// The small sums behind the heat's page (docs/PLAZA_RECO_DESIGN.md §12.2–12.4;
// the page is docs/PLAZA_HEAT_DESIGN.md §9's), with nothing of the page in
// them, so they are tested by themselves (tests/review_r12_b8.test.mjs).

// a tier: how far it reaches (km further than a city's circle, the country,
// everywhere), where it starts (auto: worked out every night, the top pct in a
// hundred and never below floor; else at heat), how many people it asks for
interface Tier { scope: 'km' | 'country' | 'world'; km?: number; auto?: boolean; pct?: number; floor?: number; heat?: number; people: number; gate: 'auto' | 'review' }
interface Rules {
  points: Record<string, number>; half_hours: number; window_days: number; new_factor: number; fan_factor: number; far_factor: number
  q_min: number; q_max: number; q_pad: number; q_views: number; base_default: number; neg_cap: number
  tiers: Tier[]; near_km: number; step_views: number; step_min: number; stop_days: number; rank_min: number
  far_max: number; new_share: number; gamed_days: number
  countries: Record<string, { tiers?: Tier[] }>
  surge_people: number; surge_cold: number; mutual_people: number; mutual_share: number
}

// blank: a box of numbers with no number in it (v-model.number leaves '')
export const blank = (v: unknown): boolean => typeof v !== 'number' || !Number.isFinite(v)

// tierBoxes are the boxes of a tier that count as it stands: no distance for
// the whole country or everywhere, a heat or the two numbers of the night.
export const tierBoxes = (x: Tier): unknown[] => [...(x.scope === 'km' ? [x.km] : []), ...(x.auto ? [x.pct, x.floor] : [x.heat]), x.people]

// blanks counts the boxes of the rules that were emptied. They went out as
// 0, and 0 switches most of them off: a like worth nothing, no look at new
// customers, while the page said "saved" (review d70f746 F06…F09b-8). A box
// that does not count now (a share where nobody is looked for) may be empty.
export function blanks(r: Rules): number {
  const table = (list: Tier[]) => list.flatMap(tierBoxes)
  const all: unknown[] = [...Object.values(r.points), r.half_hours, r.window_days, r.new_factor, r.fan_factor, r.far_factor,
    r.q_min, r.q_max, r.q_pad, r.q_views, r.base_default, r.neg_cap, r.near_km, r.step_views, r.step_min, r.stop_days, r.rank_min,
    r.far_max, r.new_share, r.gamed_days, r.surge_people, r.mutual_people,
    ...(r.surge_people ? [r.surge_cold] : []), ...(r.mutual_people ? [r.mutual_share] : []),
    ...table(r.tiers), ...Object.values(r.countries).flatMap(c => table(c.tiers ?? []))]
  return all.filter(blank).length
}

// What each box may be: the server's own bounds (HeatRules.check in
// internal/app/post_heat.go). A number past them was taken by the page and
// refused by the server in English (review bea0966 F30b-14).
export const HEAT_RANGE: Record<string, [number, number]> = {
  points: [0, 20], 'points.dislike': [-20, 0], 'points.report': [-50, 0],
  half_hours: [1, 720], window_days: [1, 30], new_factor: [0, 1], fan_factor: [0, 1], far_factor: [1, 3],
  q_min: [0.1, 1], q_max: [1, 5], q_pad: [0, 1000], q_views: [0, 10000], base_default: [0.01, 10], neg_cap: [0, 100],
  near_km: [1, 5000], step_views: [0, 100000], step_min: [0, 1], stop_days: [1, 3650], rank_min: [1, 10000000],
  far_max: [0, 3], new_share: [0, 100], gamed_days: [1, 365],
  surge_people: [0, 100000], surge_cold: [0, 100], mutual_people: [0, 100000], mutual_share: [0, 100],
}
export const TIER_RANGE = { km: [1, 5000], pct: [1, 99], floor: [1, 1000000], heat: [1, 1000000], people: [0, 100000] } as Record<string, [number, number]>
const past = (v: unknown, range: [number, number]) => typeof v === 'number' && Number.isFinite(v) && (v < range[0] || v > range[1])
export const heatRange = (k: string): [number, number] => HEAT_RANGE[k] ?? HEAT_RANGE[k.split('.')[0]] ?? [0, 1e9]
// badHeat: a box of the rules that cannot be saved as it stands (empty, or
// past what it may be); badTier: one of a tier's
export const badHeat = (r: Rules, k: string): boolean => {
  const [head, kind] = k.split('.')
  const v = kind ? r.points[kind] : (r as unknown as Record<string, unknown>)[head]
  return blank(v) || past(v, heatRange(k))
}
export const badTier = (x: Tier, k: 'km' | 'pct' | 'floor' | 'heat' | 'people'): boolean => blank(x[k]) || past(x[k], TIER_RANGE[k])

// pastRange counts the boxes with a number that is past what it may be (the
// empty ones are blanks'; one that does not count now is let be).
export function pastRange(r: Rules): number {
  let n = 0
  for (const [k, v] of Object.entries(r.points)) if (past(v, heatRange('points.' + k))) n++
  for (const k of Object.keys(HEAT_RANGE)) {
    if (k.startsWith('points') || (k === 'surge_cold' && !r.surge_people) || (k === 'mutual_share' && !r.mutual_people)) continue
    if (past((r as unknown as Record<string, unknown>)[k], HEAT_RANGE[k])) n++
  }
  for (const x of [...r.tiers, ...Object.values(r.countries).flatMap(c => c.tiers ?? [])]) {
    for (const k of [...(x.scope === 'km' ? ['km'] : []), ...(x.auto ? ['pct', 'floor'] : ['heat']), 'people']) if (past(x[k as 'km'], TIER_RANGE[k])) n++
  }
  return n
}

// tierOrder is the first tier that does not reach further, or does not ask
// for more, than the one before it: 0 when all do (the server's
// checkHeatTiers). A row with an empty box is not judged yet.
const SCOPE_RANK = { km: 0, country: 1, world: 2 }
export function tierOrder(tiers: Tier[]): number {
  for (let i = 1; i < tiers.length; i++) {
    const x = tiers[i], last = tiers[i - 1]
    if (tierBoxes(x).some(blank) || tierBoxes(last).some(blank)) continue
    const further = SCOPE_RANK[x.scope] > SCOPE_RANK[last.scope] || (x.scope === 'km' && last.scope === 'km' && (x.km ?? 0) > (last.km ?? 0))
    const more = x.people >= last.people && (x.auto && last.auto ? (x.pct ?? 0) < (last.pct ?? 0) && (x.floor ?? 0) >= (last.floor ?? 0)
      : !x.auto && !last.auto ? (x.heat ?? 0) > (last.heat ?? 0)
        : x.auto ? (x.floor ?? 0) >= (last.heat ?? 0) : (x.heat ?? 0) >= (last.floor ?? 0))
    if (!further || !more) return i + 1
  }
  return 0
}

// autoPct is the share a tier given back to the night starts from: half of
// the nearest one above it that the night works out too, as a new tier's is
// (15 − 5 for each row gave the third the second's own, and was refused:
// review bea0966 F30b-23). 0: the one above has the least there is, and no
// tier below it can be the night's (review 1184f67 F26a-14).
export function autoPct(tiers: Tier[], i: number): number {
  for (let j = i - 1; j >= 0; j--) if (tiers[j].auto && (tiers[j].pct ?? 0) > 0) return Math.floor(tiers[j].pct! / 2)
  return Math.max(1, 15 - i * 5)
}

// typedSince is what a form shows once its saving came back: what the
// server has now, and over it every number changed while it was saving
// (sent: the form as it went out; now: as it is). What was typed meanwhile
// was thrown away (review bea0966 F30b-25).
export function typedSince<T>(now: T, sent: T, got: T): T {
  const plain = (v: unknown): v is Record<string, unknown> => !!v && typeof v === 'object' && !Array.isArray(v)
  const same = (a: unknown, b: unknown) => JSON.stringify(a) === JSON.stringify(b)
  if (same(now, sent)) return got
  if (!plain(now) || !plain(sent) || !plain(got)) return now
  const out: Record<string, unknown> = { ...got }
  for (const k of Object.keys(now)) if (!same(now[k], sent[k])) out[k] = k in got ? typedSince(now[k], sent[k], got[k]) : now[k]
  return out as T
}

// lastPart is the last part of an address pasted from the browser, or what
// was typed when it is no address: /u/abc123/?lang=zh is abc123 (review
// bea0966 F30b-18).
export function lastPart(v: string): string {
  const s = v.trim().replace(/[?#].*$/, '').replace(/\/+$/, '').replace(/^.*\//, '')
  try { return decodeURIComponent(s) } catch { return s }
}

// fullDays are the last n days that are over: the server's list ends with
// today, and a morning's few counted as a whole day's (review bea0966 F30b-17).
export const fullDays = <T>(days: T[], n: number): T[] => days.slice(0, -1).slice(-n)

// tiersOf are the tiers a country's posts go by: its own table when it has
// one (the server's HeatRules.in). A post's tier was read off the platform's
// (F06…F09b-6).
export function tiersOf(r: { tiers: Tier[]; countries?: Record<string, { tiers?: Tier[] }> }, country: string): Tier[] {
  const own = r.countries?.[country]?.tiers
  return own?.length ? own : r.tiers
}

// What a push by hand offers (RC27): 周边 (near: the rules' kilometres), the
// other distances of the table, 全国 and 各地. pushKms are those distances;
// 周边 is always there, so a push never starts at a blank box (F06…F09b-4).
// pushValue and pushOf are a choice as the select's value and back.
export interface Push { scope: 'near' | 'km' | 'country' | 'world'; km: number }
export const pushKms = (tiers: Tier[], nearKm: number) =>
  [...new Set(tiers.filter(x => x.scope === 'km' && (x.km ?? 0) > 0 && x.km !== nearKm).map(x => x.km as number))].sort((a, b) => a - b)
export const pushValue = (p: Push): string => p.scope === 'km' ? `km:${p.km}` : p.scope
export function pushOf(v: string): Push {
  if (v === 'country' || v === 'world') return { scope: v, km: 0 }
  const km = v.startsWith('km:') ? Number(v.slice(3)) : 0
  return Number.isInteger(km) && km > 0 ? { scope: 'km', km } : { scope: 'near', km: 0 }
}

// tierStart is the heat a tier starts at today: the night's number for one
// worked out every night (its floor until a night has), its own otherwise.
export function tierStart(x: Tier, cut: number | undefined): number {
  return x.auto ? (cut && cut > 0 ? cut : x.floor ?? 0) : x.heat ?? 0
}

// handDays are the days a push or a stay may last to, by the clock here:
// tomorrow to the 29th day from now. It lasts to the end of its day, and the
// server takes no time later than 30 days from now: the 30th day was offered
// and always refused, and before 8 in the morning in Manila both were a day
// off (F06…F09b-3).
export function handDays(now: Date): { min: string; max: string } {
  const day = (n: number) => {
    const d = new Date(now.getFullYear(), now.getMonth(), now.getDate() + n)
    return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`
  }
  return { min: day(1), max: day(29) }
}
