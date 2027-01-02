// Thin fetch wrapper. Every write carries X-Requested-With (the API's CSRF check).
import { extend, intlTag, money, t } from './i18n'
import { fixZawgyi, notice } from './zawgyi'
import { askViewReason, viewParams, withParams } from './viewReason'
import './gifts'
import { heard } from './serverClock'
import { feeRefused } from './feeRefused'

extend({
  // refusals added in review 5b80f72 batch 8, said in the page's language
  'e.KIND_IN_USE': ['这种房间或台位还有没做完的预约、在计时的台，先处理完再停用', 'Bookings or timed tables still use this kind: finish them first'],
  'e.INSURED_WAITING': ['还有保价的集运单等着打包或付款，先处理完再关掉保价', 'Insured shipments are waiting to be packed or paid: deal with them first'],
  'e.RIDER_HAS_IT': ['骑手已经取走这单了，不能再改给快递', 'A rider has picked this up already: it cannot go to a courier now'],
  // the outside courier a tap was about: another desk said what came of it (review bea0966 F14-5)
  'e.COURIER_ENDED': ['这次跑腿已经结束了（别的柜台可能记过了，或又叫了新的跑腿），这次没有再记。关掉后看看这一单现在的情况', 'That courier run is over already (another desk may have recorded it, or booked a new courier): nothing was recorded now. Close this and look at the order as it is'],
  // the order's amounts do not price again from its snapshot: no cash is taken for it (LQ5, review 4985cb9 B2-1)
  'e.MONEY_CHECK': ['这单金额验算不对，先不收现金，请联系平台', "This order's amounts do not check: no cash is taken for it. Ask the platform."],
  // an order a friend pays for the customer (docs/PAY_FOR_ME_DESIGN.md DF3, DF10, §7)
  'e.PAY_ASK_UNSEEN': ['{n} 转来的 {s} 还没核对：店里先在“全部订单”里核对，这单才能出门', "{n}'s transfer of {s} is not checked yet: the store checks it under “All orders” before this order leaves"],
  'e.PAY_ASK_WAITS': ['这张单还在等朋友帮忙付款，付好才能接', 'This order still waits for a friend to pay it: it can be accepted once it is paid'],
  'e.PAID_BY_FRIEND': ['这张单是朋友帮忙付的，付好以后只能变少，不能变多。要加请另外下一单', 'A friend paid this order: it can come to less, never to more. Place another order for the rest'],
  'e.PAY_ASK_BUSY': ['朋友正在付这张单，等几分钟再改', 'A friend is paying this order right now: change it in a few minutes'],
  'e.NOT_GOODS': ['这里只能加商品；服务请用“加项目”', 'Only goods can be added here; add services with “Add services”'],
  // a picture link that gives no picture (internal/app/image_links.go)
  'e.IMAGE_LINK': ['有图片链接打不开或不是图片，换一个链接或直接上传图片', 'A picture link could not be opened or is not a picture: use another link or upload the picture'],
  'lim.order': ['“{name}”每单限购 {n} 件', '"{name}": at most {n} per order'],
  'lim.day': ['“{name}”每人每天限购 {n} 件，今天还可以买 {left} 件', '"{name}": at most {n} per person per day; {left} more today'],
  // a new store's limits (docs/MERCHANT_SIGNUP_DESIGN.md §8.2)
  'ns.e.staff': ['新店期（到 {day}）最多 {n} 个员工账号。平台看过没问题后就不限了。', 'A new store (until {day}) has up to {n} staff accounts. The limit ends once the platform has looked at it.'],
  'ns.e.upload': ['新店期（到 {day}）上传的图片和视频共 {n} MB，已经用完。可以先删掉不用的。', 'A new store (until {day}) keeps {n} MB of pictures and videos, which are used up. Delete ones you no longer use.'],
  'ns.e.stored': ['新店期（到 {day}）不能开“充值送”，也不能给会员充值。', 'A new store (until {day}) cannot offer top-ups or top up members.'],
  // a write refused while the merchant can only look for what it owes the platform (docs/PLATFORM_FEE_DESIGN.md §4.9)
  'e.FEE_LOCKED': ['欠平台服务费到了上限，现在只能查看；付清后自动恢复', 'Look-only for unpaid platform service fees: it works again once they are paid off'],
  zawgyi_converted: ['检测到旧的 Zawgyi 编码缅甸文，已自动转换成 Unicode 再保存：“{text}”', 'Burmese in the old Zawgyi encoding was converted to Unicode before saving: "{text}"'],
})

export class ApiError extends Error {
  constructor(public status: number, public code: string, message: string, public details?: any) {
    super(message)
  }
}

// The platform's back office signs in apart from the stores
// (docs/STAFF_ACCESS_DESIGN.md §5.5); its requests say so.
export const apiScope = { admin: false }

// The platform's sign-in ends after 12 hours nobody used it
// (docs/SECURITY_DESIGN.md SEC-6): requests say whether the person touched
// the page in the last 10 minutes, so that what a page left open fetches by
// itself does not keep it going.
let touched = Date.now()
if (typeof window !== 'undefined') {
  for (const ev of ['pointerdown', 'keydown', 'wheel', 'touchstart']) window.addEventListener(ev, () => { touched = Date.now() }, { passive: true, capture: true })
}
const active = () => Date.now() - touched < 10 * 60 * 1000 ? '1' : '0'

// once: what several parts of a page read as it opens (the frame, the page, a
// card of it) is asked for one time: a read begun less than two seconds ago
// answers whoever asks next. A write from this page ends that, so nobody is
// given what was so before it (docs/MERCHANT_PERF_DESIGN.md SD10).
const reads = new Map<string, { at: number; p: Promise<unknown> }>()
export function once<T = any>(path: string): Promise<T> {
  const had = reads.get(path)
  if (had && Date.now() - had.at < 2000) return had.p as Promise<T>
  const p = api<T>('GET', path)
  const mine = { at: Date.now(), p }
  reads.set(path, mine)
  p.catch(() => { if (reads.get(path) === mine) reads.delete(path) }) // one that failed is asked again
  return p
}

// what else a request says (here.ts: that its page is in view), that it did
// not arrive, and that it is answered or lost, with the headers it said it with
export const also = { headers: (_path: string): Record<string, string> => ({}), failed: () => {}, landed: (_says: object) => {} }

export async function api<T = any>(method: string, path: string, body?: unknown, headers: Record<string, string> = {}, why = true, head?: (h: Headers) => void): Promise<T> {
  if (method !== 'GET') reads.clear()
  if (method === 'GET') path = withParams(path, viewParams(path))
  if (method !== 'GET' && body !== undefined) {
    const z = await fixZawgyi(path, body)
    body = z.body
    if (z.converted.length) notice(t('zawgyi_converted', { text: z.converted[0].slice(0, 40) }))
  }
  let res: Response
  const says = also.headers(path), more = { ...says, ...headers }
  try {
    res = await fetch('/api/v1' + path, {
      method,
      credentials: 'same-origin',
      headers: { 'X-Requested-With': 'waimai-web', 'X-Session': apiScope.admin ? 'admin' : 'staff', 'X-Active': active(), ...(body !== undefined ? { 'Content-Type': 'application/json' } : {}), ...more },
      body: body !== undefined ? JSON.stringify(body) : undefined,
    })
  } catch {
    if (more['X-Here']) also.failed()
    throw new ApiError(0, 'NETWORK', 'network error')
  } finally {
    also.landed(says); also.landed(headers)
    if (method !== 'GET') reads.clear() // what was read while it was under way may be from before it
  }
  // what time the server has (serverClock.ts)
  heard(res.headers.get('Date'), res.headers.get('Age'))
  const data = await res.json().catch(() => null)
  if (!res.ok) {
    const e = data?.error ?? {}
    // the platform opening a conversation says why (SEC-8), then it opens
    if (e.code === 'VIEW_REASON' && method === 'GET' && why && await askViewReason(path)) return api<T>(method, path.replace(/[?&]reason=[^&]*&note=[^&]*/, ''), body, headers, false, head)
    // the merchant can only look for what it owes the platform: one dialog says so, on whichever page (feeRefused.ts)
    if (e.code === 'FEE_LOCKED') feeRefused.lock = e.details ?? {}
    throw new ApiError(res.status, e.code ?? 'UNKNOWN', limitText(e) ?? e.message ?? res.statusText, e.details)
  }
  head?.(res.headers)
  return data as T
}

// limitText is what a purchase limit that refused the order says (ITEM_LIMIT),
// so that every page shows it without a case of its own.
const SAID = new Set(['KIND_IN_USE', 'INSURED_WAITING', 'RIDER_HAS_IT', 'NOT_GOODS', 'IMAGE_LINK', 'MONEY_CHECK', 'FEE_LOCKED', 'COURIER_ENDED', 'PAY_ASK_WAITS', 'PAID_BY_FRIEND', 'PAY_ASK_BUSY'])
function limitText(e: { code?: string; details?: any }): string | undefined {
  if (e.code && SAID.has(e.code)) return t('e.' + e.code)
  if (e.code === 'PAY_ASK_UNSEEN' && e.details?.payer) return t('e.PAY_ASK_UNSEEN', { n: e.details.payer, s: money(e.details.amount ?? 0, e.details.currency) })
  if (e.code === 'GIFT_HAS_OPTIONS') return t('gf.has_options')
  if (e.code === 'GIFT_NO_REFUND') return t('gf.no_refund')
  if (e.code === 'CARD_SEND_PAUSED') return t('sd.e_paused') // its text comes with cardSends.ts, which every sending page loads
  if (e.code === 'NEW_STORE_LIMIT' && e.details?.kind) {
    const day = e.details.until ? new Date(e.details.until).toLocaleDateString(intlTag()) : ''
    return t('ns.e.' + e.details.kind, { day, n: e.details.limit ?? 0 })
  }
  if (e.code !== 'ITEM_LIMIT' || !e.details) return undefined
  const d = e.details
  return t(d.kind === 'day' ? 'lim.day' : 'lim.order', { name: d.name ?? '', n: d.limit ?? 0, left: d.left ?? 0 })
}

// lastWord sends a write as the page is closed or put away (keepalive: it
// still goes out when the page is gone). For a save the page would have made
// a moment later anyway; it fails as api() does.
export async function lastWord(method: 'POST' | 'PUT', path: string, body: unknown = {}): Promise<void> {
  let res: Response
  try {
    res = await fetch('/api/v1' + path, { method, credentials: 'same-origin', keepalive: true,
      headers: { 'X-Requested-With': 'waimai-web', 'X-Session': apiScope.admin ? 'admin' : 'staff', 'X-Active': active(), 'Content-Type': 'application/json' },
      body: JSON.stringify(body) })
  } catch {
    throw new ApiError(0, 'NETWORK', 'network error')
  }
  if (res.ok) return
  const e = (await res.json().catch(() => null))?.error ?? {}
  throw new ApiError(res.status, e.code ?? 'UNKNOWN', limitText(e) ?? e.message ?? res.statusText, e.details)
}

export const get = <T = any>(path: string) => api<T>('GET', path)
// getKept reads what the server keeps for a few minutes (internal/httpapi/
// kept.go), and when it was worked out, for KeptAt.vue; fresh works it out anew.
export async function getKept<T = any>(path: string, fresh = false): Promise<{ data: T; at: string }> {
  let at = ''
  const data = await api<T>('GET', fresh ? path + (path.includes('?') ? '&' : '?') + 'fresh=1' : path, undefined, {}, true, h => { at = h.get('X-Kept-At') ?? '' })
  return { data, at }
}
export const post = <T = any>(path: string, body: unknown = {}, headers?: Record<string, string>) => api<T>('POST', path, body, headers)
export const put = <T = any>(path: string, body: unknown) => api<T>('PUT', path, body)
export const patch = <T = any>(path: string, body: unknown) => api<T>('PATCH', path, body)
export const del = <T = any>(path: string, body?: unknown) => api<T>('DELETE', path, body)

// upload sends a file as the raw request body (the API reads it with a size cap).
export async function upload<T = any>(path: string, file: Blob, headers: Record<string, string> = {}): Promise<T> {
  let res: Response
  try {
    res = await fetch('/api/v1' + path, { method: 'POST', credentials: 'same-origin',
      headers: { 'X-Requested-With': 'waimai-web', 'X-Session': apiScope.admin ? 'admin' : 'staff', 'Content-Type': 'application/octet-stream', ...headers }, body: file })
  } catch {
    throw new ApiError(0, 'NETWORK', 'network error')
  }
  const data = await res.json().catch(() => null)
  if (!res.ok) {
    const e = data?.error ?? {}
    if (e.code === 'FEE_LOCKED') feeRefused.lock = e.details ?? {}
    // in the customer's words, as api() says it (a new store's upload limit) (F12-11)
    throw new ApiError(res.status, e.code ?? 'UNKNOWN', limitText(e) ?? e.message ?? res.statusText, e.details)
  }
  return data as T
}

export function newKey(): string {
  return crypto.randomUUID ? crypto.randomUUID() : String(Date.now()) + Math.random().toString(16).slice(2)
}

// blob fetches a file that needs the session (a picture of an import) and
// returns an object URL for it; the caller revokes it when done.
export async function blob(path: string): Promise<string> {
  let res: Response
  try {
    res = await fetch('/api/v1' + path, { credentials: 'same-origin', headers: { 'X-Session': apiScope.admin ? 'admin' : 'staff' } })
  } catch {
    throw new ApiError(0, 'NETWORK', 'network error')
  }
  if (!res.ok) throw new ApiError(res.status, 'UNKNOWN', res.statusText)
  return URL.createObjectURL(await res.blob())
}
