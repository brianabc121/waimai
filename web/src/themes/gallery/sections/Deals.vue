<script setup lang="ts">
// The store's offers as round tags (tapping one opens them all) and the
// coupons to take (block "deals"; coupons: show them).
import { computed } from 'vue'
import { showDeals, useDeals, HmCoupons, type PageSection } from '@hm/theme'

const props = defineProps<{ section: PageSection }>()
const deals = useDeals()
const coupons = computed(() => props.section.settings.coupons !== false)
</script>

<template>
  <section class="gl-deals">
    <div v-if="deals.all.length" class="gl-pills">
      <button v-for="d in deals.all" :key="d.id" type="button" class="gl-pill" :class="{ later: !d.liveNow }" @click="showDeals()">{{ d.label }}</button>
    </div>
    <HmCoupons v-if="coupons" class="gl-coupons" />
  </section>
</template>

<style scoped>
.gl-deals { max-width: calc(var(--hm-page-w) + 32px); margin: 4px auto 0; padding: 0 16px; display: flex; flex-direction: column; gap: 10px; }
.gl-pills { display: flex; flex-wrap: wrap; justify-content: center; gap: 8px; }
.gl-pill { min-height: 32px; padding: 0 12px; border-radius: 999px; border: 0; background: var(--hm-surface); color: var(--hm-accent); box-shadow: inset 0 0 0 1px var(--hm-line); font: inherit; font-size: 13px; font-weight: 600; cursor: pointer; }
.gl-pill.later { color: var(--hm-muted); font-weight: 400; }
</style>
