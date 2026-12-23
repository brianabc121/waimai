// A review of an order (docs/STORE_REVIEW_DESIGN.md): which scores it asks
// for, how a written one reads, and the words under its stars. One review
// an order, never changed once sent; its writer may delete it, and then the
// order is not reviewed again (rules PJ1–PJ11). Nothing here asks the server.

export type ReviewScore = 'rating' | 'taste' | 'packaging' | 'delivery' | 'speed' | 'service'

// What an order's review asks for besides the overall stars (rating): a
// goods order its taste and packaging, and the delivery when it was
// delivered; a shipment how fast, how well packed and how it was served
// (docs/PARCEL_DESIGN.md §4.8); a service order nothing more (its people
// get stars of their own, if the guest likes).
export function reviewScores(kind: { service?: boolean; parcel?: boolean }, delivery: boolean): ReviewScore[] {
  if (kind.parcel) return ['speed', 'packaging', 'service']
  if (kind.service) return []
  return delivery ? ['taste', 'packaging', 'delivery'] : ['taste', 'packaging']
}

// the name of a score, as a key of the texts
export function scoreKey(k: ReviewScore, parcel = false): string {
  if (k === 'packaging') return parcel ? 'jy.rv.packing' : 'sf.packaging'
  return { rating: 'rv.overall', taste: 'sf.taste', delivery: 'sf.delivery_score', speed: 'jy.rv.speed', service: 'jy.rv.service' }[k]
}

// every score that must be given is: the overall one and those of reviewScores
export function scoresReady(wanted: ReviewScore[], given: Partial<Record<ReviewScore, number>>): boolean {
  return (['rating', ...wanted] as ReviewScore[]).every(k => { const n = given[k] ?? 0; return n >= 1 && n <= 5 })
}

export interface ReviewPart { key: string; n: number }

// The parts of a written review, for "味道 5 · 包装 4 · 配送 5": a
// shipment's speed, packing and service; a goods order's taste, packaging
// and, when it was delivered, delivery; none for a service order.
export function reviewParts(r: { taste?: number | null; packaging?: number | null; delivery?: number | null; speed?: number | null; service?: number | null }): ReviewPart[] {
  const out: ReviewPart[] = []
  const add = (key: string, n: number | null | undefined) => { if (n) out.push({ key, n }) }
  if (r.speed) {
    add('jy.rv.speed', r.speed); add('jy.rv.packing', r.packaging); add('jy.rv.service', r.service)
    return out
  }
  if (!r.taste) return out
  add('sf.taste', r.taste); add('sf.packaging', r.packaging); add('sf.delivery_score', r.delivery)
  return out
}

// the word under the stars: 很差, 较差, 一般, 满意, 非常满意 ('' for none)
export const starWord = (n: number) => n >= 1 && n <= 5 && Number.isInteger(n) ? `rv.w${n}` : ''

// how full a bar of the summary is, in percent (a score of 1 to 5; 0 for none)
export const barWidth = (score: number) => Math.max(0, Math.min(100, Math.round(score * 20)))

// What a customer has put into a review that is not sent yet. The page
// keeps it, so that closing the sheet does not lose it.
export interface ReviewDraft {
  rating: number; taste: number; packaging: number; delivery: number; speed: number; service: number
  comment: string
  // a service order's people: their id -> stars (0 or none: not rated)
  staff: Record<number, number>
}
export const newDraft = (): ReviewDraft => ({ rating: 0, taste: 0, packaging: 0, delivery: 0, speed: 0, service: 0, comment: '', staff: {} })

// the draft as the server takes it
export function draftBody(d: ReviewDraft) {
  return { rating: d.rating, taste: d.taste, packaging: d.packaging, delivery: d.delivery, speed: d.speed, service: d.service, comment: d.comment,
    staff: Object.entries(d.staff).filter(([, n]) => n > 0).map(([id, n]) => ({ staff_id: Number(id), stars: n })) }
}
