// The hippo's tips on a page (docs/HELPER_DESIGN.md §12): watches for a stop
// (ZS39), keeps quiet where it should (ZS40), picks one (ZS42) by the rules of
// idle.ts, shows it in the bubble (HelperTip.vue) and keeps how it ended
// (ZS45, ZS46): on the server for someone signed in, in this browser for a
// visitor. HelperRoot.vue calls tick() every second and acted() on every move.
// Also the holiday's hat and greeting, the doze, 找什么？问我 when someone
// opens and closes menu groups or tabs (ZS29), and the placard of news (ZS30).
import { reactive } from 'vue'
import { get, post } from '../api'
import { customer } from '../customer'
import { session, storeCountry } from '../session'
import { lastChime } from '../tones'
import { txt, type Entry } from './catalog'
import { helper, lookOf, type Prefs, save, said as saidLine, stir, tipPath, visitor } from './helper'
import { dozing, ended, fresh, fresh0, heard, holidayOf, localDay, LOOK_FOR, looking, may, MIN, news, night, pick, said, SHOW_FOR, stopped, unheard, AWAY,
  type Clock, type Holiday, type Look, type Mine, type Outcome, type Tip } from './idle'
import { busyNow, quietPage } from './quiet'
import { reach } from './reach'
import { todo } from './todo'
import { firstHere } from './walk'
import type { Missed } from './taught'
import './tipStrings'

// the bubble: a tip, the hello (ZS49) or the holiday's greeting; held while
// a finger, the mouse or the keyboard is on it (ZS48). doze: the eyes closed.
// teach: "刚才问的是这个吗？" (docs/HELPER_GROW_DESIGN.md ZS53, signals.ts)
export interface Teach { q: string; title: string; at: number; answered: '' | 'yes' | 'no'; m: Missed; e: Entry }
export const bubble = reactive({ tip: null as Tip | null, intro: false, holiday: null as Holiday | null, at: 0, held: false, doze: false, teach: null as Teach | null })
const talkingNow = () => !!(bubble.tip || bubble.intro || bubble.holiday || bubble.teach)

// 找什么？问我 (ZS29): said when someone opens and closes menu groups or tabs
export const STUCK: Tip = { id: 't.any.stuck', kind: 'stuck', text: 'fh.stuck' }
// from HelperStub, which loads HelperRoot at the first press of 找什么
let looks: { k: Look; at: number }[] = stir.looks.slice()
// stubAt: the press HelperStub counted last: its click may still come here,
// and is the same press (review bea0966 F31-29)
let stubAt = stir.looks.length ? stir.looks[stir.looks.length - 1].at : 0
// wokeAt: when a move woke the dozing hippo; a tap on it says 我在呢 (ZS42 5.)
let wokeAt = 0
export const justWoke = () => Date.now() - wokeAt < 2000
let lookPath = ''

// from HelperStub's count: HelperRoot, and this with it, is loaded in a stop
const clock: Clock = { act: stir.act, page: stir.page, back: 0 }
let hiddenAt = 0
// route: the page as the router names it (/o/:token, onRoute)
let route = ''
// spoke: one tip a stop on a page (ZS44): the next waits for a move
let spoke = false

// mine is the person's tips as idle.ts counts them
function mine(p: Prefs = helper.prefs): Mine {
  const at = (x: string | null | undefined) => x ? new Date(x).getTime() || 0 : 0
  const seen: Mine['seen'] = {}
  for (const [id, s] of Object.entries(p.seen ?? {})) seen[id] = { shown: s.shown, ignored: s.ignored, last: at(s.last), outcome: s.outcome }
  return { ...fresh0(), tips: p.tips ?? '', quietUntil: at(p.quiet_until), ignoredRun: p.ignored_run ?? 0, intro: !!p.intro_done,
    day: p.tips_day ?? '', today: p.tips_today ?? 0, lastAt: at(p.last_tip_at), seen }
}
function keep(m: Mine) {
  const iso = (n: number) => n ? new Date(n).toISOString() : null
  const seen: Prefs['seen'] = {}
  for (const [id, s] of Object.entries(m.seen)) seen[id] = { shown: s.shown, ignored: s.ignored, last: iso(s.last), outcome: s.outcome }
  helper.prefs = { ...helper.prefs, quiet_until: iso(m.quietUntil), ignored_run: m.ignoredRun, tips_day: m.day, tips_today: m.today, last_tip_at: iso(m.lastAt), seen }
}
// report keeps what happened: the server counts it too for the person's other devices
function report(tip: string, outcome: 'shown' | Outcome, day: string) {
  if (visitor()) { void save({}); return }
  void post(tipPath(), { tip, outcome, day }).catch(() => null)
}

// a store's facts (used:menu_import), asked once in a while
const facts = { branch: 0, at: 0, list: [] as string[], asking: false }
function storeFacts(): string[] | null {
  const b = session.branchId
  if (!b) return []
  if (facts.branch === b && Date.now() - facts.at < 30 * MIN) return facts.list
  if (!facts.asking) {
    facts.asking = true
    void get<{ facts: string[] }>(`/merchant/branches/${b}/help/facts`).then(r => { facts.list = r.facts }, () => { facts.list = [] })
      .finally(() => { facts.branch = b; facts.at = Date.now(); facts.asking = false })
  }
  return facts.branch === b ? facts.list : null
}

const TODO: Record<string, () => number> = { 'todo:guide': () => todo.guide, 'todo:requests': () => todo.requests, 'todo:checklists': () => todo.checklists }
function holds(c: string, server: string[]): boolean {
  switch (c) {
    case 'desktop': return window.matchMedia('(pointer: fine)').matches && window.innerWidth >= 900
    case 'phone': return window.innerWidth < 720
    case 'installed': return window.matchMedia('(display-mode: standalone)').matches || (navigator as Navigator & { standalone?: boolean }).standalone === true
    case 'push': return 'Notification' in window && Notification.permission === 'granted'
    case 'signed_in': return customer.verified
  }
  if (TODO[c]) return TODO[c]() > 0
  return server.includes(c)
}
// forStore: the platform's tips for some kinds of store only, in those
// stores (§12.9); reach knows the store
const forStore = (ts: Tip[]) => ts.filter(t => !t.for?.kinds?.length || !reach(helper.side, { for: t.for }).why)
const entryOf = (id?: string): Entry | null => id ? helper.cat?.entries.find(e => e.id === id) ?? null : null
const anchorHere = (name: string) => !!document.querySelector(`[data-help~="${CSS.escape(name)}"]`)
// samePage: the entry is about the page the person is on (its tab too)
function samePage(e: Entry): boolean {
  if (!e.page || location.pathname !== e.page) return false
  const q = new URLSearchParams(location.search)
  return Object.entries(e.query ?? {}).every(([k, v]) => q.get(k) === v)
}
// there: a tip about this page points at something on it; one that leads
// elsewhere goes there
function there(t: Tip): boolean {
  if (t.at) return anchorHere(t.at)
  const e = entryOf(t.go)
  return !e || !samePage(e) || !e.steps?.length || firstHere(e) >= 0
}

// tick: a second has gone by. ok: the button is out and nothing else of the
// helper's is on (the panel, a walk, the close question).
export function tick(ok: boolean) {
  const now = Date.now()
  if (talkingNow()) {
    if (!ok) end('ignored')
    else if (!bubble.held && now - bubble.at >= SHOW_FOR) end('ignored')
    return
  }
  const cat = helper.cat, lim = cat?.tip_limits
  if (!ok || !cat || !lim || !helper.side) { bubble.doze = false; return }
  if (document.visibilityState !== 'visible' || !document.hasFocus()) return
  // looking for something is a stop too (ZS29), only in the back office
  const look = helper.side !== 'customer' && looking(looks, now)
  if (spoke && !look) { bubble.doze = lim.on && dozing(clock, helper.side, now); return }
  if (!look && !stopped(clock, lim.idle, now)) return
  if (quietNow()) return
  const day = localDay(new Date()), m = mine()
  looks = []
  const why = may(m, lim, now, day)
  // the hello comes first (ZS49)
  if (!m.intro) {
    spoke = true
    if (why) return
    bubble.intro = true; bubble.at = now
    // said once whatever comes of it: left to its two buttons, it came back
    // at every stop and no tip was ever said (review bea0966 F31-13)
    helper.prefs = { ...helper.prefs, intro_done: true }
    void save({ intro_done: true })
    return
  }
  // the holiday's greeting: the day's first stop, not one of the day's (ZS44)
  const hol = holidayOf(cat.holidays ?? [], day, country())
  if (hol && (!why || why === 'gap' || why === 'day') && localStorage.getItem(HOL) !== day) {
    spoke = true
    try { localStorage.setItem(HOL, day) } catch { /* private mode: once a page then */ }
    bubble.holiday = hol; bubble.at = now
    return
  }
  if (why) { spoke = true; return }
  if (look) {
    spoke = true
    if (!fresh(m.seen[STUCK.id], now, 'stuck')) return
    bubble.tip = STUCK; bubble.at = now
    keep(said(m, STUCK.id, now, day))
    report(STUCK.id, 'shown', day)
    return
  }
  const server = helper.side === 'customer' ? helper.prefs.facts ?? [] : helper.side === 'merchant' ? storeFacts() : []
  if (!server) return // asked; the next second
  const t = pick(forStore(cat.tips ?? []), m, {
    path: location.pathname, route, day, holds: c => holds(c, server),
    open: id => { const e = entryOf(id); return !!e && !reach(helper.side, e).why }, there,
  }, now)
  spoke = true
  if (!t) return
  bubble.tip = t; bubble.at = now
  keep(said(m, t.id, now, day))
  report(t.id, 'shown', day)
}

// quietNow: why the hippo keeps quiet now, '' when it may speak (ZS40):
// paying, signing in, typing, a call or a video, a chime a moment ago (a new
// order), a customer's night, too small a window, a bubble on already
export function quietNow(): string {
  if (quietPage(location.pathname)) return 'page'
  const busy = busyNow()
  if (busy) return busy
  if (lastChime && Date.now() - lastChime < 2 * MIN) return 'chime'
  if (helper.side === 'customer' && night(new Date().getHours())) return 'night'
  if (window.innerHeight < 420) return 'small'
  if (talkingNow()) return 'talking'
  return ''
}

// end: the bubble goes, and how (ZS45); the hello and the greeting are said
// once whatever
export function end(how: Outcome) {
  if (bubble.intro || bubble.holiday) { bubble.intro = false; bubble.holiday = null; bubble.held = false; return }
  const t = bubble.tip
  if (!t) return
  bubble.tip = null; bubble.held = false
  keep(ended(mine(), t.id, how, Date.now()))
  report(t.id, how, localDay(new Date()))
}

// acted: the person did something on the page (not on the bubble): the stop
// is over, and a bubble nobody answered goes as not heard
export function acted(move = false) {
  clock.act = Date.now()
  spoke = false
  if (!move) stubAt = 0 // a press of its own
  if (bubble.doze) wokeAt = clock.act
  bubble.doze = false
  if (!move && talkingNow() && !bubble.held) end('ignored')
}
// newPage: another page; its own stop and its own tip. A tab of the same
// page (?tab=, #part) is the same page to 找什么 (ZS29).
// onRoute: the page as the router names it, also the first
export function onRoute(p: string) { route = p }
export function newPage() {
  if (talkingNow()) end('ignored')
  clock.page = clock.act = Date.now()
  spoke = false
  bubble.doze = false
  if (location.pathname !== lookPath) { lookPath = location.pathname; looks = [] }
}
// pressed: a press on the page (not the helper's): a menu group or a tab is
// looking for something (ZS29); anything else, or a page, starts it again
export function pressed(el: Element | null) {
  const k = lookOf(el), stub = stubAt
  stubAt = 0
  if (k === undefined || k && stub && Date.now() - stub < 1500) return
  if (!k) { looks = []; return }
  const now = Date.now()
  looks = [...looks.filter(x => now - x.at <= LOOK_FOR), { k, at: now }]
}
// seen: the tab hidden and shown again; back from ten minutes away is a
// moment too (ZS39)
export function seen(visible: boolean) {
  const now = Date.now()
  if (!visible) { hiddenAt = now; if (talkingNow()) end('ignored'); return }
  if (hiddenAt && now - hiddenAt >= AWAY) { clock.back = now; clock.act = now; spoke = false }
  hiddenAt = 0
}

// what the bubble says: the tip's text in the page's language, the count of
// its todo, the keys of the search on this computer
export function words(t: Tip): string {
  const n = (t.if ?? []).map(c => TODO[c]?.()).find(x => x !== undefined) ?? 0
  const mac = /Mac|iPhone|iPad/.test(navigator.platform || navigator.userAgent)
  return txt(t.text, helper.cat).replace('{n}', String(n)).replace('{k}', mac ? '⌘K' : 'Ctrl K')
}
// button: 看看在哪 on the page it is about, 带我去 to another, none without
// go; 问一问 for 找什么 (ZS29)
export function button(t: Tip): '' | 'go' | 'show' | 'ask' {
  if (t.kind === 'stuck') return 'ask'
  const e = entryOf(t.go)
  if (!e) return ''
  if (t.at && anchorHere(t.at)) return 'show'
  return samePage(e) && firstHere(e) >= 0 ? 'show' : 'go'
}
export const tipEntry = (t: Tip) => entryOf(t.go)
// toPanel: a tap on the bubble opens the panel with what it said on top (ZS48)
export function toPanel(t: Tip) {
  saidLine.text = words(t)
  saidLine.go = t.go ?? ''
}

// the hat: a holiday today, on all day for the hippo (ZS42 4.)
const HOL = 'hm.fh.hol'
export const hatOn = (day: string): '' | Holiday['hat'] => holidayOf(helper.cat?.holidays ?? [], day, country())?.hat ?? ''
// country: where the person is, for the holidays (§12.9): the customer's as
// the mall keeps it (web/src/mall.ts: the place picked, else the country the
// server found), the store's in the back office and the work app
function country(): string {
  if (helper.side !== 'customer') return storeCountry()
  try {
    const l = JSON.parse(localStorage.getItem('mall_loc') || 'null') as { region?: { country_code?: string } } | null
    return (l?.region?.country_code || localStorage.getItem('mall_cc') || '').toUpperCase()
  } catch { return '' }
}

// news: what is new for this person (ZS30), for the panel's 新功能; the
// placard when they keep it quiet and have not seen one yet
const openEntry = (id: string) => { const e = entryOf(id); return !!e && !reach(helper.side, e).why }
export const newsNow = (): Tip[] => news(forStore(helper.cat?.tips ?? []), mine(), localDay(new Date()), openEntry)
export function placard(): boolean {
  if (bubble.tip) return bubble.tip.kind === 'news'
  const lim = helper.cat?.tip_limits
  if (!lim?.on) return false
  const m = mine(), why = may(m, lim, Date.now(), localDay(new Date()))
  return (why === 'quiet' || why === 'resting') && unheard(newsNow(), m).length > 0
}
// newsSeen: the panel showed its 新功能: seen, not one of the day's (ZS30)
export function newsSeen(ids: string[]) {
  const m = mine(), fresh = ids.filter(id => !m.seen[id]?.shown)
  if (!fresh.length) return
  keep(heard(m, fresh, Date.now()))
  const day = localDay(new Date())
  for (const id of fresh) report(id, 'ok', day)
}
