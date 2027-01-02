<script setup lang="ts">
// One post in two halves on an iPad or a computer (docs/POST_PAGE_DESIGN.md
// §3): the pictures or the video large on the left, where they stay while the
// page is scrolled; on the right who wrote it, the text, the store and
// "同款", and the comments; liking, writing and "进店点单" stay at the bottom
// of the screen. Nothing scrolls on its own, only the page. A video filmed
// upright is as tall as the screen takes, in half the width. Under a wide
// video is what the post says, and only the talk beside it (docs/
// PLAZA_VIDEO_DESIGN.md §9, 效果图 05). A post with no picture has its words,
// large, and its cards (a group order, a news…) on the left.
import { computed, ref } from 'vue'
import { useRouter } from 'vue-router'
import type { CardView } from '../../cards'
import { loadCustomer } from '../../customer'
import { t } from '../../i18n'
import type { FeedPost } from '../../posts'
import { postEvent, type PostSrc } from '../../postStats'
import { coverOf } from '../../plaza'
import { talkOf } from '../../video/talk'
import { wideVideo } from '../../video/watch'
import { storePath } from '../../site'
import { wayText } from '../../video/strings'
import { useStay } from '../plaza/paged'
import PicBox from '../plaza/PicBox.vue'
import { fx, sayOver, toggleLike, toggleSave, writeComment } from './feed'
import VideoPlayer from '../../video/VideoPlayer.vue'
import PostItem from './PostItem.vue'

const props = defineProps<{ post: FeedPost; slug: string; src: PostSrc }>()
const emit = defineEmits<{ card: [v: CardView]; gone: [] }>()
const router = useRouter()
const media = computed(() => props.post.media)
const at = ref(0)
const shown = computed(() => media.value[Math.min(at.value, media.value.length - 1)])
const waiting = computed(() => props.post.status === 'preparing' ? shown.value?.way : undefined)
const film = computed(() => wideVideo(media.value))
const up = computed(() => media.value[0]?.t === 'video' && !film.value)
// the box has the shape of the first one, so that it stays as it is when they are turned
const shape = computed(() => {
  const m = media.value[0]
  return m?.w && m.h ? Math.min(Math.max(m.w / m.h, up.value ? 9 / 16 : 3 / 4), 16 / 9) : film.value ? 16 / 9 : 4 / 3
})
// a few words are large; many are to be read
const few = computed(() => props.post.body.length <= 140)
const left = ref<HTMLElement | null>(null)
const top = useStay(left)
// opened here from a list it plays, and the keys are the player's
const opened = computed(() => props.src !== 'detail')
const seek = computed(() => fx.seek?.post === props.post.id ? fx.seek : null)
const talk = computed(() => talkOf(props.post))
// in full screen there is no box beside the video: one in its bar, for who
// is signed in (docs/VIDEO_DANMAKU_DESIGN.md DK19)
const me = ref(false)
void loadCustomer().then(ok => { me.value = ok }, () => null)
const say = (text: string, second?: number) => sayOver(props.post, props.slug, text, second)
const zoom = () => { postEvent(props.post.id, 'open', props.src); fx.view = { media: media.value, at: at.value, post: props.post.id } }
const order = () => { if (props.slug) { postEvent(props.post.id, 'enter', props.src); void router.push(storePath(props.slug)) } }
</script>

<template>
  <div class="pp" :class="{ film, up }" data-testid="post-panes" :data-id="post.id">
    <div ref="left" class="pp-left" :style="{ top: top + 'px' }">
    <PicBox v-if="shown" v-model:at="at" :media="media" :shape="shape" :dark="shown.t === 'video'" tid="post-media" @zoom="zoom">
      <template v-if="waiting || shown.t === 'video'" #default>
        <!-- one's own, not made yet -->
        <div v-if="waiting" class="pp-wait" data-testid="post-media-wait"><img v-if="coverOf(post)" :src="coverOf(post)!.url" alt="" /><span>{{ wayText(waiting) }}</span></div>
        <VideoPlayer v-else :key="shown.url" :m="shown" :autoplay="opened" :hold="opened" :seek="seek" :talk="talk" :say="me ? say : undefined" @half="postEvent(post.id, 'read', src)" />
      </template>
    </PicBox>
    <div v-if="film || !media.length" :class="film ? 'pp-says' : ['pp-words', { few }]"><PostItem :post="post" :slug="slug" detail split paned part="says" :src="src" @card="v => emit('card', v)" /></div>
    </div>
    <div class="pp-side">
      <div class="pp-talk">
        <PostItem :post="post" :slug="slug" detail split paned :part="film || !media.length ? 'talk' : undefined" :src="src" @card="v => emit('card', v)" @gone="emit('gone')" />
      </div>
      <div class="pp-bar" data-dock-avoid>
        <button type="button" class="ph" data-testid="detail-write" @click="writeComment(router, post, slug)">{{ post.comments_on ? t('fd.comment_ph') : t('fd.comments_off') }}</button>
        <button type="button" class="lk" :class="{ on: post.liked }" data-testid="detail-like" @click="toggleLike(router, post, slug)">
          <svg viewBox="0 0 24 24" width="20" height="20"><path d="M12 20s-7-4.4-7-10a4 4 0 0 1 7-2.6A4 4 0 0 1 19 10c0 5.6-7 10-7 10z" :fill="post.liked ? 'currentColor' : 'none'" stroke="currentColor" stroke-width="1.8" stroke-linejoin="round" /></svg>
          {{ post.likes }}</button>
        <button v-if="!post.mine" type="button" class="lk sv" :class="{ on: post.saved }" data-testid="detail-save" :aria-pressed="!!post.saved" :aria-label="t(post.saved ? 'fd.saved' : 'fd.save')" @click="toggleSave(router, post, slug)">
          <svg viewBox="0 0 24 24" width="20" height="20"><path d="M6.5 4.5h11V20l-5.5-3.6L6.5 20z" :fill="post.saved ? 'currentColor' : 'none'" stroke="currentColor" stroke-width="1.8" stroke-linejoin="round" /></svg>
          {{ post.saves || '' }}</button>
        <button v-if="post.author.kind === 'brand' && slug" type="button" class="order" data-testid="detail-order" @click="order">{{ t('pz.order_now') }}</button>
      </div>
    </div>
  </div>
</template>

<style scoped>
.pp { --post-text: 17px; display: grid; grid-template-columns: minmax(0, 1.25fr) minmax(0, 1fr); background: var(--paper); border-radius: inherit; }
.pp.up { --box-h: min(780px, calc(100vh - 236px)); grid-template-columns: minmax(0, 1fr) minmax(0, 1fr); }
.pp.film { --box-h: calc(100vh - 290px); grid-template-columns: minmax(0, 1fr) minmax(400px, 27%); }
.pp-left { position: sticky; align-self: start; min-width: 0; padding: 18px; padding-inline-end: 0; }
.pp-wait { display: grid; justify-items: center; align-content: center; gap: 16px; width: 100%; height: 100%; min-height: 0; color: #f6e6cc; padding: 24px; box-sizing: border-box; text-align: center; line-height: 1.6; }
.pp-wait img { max-width: 80%; max-height: 60%; border-radius: 10px; object-fit: contain; }
.pp-says { padding: 16px 4px 4px; }
.pp-words { border-radius: 12px; background: linear-gradient(180deg, #fbefdc, #f6e6cc); padding: 36px 44px; min-height: min(480px, calc(100vh - 236px)); box-sizing: border-box; display: grid; grid-template-columns: minmax(0, 1fr); align-content: center; }
.pp-words.few { --post-text: 24px; }
.pp-words :deep(.fp-cards) { margin-top: 20px; }
.pp-side { display: grid; grid-template-rows: 1fr auto; grid-template-columns: minmax(0, 1fr); min-width: 0; }
.pp-bar { position: sticky; bottom: 0; z-index: 3; display: flex; gap: 12px; align-items: center; padding: 14px 24px; border-top: 1px solid #efe3d1; background: var(--paper); border-end-end-radius: 16px; }
.film .pp-bar { padding: 14px 18px; gap: 10px; }
/* "进店点单" is in the bar: where there is little room, "进店" beside the name goes */
.film :deep(.enter) { display: none; }
.ph { flex: 1; min-width: 0; text-align: start; border: 0; background: #f4ede3; color: var(--muted); border-radius: 999px; padding: 10px 16px; font-size: 14px; cursor: text; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.lk { display: inline-flex; align-items: center; gap: 4px; border: 0; background: none; color: var(--muted); cursor: pointer; font-size: 14px; flex: none; }
.lk.on { color: var(--red); }
.lk.sv.on { color: #b7791f; }
.order { flex: none; border: 0; border-radius: 999px; background: var(--red); color: #fff; font-weight: 700; padding: 10px 18px; cursor: pointer; font-size: 14px; }
.order:hover { background: var(--red-deep); }
@media (min-width: 1600px) { .pp { --post-text: 18px; } }
/* a group order is as wide as the words over it, its picture beside what it says */
@media (min-width: 1280px) {
  .pp-words :deep(.fp-cards), .pp-words :deep(.fp-cards .cmsg) { width: 100%; max-width: none; }
  .pp-words :deep(.cmsg:not(.many) .rpc) { width: 100%; flex-direction: row; }
  .pp-words :deep(.cmsg:not(.many) .rpc-pic) { flex: none; width: 40%; aspect-ratio: auto; min-height: 220px; }
  .pp-words :deep(.cmsg:not(.many) .rpc-pic img) { position: absolute; inset: 0; }
  .pp-words :deep(.cmsg:not(.many) .rpc-body) { flex: 1; gap: 6px; padding: 16px 20px; }
  .pp-words :deep(.cmsg:not(.many) .rpc-title) { font-size: 18px; }
  .pp-words :deep(.cmsg:not(.many) .rpc small) { font-size: 14px; }
  .pp-words :deep(.cmsg:not(.many) .rpc-act) { margin-top: auto; }
  .pp-words :deep(.cmsg:not(.many) .rpc .go) { font-size: 15px; padding: 8px 22px; }
}
@media (max-width: 1279px) {
  .pp.film { grid-template-columns: minmax(0, 1fr) minmax(320px, 34%); }
  .pp :deep(.enter) { display: none; }
}
/* an iPad held upright: two halves, but a wide video over what is said of it */
@media (max-width: 1023px) {
  .pp { --post-text: 16px; grid-template-columns: minmax(0, 1fr) minmax(0, 1fr); }
  .pp-left { padding: 14px; padding-inline-end: 0; }
  .pp-words { padding: 26px 24px; min-height: 300px; }
  .pp-words.few { --post-text: 20px; }
  .pp-bar { padding: 12px 16px; }
  .pp.film { grid-template-columns: minmax(0, 1fr); }
  .film .pp-left { position: static; padding-inline-end: 14px; }
  .film .pp-bar { border-end-start-radius: 16px; }
}
</style>
