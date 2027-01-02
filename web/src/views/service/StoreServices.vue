<script setup lang="ts">
// What a service store sells, on its page (docs/SERVICE_STORE_STYLE_DESIGN.md
// §3.2): the services as cards, the people, two reviews, the store's pictures
// and what to know before coming, one after another. What is picked is kept
// with the page (ShellBooking) for the bar and the side panel, and goes with
// the guest to the booking page. Services never go into the goods cart.
// Classes are booked as a seat of a session (docs/SERVICE_DESIGN.md §5.11):
// their timetable comes first.
import { computed, defineAsyncComponent, ref, watch } from 'vue'
import { get } from '../../api'
import { intlTag, money, pick, t } from '../../i18n'
import { dishPromoOf } from '../../dishPromo'
import { dishTag } from '../../offerText'
import { doneAt, lineName, todayIn, type PublicStaff } from '../../service'
import type { ShellBooking } from '../../themes/sdk/shell'
import type { Review, ReviewPage, Storefront } from '../../types'
import ReviewStars from '../review/ReviewStars.vue'
import PersonCard from './PersonCard.vue'
import StoreClasses from './StoreClasses.vue'
import SvcCardBox from './SvcCard.vue'
import { cardsOf, finds, itemTexts, topCard, type PickedLine, type SvcCard } from './svcLook'
import { minsOf, soonText } from './svcWords'

// only those who open one download it
const SvcSheet = defineAsyncComponent(() => import('./SvcSheet.vue'))
const PersonSheet = defineAsyncComponent(() => import('./PersonSheet.vue'))
const PhotoBox = defineAsyncComponent(() => import('./PhotoBox.vue'))

const props = defineProps<{ store: Storefront; slug: string; booking: ShellBooking; query?: string }>()
const emit = defineEmits<{ reviews: [] }>()
const cur = computed(() => props.store.branch.currency)
const book = computed(() => props.booking.info)
const word = computed(() => book.value?.staff_word || t('bk.staff_word'))
const tz = computed(() => props.store.branch.timezone)
const today = computed(() => todayIn(tz.value))
const pk = props.booking.pick
const canBook = computed(() => props.booking.can)
// a store that only comes to homes (or only takes guests) books that way
const home = computed(() => !!book.value && !book.value.settings.visit)

// ---- the services, a card each ----
const all = computed(() => props.store.categories.flatMap(c => c.items))
const classes = computed(() => all.value.some(i => i.kind === 'service' && i.service?.book_shape === 'class'))
const cats = computed(() => props.store.categories.map(c => ({ id: c.id, name: c.name_tr || c.name,
  cards: cardsOf(c.items.filter(i => i.kind === 'service' && i.service?.online_bookable && !i.sold_out && i.service.book_shape !== 'class' && doneAt(i, home.value ? 'home' : 'visit')),
    lineName, i => minsOf(i)) })).filter(c => c.cards.length))
const cards = computed(() => cats.value.flatMap(c => c.cards))
const cat = ref(0)
watch(cats, l => { if (!l.some(c => c.id === cat.value)) cat.value = 0 })
const top = computed(() => topCard(cards.value))
const q = computed(() => (props.query ?? '').trim())
const shown = computed(() => q.value ? cards.value.filter(c => c.items.some(i => finds(q.value, itemTexts(i)))) : cat.value ? cats.value.find(c => c.id === cat.value)?.cards ?? [] : cards.value)
const deal = (id: number) => { const p = dishPromoOf(book.value?.promotions ?? [], id); return p ? dishTag(p, cur.value, t) : '' }

// ---- what is picked ----
const byId = computed(() => new Map(cards.value.flatMap(c => c.items).map(i => [i.id, i])))
// one gone from the page (sold out meanwhile) is no longer picked
watch(byId, m => { if (pk.lines.some(l => !m.has(l.item_id))) pk.lines = pk.lines.filter(l => m.has(l.item_id)) })
const has = (id: number) => pk.lines.some(l => l.item_id === id)
// the booking page takes eight
function add(l: PickedLine) { pk.lines = has(l.item_id) ? pk.lines.map(x => x.item_id === l.item_id ? l : x) : [...pk.lines, l].slice(0, 8) }
function drop(id: number) { pk.lines = pk.lines.filter(l => l.item_id !== id) }
function toggle(l: PickedLine) {
  const had = cardOf(l.item_id)?.items.filter(i => has(i.id)) ?? []
  if (had.length) had.forEach(i => drop(i.id))
  else add(l)
}
// another length of the same: one or the other, in its place
function swap(from: number, to: PickedLine) { pk.lines = pk.lines.map(l => l.item_id === from ? to : l) }
const cardOf = (id: number) => cards.value.find(c => c.items.some(i => i.id === id))

// ---- a service's page, a person's page ----
const openCard = ref<{ card: SvcCard; start: PickedLine } | null>(null), person = ref<PublicStaff | null>(null)
const openLine = computed(() => openCard.value ? pk.lines.find(l => openCard.value!.card.items.some(i => i.id === l.item_id)) : undefined)
function show(l: PickedLine) { const c = cardOf(l.item_id); if (c) openCard.value = { card: c, start: l } }
function picked(l: PickedLine) {
  const o = openCard.value
  if (!o) return
  const was = openLine.value
  if (was && was.item_id !== l.item_id) pk.lines = pk.lines.map(x => x === was ? l : x)
  else add(l)
  openCard.value = null
}
function dropOpen() { if (openLine.value) drop(openLine.value.item_id); openCard.value = null }
function goWith(at: { day: string; time: string }) {
  pk.staff = person.value?.id ?? 0
  if (at.day) { pk.day = at.day; pk.time = at.time }
  person.value = null
  props.booking.go()
}

// ---- the people ----
const staff = computed(() => (book.value?.staff ?? []).filter(p => !home.value || p.home_ok))
const people = computed(() => q.value ? staff.value.filter(p => finds(q.value, [p.name, p.bio, p.level_name, ...p.tags])) : staff.value)
const nextOf = (id: number) => soonText(props.booking.soon?.staff.find(s => s.id === id)?.next ?? '', today.value)
// at a hairdresser's the person comes before the service
const first = computed(() => ['hair', 'nails'].includes(props.store.branch.business_type ?? ''))

// ---- two reviews ----
const reviews = ref<Review[]>([])
watch(() => props.slug, async s => {
  reviews.value = []
  if (!props.store.rating.count) return
  const r = await get<ReviewPage>(`/stores/${s}/reviews?filter=latest&offset=0`).catch(() => null)
  if (r && s === props.slug) reviews.value = r.reviews
}, { immediate: true })
const two = computed(() => reviews.value.filter(r => r.comment).slice(0, 2))
const when = (iso: string) => new Date(iso).toLocaleDateString(intlTag(), { timeZone: tz.value, month: 'short', day: 'numeric' })
const ofWhat = (r: Review) => [...r.items.slice(0, 2).map(i => pick(i.name, i.name_en)), ...(r.staff ?? []).map(s => s.name)].join(' · ')

// ---- the store's pictures (on a computer they are at the top of the page) ----
const photos = computed(() => props.store.media ?? [])
const big = ref(-1)

// ---- what to know before coming: only what the store set ----
const know = computed(() => {
  const s = book.value?.settings
  if (!s) return []
  const rooms = s.room_pick && !home.value ? book.value!.room_kinds.map(k => pick(k.name, k.name_en) + (k.fee ? ` +${money(k.fee, cur.value)}` : '')) : []
  return [
    { k: 'bk.s.k_note', v: s.notice }, { k: 'bk.s.k_confirm', v: s.confirm ? t('bk.c.pending') : '' },
    { k: 'bk.s.k_change', v: t('bk.c.change_rule', { h: Math.round(s.change_min / 60 * 10) / 10 }) },
    { k: 'bk.s.k_pay', v: t(home.value ? 'hv.pay_after' : 'bk.c.pay_there') },
    { k: 'bk.s.k_room', v: rooms.length ? t('bk.s.rooms', { names: rooms.join(pick('、', ', ')) }) : '' },
  ].filter(x => x.v)
})
</script>

<template>
  <div class="svs" :class="{ room: booking.pick.lines.length }" data-testid="store-services">
    <StoreClasses v-if="classes && !q" class="sec" :slug="slug" :currency="cur" :can-book="canBook" />

    <section v-if="cards.length" class="sec items" :class="{ after: first && !q }">
      <div v-if="cats.length > 1 && !q" class="cats" role="group">
        <button type="button" :class="{ on: !cat }" :aria-pressed="!cat" @click="cat = 0">{{ t('bk.s.all') }}</button>
        <button v-for="c in cats" :key="c.id" type="button" :class="{ on: cat === c.id }" :aria-pressed="cat === c.id" data-testid="svc-cat" @click="cat = c.id">{{ c.name }}</button>
      </div>
      <h2 v-else-if="first && !q">{{ t('bk.s.tab') }}</h2>
      <div v-if="shown.length" class="cards">
        <SvcCardBox v-for="c in shown" :key="c.key" :card="c" :picked="booking.pick.lines" :currency="cur" :top="c.key === top" :deal="deal" @open="show" @toggle="toggle" @swap="swap" />
      </div>
      <p v-else-if="!people.length" class="none" data-testid="svc-none">{{ t('bk.s.not_found', { q }) }}</p>
    </section>
    <p v-else-if="!classes" class="sec none">{{ t('bk.c.no_services') }}</p>

    <section v-if="people.length" class="sec people" :class="{ lead: first && !q }" data-testid="svc-people">
      <header><h2>{{ word }}</h2><small v-if="people.length > 3">{{ t('bk.s.people_n', { n: people.length }) }}</small></header>
      <div class="strip"><PersonCard v-for="p in people" :key="p.id" :p="p" :next="nextOf(p.id)" @open="person = p" /></div>
    </section>

    <template v-if="!q">
      <section v-if="two.length" class="sec" data-testid="svc-reviews">
        <header><h2>{{ t('bk.s.reviews_h') }}<span v-if="store.rating.average" class="avg">★ {{ store.rating.average.toFixed(1) }}</span></h2>
          <button type="button" class="all" data-testid="svc-reviews-all" @click="emit('reviews')">{{ t('bk.s.all_n', { n: store.rating.count }) }} ›</button></header>
        <div class="revs">
          <article v-for="r in two" :key="r.id"><div class="who"><b>{{ r.display_name }}</b><ReviewStars :value="r.rating" :size="13" /><time :datetime="r.created_at">{{ when(r.created_at) }}</time></div>
            <p>{{ r.comment }}</p><small>{{ ofWhat(r) }}</small></article>
        </div>
      </section>

      <section v-if="photos.length > 1" class="sec place">
        <header><h2>{{ t('bk.s.place') }}</h2><button type="button" class="all" @click="big = 0">{{ t('bk.s.photos_n', { n: photos.length }) }} ›</button></header>
        <div class="pics"><button v-for="(m, i) in photos" :key="m.id" type="button" :aria-label="m.title_tr || m.title || t('bk.s.photo_at', { i: i + 1, n: photos.length })" @click="big = i">
          <img v-if="m.poster_url || m.kind !== 'video'" v-small="150" :src="m.poster_url || m.url" alt="" loading="lazy" /><i v-if="m.kind === 'video'" aria-hidden="true">▶</i></button></div>
      </section>

      <section v-if="know.length" class="sec" data-testid="svc-know">
        <h2>{{ t(home ? 'bk.s.know_home' : 'bk.s.know') }}</h2>
        <dl><template v-for="x in know" :key="x.k"><dt>{{ t(x.k) }}</dt><dd>{{ x.v }}</dd></template></dl>
      </section>
    </template>

    <SvcSheet v-if="openCard && !person" :key="openCard.card.key" :card="openCard.card" :start="openCard.start" :line="openLine" :currency="cur" :book="book" :word="word" :can-book="canBook"
      @close="openCard = null" @pick="picked" @drop="dropOpen" @person="person = $event" />
    <PersonSheet v-if="person && book" :key="person.id" :slug="slug" :p="person" :cards="cards" :lines="booking.pick.lines" :currency="cur" :book="book" :home="home" :reviews="reviews" :can-book="canBook"
      @close="person = null" @toggle="toggle" @go="goWith" />
    <PhotoBox v-if="big >= 0" :media="photos" :start="big" @close="big = -1" />
  </div>
</template>

<style scoped>
.svs { display: flex; flex-direction: column; gap: 8px; }
.sec { background: var(--paper, #fff); padding: 12px 14px 14px; min-width: 0; margin: 0; }
.sec.lead { order: -1; }
h2 { margin: 0; font-size: 16px; }
header { display: flex; align-items: baseline; justify-content: space-between; gap: 10px; margin-bottom: 9px; }
header small, .all { font-size: 12.5px; color: var(--muted); } .all { border: 0; background: none; padding: 0; font-family: inherit; cursor: pointer; white-space: nowrap; }
.avg { margin-inline-start: 8px; color: #b8741a; font-size: 15px; }
.none { color: var(--muted); text-align: center; padding-block: 34px; }
.cats { display: flex; gap: 7px; overflow-x: auto; margin: 0 -14px 10px; padding: 0 14px; scrollbar-width: none; }
.cats::-webkit-scrollbar, .strip::-webkit-scrollbar, .pics::-webkit-scrollbar { display: none; }
.cats button { flex: none; border: 1px solid #e3d3bb; background: #fff; border-radius: 999px; padding: 4px 14px; font: inherit; font-size: 13.5px; color: var(--ink); cursor: pointer; }
.cats .on { border-color: var(--brand); color: var(--brand); background: #fff4f2; font-weight: 600; }
.items > h2 { margin-bottom: 9px; }
.cards { display: grid; grid-template-columns: minmax(0, 1fr); gap: 9px; }
.strip { display: grid; grid-auto-flow: column; grid-auto-columns: 128px; gap: 9px; overflow-x: auto; margin: 0 -14px; padding: 0 14px 1px; scrollbar-width: none; }
.revs { display: grid; gap: 11px; } .revs article + article { border-top: 1px solid #efe3d1; padding-top: 11px; }
.who { display: flex; align-items: center; gap: 8px; font-size: 13.5px; } .who time { margin-inline-start: auto; color: var(--muted); font-size: 12px; }
.revs p { margin: 4px 0 2px; font-size: 13.5px; line-height: 1.6; overflow-wrap: anywhere; display: -webkit-box; -webkit-box-orient: vertical; -webkit-line-clamp: 4; overflow: hidden; }
.revs small { color: var(--muted); font-size: 12px; }
.pics { display: flex; gap: 8px; overflow-x: auto; margin: 0 -14px; padding: 0 14px; scrollbar-width: none; }
.pics button { position: relative; flex: none; width: 150px; height: 96px; border: 0; padding: 0; border-radius: 10px; overflow: hidden; background: #e9dcc8; cursor: pointer; }
.pics img { width: 100%; height: 100%; object-fit: cover; display: block; }
.pics i { position: absolute; inset: 0; display: grid; place-items: center; color: #fff; font-style: normal; font-size: 24px; text-shadow: 0 1px 6px rgba(0, 0, 0, .5); }
dl { display: grid; grid-template-columns: auto minmax(0, 1fr); gap: 7px 16px; margin: 9px 0 0; font-size: 13.5px; line-height: 1.55; }
dt { color: var(--muted); } dd { margin: 0; white-space: pre-wrap; overflow-wrap: anywhere; }
@media (min-width: 768px) {
  .svs { gap: 16px; } .sec { border: 1px solid #efe3d1; border-radius: 14px; padding: 16px 18px 18px; }
  .cards { grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 12px; }
  .cats { margin: 0 0 12px; padding: 0; flex-wrap: wrap; }
  .strip { grid-auto-flow: row; grid-template-columns: repeat(auto-fill, minmax(150px, 1fr)); margin: 0; padding: 0; gap: 12px; }
  .revs { grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 24px; } .revs article + article { border: 0; padding: 0; }
  .place { display: none; }
}
/* room for the bar at the foot of a phone */
@media (max-width: 767.98px) { .svs.room { padding-bottom: 64px; } }
</style>
