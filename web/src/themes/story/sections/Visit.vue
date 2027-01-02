<script setup lang="ts">
// Where to find the store and when (block "visit"): its address, hours,
// phone and how it serves.
import { computed } from 'vue'
import { t, useStore, type PageSection } from '@hm/theme'

defineProps<{ section: PageSection }>()
const store = useStore()
const hours = computed(() => {
  const h = store.value.hours
  return h.open === h.close ? t('story.all_day') : `${h.open} – ${h.close}`
})
const ways = computed(() => [store.value.services.delivery ? t('sf.own_delivery') : '', store.value.services.pickup ? t('sf.self_pickup') : ''].filter(Boolean).join(' · '))
</script>

<template>
  <section id="sy-visit" class="sy-visit">
    <h2>{{ t('story.visit.title') }}</h2>
    <dl>
      <div v-if="store.address"><dt>{{ t('story.visit.address') }}</dt><dd>{{ store.address }}</dd></div>
      <div><dt>{{ t('sf.hours') }}</dt><dd>{{ hours }}</dd></div>
      <div v-if="store.phone"><dt>{{ t('phone') }}</dt><dd><a :href="'tel:' + store.phone" dir="ltr">{{ store.phone }}</a></dd></div>
      <div v-if="ways"><dt>{{ t('story.visit.ways') }}</dt><dd>{{ ways }}</dd></div>
    </dl>
  </section>
</template>

<style scoped>
.sy-visit { max-width: calc(var(--hm-page-w) + 40px); margin: 0 auto; padding: calc(36px * var(--hm-density, 1)) 20px 0; scroll-margin-top: calc(64px + var(--hm-top, 0px)); }
.sy-visit h2 { margin: 0 0 14px; font-size: clamp(24px, 5.5vw, 32px); font-weight: 600; }
.sy-visit dl { margin: 0; display: grid; gap: 12px; padding: 20px; border-radius: var(--hm-radius); background: var(--hm-surface); border: 1px solid var(--hm-line); }
.sy-visit dl div { display: grid; grid-template-columns: 7em minmax(0, 1fr); gap: 12px; }
.sy-visit dt { color: var(--hm-muted); }
.sy-visit dd { margin: 0; overflow-wrap: anywhere; }
.sy-visit a { color: var(--hm-brand); }
@media (min-width: 900px) { .sy-visit dl { grid-template-columns: 1fr 1fr; } }
</style>
