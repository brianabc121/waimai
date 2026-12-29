// 出发前核对订单号 for the staff (docs/HANDOFF_CHECK_DESIGN.md §6.1, Q3, 图
// 05): handing a delivery to its rider ("交给骑手", "派单并出发") or to a
// courier, whoever does it types the last 3 digits on the bag's ticket. The
// hand-over is sent without digits first; when the server asks for them
// (CHECK_REQUIRED, naming the orders) a sheet opens, a row for each bag, each
// row checked as it is typed (POST /merchant/orders/:id/check), and "出发"
// sends the hand-over again with every bag's digits.
import { ref } from 'vue'
import { ApiError } from './api'
import { extend, t } from './i18n'
import { bagText } from './runTag'
import type { HandoffOrder } from './handoffCheck'
import './handoffWords'

extend({
  'hc.sh.go_t': ['派单并出发 · {name}', 'Assign and send · {name}'],
  'hc.sh.hand_t': ['交给骑手 · {name}', 'Hand to the rider · {name}'],
  'hc.sh.sub': ['拿起每个袋子看小票，输订单编号后 3 位。全对了才能出发。', 'Pick up each bag and type the last 3 digits of the order number on its ticket. Only when all are right can it leave.'],
  'hc.sh.go_out': ['出发', 'Send out'],
  'hc.sh.n': ['{go}（{n}/{m} 已核对）', '{go} ({n}/{m} checked)'],
  'hc.sh.ok': ['对了', 'Right'],
  'hc.sh.bags': ['{n} 袋', '{n} bags'],
  'hc.sh.only_assign': ['只派单不出发不用输，骑手取餐时输', 'Assigning without sending needs no digits: the rider types them at pickup'],
  'hc.sh.cr': ['袋子上的小票', "The bag's ticket"],
  'hc.sh.cr_sub': ['订单编号后 3 位', 'Last 3 digits of the order no.'],
  'hc.st.bad': ['{seq} 的号码不对，再看一下小票上大字的 3 位', 'Wrong digits for {seq}: look again at the 3 big digits on the ticket'],
  'hc.st.rider': ['这是 {other} 的小票（派给了 {name}），不是 {seq}', 'That is the ticket of {other} (given to {name}), not {seq}'],
  'hc.st.none': ['这是 {other} 的小票（还没派骑手），不是 {seq}', 'That is the ticket of {other} (no rider yet), not {seq}'],
  'hc.st.gone': ['号码不对：{other} 已经出发或结束了。再看一下 {seq} 小票上大字的 3 位', 'Wrong digits: {other} already left or ended. Look again at the 3 big digits on the ticket of {seq}'],
  'hc.st.wait': ['连续输错 5 次，请 1 分钟后再试', '5 wrong in a row: try again in a minute'],
  'hc.st.wait_t': ['连续输错 5 次，请 {time} 后再试', '5 wrong in a row: try again in {time}'],
})

// the digits typed for each order, by its id
export type Digits = Record<number, string>

// the orders the server asks the digits for, none when it asks for none
export function checkAsked(e: unknown): HandoffOrder[] | null {
  if (!(e instanceof ApiError) || e.code !== 'CHECK_REQUIRED') return null
  const l = (e.details as { orders?: HandoffOrder[] } | undefined)?.orders
  return l?.length ? l : null
}

export const isCheckError = (e: unknown): e is ApiError =>
  e instanceof ApiError && ['CHECK_REQUIRED', 'CHECK_WRONG', 'CHECK_WAIT', 'CHECK_DIGITS'].includes(e.code)

interface WrongDetails extends Partial<HandoffOrder> { other?: HandoffOrder; wait_until?: string }

// checkText says a check the server refused, for the staff
export function checkText(e: ApiError): string {
  if (e.code === 'CHECK_WAIT') return t('hc.st.wait')
  if (e.code === 'CHECK_REQUIRED') return t('hc.required')
  if (e.code === 'CHECK_DIGITS') return t('hc.type')
  if (e.code !== 'CHECK_WRONG') return e.message
  const d = (e.details ?? {}) as WrongDetails
  // as its row calls it: 拼单 07 before #24 (review bea0966 B37-4)
  const seq = bagText(d as HandoffOrder) || d.public_no || ''
  const x = d.other
  if (!x) return t('hc.st.bad', { seq })
  const other = bagText(x) || x.public_no
  if (x.state === 'rider') return t('hc.st.rider', { other, name: x.rider_name ?? '', seq })
  if (x.state === 'none') return t('hc.st.none', { other, seq })
  return t('hc.st.gone', { other, seq })
}

// the order a wrong try was for, and until when the person waits
export const wrongFor = (e: ApiError): number => Number((e.details as WrongDetails | undefined)?.order_id ?? 0)
export const waitUntil = (e: unknown): string =>
  e instanceof ApiError ? (e.details as WrongDetails | undefined)?.wait_until ?? '' : ''

// What the sheet shows: whose hand-over (title), the button's word (go), a
// line under the rows (note); err and wrong: what the hand-over itself said.
export interface CheckSheet {
  title: string; go: string; note?: string
  orders: HandoffOrder[]; err: string; wrong: number; wait: string; busy: boolean
}

// useHandoffCheck: withCheck sends a hand-over (send, with no digits first);
// when the server asks for them it opens the sheet and settles once the
// sheet handed it over (true) or was closed (false). An error that is no
// check's closes the sheet and is the caller's.
export function useHandoffCheck() {
  const sheet = ref<CheckSheet | null>(null)
  let pending: { send: (d: Digits) => Promise<unknown>; resolve: (ok: boolean) => void; reject: (e: unknown) => void } | null = null
  async function withCheck(what: { title: string; go: string; note?: string }, send: (d: Digits) => Promise<unknown>): Promise<boolean> {
    try {
      await send({})
      return true
    } catch (e) {
      const orders = checkAsked(e)
      if (!orders) throw e
      return new Promise<boolean>((resolve, reject) => {
        // a sheet still open for an earlier hand-over gives way: closed, unless it is on its way (then go settles it)
        const old = pending, sending = !!sheet.value?.busy
        pending = { send, resolve, reject }
        sheet.value = { ...what, orders, err: '', wrong: 0, wait: '', busy: false }
        if (!sending) old?.resolve(false)
      })
    }
  }
  async function go(d: Digits) {
    const p = pending, s = sheet.value
    if (!p || !s || s.busy) return
    s.busy = true; s.err = ''; s.wrong = 0
    // the sheet is this hand-over's only while it is still the one waiting: an answer that comes after another
    // hand-over opened its sheet settles its own caller and leaves that sheet alone (review R11 F17-5)
    const shut = () => { if (pending === p) { pending = null; sheet.value = null } }
    try {
      await p.send(d)
    } catch (e) {
      s.busy = false
      if (isCheckError(e) && pending === p) {
        const more = checkAsked(e)
        if (more) s.orders = more
        s.err = checkText(e)
        s.wrong = e.code === 'CHECK_WRONG' ? wrongFor(e) : 0
        s.wait = waitUntil(e) || s.wait
        return
      }
      shut()
      p.reject(e)
      return
    }
    shut()
    p.resolve(true)
  }
  function close() {
    // a hand-over on its way is not called off by closing the sheet: it may well go through, and saying "cancelled"
    // would leave the order selected as if it had not left
    if (sheet.value?.busy) return
    const p = pending
    pending = null; sheet.value = null
    p?.resolve(false)
  }
  return { sheet, withCheck, go, close }
}
