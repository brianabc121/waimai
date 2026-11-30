// What the pages of posts share (docs/FEED_PLAZA_DESIGN.md §6): the sheets
// on top of them (writing a comment, reporting, a picture full screen, a
// short note) and the steps every page takes the same way.
import { reactive } from 'vue'
import type { Router } from 'vue-router'
import { loadCustomer, loginRoute } from '../../customer'
import { t } from '../../i18n'
import { communityError, likePost, postDetail, type FeedPost, type PostComment, type PostMedia } from '../../posts'

export const fx = reactive({
  // the box to write a comment, or an answer to one
  write: null as null | { post: FeedPost; reply?: PostComment; slug: string },
  report: null as null | { kind: 'post' | 'comment'; id: number },
  view: null as null | { media: PostMedia[]; at: number },
  note: '',
})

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

export async function toggleLike(router: Router, p: FeedPost, slug = '') {
  if (!(await signedIn(router, slug))) return
  const on = !p.liked
  p.liked = on
  p.likes = Math.max(0, p.likes + (on ? 1 : -1))
  try {
    p.likes = (await likePost(p.id, on)).likes
  } catch (e) {
    p.liked = !on
    p.likes = Math.max(0, p.likes + (on ? -1 : 1))
    note(communityError(e))
  }
}

export async function writeComment(router: Router, p: FeedPost, slug: string, reply?: PostComment) {
  if (!p.comments_on) { note(t('fd.comments_off')); return }
  if (!(await signedIn(router, slug))) return
  fx.write = { post: p, reply, slug }
}

export async function reportIt(router: Router, kind: 'post' | 'comment', id: number, slug = '') {
  if (!(await signedIn(router, slug))) return
  fx.report = { kind, id }
}

// fresh reads a post again after the reader wrote under it
export async function fresh(p: FeedPost) {
  const d = await postDetail(p.id).catch(() => null)
  if (d) Object.assign(p, d)
}
