// What people do with posts (docs/FEED_PLAZA_DESIGN.md §5.3, §15): a post
// seen on the screen for a second, opened, or the way into its store. The
// marks are sent a few at a time; the server counts each person once a day,
// a device standing in for someone not signed in.
import type { Directive } from 'vue'

// share: passed on, for the post's heat (docs/PLAZA_HEAT_DESIGN.md §5.1)
// read: read with care (认真看: ten seconds on the post's own page, or half of
// its video; docs/PLAZA_RECO_DESIGN.md §4)
export type PostEventKind = 'view' | 'open' | 'enter' | 'share' | 'read'
// where it happened: the store's page, the plaza, a person's page, a post opened by itself
// mix: in the plaza's "推荐" because the reader follows who wrote it (docs/FOLLOW_DESIGN.md GS84)
export type PostSrc = '' | 'store' | 'plaza' | 'person' | 'detail' | 'group' | 'follow' | 'mix'
interface Mark { id: number; k: PostEventKind; src: PostSrc; via?: string }

// Where in the plaza each card was shown, as its list said (FeedPost.via:
// in "推荐" by how it came there, "near", "hot", "more"): sent with what the
// reader does with the post from the plaza, for the platform's board and for
// what a store reads source by source (docs/PLAZA_RECO_DESIGN.md §11, §12.1).
const vias = new Map<number, string>()
export function postVia(id: number, via?: string) { if (id && via) vias.set(id, via) }

const deviceKey = 'post-device'
let device = ''
// deviceID is this browser's own random mark, nothing else about it (also
// sent when a joining gift is asked for, docs/CUSTOMER_GROUP_DESIGN.md §12.5)
export function deviceID(): string {
  if (device) return device
  try {
    device = localStorage.getItem(deviceKey) ?? ''
    if (!device) {
      device = Array.from(crypto.getRandomValues(new Uint8Array(12)), b => b.toString(16).padStart(2, '0')).join('')
      localStorage.setItem(deviceKey, device)
    }
  } catch {
    // private window: a device for this page only
    if (!device) device = Math.random().toString(36).slice(2, 14).padEnd(12, '0')
  }
  return device
}

const queue: Mark[] = []
// once a page: what was already sent
const sent = new Set<string>()
let timer: ReturnType<typeof setTimeout> | undefined

// The city whose plaza the reader looks at, and where the reader is when
// the plaza knows: a post's numbers are kept city by city too
// (docs/PLAZA_HEAT_DESIGN.md §8), and a post opened from that plaza says
// when it is there from afar (§7.3).
export const reading: { city: number; at: [number, number] | null; name: string } = { city: 0, at: null, name: '' }
export function readingCity(id: number, at: [number, number] | null = null, name = '') {
  // what was seen so far was seen in the city before: sent as that one's
  // (all that waited went as seen in the new one; review d70f746 F12-5)
  if (id !== reading.city) while (queue.length) flush()
  if (id !== reading.city || name) reading.name = name
  reading.city = id; reading.at = at
}

export function postEvent(id: number, k: PostEventKind, src: PostSrc = '') {
  if (!id) return
  // who opened a post or went to the store from it saw it too
  if (k !== 'view') postEvent(id, 'view', src)
  const key = `${id}:${k}:${src}`
  if (sent.has(key)) return
  sent.add(key)
  queue.push({ id, k, src, via: src === 'plaza' || src === 'mix' ? vias.get(id) : undefined })
  if (queue.length >= 40) flush()
  else if (!timer) timer = setTimeout(flush, 3000)
}

export function flush() {
  if (timer) { clearTimeout(timer); timer = undefined }
  if (!queue.length) return
  const events = queue.splice(0, 50)
  // keepalive: it still goes out when the page closes
  void fetch('/api/v1/posts/events', {
    method: 'POST', credentials: 'same-origin', keepalive: true,
    headers: { 'X-Requested-With': 'waimai-web', 'X-Session': 'staff', 'Content-Type': 'application/json' },
    body: JSON.stringify({ device: deviceID(), events, city: reading.city || undefined }),
  }).catch(() => { /* a lost mark is only a number */ })
  if (queue.length) timer = setTimeout(flush, 3000)
}

if (typeof document !== 'undefined') {
  document.addEventListener('visibilitychange', () => { if (document.visibilityState === 'hidden') flush() })
}

// v-post-seen="[id, src]": counts a view once the post has been at least
// half on the screen for a second.
const watched = new WeakMap<Element, { id: number; src: PostSrc; t?: ReturnType<typeof setTimeout> }>()
let observer: IntersectionObserver | undefined
function watch(): IntersectionObserver | undefined {
  if (observer || typeof IntersectionObserver === 'undefined') return observer
  observer = new IntersectionObserver(entries => {
    for (const e of entries) {
      const w = watched.get(e.target)
      if (!w) continue
      if (e.isIntersecting) {
        if (!w.t) w.t = setTimeout(() => { postEvent(w.id, 'view', w.src); observer?.unobserve(e.target); watched.delete(e.target) }, 1000)
      } else if (w.t) {
        clearTimeout(w.t); w.t = undefined
      }
    }
  }, { threshold: 0.5 })
  return observer
}

export const vPostSeen: Directive<Element, [number, PostSrc] | undefined> = {
  mounted(el, b) {
    if (!b.value || !b.value[0]) return
    const o = watch()
    if (!o) return
    watched.set(el, { id: b.value[0], src: b.value[1] })
    o.observe(el)
  },
  beforeUnmount(el) {
    const w = watched.get(el)
    if (w?.t) clearTimeout(w.t)
    watched.delete(el)
    observer?.unobserve(el)
  },
}
