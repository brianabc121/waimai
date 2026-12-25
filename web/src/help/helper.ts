// The helper's state (docs/HELPER_DESIGN.md §6–§8): which side of the app
// the page is on, the side's catalog, the person's own settings (on, hidden
// for today or off; where the button sits; which look), and the panel.
//
// The settings follow the person: a signed-in customer's are kept by
// /customer/helper, a member of staff's by /help/me (one for the back office,
// the head office and the workbench), a visitor's in this browser.
import { reactive, watch } from 'vue'
import { get, put } from '../api'
import { customer, loadCustomer } from '../customer'
import { session } from '../session'
import type { Catalog } from './catalog'

import type { Side } from './side'
export type { Side } from './side'
export interface Prefs {
  state: 'on' | 'today_off' | 'off'
  off_until?: string | null
  side: '' | 'left' | 'right'
  y: number | null
  look: '' | 'pet' | 'plain'
}
const DEFAULT: Prefs = { state: 'on', off_until: null, side: '', y: null, look: '' }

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
})

export { DESKS, isDesk, sideOf } from './side'

const LOCAL = 'hm.fh.prefs'
function localPrefs(): Prefs {
  try { return { ...DEFAULT, ...JSON.parse(localStorage.getItem(LOCAL) ?? '{}') } } catch { return { ...DEFAULT } }
}

const staffSide = () => helper.side === 'merchant' || helper.side === 'hq' || helper.side === 'work'
const whoNow = () => staffSide() ? (session.user ? 's' + session.user.id : '') : customer.verified ? 'c' : 'v'
const path = () => helper.who.startsWith('s') ? '/help/me' : '/customer/helper'

// edits counts the changes made here: a change made while the saved
// settings are on their way wins over them
let edits = 0
async function loadPrefs() {
  const who = whoNow()
  if (!who || who === helper.who) return
  helper.who = who
  if (who === 'v') { helper.prefs = localPrefs(); helper.known = true; return }
  helper.known = false
  const at = edits
  const p = await get<Prefs & { saved: boolean }>(path()).catch(() => null)
  if (helper.who !== who) return
  helper.known = true
  if (edits !== at) return
  if (!p) { helper.prefs = { ...DEFAULT }; return }
  // what a visitor set before signing in carries over, once
  const mine = localPrefs()
  if (who.startsWith('c') && !p.saved && (mine.state !== 'on' || mine.side || mine.look)) {
    helper.prefs = mine
    void save({ state: mine.state, off_until: mine.off_until, side: mine.side, look: mine.look, ...(mine.y !== null ? { y: mine.y } : {}) })
    return
  }
  helper.prefs = { state: p.state, off_until: p.off_until ?? null, side: p.side, y: p.y ?? null, look: p.look }
}

// save keeps a change: on the server for someone signed in, here otherwise
async function save(change: Record<string, unknown>) {
  edits++
  if (helper.who === 'v' || !helper.who) {
    try { localStorage.setItem(LOCAL, JSON.stringify(helper.prefs)) } catch { /* nothing to keep it in */ }
    return
  }
  await put(path(), change).catch(() => null)
}

// setSide is called by the layouts as the route changes.
export function setSide(side: Side | '') {
  if (side === helper.side) return
  helper.side = side
  helper.cat = null
  helper.panel = false
  if (!side) return
  if (catWanted) void loadCat()
  if (side === 'customer' && !customer.loaded) void loadCustomer().catch(() => null)
  void loadPrefs()
}
watch(() => [customer.verified, session.user?.id], () => { if (helper.side) void loadPrefs() })

// the side's catalog is fetched the first time something needs it (the panel,
// a walk, HelperRoot at all), not with the button: the first visit to a page
// downloads only the button (docs/HELPER_DESIGN.md 18.1)
let catWanted = false
export function wantCat() {
  catWanted = true
  void loadCat()
}
async function loadCat() {
  const side = helper.side
  if (!side || helper.cat) return
  const { catalog } = await import('./catalog')
  const c = await catalog(side)
  if (helper.side === side) helper.cat = c
}

// on: the platform has the helper for this side (ZS2): without it there is
// no button, no 搜功能 box and no Ctrl K; before the catalog has come, as
// GET /config says
export const platformOn = () => helper.cat ? !!helper.cat.on : !!helper.on[helper.side]
// hidden: the person closed it, for today or for good (ZS3)
export function hidden(): boolean {
  const p = helper.prefs
  if (p.state === 'off') return true
  return p.state === 'today_off' && !!p.off_until && new Date(p.off_until).getTime() > Date.now()
}
export const look = () => helper.prefs.look || helper.cat?.look || helper.look || 'pet'

export function openPanel(query = '') {
  if (!platformOn()) return
  helper.query = query
  helper.panel = true
}
export const closePanel = () => { helper.panel = false }

// endOfDay: the person's midnight, in their own time zone
function endOfDay(): string {
  const d = new Date()
  d.setHours(24, 0, 0, 0)
  return d.toISOString()
}

// closeAs puts the button away (ZS3): for today, or until it is opened again.
export function closeAs(state: 'today_off' | 'off') {
  helper.before = { ...helper.prefs }
  helper.prefs = { ...helper.prefs, state, off_until: state === 'today_off' ? endOfDay() : null }
  helper.asking = false
  helper.panel = false
  helper.closed = state
  void save({ state, ...(state === 'today_off' ? { off_until: helper.prefs.off_until } : {}) })
}
// undo is the toast's 撤销
export function undoClose() {
  const b = helper.before
  helper.closed = ''
  if (!b) return
  helper.prefs = b
  helper.before = null
  void save({ state: b.state, ...(b.state === 'today_off' ? { off_until: b.off_until } : {}) })
}
// reopen: the switch in 我的 → 帮助, the back office's 功能助手 row (ZS4)
export function reopen() {
  helper.prefs = { ...helper.prefs, state: 'on', off_until: null }
  helper.closed = ''
  void save({ state: 'on' })
}

// place keeps where the button was dragged to (ZS5): which side, and how
// high as a share of the screen (null: where it starts)
export function place(side: 'left' | 'right', y: number | null) {
  helper.prefs = { ...helper.prefs, side, y }
  void save(y === null ? { side, clear_y: true } : { side, y })
}
export function setLook(l: '' | 'pet' | 'plain') {
  helper.prefs = { ...helper.prefs, look: l }
  void save({ look: l })
}

// what was looked up last (最近问过), kept in this browser by side; not on a
// till or a shared screen, where the next person would see it
const RECENT = 'hm.fh.recent.'
export function recent(): string[] {
  if (!helper.side) return []
  try { return JSON.parse(localStorage.getItem(RECENT + helper.side) ?? '[]') } catch { return [] }
}
export function remember(id: string) {
  if (!helper.side || shared()) return
  const list = [id, ...recent().filter(x => x !== id)].slice(0, 5)
  try { localStorage.setItem(RECENT + helper.side, JSON.stringify(list)) } catch { /* not kept */ }
}
export function forget() {
  if (helper.side) try { localStorage.removeItem(RECENT + helper.side) } catch { /* nothing */ }
}
// shared: a device more than one person uses (ZS34): the table's tablet and
// the code on a table, the store's tills, a station's workbench
export const shared = () => /^\/(t\/|ipad)/.test(location.pathname) ||
  staffSide() && (helper.side === 'work' || /^\/merchant\/order\//.test(location.pathname))
