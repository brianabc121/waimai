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

// setTips: 偶尔 / 多一点 / 安静 (ZS50); hello: the hello was said (ZS49);
// unquiet: 想听提示点这里 ends the week of quiet (ZS46)
export function setTips(tips: Prefs['tips']) {
  helper.prefs = { ...helper.prefs, tips }
  void save({ tips: tips || 'some' })
}
export function hello(quiet: boolean) {
  helper.prefs = { ...helper.prefs, intro_done: true, ...(quiet ? { tips: 'quiet' as const } : {}) }
  void save(quiet ? { intro_done: true, tips: 'quiet' } : { intro_done: true })
}
export function unquiet() {
  helper.prefs = { ...helper.prefs, quiet_until: null, ignored_run: 0, ...(helper.prefs.tips === 'quiet' ? { tips: '' as const } : {}) }
  void save({ clear_quiet: true, tips: helper.prefs.tips || 'some' })
}
export const resting = () => !!helper.prefs.quiet_until && new Date(helper.prefs.quiet_until).getTime() > Date.now()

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
