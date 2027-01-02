<script setup lang="ts">
// One listing (docs/SECONDHAND_JOBS_DESIGN.md §6.2, screen 03): the
// pictures, price and title, the rough place (a 500 m circle, never the
// point), how to deal, the description, the seller, the reminder to stay
// safe; at the bottom want, share and "聊一聊". The seller's own listing has
// their switches instead.
// split: in two halves, on an iPad or a computer (docs/POST_PAGE_DESIGN.md
// §8), as a post: the pictures large on the left, where they stay while the
// page is scrolled, and on the right the seller, the price and the rest;
// want, share and "聊一聊" stay at the bottom of the screen. A phone shows it
// in one column (ListingView).
import '../../sendGroupStrings'
import { computed, defineAsyncComponent, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { copyCard } from '../../cardClip'
import { intlTag, money, t } from '../../i18n'
import { dayAgo } from '../../jobs'
import { LISTING_REPORT_REASONS, catName, condName, deleteListing, kmText, leavingText, listingDetail, marketError, priceText, replyText,
  reportListing, setPhase, sinceText, startDeal, wantListing, type ListingDetail } from '../../market'
import { mall } from '../../mall'
import { blockPerson, personPath } from '../../plaza'
import { avatarOf } from '../../posts'
import { clientId } from '../../riderChat'
import { fx, signedIn } from '../feed/feed'
import JobReport from '../jobs/JobReport.vue'
import { useStay } from '../plaza/paged'
import PicBox from '../plaza/PicBox.vue'
import SoldSheet from './SoldSheet.vue'
import LevelBadge from '../../level/LevelBadge.vue'

// going: on the way to the one before or after, when what is shown stays until that one is there
const props = defineProps<{ id: string; split?: boolean; going?: () => boolean }>()
const emit = defineEmits<{ shown: [l: ListingDetail] }>()
const router = useRouter()
const it = ref<ListingDetail | null>(null)
const error = ref(''), note = ref(''), busy = ref(false)
const menu = ref(false), reporting = ref(false), selling = ref(false), asking = ref(false)
// "发到群聊" (docs/USER_GROUP_DESIGN.md §15): the listing's card, to a group the reader is in
const SendToGroup = defineAsyncComponent(() => import('../groups/SendToGroup.vue'))
const toGroup = ref(false)
const slide = ref(0), seenTo = ref(0)
const first = ref(''), firstError = ref('')

let seq = 0
async function load() {
  const n = ++seq, l = mall.loc
  try {
    const d = await listingDetail(Number(props.id), l?.lat ?? undefined, l?.lng ?? undefined)
    if (n !== seq) return
    if (d.id !== it.value?.id) { slide.value = 0; seenTo.value = 0 }
    it.value = d; error.value = ''
    emit('shown', d)
  } catch (e) { if (n === seq) error.value = marketError(e) }
}
// The page goes from one listing to another (the one before or after, or one
// of "更多推荐"): the same page, seen from its top again. The router leaves the
// scrolling of the list it was opened from, and puts back the page's own
// after this on the way back to it (scrollBehavior).
watch(() => props.id, () => {
  if (!props.going?.()) it.value = null
  menu.value = false; asking.value = false
  window.scrollTo(0, 0)
  void load()
}, { immediate: true })
defineExpose({ toggleMenu: () => { menu.value = !menu.value } })

const live = computed(() => it.value?.phase === 'selling' || it.value?.phase === 'reserved')
const face = computed(() => it.value?.seller_card)
const pic = computed(() => face.value ? avatarOf(face.value) : '')
const when = computed(() => {
  const l = it.value
  if (!l) return ''
  const a = t('xz.posted', { day: dayAgo(l.at) })
  return dayAgo(l.updated_at) !== dayAgo(l.at) ? a + ' · ' + t('xz.updated', { day: dayAgo(l.updated_at) }) : a
})
const sellerLine = computed(() => {
  const s = face.value
  if (!s) return ''
  return [sinceText(s.joined_at), t('xz.selling_n', { n: s.selling }), t('xz.sold_n', { n: s.sold })].join(' · ')
})
const shownStatus = computed(() => {
  const l = it.value
  if (!l?.mine) return ''
  if (l.status && l.status !== 'published') return l.status === 'pending' ? 'pending' : l.status
  return ''
})
const say = (s: string) => { note.value = s; window.setTimeout(() => { note.value = '' }, 2600) }
function onScroll(e: Event) {
  const el = e.target as HTMLElement
  // right to left (Arabic) scrollLeft runs below zero (F11b-18)
  slide.value = Math.round(Math.abs(el.scrollLeft) / Math.max(1, el.clientWidth))
  seenTo.value = Math.max(seenTo.value, slide.value)
}
// the box has the shape of the first one, so that it stays as it is when they are turned
const shape = computed(() => { const p = it.value?.photo_list[0]; return p?.w && p.h ? Math.min(Math.max(p.w / p.h, 3 / 4), 16 / 9) : 4 / 3 })
const left = ref<HTMLElement | null>(null)
const top = useStay(left)
const zoom = () => { fx.view = { media: it.value!.photo_list.map(p => ({ t: 'image' as const, ...p })), at: slide.value } }

async function want() {
  const l = it.value
  if (!l || !(await signedIn(router))) return
  try {
    const r = await wantListing(l.id, !l.wanted)
    l.wanted = r.wanted; l.wants = r.wants
  } catch (e) { say(marketError(e)) }
}
async function share() {
  const url = location.origin + `/market/${props.id}`
  try {
    if (navigator.share) { await navigator.share({ title: it.value?.title, url }); return }
    await navigator.clipboard.writeText(url); say(t('xz.copied'))
  } catch { /* the reader closed the share sheet */ }
}
async function copy() {
  menu.value = false
  try { await navigator.clipboard.writeText(location.origin + `/market/${props.id}`); say(t('xz.copied')) } catch { /* no clipboard */ }
}
// "copy card" (docs/CARD_MESSAGE_DESIGN.md §6.6, SECONDHAND_JOBS §13): pasted
// to a store or support; the text has no price, which can change
function copyListing() {
  menu.value = false
  const l = it.value
  if (!l) return
  void copyCard({ card: { k: 'listing', id: l.id }, name: l.title, pic: l.photo_list[0]?.url }, t('xz.clip', { title: l.title }))
}
const ratingMark = (r: string) => r === 'good' ? '👍' : r === 'bad' ? '👎' : '•'
const dayOf = (iso: string) => new Date(iso).toLocaleDateString(intlTag(), { month: 'short', day: 'numeric' })
async function report() { menu.value = false; if (await signedIn(router)) reporting.value = true }
async function block() {
  menu.value = false
  const h = it.value?.seller.handle
  if (!h || !(await signedIn(router)) || !confirm(t('xz.block_confirm'))) return
  try { await blockPerson(h, true); say(t('xz.blocked')); void router.replace('/market') } catch (e) { say(marketError(e)) }
}
async function chat() {
  const l = it.value
  if (!l) return
  if (l.thread_id) { void router.push(`/me/deals/${l.thread_id}`); return }
  if (!(await signedIn(router))) return
  firstError.value = ''
  asking.value = true
}
async function sendFirst() {
  const l = it.value, body = first.value.trim()
  if (!l || !body || busy.value) return
  busy.value = true; firstError.value = ''
  try {
    const r = await startDeal(l.id, body, clientId())
    asking.value = false
    void router.push(`/me/deals/${r.id}`)
  } catch (e) { firstError.value = marketError(e) }
  busy.value = false
}

// the seller's switches
async function act(f: () => Promise<unknown>, done = '') {
  busy.value = true
  try { await f(); if (done) say(done); await load() } catch (e) { say(marketError(e)) }
  busy.value = false
}
const reserve = () => act(() => setPhase(it.value!.id, it.value!.phase === 'reserved' ? 'selling' : 'reserved'))
function takeOff() { if (confirm(t('xz.off_confirm'))) void act(() => setPhase(it.value!.id, 'off')) }
async function remove() {
  const l = it.value
  if (!l || !confirm(t('xz.delete_confirm'))) return
  try { await deleteListing(l.id); void router.replace('/me/listings') } catch (e) { say(marketError(e)) }
}
</script>

<template>
  <div class="lb" :class="{ split }" data-testid="listing-view" :data-id="id">
    <div v-if="error" class="banner bad lb-msg" data-testid="listing-error">{{ error }}</div>
    <div v-else-if="!it" class="muted lb-msg">{{ t('loading') }}</div>
    <template v-else>
      <div v-if="split" ref="left" class="lb-left" :style="{ top: top + 'px' }" data-testid="listing-detail" :data-id="it.id" :data-phase="it.phase">
        <PicBox v-if="it.photo_list.length" v-model:at="slide" :media="it.photo_list" :shape="shape" tid="listing-pic" @zoom="zoom" />
      </div>
      <div v-else class="pics" data-testid="listing-detail" :data-id="it.id" :data-phase="it.phase">
        <div class="track" @scroll.passive="onScroll">
          <!-- the one shown and the next: the rest as they are swiped to -->
          <img v-for="(p, i) in it.photo_list" :key="i" :src="i <= seenTo + 1 ? p.url : undefined" alt="" />
        </div>
        <span v-if="it.photo_list.length > 1" class="count">{{ slide + 1 }} / {{ it.photo_list.length }}</span>
      </div>

      <div class="lb-side">
        <div class="lb-scroll">
          <div v-if="split" class="lb-head">
            <template v-if="face">
              <img v-if="pic" :src="pic" alt="" class="ava sm" /><span v-else class="ava sm ph">{{ [...face.name][0] }}</span>
              <span class="grow"><b>{{ face.name }} <LevelBadge :lv="face.lv" /> <span v-if="face.real" class="real">✓ {{ t('xz.real') }}</span></b>
                <small class="muted">{{ sellerLine }}</small></span>
              <router-link v-if="face.handle" :to="personPath(face.handle) + '?tab=selling'" class="btn small">{{ t('xz.seller_all') }}</router-link>
            </template>
            <span v-else class="grow"></span>
            <button type="button" class="dots" :aria-label="t('more')" data-testid="listing-menu" @click="menu = !menu">⋯</button>
          </div>
          <div v-if="menu" class="menu card" data-testid="listing-menu-list">
            <button type="button" @click="share(); menu = false">{{ t('xz.share') }}</button>
            <button type="button" @click="copy">{{ t('xz.copy') }}</button>
            <button v-if="!it.status || it.status === 'published'" type="button" data-testid="listing-copy-card" @click="copyListing">{{ t('cc.copy') }}</button>
            <button v-if="!it.status || it.status === 'published'" type="button" data-testid="listing-send-group" @click="toGroup = true; menu = false">{{ t('ug.send.title') }}</button>
            <template v-if="!it.mine">
              <button type="button" data-testid="listing-report" @click="report">{{ t('xz.report') }}</button>
              <button v-if="it.seller.handle" type="button" data-testid="listing-block" @click="block">{{ t('xz.block') }}</button>
            </template>
          </div>

          <div v-if="shownStatus" class="banner warn small" data-testid="listing-status">{{ shownStatus === 'pending' ? t('xz.held') : t('xz.ph.' + shownStatus) }}</div>
          <div v-else-if="it.sold_to_you" class="banner ok small">{{ t('xz.sold_you') }}</div>
          <div v-else-if="!live" class="banner info small" data-testid="listing-ended">{{ t('xz.ph.' + it.phase) }}</div>

          <div class="card top">
            <div class="row between"><span class="price" :class="{ free: it.free }"><b data-testid="listing-price">{{ priceText(it) }}</b>
              <small v-if="it.haggle && !it.free" class="hg">{{ t('xz.haggle') }}</small></span>
              <span class="small muted">♡ {{ t('xz.wants', { n: it.wants }) }}</span></div>
            <h1 data-testid="listing-title">{{ it.title }}</h1>
            <div class="tags"><span>{{ condName(it.condition) }}</span><span>{{ catName(it.category) }}</span>
              <span v-if="it.deliver" class="ok">{{ t('xz.deliver') }}</span><span v-if="it.phase === 'reserved'" class="warn">{{ t('xz.ph.reserved') }}</span>
              <small class="muted">{{ when }}</small></div>
            <p v-if="it.mine" class="small muted" data-testid="listing-stats">{{ t('xz.stats', { views: it.views ?? 0, wants: it.wants, deals: it.deals ?? 0 }) }}</p>
          </div>

          <div class="card rows">
            <div><span>{{ t('xz.where') }}</span><p><template v-if="it.area">{{ t('xz.where_near', { area: it.area }) }}</template>
              <small v-if="it.distance_km !== undefined" class="muted" data-testid="listing-away">{{ t('xz.away', { d: kmText(it.distance_km) }) }}</small></p></div>
            <div class="map" aria-hidden="true">
              <svg viewBox="0 0 320 110" preserveAspectRatio="xMidYMid slice"><rect width="320" height="110" fill="#efe6d6" />
                <g stroke="#fff" stroke-width="6"><path d="M0 30h320M0 78h320M60 0v110M140 0v110M220 0v110M290 0v110" /></g>
                <path d="M70 -10 250 120" stroke="#f3d67a" stroke-width="12" /><rect x="14" y="8" width="38" height="16" rx="3" fill="#d4e6c3" /></svg>
              <svg class="ring" viewBox="0 0 100 110"><circle cx="70" cy="55" r="42" fill="rgba(155,28,28,.14)" stroke="#9b6b5a" stroke-width="2" /></svg>
              <small>{{ t('xz.circle') }}</small>
            </div>
            <div><span>{{ t('xz.how') }}</span><p>{{ t('xz.face') }}<template v-if="it.deliver"> · {{ it.deliver_note ? t('xz.deliver_to', { to: it.deliver_note }) : t('xz.deliver_any') }}</template>
              <template v-if="it.meet_note"> · {{ t('xz.meet_at', { s: it.meet_note }) }}</template></p></div>
            <p v-if="it.orig_price || it.bought_on" class="small muted was" data-testid="listing-was">{{ [it.orig_price ? t('xz.orig', { v: money(it.orig_price, it.currency) }) : '',
              it.bought_on ? t('xz.bought', { d: it.bought_on }) : ''].filter(Boolean).join(' · ') }}</p>
          </div>

          <div v-if="it.body" class="card"><p class="body" :lang="it.lang || undefined" data-testid="listing-body">{{ it.body }}</p></div>

          <div v-if="face && !split" class="card seller" data-testid="listing-seller">
            <img v-if="pic" :src="pic" alt="" class="ava" /><span v-else class="ava ph">{{ [...face.name][0] }}</span>
            <span class="grow"><b>{{ face.name }} <LevelBadge :lv="face.lv" /> <span v-if="face.real" class="real">✓ {{ t('xz.real') }}</span></b>
              <small class="muted">{{ sellerLine }}<template v-if="face.reviews"> · <span class="good" data-testid="seller-good">{{ t('xz.good_n', { n: face.good }) }}</span></template></small>
              <small v-if="face.reply_mins !== undefined" class="muted">{{ replyText(face.reply_mins) }}</small>
              <small v-if="face.leaving_on" class="leave">{{ leavingText(face.leaving_on) }}</small></span>
            <router-link v-if="face.handle" :to="personPath(face.handle) + '?tab=selling'" class="btn small">{{ t('xz.seller_all') }}</router-link>
          </div>
          <div v-else-if="face && (face.reviews || face.reply_mins !== undefined || face.leaving_on)" class="card trust" data-testid="listing-seller">
            <small v-if="face.reviews" class="good" data-testid="seller-good">{{ t('xz.good_n', { n: face.good }) }}</small>
            <small v-if="face.reply_mins !== undefined" class="muted">{{ replyText(face.reply_mins) }}</small>
            <small v-if="face.leaving_on" class="leave">{{ leavingText(face.leaving_on) }}</small>
          </div>

          <div v-if="face?.recent?.length" class="card reviews" data-testid="seller-reviews">
            <b>{{ t('xz.rv.recent') }}</b>
            <div v-for="r in face.recent" :key="r.id" class="rv" :class="r.rating">
              <span class="mk" :title="t('xz.rv.' + r.rating)">{{ ratingMark(r.rating) }}</span>
              <span class="grow"><span>{{ r.body || t('xz.rv.' + r.rating) }}</span>
                <small class="muted">{{ [r.from?.name, r.title, dayOf(r.at)].filter(Boolean).join(' · ') }}</small></span>
            </div>
          </div>

          <div class="card safety" data-testid="listing-safety"><b>🛡 {{ t('xz.safety') }}</b><p>{{ t('xz.safety_text') }}</p></div>
          <p class="small muted alone">{{ t('xz.alone') }}</p>
        </div>

        <div v-if="it.mine" class="lbar mine" :data-dock-avoid="split ? '' : undefined" data-testid="listing-own">
          <router-link :to="`/market/${it.id}/edit`" class="btn small" data-testid="listing-edit">{{ t('xz.edit') }}</router-link>
          <template v-if="live">
            <button type="button" class="btn small" :disabled="busy" data-testid="listing-reserve" @click="reserve">{{ it.phase === 'reserved' ? t('xz.unreserve') : t('xz.reserve') }}</button>
            <button type="button" class="btn small" :disabled="busy" data-testid="listing-off" @click="takeOff">{{ t('xz.take_off') }}</button>
            <button type="button" class="btn primary small grow" :disabled="busy" data-testid="listing-sold" @click="selling = true">{{ t('xz.sold') }}</button>
          </template>
          <button v-else type="button" class="btn small" data-testid="listing-delete" @click="remove">{{ t('xz.delete') }}</button>
        </div>
        <div v-else class="lbar" :data-dock-avoid="split ? '' : undefined">
          <button type="button" class="ic" :class="{ on: it.wanted }" data-testid="listing-want" @click="want"><span>{{ it.wanted ? '♥' : '♡' }}</span>{{ t('xz.want') }}</button>
          <button type="button" class="ic" data-testid="listing-share" @click="share"><span>↗</span>{{ t('xz.share') }}</button>
          <button v-if="it.thread_id" type="button" class="btn primary grow" data-testid="listing-chat" @click="chat">{{ t('xz.chat_go') }}</button>
          <button v-else type="button" class="btn primary grow" :disabled="!live || it.market !== 'open'" data-testid="listing-chat" @click="chat">{{ t('xz.chat') }}</button>
        </div>
      </div>
    </template>

    <div v-if="asking && it" class="sheet-mask firstm" @click.self="asking = false">
      <form class="sheet" data-testid="deal-first" @submit.prevent="sendFirst">
        <div class="sheet-head"><b>{{ t('xz.chat') }} · {{ it.title }}</b></div>
        <div class="sheet-body">
          <div class="openers"><button v-for="k in ['xz.open1', 'xz.open2', 'xz.open3']" :key="k" type="button" @click="first = t(k)">{{ t(k) }}</button></div>
          <textarea v-model="first" rows="3" maxlength="1000" :placeholder="t('xz.first_ph')" data-testid="deal-first-input"></textarea>
          <p class="small muted">{{ t('xz.first_hint') }}</p>
          <div v-if="firstError" class="banner bad small" data-testid="deal-first-error">{{ firstError }}</div>
        </div>
        <div class="sheet-foot"><button class="btn primary block" :disabled="busy || !first.trim()" data-testid="deal-first-send">{{ t('xz.first_send') }}</button></div>
      </form>
    </div>
    <SoldSheet v-if="selling && it" :id="it.id" :title="it.title" @close="selling = false" @done="selling = false; load()" />
    <SendToGroup v-if="toGroup && it" :card="{ k: 'listing', id: it.id }" @close="toGroup = false" />
    <JobReport v-if="reporting && it" :reasons="LISTING_REPORT_REASONS" prefix="xz.r." :title="t('xz.report')" :after="t('xz.r.after')"
      :send="(r, n) => reportListing(it!.id, r, n)" @close="reporting = false" @done="reporting = false; say(t('jb.r.done'))" />
    <div v-if="note" class="lnote" role="status" data-testid="listing-note">{{ note }}</div>
  </div>
</template>

<style scoped>
/* one column (a phone): the cards one under another, as MePage lays them */
.lb { display: grid; gap: 10px; position: relative; min-width: 0; }
.lb-side, .lb-scroll { display: contents; }
.menu { position: absolute; inset-inline-end: 0; top: 0; z-index: 50; display: grid; padding: 4px !important; min-width: 150px; }
.menu button { border: 0; background: none; text-align: start; padding: 10px 12px; font: inherit; cursor: pointer; border-radius: 8px; }
.menu button:hover { background: #f6efe4; }
.pics { position: relative; margin: -4px 0 0; border-radius: 12px; overflow: hidden; background: #efe6d8; }
.track { display: flex; overflow-x: auto; scroll-snap-type: x mandatory; scrollbar-width: none; }
.track::-webkit-scrollbar { display: none; }
.track img { flex: none; width: 100%; max-height: 70vh; aspect-ratio: 1; object-fit: contain; scroll-snap-align: center; background: #efe6d8; }
.count { position: absolute; inset-inline-end: 10px; top: 10px; background: rgba(40, 28, 20, .6); color: #fff; font-size: 12px; padding: 2px 8px; border-radius: 999px; }
.top { display: grid; gap: 6px; }
.row { display: flex; align-items: center; gap: 8px; }
.between { justify-content: space-between; }
.price { display: flex; align-items: center; gap: 8px; }
.price b { color: var(--red, #9b1c1c); font-size: 24px; font-weight: 800; }
.price.free b { color: #b07a12; }
.hg { font-size: 12px; color: var(--red, #9b1c1c); border: 1px solid #e9b8a8; border-radius: 5px; padding: 0 5px; }
h1 { margin: 0; font-size: 18px; line-height: 1.45; overflow-wrap: anywhere; }
.tags { display: flex; flex-wrap: wrap; align-items: center; gap: 6px; }
.tags span { font-size: 12px; padding: 1px 8px; border-radius: 6px; background: #f2ebe0; color: #6b5a48; }
.tags span.ok { background: #e6f3ea; color: #23784b; }
.tags span.warn { background: #fbe9c8; color: #9a5b00; }
.rows { display: grid; gap: 10px; }
.rows > div:not(.map) { display: grid; grid-template-columns: 72px minmax(0, 1fr); gap: 10px; }
.rows span { color: var(--muted); font-size: 13px; }
.rows p { margin: 0; display: grid; gap: 2px; }
.map { position: relative; border-radius: 10px; overflow: hidden; height: 110px; }
.map svg { width: 100%; height: 100%; display: block; }
/* the circle goes by the height alone: whole, however wide the map is */
.map .ring { position: absolute; inset: 0; }
.map small { position: absolute; left: 8px; bottom: 8px; background: rgba(255, 255, 255, .9); border-radius: 6px; padding: 2px 8px; font-size: 12px; color: #5b4636; }
.body { white-space: pre-wrap; margin: 0; line-height: 1.65; overflow-wrap: anywhere; }
.seller { display: flex; align-items: center; gap: 10px; }
.ava { flex: none; width: 44px; height: 44px; border-radius: 50%; object-fit: cover; }
.ava.ph { display: grid; place-items: center; background: #3e8f73; color: #fff; font-size: 18px; }
.grow { flex: 1; min-width: 0; display: grid; gap: 2px; }
.seller b { font-size: 15px; }
.real { font-size: 11px; font-weight: 500; color: #23784b; background: #e6f3ea; border-radius: 5px; padding: 1px 6px; }
.leave { color: #9a5b00; font-size: 12px; }
.good { color: #23784b; }
.reviews { display: grid; gap: 8px; }
.reviews > b { font-size: 14px; }
.rv { display: flex; gap: 8px; align-items: flex-start; font-size: 13px; line-height: 1.5; }
.rv .mk { flex: none; width: 20px; text-align: center; }
.rv.bad .mk { filter: grayscale(.3); }
.rv span { overflow-wrap: anywhere; }
.safety { background: #fff8e8 !important; border: 1px solid #f0d49a; color: #7a4c00; }
.safety p { margin: 4px 0 0; font-size: 13px; line-height: 1.7; }
.alone { margin: 0 0 76px; line-height: 1.6; }
.lbar { position: fixed; left: 0; right: 0; bottom: 0; z-index: 30; display: flex; gap: 8px; align-items: center; padding: 10px 14px calc(10px + env(safe-area-inset-bottom)); background: var(--paper); border-top: 1px solid #efe3d1; }
.lbar .ic { display: grid; justify-items: center; border: 0; background: none; color: var(--muted); cursor: pointer; font-size: 12px; padding: 2px 8px; }
.lbar .ic span { font-size: 18px; line-height: 1.1; }
.lbar .ic.on { color: var(--red, #9b1c1c); }
.lbar .btn.grow { flex: 1; min-height: 44px; font-size: 15px; }
.lbar.mine { flex-wrap: wrap; }
.lbar.mine .btn.grow { min-height: 36px; }
.firstm { z-index: 85; }
.openers { display: flex; flex-wrap: wrap; gap: 8px; margin-bottom: 10px; }
.openers button { border: 1px solid #e3d5c0; background: #fff; color: #5b4636; border-radius: 999px; padding: 5px 12px; font-size: 13px; cursor: pointer; }
textarea { width: 100%; box-sizing: border-box; resize: vertical; font: inherit; font-size: 15px; border: 1px solid var(--line); border-radius: 10px; padding: 8px 10px; }
.lnote { position: fixed; left: 50%; bottom: calc(86px + env(safe-area-inset-bottom)); transform: translateX(-50%); z-index: 95; max-width: calc(100% - 32px); background: rgba(30, 20, 14, .88); color: #fff; padding: 9px 16px; border-radius: 10px; font-size: 14px; }

/* in two halves (docs/POST_PAGE_DESIGN.md §8): nothing scrolls on its own,
   only the page; the pictures, and the buttons at the bottom, stay in sight */
.lb.split { grid-template-columns: minmax(0, 1.25fr) minmax(0, 1fr); gap: 0; background: var(--paper); border-radius: inherit; }
.split .lb-msg { grid-column: 1 / -1; justify-self: center; margin: 40px; }
.lb-left { position: sticky; align-self: start; min-width: 0; padding: 18px; padding-inline-end: 0; }
.split .lb-side { display: grid; grid-template-rows: 1fr auto; grid-template-columns: minmax(0, 1fr); min-width: 0; position: relative; }
.split .lb-scroll { display: grid; grid-template-columns: minmax(0, 1fr); gap: 16px; align-content: start; padding: 0 24px 22px; }
.lb-head { display: flex; align-items: center; gap: 12px; margin: 0 -24px; padding: 18px 24px 16px; border-bottom: 1px solid #efe3d1; }
.lb-head b { font-size: 16px; }
.lb-head .muted { font-size: 13px; }
.ava.sm { width: 46px; height: 46px; }
.dots { flex: none; width: 34px; height: 34px; border: 0; border-radius: 50%; background: none; color: var(--ink); font-size: 20px; cursor: pointer; }
.dots:hover { background: #f6efe4; }
.split .menu { top: 62px; inset-inline-end: 20px; }
.split .card { box-shadow: none; padding: 0; background: none; }
.split .top { gap: 10px; }
.split .price b { font-size: 32px; line-height: 1.2; }
.split h1 { font-size: 22px; }
.split .tags span, .split .tags small { font-size: 13px; }
.split .rows { gap: 12px; }
.split .rows > div:not(.map) { grid-template-columns: 84px minmax(0, 1fr); }
.split .rows span { font-size: 14px; }
.split .map { height: 150px; }
.split .body { font-size: 17px; line-height: 1.75; }
.split .safety { padding: 12px 14px; border-radius: 10px; }
.split .safety p { font-size: 14px; }
.split .trust { display: flex; flex-wrap: wrap; gap: 4px 12px; }
.split .reviews { border-top: 1px solid #efe3d1; padding-top: 14px; }
.split .alone { margin: 0; }
.split .lbar { position: sticky; z-index: 3; gap: 10px; padding: 14px 24px; border-end-end-radius: 16px; }
.split .lbar:not(.mine) .ic { display: inline-flex; align-items: center; gap: 5px; min-height: 42px; padding: 0 16px; border: 1px solid #e3cfb3; border-radius: 999px; font-size: 14px; color: #5d4637; }
.split .lbar:not(.mine) .ic:hover, .split .lbar:not(.mine) .ic.on { color: var(--red); border-color: var(--red); }
.split .lbar:not(.mine) .ic span { font-size: 16px; }
@media (max-width: 1023px) {
  .lb.split { grid-template-columns: minmax(0, 1fr) minmax(0, 1fr); }
  .lb-left { padding: 14px; padding-inline-end: 0; }
  .split .lb-scroll { padding: 0 16px 18px; }
  .lb-head { margin: 0 -16px; padding: 14px 16px; flex-wrap: wrap; }
  .split .body { font-size: 16px; }
  .split .lbar { padding: 12px 16px; gap: 8px; }
  .split .lbar:not(.mine) .ic { padding: 0 12px; }
}
</style>
