// The messages in a window on a computer (brian 2026-12-16): the top bar's
// message button opens the inbox and the conversations in a window over the
// page, and the window's "全屏" opens the messages page in a new tab. A phone
// and an iPad still go to the messages page.
//
// The window holds the messages page itself in a frame
// (views/im/MessagesPopup.vue), so a conversation there works as it does on
// the page and the page's own sizes fit the window. The page in the frame
// knows it is there by the frame's name: it leaves out the red bar, keeps to
// the messages and hands any other address (a store, an order, the settings,
// signing in again) to the page under the window, and it leaves the calls,
// the number on the icon and the sound of a new message to that page. While
// the window is put away the page in it is as a tab out of sight: nothing is
// marked read there, so the page's button shows what comes in.
import { reactive } from 'vue'
import type { Router } from 'vue-router'
import { imeKey } from './ime'

export const POP_NAME = 'hippo-im-pop'

// popped: this page is the one in the window's frame
export const popped = (() => {
  try { return window.name === POP_NAME && window.parent !== window } catch { return false }
})()

// open: the window shows; ever: it was opened, so its frame is kept (hidden)
// and the conversation open in it is still there next time
export const imPop = reactive({ open: false, ever: false })
// where the window stands: under the button that opened it, its edge lined
// up with the button's (right in a left-to-right page, left in Arabic)
export const popAt = reactive({ top: 68, edge: 16, rtl: false })
let anchor: HTMLElement | null = null

const wideEnough = () => typeof window.matchMedia === 'function' && window.matchMedia('(min-width: 1024px)').matches

// openMessages is what the message button does on a computer: it opens the
// window, or closes it if open, and says true; false leaves the button to go
// to the messages page as before (a phone or an iPad, nobody signed in, a
// click that asks for a new tab).
export function openMessages(e: MouseEvent, signedIn: boolean): boolean {
  if (popped || !signedIn || !wideEnough()) return false
  if (e.metaKey || e.ctrlKey || e.shiftKey || e.altKey || e.button !== 0) return false
  e.preventDefault()
  anchor = e.currentTarget instanceof HTMLElement ? e.currentTarget : null
  place()
  imPop.ever = true
  imPop.open = !imPop.open
  return true
}
export function closeMessages() { imPop.open = false }

// place lines the window up with its button again (the page was resized)
export function place() {
  const rtl = document.documentElement.dir === 'rtl'
  popAt.rtl = rtl
  if (!anchor?.isConnected) return
  const r = anchor.getBoundingClientRect()
  popAt.top = Math.max(8, Math.round(r.bottom + 8))
  popAt.edge = Math.max(12, Math.round(rtl ? r.left - 8 : window.innerWidth - r.right - 8))
}

// ---- the page in the frame ----

// what the frame tells the page under the window
export interface PopNote {
  go?: string // open this address on the page
  call?: { side: 'customer' | 'rider'; base: string } // start a voice call there
  unread?: { total: number; notices?: number } // the numbers on the message buttons
  shown?: boolean // from the page: the window shows, or was put away
  esc?: boolean // Esc was pressed in the frame, and nothing there took it
}
export const POP_TYPE = 'hippo-im-pop'
// the page's first answer to askPage: heard, the real answer follows. Never a
// call's trouble, which is words
export const POP_HEARD = '\u0006heard'
export function tellPage(note: PopNote) {
  try { window.parent.postMessage({ type: POP_TYPE, ...note }, location.origin) } catch { /* the page is gone */ }
}
// askPage tells the page and waits for its answer (a call's trouble, said in the conversation)
export function askPage(note: PopNote): Promise<string> {
  return new Promise(resolve => {
    const ch = new MessageChannel()
    const done = (s: string) => { window.clearTimeout(late); ch.port1.close(); resolve(s) }
    // 15 s for the page to say it heard; then it is the person's time (the
    // browser asking for the microphone), and the answer is waited for: one
    // that came after 15 s, "microphone not allowed", was never shown
    // (review 21f1e0c F10a-15)
    let late = window.setTimeout(() => done(''), 15000)
    ch.port1.onmessage = e => {
      if (e.data === POP_HEARD) { window.clearTimeout(late); late = window.setTimeout(() => done(''), 10 * 60_000); return }
      done(typeof e.data === 'string' ? e.data : '')
    }
    try { window.parent.postMessage({ type: POP_TYPE, ...note }, location.origin, [ch.port2]) } catch { done('') }
  })
}

// keepToMessages: the frame shows the messages and nothing else; any other
// address opens on the page under the window
export function keepToMessages(router: Router) {
  if (!popped) return
  router.beforeEach(to => {
    if (to.matched[0]?.path === '/messages') return true
    tellPage({ go: to.fullPath })
    return false
  })
  hideWithWindow()
  // Esc puts the window away also with the cursor in it: a key pressed in a
  // frame never reaches the page that holds the frame, so with a
  // conversation open and typed in, Esc did nothing (review 21f1e0c
  // F10a-14). Not the Esc that closes something in here (a menu, a picture,
  // the quote over the composer: each marks the key taken, which is asked
  // once all of them heard it) or one that only ends an input method's word
  window.addEventListener('keydown', e => {
    if (e.key !== 'Escape' || imeKey(e)) return
    window.setTimeout(() => { if (!e.defaultPrevented) tellPage({ esc: true }) })
  })
}

// hideWithWindow: the window put away reads as the tab out of sight
// (document.visibilityState, which every conversation asks before marking
// what it shows read), and showing it again as the tab coming back.
function hideWithWindow() {
  const real = Object.getOwnPropertyDescriptor(Document.prototype, 'visibilityState')?.get
  if (!real) return
  let shown = true // the frame loads when the window opens
  try {
    Object.defineProperty(document, 'visibilityState', { configurable: true, get: () => shown ? real.call(document) : 'hidden' })
    Object.defineProperty(document, 'hidden', { configurable: true, get: () => document.visibilityState !== 'visible' })
  } catch { return }
  window.addEventListener('message', e => {
    const d = e.data as ({ type?: string } & PopNote) | null
    if (e.source !== window.parent || e.origin !== location.origin || d?.type !== POP_TYPE || typeof d.shown !== 'boolean') return
    if (d.shown === shown) return
    shown = d.shown
    document.dispatchEvent(new Event('visibilitychange'))
  })
}
