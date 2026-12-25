<script setup lang="ts">
// Writing the one review of a finished order (docs/STORE_REVIEW_DESIGN.md
// §4.1): the overall stars large, with a word under them; the order's other
// scores; a few words if the customer likes; and, above the button, the
// rule: one review an order, not changed once sent, and not written again
// once deleted. What is put in stays in the page's draft when the sheet is
// closed without sending.
import { computed, ref } from 'vue'
import { ApiError, get, post } from '../../api'
import { t } from '../../i18n'
import { draftBody, reviewScores, scoreKey, scoresReady, starWord, type ReviewDraft } from '../../review'
import type { OrderReview } from '../../types'
import ReviewStars from './ReviewStars.vue'
import './reviewStrings'
import './review.css'

const props = defineProps<{
  token: string
  // the order's review as the server has it: a service order, a shipment, its people, the name it will be shown under
  state: OrderReview
  // delivered to the customer (a delivery is rated too)
  delivery: boolean
  store: { name: string; logo?: string }
  // what was bought and when it was finished, in a line
  about: string
  draft: ReviewDraft
}>()
const emit = defineEmits<{ close: []; done: [state: OrderReview] }>()

const scores = computed(() => reviewScores(props.state, props.delivery))
const ready = computed(() => scoresReady(scores.value, props.draft))
const busy = ref(false)
const error = ref('')

// While it is on its way the sheet stays: closed, the review was saved and
// the page behind went on saying it was not written (review d70f746 F12-2)
function shut() { if (!busy.value) emit('close') }
async function send() {
  if (busy.value) return
  if (!ready.value) { error.value = t('rv.pick_all'); return }
  busy.value = true; error.value = ''
  try {
    emit('done', await post<OrderReview>(`/customer/orders/${props.token}/review`, draftBody(props.draft)))
  } catch (e) {
    // reviewed or deleted meanwhile (another tab): show the order as it is now
    if (e instanceof ApiError && (e.code === 'ALREADY_REVIEWED' || e.code === 'REVIEW_DELETED')) {
      const now = await get<OrderReview>(`/customer/orders/${props.token}/review`).catch(() => null)
      if (now) { emit('done', now); return }
    }
    error.value = (e as Error).message
  }
  busy.value = false
}
</script>

<template>
  <div class="sheet-mask" @click.self="shut">
    <form class="sheet rv-sheet rvx" role="dialog" aria-modal="true" :aria-label="t('rv.title')" data-testid="review-form" @submit.prevent="send">
      <div class="rv-body">
        <span class="rv-grab" aria-hidden="true"></span>
        <div class="rv-head">
          <h2>{{ t('rv.title') }}</h2>
          <button type="button" class="rv-x" :aria-label="t('close')" data-testid="review-close" @click="shut">
            <svg viewBox="0 0 24 24" width="20" height="20" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"><path d="M6 6l12 12M18 6 6 18" /></svg></button>
        </div>
        <div class="rw-store">
          <img v-if="store.logo" :src="store.logo" alt="" /><span v-else class="ph">{{ store.name.slice(0, 1) }}</span>
          <div class="grow"><b>{{ store.name }}</b><small v-if="about">{{ about }}</small></div>
        </div>
        <!-- the overall stars: what "are you happy with this order?" asked -->
        <div class="rw-all" data-score="rating">
          <ReviewStars pick :value="draft.rating" :size="34" :gap="12" :label="t('rv.overall')" @pick="draft.rating = $event" />
          <span class="word" data-testid="review-word">{{ draft.rating ? t(starWord(draft.rating)) : t('rv.tap') }}</span>
        </div>
        <div v-if="scores.length || state.staff?.length" class="rw-rows">
          <div v-for="k in scores" :key="k" class="rw-row" :data-score="k">
            <span>{{ t(scoreKey(k, state.parcel)) }}</span>
            <ReviewStars pick :value="draft[k]" :size="22" :gap="8" :label="t(scoreKey(k, state.parcel))" @pick="draft[k] = $event" />
          </div>
          <!-- a service order: stars for each person who served, if the guest likes (docs/BOOKING_DESIGN.md §10.3) -->
          <div v-for="p in state.staff ?? []" :key="p.id" class="rw-row" data-testid="review-staff" :data-name="p.name">
            <span>{{ p.name }} <small>{{ t('bk.rv.optional') }}</small></span>
            <ReviewStars pick :value="draft.staff[p.id] ?? 0" :size="22" :gap="8" :label="p.name" @pick="draft.staff[p.id] = $event" />
          </div>
        </div>
        <label class="rw-text">
          <textarea v-model="draft.comment" rows="3" maxlength="500" :placeholder="t('rv.comment_ph')" :aria-label="t('rv.comment_ph')"></textarea>
          <span class="n">{{ draft.comment.length }}/500</span>
        </label>
        <p v-if="state.alias" class="rw-alias">
          <svg viewBox="0 0 24 24" width="18" height="18" aria-hidden="true"><circle cx="12" cy="9" r="4.2" /><path d="M3.5 21c.8-4.6 4.3-7 8.5-7s7.7 2.4 8.5 7z" /></svg>
          <span>{{ t('rv.alias_note', { name: state.alias }) }}</span></p>
        <p class="rw-rule" data-testid="review-rule"><i aria-hidden="true">!</i><span>{{ t('rv.rule') }}</span></p>
        <div v-if="error" class="banner bad">{{ error }}</div>
        <button class="rv-btn primary" :class="{ off: !ready }" :disabled="busy" data-testid="review-submit">{{ t('rv.submit') }}</button>
      </div>
    </form>
  </div>
</template>

<style scoped>
.rw-store { display: flex; align-items: center; gap: 10px; min-width: 0; }
.rw-store img, .rw-store .ph { width: 38px; height: 38px; border-radius: 10px; object-fit: cover; flex: none; background: var(--rv-soft); color: var(--rv-brand); display: grid; place-items: center; font-weight: 600; }
.rw-store .grow { min-width: 0; display: grid; gap: 1px; }
.rw-store b { font-size: 15px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.rw-store small { color: var(--rv-muted); font-size: 12.5px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.rw-all { display: grid; justify-items: center; gap: 8px; padding: 6px 0 4px; }
.rw-all .word { font-size: 14px; font-weight: 600; color: var(--rv-brand); min-height: 20px; }
.rw-rows { display: grid; gap: 2px; border-top: 1px solid var(--rv-line); padding-top: 8px; }
.rw-row { display: flex; align-items: center; justify-content: space-between; gap: 12px; padding: 5px 2px; font-size: 14px; }
.rw-row > span:first-child { min-width: 0; overflow-wrap: anywhere; }
.rw-row small { color: var(--rv-muted); }
.rw-text { position: relative; display: block; }
.rw-text textarea { display: block; border: 1.3px solid var(--rv-line); border-radius: 11px; background: color-mix(in srgb, var(--rv-card) 55%, #fff); color: var(--rv-ink); padding: 10px 11px 22px; font-size: 14px; line-height: 1.55; resize: none; }
.rw-text .n { position: absolute; inset-inline-end: 10px; bottom: 6px; font-size: 11px; color: var(--rv-muted); pointer-events: none; }
.rw-alias { display: flex; gap: 7px; align-items: flex-start; font-size: 12.5px; color: var(--rv-muted); line-height: 1.5; }
.rw-alias svg { flex: none; fill: var(--rv-brand); background: var(--rv-soft); border-radius: 50%; padding: 3px; margin-top: 1px; }
.rw-rule { display: flex; gap: 8px; align-items: flex-start; background: color-mix(in srgb, #f4c63d 22%, var(--rv-card)); border: 1px solid color-mix(in srgb, #d9a521 55%, var(--rv-card)); border-radius: 10px;
  padding: 8px 10px; font-size: 12.5px; line-height: 1.6; color: var(--rv-ink); }
.rw-rule i { width: 17px; height: 17px; border-radius: 50%; background: #d9a521; color: #fff; font-style: normal; font-size: 11px; font-weight: 700; display: grid; place-items: center; flex: none; margin-top: 2px; }
</style>
