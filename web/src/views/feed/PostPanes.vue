<script setup lang="ts">
// One post in two halves on a computer (docs/PLAZA_PC_DESIGN.md §7, 效果图
// 03): the pictures or the video large on the left, turned one by one; on
// the right who wrote it, the text, the store and "同款", where, and the
// comments, which scroll on their own; liking, writing and "进店点单" stay
// at the bottom right. A post with no picture is one column. Under a wide
// video is what the post says, and only the talk beside it (docs/
// PLAZA_VIDEO_DESIGN.md §9, 效果图 05). Both the window over the plaza and
// the post's page on a computer show it.
import { computed, ref, watch } from 'vue'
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
import { fx, sayOver, toggleLike, toggleSave, writeComment } from './feed'
import VideoPlayer from '../../video/VideoPlayer.vue'
import PostItem from './PostItem.vue'

const props = defineProps<{ post: FeedPost; slug: string; src: PostSrc }>()
const emit = defineEmits<{ card: [v: CardView]; gone: [] }>()
const router = useRouter()
const media = computed(() => props.post.media)
const at = ref(0)
watch(() => props.post.id, () => { at.value = 0 })
const shown = computed(() => media.value[Math.min(at.value, media.value.length - 1)])
const waiting = computed(() => props.post.status === 'preparing' ? shown.value?.way : undefined)
const film = computed(() => wideVideo(media.value))
// opened here from a list it plays, and the keys are the player's
const opened = computed(() => props.src !== 'detail')
const seek = computed(() => fx.seek?.post === props.post.id ? fx.seek : null)
const talk = computed(() => talkOf(props.post))
// in full screen there is no box beside the video: one in its bar, for who
// is signed in (docs/VIDEO_DANMAKU_DESIGN.md DK19)
const me = ref(false)
void loadCustomer().then(ok => { me.value = ok }, () => null)
const say = (text: string, second?: number) => sayOver(props.post, props.slug, text, second)
const turn = (d: number) => { at.value = (at.value + d + media.value.length) % media.value.length }
const zoom = () => { postEvent(props.post.id, 'open', props.src); fx.view = { media: media.value, at: at.value, post: props.post.id } }
const order = () => { if (props.slug) { postEvent(props.post.id, 'enter', props.src); void router.push(storePath(props.slug)) } }
</script>

<template>
  <div class="pp" :class="{ solo: !media.length, film }" data-testid="post-panes" :data-id="post.id">
    <div v-if="media.length && shown" class="pp-left">
    <div class="pp-media" data-testid="post-media">
      <!-- one's own, not made yet -->
      <div v-if="waiting" class="pp-wait" data-testid="post-media-wait"><img v-if="coverOf(post)" :src="coverOf(post)!.url" alt="" /><span>{{ wayText(waiting) }}</span></div>
      <VideoPlayer v-else-if="shown.t === 'video'" :key="shown.url" :m="shown" :autoplay="opened" :hold="opened" :seek="seek" :talk="talk" :say="me ? say : undefined" @half="postEvent(post.id, 'read', src)" />
      <button v-else type="button" class="pp-pic" :aria-label="t('pz.zoom')" @click="zoom"><img :src="shown.url" alt="" /></button>
      <template v-if="media.length > 1">
        <button type="button" class="pp-turn prev" aria-label="‹" data-testid="post-media-prev" @click="turn(-1)">‹</button>
        <button type="button" class="pp-turn next" aria-label="›" data-testid="post-media-next" @click="turn(1)">›</button>
        <span class="pp-dots"><i v-for="(m, i) in media" :key="i" :class="{ on: i === at }"></i></span>
      </template>
    </div>
    <div v-if="film" class="pp-says"><PostItem :post="post" :slug="slug" detail split part="says" :src="src" @card="v => emit('card', v)" /></div>
    </div>
    <div class="pp-side">
      <div class="pp-scroll">
        <PostItem :post="post" :slug="slug" detail split :part="film ? 'talk' : undefined" :src="src" @card="v => emit('card', v)" @gone="emit('gone')" />
      </div>
      <div class="pp-bar">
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
.pp { display: grid; grid-template-columns: minmax(0, 1.35fr) minmax(360px, 1fr); height: 100%; min-height: 0; background: var(--paper); }
.pp.solo { grid-template-columns: minmax(0, 1fr); }
.pp.film { grid-template-columns: minmax(0, 1fr) minmax(320px, 380px); }
.pp-left { display: grid; grid-template-rows: minmax(0, 1fr); min-height: 0; min-width: 0; }
.film .pp-left { grid-template-rows: auto minmax(0, 1fr); }
.film .pp-media { aspect-ratio: 16 / 9; max-height: 72vh; width: 100%; }
.pp-says { overflow-y: auto; min-height: 0; overscroll-behavior: contain; }
.pp-media { position: relative; min-height: 0; background: #2b1d16; display: grid; place-items: center; overflow: hidden; }
.pp-pic { border: 0; padding: 0; background: none; width: 100%; height: 100%; cursor: zoom-in; display: grid; place-items: center; }
.pp-pic img { max-width: 100%; max-height: 100%; object-fit: contain; display: block; }
.pp-wait { display: grid; justify-items: center; align-content: center; gap: 16px; width: 100%; height: 100%; min-height: 0; color: #f6e6cc; padding: 24px; box-sizing: border-box; text-align: center; line-height: 1.6; }
.pp-wait img { max-width: 80%; max-height: 60%; border-radius: 10px; object-fit: contain; }
.pp-turn { position: absolute; top: 50%; width: 38px; height: 38px; margin-top: -19px; border: 0; border-radius: 50%; background: rgba(255, 250, 242, .9); color: var(--ink); font-size: 24px; line-height: 1; cursor: pointer; display: grid; place-items: center; box-shadow: 0 2px 8px rgba(0, 0, 0, .2); }
.pp-turn.prev { inset-inline-start: 12px; }
.pp-turn.next { inset-inline-end: 12px; }
.pp-dots { position: absolute; bottom: 12px; left: 0; right: 0; display: flex; justify-content: center; gap: 6px; }
.pp-dots i { width: 6px; height: 6px; border-radius: 50%; background: rgba(255, 255, 255, .45); }
.pp-dots i.on { background: #fff; }
.pp-side { display: grid; grid-template-rows: minmax(0, 1fr) auto; min-height: 0; min-width: 0; }
.pp-scroll { overflow-y: auto; min-height: 0; overscroll-behavior: contain; }
.pp-bar { display: flex; gap: 12px; align-items: center; padding: 12px 16px; border-top: 1px solid #efe3d1; background: var(--paper); }
.ph { flex: 1; min-width: 0; text-align: start; border: 0; background: #f4ede3; color: var(--muted); border-radius: 999px; padding: 10px 16px; font-size: 14px; cursor: text; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.lk { display: inline-flex; align-items: center; gap: 4px; border: 0; background: none; color: var(--muted); cursor: pointer; font-size: 14px; flex: none; }
.lk.on { color: var(--red); }
.lk.sv.on { color: #b7791f; }
.order { flex: none; border: 0; border-radius: 999px; background: var(--red); color: #fff; font-weight: 700; padding: 10px 18px; cursor: pointer; font-size: 14px; }
.order:hover { background: var(--red-deep); }
</style>
