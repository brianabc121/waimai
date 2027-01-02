<script setup lang="ts">
// One post, the way a moments feed shows it (docs/FEED_PLAZA_DESIGN.md §6.2):
// who wrote it, the text folded after six lines, the pictures in a grid, a
// video behind its poster, the cards, the time, likes and comments. On the
// post's own page (detail) every comment shows, with answers under it.
import { computed, nextTick, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { post as send } from '../../api'
import { cardKey, cardLink, type CardView } from '../../cards'
import { locale, pick, t } from '../../i18n'
import { money } from '../../moneyFmt'
import { blockPerson, canEdit, coverOf, deleteCommentOnMine, deleteMyPost, hideBrand, itemName, personPath, plazaError, topicName } from '../../plaza'
import { avatarOf, communityError, deleteMyComment, postOthers, translatePost, when, type FeedPost, type PostComment, type PostFace } from '../../posts'
import { postTo } from '../../listOrder'
import { postEvent, vPostSeen, type PostSrc } from '../../postStats'
import { storePath } from '../../site'
import { clock } from '../../video/plan'
import TimedText from '../../video/TimedText.vue'
import { videoMoved } from '../../video/shown'
import { wayText } from '../../video/strings'
import MerchantBadge from '../im/MerchantBadge.vue'
import LevelBadge from '../../level/LevelBadge.vue'
import OpsBadge from '../ops/OpsBadge.vue'
import { opsSrcLine, opsTakedownPath } from '../../ops'
import { lvRing } from '../../level/look'
import { blocked, dropped, fresh, fx, hidBrand, jump, note, reportIt, signedIn, toggleLike, toggleSave, writeComment } from './feed'
import { toClipboard } from '../../cardClip'
import FollowButton from '../plaza/FollowButton.vue'
import '../../follows'
import '../../groupHome' // 群专享
import { lazyPart } from '../../lazyPart'

// what is on a card brings the directory, events, homes and more: down only where there is one
const CardMessage = lazyPart(() => import('../chat/CardMessage.vue'), 'card')

// src: where the post is shown, for what it brings (§5.3)
// split: the pictures are shown over or beside it, large
// paned: beside them on an iPad or a computer (PostPanes): who wrote it in a
// line with "⋯" at its end, the text under it across the whole width, and no
// likes of its own, as the bar under it has them (docs/POST_PAGE_DESIGN.md §3)
// part: only what it says, or only who says it and what others say: under
// and beside a wide video (docs/PLAZA_VIDEO_DESIGN.md §9, 效果图 05)
// enter: on the page "关注" a store's post leads into the store, and says
// when the store does not bring orders to the reader (docs/FOLLOW_DESIGN.md GS27, GS31)
const props = defineProps<{ post: FeedPost; slug: string; detail?: boolean; split?: boolean; paned?: boolean; src?: PostSrc; part?: 'says' | 'talk'; enter?: boolean }>()
const emit = defineEmits<{ card: [v: CardView]; open: []; gone: [] }>()
const router = useRouter()
const p = computed(() => props.post)

const nameOf = (f: PostFace) => f.kind === 'brand' ? pick(f.name, f.name_en || f.name) : f.name
// opened from a city's plaza where it is read from afar because the reader
// follows who wrote it (docs/FOLLOW_DESIGN.md GS45): a line says so. One
// there because it is hot elsewhere, or pushed by the platform, has no line
// ("外地热门 · 来自…" before): the reader is not told how it got there
// (brian 2026-12-27).
const farNote = computed(() => {
  if (!props.detail || !p.value.far || !p.value.mix) return null
  const city = p.value.city || p.value.area || '', km = p.value.km
  return {
    title: t('fo.mix_t', { name: nameOf(p.value.author) }),
    text: city && km != null && km >= 1 ? t('fo.mix_s', { city, km }) : city ? t('fo.mix_s1', { city }) : t('fo.mix_s0'),
  }
})
const initial = (f: PostFace) => [...nameOf(f)][0] ?? ''
// 认真看 (docs/PLAZA_RECO_DESIGN.md §4): ten seconds on the post's own page
// with the page in front. Half of its video says so too (VideoPlayer).
let readTimer = 0
watch(() => props.detail && props.part !== 'says' && p.value.status === 'published' && !p.value.mine ? p.value.id : 0, id => {
  clearInterval(readTimer)
  if (!id) return
  let secs = 0
  readTimer = window.setInterval(() => {
    if (document.visibilityState !== 'visible') return
    if (++secs >= 10) { clearInterval(readTimer); postEvent(id, 'read', props.src ?? '') }
  }, 1000)
}, { immediate: true })
onBeforeUnmount(() => clearInterval(readTimer))
// "TA 的其他动态" under the comments: three more of who wrote it (GS45)
const others = ref<FeedPost[]>([])
watch(() => props.detail && props.part !== 'says' && p.value.status === 'published' ? p.value.id : 0, async id => {
  others.value = []
  if (!id) return
  try {
    const list = (await postOthers(id)).posts
    if (id === p.value.id) others.value = list
  } catch { /* the post reads without them */ }
}, { immediate: true })

// the text: six lines, then "全文"
const textEl = ref<HTMLElement | null>(null)
const long = ref(false), full = ref(false)
onMounted(async () => {
  await nextTick()
  const el = textEl.value
  if (el && !props.detail) long.value = el.scrollHeight > el.clientHeight + 2
})

// a translation into the reader's language, kept while the page is open
const tr = reactive<Record<string, string>>({})
const showTr = reactive(new Set<string>())
const foreign = (lang: string) => !!lang && lang !== locale.value && !(lang.startsWith('zh') && locale.value.startsWith('zh'))
async function translate(kind: 'post' | 'comment', id: number) {
  const key = kind + id
  if (showTr.has(key)) { showTr.delete(key); return }
  if (!tr[key]) {
    try { tr[key] = (await translatePost(kind, id, locale.value)).text } catch (e) { note(communityError(e)); return }
  }
  showTr.add(key)
}
const textOf = (kind: 'post' | 'comment', id: number, body: string) => showTr.has(kind + id) ? tr[kind + id] : body

// pictures: one as it is (at most 3:4 tall), two or four two by two, else three a row
const pics = computed(() => p.value.media.filter(m => m.t === 'image'))
const video = computed(() => p.value.media.find(m => m.t === 'video'))
// one's own post whose video is on its way: how far it is, read again as it goes on
const way = computed(() => p.value.mine && p.value.status === 'preparing' ? video.value?.way : undefined)
watch(videoMoved, () => { if (way.value) void fresh(p.value) })
// it may have moved on while this post was being read
onMounted(() => { if (way.value && videoMoved.value) void fresh(p.value) })
const cover = computed(() => coverOf(p.value)?.url ?? '')
const grid = computed(() => pics.value.length === 1 ? 'one' : pics.value.length === 2 || pics.value.length === 4 ? 'two' : 'three')
const oneRatio = computed(() => {
  const m = pics.value[0]
  return m?.w && m?.h ? Math.max(m.w / m.h, 0.75) : 1
})
// on the post's page a time in a text ("08:20") is a place in the video
const timed = computed(() => props.detail && !way.value ? video.value?.secs ?? 0 : 0)
const to = (at: number) => jump(p.value.id, at)
// a video as it was taken, once that is known: 3:4 to 16:9
const wide = computed(() => video.value?.w && video.value.h ? Math.min(Math.max(video.value.w / video.value.h, 0.75), 16 / 9) : 0)
const view = (i: number) => { postEvent(p.value.id, 'open', props.src ?? ''); fx.view = { media: p.value.media, at: i, post: p.value.id } }

// cards: what they are now; a coupon is claimed right here
const refs = computed(() => p.value.cards.map(v => ({ k: v.k, id: v.id, b: v.b })))
const views = computed(() => Object.fromEntries(p.value.cards.map(v => [cardKey(v), v])))
const claiming = ref('')
async function claim(v: CardView) {
  if (!v.slug || !(await signedIn(router, props.slug))) return
  claiming.value = cardKey(v)
  try {
    await send(`/stores/${encodeURIComponent(v.slug)}/coupons/${v.id}/claim`)
    v.claimed = true
    note(t('fd.claimed'))
  } catch (e) { note((e as Error).message) } finally { claiming.value = '' }
}

// likes: "阿May、小林 等 23 人"
const likersText = computed(() => {
  const names = p.value.likers.join(locale.value.startsWith('zh') || locale.value === 'ja' ? '、' : ', ')
  return p.value.likes > p.value.likers.length ? t('fd.likers', { names, n: p.value.likes }) : t('fd.likers_few', { names })
})

// comments: the feed shows three (and the reader's own); the post's page all of them
const openFolded = ref(false)
const listed = computed(() => p.value.comments.filter(c => !c.folded))
const shown = computed(() => props.detail ? p.value.comments : listed.value.filter((c, i) => i < 3 || c.mine))
const more = computed(() => !props.detail && p.value.comment_count > shown.value.length)
const tops = computed(() => shown.value.filter(c => !c.parent_id && (!c.folded || openFolded.value)))
// beside the pictures the first ten and the reader's own, until all are asked for
const FIRST = 10
const all = ref(false)
const topsHere = computed(() => !props.paned || all.value ? tops.value : tops.value.filter((c, i) => i < FIRST || c.mine || answers(c).some(a => a.mine)))
const answers = (c: PostComment) => shown.value.filter(x => x.parent_id === c.id && (!x.folded || openFolded.value))
const foldedHere = computed(() => props.detail ? p.value.comments.filter(c => c.folded).length : p.value.folded)

function tapComment(c: PostComment) {
  if (c.mine) void removeMine(c)
  else void writeComment(router, p.value, props.slug, c)
}
async function removeMine(c: PostComment) {
  if (!confirm(t('fd.delete_confirm'))) return
  try { await deleteMyComment(c.id); await fresh(p.value) } catch (e) { note(communityError(e)) }
}

const menu = ref(false)
function reportPost() { menu.value = false; void reportIt(router, 'post', p.value.id, props.slug, p.value.author.kind === 'customer' ? p.value.author.handle : '', p.value.media.length > 0) }
const entered = () => postEvent(p.value.id, 'enter', props.src ?? '')
const toStore = () => { if (p.value.author.slug) { entered(); void router.push(storePath(p.value.author.slug)) } }

// who wrote it: a customer's page, or the store (§9.1)
const authorTo = (f: PostFace) => f.kind === 'customer' ? (f.handle ? personPath(f.handle) : '') : f.slug ? storePath(f.slug) : ''
const isCustomer = computed(() => p.value.author.kind === 'customer')
// on the post's page, whoever wrote it can be followed from there (GS45): a
// person by their page, a store by its address
const followOf = computed(() => {
  const f = p.value.author
  if (!props.detail || p.value.mine) return null
  return f.kind === 'customer' ? (f.handle ? { kind: 'person' as const, id: f.handle } : null) : f.slug ? { kind: 'store' as const, id: f.slug } : null
})
// the writer of a customer's post may take comments under it away (§8.4)
const ownsPost = computed(() => !!p.value.mine && isCustomer.value)
// a post of an account of the platform: where it is from (YY36), and asking
// it be taken down, by its "⋯" or a comment's (YY92)
const opsLine = computed(() => p.value.src ? opsSrcLine(p.value.src) : '')
function takedown(kind: 'post' | 'comment', id: number) { menu.value = false; void router.push({ path: opsTakedownPath, query: { kind, id: String(id) } }) }
async function removeUnderMine(c: PostComment) {
  if (!confirm(t('pz.cm_delete_confirm'))) return
  try { await deleteCommentOnMine(p.value.id, c.id); await fresh(p.value) } catch (e) { note(plazaError(e)) }
}

// the store a customer ordered from, and what they had ("同款", §7.4)
const tag = computed(() => p.value.tag)
const go = (v: CardView) => { const to = cardLink(v); if (to) { entered(); void router.push(to) } }

// "…": copy the link, block the writer, hide the store, change or delete one's own (§7.4)
const link = () => `${location.origin}/p/${p.value.id}`
async function share() {
  menu.value = false
  const url = link()
  // passed on: a part of the post's heat (docs/PLAZA_HEAT_DESIGN.md §5.1)
  const shared = () => postEvent(p.value.id, 'share', props.src ?? '')
  if (navigator.share && matchMedia('(pointer: coarse)').matches) {
    try { await navigator.share({ url }); shared(); return } catch (e) {
      // the reader closed the sheet; anything else falls back to copying (F11a-20)
      if (e instanceof DOMException && e.name === 'AbortError') return
    }
  }
  // the clipboard, or the old way where there is none; a note either way
  if (await toClipboard(url)) { shared(); note(t('pz.copied')) }
  else note(t('pz.copy_failed', { url }))
}
async function block() {
  menu.value = false
  const h = p.value.author.handle
  if (!h || !(await signedIn(router, props.slug)) || !confirm(t('pz.block_confirm'))) return
  try { await blockPerson(h, true); note(t('pz.blocked')); blocked(h); emit('gone') } catch (e) { note(plazaError(e)) }
}
async function hide() {
  menu.value = false
  const b = p.value.brand_id
  if (!b || !(await signedIn(router, props.slug)) || !confirm(t('pz.hide_store_confirm'))) return
  try { await hideBrand(b, true); note(t('pz.hidden_store')); hidBrand(b); emit('gone') } catch (e) { note(plazaError(e)) }
}
function edit() { menu.value = false; void router.push(`/plaza/edit/${p.value.id}`) }
async function remove() {
  menu.value = false
  if (!confirm(t('pz.delete_confirm'))) return
  try { await deleteMyPost(p.value.id); note(t('pz.deleted')); dropped(p.value.id); emit('gone') } catch (e) { note(plazaError(e)) }
}
</script>

<template>
  <article v-post-seen="[p.id, src ?? '']" class="fp" :class="{ detail, paned, says: part === 'says' }" :data-testid="part === 'says' ? 'post-says' : 'post'" :data-id="p.id">
    <div v-if="farNote && part !== 'says'" class="farnote mix" data-testid="post-mix">
      <b>{{ farNote.title }}</b><span>{{ farNote.text }}</span></div>
    <span v-if="part !== 'says'" class="av" :style="[p.author.color && !avatarOf(p.author) ? { background: p.author.color } : {}, lvRing(p.author.lv)]">
      <img v-if="avatarOf(p.author)" :src="avatarOf(p.author)" alt="" loading="lazy" /><i v-else>{{ initial(p.author) }}</i></span>
    <div class="fp-main">
      <template v-if="part !== 'says'">
      <div class="fp-head">
        <router-link v-if="authorTo(p.author)" :to="authorTo(p.author)" class="nm" data-testid="post-author">{{ nameOf(p.author) }}</router-link>
        <b v-else class="nm">{{ nameOf(p.author) }}</b>
        <MerchantBadge v-if="detail && p.author.kind === 'brand'" />
        <LevelBadge v-if="p.author.kind === 'customer'" :lv="p.author.lv" />
        <OpsBadge :tag="p.author.ops" link />
        <i v-if="p.audience === 'groups'" class="gonly" data-testid="post-group-only">{{ t('gh.group_only') }}</i>
        <span class="grow"></span>
        <FollowButton v-if="followOf" :kind="followOf.kind" :id="followOf.id" :name="nameOf(p.author)" :followed="p.followed" source="post" :post="p.id" :slug="slug" menu
          @change="st => { p.followed = st.followed }" />
        <small v-if="enter && p.no_delivery" class="nodeliv" data-testid="post-no-delivery">{{ t('fo.no_delivery') }}</small>
        <button v-if="(detail || enter) && p.author.slug" type="button" class="btn small enter" data-testid="post-enter" @click="toStore">{{ t('fd.enter_store') }}</button>
      </div>
      <time v-if="detail" class="sub">{{ when(p.at) }}<template v-if="p.city"> · {{ p.city }}</template><template v-if="p.edited"> · {{ t('fd.edited') }}</template><template v-if="paned && p.pinned"> · {{ t('fd.pinned') }}</template></time>
      <p v-if="way" class="held" :class="{ bad: way.state === 'failed' }" data-testid="post-way" :data-state="way.state">{{ wayText(way) }}
        <button v-if="way.state === 'failed' && isCustomer" type="button" class="link" data-testid="post-way-edit" @click="edit">{{ t('vdo.b.again') }}</button></p>
      <p v-else-if="p.mine && p.status === 'pending'" class="held" data-testid="post-checking">{{ t(video ? 'vdo.held' : 'pz.posted_check') }}</p>
      <p v-else-if="p.mine && p.plaza === 'held'" class="held" data-testid="post-plaza-held">{{ t('pz.plaza_held') }}</p>
      </template>

      <template v-if="part !== 'talk'">
      <p ref="textEl" class="tx" :class="{ clip: !detail && !full }" data-testid="post-text"><TimedText :text="textOf('post', p.id, p.body)" :secs="timed" @jump="to" /></p>
      <span v-if="p.topic" class="topic" data-testid="post-topic">#{{ topicName(p.topic) }}</span>
      <div class="tx-ops" v-if="long || foreign(p.lang)">
        <button v-if="long" type="button" class="link" data-testid="post-full" @click="full = !full">{{ full ? t('fd.less') : t('fd.full') }}</button>
        <button v-if="foreign(p.lang)" type="button" class="link" data-testid="post-translate" @click="translate('post', p.id)">{{ showTr.has('post' + p.id) ? t('fd.original') : t('fd.translate') }}</button>
      </div>

      <div v-if="pics.length && !split" class="pics" :class="grid" data-testid="post-pics">
        <button v-for="(m, i) in pics" :key="m.url" type="button" class="pic" :style="grid === 'one' ? { aspectRatio: String(oneRatio) } : {}" @click="view(p.media.indexOf(m))">
          <img v-small="250" :src="m.url" alt="" loading="lazy" /></button>
      </div>
      <button v-else-if="video && !split" type="button" class="vid" :class="{ wide: wide > 1 }" :style="wide ? { aspectRatio: String(wide) } : {}" data-testid="post-video" :disabled="!!way" @click="view(p.media.indexOf(video))">
        <img v-small="250" v-if="cover" :src="cover" alt="" loading="lazy" />
        <i v-if="!way" class="play" aria-hidden="true"><svg viewBox="0 0 24 24" width="26" height="26"><path d="M8 5.5v13l11-6.5z" fill="currentColor" /></svg></i>
        <span class="vh" data-testid="post-video-secs">{{ video.secs ? clock(video.secs) : t('fd.video') }}</span>
      </button>

      <div v-if="tag" class="tagbar" data-testid="post-tag">
        <span class="tlogo" :style="tag.store.brand_color && !tag.store.logo ? { background: tag.store.brand_color } : {}">
          <img v-small="60" v-if="tag.store.logo" :src="tag.store.logo" alt="" /><template v-else>{{ [...(tag.store.name ?? '')][0] }}</template></span>
        <span class="tname"><b>{{ tag.store.name }}</b><i class="ordered">✓ {{ t('pz.ordered_tag') }}</i>
          <small v-if="tag.store.rating">★{{ tag.store.rating.toFixed(1) }}</small></span>
        <button type="button" class="tgo" data-testid="post-tag-enter" @click="go(tag.store)">{{ t('pz.enter') }}</button>
      </div>
      <div v-if="tag && tag.items.length && detail" class="same" data-testid="post-same">
        <h4>{{ t('pz.same_title') }}</h4>
        <div class="same-list">
          <div v-for="v in tag.items" :key="v.id" class="si" :class="{ off: v.state !== 'ok' }">
            <span class="sp"><img v-small="130" v-if="v.pic" :src="v.pic" alt="" loading="lazy" /></span>
            <b>{{ itemName(v) }}</b>
            <small v-if="v.price">{{ money(v.price, v.currency) }}</small>
            <button type="button" :disabled="v.state !== 'ok'" data-testid="same-go" @click="go(v)">{{ t('pz.same') }}</button>
          </div>
        </div>
      </div>
      <div v-else-if="tag && tag.items.length" class="same-line">{{ t('pz.same_title') }}：{{ tag.items.map(itemName).join('、') }}</div>

      <CardMessage v-if="p.cards.length" class="fp-cards" :refs="refs" :views="views" viewer="customer" :mine="false" :busy="claiming"
        @go="v => { entered(); emit('card', v) }" @claim="claim" />
      </template>

      <div v-if="p.src && part !== 'says'" class="ops-src" data-testid="post-ops-src">{{ opsLine }}<template v-if="p.src.url"> · <a :href="p.src.url" target="_blank" rel="noopener nofollow">{{ t('ops.src.open') }}</a></template>
        <span v-if="p.src.ai" class="ops-ai" data-testid="post-ops-ai">{{ t('ops.src.ai') }}</span>
        <span v-if="p.src.not_ad" class="ops-not-ad" data-testid="post-ops-not-ad">{{ t('ops.src.not_ad') }}</span></div>
      <div v-if="part !== 'says'" class="meta">
        <template v-if="!paned">
        <i v-if="p.pinned" class="pin">{{ t('fd.pinned') }}</i>
        <time v-if="!detail">{{ when(p.at) }}<template v-if="src === 'follow' && p.area"> · {{ p.area }}</template><template v-if="p.edited"> · {{ t('fd.edited') }}</template></time>
        <span class="grow"></span>
        <button type="button" class="act" :class="{ on: p.liked }" data-testid="post-like" :aria-pressed="!!p.liked" @click="toggleLike(router, p, slug)">
          <svg viewBox="0 0 24 24" width="16" height="16"><path d="M12 20s-7-4.4-7-10a4 4 0 0 1 7-2.6A4 4 0 0 1 19 10c0 5.6-7 10-7 10z" :fill="p.liked ? 'currentColor' : 'none'" stroke="currentColor" stroke-width="1.8" stroke-linejoin="round" /></svg>
          <span>{{ p.likes || t('fd.like') }}</span></button>
        <button type="button" class="act" data-testid="post-comment" @click="writeComment(router, p, slug)">
          <svg viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linejoin="round"><path d="M4 5h16v11H9l-5 4z" /></svg>
          <span>{{ p.comment_count || t('fd.comment') }}</span></button>
        <button v-if="!p.mine" type="button" class="act sv" :class="{ on: p.saved }" data-testid="post-save" :aria-pressed="!!p.saved" :aria-label="t(p.saved ? 'fd.saved' : 'fd.save')" @click="toggleSave(router, p, slug)">
          <svg viewBox="0 0 24 24" width="16" height="16"><path d="M6.5 4.5h11V20l-5.5-3.6L6.5 20z" :fill="p.saved ? 'currentColor' : 'none'" stroke="currentColor" stroke-width="1.8" stroke-linejoin="round" /></svg>
          <span>{{ p.saves || t('fd.save') }}</span></button>
        </template>
        <span class="menu-wrap">
          <button type="button" class="act dots" :aria-label="t('fd.report')" data-testid="post-more" @click="menu = !menu">⋯</button>
          <span v-if="menu" class="menu">
            <button v-if="canEdit(p)" type="button" data-testid="post-edit" @click="edit">{{ t('pz.edit') }}</button>
            <button v-if="ownsPost" type="button" data-testid="post-delete" @click="remove">{{ t('pz.delete') }}</button>
            <button type="button" data-testid="post-share" @click="share">{{ t('pz.copy_link') }}</button>
            <template v-if="!p.mine">
              <button type="button" data-testid="post-report" @click="reportPost">{{ t('fd.report') }}</button>
              <button v-if="p.author.ops" type="button" data-testid="post-takedown" @click="takedown('post', p.id)">{{ t('ops.td.menu') }}</button>
              <button v-if="isCustomer && p.author.handle" type="button" data-testid="post-block" @click="block">{{ t('pz.block') }}</button>
              <button v-if="!isCustomer && p.brand_id && detail" type="button" data-testid="post-hide-store" @click="hide">{{ t('pz.hide_store') }}</button>
            </template>
          </span>
        </span>
      </div>

      <!-- the feed: likes and the first comments on a light ground -->
      <div v-if="!detail && (p.likers.length || shown.length || foldedHere)" class="box" data-testid="post-box">
        <div v-if="p.likers.length" class="likers">♡ {{ likersText }}</div>
        <div v-for="c in shown" :key="c.id" class="cm" data-testid="post-cm" :data-id="c.id" @click="tapComment(c)">
          <b class="who" :class="{ store: c.author.kind === 'brand' }">{{ nameOf(c.author) }}</b><MerchantBadge v-if="c.author.kind === 'brand'" class="cm-mb" />
          <template v-if="c.reply_to"> {{ t('fd.reply_to') }} <b class="who">{{ c.reply_to }}</b></template>：<span>{{ c.body }}</span>
          <em v-if="c.status !== 'published'" class="wait">{{ t('fd.checking') }}</em>
        </div>
        <button v-if="more" type="button" class="link all" data-testid="post-all" @click="emit('open')">{{ t('fd.all_comments', { n: p.comment_count }) }} ›</button>
        <button v-if="foldedHere" type="button" class="link folded" data-testid="post-folded" @click="emit('open')">{{ t('fd.folded', { n: foldedHere }) }}</button>
      </div>

    </div>
    <!-- the post's page: every comment, answers under each -->
    <section v-if="detail && part !== 'says'" class="cms" data-testid="post-comments">
      <div v-if="p.likers.length" class="likers">♡ {{ likersText }}</div>
      <h3>{{ t('fd.comments_n', { n: p.comment_count }) }}</h3>
      <p v-if="!p.comments_on" class="sub">{{ t('fd.comments_off') }}</p>
      <p v-else-if="!tops.length" class="sub">{{ t('fd.no_comments') }}</p>
      <div v-for="c in topsHere" :key="c.id" class="dc" data-testid="post-cm" :data-id="c.id">
        <span class="av sm"><img v-if="avatarOf(c.author)" :src="avatarOf(c.author)" alt="" /><i v-else>{{ initial(c.author) }}</i></span>
        <div class="dc-main">
          <div class="who"><router-link v-if="authorTo(c.author)" :to="authorTo(c.author)">{{ nameOf(c.author) }}</router-link><template v-else>{{ nameOf(c.author) }}</template><MerchantBadge v-if="c.author.kind === 'brand'" class="cm-mb" /><LevelBadge v-else :lv="c.author.lv" class="cm-mb" /><OpsBadge :tag="c.author.ops" link /><em v-if="c.folded" class="fmark">{{ t('fd.folded_mark') }}</em></div>
          <p><TimedText :text="textOf('comment', c.id, c.body)" :secs="timed" @jump="to" /></p>
          <div class="dc-ops">
            <time>{{ when(c.at) }}</time>
            <em v-if="c.status !== 'published'" class="wait">{{ t('fd.checking') }}</em>
            <button v-if="!c.mine && p.comments_on" type="button" class="link" data-testid="cm-reply" @click="writeComment(router, p, slug, c)">{{ t('fd.reply') }}</button>
            <button v-if="foreign(c.lang)" type="button" class="link" @click="translate('comment', c.id)">{{ showTr.has('comment' + c.id) ? t('fd.original') : t('fd.translate') }}</button>
            <button v-if="c.mine" type="button" class="link" data-testid="cm-delete" @click="removeMine(c)">{{ t('fd.delete') }}</button>
            <template v-else>
              <button type="button" class="link" data-testid="cm-report" @click="reportIt(router, 'comment', c.id, slug, c.author.handle)">{{ t('fd.report') }}</button>
              <button v-if="c.author.ops" type="button" class="link" data-testid="cm-takedown" @click="takedown('comment', c.id)">{{ t('ops.td.short') }}</button>
              <button v-if="ownsPost" type="button" class="link" data-testid="cm-remove" @click="removeUnderMine(c)">{{ t('pz.cm_delete') }}</button>
            </template>
          </div>
          <div v-for="a in answers(c)" :key="a.id" class="ans" data-testid="post-cm" :data-id="a.id">
            <b class="who" :class="{ store: a.author.kind === 'brand' }">{{ nameOf(a.author) }}</b><MerchantBadge v-if="a.author.kind === 'brand'" class="cm-mb" /><LevelBadge v-else :lv="a.author.lv" class="cm-mb" /><OpsBadge :tag="a.author.ops" link />
            <template v-if="a.reply_to"> {{ t('fd.reply_to') }} <b class="who">{{ a.reply_to }}</b></template>：<TimedText :text="textOf('comment', a.id, a.body)" :secs="timed" @jump="to" />
            <span class="dc-ops">
              <time>{{ when(a.at) }}</time>
              <em v-if="a.status !== 'published'" class="wait">{{ t('fd.checking') }}</em>
              <button v-if="!a.mine && p.comments_on" type="button" class="link" @click="writeComment(router, p, slug, a)">{{ t('fd.reply') }}</button>
              <button v-if="foreign(a.lang)" type="button" class="link" @click="translate('comment', a.id)">{{ showTr.has('comment' + a.id) ? t('fd.original') : t('fd.translate') }}</button>
              <button v-if="a.mine" type="button" class="link" @click="removeMine(a)">{{ t('fd.delete') }}</button>
              <template v-else>
                <button type="button" class="link" @click="reportIt(router, 'comment', a.id, slug, a.author.handle)">{{ t('fd.report') }}</button>
                <button v-if="a.author.ops" type="button" class="link" @click="takedown('comment', a.id)">{{ t('ops.td.short') }}</button>
                <button v-if="ownsPost" type="button" class="link" @click="removeUnderMine(a)">{{ t('pz.cm_delete') }}</button>
              </template>
            </span>
          </div>
        </div>
      </div>
      <button v-if="topsHere.length < tops.length" type="button" class="link all" data-testid="post-all" @click="all = true">{{ t('fd.all_comments', { n: p.comment_count }) }} ›</button>
      <button v-if="foldedHere && !openFolded" type="button" class="link folded" data-testid="post-folded" @click="openFolded = true">{{ t('fd.folded', { n: foldedHere }) }}</button>
    </section>
    <section v-if="others.length" class="others" data-testid="post-others">
      <h3>{{ t(p.author.kind === 'brand' ? 'fo.others_store' : 'fo.others') }}</h3>
      <router-link v-for="o in others" :key="o.id" :to="postTo(o.id, 'detail')" class="oth" data-testid="post-other" :data-id="o.id">
        <span v-if="coverOf(o)" class="oth-pic"><img v-small="60" :src="coverOf(o)!.url" alt="" loading="lazy" /></span>
        <span class="oth-tx"><b>{{ o.body || t('fo.others_pic') }}</b><small>{{ when(o.at) }}<template v-if="o.likes"> · {{ t('fo.others_likes', { n: o.likes }) }}</template></small></span>
      </router-link>
    </section>
  </article>
</template>

<style scoped>
.fp { display: grid; grid-template-columns: 44px minmax(0, 1fr); gap: 12px; padding: 16px; border-bottom: 1px solid #f1e7da; background: var(--paper, #fff); }
.fp.says { grid-template-columns: minmax(0, 1fr); border-bottom: 0; }
.farnote { grid-column: 1 / -1; display: grid; gap: 2px; background: #fff1e6; border: 1px solid #f6cfae; border-radius: 10px; padding: 8px 12px; font-size: 12.5px; line-height: 1.5; color: #7a4a2b; }
.farnote b { color: #b3401f; font-size: 13px; }
.farnote.mix { background: #f3f6fb; border-color: #d5deec; color: #4b5668; }
.farnote.mix b { color: #2f4a78; }
.others { grid-column: 1 / -1; margin: 12px -16px 0; border-top: 8px solid #f4ede3; padding: 12px 16px 4px; display: grid; gap: 10px; }
.others h3 { margin: 0; font-size: 14px; font-weight: 700; color: #3b2a1f; }
.oth { display: flex; gap: 10px; align-items: center; color: inherit; text-decoration: none; min-width: 0; }
.oth-pic { flex: none; width: 52px; height: 52px; border-radius: 8px; overflow: hidden; background: #f1e9dd; }
.oth-pic img { width: 100%; height: 100%; object-fit: cover; display: block; }
.oth-tx { display: grid; gap: 3px; min-width: 0; }
.oth-tx b { font-weight: 500; font-size: 14px; line-height: 1.4; display: -webkit-box; -webkit-line-clamp: 2; -webkit-box-orient: vertical; overflow: hidden; overflow-wrap: anywhere; }
.oth-tx small { font-size: 12px; color: #8a7a6a; }
.av { width: 44px; height: 44px; border-radius: 10px; background: var(--red, #9b1c1c); color: #fff; display: grid; place-items: center; overflow: hidden; flex: none; font-weight: 700; font-size: 18px; }
.av img { width: 100%; height: 100%; object-fit: cover; }
.av i { font-style: normal; }
.av.sm { width: 32px; height: 32px; border-radius: 50%; font-size: 14px; background: #c98b4a; }
.fp-main { min-width: 0; }
.fp-head { display: flex; align-items: center; gap: 8px; min-height: 22px; }
.nm { color: var(--red, #9b1c1c); font-size: 15px; font-weight: 600; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.gonly { font-style: normal; font-size: 11px; line-height: 16px; padding: 0 6px; border-radius: 4px; background: #fbe7b3; color: #8a5a00; border: 1px solid #ecc86f; flex: none; }
.held { margin: 4px 0 0; font-size: 12px; color: #b7791f; }
.held.bad { color: var(--bad); }
.topic { display: inline-block; margin-top: 4px; color: #3d5f8f; font-size: 14px; }
.tagbar { display: flex; align-items: center; gap: 10px; margin-top: 10px; padding: 10px 12px; background: #fdf6ea; border: 1px solid #f0dcc0; border-radius: 12px; max-width: 460px; }
.tlogo { width: 40px; height: 40px; border-radius: 10px; background: var(--red, #9b1c1c); color: #fff; display: grid; place-items: center; overflow: hidden; flex: none; font-weight: 700; }
.tlogo img { width: 100%; height: 100%; object-fit: cover; }
.tname { flex: 1; min-width: 0; display: flex; flex-wrap: wrap; align-items: center; gap: 2px 6px; }
.tname b { font-size: 15px; font-weight: 600; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; max-width: 100%; }
.tname small { flex-basis: 100%; color: var(--muted); font-size: 12px; }
.ordered { font-style: normal; font-size: 11px; color: #2f7d4f; background: #e3f3e8; border-radius: 4px; padding: 0 5px; line-height: 18px; }
.tgo { flex: none; border: 0; border-radius: 999px; background: var(--red, #9b1c1c); color: #fff; padding: 6px 14px; cursor: pointer; font-size: 13px; }
.same { margin-top: 12px; }
.same h4 { margin: 0 0 8px; font-size: 14px; font-weight: 500; color: var(--muted); }
.same-list { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 8px; max-width: 460px; }
.si { display: grid; gap: 3px; border: 1px solid #f0dcc0; border-radius: 10px; overflow: hidden; background: #fff; padding-bottom: 8px; }
.si.off { opacity: .55; }
.sp { aspect-ratio: 4 / 3; background: #f4ead9; }
.sp img { width: 100%; height: 100%; object-fit: cover; display: block; }
.si b { font-size: 13px; font-weight: 500; padding: 0 8px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.si small { color: var(--red, #9b1c1c); font-weight: 600; padding: 0 8px; }
.si button { margin: 2px 8px 0; border: 1px solid var(--red, #9b1c1c); color: var(--red, #9b1c1c); background: #fff; border-radius: 999px; padding: 3px 0; cursor: pointer; font-size: 13px; }
.si button:disabled { cursor: default; }
.same-line { margin-top: 6px; font-size: 13px; color: var(--muted); }
.cm-mb { margin: 0 2px 0 4px; }
.grow { flex: 1; }
.nodeliv { flex: none; color: var(--muted, #8a7667); font-size: 12px; white-space: nowrap; }
.enter { flex: none; border-radius: 999px; border: 1px solid var(--red, #9b1c1c); color: var(--red, #9b1c1c); background: #fff; }
.sub { color: var(--muted); font-size: 12px; }
.tx { margin: 6px 0 0; font-size: 15px; line-height: 1.6; white-space: pre-wrap; overflow-wrap: anywhere; }
.tx.clip { display: -webkit-box; -webkit-line-clamp: 6; line-clamp: 6; -webkit-box-orient: vertical; overflow: hidden; }
.tx-ops { display: flex; gap: 14px; margin-top: 2px; }
.link { border: 0; background: none; padding: 0; color: #3d5f8f; cursor: pointer; font-size: 14px; }
.pics { display: grid; gap: 4px; margin-top: 10px; max-width: 380px; }
.pics.one { grid-template-columns: minmax(0, 66%); }
.pics.two { grid-template-columns: repeat(2, minmax(0, 1fr)); max-width: 260px; }
.pics.three { grid-template-columns: repeat(3, minmax(0, 1fr)); }
.pic { border: 0; padding: 0; background: #f1e7da; aspect-ratio: 1; overflow: hidden; cursor: zoom-in; border-radius: 4px; }
.pic img { width: 100%; height: 100%; object-fit: cover; display: block; }
.vid { position: relative; display: block; width: 62%; max-width: 260px; aspect-ratio: 3 / 4; margin-top: 10px; border: 0; padding: 0; border-radius: 6px; background: #3b2a20; overflow: hidden; cursor: pointer; }
.vid.wide { width: 100%; max-width: 420px; }
.vid img { width: 100%; height: 100%; object-fit: cover; display: block; }
.play { position: absolute; left: 50%; top: 50%; width: 52px; height: 52px; margin: -26px 0 0 -26px; border-radius: 50%; background: rgba(0, 0, 0, .45); color: #fff; display: grid; place-items: center; }
.vh { position: absolute; inset-inline-end: 8px; bottom: 8px; color: #fff; font-size: 12px; background: rgba(0, 0, 0, .45); border-radius: 4px; padding: 0 6px; }
.fp-cards { margin-top: 10px; max-width: min(420px, 100%); }
/* one product: a line with its picture on the side, as in a moments feed */
.fp-cards:not(.many) :deep(.cm-item) { flex-direction: row; align-items: center; }
.fp-cards:not(.many) :deep(.cm-item .pic) { width: 72px; height: 72px; aspect-ratio: auto; margin: 8px; border-radius: 6px; }
.fp-cards:not(.many) :deep(.cm-news .pic) { width: 112px; height: 63px; }
.fp-cards:not(.many) :deep(.cm-item .body) { flex: 1; padding: 8px 10px 8px 2px; }
.meta { display: flex; align-items: center; gap: 10px; margin-top: 10px; font-size: 13px; color: var(--muted); }
.ops-src { margin-top: 8px; font-size: 12px; color: var(--muted); overflow-wrap: anywhere; }
.ops-src a { color: inherit; text-decoration: underline; }
.ops-ai, .ops-not-ad { display: block; margin-top: 2px; }
.pin { font-style: normal; color: var(--red, #9b1c1c); }
.act { display: inline-flex; align-items: center; gap: 4px; border: 0; background: none; color: var(--muted); cursor: pointer; padding: 2px 4px; font-size: 13px; }
.act.on { color: var(--red, #9b1c1c); }
.act.sv.on { color: #b7791f; }
.dots { font-size: 18px; line-height: 1; }
.menu-wrap { position: relative; }
.menu { position: absolute; inset-inline-end: 0; top: 26px; z-index: 5; background: #fff; border-radius: 8px; box-shadow: 0 6px 20px rgba(0, 0, 0, .15); padding: 4px; }
.menu button { border: 0; background: none; padding: 8px 18px; white-space: nowrap; cursor: pointer; font-size: 14px; }
.box { margin-top: 8px; background: #f7f1e8; border-radius: 6px; padding: 8px 10px; font-size: 14px; line-height: 1.6; }
.likers { color: #3d5f8f; padding-bottom: 4px; margin-bottom: 4px; border-bottom: 1px solid #ece1d1; overflow-wrap: anywhere; }
.box .likers:last-child { border-bottom: 0; margin-bottom: 0; padding-bottom: 0; }
.cm { cursor: pointer; overflow-wrap: anywhere; }
.who { color: #3d5f8f; font-weight: 500; }
.who.store { color: var(--red, #9b1c1c); }
.wait { font-style: normal; font-size: 12px; color: #b7791f; margin-inline-start: 6px; }
.all, .folded { display: block; margin-top: 4px; color: var(--muted); font-size: 13px; }
.cms { grid-column: 1 / -1; margin: 2px -16px 0; border-top: 8px solid #f4ede3; padding: 12px 16px 0; }
.cms .likers { border-bottom: 0; }
.cms h3 { font-size: 15px; margin: 6px 0 10px; }
.dc { display: grid; grid-template-columns: 32px minmax(0, 1fr); gap: 10px; padding: 10px 0; border-bottom: 1px solid #f4ede3; }
.dc .who { color: var(--muted); font-size: 13px; }
.dc p { margin: 2px 0; font-size: 15px; white-space: pre-wrap; overflow-wrap: anywhere; }
.dc-ops { display: flex; flex-wrap: wrap; align-items: center; gap: 12px; font-size: 12px; color: var(--muted); margin-top: 2px; }
.dc-ops .link { font-size: 12px; color: var(--muted); }
.fmark { font-style: normal; margin-inline-start: 8px; font-size: 11px; color: #b7791f; }
.ans { margin-top: 8px; background: #f7f1e8; border-radius: 6px; padding: 6px 10px; font-size: 14px; overflow-wrap: anywhere; }
.ans .dc-ops { margin-top: 0; }
@media (min-width: 768px) {
  .fp { padding: 18px 24px; }
  .cms { margin-inline: -24px; padding-inline: 24px; }
}
/* beside the pictures (PostPanes): the picture of who wrote it floats, and all after the two lines beside it goes under it */
.fp.paned { display: block; border-bottom: 0; background: none; padding: 24px 26px 18px; }
.fp.paned.says { padding: 0; }
.paned .farnote { margin-bottom: 16px; }
.paned > .av { float: left; float: inline-start; width: 52px; height: 52px; margin-inline-end: 14px; }
.paned .fp-main { position: relative; }
.paned:not(.says) .fp-head { min-height: 30px; padding-inline-end: 32px; }
.paned .fp-head .nm { font-size: 17px; }
.paned .sub { font-size: 13px; }
.paned .fp-main > :not(.fp-head, .sub, .meta) { clear: both; }
.paned .held { padding-top: 10px; }
.paned .meta { position: absolute; top: 0; inset-inline-end: -4px; margin: 0; z-index: 4; }
.paned .dots { font-size: 22px; height: 30px; }
.paned .meta .menu { top: 36px; }
.paned .tx { margin-top: 0; padding-top: 18px; font-size: var(--post-text, 16px); line-height: 1.75; max-width: 40em; }
.paned.says .tx { padding-top: 0; }
.paned .topic { font-size: 15px; margin-top: 8px; }
.paned .ops-src { padding-top: 12px; }
.paned .cms, .paned .others { clear: both; margin: 20px 0 0; padding: 18px 0 0; border-top: 1px solid #efe3d1; }
.paned .dc:last-of-type { border-bottom: 0; }
.paned .cms h3, .paned .others h3 { font-size: 16px; }
@media (max-width: 1023px) { .fp.paned:not(.says) { padding: 20px 20px 14px; } }
</style>
