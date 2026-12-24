// "正在输入…" (docs/IM_UX_DESIGN.md §6.14). While someone writes, their page
// tells the server at most every 3 seconds; the other side hears it on its
// live stream (live.ts passes it on as a window event "live-typing") and
// shows it for 6 seconds, or until a message of theirs arrives. Nothing is
// stored. Groups have none.
import { computed, reactive, type ComputedRef } from 'vue'
import { post } from '../api'
import { extend, t } from '../i18n'

// Typing is the hint as the server sends it (internal/app/typing.go).
export interface Typing {
  k: string // store, support, rider, deal, job
  id?: number // the conversation as this side knows it
  no?: string // a rider chat on the customer's side: its order's number
  p?: string // support, on the platform's desk: c_<id> or s_<id>
  w: string // who writes: customer, store, platform, rider, bot
  s?: number // seconds it holds
  a?: string // what they do, when it is not writing: "video", sending one (docs/CHAT_VIDEO_DESIGN.md §6.6)
}

// A conversation's key, as the pages name it: store:<thread> (the store's
// desk: store:<customer>), support:0 (the platform's desk: support:c_5),
// rider:<order> (the customer's side: the order's number), deal:<thread>, job:<application>.
export const typingKey = (x: Typing) => x.k === 'support' && x.p ? `support:${x.p}` : `${x.k}:${x.no || (x.id ?? 0)}`

const now = reactive(new Map<string, { w: string; until: number }>())
let listening = false
function listen() {
  if (listening || typeof window === 'undefined') return
  listening = true
  window.addEventListener('live-typing', e => {
    const x = (e as CustomEvent<Typing>).detail
    if (!x?.k || !x.w) return
    const key = typingKey(x), ms = (x.s || 6) * 1000, until = Date.now() + ms
    now.set(key, { w: x.a === 'video' ? x.w + ':video' : x.w, until })
    window.setTimeout(() => { if (now.get(key)?.until === until) now.delete(key) }, ms)
  })
}

// typingOf is who writes in a conversation now ('' when nobody does); who
// sends a video is "<who>:video".
export function typingOf(key: () => string | null | undefined): ComputedRef<string> {
  listen()
  return computed(() => { const k = key(); return (k && now.get(k)?.w) || '' })
}
// typingIn is the same for a list: the inbox reads every row from it.
export function typingIn(key: string): string { listen(); return now.get(key)?.w || '' }
// heard: a message of theirs arrived, so they stopped writing it
export function heard(key: string | null | undefined) { if (key) now.delete(key) }

// what the line says: the assistant, a customer to the store's desk, or
// just "typing…" (a store's customer never learns which member of the staff)
export function typingText(who: string, desk = false): string {
  if (!who) return ''
  if (who.endsWith(':video')) return t('ix.typing_video')
  if (who === 'bot') return t('ix.typing_bot')
  if (desk && who === 'customer') return t('ix.typing_customer')
  return t('ix.typing')
}

// pinger tells the server that this side writes: call it on every key; it
// sends once every 3 seconds at most, and not for an empty box. reset() when
// a message goes: the other side stopped showing it when the message came.
export function pinger(send: () => Promise<unknown>): ((text: string) => void) & { reset(): void } {
  let last = 0
  const ping = (text: string) => {
    if (!text.trim() || Date.now() - last < 3000) return
    last = Date.now()
    void send().catch(() => { /* only a hint */ })
  }
  return Object.assign(ping, { reset() { last = 0 } })
}

// where each side says it writes
// act: "video" while a video of theirs is made and sent, every five seconds
const acting = (act?: string) => act === 'video' ? '?act=video' : ''
export const customerTyping = (kind: string, id: number) => (act?: string) => post('/customer/typing' + acting(act), { kind, id })
// a page that already has its conversation's address: …/typing next to …/read
export const typingAt = (base: string) => (act?: string) => post(base + '/typing' + acting(act))

extend({
  'ix.typing': ['正在输入…', 'typing…'],
  'ix.typing_bot': ['助手正在输入…', 'Assistant is typing…'],
  'ix.typing_customer': ['顾客正在输入…', 'Customer is typing…'],
  'ix.typing_video': ['正在发送视频…', 'sending a video…'],
})
