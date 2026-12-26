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
import { helper } from './helper'
import { reach } from './reach'
import type { Hit } from './search'
export { isQuestion, sure } from './search'
import { walk } from './walk'

export interface Answer {
  ask_id: number
  via: 'local' | 'model'
  // why the model did not answer: sure, off, limit, budget, failed, dropped
  why?: string
  kind?: 'answer' | 'choose' | 'none'
  say?: string
  entries: string[]
  left?: number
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

const staff = () => helper.who.startsWith('s')
const base = () => staff() ? '/help' : '/customer/helper'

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
    branch_id: staff() ? session.branchId || 0 : 0,
  }
  return post<Answer>(base() + '/ask', body)
}

// told back: clicked 带我去, found the place, 👍 👎 (none takes it back)
export function told(id: number, what: { result?: 'clicked' | 'found' | 'support'; feedback?: 'up' | 'down' | 'none' }) {
  if (!id) return
  void post(`${base()}/asks/${id}/result`, { ...what, device: staff() ? '' : device() }).catch(() => {})
}

// the question the card on screen came from: its 带我去 is told as clicked,
// and the walk's end as found
export const from = reactive({ id: 0, going: false })
export function going() {
  if (!from.id) return
  told(from.id, { result: 'clicked' })
  from.going = true
}
watch(() => walk.found, v => {
  if (v && from.going && from.id) told(from.id, { result: 'found' })
  from.going = false
})
