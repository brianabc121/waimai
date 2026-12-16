// "Copy card" on the customer's pages, pasted into a conversation later
// (docs/CARD_MESSAGE_DESIGN.md §6.6). Copying does two things:
//
//  1. this browser remembers the card just copied, for 30 minutes, for the
//     customer signed in (another customer, or none, does not see it);
//  2. the system clipboard gets a line of text and a link that make sense
//     pasted anywhere else. No prices: what is written there cannot be changed.
//
// The pages never read the system clipboard (navigator.clipboard.readText):
// only what the customer pastes themselves reaches a page (§6.6.6).
import { reactive } from 'vue'
import { customer, loadCustomer } from './customer'
import { extend, t } from './i18n'
import { offersPath, ownSite } from './site'
import type { CardView } from './cards'
import { clipLinkFor, type CardRef } from './cardRefs'

export const CLIP_FOR = 30 * 60 * 1000 // Q27
const KEY = 'card-clip'

// What is remembered of a copied card: enough to show it small.
export interface Clip { card: CardRef; name: string; pic?: string; store?: string; slug?: string; who: string; at: number
  // the conversations where the customer closed the "paste it?" hint
  dismissed?: string[] }

export const clip = reactive<{ now: Clip | null; toast: string; copied: boolean }>({ now: null, toast: '', copied: false })

function read(): Clip | null {
  try {
    const c = JSON.parse(localStorage.getItem(KEY) || 'null') as Clip | null
    if (!c || !c.card || Date.now() - c.at > CLIP_FOR) return null
    return c
  } catch { return null }
}
function write(c: Clip | null) {
  try { if (c) localStorage.setItem(KEY, JSON.stringify(c)); else localStorage.removeItem(KEY) } catch { /* a private window */ }
}

// currentClip is the card copied in the last 30 minutes by the customer signed in now.
export function currentClip(): Clip | null {
  const c = read()
  clip.now = c && customer.verified && c.who === customer.phone ? c : null
  return clip.now
}
export function dropClip() { write(null); clip.now = null }
// clipView is the remembered card, shown until the server says what it is now
export const clipView = (c: Clip): CardView => ({ k: c.card.k, id: c.card.id, b: c.card.b, state: 'ok', name: c.name, pic: c.pic, store: c.store, slug: c.slug })
// dismissHere stops the hint in one conversation for this card (§6.6.4).
export function dismissHere(where: string) {
  const c = read()
  if (!c) return
  c.dismissed = [...new Set([...(c.dismissed ?? []), where])]
  write(c); clip.now = c
}

// The text and the link for the system clipboard, as §6.6.2 writes them.
export interface ClipText { text: string; link: string }
export function clipLink(card: CardRef, slug: string, publicNo = ''): string {
  return clipLinkFor(location.origin, card, { store: ownSite() ? '/' : `/mall/s/${slug}`, offers: offersPath(slug) }, publicNo)
}

export async function toClipboard(s: string): Promise<boolean> {
  try {
    // in the tap itself: Safari refuses a write that waits for the server
    if (navigator.clipboard?.writeText) { await navigator.clipboard.writeText(s); return true }
  } catch { /* some in-app browsers refuse */ }
  try {
    const el = document.createElement('textarea')
    el.value = s; el.setAttribute('readonly', ''); el.style.position = 'fixed'; el.style.opacity = '0'
    document.body.appendChild(el); el.select()
    const ok = document.execCommand('copy')
    el.remove()
    return ok
  } catch { return false }
}

// rememberCard keeps a card as the copied one without the system clipboard:
// a link pasted in the wrong conversation, carried to the right one
export function rememberCard(c: Omit<Clip, 'who' | 'at'>) {
  if (!customer.verified) return
  const now: Clip = { ...c, who: customer.phone, at: Date.now(), dismissed: [] }
  write(now); clip.now = now
}

let hide = 0
// copyCard remembers the card and writes its text and link to the clipboard;
// a toast says where to paste it.
export async function copyCard(c: Omit<Clip, 'who' | 'at'>, words: string, publicNo = ''): Promise<void> {
  const link = clipLink(c.card, c.slug ?? '', publicNo)
  const written = toClipboard(`${words} ${link}`) // started in the tap itself, before anything waits
  // remembered for the customer signed in, whom the page may not have asked about yet
  await loadCustomer()
  const now: Clip = { ...c, who: customer.verified ? customer.phone : '', at: Date.now(), dismissed: [] }
  write(now); clip.now = customer.verified ? now : null
  const ok = await written
  clip.copied = ok
  clip.toast = t(ok ? 'cc.copied' : 'cc.copied_app')
  clearTimeout(hide)
  hide = window.setTimeout(() => { clip.toast = '' }, 3000)
}

extend({
  'cc.copy': ['复制卡片', 'Copy card'],
  'cc.copied': ['已复制卡片，可以到消息里粘贴给商家或平台客服', 'Card copied. Paste it to the store or support in Messages'],
  'cc.copied_app': ['已复制卡片，到消息里粘贴', 'Card copied. Paste it in Messages'],
  'cc.go_paste': ['去粘贴', 'Paste'],
  'cc.my_coupon': ['我在{store}的券：{words}，{date} 到期', 'My coupon at {store}: {words}, until {date}'],
  'cc.platform_coupon': ['我的平台券：{words}，{date} 到期', 'My platform coupon: {words}, until {date}'],
  'cc.order': ['{store} 订单 {no}', '{store} order {no}'],
  'cc.coupon': ['{store} · {words} 券', '{store} · {words} coupon'],
  // the messages list
  'cc.bar': ['刚复制的卡片', 'The card you just copied'], 'cc.pick_chat': ['选一个会话粘贴', 'Pick a conversation to paste it in'],
  'cc.no_chat': ['还没有能收这张卡片的会话', 'No conversation can take this card yet'],
  'cc.new_store': ['{store}（这张卡片的店）', '{store} (this card’s store)'], 'cc.paste': ['粘贴', 'Paste'],
  // where a copied link leads
  'cc.not_yours': ['这是别人的券，你看不到', 'This is someone else’s coupon'],
  'cc.no_order': ['看不到这张订单，只有下单的人登录后才能看到', 'This order cannot be shown. Only whoever placed it can see it, signed in.'],
})
