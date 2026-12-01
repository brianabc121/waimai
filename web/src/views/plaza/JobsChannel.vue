<script setup lang="ts">
// The jobs channel's card at the top of the plaza (it was on the mall's home
// until 2026-12-01, docs/SECONDHAND_JOBS_DESIGN.md §5.1): how many stores
// near are hiring and for what, and the best pay. Where the customer is comes
// from the mall's place, else the plaza's city's country. A country that
// turned the channel off shows no card.
import { computed, ref, watch } from 'vue'
import { t } from '../../i18n'
import { catName, jobsHome, payText, type JobsHome } from '../../jobs'
import { mall } from '../../mall'

const props = defineProps<{ country?: string }>()
const home = ref<JobsHome | null>(null)
const cc = computed(() => mall.loc?.region?.country_code || props.country || undefined)
const key = computed(() => [mall.loc?.lat, mall.loc?.lng, cc.value].join('|'))
watch(key, async () => {
  const l = mall.loc
  home.value = await jobsHome(l?.lat, l?.lng, cc.value).catch(() => null)
}, { immediate: true })
const sub = computed(() => {
  const h = home.value
  if (!h || !h.stores) return t('jb.home_none')
  const cats = h.cats.slice(0, 3).map(catName).join('、')
  return t('jb.home_n', { stores: h.stores }) + (cats ? ' · ' + cats : '')
})
</script>

<template>
  <router-link v-if="home?.on" to="/jobs" class="jch" data-testid="plaza-jobs-card">
    <b><svg viewBox="0 0 24 24" width="17" height="17" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linejoin="round"><rect x="3.5" y="7.5" width="17" height="12" rx="2" /><path d="M9 7.5V6a1.5 1.5 0 0 1 1.5-1.5h3A1.5 1.5 0 0 1 15 6v1.5M3.5 12.5h17" /></svg>{{ t('jb.nav') }}</b>
    <small data-testid="plaza-jobs-sub">{{ sub }}</small>
    <span v-if="home.top" class="top">{{ t('jb.home_top', { pay: payText(home.top) }) }}</span>
  </router-link>
</template>

<style scoped>
.jch { position: relative; display: grid; align-content: start; gap: 4px; min-height: 92px; padding: 10px 12px; border-radius: 14px; background: linear-gradient(135deg, #fff3ef, #fbdcd3); border: 1px solid #f2cfc4; color: var(--ink); text-decoration: none; overflow: hidden; }
b { display: flex; align-items: center; gap: 5px; font-size: 16px; color: #8a1f1f; }
small { font-size: 12px; color: #8a7462; line-height: 1.5; display: -webkit-box; -webkit-line-clamp: 2; -webkit-box-orient: vertical; overflow: hidden; }
.top { justify-self: end; margin-top: auto; font-size: 11px; font-weight: 700; color: #fff; background: var(--red, #9b1c1c); border-radius: 7px; padding: 2px 8px; max-width: 100%; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
</style>
