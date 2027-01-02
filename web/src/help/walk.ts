// 带我去 and 看看在哪 (docs/HELPER_DESIGN.md §8). 带我去 goes to the entry's
// page (with its tab or section), lights up the side menu's item there, then
// the places of its steps one at a time, each marked on its page with
// data-help="…", as the opening guide does (guide.ts). A step that waits for
// something to be opened first (an order) waits for its place up to three
// minutes. 看看在哪 stays on the page and lights up where the menu has it.
import { reactive } from 'vue'
import type { Router } from 'vue-router'
import { anchorsOf, boxOf } from '../guide'
import { menuPage, type Entry } from './catalog'

export interface Box { left: number; top: number; width: number; height: number }
// what a walk came from, and how it ended (docs/HELPER_GROW_DESIGN.md ZS52):
// done walked to its end, left for another page, esc stopped (or another
// walk began), timeout waited three minutes for its place, missing a place
// that was not on the page (then anchor says which)
export type Came = 'ask' | 'pick' | 'tip' | 'other'
export type Ended = 'done' | 'left' | 'esc' | 'timeout' | 'missing'
export interface WalkEnd { entry: Entry; came: Came; ask: number; reached: number; ended: Ended; anchor: string }
export const walk = reactive({
  entry: null as Entry | null,
  i: 0,
  // the place lit up now; null while it is waited for
  box: null as Box | null,
  // what the ring is on: a step, or the side menu's item (看看在哪, or the
  // first moment of 带我去)
  on: '' as '' | 'step' | 'menu',
  waiting: false,
  // the last step was done (ZS18)
  found: 0,
})

// The side menus (views/StaffLayout.vue, views/hq/HqLayout.vue,
// views/admin/AdminLayout.vue) open the group a page is in, and the drawer
// on a phone, when they are asked to.
// drawer: open the drawer on a phone too (看看在哪; 带我去 goes to the page instead)
const REVEAL = 'fh:reveal'
export function onReveal(f: (path: string, drawer: boolean) => void): () => void {
  const h = (e: Event) => { const d = (e as CustomEvent<{ path: string; drawer: boolean }>).detail; f(d.path, d.drawer) }
  window.addEventListener(REVEAL, h)
  return () => window.removeEventListener(REVEAL, h)
}
const reveal = (path: string, drawer: boolean) => window.dispatchEvent(new CustomEvent(REVEAL, { detail: { path, drawer } }))

// menuLink: where the menu has the entry's page: the back office's side menu
// (the link with the entry's tab or section when the menu has that), or the
// customer's bottom tabs, where the tab the page is under will do (我的 for
// 我的 › 收货地址)
function menuLink(e: Entry): HTMLElement | null {
  if (!e.page) return null
  const page = menuPage(e.page)
  // the back office's menu, the platform's (views/admin/AdminLayout.vue), or the customer's tabs
  const office = document.querySelector('nav.staffbar') ? 'nav.staffbar' : document.querySelector('nav.adm-side') ? 'nav.adm-side' : ''
  const sel = office ? office + ' a[href]' : 'nav.ctabs a[href], nav.mlinks a[href]'
  const links = [...document.querySelectorAll<HTMLAnchorElement>(sel)].filter(a => a.offsetParent !== null)
  const at = (a: HTMLAnchorElement) => new URL(a.href, location.href)
  const exact = links.filter(a => at(a).pathname === page)
  const want = (a: HTMLAnchorElement) => (!e.hash || at(a).hash === e.hash) && Object.entries(e.query ?? {}).every(([k, v]) => at(a).searchParams.get(k) === v)
  if (exact.length) return exact.find(want) ?? exact[0]
  if (office) return null
  return links.filter(a => at(a).pathname !== '/' && page.startsWith(at(a).pathname + '/'))
    .sort((x, y) => at(y).pathname.length - at(x).pathname.length)[0] ?? null
}

let frame = 0, timer = 0, since = 0, clickOff: (() => void) | null = null
// run: which walk this is. What waited for a page to load finds it changed
// once the walk was ended meanwhile, and does nothing (review bea0966 F31-5).
let run = 0
// lit: a step of this walk was lit up; none, and nothing was found (F31-20)
let lit = false
// pressed: the place lit up was pressed, which may lead to another page (F31-21)
let pressed = false
// trace: the walk of 带我去 (or the hippo's 看看在哪 on its page) as it goes,
// told once it ends; 看看在哪 of the menu has none
let trace: { came: Came; ask: number; reached: number; missing: string; waited: boolean } | null = null
const ends: ((r: WalkEnd) => void)[] = []
export function onWalkEnd(f: (r: WalkEnd) => void) { ends.push(f) }
function told(ended: Ended) {
  const tr = trace, e = walk.entry
  trace = null
  if (!tr || !e) return
  if (ended === 'done' && tr.missing) ended = 'missing'
  if (ended === 'esc' && tr.waited && walk.waiting) ended = 'timeout'
  const r: WalkEnd = { entry: e, came: tr.came, ask: tr.ask, reached: tr.reached, ended, anchor: tr.missing }
  for (const f of ends) f(r)
}

function stop() {
  cancelAnimationFrame(frame); clearTimeout(timer)
  clickOff?.(); clickOff = null
}
export function endWalk(why: Ended = 'esc') {
  told(why)
  stop()
  run++
  lit = pressed = false
  walk.entry = null; walk.box = null; walk.on = ''; walk.waiting = false; walk.i = 0
}

// follow keeps the ring on what it is on as the page scrolls and changes
function follow(find: () => HTMLElement[] | null) {
  cancelAnimationFrame(frame)
  const tick = () => {
    const els = find()
    walk.box = els?.length ? boxOf(els) : null
    frame = requestAnimationFrame(tick)
  }
  tick()
}

// under: path is the entry's page or a page of it (an order of the orders)
const under = (e: Entry, path: string) => !!e.page && (path === e.page || path.startsWith(e.page + '/'))
// movedTo: the page changed: a walk that is not going there ends (ZS17), but
// for a step whose place was pressed and led there
export function movedTo(path: string) {
  const e = walk.entry
  if (!e || under(e, path)) return
  if (walk.on === 'step' && pressed) { pressed = false; return }
  endWalk('left')
}

// showWhere lights up the side menu's item for the entry (看看在哪); false
// when the menu has none to see: it ends, and the caller says where
export async function showWhere(e: Entry): Promise<boolean> {
  endWalk()
  const mine = run
  walk.entry = e
  if (e.page) reveal(menuPage(e.page), true)
  await new Promise(r => setTimeout(r, 260)) // the group and the drawer open
  if (mine !== run) return true
  const a = menuLink(e)
  if (!a) { endWalk(); return false }
  a.scrollIntoView({ block: 'nearest' })
  walk.on = 'menu'
  follow(() => { const x = menuLink(e); return x ? [x] : null })
  timer = window.setTimeout(endWalk, 6000)
  return true
}

const steps = () => walk.entry?.steps ?? []

// takeMe goes to the entry's page and walks its steps (带我去); came and
// ask say what it came from (ZS52).
export async function takeMe(e: Entry, router: Router, came: Came = 'other', ask = 0) {
  endWalk()
  const mine = run
  walk.entry = e
  trace = { came, ask, reached: 0, missing: '', waited: false }
  if (e.page) {
    const here = location.pathname === e.page && Object.entries(e.query ?? {}).every(([k, v]) => new URLSearchParams(location.search).get(k) === v)
    if (!here || e.hash && location.hash !== e.hash) await router.push({ path: e.page, query: e.query, hash: e.hash }).catch(() => null)
    if (mine !== run) return
    reveal(menuPage(e.page), false)
    await new Promise(r => setTimeout(r, 300))
    if (mine !== run) return
    const a = menuLink(e)
    if (a && a.getBoundingClientRect().width && !steps().length) {
      a.scrollIntoView({ block: 'nearest' })
      walk.on = 'menu'
      follow(() => { const x = menuLink(e); return x ? [x] : null })
      timer = window.setTimeout(() => { if (walk.on === 'menu') found() }, 2200)
      return
    }
  }
  if (!steps().length) { found(); return }
  look(0)
}

// firstHere: the first of the entry's steps whose place is on the page now (-1: none)
export const firstHere = (e: Entry) => (e.steps ?? []).findIndex(st => anchorsOf(st.anchor).length > 0)

// walkHere walks the entry's steps from the first one on this page, without
// going anywhere (the hippo's 看看在哪 on the page a tip is about, ZS48)
export function walkHere(e: Entry, from: number, came: Came = 'tip') {
  endWalk()
  walk.entry = e
  trace = { came, ask: 0, reached: 0, missing: '', waited: false }
  look(Math.max(0, from))
}

// look waits for step i's place, then lights it up
function look(i: number) {
  stop()
  const st = steps()[i]
  if (!st) { done(); return }
  walk.i = i; walk.on = 'step'; walk.box = null
  since = Date.now()
  const limit = st.wait ? 3 * 60 * 1000 : 6000
  const poll = () => {
    const els = anchorsOf(st.anchor)
    if (els.length) {
      walk.waiting = false
      lit = true; pressed = false
      if (trace) trace.reached = Math.max(trace.reached, i + 1)
      els[0].scrollIntoView({ block: 'center', behavior: 'smooth' })
      els[0].focus?.({ preventScroll: true })
      // a place marked on every row (each item's 售罄) is lit on the first
      follow(() => anchorsOf(st.anchor).slice(0, 1))
      // pressing the place lit up goes on to the next
      const mine = run
      const onClick = (ev: Event) => {
        if (!anchorsOf(st.anchor).some(x => x.contains(ev.target as Node))) return
        // once: a press on a label comes a second time from its box (F31-6)
        clickOff?.(); clickOff = null
        pressed = true
        setTimeout(() => { if (mine === run && walk.i === i) next() }, 120)
      }
      document.addEventListener('click', onClick, true)
      clickOff = () => document.removeEventListener('click', onClick, true)
      return
    }
    // not here while the next one is (a tab that a phone does not have): on to it
    const ahead = steps()[i + 1]
    if (ahead && anchorsOf(ahead.anchor).length) { look(i + 1); return }
    walk.waiting = true
    if (Date.now() - since > limit) {
      // not on the page: the next one (it still counts in "a/b", as the opening guide does)
      if (st.wait) { walk.waiting = true; if (trace) trace.waited = true; return } // stays, with 继续 on the button
      if (trace && !trace.missing) trace.missing = st.anchor
      look(i + 1)
      return
    }
    timer = window.setTimeout(poll, 400)
  }
  poll()
}

export function next() {
  if (!walk.entry) return
  if (walk.i + 1 >= steps().length) { done(); return }
  look(walk.i + 1)
}
// goOn: 继续, after waiting ran out
export function goOn() {
  if (trace) trace.waited = false
  look(walk.i)
}

// done: past the last step
function done() {
  if (lit) found(); else endWalk('missing')
}
function found() {
  endWalk('done')
  walk.found = Date.now()
}
