<script setup lang="ts">
// What the customer has said about their orders (docs/STORE_REVIEW_DESIGN.md
// §4.4). A review is never changed; its writer may delete it here, and a
// deleted one is not listed again.
import { storePath } from '../../site'
import { defineAsyncComponent, ref, watch } from 'vue'
import { pick, t, sn } from '../../i18n'
import { reviewParts, starWord } from '../../review'
import ReviewStars from '../review/ReviewStars.vue'
import '../review/reviewStrings'
import MeIntro from './MeIntro.vue'
import MePage from './MePage.vue'
import { dateTime, describe, me, myReviews, type MyReview } from './me'

// only those who delete a review download the sheet
const ReviewRemoveSheet = defineAsyncComponent(() => import('../review/ReviewRemoveSheet.vue'))

const reviews = ref<MyReview[] | null>(null)
const error = ref('')
watch(() => me.profile?.id, async id => {
  if (!id) return
  try { reviews.value = await myReviews() } catch (e) { error.value = describe(e) }
}, { immediate: true })

const removing = ref<MyReview | null>(null)
// one was deleted on this visit: a line says where it went
const gone = ref(false)
const tip = ref('')
let tipTimer = 0
function removed() {
  const r = removing.value
  removing.value = null
  if (r && reviews.value) reviews.value = reviews.value.filter(x => x.id !== r.id)
  gone.value = true
  clearTimeout(tipTimer)
  tip.value = t('rv.removed'); tipTimer = window.setTimeout(() => { tip.value = '' }, 2600)
}
</script>

<template>
  <MePage :title="t('mr.title')" layout="two">
    <MeIntro :title="t('mi.reviews')" :sub="t('mi.reviews_sub')" :icon="'M19 12v5.5a2 2 0 0 1-2 2H6.5a2 2 0 0 1-2-2v-11a2 2 0 0 1 2-2H14M8 10h4M8 14h3M14.5 13.5l6-6-2-2-6 6-.5 2.5z'" />
    <div v-if="error" class="banner bad">{{ error }}</div>
    <div v-if="reviews && !reviews.length && !gone" class="card empty" data-testid="reviews-empty">{{ t('mr.none') }}</div>
    <div v-for="r in reviews ?? []" :key="r.id" class="card cell mrv rvx" data-testid="my-review">
      <div class="top">
        <img v-if="r.store.logo_url" :src="r.store.logo_url" alt="" class="me-logo" /><span v-else class="me-logo">{{ sn(r.store).slice(0, 1) }}</span>
        <div class="grow"><router-link :to="storePath(r.store.slug)" class="nm">{{ sn(r.store) }}</router-link>
          <div class="small muted">{{ dateTime(r.created_at) }}</div></div>
        <div class="score"><ReviewStars :value="r.rating" :size="15" :gap="3" /><b v-if="starWord(r.rating)">{{ t(starWord(r.rating)) }}</b></div>
      </div>
      <div v-if="reviewParts(r).length" class="rv-parts"><span v-for="p in reviewParts(r)" :key="p.key">{{ t(p.key) }} <b>{{ p.n }}</b></span></div>
      <p :class="{ quiet: !r.comment }">{{ r.comment || t('rv.no_text') }}</p>
      <div v-if="r.items.length" class="rv-chips"><span v-for="(it, i) in r.items" :key="i">{{ pick(it.name, it.name_en) }}</span></div>
      <div class="foot">
        <router-link :to="`/o/${r.token}`" class="me-go">{{ t('mr.order') }} ›</router-link>
        <button data-help="rv-remove" type="button" class="rv-del box" data-testid="my-review-remove" @click="removing = r">
          <svg viewBox="0 0 24 24" aria-hidden="true"><path d="M4 7h16M9.5 7V4.5h5V7M6.5 7l1 12.5h9l1-12.5M10 11v5M14 11v5" /></svg>{{ t('rv.remove_short') }}</button>
      </div>
    </div>
    <p v-if="gone" class="mrv-gone" data-testid="reviews-gone">{{ t('mr.gone_note') }}</p>
    <ReviewRemoveSheet v-if="removing?.token" :token="removing.token" :store="{ name: sn(removing.store), logo: removing.store.logo_url }" :rating="removing.rating" :comment="removing.comment"
      @close="removing = null" @removed="removed" />
    <div v-if="tip" class="rv-toast" role="status" data-testid="review-toast">{{ tip }}</div>
  </MePage>
</template>

<style scoped>
.mrv { display: grid; gap: 9px; }
.top { display: flex; align-items: flex-start; gap: 10px; min-width: 0; }
.top .grow { min-width: 0; }
.nm { color: var(--ink); font-size: 14px; font-weight: 600; display: block; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.score { display: grid; justify-items: end; gap: 3px; flex: none; }
.score b { color: var(--red, #a02c20); font-size: 12.5px; font-weight: 500; }
.mrv p { margin: 0; font-size: 14px; line-height: 1.6; white-space: pre-wrap; overflow-wrap: anywhere; }
.mrv p.quiet { font-size: 13px; color: color-mix(in srgb, var(--rv-muted) 72%, var(--rv-card)); }
.foot { display: flex; align-items: center; justify-content: space-between; gap: 10px; border-top: 1px solid var(--rv-line); padding-top: 9px; }
.mrv-gone { text-align: center; color: var(--muted); font-size: 12.5px; line-height: 1.6; margin: 6px 12px; }
</style>
