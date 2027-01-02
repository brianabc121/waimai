// The unread messages of the customers whose orders are on 全部订单
// (docs/ORDER_UNREAD_DESIGN.md): a tag on each of their orders and a number
// beside "联系顾客". Only these numbers are read again when a conversation of
// the store's changes, not the orders.
import { onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { get } from './api'
import { extend, t } from './i18n'

extend({
  'om.unread': ['未读消息 {n}', 'Unread: {n}'],
  'om.marked': ['未读消息', 'Unread'],
  'om.open': ['打开和这位顾客的聊天', 'Open the chat with this customer'],
})

// at most 99, as brian asked (elsewhere it is "99+")
export const msgCount = (n: number) => Math.min(99, n)
// 0: someone marked the conversation unread by hand
export const msgText = (n: number) => n ? t('om.unread', { n: msgCount(n) }) : t('om.marked')

// as many orders as the server answers about at once (orderUnreadMost)
const MOST = 500

// useOrderMsgs: `of` the orders `ids` gives, for who may open the chats
// (`on`); `soon` reads them again in a moment, several asks being one.
export function useOrderMsgs(bid: number, on: boolean, ids: () => number[]) {
  const of = ref<Record<number, number>>({})
  let timer = 0, seq = 0, owed = false
  async function read() {
    const n = ++seq, all = ids(), parts: number[][] = []
    for (let i = 0; i < all.length; i += MOST) parts.push(all.slice(i, i + MOST))
    const got = await Promise.all(parts.map(p => get<{ unread: Record<number, number> }>(`/merchant/branches/${bid}/chats/of-orders?ids=${p.join(',')}`))).catch(() => null)
    // one that failed leaves the numbers as they were; one of before a later one is dropped
    if (got && n === seq) of.value = Object.assign({}, ...got.map(g => g.unread))
  }
  function soon(ms = 0) {
    if (!on || timer) return
    // nothing of them rings: a tab nobody sees reads them once it is back in view
    if (document.visibilityState !== 'visible') { owed = true; return }
    timer = window.setTimeout(() => { timer = 0; void read() }, ms)
  }
  const back = () => { if (owed && document.visibilityState === 'visible') { owed = false; soon() } }
  if (on) watch(() => ids().join(), () => soon())
  onMounted(() => document.addEventListener('visibilitychange', back))
  onBeforeUnmount(() => { window.clearTimeout(timer); document.removeEventListener('visibilitychange', back) })
  return { of, soon }
}
