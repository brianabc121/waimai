// The template market (docs/STORE_THEME_DESIGN.md §7.1, mockup 03): which
// templates a store may pick, how they are filtered by industry and way in,
// and in what order. No Vue here, so tests/thememarket.test.mjs runs it as it is.
import type { Channel, ThemeDef } from '../../types'

// the industries the market filters by, as the kinds of business
// (branches.business_type) a store says it is when it opens
export const INDUSTRIES = {
  food: ['full', 'other'],
  drinks: ['tea', 'bakery'],
  quick: ['quick'],
  mart: ['mart'],
  service: ['hair', 'nails', 'skin', 'massage', 'pet', 'photo', 'car', 'venue', 'repair', 'domestic', 'fitness', 'tutor', 'education', 'service'],
} as const
export type Industry = keyof typeof INDUSTRIES
export const INDUSTRY_KEYS = Object.keys(INDUSTRIES) as Industry[]

// industryOf is the industry a store's kind of business is in ('' none)
export function industryOf(businessType: string): Industry | '' {
  return INDUSTRY_KEYS.find(k => (INDUSTRIES[k] as readonly string[]).includes(businessType)) ?? ''
}

// covers says the template is made for everything the store sells (Q9,
// theme.json kinds; the server refuses the others)
export const covers = (d: ThemeDef, kinds: string[]) => kinds.every(k => d.kinds.includes(k))

// inIndustry: a template with no fit suits every store; a services one
// must take bookings
export function inIndustry(d: ThemeDef, ind: Industry): boolean {
  if (ind === 'service' && !d.kinds.includes('service')) return false
  return !d.fit.length || d.fit.some(f => (INDUSTRIES[ind] as readonly string[]).includes(f))
}

// madeFor says the template names the store's kind of business
export const madeFor = (d: ThemeDef, businessType: string) => !!businessType && d.fit.includes(businessType)

// offeredPresets are the colour schemes an owner may pick: one the platform
// put away only when the look has it already (§17.15)
export const offeredPresets = <P extends { key: string; hidden?: boolean }>(ps: P[], current = '') => ps.filter(p => !p.hidden || p.key === current)

export type MarketSort = 'rec' | 'used' | 'new'
export interface MarketQuery { industry: Industry | 'all'; channel: Channel; text: string; sort: MarketSort }

// marketList is what the market shows: the templates for the store's goods
// and the way in, in the industry, with the words searched for; suggested
// first (made for the store's business, then for every store, then the
// others; each by how many stores use it), by use alone, or the newest
// listed first (§17.14; on trial, not listed yet, before them).
export function marketList(themes: ThemeDef[], q: MarketQuery, store: { businessType: string; kinds: string[] },
  textOf: (d: ThemeDef) => string): ThemeDef[] {
  const words = q.text.trim().toLowerCase()
  const rank = (d: ThemeDef) => madeFor(d, store.businessType) ? 0 : d.fit.length ? 2 : 1
  const listed = (d: ThemeDef) => d.trial ? Infinity : d.listed_at ? Date.parse(d.listed_at) : 0
  return themes
    .filter(d => covers(d, store.kinds) && d.channels.includes(q.channel))
    .filter(d => q.industry === 'all' || inIndustry(d, q.industry))
    .filter(d => !words || textOf(d).toLowerCase().includes(words))
    .sort((a, b) => (q.sort === 'rec' ? rank(a) - rank(b) : q.sort === 'new' ? listed(b) - listed(a) : 0) || (b.stores ?? 0) - (a.stores ?? 0) || a.key.localeCompare(b.key))
}
