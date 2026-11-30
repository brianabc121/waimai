// A perk being written on the perks page or the calendar, in the units the
// form shows (amounts in the major unit), and what the server takes.
import { toMajor, toMinor } from '../../i18n'
import type { CouponKindG, GroupPerkIn, PerkKind, PerkView } from '../../groups'

export interface PerkDraft {
  kind: CouponKindG; value: number; threshold: number; total: number | ''; per: number | ''; days: number; starts_in: number; name: string
  question: string; options: { text: string; item_id?: number }[]; multi: boolean; hours: number; note: string
  // a relay (§10.5): the goods, delivery or pickup, the deadline and the time it is served (the browser's datetime-local), at most how many
  title: string; goods: { text: string; item_id: number; pic?: string; price?: number }[]; service: 'delivery' | 'pickup'; ends: string; serve: string; cap: number | ''
}

// local is a time as a datetime-local field takes it
const two = (n: number) => String(n).padStart(2, '0')
export const local = (d: Date) => `${d.getFullYear()}-${two(d.getMonth() + 1)}-${two(d.getDate())}T${two(d.getHours())}:${two(d.getMinutes())}`
// tomorrow at this hour
const tomorrow = (h: number) => { const d = new Date(); d.setDate(d.getDate() + 1); d.setHours(h, 0, 0, 0); return local(d) }
const iso = (v: string) => { const d = new Date(v); return isNaN(d.getTime()) ? '' : d.toISOString() }

export const newDraft = (): PerkDraft => ({
  kind: 'store_threshold', value: 30, threshold: 250, total: '', per: '', days: 7, starts_in: 60, name: '',
  question: '', options: [{ text: '' }, { text: '' }], multi: false, hours: 24, note: '',
  title: '', goods: [], service: 'delivery', ends: tomorrow(10), serve: tomorrow(12), cap: '',
})

// perkIn is the draft as the server takes it
export function perkIn(kind: PerkKind, f: PerkDraft, brand: number, groups: number[]): GroupPerkIn {
  const p: GroupPerkIn = { kind, brand_id: brand, group_ids: groups, note: f.note.trim() }
  if (kind === 'relay') {
    p.relay = { title: f.title.trim(), items: f.goods.map(g => g.item_id), service: f.service, ends_at: iso(f.ends), serve_at: iso(f.serve), cap: f.cap === '' ? null : Number(f.cap) }
    return p
  }
  if (kind === 'poll') {
    p.poll = { question: f.question.trim(), options: f.options.map(o => ({ text: o.text.trim(), ...(o.item_id ? { item_id: o.item_id } : {}) })), multi: f.multi, hours: f.hours }
    return p
  }
  p.coupon = {
    name: f.name.trim(), kind: f.kind, value: toMinor(f.value), threshold: f.kind === 'store_free' ? 0 : toMinor(f.threshold), valid_days: Number(f.days),
    total: f.total === '' ? null : Number(f.total), per_customer: kind === 'coupon' && f.per !== '' ? Number(f.per) : null,
  }
  if (kind === 'rush') p.starts_in = f.starts_in
  return p
}

// fromPerkIn fills a draft from what a schedule keeps
export function fromPerkIn(p: GroupPerkIn): PerkDraft {
  const f = newDraft()
  f.note = p.note ?? ''
  if (p.poll) Object.assign(f, { question: p.poll.question, options: p.poll.options.map(o => ({ ...o })), multi: p.poll.multi, hours: p.poll.hours })
  if (p.coupon) {
    Object.assign(f, { kind: p.coupon.kind, value: toMajor(p.coupon.value), threshold: toMajor(p.coupon.threshold), days: p.coupon.valid_days,
      total: p.coupon.total ?? '', per: p.coupon.per_customer ?? '', name: p.coupon.name })
  }
  if (p.starts_in) f.starts_in = p.starts_in
  return f
}

// preview is the perk as a member would see it once sent
export function preview(kind: PerkKind, f: PerkDraft, currency: string): PerkView {
  if (kind === 'relay') {
    const cap = f.cap === '' ? undefined : Number(f.cap)
    return { id: 0, kind, state: 'ok', slug: '', question: f.title || '…', options: f.goods.map(g => ({ text: g.text, item_id: g.item_id, pic: g.pic, price: g.price, currency })),
      service: f.service, ends_at: iso(f.ends) || undefined, serve_at: iso(f.serve) || undefined, cap, left: cap, taken: 0, lines: [], currency }
  }
  if (kind === 'poll') {
    return { id: 0, kind, state: 'ok', slug: '', question: f.question || '…', options: f.options.map(o => ({ text: o.text || '…' })), multi: f.multi,
      ends_at: new Date(Date.now() + f.hours * 3600_000).toISOString() }
  }
  const total = f.total === '' ? undefined : Number(f.total)
  return {
    id: 0, kind, state: kind === 'rush' ? 'early' : 'ok', slug: '', coupon_kind: f.kind, name: f.name, value: toMinor(f.value),
    threshold: f.kind === 'store_free' ? 0 : toMinor(f.threshold), valid_days: f.days, currency, total, left: total,
    starts_at: kind === 'rush' ? new Date(Date.now() + f.starts_in * 60_000).toISOString() : undefined,
  }
}
