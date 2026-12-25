<script setup lang="ts">
// The reviews tab of the store page (docs/STORE_REVIEW_DESIGN.md §4.3): the
// score with its parts as bars, the filters, and a card a review. A customer
// who is logged in sees "my review" on their own, and deletes it here. Every
// store template shows this block (<HmReviews>), so its colours are the
// template's own (review/review.css).
import { computed, defineAsyncComponent, reactive, ref, watch } from 'vue'
import { get } from '../api'
import { latest } from '../retry'
import { intlTag, pick, t } from '../i18n'
import { barWidth, reviewParts } from '../review'
import type { OrderReview, Review, ReviewPage, ReviewSummary } from '../types'
import ReviewStars from './review/ReviewStars.vue'
import './parcel/parcelBrief'
import './review/reviewStrings'
import './review/review.css'
import LevelBadge from '../level/LevelBadge.vue'

// only those who delete a review download the sheet
const ReviewRemoveSheet = defineAsyncComponent(() => import('./review/ReviewRemoveSheet.vue'))

const props = defineProps<{ slug: string; summary: ReviewSummary; timezone: string; delivery: boolean }>()
// the score after a review was deleted: the page around this block shows it too
const emit = defineEmits<{ summary: [s: ReviewSummary] }>()

const filters = ['all', 'latest', 'good', 'bad'] as const
const filter = ref<typeof filters[number]>('all')
const state = reactive<{ reviews: Review[]; more: boolean; busy: boolean; error: string }>({ reviews: [], more: false, busy: true, error: '' })
const open = reactive(new Set<number>())

// a page asked for under another filter is dropped (review 5b80f72 F01-9)
const turn = latest()
// given: how many the server gave of this filter, those shown already too
let given = 0
async function load(reset: boolean) {
  const mine = turn.next()
  if (reset) given = 0
  state.busy = true; state.error = ''
  // another filter: the last one's reviews go, and with them where "more"
  // would go on from (review d70f746 F17-6)
  if (reset) { state.reviews = []; state.more = false }
  try {
    const p = await get<ReviewPage>(`/stores/${props.slug}/reviews?filter=${filter.value}&offset=${given}`)
    if (!mine()) return
    given += p.reviews.length
    // one written meanwhile pushes the last of a page onto the next
    const have = new Set(state.reviews.map(r => r.id))
    state.reviews = [...state.reviews, ...p.reviews.filter(r => !have.has(r.id))]
    state.more = p.more
  } catch (e) { if (mine()) state.error = (e as Error).message }
  if (mine()) state.busy = false
}
watch(filter, () => load(true), { immediate: true })

const one = (n: number) => n.toFixed(1).replace(/\.0$/, '')
// The parts of the score, a bar each: a goods store's taste and packaging,
// the delivery where it delivers, a forwarder's speed, packing and service
// (docs/PARCEL_DESIGN.md §4.8). A part the store has no reviews of is not drawn.
const parts = computed(() => {
  const s = props.summary
  const out: { id: string; label: string; score: number }[] = []
  if (s.goods !== 0) out.push({ id: 'taste', label: 'sf.taste', score: s.taste }, { id: 'packaging', label: 'sf.packaging', score: s.packaging })
  if (props.delivery && !(s.parcel && s.goods === 0)) out.push({ id: 'delivery', label: 'sf.delivery_score', score: s.delivery })
  if (s.parcel) {
    out.push({ id: 'speed', label: 'jy.rv.speed', score: s.speed ?? 0 })
    if (s.goods === 0) out.push({ id: 'packing', label: 'jy.rv.packing', score: s.packaging })
    out.push({ id: 'service', label: 'jy.rv.service', score: s.service ?? 0 })
  }
  return out.filter(p => p.score > 0)
})

// 2026-11-19 18:38 on the store's clock; within this year a phone shows 11-19 18:38
function when(iso: string) {
  try { return new Date(iso).toLocaleString('sv-SE', { timeZone: props.timezone, dateStyle: 'short', timeStyle: 'short' }) }
  catch { return new Date(iso).toLocaleString(intlTag()) }
}
const thisYear = when(new Date().toISOString()).slice(0, 5)
const shortWhen = (full: string) => full.startsWith(thisYear) ? full.slice(5) : full

// ---- deleting one's own review ----
const removing = ref<Review | null>(null)
const tip = ref('')
let tipTimer = 0
async function removed(_: OrderReview) {
  const gone = removing.value
  removing.value = null
  if (gone) { state.reviews = state.reviews.filter(r => r.id !== gone.id); given = Math.max(0, given - 1) }
  clearTimeout(tipTimer)
  tip.value = t('rv.removed'); tipTimer = window.setTimeout(() => { tip.value = '' }, 2600)
  // the score is worked out again from the reviews that remain
  const p = await get<ReviewPage>(`/stores/${props.slug}/reviews?filter=all&offset=0`).catch(() => null)
  if (p) emit('summary', p.summary)
}
</script>

<template>
  <div class="reviews rvx">
    <div class="rs-wrap">
      <aside class="rs-side">
        <div class="rs-card rs-sum" data-testid="review-summary">
          <div class="rs-score">
            <!-- the score under the platform's rules: a new store's too (docs/RATING_DESIGN.md) -->
            <b class="avg" data-testid="review-score">{{ summary.average ? one(summary.average) : '–' }}</b>
            <div class="of"><ReviewStars :value="summary.average" :size="17" :gap="3" /><span>{{ t('sf.rating_title') }}</span></div>
          </div>
          <div v-if="parts.length" class="rs-bars">
            <div v-for="p in parts" :key="p.id" class="bar" :data-part="p.id" :data-testid="p.id === 'speed' ? 'review-speed' : undefined">
              <span>{{ t(p.label) }}</span>
              <i aria-hidden="true"><u :style="{ width: barWidth(p.score) + '%' }"></u></i>
              <b>{{ p.score ? one(p.score) : '–' }}</b>
            </div>
          </div>
          <!-- what the score is of: a line of its own under the scores -->
          <div v-if="!summary.default && summary.recent && summary.months" class="recent" data-testid="review-recent">
            {{ t('sf.rating_recent', { m: summary.months, n: summary.recent }) }}</div>
        </div>
        <p class="rs-card rs-about">{{ t('rv.about') }}</p>
      </aside>
      <div class="rs-main">
        <div class="filters">
          <button v-for="f in filters" :key="f" type="button" :class="{ on: filter === f }" :aria-pressed="filter === f" :data-filter="f" @click="filter = f">{{ t('sf.f_' + f) }}</button>
        </div>
        <div v-if="state.error" class="banner bad" data-testid="review-error">{{ state.error }} <button type="button" class="btn link small" data-testid="review-retry" @click="load(!state.reviews.length)">{{ t('retry') }}</button></div>
        <p v-else-if="!state.busy && !state.reviews.length" class="none" data-testid="review-none">{{ t('sf.no_reviews') }}</p>
        <div class="list">
          <article v-for="r in state.reviews" :key="r.id" class="rs-card rv" :class="{ mine: r.mine }" data-testid="review" :data-mine="r.mine ? 1 : undefined">
            <div class="who">
              <span class="avatar" aria-hidden="true"><svg viewBox="0 0 24 24" width="24" height="24"><circle cx="12" cy="9" r="4.2" fill="currentColor" /><path d="M3.5 21c.8-4.6 4.3-7 8.5-7s7.7 2.4 8.5 7z" fill="currentColor" /></svg></span>
              <div class="grow">
                <div class="nm"><span>{{ r.display_name }}</span><LevelBadge :lv="r.lv" /><span v-if="r.mine" class="rv-mine-tag" data-testid="review-mine">{{ t('rv.mine') }}</span></div>
                <div class="st"><ReviewStars :value="r.rating" :size="14" :gap="2" />
                  <time :datetime="r.created_at"><span class="t-short">{{ shortWhen(when(r.created_at)) }}</span><span class="t-full">{{ when(r.created_at) }}</span></time></div>
              </div>
            </div>
            <div v-if="reviewParts(r).length" class="rv-parts"><span v-for="p in reviewParts(r)" :key="p.key">{{ t(p.key) }} <b>{{ p.n }}</b></span></div>
            <div v-for="p in (r.staff ?? []).filter(x => x.stars)" :key="p.id" class="staff"><span>{{ p.name }}</span><ReviewStars :value="p.stars" :size="12" /></div>
            <p :class="{ quiet: !r.comment }">{{ r.comment || t('sf.no_comment') }}</p>
            <div v-if="r.items.length || (r.mine && r.token)" class="foot">
              <div class="rv-chips chips">
                <span v-for="(it, i) in open.has(r.id) ? r.items : r.items.slice(0, 3)" :key="i">{{ pick(it.name, it.name_en) }}</span>
                <button v-if="r.items.length > 3" type="button" :aria-expanded="open.has(r.id)" :aria-label="t('rv.n_items', { n: r.items.length })"
                  @click="open.has(r.id) ? open.delete(r.id) : open.add(r.id)">{{ open.has(r.id) ? '︿' : t('rv.n_items', { n: r.items.length }) + ' ﹀' }}</button>
              </div>
              <button v-if="r.mine && r.token" type="button" class="rv-del" data-testid="review-remove" @click="removing = r">
                <svg viewBox="0 0 24 24" aria-hidden="true"><path d="M4 7h16M9.5 7V4.5h5V7M6.5 7l1 12.5h9l1-12.5M10 11v5M14 11v5" /></svg>{{ t('rv.remove_short') }}</button>
            </div>
          </article>
        </div>
        <div v-if="state.more" class="more"><button type="button" :disabled="state.busy" data-testid="review-more" @click="load(false)">{{ t('sf.more') }}</button></div>
      </div>
    </div>
    <ReviewRemoveSheet v-if="removing?.token" :token="removing.token" :rating="removing.rating" :comment="removing.comment" @close="removing = null" @removed="removed" />
    <div v-if="tip" class="rv-toast" role="status" data-testid="review-toast">{{ tip }}</div>
  </div>
</template>

<style scoped>
/* one column on a phone and a tablet held upright; where the block is wide,
   the score at the side (it stays while the reviews scroll) and the reviews two abreast */
.reviews { container-type: inline-size; }
.rs-wrap { display: grid; gap: 12px; }
.rs-side, .rs-main { display: grid; gap: 12px; min-width: 0; align-content: start; }
.rs-card { background: var(--rv-card); border: 1px solid var(--rv-line); border-radius: var(--rv-radius); padding: 14px; min-width: 0; }
.rs-about { display: none; margin: 0; font-size: 13px; line-height: 1.6; color: var(--rv-muted); }

.rs-sum { display: grid; grid-template-columns: auto minmax(0, 1fr); align-items: center; gap: 10px 18px; }
.rs-score { display: grid; justify-items: center; gap: 6px; }
.avg { font-size: 44px; line-height: 1; font-weight: 700; color: var(--rv-brand); min-width: 64px; text-align: center; }
.of { display: grid; justify-items: center; gap: 3px; font-size: 12px; color: var(--rv-muted); }
.rs-bars { display: grid; gap: 9px; min-width: 0; }
.bar { display: grid; grid-template-columns: auto minmax(0, 1fr) 28px; align-items: center; gap: 10px; font-size: 13.5px; color: var(--rv-muted); }
.bar > span { max-width: 96px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.bar i { height: 6px; border-radius: 3px; background: var(--rv-soft); overflow: hidden; display: block; }
.bar u { display: block; height: 100%; border-radius: 3px; background: var(--rv-star); }
.bar b { color: var(--rv-ink); font-weight: 600; text-align: end; }
.recent { grid-column: 1 / -1; border-top: 1px solid var(--rv-line); padding-top: 10px; font-size: 13px; color: var(--rv-muted); }

.filters { display: flex; gap: 8px; flex-wrap: wrap; }
.filters button { border: 1px solid var(--rv-line); background: var(--rv-card); color: var(--rv-ink); border-radius: 999px; padding: 5px 16px; font-size: 14px; min-height: 32px; cursor: pointer; }
.filters button.on { background: var(--rv-brand); border-color: var(--rv-brand); color: var(--rv-on-brand); font-weight: 600; }
.none { text-align: center; padding: 36px 0; margin: 0; color: var(--rv-muted); }
.list { display: grid; gap: 12px; align-items: start; }
.rv { display: grid; gap: 9px; }
.rv.mine { border-color: color-mix(in srgb, var(--rv-brand) 45%, var(--rv-card)); box-shadow: 0 0 0 2px color-mix(in srgb, var(--rv-brand) 9%, transparent); }
.rv p { margin: 0; font-size: 14.5px; line-height: 1.6; white-space: pre-wrap; overflow-wrap: anywhere; }
.rv p.quiet { font-size: 13px; color: color-mix(in srgb, var(--rv-muted) 72%, var(--rv-card)); }
.who { display: flex; align-items: center; gap: 10px; min-width: 0; }
.who .grow { min-width: 0; display: grid; gap: 4px; }
.avatar { width: 40px; height: 40px; border-radius: 50%; background: color-mix(in srgb, var(--rv-star) 26%, var(--rv-card)); color: var(--rv-brand); display: grid; place-items: center; flex: none; overflow: hidden; }
.nm { display: flex; align-items: center; gap: 8px; flex-wrap: wrap; font-size: 14.5px; min-width: 0; }
.nm > span:first-child { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; min-width: 0; }
.st { display: flex; align-items: center; gap: 8px; flex-wrap: wrap; }
.st time { font-size: 12px; color: var(--rv-muted); white-space: nowrap; }
.t-full { display: none; }
.staff { display: flex; align-items: center; justify-content: space-between; gap: 10px; font-size: 13px; color: var(--rv-muted); }
.foot { display: flex; align-items: flex-end; justify-content: space-between; gap: 10px; min-width: 0; }
.foot .rv-chips { flex: 1; }
.more { display: grid; justify-items: center; }
.more button { border: 1px solid var(--rv-line); background: var(--rv-card); color: var(--rv-ink); border-radius: 999px; padding: 8px 30px; font-size: 14px; font-weight: 600; min-height: 38px; cursor: pointer; }
.more button:disabled { opacity: .55; cursor: default; }

@container (min-width: 600px) {
  .rs-card { padding: 16px 18px; }
}
@container (min-width: 900px) {
  .rs-wrap { grid-template-columns: minmax(260px, 320px) minmax(0, 1fr); gap: 16px; align-items: start; }
  .rs-side { position: sticky; top: 76px; }
  .rs-about { display: block; }
  .rs-sum { grid-template-columns: minmax(0, 1fr); }
  .rs-score { grid-template-columns: auto minmax(0, 1fr); justify-items: start; align-items: center; gap: 12px; }
  .avg { font-size: 52px; text-align: start; min-width: 0; }
  .of { justify-items: start; gap: 6px; font-size: 13px; }
  .list { grid-template-columns: repeat(2, minmax(0, 1fr)); }
  .t-short { display: none; }
  .t-full { display: inline; }
}
</style>
