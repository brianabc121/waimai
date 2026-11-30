<script setup lang="ts">
// The second-hand channel's card in the mall (docs/SECONDHAND_JOBS_DESIGN.md
// §5.1, screen 01): how many things near, how many given away, the newest
// pictures. A country that turned the channel off shows no card.
import { computed, ref, watch } from 'vue'
import { t } from '../../i18n'
import { marketHome, type MarketHome } from '../../market'
import { mall } from '../../mall'

const home = ref<MarketHome | null>(null)
const key = computed(() => [mall.loc?.lat, mall.loc?.lng, mall.loc?.region?.country_code].join('|'))
watch(key, async () => {
  const l = mall.loc
  home.value = await marketHome(l?.lat ?? undefined, l?.lng ?? undefined, l?.region?.country_code).catch(() => null)
}, { immediate: true })
</script>

<template>
  <router-link v-if="home?.on" to="/market" class="xch" data-testid="mall-market-card">
    <b><svg viewBox="0 0 24 24" width="17" height="17" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linejoin="round"><path d="M5 8h14l-1.2 11.5H6.2zM9 8V6.5a3 3 0 0 1 6 0V8" /></svg>{{ t('xz.nav') }}</b>
    <small data-testid="mall-market-sub"><template v-if="home.count">{{ t('xz.home_n', { n: home.count }) }}<br />{{ t('xz.home_free', { n: home.free }) }}</template>
      <template v-else>{{ t('xz.home_none') }}</template></small>
    <span v-if="home.covers.length" class="pics"><img v-for="(c, i) in home.covers.slice(0, 3)" :key="i" :src="c.url" alt="" loading="lazy" decoding="async" /></span>
  </router-link>
</template>

<style scoped>
.xch { position: relative; display: grid; align-content: start; gap: 4px; min-height: 92px; padding: 10px 12px; border-radius: 14px; background: linear-gradient(135deg, #fff8ea, #fcebd0); border: 1px solid #f0dcb8; color: var(--ink); text-decoration: none; overflow: hidden; }
b { display: flex; align-items: center; gap: 5px; font-size: 16px; color: #7a3412; }
small { font-size: 12px; color: #8a7462; line-height: 1.5; padding-inline-end: 64px; }
.pics { position: absolute; right: 8px; bottom: 8px; display: flex; }
.pics img { width: 30px; height: 30px; border-radius: 7px; object-fit: cover; border: 2px solid #fff; margin-inline-start: -10px; box-shadow: 0 1px 4px rgba(0, 0, 0, .12); }
</style>
