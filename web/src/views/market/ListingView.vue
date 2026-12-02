<script setup lang="ts">
// One listing on its own page (docs/SECONDHAND_JOBS_DESIGN.md §6.2, screen
// 03, /market/:id). On a phone the customer's page with the listing in one
// column and "⋯" in the red bar; from an iPad up the plaza's page with the
// listing in two halves (ListingBody, docs/PLAZA_PC_DESIGN.md §7); a
// computer opening it from the market's list sees it in a window over the
// list instead (PlazaOverlay).
import { ref } from 'vue'
import { t } from '../../i18n'
import { tablet } from '../../wide'
import PlazaPage from '../plaza/PlazaPage.vue'
import ListingBody from './ListingBody.vue'

defineProps<{ id: string }>()
const body = ref<InstanceType<typeof ListingBody> | null>(null)
</script>

<template>
  <PlazaPage channel="market" :title="t('xz.detail')" back="/market">
    <template v-if="!tablet" #right><button type="button" class="dots" :aria-label="t('more')" data-testid="listing-menu" @click="body?.toggleMenu()">⋯</button></template>
    <div v-if="tablet" class="lv-two card"><ListingBody :id="id" split /></div>
    <ListingBody v-else :id="id" ref="body" />
  </PlazaPage>
</template>

<style scoped>
.dots { width: 40px; height: 40px; border: 0; background: none; color: #fff; font-size: 22px; cursor: pointer; }
.lv-two.card { padding: 0; overflow: hidden; height: min(780px, calc(100vh - 120px)); min-height: 520px; display: grid; }
</style>
