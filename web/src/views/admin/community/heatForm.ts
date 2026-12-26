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
