// The number on "messages" (docs/IM_UX_DESIGN.md §5.1, §5.4). The server
// counts it in one place; the profile carries it when it is first read, and
// after that this file asks for the number alone, once for everything that
// happens within a second. While the inbox is on the page its number is the
// one, and nothing is asked (docs/IM_PERF_DESIGN.md LT9). On a store's own
// page the list keeps to that store (§5.9), so the number there is that
// list's.
import { computed, ref } from 'vue'
import { get } from './api'
import { extend } from './i18n'
import { ownSite, ownSlug } from './site'
import { loadProfile, me } from './views/me/me'
import { closeNotes, type ReadHint } from './im/notes'

export const siteUnread = ref<number | null>(null)
let readAt = 0, inboxes = 0, soon = 0, reads = 0
// inboxShown: the inbox is on the page from now until the answer is called
export function inboxShown(): () => void {
  inboxes++
  let left = false
  return () => { if (!left) { left = true; inboxes-- } }
}
// setCount takes the number from whoever read it, notices the unread ones among it
export function setCount(total: number, notices?: number) {
  readAt = Date.now(); reads++
  if (ownSite()) siteUnread.value = total
  else if (me.profile) {
    me.profile.inbox_unread = total
    if (notices !== undefined) { me.profile.unread = notices; me.profile.chat_unread = Math.max(0, total - notices) }
  }
}
// refreshCount reads the number again, at most every 20 seconds. The answer
// of an earlier reading that comes after a later one is dropped: the number
// of before a conversation was read came back (review 1184f67 F06…-5).
export async function refreshCount() {
  if (inboxes || Date.now() - readAt < 20000) return
  readAt = Date.now()
  if (!me.profile) {
    if (!(await loadProfile().catch(() => null))) return
    if (!ownSite()) return // the profile brought it
  }
  const n = ++reads
  try {
    const u = await get<{ total: number; notices: number }>('/customer/unread' + (ownSite() ? `?site=${encodeURIComponent(ownSlug())}` : ''))
    if (n === reads && !inboxes) setCount(u.total, u.notices)
  } catch { /* the number stays as it was */ }
}
// countSoon: something was read, here or on another page or device
export function countSoon() {
  readAt = 0
  if (inboxes || soon) return
  soon = window.setTimeout(() => { soon = 0; void refreshCount() }, 800)
}
// read on another device or page (docs/READ_RECEIPT_DESIGN.md §9): the number
// at once, and that conversation's notifications put away
if (typeof window !== 'undefined') window.addEventListener('live-chat', e => {
  const h = (e as CustomEvent<ReadHint>).detail
  if (!h?.s || !h.r) return
  countSoon()
  if (h.g) closeNotes(h.g)
})
export const inboxCount = computed(() => !me.profile ? 0 : ownSite() ? siteUnread.value ?? 0 : me.profile.inbox_unread ?? 0)
export const countText = (n: number) => n > 99 ? '99+' : String(n)

extend({
  'ix.title': ['消息', 'Messages'],
})
