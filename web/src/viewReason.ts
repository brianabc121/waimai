// The platform says why it opens a conversation it is not part of
// (docs/SECURITY_DESIGN.md SEC-8). The server answers VIEW_REASON to a page
// that did not say; the page asks once (ViewReasonDialog in views/admin) and
// repeats the answer on the requests of the same conversation for half an
// hour, so that scrolling back or coming back does not ask again.
import { reactive } from 'vue'

export interface ViewWhy { reason: 'report' | 'support' | 'dispute' | 'other'; note: string }

// what is opened: a conversation, or an order's contacts on 订单查询 (docs/ORDER_NO_DESIGN.md §6.3)
export type ViewWhat = 'chat' | 'contacts'
export const viewAsk = reactive<{ open: boolean; what: ViewWhat; answer: ((w: ViewWhy | null) => void) | null }>({ open: false, what: 'chat', answer: null })

const KEY = 'view_reasons'
const KEEP = 30 * 60 * 1000

// the conversation a request is about, however many requests its page makes
function convOf(path: string): string {
  const p = path.split('?')[0]
  let m = /^\/merchant\/branches\/(\d+)\/(?:chats\/(\d+)|im\/c_(\d+))/.exec(p)
  if (m) return `store:${m[1]}:${m[2] ?? m[3]}`
  if ((m = /\/rider-chats\/(\d+)/.exec(p))) return `rider:${m[1]}`
  if ((m = /\/groups\/(\d+)/.exec(p))) return `group:${m[1]}`
  if ((m = /^\/admin\/assistant\/(?:debug\/)?cases\/(\d+)/.exec(p))) return `case:${m[1]}`
  if ((m = /^\/admin\/orders\/(\d+)\/contacts/.exec(p))) return `order:${m[1]}`
  return p
}

function saved(): Record<string, { w: ViewWhy; at: number }> {
  try { return JSON.parse(sessionStorage.getItem(KEY) || '{}') } catch { return {} }
}

export function viewParams(path: string): string {
  const s = saved()[convOf(path)]
  if (!s || Date.now() - s.at > KEEP) return ''
  return `reason=${encodeURIComponent(s.w.reason)}&note=${encodeURIComponent(s.w.note)}`
}

let waiting: Promise<ViewWhy | null> | null = null

// askViewReason opens the dialog; several requests at once share one answer
export function askViewReason(path: string): Promise<ViewWhy | null> {
  if (!waiting) {
    waiting = new Promise<ViewWhy | null>(resolve => {
      viewAsk.answer = w => { viewAsk.open = false; viewAsk.answer = null; waiting = null; resolve(w) }
      viewAsk.what = /^\/admin\/orders\/\d+\/contacts/.test(path) ? 'contacts' : 'chat'
      viewAsk.open = true
    })
  }
  return waiting.then(w => {
    if (w) {
      const s = saved()
      for (const [k, v] of Object.entries(s)) if (Date.now() - v.at > KEEP) delete s[k]
      s[convOf(path)] = { w, at: Date.now() }
      try { sessionStorage.setItem(KEY, JSON.stringify(s)) } catch { /* private mode */ }
    }
    return w
  })
}

export const withParams = (path: string, q: string) => q ? path + (path.includes('?') ? '&' : '?') + q : path
