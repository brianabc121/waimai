<script setup lang="ts">
// “到店服务” among the stores of the marketplace (docs/BOOKING_DESIGN.md §13):
// the nearest few under “全部”, with the way to all of them, and the ones a
// search finds. No places for ads here (TG1).
import { t } from '../../i18n'
import type { MallService } from '../../service'
import ServiceCard from './ServiceCard.vue'

defineProps<{ stores: MallService[]; total: number }>()
const emit = defineEmits<{ all: [] }>()
</script>

<template>
  <section class="peek" data-testid="mall-peek">
    <h3><span>{{ t('bk.ms.title') }}</span>
      <button v-if="total > stores.length" type="button" data-testid="mall-peek-all" @click="emit('all')">{{ t('bk.ms.all', { n: total }) }} ›</button></h3>
    <div class="cards"><ServiceCard v-for="s in stores" :key="s.slug" :store="s" /></div>
  </section>
</template>

<style scoped>
.peek { display: grid; gap: 10px; min-width: 0; }
h3 { display: flex; align-items: center; justify-content: space-between; flex-wrap: wrap; gap: 2px 12px; padding-top: 6px; font-size: 18px; font-weight: 800; color: var(--ink); }
h3 button { border: 0; background: none; padding: 6px 0; font: inherit; font-size: 14px; font-weight: 600; color: var(--red); cursor: pointer; }
.cards { display: grid; gap: 12px; grid-template-columns: minmax(0, 1fr); }
@media (min-width: 768px) { .cards { grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 18px; } }
@media (min-width: 1200px) { .cards { grid-template-columns: repeat(3, minmax(0, 1fr)); } }
</style>
