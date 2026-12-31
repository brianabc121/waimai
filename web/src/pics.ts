// The small copies of pictures (docs/PERFORMANCE_DESIGN.md P11). The server
// keeps, beside every public picture, one 320 pixels wide and one of 480. A
// list says how wide it shows a picture and the browser takes the lighter one
// that is sharp enough on its screen:
//   <img v-small="84" :src="it.image_url" …>
// Pages that show the picture large leave v-small out. A picture of a
// conversation has one small copy, 480 wide (docs/IM_PERF_DESIGN.md LT12);
// the server gives the picture itself where there is none. A bubble is as wide
// as its picture up to a limit, so there it is <img v-small.asis>: the copy
// at its own size, not at the width a list would give it, which made a picture
// 300 wide half as large.
import type { ObjectDirective } from 'vue'

const HERE = /^(?:https?:\/\/[^/?#]+)?\/api\/v1\/images\/[0-9a-f]{16,64}$/ // on this server
const CHAT = /^\/api\/v1\/(?:chat-images|group-images|rider-media)\/[0-9a-f]{16,64}$/ // of a conversation
const CDN = /^(https:\/\/[^?#]+\/p\/[0-9a-f]{32})\.jpg$/ // in the object store
// The picture itself is offered only where it is shown wider than this: for a
// card of 190, two in a row on a phone, it weighed eight times what 480
// pixels do, and eyes do not tell them apart (docs/PLAZA_PERF_DESIGN.md PF8).
const WIDE = 300
// What browsers are told of it. It is not known here how wide it is: about
// this, or more.
const FULL = 800

// smallOf is the address of the small copy of a picture, '' for a picture
// that has none (from another site, an avatar, a private file).
export function smallOf(url?: string | null, copy: 's' | 'm' = 's'): string {
  if (!url) return ''
  if (HERE.test(url)) return url + '/' + copy
  if (CHAT.test(url)) return url + '?small=1'
  const m = CDN.exec(url)
  return m ? `${m[1]}-${copy}.jpg` : ''
}

function fit(el: HTMLImageElement, url: unknown, width?: number, asis?: boolean) {
  const small = (width || asis) && typeof url === 'string' ? smallOf(url) : ''
  if (small && asis) {
    el.srcset = smallOf(url as string, 'm') + ' 1x'
  } else if (small) {
    el.sizes = width + 'px'
    const mid = smallOf(url as string, 'm')
    el.srcset = (mid === small ? '' : `${small} 320w, `) + `${mid} 480w` + (width! > WIDE ? `, ${url} ${FULL}w` : '')
  } else if (el.hasAttribute('srcset')) {
    el.removeAttribute('srcset')
    el.removeAttribute('sizes')
  }
}

// Both run before Vue sets src, so that the large one is never asked for.
export const vSmall: ObjectDirective<HTMLImageElement, number | undefined, 'asis'> = {
  created(el, b, vnode) { fit(el, vnode.props?.src, b.value, b.modifiers.asis) },
  beforeUpdate(el, b, vnode, old) {
    if (vnode.props?.src !== old.props?.src || b.value !== b.oldValue) fit(el, vnode.props?.src, b.value, b.modifiers.asis)
  },
}

// A small copy that is not there yet (the store of files is asked directly,
// and it may not have been made): the picture itself instead, before the page
// hears of an error.
export function fallBackToFull(w: Window) {
  w.addEventListener('error', e => {
    const el = e.target
    if (!(el instanceof HTMLImageElement) || !el.srcset || !smallOf(el.getAttribute('src'))) return
    e.stopImmediatePropagation()
    el.removeAttribute('srcset')
    el.removeAttribute('sizes')
  }, true)
}
