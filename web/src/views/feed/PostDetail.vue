<script setup lang="ts">
// One post on its own page (docs/FEED_PLAZA_DESIGN.md §6.2, §7.4, /p/:id):
// every comment with answers under it, and a box at the bottom to write; a
// store's post has "进店点单" there too. Notices about comments link here,
// and so does a shared link, which opens without signing in.
// On an iPad or a computer it is the plaza's page with the post in two
// halves, pictures on the left (PostPanes, docs/PLAZA_PC_DESIGN.md §7); a
// computer opening it from a list sees it in a window over the list instead.
import { computed, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { cardLink, type CardView } from '../../cards'
import { t } from '../../i18n'
import { communityError, postDetail, type FeedPost } from '../../posts'
import { postEvent, type PostSrc } from '../../postStats'
import { storePath } from '../../site'
import { tablet } from '../../wide'
import PlazaPage from '../plaza/PlazaPage.vue'
import FeedDialogs from './FeedDialogs.vue'
import { toggleLike, writeComment } from './feed'
import PostItem from './PostItem.vue'
import PostPanes from './PostPanes.vue'

const props = defineProps<{ id: string }>()
const router = useRouter()
const route = useRoute()
const post = ref<FeedPost | null>(null)
const error = ref('')
// where it was opened from: the plaza, a person's page, the store's page, or a link
const src = computed<PostSrc>(() => {
  const from = String(route.query.from ?? '')
  return from === 'plaza' || from === 'person' || from === 'store' ? from : 'detail'
})
// The page stays when a link goes from one post to another (/p/1 to /p/2):
// the post is read again for the new id, and an answer for the old one is
// dropped (F11a-6).
let seq = 0
watch(() => props.id, async id => {
  const n = ++seq
  post.value = null; error.value = ''
  try {
    const p = await postDetail(Number(id))
    if (n !== seq) return
    post.value = p
    postEvent(p.id, 'open', src.value)
  } catch (e) { if (n === seq) error.value = communityError(e) }
}, { immediate: true })
const slug = computed(() => post.value?.author.slug ?? '')
// a customer's post comes from the plaza; a store's from its page
const back = computed(() => post.value?.author.kind === 'customer' ? '/plaza' : slug.value ? storePath(slug.value) : '/')
// deleted, blocked or hidden: back to where it came from
function gone() { if (window.history.state?.back) router.back(); else void router.replace(back.value) }
const order = () => { if (slug.value && post.value) { postEvent(post.value.id, 'enter', src.value); void router.push(storePath(slug.value)) } }
function card(v: CardView) {
  const to = cardLink(v)
  if (to) void router.push(to)
}
</script>

<template>
  <PlazaPage channel="feed" :title="t('fd.detail')" :back="back">
    <div v-if="error" class="banner bad" data-testid="post-error">{{ error }}</div>
    <div v-else-if="!post" class="muted">{{ t('loading') }}</div>
    <div v-else-if="tablet" class="pd-two card" :class="{ solo: !post.media.length }"><PostPanes :post="post" :slug="slug" :src="src" @card="card" @gone="gone" /></div>
    <template v-else>
      <div class="pd card"><PostItem :post="post" :slug="slug" detail :src="src" @card="card" @gone="gone" /></div>
      <div class="pd-bar">
        <button type="button" class="ph" data-testid="detail-write" @click="writeComment(router, post, slug)">{{ post.comments_on ? t('fd.comment_ph') : t('fd.comments_off') }}</button>
        <button type="button" class="lk" :class="{ on: post.liked }" data-testid="detail-like" @click="toggleLike(router, post, slug)">
          <svg viewBox="0 0 24 24" width="20" height="20"><path d="M12 20s-7-4.4-7-10a4 4 0 0 1 7-2.6A4 4 0 0 1 19 10c0 5.6-7 10-7 10z" :fill="post.liked ? 'currentColor' : 'none'" stroke="currentColor" stroke-width="1.8" stroke-linejoin="round" /></svg>
          {{ post.likes }}</button>
        <button v-if="post.author.kind === 'brand' && slug" type="button" class="order" data-testid="detail-order" @click="order">{{ t('pz.order_now') }}</button>
      </div>
    </template>
    <FeedDialogs />
  </PlazaPage>
</template>

<style scoped>
.pd.card { padding: 0; overflow: hidden; margin-bottom: 64px; }
.pd-bar { position: fixed; left: 0; right: 0; bottom: 0; z-index: 30; display: flex; gap: 12px; align-items: center; padding: 10px 14px calc(10px + env(safe-area-inset-bottom)); background: var(--paper, #fff); border-top: 1px solid #efe3d1; }
.ph { flex: 1; text-align: start; border: 0; background: #f4ede3; color: var(--muted); border-radius: 999px; padding: 10px 16px; font-size: 14px; cursor: text; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.lk { display: inline-flex; align-items: center; gap: 4px; border: 0; background: none; color: var(--muted); cursor: pointer; font-size: 14px; }
.lk.on { color: var(--red, #9b1c1c); }
.order { flex: none; border: 0; border-radius: 999px; background: var(--red, #9b1c1c); color: #fff; font-weight: 700; padding: 10px 18px; cursor: pointer; font-size: 14px; }
@media (min-width: 768px) {
  .pd-bar { position: sticky; border-radius: 12px; border: 1px solid #efe3d1; }
  .pd.card { margin-bottom: 0; }
}
/* the plaza's page is the whole width now (docs/PLAZA_PC_DESIGN.md §21): the post in the middle */
.pd-two.card { padding: 0; overflow: hidden; height: min(780px, calc(100vh - 120px)); min-height: 520px; display: grid; width: 100%; max-width: 1120px; justify-self: center; }
.pd-two.card.solo { max-width: 680px; }
</style>
