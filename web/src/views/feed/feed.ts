// What the pages of posts share (docs/FEED_PLAZA_DESIGN.md §6): the sheets
// on top of them (writing a comment, reporting, a picture full screen, a
// short note) and the steps every page takes the same way.
import { reactive } from 'vue'
import { isGone, unblock, unhide } from './gone'
import { ApiError } from '../../api'
import type { Router } from 'vue-router'
import { loadCustomer, loginRoute } from '../../customer'
import { t } from '../../i18n'
import { addComment, communityError, likePost, postDetail, savePost, type FeedPost, type PostComment, type PostMedia } from '../../posts'
import { secondOf, sent } from '../../video/talk'

export const fx = reactive({
  // the box to write a comment, or an answer to one. at: the second of the
  // post's video it was opened at; text: written over the video, and sent
  // again from here, where what is asked first can be answered
  write: null as null | { post: FeedPost; reply?: PostComment; slug: string; at?: number; text?: string; asked?: boolean; error?: unknown },
  // handle: the writer, whom the reporter may block at the same time (a person: their page)
  // media: a post with pictures or a video, which may not be the writer's own
  report: null as null | { kind: 'post' | 'comment' | 'news_comment' | 'person'; id: number; handle?: string; media?: boolean },
  // the first time someone writes (§8.1): then is what they were doing
  gate: null as null | { age_min: number; then: () => void },
  // post: whose they are, so that its comments fly over its video
  view: null as null | { media: PostMedia[]; at: number; post?: number },
  // a time of its video pressed in a post or a comment: its player goes there
  seek: null as null | { post: number; at: number; n: number },
  note: '',
  // the last person blocked here: the lists take their posts out
  blocked: '',
  // posts deleted here, and stores hidden here: the lists kept underneath take
  // them out too, not only the page on the screen (F11a-8)
  dropped: [] as number[],
  hiddenBrands: [] as number[],
})

export function jump(post: number, at: number) { fx.seek = { post, at, n: (fx.seek?.n ?? 0) + 1 } }
export function blocked(handle: string) { fx.blocked = handle }
// unblocked, a store shown again: their posts are no longer taken out (gone.ts)
export function unblocked(handle: string) { unblock(fx, handle) }
export function unhidBrand(brandID: number) { unhide(fx, brandID) }
export function dropped(postID: number) { if (!fx.dropped.includes(postID)) fx.dropped.push(postID) }
export function hidBrand(brandID: number) { if (!fx.hiddenBrands.includes(brandID)) fx.hiddenBrands.push(brandID) }
// gonePost: whether a list should no longer show the post
export function gonePost(p: { id: number; brand_id?: number | null; author: { handle?: string } }) { return isGone(fx, p) }

let noteTimer = 0
export function note(s: string) {
  fx.note = s
  clearTimeout(noteTimer)
  noteTimer = window.setTimeout(() => { fx.note = '' }, 2800)
}

// signedIn sends whoever is not signed in to sign in, and back here after
export async function signedIn(router: Router, slug = ''): Promise<boolean> {
  if (await loadCustomer()) return true
  void router.push(loginRoute(router.currentRoute.value.fullPath, slug || undefined))
  return false
}

// a post's likes go to the server one after another, and only the last
// tap's answer is shown: quick taps left the heart and the number apart
// (review 58fcf7d L35)
const liking = new Map<number, Promise<unknown>>()
export async function toggleLike(router: Router, p: FeedPost, slug = '') {
  if (!(await signedIn(router, slug))) return
  const on = !p.liked
  p.liked = on
  p.likes = Math.max(0, p.likes + (on ? 1 : -1))
  const req = (liking.get(p.id) ?? Promise.resolve()).catch(() => null).then(() => likePost(p.id, on))
  liking.set(p.id, req)
  try {
    const out = await req
    if (liking.get(p.id) !== req) return
    liking.delete(p.id)
    p.likes = out.likes; p.liked = out.liked
  } catch (e) {
    if (liking.get(p.id) !== req) return
    liking.delete(p.id)
    p.liked = !on
    p.likes = Math.max(0, p.likes + (on ? -1 : 1))
    note(communityError(e))
  }
}

// 收藏: kept at once on the page, put back when the server says no
const saving = new Map<number, Promise<unknown>>()
export async function toggleSave(router: Router, p: FeedPost, slug = '') {
  if (!(await signedIn(router, slug))) return
  const on = !p.saved
  p.saved = on
  p.saves = Math.max(0, (p.saves ?? 0) + (on ? 1 : -1))
  const req = (saving.get(p.id) ?? Promise.resolve()).catch(() => null).then(() => savePost(p.id, on))
  saving.set(p.id, req)
  try {
    const out = await req
    if (saving.get(p.id) !== req) return
    saving.delete(p.id)
    p.saves = out.saves; p.saved = out.saved
    if (on && firstSave()) note(t('fd.save_done'))
  } catch (e) {
    if (saving.get(p.id) !== req) return
    saving.delete(p.id)
    p.saved = !on
    p.saves = Math.max(0, (p.saves ?? 0) + (on ? -1 : 1))
    note(e instanceof ApiError && e.code === 'TOO_SOON' ? t('fd.save_soon') : communityError(e))
  }
}
// where the kept posts are is said the first time on this device only
function firstSave(): boolean {
  try {
    if (localStorage.getItem('post-save-told')) return false
    localStorage.setItem('post-save-told', '1')
  } catch { return false }
  return true
}

export async function writeComment(router: Router, p: FeedPost, slug: string, reply?: PostComment) {
  if (!p.comments_on) { note(t('fd.comments_off')); return }
  const at = reply ? undefined : secondOf(p)
  if (!(await signedIn(router, slug))) return
  fx.write = { post: p, reply, slug, at }
}

// sayOver sends what was written over a video in full screen (docs/
// VIDEO_DANMAKU_DESIGN.md DK19): '' when it is out, a word to show when it
// waits; null when something is asked first or it did not go: the box, with
// the words in it, opens once the full screen is left. Only what is asked
// there first sends it again by itself (asked): an answer lost on the way may
// be of one that is out (review 1184f67 F20…-6), so it is looked for first.
export async function sayOver(p: FeedPost, slug: string, text: string, at?: number): Promise<string | null> {
  const had = new Set(p.comments.map(c => c.id))
  try {
    const r = await addComment(p.id, text, 0, false, at)
    sent(p, r.id)
    await fresh(p)
    return r.status === 'published' ? '' : t('fd.sent_check')
  } catch (e) {
    const code = e instanceof ApiError ? e.code : ''
    if (code === 'NETWORK') {
      await fresh(p)
      const out = p.comments.find(c => c.mine && !had.has(c.id) && c.body === text)
      if (out) { sent(p, out.id); return out.status === 'published' ? '' : t('fd.sent_check') }
    }
    const asked = code === 'COMMUNITY_GATE' || code === 'KINDNESS'
    fx.write = { post: p, slug, at, text, asked, error: asked ? undefined : e }
    return null
  }
}

export async function reportIt(router: Router, kind: 'post' | 'comment' | 'news_comment' | 'person', id: number, slug = '', handle = '', media = false) {
  if (!(await signedIn(router, slug))) return
  fx.report = { kind, id, handle: handle || undefined, media }
}

// gateOr opens the first-time sheet when that is what stopped the writing,
// and does `then` once it is done; answers whether it did.
export function gateOr(e: unknown, then: () => void): boolean {
  if (!(e instanceof ApiError) || e.code !== 'COMMUNITY_GATE') return false
  fx.gate = { age_min: Number(e.details?.age_min ?? 0), then }
  return true
}

// fresh reads a post again after the reader wrote under it
export async function fresh(p: FeedPost) {
  const d = await postDetail(p.id).catch(() => null)
  if (d) Object.assign(p, d)
}
