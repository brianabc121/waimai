// Which comments of a post fly over its video (docs/VIDEO_DANMAKU_DESIGN.md
// DK3, DK10, DK11), and whether this device wants them (DK12). The rows and
// the seconds are danmaku.ts, loaded with the layer once a video plays.
import { ref } from 'vue'
import type { FeedPost, PostComment } from '../posts'
import type { Talk } from './danmaku'
import { timesIn } from './watch'

// flies: what everybody reads among the comments, and one's own while it is
// looked at. An answer is not understood away from what it answers (Q6); one
// the store folded is not put over its video.
const flies = (c: PostComment) => !c.parent_id && !c.folded && (c.status === 'published' || (!!c.mine && (c.status === 'checking' || c.status === 'pending')))

// talkOf: the comments to fly over a post's video; null where there is no
// such thing: its comments are off, or the platform switched it off
export function talkOf(p: FeedPost | null | undefined): Talk[] | null {
  if (!p?.danmaku) return null
  const secs = p.media.find(m => m.t === 'video')?.secs ?? 0
  return p.comments.filter(flies).map(c => {
    // "08:20 那个看着好香" is about 08:20
    const at = timesIn(c.body, secs).find(x => typeof x !== 'string')
    return { id: c.id, text: c.body, at: at && typeof at !== 'string' ? at.at : undefined, mine: c.mine }
  })
}

// on by itself, but not where the device asks for less motion (WCAG 2.2.2);
// what the reader chose is kept on this device
const KEY = 'video-talk'
function read(): boolean {
  try { const s = localStorage.getItem(KEY); if (s) return s === 'on' } catch { /* not allowed */ }
  return !matchMedia('(prefers-reduced-motion: reduce)').matches
}
export const talkOn = ref(read())
export function setTalk(on: boolean) {
  talkOn.value = on
  try { localStorage.setItem(KEY, on ? 'on' : 'off') } catch { /* for this visit */ }
}
