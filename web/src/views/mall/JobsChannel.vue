<script setup lang="ts">
// The jobs channel's card in the mall (docs/SECONDHAND_JOBS_DESIGN.md §5.1):
// how many stores near are hiring and for what, and the best pay. A country
// that turned the channel off shows no card.
import { computed, ref, watch } from 'vue'
import { t } from '../../i18n'
import { catName, jobsHome, payText, type JobsHome } from '../../jobs'
import { mall } from '../../mall'

const home = ref<JobsHome | null>(null)
const key = computed(() => [mall.loc?.lat, mall.loc?.lng, mall.loc?.region?.country_code].join('|'))
watch(key, async () => {
  const l = mall.loc
  home.value = await jobsHome(l?.lat, l?.lng, l?.region?.country_code).catch(() => null)
}, { immediate: true })
const sub = computed(() => {
  const h = home.value
  if (!h || !h.stores) return t('jb.home_none')
  const cats = h.cats.slice(0, 3).map(catName).join('、')
  return t('jb.home_n', { stores: h.stores }) + (cats ? ' · ' + cats : '')
})
</script>

<template>
  <router-link v-if="home?.on" to="/jobs" class="jch" data-testid="mall-jobs-card">
    <span class="ic">💼</span>
    <span class="txt"><b>{{ t('jb.nav') }}</b><small data-testid="mall-jobs-sub">{{ sub }}</small></span>
    <span v-if="home.top" class="top">{{ t('jb.home_top', { pay: payText(home.top) }) }}</span>
  </router-link>
</template>

<style scoped>
.jch { display: flex; align-items: center; gap: 10px; padding: 10px 12px; border-radius: 12px; background: var(--paper); box-shadow: 0 3px 12px rgba(90, 40, 15, .08); color: var(--ink); text-decoration: none; }
.ic { flex: none; width: 36px; height: 36px; border-radius: 10px; background: var(--gold-soft, #f8e9c8); display: grid; place-items: center; font-size: 20px; }
.txt { flex: 1; min-width: 0; }
.txt b { display: block; font-size: 15px; }
.txt small { display: block; font-size: 12px; color: var(--muted); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.top { flex: none; font-size: 12px; font-weight: 700; color: var(--red, #9b1c1c); background: #fff1e8; border-radius: 8px; padding: 2px 8px; }
</style>
