// Asking the model (docs/HELPER_DESIGN.md §7.3, §10): when the person presses
// 问 or Enter, a question the browser's search is sure of opens its card at
// once (and is only told to the server, for the numbers); any other goes to
// the server, which asks the model to pick among the catalog's entries. The
// answer is one sentence and one to three cards, two to four options to pick
// from, or "nothing here does that". What came of it (带我去 clicked, the
// place found, 👍 👎) is told back.
import { reactive, watch } from 'vue'
import { post } from '../api'
import { session } from '../session'
import type { Entry } from './catalog'
import { shared } from './acts'
import { helper } from './helper'
import { reach } from './reach'
import type { Hit } from './search'
export { isQuestion, sure } from './search'
import { walk } from './walk'

export interface Answer {
  ask_id: number
  // card: an answer the helper wrote, in trial (docs/HELPER_GROW_DESIGN.md ZS74)
  via: 'local' | 'model' | 'card'
  // why the model did not answer: sure, off, limit, budget, failed, dropped
  why?: string
  kind?: 'answer' | 'choose' | 'none'
  say?: string
  entries: string[]
  left?: number
  // what they look for is a thing many look for that the app does not
  // have (ZS63): where nothing is found, the helper says it noted it
  noted?: boolean
}

// a visitor's device: a random name kept in this browser, so that the
// server counts a visitor's questions (ZS24) and knows their own
const DEV = 'hm.fh.dev'
export function device(): string {
  try {
    let d = localStorage.getItem(DEV)
    if (!d) {
      d = Array.from(crypto.getRandomValues(new Uint8Array(12)), x => x.toString(16).padStart(2, '0')).join('')
      localStorage.setItem(DEV, d)
    }
    return d
  } catch { return '' }
}

export const staff = () => helper.who.startsWith('s')
export const base = () => staff() ? '/help' : '/customer/helper'
// the store a member of staff asks as of; the platform's back office is no
// store's (a platform admin may have one open)
export const branchOf = () => staff() && helper.side !== 'admin' ? session.branchId || 0 : 0

// blocked: the side's entries this person cannot use now and why (reach.ts),
// for the model to know
function blocked(entries: Entry[], side: string): Record<string, string> {
  const out: Record<string, string> = {}
  for (const e of entries) { const r = reach(side, e); if (r.why) out[e.id] = r.why }
  return out
}

export interface AskOpts { q: string; page: string; lang: string; hits: Hit[]; sure: boolean; follows?: number }
export async function ask(o: AskOpts): Promise<Answer> {
  const side = helper.side || 'customer'
  const body = {
    side, q: o.q, page: o.page, lang: o.lang, sure: o.sure, follows: o.follows || 0,
    local: o.hits.slice(0, 8).map(h => h.e.id),
    blocked: o.sure ? {} : blocked(helper.cat?.entries ?? [], side),
    device: staff() ? '' : device(),
    branch_id: branchOf(),
  }
  return post<Answer>(base() + '/ask', body)
}

// told back: clicked 带我去, found the place, 👍 👎 (none takes it back), with
// 👎 what was wrong at a tap (docs/HELPER_GROW_DESIGN.md ZS54) and in words (ZS18)
export type Wrong = 'not_this' | 'no_button' | 'unclear' | 'other'
export function told(id: number, what: { result?: 'clicked' | 'found' | 'support'; entry?: string; feedback?: 'up' | 'down' | 'none'; wrong?: Wrong; note?: string }) {
  if (!id) return
  void post(`${base()}/asks/${id}/result`, { ...what, device: staff() ? '' : device() }).catch(() => {})
}

// the question the card on screen came from: its 带我去 is told as clicked,
// with the entry of the card (an answer may show several), and the walk's
// end as found
export const from = reactive({ id: 0, going: false })
export function going(entry: string) {
  if (!from.id) return
  told(from.id, { result: 'clicked', entry })
  from.going = true
}
// one ended before that was not (and another walk's end, a tip's, is not this
// question's: review bea0966 F31-24)
watch(() => [walk.found, walk.entry] as const, ([v, e], [was]) => {
  if (v === was && e) return
  if (v !== was && from.going && from.id) told(from.id, { result: 'found' })
  from.going = false
})

// 问人工客服 (ZS31): the question goes to the platform's support as a card, the
// one asked, or what is in the box (kept only, never asked); the answer is
// where the conversation is. A visitor logs in first.
export interface SupportOpts { askID: number; q: string; page: string; lang: string; hits: Hit[] }
export async function toSupport(o: SupportOpts): Promise<string> {
  const side = helper.side || 'customer'
  const body = {
    side, ask_id: o.askID, q: o.askID ? '' : o.q, page: o.page, lang: o.lang,
    local: o.hits.slice(0, 8).map(h => h.e.id),
    device: staff() ? '' : device(),
    branch_id: staff() ? session.branchId || 0 : 0,
  }
  const out = await post<{ to: string; ask_id?: number }>(base() + '/support', body)
  return out.to
}

// 当天的问答 (§7.7): what was asked today and what came back, kept in this
// browser by side so that the panel shows it again when it opens; by the
// person who asked, never on a shared device (ZS34)
export interface Turn { q: string; a: Answer; vote?: '' | 'up' | 'down' }
const DAY = 'hm.fh.day.'
const dayNow = () => new Date().toLocaleDateString('en-CA')
export function turnsToday(): Turn[] {
  if (!helper.side || shared()) return []
  try {
    const v = JSON.parse(localStorage.getItem(DAY + helper.side) ?? 'null')
    return v && v.day === dayNow() && v.who === helper.who && Array.isArray(v.turns) ? v.turns : []
  } catch { return [] }
}
export function keepTurn(t: Turn) {
  if (!helper.side || shared() || !t.a.ask_id || !t.a.kind) return
  const turns = [t, ...turnsToday().filter(x => x.a.ask_id !== t.a.ask_id)].slice(0, 10)
  try { localStorage.setItem(DAY + helper.side, JSON.stringify({ day: dayNow(), who: helper.who, turns })) } catch { /* not kept */ }
}
export function forgetTurns() {
  if (helper.side) try { localStorage.removeItem(DAY + helper.side) } catch { /* nothing */ }
}
