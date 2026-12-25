// The small sums behind the heat's page (docs/PLAZA_HEAT_DESIGN.md §9), with
// nothing of the page in them, so they are tested by themselves
// (tests/heatform.test.mjs).

interface Tier { heat: number; km: number; all?: boolean; gate: 'auto' | 'review' }
interface Rules {
  points: Record<string, number>; window_days: number; new_factor: number; tiers: Tier[]; far_max: number; new_share: number; gamed_days: number
  countries: Record<string, { tiers?: Tier[] }>
  surge_people: number; surge_cold: number; mutual_people: number; mutual_share: number
}

// blank: a box of numbers with no number in it (v-model.number leaves '')
export const blank = (v: unknown): boolean => typeof v !== 'number' || !Number.isFinite(v)

// blanks counts the boxes of the rules that were emptied. They went out as
// 0, and 0 switches most of them off: a like worth nothing, no look at new
// customers, while the page said "saved" (review d70f746 F06…F09b-8). A box
// that does not count now (a share where nobody is looked for) may be empty.
export function blanks(r: Rules): number {
  const table = (list: Tier[]) => list.flatMap(x => x.all ? [x.heat] : [x.heat, x.km])
  const all: unknown[] = [...Object.values(r.points), r.window_days, r.new_factor, r.far_max, r.new_share, r.gamed_days, r.surge_people, r.mutual_people,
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

// pushKms are the distances a push by hand offers besides the whole country,
// and firstPush the one it starts at: always one that is offered. A table
// with none left the box blank and pushed 100 km all the same (F06…F09b-4).
export const pushKms = (tiers: Tier[]) => [...new Set(tiers.filter(x => !x.all && x.km > 0).map(x => x.km))].sort((a, b) => a - b)
export function firstPush(tiers: Tier[]): { km: number; all: boolean } {
  const first = tiers[0], kms = pushKms(tiers)
  const km = first && !first.all && kms.includes(first.km) ? first.km : kms[0]
  return km ? { km, all: false } : { km: 0, all: true }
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
