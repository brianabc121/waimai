// What people do once they looked something up, told to the server so that
// the helper can learn from it (docs/HELPER_GROW_DESIGN.md 第 6 节): what was
// typed and pressed, or typed with nothing pressed (ZS51), a few at once;
// where 带我去 ended and why (ZS52); and "刚才问的是这个吗？" (ZS53): after
// nothing was found, the person finding it on their own within ten minutes
// (taught.ts), the hippo asking once a day at most, five seconds, at a
// moment the tips may speak (ZS40). HelperPanel.vue tells it the look-ups,
// HelperRoot.vue the presses, the pages and the seconds.
import { watch } from 'vue'
import { lastWord, post } from '../api'
import { shared } from './acts'
import { base, branchOf, device, staff } from './ask'
import { titleOf, type Entry } from './catalog'
import { helper } from './helper'
import { localDay } from './idle'
import { reach } from './reach'
import { mayAsk, open, pageOf, PAGE_STAY, reached, short, stepsHere, TEACH_SHOW, type Missed } from './taught'
import { bubble, quietNow } from './tips'
import { onWalkEnd, walk } from './walk'

// As: whose words they are: the side, the person and the store when they were
// typed. The panel goes away after the side did, and what was typed in the
// back office was told as 我的工作台's (review 1184f67 F31-11)
export interface As { base: string; who: string; side: string; device: string; branch_id: number }
export const asNow = (): As => ({ base: base(), who: helper.who, side: helper.side, device: staff() ? '' : device(), branch_id: branchOf() })
const body = (a: As) => ({ side: a.side, device: a.device, branch_id: a.branch_id })

// ---- ZS51: typed, then pressed one (rank from 1; 0 an answer's card) or none ----
export interface Pick { q: string; entry: string; rank: number; page: string; lang: string; taught?: 'yes' | 'no' | 'seen' }
const queue: { p: Pick; as: As }[] = []
export function picked(p: Pick, as = asNow()) {
  if (!as.side || as.who !== helper.who || !p.q.trim()) return
  // the server hides a phone number or an address in it, then keeps 40 characters: cut here first, half of a
  // number would be none any more
  queue.push({ p: { ...p, q: [...p.q.trim()].slice(0, 200).join('') }, as })
  if (queue.length >= 10) flushPicks()
}
// flushPicks sends what is kept: when the panel closes, the page goes away
// or ten are kept
export function flushPicks() {
  const same = (a: As, b: As) => a.base === b.base && a.side === b.side && a.branch_id === b.branch_id
  while (queue.length) {
    const as = queue[0].as, n = queue.findIndex(x => !same(x.as, as))
    const picks = queue.splice(0, Math.min(n < 0 ? queue.length : n, 20)).map(x => x.p)
    void lastWord('POST', as.base + '/picks', { ...body(as), picks }).catch(() => {})
  }
}
if (typeof window !== 'undefined') window.addEventListener('pagehide', flushPicks)

// ---- ZS52: where 带我去 ended ----
let route = ''
onWalkEnd(r => {
  if (!helper.side) return
  void post(base() + '/walks', { ...body(asNow()), entry: r.entry.id, came: r.came, ask_id: r.ask, reached: r.reached, ended: r.ended, anchor: r.anchor, page: route })
    .catch(() => {})
})

// ---- ZS53: "刚才问的是这个吗？" ----
type Mine = Missed & { as: As }
let missed: Mine | null = null
// touched: pressed since nothing was found, on the page touchedOn
let touched = new Set<string>(), touchedOn = ''
// the page entry where the person is now, opened by themselves, and since when
let here: { e: Entry | null; at: number } = { e: null, at: 0 }
// found, waiting for the next second to be asked or kept as seen
let found: { m: Mine; e: Entry; at: number } | null = null
// a busy moment (typing, a chime…) is waited out this long, then it is let go
const WAIT = 60_000

// Nothing of one person is left for the next one on the device: signing out
// goes to another page without loading the site again, and the hippo asked
// the next one about the words of the one before (review 1184f67 F31-1)
watch([() => helper.side, () => helper.who], ([side, now], [sideWas, was]) => {
  if (!(sideWas && side !== sideWas || was && now !== was)) return
  // the same person gone to another side: what they pressed is told as of the side it was on
  if (now === was) flushPicks()
  queue.length = 0
  missed = found = null
  touched = new Set()
  here = { e: null, at: 0 }
  bubble.teach = null
}, { flush: 'sync' })

// missedNow: a look-up found nothing (the model said none, 👎, nothing
// pressed); a later one in its place. Not on a device more than one person
// uses, as the words looked up last (acts.ts)
// Nor of another side: what it has is not what was looked for there.
export function missedNow(m: Omit<Missed, 'at' | 'path'>, as = asNow()) {
  if (!m.q.trim() || shared() || as.side !== helper.side || as.who !== helper.who) return
  missed = { ...m, as, path: location.pathname, at: Date.now() }
  found = null // the one before is not asked about any more (review 1184f67 F31-15)
  touched = new Set()
  here = { e: null, at: 0 }
}
// foundNow: something was found after all (pressed, walked to)
export function foundNow() { missed = found = null }

const usable = (): Entry[] => (helper.cat?.entries ?? []).filter(e => !reach(helper.side, e).why)
// namesOf: the data-help names of what was pressed and of what it is in
function namesOf(el: Element | null): string[] {
  const out: string[] = []
  for (let x = el?.closest?.('[data-help]') ?? null; x; x = x.parentElement?.closest('[data-help]') ?? null) {
    for (const n of (x.getAttribute('data-help') ?? '').split(/\s+/)) if (n) out.push(n)
  }
  return out
}
const mineNow = () => !walk.entry && !helper.panel && !!helper.cat

// pressedOn: a press on the page, not the helper's own
export function pressedOn(el: Element | null) {
  if (!open(missed, Date.now()) || !mineNow() || found) return
  const names = namesOf(el)
  if (!names.length) return
  for (const n of names) touched.add(n)
  const e = reached(usable(), names, touched, location.pathname)
  if (e) find(e)
}
// pageNow: another page (or tab); one 带我去 went to is not the person's own
export function pageNow(path: string) {
  route = path
  // pressed on this page still, when only its tab or its # is another (F31-13)
  if (touchedOn !== location.pathname) { touchedOn = location.pathname; touched = new Set() }
  if (!open(missed, Date.now()) || !mineNow() || !missed) { here = { e: null, at: 0 }; return }
  here = { e: pageOf(usable(), location.pathname, new URLSearchParams(location.search), location.hash, missed.path), at: Date.now() }
}
function find(e: Entry) {
  if (!missed) return
  found = { m: missed, e, at: Date.now() }
  missed = null
  here = { e: null, at: 0 }
}

// asked once a day of a person, whatever side they are on and whoever else
// uses the device; kept here too where nothing can be stored (F31-14)
const ASKED = 'hm.fh.teach.'
const askedHere = new Map<string, string>()
const person = () => helper.who || 'visitor'
const askedDay = () => { try { return localStorage.getItem(ASKED + person()) ?? askedHere.get(person()) ?? '' } catch { return askedHere.get(person()) ?? '' } }
function askedOn(day: string) {
  askedHere.set(person(), day)
  try { localStorage.setItem(ASKED + person(), day) } catch { /* kept here */ }
}
function taughtAs(m: Mine, e: Entry, answer: 'yes' | 'no' | 'seen') {
  if (m.ask) void post(`${m.as.base}/asks/${m.ask}/taught`, { entry: e.id, answer, device: m.as.device }).catch(() => {})
  else { picked({ q: m.q, entry: e.id, rank: 0, page: m.page, lang: m.lang, taught: answer }, m.as); flushPicks() }
}

// tickTeach: a second has gone by; ok: the button is out and nothing else
// of the helper's is on (as tips.tick has it)
export function tickTeach(ok: boolean) {
  const now = Date.now()
  const b = bubble.teach
  // nobody looks: the seconds do not count, on the page and of the question,
  // and it is not asked (review 1184f67 F31-2)
  if (document.visibilityState !== 'visible' || !document.hasFocus()) {
    if (here.e) here.at = now
    if (b) b.at = now
    return
  }
  if (b) {
    if (!b.answered && (!ok || !bubble.held && now - b.at >= TEACH_SHOW)) answerTeach('seen')
    return
  }
  if (!found && here.e && open(missed, now) && mineNow() && now - here.at >= PAGE_STAY && !stepsHere(usable(), touched, location.pathname)) find(here.e)
  if (!found) return
  const { m, e } = found
  const day = localDay(new Date())
  const why = mayAsk({ on: !!helper.cat?.teach, tips: helper.prefs.tips ?? '', askedDay: askedDay(), day, quiet: ok ? quietNow() : 'busy' })
  if (why === 'busy' && now - found.at < WAIT) return
  found = null
  if (why) { taughtAs(m, e, 'seen'); return }
  askedOn(day)
  bubble.teach = { q: short(m.q), title: titleOf(helper.cat, e), at: now, answered: '', m, e }
}

// answerTeach: 是, 不是, or nothing in five seconds; 是 and 不是 say a word
// before it goes
export function answerTeach(a: 'yes' | 'no' | 'seen') {
  const b = bubble.teach
  if (!b || b.answered) return
  taughtAs(b.m as Mine, b.e, a)
  if (a === 'seen') { bubble.teach = null; bubble.held = false; return }
  b.answered = a
  setTimeout(() => { if (bubble.teach === b) { bubble.teach = null; bubble.held = false } }, 1800)
}
