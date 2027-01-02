<script setup lang="ts">
// “到店服务” among the stores of the marketplace (docs/BOOKING_DESIGN.md §13):
// the nearest few under “全部”, or the nearest few a search finds, with the
// way to all of them on their own page (/services). No places for ads here (TG1).
import { t } from '../../i18n'
import ServiceCard from './ServiceCard.vue'
import type { MallService } from './serviceList'
import '../service/homeStrings'
import '../signup/signupStrings'

defineProps<{ stores: MallService[]; total: number; q?: string }>()
</script>

<template>
  <section class="peek" data-testid="mall-peek">
    <h3><span>{{ t('bk.ms.title') }}</span>
      <router-link v-if="total > stores.length" :to="{ path: '/services', query: q ? { q } : {} }" data-testid="mall-peek-all">{{ t('bk.ms.all', { n: total }) }} ›</router-link></h3>
    <div class="cards"><ServiceCard v-for="s in stores" :key="s.slug" :store="s" :q="q" /></div>
  </section>
</template>

<style scoped>
.peek { display: grid; gap: 10px; min-width: 0; }
h3 { display: flex; align-items: center; justify-content: space-between; flex-wrap: wrap; gap: 2px 12px; padding-top: 6px; font-size: 18px; font-weight: 800; color: var(--ink); }
h3 a { padding: 6px 0; font-size: 14px; font-weight: 600; color: var(--red); text-decoration: none; }
.cards { display: grid; gap: 12px; grid-template-columns: minmax(0, 1fr); align-items: start; }
@media (min-width: 768px) { .cards { grid-template-columns: repeat(auto-fill, minmax(min(100%, 380px), 1fr)); gap: 16px; } }
</style>
