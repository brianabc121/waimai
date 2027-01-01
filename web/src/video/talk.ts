// Which comments of a post fly over its video (docs/VIDEO_DANMAKU_DESIGN.md
// DK3, DK10, DK11), whether this device wants them (DK12), and the second a
// comment is written at (DK16). The rows and the seconds are danmaku.ts,
// loaded with the layer once a video plays.
import { reactive, ref } from 'vue'
import type { FeedPost, PostComment } from '../posts'
import type { Talk } from './danmaku'
import { timesIn } from './watch'

// flies: what everybody reads among the comments, and one's own while it is
// looked at. An answer is not understood away from what it answers (Q6); one
// the store folded is not put over its video, nor one whose writer said so.
const flies = (c: PostComment) => !c.parent_id && !c.folded && c.video_at !== -1 && (c.status === 'published' || (!!c.mine && (c.status === 'checking' || c.status === 'pending')))

// talkOf: the comments to fly over a post's video; null where there is no
// such thing: its comments are off, or the platform switched it off
export function talkOf(p: FeedPost | null | undefined): Talk[] | null {
  if (!p?.danmaku) return null
  return p.comments.filter(flies).map(c => ({ id: c.id, text: c.body, at: said.get(c.id) ?? named(p, c.body) ?? c.video_at, mine: c.mine, just: said.has(c.id) || undefined }))
}

const videoOf = (p: FeedPost) => p.media.find(m => m.t === 'video')
// named: "08:20 那个看着好香" is about 08:20, whenever it was written
export function named(p: FeedPost, text: string): number | undefined {
  for (const x of timesIn(text, videoOf(p)?.secs ?? 0)) if (typeof x !== 'string') return x.at
}

// ---- written while it plays ----
// the player of a post's video that was played, and the second it is at;
// null: at its end, when what is written is about all of it
let player: { url: string; now: () => number | null } | null = null
export function plays(url: string, now: () => number | null) {
  const me = player = { url, now }
  return () => { if (player === me) { player = null; said.clear() } }
}
export function secondOf(p: FeedPost): number | undefined {
  if (!p.danmaku || !player || player.url !== videoOf(p)?.url) return
  const at = player.now()
  return at === null ? undefined : Math.floor(at)
}
// one's own just sent flies at once, not at the second it began to be written
// (DK17); once it has (flew), or the video is left, it is at that one, where
// everybody else sees it (review 1184f67 F20…-10)
const said = reactive(new Map<number, number>())
export function sent(p: FeedPost, id: number) {
  if (p.danmaku && player && player.url === videoOf(p)?.url) { const at = player.now(); if (at !== null) said.set(id, at + 0.1) }
}
export function flew(id: number) { said.delete(id) }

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
