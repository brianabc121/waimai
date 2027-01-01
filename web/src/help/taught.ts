// "刚才问的是这个吗？" (docs/HELPER_GROW_DESIGN.md ZS53): after a look-up
// found nothing, the person may find it on their own within ten minutes: a
// press on the place of an entry's last step (data-help), or a page of the
// catalog opened by themselves and stayed on. Which entry that is, and
// whether the hippo may ask now. No browser, no Vue: web/tests/helpertaught.test.mjs
// runs it on a clock of its own; signals.ts feeds it the page.
import type { Entry } from './catalog'

export const MIN = 60_000
// how long after nothing was found a find counts (ZS53)
export const TEACH_FOR = 10 * MIN
// the question goes by itself after five seconds
export const TEACH_SHOW = 5000
// a page opened and stayed on this long is found
export const PAGE_STAY = 10_000

// Missed: what was looked up and not found: the question's id (0: a look-up
// with nothing pressed, told with the look-ups), the words as typed (shown
// back to the person only), where and when
export interface Missed { ask: number; q: string; page: string; path: string; lang: string; at: number }

// lastOf: the place of an entry's last step
export const lastOf = (e: Entry) => e.steps?.length ? e.steps[e.steps.length - 1].anchor : ''

// reached: the entry whose last step's place was just pressed (names: the
// data-help names of what was pressed and around it), on this page. A place
// several entries end on (保存) needs an earlier step of the one meant
// touched before (touched: every name pressed since nothing was found); the
// one with the most of them, none when two are as likely.
// A place only one entry of them all ends on is that one's wherever it is: a
// customer's 取消订单 starts on 我的订单 and ends on the order's own page
// (review 1184f67 F31-3).
export function reached(entries: Entry[], names: string[], touched: Set<string>, path: string): Entry | null {
  const all = entries.filter(e => e.steps?.length)
  const only = (e: Entry) => all.filter(x => lastOf(x) === lastOf(e)).length === 1
  const here = all.filter(e => !e.page || e.page === path || names.includes(lastOf(e)) && only(e))
  const ends = here.filter(e => names.includes(lastOf(e)))
  if (!ends.length) return null
  const shared = (e: Entry) => here.filter(x => lastOf(x) === lastOf(e)).length > 1
  const before = (e: Entry) => (e.steps ?? []).slice(0, -1).filter(s => touched.has(s.anchor)).length
  const ranked = ends.map(e => ({ e, n: before(e), alone: !shared(e) }))
    .filter(x => x.alone || x.n > 0)
    .sort((a, b) => b.n - a.n)
  if (!ranked.length || ranked.length > 1 && ranked[0].n === ranked[1].n) return null
  return ranked[0].e
}

// pageOf: the page entry of where the person is (the one of most of its
// query, then its tab); none on the page they asked on, which they did not
// go to find it
export function pageOf(entries: Entry[], path: string, query: URLSearchParams, hash: string, asked: string): Entry | null {
  if (path === asked) return null
  const pages = entries.filter(e => e.kind === 'page' && e.page === path && Object.entries(e.query ?? {}).every(([k, v]) => query.get(k) === v))
    .sort((a, b) => Object.keys(b.query ?? {}).length - Object.keys(a.query ?? {}).length)
  return pages.find(e => e.hash && e.hash === hash) ?? pages.find(e => !e.hash) ?? null
}

// stepsHere: a place of a how-to's steps on this page was touched: what they
// do here is one of those, not the page itself
export const stepsHere = (entries: Entry[], touched: Set<string>, path: string) =>
  entries.some(e => e.steps?.length && e.page === path && e.steps.some(s => touched.has(s.anchor)))

// open: a find still counts
export const open = (m: Missed | null, now: number) => !!m && now - m.at <= TEACH_FOR

// Ask: may the hippo ask now: the platform has it on, the person did not
// set the tips to 安静, not asked yet today (by the person's own day), and
// nothing keeps it quiet (ZS40: typing, paying, a call, a chime, the night…)
export interface Ask { on: boolean; tips: '' | 'more' | 'quiet'; askedDay: string; day: string; quiet: string }
export function mayAsk(a: Ask): '' | 'off' | 'quiet' | 'today' | 'busy' {
  if (!a.on) return 'off'
  if (a.tips === 'quiet') return 'quiet'
  if (a.askedDay === a.day) return 'today'
  if (a.quiet) return 'busy'
  return ''
}

// short: the words shown back, no longer than the bubble takes
export function short(q: string, n = 16): string {
  const cs = [...q.trim()]
  return cs.length > n ? cs.slice(0, n).join('') + '…' : cs.join('')
}
