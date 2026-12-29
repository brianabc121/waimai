<script setup lang="ts">
// “广告 ⓘ” on a card of the plaza's lists (docs/LISTING_ADS_DESIGN.md TG69,
// TG71): a home's photo, a directory entry's name. The ⓘ opens why it is
// there (AdWhy, loaded only then); nothing else about the card changes.
import { defineAsyncComponent, ref } from 'vue'
import { t } from '../../i18n'
import type { ListingAd } from '../../tgAd'

defineProps<{ ad: ListingAd }>()
const AdWhy = defineAsyncComponent(() => import('./AdWhy.vue'))
const why = ref(false)
</script>

<template>
  <span class="admark" role="button" tabindex="0" :aria-label="t('tg.ad.why')" data-testid="listing-ad" :data-kind="ad.kind"
    @click.prevent.stop="why = true" @keydown.enter.prevent.stop="why = true" @keydown.space.prevent.stop="why = true">{{ t('tg.ad.label') }}<i aria-hidden="true">i</i></span>
  <AdWhy v-if="why" :ad="ad" @close="why = false" />
</template>

<style scoped>
.admark { flex: none; display: inline-flex; align-items: center; gap: 3px; font-size: 11.5px; font-weight: 600; line-height: 17px; padding: 0 4px 0 6px;
  border: 1px solid #c9b29a; border-radius: 5px; color: #7a6352; background: #fffaf3; cursor: pointer; white-space: nowrap; }
.admark i { font-style: normal; font-size: 9.5px; font-weight: 700; width: 12px; height: 12px; line-height: 10px; border: 1px solid currentColor; border-radius: 50%; display: inline-grid; place-items: center; }
</style>
