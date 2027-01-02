// The helper's state (docs/HELPER_DESIGN.md §6–§8): which side of the app
// the page is on, the side's catalog, the person's own settings (on, hidden
// for today or off; where the button sits; which look), and the panel.
//
// The settings follow the person: a signed-in customer's are kept by
// /customer/helper, a member of staff's by /help/me (one for the back office,
// the head office and the workbench; the platform's people have theirs), a
// visitor's in this browser.
import { reactive, watch } from 'vue'
import { get, put } from '../api'
import { shown } from '../i18n'
import { customer, loadCustomer } from '../customer'
import { session } from '../session'
import type { Catalog } from './catalog'
import type { Look } from './idle'

import type { Side } from './side'
export type { Side } from './side'
// what one tip has done with this person (ZS45)
export interface TipSeen { shown: number; ignored: number; last: string | null; outcome: '' | 'clicked' | 'ok' | 'ignored' | 'never' }
export interface Prefs {
  state: 'on' | 'today_off' | 'off'
  off_until?: string | null
  side: '' | 'left' | 'right'
  y: number | null
  look: '' | 'pet' | 'plain'
  // the hippo's tips (§12): how many (ZS50), the week of quiet (ZS46), the
  // hello (ZS49), today's count by the person's own day (ZS44), each tip
  tips: '' | 'more' | 'quiet'
  quiet_until: string | null
  ignored_run: number
  intro_done: boolean
  tips_day: string
  tips_today: number
  last_tip_at: string | null
  seen: Record<string, TipSeen>
  // what a customer's tips may ask of the server (has:orders)
  facts?: string[] | null
}
const DEFAULT: Prefs = {
  state: 'on', off_until: null, side: '', y: null, look: '',
  tips: '', quiet_until: null, ignored_run: 0, intro_done: false, tips_day: '', tips_today: 0, last_tip_at: null, seen: {},
}

export const helper = reactive({
  side: '' as Side | '',
  cat: null as Catalog | null,
  prefs: { ...DEFAULT } as Prefs,
  // whose settings these are: 'c' a customer, 's' staff, 'v' a visitor;
  // known: they have come (until then the button waits, so that someone
  // who closed it does not see it come and go)
  who: '',
  known: false,
  panel: false,
  // what the panel opens with (the 搜功能 box hands its words over)
  query: '',
  // the close question (ZS3) and the line after it
  asking: false,
  closed: '' as '' | 'today_off' | 'off',
  before: null as Prefs | null,
  // the walk of 带我去 (ZS15): the entry, the step lit up, how many
  walk: null as null | { id: string; i: number; n: number },
  // which sides the platform has on (GET /config): the switch before the
  // catalog has come, which is only fetched once something needs it
  on: {} as Record<string, boolean>,
  // and how the button looks to one who did not choose (pet, plain)
  look: '',
  // the catalog did not come: the panel says so and asks again
  // (review bea0966 F31-10)
  noCat: false,
  // the page wants its foot clear (a service store's page and its booking page,
  // docs/SERVICE_STORE_STYLE_DESIGN.md FD10): on a phone the button starts half hidden
  tuck: false,
  // a card for the panel to open with, whose menu item is not to be seen (F31-15)
  card: '',
})

export { DESKS, isDesk, sideOf } from './side'

const LOCAL = 'hm.fh.prefs'
function localPrefs(): Prefs {
  try { return { ...DEFAULT, ...JSON.parse(localStorage.getItem(LOCAL) ?? '{}') } } catch { return { ...DEFAULT } }
}

export const staffSide = () => helper.side === 'merchant' || helper.side === 'hq' || helper.side === 'work' || helper.side === 'admin'
// mark tells one customer from another on this device without writing their
// number down
const mark = (s: string) => { let h = 0; for (const c of s) h = Math.imul(h, 31) + c.charCodeAt(0) | 0; return (h >>> 0).toString(36) }
// '' until it is known: taken for a visitor meanwhile, someone who had put it
// away on their account saw it come and go (review bea0966 F31-11)
let asked = false
const whoNow = () => staffSide() ? (session.user ? 's' + session.user.id : '') : customer.verified ? 'c' + mark(customer.phone) : customer.loaded || asked ? 'v' : ''
const path = () => helper.who.startsWith('s') ? '/help/me' : '/customer/helper'

// edits counts the changes made here: a change made while the saved
// settings are on their way wins over them
let edits = 0
// again: the settings did not come: asked again after a while, longer each
// time, and until then not taken for "on" (review bea0966 F31-22)
let again = 0, wait = 10_000, reading = false
async function loadPrefs() {
  const who = whoNow()
  if (!who || who === helper.who && (helper.known || reading)) return
  clearTimeout(again)
  if (who !== helper.who) wait = 10_000
  helper.who = who
  if (who === 'v') { helper.prefs = localPrefs(); helper.known = true; return }
  helper.known = false
  const at = edits
  reading = true
  const p = await get<Prefs & { saved: boolean }>(path()).catch(() => null)
  if (helper.who !== who) return
  reading = false
  if (!p && edits === at) { again = window.setTimeout(loadPrefs, wait); wait = Math.min(wait * 2, 300_000); return }
  helper.known = true
  if (!p || edits !== at) return
  // what a visitor set before signing in carries over, once
  const mine = localPrefs()
  if (who.startsWith('c') && !p.saved && (mine.state !== 'on' || mine.side || mine.look)) {
    helper.prefs = mine
    void save({ state: mine.state, off_until: mine.off_until, side: mine.side, look: mine.look, ...(mine.y !== null ? { y: mine.y } : {}) })
    return
  }
  helper.prefs = { ...DEFAULT, ...p, off_until: p.off_until ?? null, y: p.y ?? null, seen: p.seen ?? {} }
}

// save keeps a change: on the server for someone signed in, here otherwise
export async function save(change: Record<string, unknown>) {
  edits++
  if (visitor()) {
    try { localStorage.setItem(LOCAL, JSON.stringify(helper.prefs)) } catch { /* nothing to keep it in */ }
    return
  }
  await put(path(), change).catch(() => null)
}
// visitor: not signed in; their settings and the tips they heard stay in this browser
export const visitor = () => helper.who === 'v' || !helper.who
// tipPath: where a signed-in person's heard tips are kept (§12)
export const tipPath = () => helper.who.startsWith('s') ? '/help/tips' : '/customer/helper/tips'

// setSide is called by the layouts as the route changes.
export function setSide(side: Side | '') {
  if (side === helper.side) return
  helper.side = side
  helper.cat = null
  helper.panel = false
  if (!side) return
  if (fetchCat) void loadCat()
  // who the customer is, first; without an answer they are a visitor
  if (side === 'customer' && !customer.loaded) void loadCustomer().catch(() => null).then(() => { asked = true; if (helper.side) void loadPrefs() })
  void loadPrefs()
}
watch(() => [customer.loaded, customer.verified, session.user?.id], () => { if (helper.side) void loadPrefs() })

// the side's catalog is fetched the first time something needs it (the panel,
// a walk, HelperRoot at all), not with the button: the first visit to a page
// downloads only the button (docs/HELPER_DESIGN.md 18.1). HelperRoot hands over
// how (catalog.ts comes with it), so the first screen has none of it.
let fetchCat: ((side: Side) => Promise<Catalog | null>) | null = null
export function wantCat(get: (side: Side) => Promise<Catalog | null>) {
  fetchCat = get
  void loadCat()
}
export async function loadCat() {
  const side = helper.side
  if (!side || helper.cat || !fetchCat) return
  helper.noCat = false
  const c = await fetchCat(side)
  if (helper.side === side) { helper.cat = c; helper.noCat = !c }
}

// another language: the catalog brings the texts of one (catalog.ts); the one
// there is stays until the new one has come
watch(shown, () => {
  const side = helper.side
  if (side && helper.cat && fetchCat) void fetchCat(side).then(c => { if (c && helper.side === side) helper.cat = c })
})

// on: the platform has the helper for this side (ZS2): without it there is
// no button, no 搜功能 box and no Ctrl K; before the catalog has come, as
// GET /config says
export const platformOn = () => helper.cat ? !!helper.cat.on : !!helper.on[helper.side]
// hidden: the person closed it, for today or for good (ZS3). day: midnight
// has passed, for a page that stays open overnight (review bea0966 F31-23)
const day = reactive({ at: 0 })
let midnight = 0
watch(() => helper.prefs.state === 'today_off' ? helper.prefs.off_until : null, until => {
  clearTimeout(midnight)
  const left = until ? new Date(until).getTime() - Date.now() : 0
  if (left > 0) midnight = window.setTimeout(() => { day.at = Date.now() }, Math.min(left + 100, 2 ** 31 - 1))
}, { immediate: true })
export function hidden(): boolean {
  const p = helper.prefs
  if (p.state === 'off') return true
  return p.state === 'today_off' && !!p.off_until && new Date(p.off_until).getTime() > Math.max(day.at, Date.now())
}
export const look = () => helper.prefs.look || helper.cat?.look || helper.look || 'pet'
// said: what the hippo said that opened the panel (ZS48: 小河马说：……)
export const said = reactive({ text: '', go: '' })
// stir: when the person last did something on the page and when the page was
// opened, as HelperStub counts them before HelperRoot is loaded; tips.ts goes
// on from there, so a stop is not counted again from the start (ZS39); and
// the presses of 找什么 (ZS29) so far
export const stir = { act: Date.now(), page: Date.now(), looks: [] as { k: Look; at: number }[] }
// lookOf: what a press on the page is to 找什么 (ZS29): a menu group opened or
// closed, a tab; null for another press; undefined for no press at all
export function lookOf(el: Element | null): Look | null | undefined {
  const b = el?.closest('button, a, [role=tab], input, select, label, summary')
  if (!b) return undefined
  return b.closest('nav') && b.hasAttribute('aria-expanded') && !b.closest('a') ? 'group'
    : b.closest('[role=tablist], .ox-tabs, .tabs') && !b.closest('[role=dialog]') ? 'tab' : null
}

export function openPanel(query = '', card = '') {
  if (!platformOn()) return
  helper.query = query
  helper.card = card
  helper.panel = true
  void loadCat() // it may not have come when it was asked for
}
export const closePanel = () => { helper.panel = false }
