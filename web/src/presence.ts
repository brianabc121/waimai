// 在线和多久前在线 (docs/IM_UX_DESIGN.md §6.18). A page in front of its
// person says so (here.ts); the other side of a conversation sees "在线", or
// how long ago they were. What a page may show comes with the conversation
// (presence on its answer); this file says what a presence reads as.
import { ref } from 'vue'
import { extend, intlTag, t } from './i18n'

extend({
  'onl.online': ['在线', 'Online'],
  'onl.just': ['刚刚在线', 'Online just now'],
  'onl.min': ['{n} 分钟前在线', 'Online {n} min ago'],
  'onl.hour': ['{n} 小时前在线', 'Online {n} h ago'],
  'onl.day': ['{n} 天前在线', 'Online {n} days ago'],
  'onl.date': ['{date} 在线', 'Online {date}'],
  // a store's and the platform's: someone there, not one person
  'onl.store_online': ['店员在线', 'Staff online'],
  'onl.store_ago': ['店员{t}', 'Staff: {t}'],
  'onl.support_online': ['客服在线', 'Support online'],
  'onl.support_ago': ['客服{t}', 'Support: {t}'],
})

export interface Presence { online: boolean; seen_at: string; who?: 'store' | 'support' }

// now moves every 30 seconds, so that "3 分钟前" grows by itself
export const now = ref(Date.now())
if (typeof window !== 'undefined') window.setInterval(() => { now.value = Date.now() }, 30000)

// ago is how long ago they were online, in words: "5 分钟前在线"
export function ago(p: Presence, at = now.value): string {
  if (p.online) return t('onl.online')
  const s = Math.max(0, (at - Date.parse(p.seen_at)) / 1000)
  if (s < 60) return t('onl.just')
  if (s < 3600) return t('onl.min', { n: Math.floor(s / 60) })
  if (s < 86400) return t('onl.hour', { n: Math.floor(s / 3600) })
  if (s < 30 * 86400) return t('onl.day', { n: Math.floor(s / 86400) })
  return t('onl.date', { date: new Date(p.seen_at).toLocaleDateString(intlTag(), { year: 'numeric', month: 'short', day: 'numeric' }) })
}

// presenceText is the words for the other side: a person; a store ("店员在线")
// or the platform ("客服在线"), whose seat is someone of theirs.
export function presenceText(p: Presence, who: '' | 'store' | 'support' = '', at = now.value): string {
  if (!who) return ago(p, at)
  return p.online ? t(`onl.${who}_online`) : t(`onl.${who}_ago`, { t: ago(p, at) })
}
