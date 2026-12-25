<script setup lang="ts">
// "删除这条评价？" (docs/STORE_REVIEW_DESIGN.md §4.2): a review is deleted
// for good, and its order is not reviewed again, so the customer is told
// both before it goes. The order's page, "my reviews" and the store's page
// all ask with this sheet.
import { ref } from 'vue'
import { del } from '../../api'
import { t } from '../../i18n'
import type { OrderReview } from '../../types'
import ReviewStars from './ReviewStars.vue'
import './reviewStrings'
import './review.css'

const props = defineProps<{
  // the order's link: what deletes its review
  token: string
  store?: { name: string; logo?: string }
  rating: number
  comment: string
}>()
const emit = defineEmits<{ close: []; removed: [state: OrderReview] }>()
const busy = ref(false)
const error = ref('')

// While it is on its way the sheet stays: closed, the review was gone and the
// page went on showing it (review d70f746 F17-7)
function shut() { if (!busy.value) emit('close') }
async function go() {
  busy.value = true; error.value = ''
  // deleting twice answers the same, so a second tap or a lost answer does no harm
  try { emit('removed', await del<OrderReview>(`/customer/orders/${props.token}/review`)) } catch (e) { error.value = (e as Error).message }
  busy.value = false
}
</script>

<template>
  <div class="sheet-mask" @click.self="shut">
    <div class="sheet rv-sheet rvx" role="alertdialog" aria-modal="true" :aria-label="t('rv.rm_title')" data-testid="review-remove-sheet">
      <div class="rv-body">
        <span class="rv-grab" aria-hidden="true"></span>
        <span class="rm-bin" aria-hidden="true"><svg viewBox="0 0 24 24"><path d="M4 7h16M9.5 7V4.5h5V7M6.5 7l1 12.5h9l1-12.5M10 11v5M14 11v5" /></svg></span>
        <h2 class="rm-title">{{ t('rv.rm_title') }}</h2>
        <div class="rm-what">
          <div class="row">
            <template v-if="store"><img v-small="60" v-if="store.logo" :src="store.logo" alt="" /><span v-else class="ph">{{ store.name.slice(0, 1) }}</span>
              <b class="grow">{{ store.name }}</b></template>
            <span v-else class="grow"></span>
            <ReviewStars :value="rating" :size="14" />
          </div>
          <p :class="{ none: !comment }">{{ comment || t('rv.no_text') }}</p>
        </div>
        <ul class="rm-list">
          <li><i aria-hidden="true">×</i><span>{{ t('rv.rm_1') }}</span></li>
          <li><i aria-hidden="true">×</i><span>{{ t('rv.rm_2') }}</span></li>
          <li><i aria-hidden="true">×</i><span>{{ t('rv.rm_3') }}</span></li>
        </ul>
        <div v-if="error" class="banner bad">{{ error }}</div>
        <div class="rm-acts">
          <button type="button" class="rv-btn line" :disabled="busy" data-testid="review-remove-keep" @click="shut">{{ t('rv.rm_keep') }}</button>
          <button type="button" class="rv-btn" :disabled="busy" data-testid="review-remove-go" @click="go">{{ t('rv.rm_go') }}</button>
        </div>
      </div>
    </div>
  </div>
</template>

<style scoped>
.rm-bin { width: 46px; height: 46px; border-radius: 50%; background: var(--rv-bad-soft); display: grid; place-items: center; justify-self: center; margin-top: 4px; }
.rm-bin svg { width: 23px; height: 23px; stroke: var(--rv-bad); fill: none; stroke-width: 1.8; stroke-linecap: round; stroke-linejoin: round; }
.rm-title { text-align: center; font-size: 17px; font-weight: 700; }
.rm-what { background: var(--rv-soft); border-radius: 10px; padding: 9px 11px; display: grid; gap: 6px; min-width: 0; }
.rm-what .row { display: flex; align-items: center; gap: 8px; min-width: 0; }
.rm-what img, .rm-what .ph { width: 26px; height: 26px; border-radius: 7px; object-fit: cover; flex: none; background: var(--rv-card); color: var(--rv-brand); display: grid; place-items: center; font-size: 13px; font-weight: 600; }
.rm-what b { font-size: 14px; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.rm-what p { font-size: 13px; line-height: 1.5; display: -webkit-box; -webkit-line-clamp: 2; -webkit-box-orient: vertical; overflow: hidden; overflow-wrap: anywhere; }
.rm-what p.none { color: var(--rv-muted); }
.rm-list { list-style: none; margin: 0; padding: 0; display: grid; gap: 7px; font-size: 13.5px; }
.rm-list li { display: flex; gap: 8px; align-items: flex-start; line-height: 1.45; }
.rm-list i { width: 18px; height: 18px; border-radius: 50%; background: var(--rv-bad-soft); color: var(--rv-bad); font-style: normal; font-size: 12px; display: grid; place-items: center; flex: none; margin-top: 1px; }
.rm-acts { display: grid; grid-template-columns: 1fr 1fr; gap: 10px; margin-top: 2px; }
</style>
