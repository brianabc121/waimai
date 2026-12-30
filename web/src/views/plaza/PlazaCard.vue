<script setup lang="ts">
// One card of the plaza's two columns (docs/FEED_PLAZA_DESIGN.md §7.3): the
// first picture (at most 4:5 tall) or, without one, the first lines of text
// on cream; two lines of text; who wrote it and its likes. A coupon among a
// store's cards puts "券" in the corner, a store a customer ordered from
// "已下单 · 店名". In the plaza a line says where it is and how far: "Makati ·
// 3 公里" (docs/PLAZA_RADIUS_DESIGN.md §6.3), grey past the city's circle.
// In the tab "热门" every card says "热门" in the corner (with its heat when
// the platform shows it); in "推荐" none does, though it be hot elsewhere or
// pushed here by the platform: the reader is not to notice how the list is
// made (brian 2026-12-27). One from a city further away, within 100 km,
// says "来自大马尼拉 · 83 公里" (docs/PLAZA_HEAT_DESIGN.md §7.1). Whatever "推荐" shows from past the city says where it is
// from (docs/PLAZA_RECO_DESIGN.md RC3): with how far inside the country,
// the city alone from abroad ("来自新加坡"). In "推荐" (reco) a card's "…" (a
// long press on a phone) opens what the reader can say of it: 不感兴趣,
// 为什么推荐这条 (RC68; the sheets are RecoDialogs.vue). The card itself
// does not say why this reader has it (RC67 had a line, "你常看 火锅烧烤":
// the reader is not to notice how the list is made, brian 2026-12-27); what
// the server found is in data-reason, for the tests. A card
// they said 不感兴趣 of folds to one line with "撤销".
import { computed, watch } from 'vue'
import { useRoute } from 'vue-router'
import '../../follows'
import { pick, t } from '../../i18n'
import { coverOf, kmName } from '../../plaza'
import { overTo } from '../../plazaOverlay'
import { avatarOf, type FeedPost } from '../../posts'
import { catLook, meetupPath, progressText, whenText } from '../../meetups'
import { catName, ypIcon, ypTone } from '../../yp'
import { postVia, vPostSeen } from '../../postStats'
import { clock } from '../../video/plan'
import '../../video/strings'
import MerchantBadge from '../im/MerchantBadge.vue'
import LevelBadge from '../../level/LevelBadge.vue'
import OpsBadge from '../ops/OpsBadge.vue'
import { lvRing } from '../../level/look'
import { runLeft, runOpen, runTitle } from '../../runs'
import '../../plazaRuns'
import { houseCardPrice, houseCardShape, houseCardTag } from '../../homesNav'
import { plazaError } from '../../plaza'
import { hushed, postFeedbackOff, rx, saidText } from '../../recoMine'
import { note } from '../feed/feed'

// src: the plaza, or a person's page (§5.3); reco: a card of "推荐"
const props = defineProps<{ post: FeedPost; src?: 'plaza' | 'person'; far?: boolean; reco?: boolean }>()
const p = computed(() => props.post)
// where the list has it, for what the reader does with it (postStats.ts)
watch(() => [p.value.id, p.value.via] as const, ([id, via]) => postVia(id, via), { immediate: true })
const cover = computed(() => coverOf(p.value))
const name = computed(() => p.value.author.kind === 'brand' ? pick(p.value.author.name, p.value.author.name_en || p.value.author.name) : p.value.author.name)
const tagName = computed(() => p.value.tag?.store.name ?? '')
const initial = computed(() => [...name.value][0] ?? '')
// a news passed on to the plaza (docs/NEWS_DESIGN.md §5.5): its picture
// and title stand for the post
const news = computed(() => p.value.cards.find(c => c.k === 'news'))
// a meetup's post (docs/MEETUP_DESIGN.md HZ31): the meetup stands for it, and opens its page;
// a 晒一晒 of one (HZ37) has pictures, which stand for it, with the meetup named on them
const meetupCard = computed(() => p.value.cards.find(c => c.k === 'meetup')?.meetup)
const meetup = computed(() => p.value.media.length ? undefined : meetupCard.value)
const shotOf = computed(() => p.value.media.length ? meetupCard.value : undefined)
const look = computed(() => meetup.value ? catLook(meetup.value.category) : null)
// a directory entry sent to the feed (docs/YELLOW_PAGES_DESIGN.md HY26): the
// entry stands for it, its first photo or its category's look, and opens its page
// (their own pictures stand for a post that has some, as with a home's: the
// entry took their place, review bea0966 F06…F11a-15)
const yp = computed(() => meetup.value || p.value.media.length ? undefined : p.value.cards.find(c => c.k === 'yp'))
// a home sent to the feed (docs/HOMES_DESIGN.md FY29): its first photo, price and rooms stand for it
const house = computed(() => p.value.media.length ? undefined : p.value.cards.find(c => c.k === 'house'))
// a group order passed on to the plaza (docs/MERCHANT_GROUP_ORDER_DESIGN.md
// GC7): its picture, where and when, how it goes now; over, greyed
const goCard = computed(() => p.value.cards.find(c => c.k === 'run' || c.k === 'gorder'))
const goOn = computed(() => {
  const c = goCard.value
  if (!c || c.state !== 'ok') return false
  return c.run ? runOpen(c.run) : !!c.gorder && Date.parse(c.gorder.closes_at) > Date.now()
})
const goPic = computed(() => goCard.value?.run?.pic || goCard.value?.logo || goCard.value?.gorder?.logo || '')
const goTitle = computed(() => {
  const c = goCard.value
  if (c?.run) return runTitle(c.run, c.run.timezone)
  if (c?.gorder) return `${c.store || c.gorder.store} · ${c.gorder.service_type === 'pickup' ? t('cm.pickup') : t('cm.delivery')}`
  return ''
})
const goLine = computed(() => {
  const c = goCard.value
  if (!c) return ''
  if (!goOn.value) return c.state === 'off' ? t('gc.link_off') : c.run?.status === 'closed' ? t('rn.st_closed', { n: c.run.orders }) : t('gc.over')
  if (c.run) return `${t('rn.orders', { n: c.run.orders })} · ${t('rn.left', { s: runLeft(c.run.closes_at) })}`
  return c.gorder ? `${t('gc.people', { n: c.gorder.people })} · ${t('rn.left', { s: runLeft(c.gorder.closes_at) })}` : ''
})
const outside = computed(() => !!p.value.far || !!p.value.ring)
// where it is, and how far: one more than 100 km away comes without either,
// and its card says nothing of where it is from
const where = computed(() => {
  const place = p.value.city || p.value.area || ''
  return [outside.value ? (place ? t('pz.from', { city: place }) : '') : p.value.area,
    p.value.km != null && p.value.ring !== 'world' ? kmName(p.value.km) : ''].filter(Boolean).join(' · ')
})
const hot = computed(() => p.value.hot ? (p.value.heat ? t('pz.hot_n', { n: p.value.heat }) : t('pz.hot')) : '')
const checking = computed(() => p.value.status !== 'published' && !!p.value.mine)
// on a computer it opens over the list (docs/PLAZA_PC_DESIGN.md §7)
const route = useRoute()
// a post "推荐" shows because the reader follows its writer is counted apart (GS84)
const from = computed(() => p.value.mix && (props.src ?? 'plaza') === 'plaza' ? 'mix' as const : props.src ?? 'plaza')
const to = computed(() => meetup.value ? meetupPath(meetup.value) : yp.value?.code ? `/directory/${yp.value.code}` : overTo(route, `/p/${p.value.id}`, { from: from.value }))

// what the reader said of it here, and whether it is another card of a
// writer they asked not to be shown
const said = computed(() => props.reco ? rx.said[p.value.id] : undefined)
const hush = computed(() => !!props.reco && hushed(p.value))
const canSay = computed(() => !!props.reco && !p.value.mine && !checking.value)
// the "…" lies on a picture, or on the cream of a card of text
const onText = computed(() => !cover.value && !meetup.value && !yp.value && !house.value && !(news.value?.pic && news.value.state === 'ok') && !(goCard.value && goPic.value))
function menu(e: MouseEvent) {
  const r = (e.currentTarget as HTMLElement).getBoundingClientRect()
  rx.menu = { post: p.value, x: r.right, y: r.bottom }
}
// a long press on a phone; a mouse keeps the browser's own menu of the link
function held(e: MouseEvent) {
  if (!canSay.value || (e as PointerEvent).pointerType !== 'touch') return
  e.preventDefault()
  rx.menu = { post: p.value, x: e.clientX, y: e.clientY }
}
async function undo() {
  try {
    await postFeedbackOff(p.value.id)
    delete rx.said[p.value.id]
    note(t('rcm.undone'))
  } catch (e) { note(plazaError(e)) }
}
</script>

<template>
  <div v-if="said" class="pc said" data-testid="plaza-card-said" :data-id="p.id" :data-said="said.kind">
    <p>{{ saidText(said) }}</p>
    <button type="button" data-testid="card-undo" @click="undo">{{ t('rcm.undo') }}</button>
  </div>
  <div v-else-if="!hush" class="pcw" :class="{ say: canSay }">
  <router-link v-post-seen="[p.id, from]" :to="to" class="pc" :class="{ marked: (hot || p.followed) && !checking }" data-testid="plaza-card" :data-id="p.id" :data-kind="p.author.kind" :data-far="p.far ? '1' : undefined" :data-ring="p.ring" :data-reason="reco && !checking ? p.reason : undefined" :data-reason-tag="reco && !checking ? p.reason_tag : undefined" @contextmenu="held">
    <div v-if="meetup && look" class="mtp" data-testid="card-meetup" :data-code="meetup.code">
      <span class="mcv" :style="meetup.cover ? {} : { background: look.bg }"><img v-small="190" v-if="meetup.cover" :src="meetup.cover" alt="" loading="lazy" decoding="async" /><i v-else aria-hidden="true">{{ look.icon }}</i>
        <em>{{ t('hz.nav') }}</em></span>
      <span class="mtx"><small>{{ whenText(meetup) }}</small><b>{{ meetup.title }}</b><small v-if="progressText(meetup)" class="pg">{{ progressText(meetup) }}</small></span>
    </div>
    <div v-else-if="yp" class="mtp ypt" :class="{ off: yp.state !== 'ok' }" data-testid="card-yp" :data-code="yp.code" :data-state="yp.state">
      <span class="mcv" :style="yp.pic || !yp.yp ? {} : { background: ypTone(yp.yp.category) }"><img v-small="190" v-if="yp.pic" :src="yp.pic" alt="" loading="lazy" decoding="async" /><i v-else aria-hidden="true">{{ yp.yp ? ypIcon(yp.yp.category) : '📒' }}</i>
        <em>{{ t('yp.nav') }}</em></span>
      <span class="mtx"><small v-if="yp.yp">{{ catName(yp.yp.category) }}</small><b>{{ yp.name }}</b><small v-if="yp.yp?.tagline" class="pg">{{ yp.yp.tagline }}</small></span>
    </div>
    <div v-else-if="house" class="mtp hs" data-testid="card-house" :data-code="house.code" :data-state="house.state" :class="{ off: house.state !== 'ok' }">
      <span class="mcv"><img v-small="190" v-if="house.pic" :src="house.pic" alt="" loading="lazy" decoding="async" /><i v-else aria-hidden="true">🏠</i>
        <em>{{ house.house ? houseCardTag(house.house) : t('fy.nav') }}</em></span>
      <span class="mtx"><small>{{ house.state === 'ok' ? houseCardPrice(house) : t('fy.pin.ph.' + (house.status === 'done' ? 'done' : 'off')) }}</small><b>{{ house.name }}</b>
        <small v-if="house.house" class="pg">{{ houseCardShape(house.house) }}</small></span>
    </div>
    <div v-else-if="cover" class="cv" :style="{ aspectRatio: String(cover.ratio) }">
      <img v-small="190" :src="cover.url" alt="" loading="lazy" decoding="async" />
      <i v-if="p.media[0]?.t === 'video'" class="play" aria-hidden="true"><svg viewBox="0 0 24 24" width="18" height="18"><path d="M8 5.5v13l11-6.5z" fill="currentColor" /></svg></i>
      <span v-if="p.media[0]?.secs" class="secs" data-testid="card-secs">{{ clock(p.media[0].secs) }}</span>
      <span v-if="tagName" class="ordered" data-testid="card-ordered">{{ t('pz.ordered', { name: tagName }) }}</span>
      <span v-else-if="shotOf" class="ordered" data-testid="card-shot">{{ t('hz.sh.badge', { title: shotOf.title }) }}</span>
    </div>
    <div v-else-if="news" class="nws" data-testid="card-news" :class="{ off: news.state !== 'ok' }">
      <img v-small="190" v-if="news.pic && news.state === 'ok'" :src="news.pic" alt="" loading="lazy" decoding="async" />
      <span><i>{{ t('nw.title') }}</i>{{ news.name }}</span></div>
    <div v-else-if="goCard" class="nws gor" data-testid="card-go" :data-kind="goCard.k" :data-state="goCard.state" :class="{ off: !goOn }">
      <img v-small="190" v-if="goPic" :src="goPic" alt="" loading="lazy" decoding="async" />
      <span><i>{{ t('gc.kind') }}</i>{{ goTitle }}</span>
      <small data-testid="card-go-line">{{ goLine }}</small></div>
    <div v-else class="txt"><p>{{ p.body }}</p>
      <span v-if="tagName" class="ordered in" data-testid="card-ordered">{{ t('pz.ordered', { name: tagName }) }}</span></div>
    <i v-if="p.coupon" class="coupon" data-testid="card-coupon">{{ t('pz.coupon') }}</i>
    <i v-else-if="goCard && cover" class="coupon" data-testid="card-go-mark">{{ t('gc.kind') }}</i>
    <p v-if="(cover || news || meetup || goCard || house || yp) && p.body" class="title">{{ p.body }}</p>
    <span v-if="p.followed && !checking" class="hotb fo" data-testid="card-followed">{{ t('fo.badge') }}</span>
    <span v-else-if="hot && !checking" class="hotb" :class="p.hot" data-testid="card-hot">
      <svg v-if="p.hot === 'hot'" viewBox="0 0 24 24" width="11" height="11" aria-hidden="true"><path fill-rule="evenodd" clip-rule="evenodd" d="M12.963 2.286a.75.75 0 0 0-1.071-.136 9.742 9.742 0 0 0-3.539 6.177A7.547 7.547 0 0 1 6.648 6.61a.75.75 0 0 0-1.152-.082A9 9 0 1 0 15.68 4.534a7.46 7.46 0 0 1-2.717-2.248zM15.75 14.25a3.75 3.75 0 1 1-7.313-1.172c.628.465 1.35.81 2.133 1a5.99 5.99 0 0 1 1.925-3.545 3.75 3.75 0 0 1 3.255 3.717z" fill="currentColor" /></svg>{{ hot }}<b v-if="p.rising && p.hot === 'hot'" class="up" data-testid="card-rising" aria-hidden="true">↑</b></span>
    <div v-if="where" class="loc" :class="{ far, from: outside }" data-testid="card-where">
      <svg viewBox="0 0 24 24" width="12" height="12" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linejoin="round"><path d="M12 21.5s7-6.2 7-11.5a7 7 0 1 0-14 0c0 5.3 7 11.5 7 11.5z" /><circle cx="12" cy="10" r="2.6" /></svg>
      <span>{{ where }}</span></div>
    <div v-if="p.src?.ai" class="aim" data-testid="card-ai">{{ t('ops.src.ai_s') }}</div>
    <div class="by">
      <span class="av" :style="[p.author.color && !avatarOf(p.author) ? { background: p.author.color } : {}, lvRing(p.author.lv)]">
        <img v-small="24" v-if="avatarOf(p.author)" :src="avatarOf(p.author)" alt="" loading="lazy" /><template v-else>{{ initial }}</template></span>
      <span class="nm">{{ name }}</span>
      <MerchantBadge v-if="p.author.kind === 'brand'" />
      <LevelBadge v-else :lv="p.author.lv" />
      <OpsBadge :tag="p.author.ops" />
      <span class="grow"></span>
      <span class="lk" :class="{ on: p.liked }"><svg viewBox="0 0 24 24" width="13" height="13"><path d="M12 20s-7-4.4-7-10a4 4 0 0 1 7-2.6A4 4 0 0 1 19 10c0 5.6-7 10-7 10z" :fill="p.liked ? 'currentColor' : 'none'" stroke="currentColor" stroke-width="2" stroke-linejoin="round" /></svg>{{ p.likes }}</span>
    </div>
    <span v-if="checking" class="wait" data-testid="card-checking">{{ t(p.status !== 'preparing' ? 'ps.st.checking' : p.media[0]?.way?.state === 'failed' ? 'vdo.s.failed' : 'ps.st.preparing') }}</span>
    <span class="hint" aria-hidden="true">{{ t('pz.open_hint') }}</span>
  </router-link>
    <button v-if="canSay" type="button" class="dots" :class="{ plain: onText }" :aria-label="t('rcm.more')" aria-haspopup="menu" data-testid="card-more" @click="menu">
      <svg viewBox="0 0 24 24" width="16" height="16" aria-hidden="true"><circle cx="5.5" cy="12" r="1.8" fill="currentColor" /><circle cx="12" cy="12" r="1.8" fill="currentColor" /><circle cx="18.5" cy="12" r="1.8" fill="currentColor" /></svg>
    </button>
  </div>
</template>

<style scoped>
.aim { margin: 4px 10px 0; font-size: 11px; color: var(--muted); }
.pc { position: relative; display: block; background: var(--paper); border-radius: 12px; overflow: hidden; color: var(--ink); box-shadow: 0 2px 10px rgba(90, 40, 15, .07); break-inside: avoid; }
.cv { position: relative; background: #f1e3cf; max-height: 420px; overflow: hidden; }
.cv img { width: 100%; height: 100%; object-fit: cover; display: block; }
.play { position: absolute; top: 8px; inset-inline-start: 8px; width: 28px; height: 28px; border-radius: 50%; background: rgba(0, 0, 0, .45); color: #fff; display: grid; place-items: center; }
.nws { background: #fbefdc; }
.mtp { background: #fbefdc; }
.ypt.off { filter: grayscale(1); opacity: .7; }
.mcv { position: relative; display: grid; place-items: center; aspect-ratio: 4 / 3; overflow: hidden; }
.mcv img { position: absolute; inset: 0; width: 100%; height: 100%; object-fit: cover; }
.mcv i { font-style: normal; font-size: 48px; }
.mcv em { position: absolute; top: 8px; inset-inline-start: 8px; font-style: normal; font-size: 11px; font-weight: 700; color: var(--red-deep); background: var(--gold); border-radius: 4px; padding: 0 6px; line-height: 18px; }
.mtx { display: grid; gap: 2px; padding: 8px 10px; }
.mtx small { font-size: 12px; color: var(--red); font-weight: 600; }
.mtx small.pg { color: #8a6d4f; font-weight: 400; }
.hs .mcv em { background: #2f6f5e; color: #fff; }
.hs.off .mtx small, .hs.off .mtx b { color: #9b8b7d; }
.mtx b { font-size: 14px; line-height: 1.45; display: -webkit-box; -webkit-line-clamp: 2; line-clamp: 2; -webkit-box-orient: vertical; overflow: hidden; }
.nws img { display: block; width: 100%; aspect-ratio: 16 / 9; object-fit: cover; }
.nws span { display: block; padding: 8px 10px; font-size: 14px; font-weight: 600; line-height: 1.45; display: -webkit-box; -webkit-line-clamp: 3; line-clamp: 3; -webkit-box-orient: vertical; overflow: hidden; }
.nws i { font-style: normal; font-size: 11px; color: #fff; background: var(--red); border-radius: 3px; padding: 0 4px; margin-inline-end: 5px; vertical-align: 1px; font-weight: 600; }
.nws.off span { color: #9b8b7d; }
.gor img { aspect-ratio: 16 / 9; }
.gor small { display: block; padding: 0 10px 9px; margin-top: -4px; font-size: 12px; color: #a02c20; font-weight: 600; }
.gor.off small { color: #9b8b7d; font-weight: 400; }
.gor.off img { filter: grayscale(.6); opacity: .85; }
.txt { background: linear-gradient(180deg, #fbefdc, #f6e6cc); padding: 14px 12px 12px; position: relative; }
.txt p { margin: 0; font-size: 15px; line-height: 1.55; display: -webkit-box; -webkit-line-clamp: 5; line-clamp: 5; -webkit-box-orient: vertical; overflow: hidden; overflow-wrap: anywhere; white-space: pre-wrap; }
.ordered { position: absolute; inset-inline-start: 8px; bottom: 8px; max-width: calc(100% - 16px); background: #2f7d4f; color: #fff; font-size: 11px; line-height: 18px; padding: 0 6px; border-radius: 4px; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
.ordered.in { position: static; display: inline-block; margin-top: 8px; }
.coupon { position: absolute; top: 8px; inset-inline-end: 8px; font-style: normal; background: var(--gold); color: var(--red-deep); font-weight: 700; font-size: 12px; line-height: 20px; padding: 0 6px; border-radius: 4px; }
.title { margin: 8px 10px 0; font-size: 14px; line-height: 1.45; display: -webkit-box; -webkit-line-clamp: 2; line-clamp: 2; -webkit-box-orient: vertical; overflow: hidden; overflow-wrap: anywhere; }
.loc { display: flex; align-items: center; gap: 3px; margin: 6px 10px 0; font-size: 11px; color: #8a6d4f; min-width: 0; }
.loc span { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.loc svg { flex: none; color: #c9962b; }
.loc.far { color: #5b6474; }
.loc.far svg { color: #8b95a5; }
.loc.from { color: #b3401f; }
.loc.from svg { color: #d9603a; }
/* "热门", in the corner where a video's mark is: that one goes under it */
.hotb { position: absolute; top: 8px; inset-inline-start: 8px; display: inline-flex; align-items: center; gap: 3px; max-width: calc(100% - 56px); background: linear-gradient(90deg, #ee6a2f, #cf3a1f); color: #fff; font-size: 11px; font-weight: 700; line-height: 20px; padding: 0 7px 0 5px; border-radius: 999px; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; box-shadow: 0 1px 4px rgba(120, 40, 10, .3); }
.hotb svg { flex: none; }
.hotb .up { font-weight: 800; }
.hotb.fo { background: rgba(38, 30, 24, .72); padding: 0 8px; box-shadow: none; font-weight: 600; }
.secs { position: absolute; bottom: 8px; inset-inline-end: 8px; color: #fff; font-size: 12px; font-weight: 600; background: rgba(0, 0, 0, .6); border-radius: 5px; padding: 1px 6px; font-variant-numeric: tabular-nums; }
.pc.marked .play { top: 34px; }
.pc.marked .txt { padding-top: 36px; }
.pc.marked .nws { padding-top: 0; }
.by { display: flex; align-items: center; gap: 5px; padding: 8px 10px 10px; font-size: 12px; color: var(--muted); min-width: 0; }
.av { width: 20px; height: 20px; border-radius: 50%; background: #c98b4a; color: #fff; display: grid; place-items: center; font-size: 11px; overflow: hidden; flex: none; }
.av img { width: 100%; height: 100%; object-fit: cover; }
.nm { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; min-width: 0; }
.store { font-style: normal; flex: none; background: var(--red); color: #fff; font-size: 10px; line-height: 16px; padding: 0 4px; border-radius: 3px; }
.grow { flex: 1; }
.lk { display: inline-flex; align-items: center; gap: 2px; flex: none; }
.lk.on { color: var(--red); }
.wait { position: absolute; top: 8px; inset-inline-start: 8px; background: rgba(183, 121, 31, .92); color: #fff; font-size: 11px; line-height: 18px; padding: 0 6px; border-radius: 4px; }
/* "推荐": the "…", and a card folded after 不感兴趣 */
.pcw { position: relative; break-inside: avoid; }
.dots { position: absolute; top: 6px; inset-inline-end: 6px; z-index: 1; width: 26px; height: 26px; min-height: 0; padding: 0; border: 0; border-radius: 50%; display: grid; place-items: center; background: rgba(38, 30, 24, .5); color: #fff; cursor: pointer; }
.dots.plain { background: none; color: #a8957f; }
.pcw.say .coupon { inset-inline-end: 38px; }
.pcw.say .txt p { padding-inline-end: 18px; }
.pc.said { display: grid; gap: 6px; justify-items: start; padding: 14px 12px; background: #fbf4e8; border: 1px dashed #dcc7a6; box-shadow: none; }
.pc.said p { margin: 0; font-size: 13px; line-height: 1.55; color: #6f5a4b; }
.pc.said button { border: 0; background: none; padding: 2px 0; min-height: 0; color: var(--red); font-size: 13px; font-weight: 700; cursor: pointer; }
/* a mouse: the card lifts and says it opens (docs/PLAZA_PC_DESIGN.md §6) */
.hint { display: none; }
@media (hover: hover) and (min-width: 1024px) {
  .pc { transition: transform .15s ease, box-shadow .15s ease; }
  .pc:hover { transform: translateY(-2px); box-shadow: 0 8px 22px rgba(90, 40, 15, .16); }
  .pc:focus-visible { outline: 2px solid var(--red); outline-offset: 2px; }
  .hint { display: block; position: absolute; left: 50%; top: 10px; transform: translateX(-50%); background: rgba(36, 20, 12, .72); color: #fff; font-size: 12px; line-height: 22px; padding: 0 10px; border-radius: 999px; white-space: nowrap; opacity: 0; transition: opacity .15s ease; pointer-events: none; }
  .pc:hover .hint { opacity: 1; }
}
</style>
