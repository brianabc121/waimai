// The forwarder's page, "先估价" (docs/PARCEL_DESIGN.md §23): which price each
// line shows for the weight the customer picked, and which line is the
// cheapest and which the quickest. Every amount is the server's: a line's
// reference prices (lineRefs: 1, 2, 5 and 10 kg; 0.1, 0.5 and 1 m³ by
// volume) or its quote for a parcel the customer describes (QuoteParcelStore,
// the comparison's own function). Nothing here works out money: it picks a
// number the server sent and compares numbers. No imports, so node runs the
// tests on it (web/tests/parcelpick.test.mjs).

// the weights a customer can tap, in grams: the reference prices the server sends
export const WEIGHTS = [1000, 2000, 5000, 10000]

export interface PickRef { g?: number; cc?: number; total: number }
export interface PickLine {
  id: number; days_min: number; days_max: number; plan: { calc: string }; refs?: PickRef[]
  stats?: { count: number; median?: number; on_time?: number }
}
export interface PickQuote {
  line_id: number; charge_g: number; cc?: number; box_cc?: number; total: number; too_big?: boolean
  // the box's volume weight on the line, which of the two weights counts, and
  // whether the line's least weight raised it (LineQuote, internal/app/parcel_market.go)
  volume_g?: number; by?: string; least?: boolean
}
export interface PickRow {
  id: number
  // the estimate to show, null when the line has none for this parcel
  total: number | null
  // what the server priced: grams (by weight) or cubic centimetres (by
  // volume), and the box's own volume before the line's least
  chargeG?: number; cc?: number; boxCC?: number
  // which weight the charged one comes from ("volume" or "weight"), and that it is the line's least
  by?: string; least?: boolean
  // a line by volume without a size: its smallest reference ("0.1 m³ 约 ₱900 起")
  from?: PickRef
  byVolume: boolean
  // the line will not take a box this heavy or this big
  tooBig: boolean
  cheapest: boolean; fastest: boolean
}

// pickRows: the lines priced at the weight tapped (g, from WEIGHTS), or by
// the server's quote for the parcel the customer described. sized: the
// customer gave the three sides (the quote's "sized"). Without them a line
// by volume has no estimate of this parcel: the server prices the box as 1 cm
// a side, which is only the line's least, and that read "about ₱90" with the
// "cheapest" mark for 20 kg of nobody knows what size (review 21f1e0c
// F08+F09a+F09b-4). It shows its reference price, as when a weight is tapped.
// out: lines that do not take what the customer sends; they keep their price
// and are neither the cheapest nor the quickest of anything.
export function pickRows(lines: PickLine[], g: number, quotes?: PickQuote[] | null, sized = true, out: number[] = []): PickRow[] {
  const rows: PickRow[] = lines.map(l => {
    const byVolume = l.plan.calc === 'volume'
    const row: PickRow = { id: l.id, total: null, byVolume, tooBig: false, cheapest: false, fastest: false }
    if (quotes) {
      const q = quotes.find(x => x.line_id === l.id)
      if (!q) return row
      if (q.too_big) { row.tooBig = true; row.chargeG = q.charge_g; row.cc = q.cc; row.boxCC = q.box_cc; return row }
      if (byVolume && !sized) { row.from = l.refs?.find(r => r.cc); return row }
      row.chargeG = q.charge_g; row.cc = q.cc; row.boxCC = q.box_cc; row.by = q.by; row.least = q.least
      row.total = q.total
      return row
    }
    if (byVolume) {
      row.from = l.refs?.find(r => r.cc)
      return row
    }
    const r = l.refs?.find(x => x.g === g)
    if (r) { row.total = r.total; row.chargeG = g } else row.tooBig = true
    return row
  })
  const priced = rows.filter(r => r.total != null && !out.includes(r.id))
  if (priced.length < 2) return rows
  // the cheapest: only when some other line costs more (ties: the first)
  const low = Math.min(...priced.map(r => r.total!))
  if (priced.some(r => r.total! > low)) priced.find(r => r.total === low)!.cheapest = true
  // the quickest: the fewest days at most, then at least; only when some other is slower
  const byId = new Map(lines.map(l => [l.id, l]))
  const key = (r: PickRow) => { const l = byId.get(r.id)!; return l.days_max * 1000 + l.days_min }
  const fast = Math.min(...priced.map(key))
  if (priced.some(r => key(r) > fast)) priced.find(r => key(r) === fast)!.fastest = true
  return rows
}

// topLine: the line the header's numbers speak for, the one with real times
// (20 shipments or more) that shipped the most; null when none has.
export function topLine<T extends PickLine>(lines: T[]): T | null {
  let best: T | null = null
  for (const l of lines) {
    if (l.stats?.median == null) continue
    if (!best || l.stats.count > best.stats!.count) best = l
  }
  return best
}

// WeightGroup is the lines that turn a box's volume into the same volume
// weight (one divisor; 0: the line counts only the actual weight), with that
// weight and which of the two counts, as the server's quote says.
export interface WeightGroup { divisor: number; volumeG: number; by: string; ids: number[] }

// weightGroups: the quote's lines by weight, one group a divisor, in the
// lines' order; and the lines by volume, which weigh nothing.
export function weightGroups(lines: { id: number; plan: { calc: string; divisor: number } }[], quotes: PickQuote[]): { groups: WeightGroup[]; byVolume: number[] } {
  const groups: WeightGroup[] = [], byVolume: number[] = []
  for (const l of lines) {
    const q = quotes.find(x => x.line_id === l.id)
    if (!q) continue
    if (!q.by) { byVolume.push(l.id); continue }
    const g = groups.find(x => x.divisor === l.plan.divisor)
    if (g) g.ids.push(l.id)
    else groups.push({ divisor: l.plan.divisor, volumeG: q.volume_g ?? 0, by: q.by, ids: [l.id] })
  }
  return { groups, byVolume }
}

// The most the server prices (shipBox): a side in cm and a weight in kg.
export const MAX_SIDE = 300, MAX_KG = 1000

// parseSize reads what the customer typed: a weight in kg, and either all
// three sides in cm or none. The reason when it cannot be sent.
export function parseSize(kg: string, l: string, w: string, h: string): { kg: string; l: string; w: string; h: string } | 'sides' | 'empty' | 'number' | 'long' | 'heavy' {
  const clean = (s: string) => s.trim().replace(',', '.')
  const v = [clean(kg), clean(l), clean(w), clean(h)]
  if (v.some(x => x !== '' && !(Number(x) >= 0 && Number.isFinite(Number(x))))) return 'number'
  if (Number(v[0]) > MAX_KG) return 'heavy'
  if (v.slice(1).some(x => Math.ceil(Number(x)) > MAX_SIDE)) return 'long'
  const sides = v.slice(1).filter(x => x !== '' && Number(x) > 0).length
  if (sides !== 0 && sides !== 3) return 'sides'
  if (!(Number(v[0]) > 0) && sides === 0) return 'empty'
  return { kg: v[0], l: v[1], w: v[2], h: v[3] }
}
