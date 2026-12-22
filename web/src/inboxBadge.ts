// The number on "messages" (docs/IM_UX_DESIGN.md §5.1, §5.4). The server
// counts it in one place; the profile carries it, and the bottom bar reads it
// again when it shows and has not for a while. On a store's own page the list
// keeps to that store (§5.9), so the number there is that list's.
import { computed, ref } from 'vue'
import { get } from './api'
import { extend } from './i18n'
import { ownSite, ownSlug } from './site'
import { loadProfile, me } from './views/me/me'
import { closeNotes, type ReadHint } from './im/notes'

export const siteUnread = ref<number | null>(null)
let readAt = 0
// refreshCount reads the number again, at most every 20 seconds.
export async function refreshCount() {
  if (Date.now() - readAt < 20000) return
  readAt = Date.now()
  const fresh = !me.profile
  if (!(await loadProfile().catch(() => null))) return
  try {
    if (ownSite()) siteUnread.value = (await get<{ unread: number }>(`/customer/inbox?site=${encodeURIComponent(ownSlug())}`)).unread
    else if (!fresh && me.profile) me.profile.inbox_unread = (await get<{ total: number }>('/customer/unread')).total
  } catch { /* the number stays as it was */ }
}
// read on another device or page (docs/READ_RECEIPT_DESIGN.md §9): the number
// at once, and that conversation's notifications put away
if (typeof window !== 'undefined') window.addEventListener('live-chat', e => {
  const h = (e as CustomEvent<ReadHint>).detail
  if (!h?.s || !h.r) return
  readAt = 0
  void refreshCount()
  if (h.g) closeNotes(h.g)
})
export const inboxCount = computed(() => !me.profile ? 0 : ownSite() ? siteUnread.value ?? 0 : me.profile.inbox_unread ?? 0)
export const countText = (n: number) => n > 99 ? '99+' : String(n)

extend({
  'ix.title': ['消息', 'Messages'],
})
