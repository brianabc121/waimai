<script setup lang="ts">
// One post on its own page (docs/FEED_PLAZA_DESIGN.md §6.2, §7.4, /p/:id):
// every comment with answers under it, and a box at the bottom to write; a
// store's post has "进店点单" there too. A video plays at the top and stays
// there while the comments are read (docs/PLAZA_VIDEO_DESIGN.md §9, 效果图 04). Notices about comments link here,
// and so does a shared link, which opens without signing in.
// On an iPad or a computer it is the plaza's page with the post in two
// halves, pictures on the left (PostPanes, docs/POST_PAGE_DESIGN.md): "返回"
// over it, and, opened from a list, the one before and after in that list
// (‹ › and the arrow keys, listOrder.ts). Until 2027-01-02 a computer showed
// it in a window over the list.
import { computed, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { cardLink, type CardView } from '../../cards'
import { t } from '../../i18n'
import { communityError, postDetail, type FeedPost } from '../../posts'
import { postEvent, type PostSrc } from '../../postStats'
import { ownSite, storePath } from '../../site'
import { tablet, wide } from '../../wide'
import VideoPlayer from '../../video/VideoPlayer.vue'
import { talkOf } from '../../video/talk'
import { useSteps } from '../plaza/paged'
import PageNav from '../plaza/PageNav.vue'
import PlazaPage from '../plaza/PlazaPage.vue'
import FeedDialogs from './FeedDialogs.vue'
import { fx, toggleLike, toggleSave, writeComment } from './feed'
import PostItem from './PostItem.vue'
import PostMore from './PostMore.vue'
import PostPanes from './PostPanes.vue'

const props = defineProps<{ id: string }>()
const router = useRouter()
const route = useRoute()
const post = ref<FeedPost | null>(null)
const error = ref('')
// where it was opened from: the plaza, a person's page, the store's page, or a link
const src = computed<PostSrc>(() => {
  const from = String(route.query.from ?? '')
  return from === 'plaza' || from === 'person' || from === 'store' || from === 'follow' || from === 'mix' ? from : 'detail'
})
// The page stays when a link goes from one post to another (/p/1 to /p/2):
// the post is read again for the new id, and an answer for the old one is
// dropped (F11a-6). Going along a list the old one stays until then, or the
// page would blink. Each starts at the top: the router leaves the scrolling of
// the list it was opened from, and puts back the page's own after this on
// the way back to it (scrollBehavior).
const { near, step, going } = useSteps(() => Number(props.id))
let seq = 0
watch(() => props.id, async id => {
  const n = ++seq
  if (!going()) post.value = null
  error.value = ''
  window.scrollTo(0, 0)
  try {
    const p = await postDetail(Number(id), src.value === 'plaza' || src.value === 'mix')
    if (n !== seq) return
    post.value = p
    postEvent(p.id, 'open', src.value)
  } catch (e) { if (n === seq) { post.value = null; error.value = communityError(e) } }
}, { immediate: true })
// the video, once there is something to play; its shape, no taller than 4:5
const video = computed(() => { const m = post.value?.media[0]; return m?.t === 'video' && !(post.value?.status === 'preparing' && m.way) ? m : null })
const shape = computed(() => video.value?.w && video.value.h ? Math.max(video.value.w / video.value.h, 0.8) : 16 / 9)
const seek = computed(() => fx.seek && fx.seek.post === post.value?.id ? fx.seek : null)
const talk = computed(() => talkOf(post.value))
const slug = computed(() => post.value?.author.slug ?? '')
// opened by a link there is nothing to go back to: the plaza, whose page this
// is on an iPad or a computer; on a phone a store's post leads to its page
const back = computed(() => post.value?.author.kind === 'customer' || (tablet.value && !ownSite()) ? '/plaza' : slug.value ? storePath(slug.value) : '/')
// "返回"; also once it is deleted, blocked or hidden: back to where it came from
function leave() { if (window.history.state?.back) router.back(); else void router.replace(back.value) }
const order = () => { if (slug.value && post.value) { postEvent(post.value.id, 'enter', src.value); void router.push(storePath(slug.value)) } }
function card(v: CardView) {
  const to = cardLink(v)
  if (to) void router.push(to)
}
</script>

<template>
  <PlazaPage channel="feed" :title="t('fd.detail')" :back="back">
    <!-- on an iPad beside the title; on a computer in a row with "返回" -->
    <template v-if="tablet && !wide" #right><PageNav :near="near" tid="post" @step="step" /></template>
    <PageNav v-if="wide" :near="near" tid="post" back @step="step" @back="leave" />
    <div v-if="error" class="banner bad" data-testid="post-error">{{ error }}</div>
    <div v-else-if="!post" class="muted">{{ t('loading') }}</div>
    <template v-else-if="tablet">
      <div class="pd-two card"><PostPanes :key="post.id" :post="post" :slug="slug" :src="src" @card="card" @gone="leave" /></div>
      <div class="pd-more wide"><PostMore :id="post.id" /></div>
    </template>
    <template v-else>
      <div v-if="video" class="pd-video" :style="{ aspectRatio: String(shape) }"><VideoPlayer :key="video.url" :m="video" :autoplay="src !== 'detail'" :seek="seek" :talk="talk" @half="postEvent(post.id, 'read', src)" /></div>
      <div class="pd card" :class="{ under: video }"><PostItem :key="post.id" :post="post" :slug="slug" detail :split="!!video" :src="src" @card="card" @gone="leave" /></div>
      <div class="pd-more"><PostMore :id="post.id" /></div>
      <div class="pd-bar">
        <button type="button" class="ph" data-testid="detail-write" @click="writeComment(router, post, slug)">{{ post.comments_on ? t('fd.comment_ph') : t('fd.comments_off') }}</button>
        <button type="button" class="lk" :class="{ on: post.liked }" data-testid="detail-like" @click="toggleLike(router, post, slug)">
          <svg viewBox="0 0 24 24" width="20" height="20"><path d="M12 20s-7-4.4-7-10a4 4 0 0 1 7-2.6A4 4 0 0 1 19 10c0 5.6-7 10-7 10z" :fill="post.liked ? 'currentColor' : 'none'" stroke="currentColor" stroke-width="1.8" stroke-linejoin="round" /></svg>
          {{ post.likes }}</button>
        <button v-if="!post.mine" type="button" class="lk sv" :class="{ on: post.saved }" data-testid="detail-save" :aria-pressed="!!post.saved" :aria-label="t(post.saved ? 'fd.saved' : 'fd.save')" @click="toggleSave(router, post, slug)">
          <svg viewBox="0 0 24 24" width="20" height="20"><path d="M6.5 4.5h11V20l-5.5-3.6L6.5 20z" :fill="post.saved ? 'currentColor' : 'none'" stroke="currentColor" stroke-width="1.8" stroke-linejoin="round" /></svg>
          {{ post.saves || '' }}</button>
        <button v-if="post.author.kind === 'brand' && slug" type="button" class="order" data-testid="detail-order" @click="order">{{ t('pz.order_now') }}</button>
      </div>
    </template>
    <FeedDialogs />
  </PlazaPage>
</template>

<style scoped>
.pd.card { padding: 0; overflow: hidden; }
/* room for the bar at the bottom, under the last of "更多推荐" */
.pd-more { margin-bottom: 64px; min-width: 0; }
.pd-more.wide { margin-bottom: 0; }
.pd-video { position: sticky; top: 52px; z-index: 9; width: 100%; max-height: 56vh; background: #000; overflow: hidden; border-radius: 12px; }
.pd-bar { position: fixed; left: 0; right: 0; bottom: 0; z-index: 30; display: flex; gap: 12px; align-items: center; padding: 10px 14px calc(10px + env(safe-area-inset-bottom)); background: var(--paper, #fff); border-top: 1px solid #efe3d1; }
.ph { flex: 1; text-align: start; border: 0; background: #f4ede3; color: var(--muted); border-radius: 999px; padding: 10px 16px; font-size: 14px; cursor: text; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.lk { display: inline-flex; align-items: center; gap: 4px; border: 0; background: none; color: var(--muted); cursor: pointer; font-size: 14px; }
.lk.on { color: var(--red, #9b1c1c); }
.lk.sv.on { color: #b7791f; }
.order { flex: none; border: 0; border-radius: 999px; background: var(--red, #9b1c1c); color: #fff; font-weight: 700; padding: 10px 18px; cursor: pointer; font-size: 14px; }
/* an iPad and a computer: as wide as the plaza's top row; nothing is cut off at its edge, or the halves would not stay in sight */
.pd-two.card { padding: 0; margin: 0; overflow: visible; border-radius: 16px; min-width: 0; }
</style>
