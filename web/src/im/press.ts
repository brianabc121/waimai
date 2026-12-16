// How a message is pressed (docs/IM_UX_DESIGN.md §6.6, §6.7): held half a
// second on a phone, or right-clicked on a computer, it opens its menu;
// pulled to the right past 60 pixels on a phone, it is quoted.
import { t } from '../i18n'
import './msgs'

const HOLD = 500, PULL = 60, SLOP = 10

export function usePress<T>(open: (m: T, at: DOMRect) => void, quote?: (m: T) => void) {
  let timer = 0, x0 = 0, y0 = 0, el: HTMLElement | null = null, msg: T | null = null, pulled = 0, held = false
  const clear = () => { window.clearTimeout(timer); timer = 0 }
  const reset = () => { if (el) { el.style.transform = ''; el.style.transition = '' }; el = null; msg = null; pulled = 0 }
  return {
    // right click, or a press held long on a phone (the browser's own long-press menu is kept away)
    menu(e: MouseEvent, m: T) {
      e.preventDefault()
      if (held) return // the phone's own long press: already open
      open(m, (e.currentTarget as HTMLElement).getBoundingClientRect())
    },
    start(e: TouchEvent, m: T) {
      if (e.touches.length !== 1) return
      el = e.currentTarget as HTMLElement; msg = m; held = false; pulled = 0
      x0 = e.touches[0].clientX; y0 = e.touches[0].clientY
      clear()
      timer = window.setTimeout(() => {
        timer = 0; held = true
        if (el && msg) open(msg, el.getBoundingClientRect())
        reset()
      }, HOLD)
    },
    move(e: TouchEvent) {
      if (!el) return
      const dx = e.touches[0].clientX - x0, dy = e.touches[0].clientY - y0
      if (Math.abs(dx) > SLOP || Math.abs(dy) > SLOP) clear()
      if (!quote || Math.abs(dy) > Math.abs(dx) || dx <= 0) { if (pulled) { el.style.transform = ''; pulled = 0 } return }
      pulled = Math.min(dx, PULL * 1.4)
      el.style.transition = 'none'
      el.style.transform = `translateX(${pulled}px)`
      if (pulled >= PULL && navigator.vibrate) try { navigator.vibrate(6) } catch { /* not everywhere */ }
    },
    // a press held into the menu does not also tap what was under the finger
    end(e?: TouchEvent) {
      clear()
      if (held && e?.cancelable) e.preventDefault()
      if (el && msg && quote && pulled >= PULL) quote(msg)
      if (el) { el.style.transition = 'transform .15s'; el.style.transform = '' }
      // the hold ends with this touch: a later tap on a message that has
      // no menu (and so no start) is a tap again (review 5b80f72 F10a-1)
      el = null; msg = null; pulled = 0; held = false
    },
  }
}

// quoteText is what a quote shows of the message it quotes.
export function quoteText(kind: string, text: string, recalled = false): string {
  if (recalled) return t('ix.quote_gone')
  switch (kind) {
    case 'text': case 'system': return text
    case 'image': case 'photo': return t('ch.kind_image')
    case 'order': return t('ch.kind_order')
    case 'cards': return t('ix.find_card')
    case 'sticker': return t('stk.kind_static')
    case 'voice': return t('ix.find_voice')
    case 'video': return t('ix.find_video')
    default: return text || t('ix.find_card')
  }
}

// RECALL_MS: how long after sending a message can be recalled (the server says the same)
export const RECALL_MS = 15 * 60 * 1000
