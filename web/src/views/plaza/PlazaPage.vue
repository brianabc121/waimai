<script setup lang="ts">
// A page inside the plaza (a post, a person, a listing, a job, later a news
// story): on a phone the customer's page as before (MePage, its red bar and
// the way back); on an iPad the red top bar with "广场" lit and the page in
// the middle; on a computer the plaza's left column beside it, as on the
// channels (docs/PLAZA_PC_DESIGN.md §7, §11). It is no longer framed as
// "个人中心", whose list of orders and coupons it had on the left.
import { onMounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import { t } from '../../i18n'
import { chosenCity } from '../../plaza'
import { tablet, wide } from '../../wide'
import CustomerNav from '../me/CustomerNav.vue'
import MePage from '../me/MePage.vue'
import PlazaRail from './PlazaRail.vue'

const props = withDefaults(defineProps<{
  channel: 'feed' | 'news' | 'market' | 'jobs'
  title: string; back: string; open?: boolean
}>(), { open: true })
const router = useRouter()
const HOME = { feed: '/plaza', news: '/news', market: '/market', jobs: '/jobs' } as const
const city = ref('')
onMounted(async () => {
  if (!wide.value) return
  try { city.value = (await chosenCity())?.name ?? '' } catch { /* the column goes without the city */ }
})
function goBack() { if (window.history.state?.back) router.back(); else void router.replace(props.back) }
</script>

<template>
  <MePage v-if="!tablet" :title="title" :open="open" :back="back" active="plaza">
    <template v-if="$slots.right" #right><slot name="right" /></template>
    <slot />
  </MePage>
  <div v-else class="pzp pzf mepage warm" :class="{ pzpc: wide }" :data-channel="channel">
    <CustomerNav active="plaza" />
    <div v-if="wide" class="pzp-pc">
      <PlazaRail :channel="channel" :where="city || t('pz.choose_city')" where-id="page-city" @where="router.push(HOME[channel])" />
      <main class="pzp-body"><slot /></main>
    </div>
    <div v-else class="pzp-mid">
      <header class="pzp-bar">
        <button type="button" :aria-label="t('back')" data-testid="me-back" @click="goBack">
          <svg viewBox="0 0 24 24" width="22" height="22" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="m15 5-7 7 7 7" /></svg></button>
        <b>{{ title }}</b>
      </header>
      <main class="pzp-body"><slot /></main>
    </div>
  </div>
</template>

<style scoped>
.pzp { min-height: 100vh; padding-bottom: 40px; }
.pzp-pc { max-width: 1240px; margin: 0 auto; padding: 20px 24px 0; display: grid; grid-template-columns: 216px minmax(0, 1fr); gap: 24px; align-items: start; }
.pzp-body { min-width: 0; display: grid; gap: 12px; align-content: start; }
.pzp-mid { max-width: 900px; margin: 0 auto; padding: 14px 20px 0; }
.pzp-bar { display: flex; align-items: center; gap: 4px; padding-bottom: 12px; }
.pzp-bar button { border: 0; background: none; width: 36px; height: 36px; margin-inline-start: -8px; border-radius: 50%; display: grid; place-items: center; cursor: pointer; color: var(--ink); }
.pzp-bar button:hover { background: var(--gold-soft); }
.pzp-bar b { font-size: 20px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
@media (max-width: 1279px) {
  .pzp-pc { grid-template-columns: 196px minmax(0, 1fr); gap: 20px; padding: 16px 20px 0; }
}
</style>
