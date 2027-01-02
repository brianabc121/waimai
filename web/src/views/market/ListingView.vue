<script setup lang="ts">
// One listing on its own page (docs/SECONDHAND_JOBS_DESIGN.md §6.2, screen
// 03, /market/:id). On a phone the customer's page with the listing in one
// column and "⋯" in the red bar; from an iPad up the plaza's page, as a
// post's (docs/POST_PAGE_DESIGN.md §8): "返回" over it and, opened from a
// list, the one before and after in that list; the listing in two halves
// (ListingBody); what else is for sale near under it. Until 2027-01-02 a
// computer showed it in a window over the list.
import { defineAsyncComponent, ref } from 'vue'
import { useRouter } from 'vue-router'
import { t } from '../../i18n'
import type { ListingDetail } from '../../market'
import { tablet, wide } from '../../wide'
import { useSteps } from '../plaza/paged'
import PageNav from '../plaza/PageNav.vue'
import PlazaPage from '../plaza/PlazaPage.vue'
import ListingBody from './ListingBody.vue'
import ListingMore from './ListingMore.vue'

// a picture full screen, as a post's
const FeedDialogs = defineAsyncComponent(() => import('../feed/FeedDialogs.vue'))

const props = defineProps<{ id: string }>()
const router = useRouter()
const body = ref<InstanceType<typeof ListingBody> | null>(null)
const now = ref<ListingDetail | null>(null)
const { near, step, going } = useSteps(() => Number(props.id))
// opened by a link there is nothing to go back to: the channel
function back() { if (window.history.state?.back) router.back(); else void router.replace('/market') }
</script>

<template>
  <PlazaPage channel="market" :title="t('xz.detail')" back="/market">
    <template v-if="!tablet" #right><button type="button" class="dots" :aria-label="t('more')" data-testid="listing-menu" @click="body?.toggleMenu()">⋯</button></template>
    <template v-else-if="!wide" #right><PageNav :near="near" tid="listing" @step="step" /></template>
    <PageNav v-if="wide" :near="near" tid="listing" back @step="step" @back="back" />
    <template v-if="tablet">
      <div class="pd-two card"><ListingBody :id="id" split :going="going" @shown="l => now = l" /></div>
      <ListingMore v-if="now" :id="now.id" :cat="now.category" />
      <FeedDialogs />
    </template>
    <ListingBody v-else :id="id" ref="body" />
  </PlazaPage>
</template>

<style scoped>
.dots { width: 40px; height: 40px; border: 0; background: none; color: #fff; font-size: 22px; cursor: pointer; }
/* nothing is cut off at its edge, or the halves would not stay in sight */
.pd-two.card { padding: 0; margin: 0; overflow: visible; border-radius: 16px; min-width: 0; }
</style>
