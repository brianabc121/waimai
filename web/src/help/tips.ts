// The hippo's tips on a page (docs/HELPER_DESIGN.md §12): watches for a stop
// (ZS39), keeps quiet where it should (ZS40), picks one (ZS42) by the rules of
// idle.ts, shows it in the bubble (HelperTip.vue) and keeps how it ended
// (ZS45, ZS46): on the server for someone signed in, in this browser for a
// visitor. HelperRoot.vue calls tick() every second and acted() on every move.
import { reactive } from 'vue'
import { get, post } from '../api'
import { customer } from '../customer'
import { session } from '../session'
import { lastChime } from '../tones'
import { txt, type Entry } from './catalog'
import { helper, type Prefs, save, said as saidLine, stir, tipPath, visitor } from './helper'
import { ended, fresh0, localDay, may, MIN, night, pick, said, SHOW_FOR, stopped, AWAY, type Clock, type Mine, type Outcome, type Tip } from './idle'
import { busyNow, quietPage } from './quiet'
import { reach } from './reach'
import { todo } from './todo'
import { firstHere } from './walk'
import './tipStrings'

// the bubble: a tip, or the hello (ZS49); held while a finger, the mouse or
// the keyboard is on it (ZS48)
export const bubble = reactive({ tip: null as Tip | null, intro: false, at: 0, held: false })

// from HelperStub's count: HelperRoot, and this with it, is loaded in a stop
const clock: Clock = { act: stir.act, page: stir.page, back: 0 }
let hiddenAt = 0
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
  if (bubble.tip || bubble.intro) {
    if (!ok) end('ignored')
    else if (!bubble.held && now - bubble.at >= SHOW_FOR) end('ignored')
    return
  }
  const cat = helper.cat, lim = cat?.tip_limits
  if (!ok || spoke || !cat || !lim || !helper.side) return
  if (document.visibilityState !== 'visible' || !document.hasFocus()) return
  if (!stopped(clock, lim.idle, now)) return
  // the quiet times (ZS40): paying, signing in, typing, a call or a video, a
  // chime a moment ago (a new order), a customer's night, too small a window
  if (quietPage(location.pathname) || busyNow()) return
  if (lastChime && now - lastChime < 2 * MIN) return
  if (helper.side === 'customer' && night(new Date().getHours())) return
  if (window.innerHeight < 420) return
  const day = localDay(new Date()), m = mine()
  if (may(m, lim, now, day)) return
  if (!m.intro) {
    spoke = true
    bubble.intro = true; bubble.at = now
    return
  }
  const server = helper.side === 'customer' ? helper.prefs.facts ?? [] : helper.side === 'merchant' ? storeFacts() : []
  if (!server) return // asked; the next second
  const t = pick(cat.tips ?? [], m, {
    path: location.pathname, day, holds: c => holds(c, server),
    open: id => { const e = entryOf(id); return !!e && !reach(helper.side, e).why }, there,
  }, now)
  spoke = true
  if (!t) return
  bubble.tip = t; bubble.at = now
  keep(said(m, t.id, now, day))
  report(t.id, 'shown', day)
}

// end: the bubble goes, and how (ZS45); the hello is said once whatever
export function end(how: Outcome) {
  if (bubble.intro) { bubble.intro = false; bubble.held = false; return }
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
  if (!move && (bubble.tip || bubble.intro) && !bubble.held) end('ignored')
}
// newPage: another page; its own stop and its own tip
export function newPage() {
  if (bubble.tip || bubble.intro) end('ignored')
  clock.page = clock.act = Date.now()
  spoke = false
}
// seen: the tab hidden and shown again; back from ten minutes away is a
// moment too (ZS39)
export function seen(visible: boolean) {
  const now = Date.now()
  if (!visible) { hiddenAt = now; if (bubble.tip || bubble.intro) end('ignored'); return }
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
// button: 看看在哪 on the page it is about, 带我去 to another, none without go
export function button(t: Tip): '' | 'go' | 'show' {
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
