<script setup lang="ts">
// "Why you see this ad" (docs/MALL_ADS_DESIGN.md TG9): where the store paid
// to be (stores nearby, a search word, in-store services), how ads are
// ranked and what they are not. A sheet from the bottom on a phone, a box
// in the middle from a tablet up. StoreCard and the in-store services list.
import { computed } from 'vue'
import { t } from '../../i18n'
import '../../tgAd'

const props = defineProps<{ ad: { kind?: string; term?: string } }>()
const emit = defineEmits<{ (e: 'close'): void }>()
const lines = computed(() => {
  const k = props.ad.kind
  if (k === 'search') return [t('tg.ad.why_search', { w: props.ad.term ?? '' }), t('tg.ad.why_2_search'), t('tg.ad.why_3_search'), t('tg.ad.why_4')]
  if (k === 'services') return [t('tg.ad.why_services'), t('tg.ad.why_2_services'), t('tg.ad.why_3_services'), t('tg.ad.why_4')]
  return [t('tg.ad.why_1'), t('tg.ad.why_2'), t('tg.ad.why_3'), t('tg.ad.why_4')]
})
</script>

<template>
  <Teleport to="body">
    <div class="adwhy" role="dialog" aria-modal="true" :aria-label="t('tg.ad.why')" data-testid="mall-ad-why" @click.self="emit('close')">
      <div class="sheet">
        <h4>{{ t('tg.ad.why') }}</h4>
        <ul><li v-for="(l, i) in lines" :key="i">{{ l }}</li></ul>
        <button class="ok" data-testid="mall-ad-why-ok" @click="emit('close')">{{ t('tg.ad.ok') }}</button>
      </div>
    </div>
  </Teleport>
</template>

<style scoped>
.adwhy { position: fixed; inset: 0; z-index: 90; background: rgba(40, 20, 10, .45); display: flex; align-items: flex-end; justify-content: center; }
.adwhy .sheet { width: 100%; max-width: 520px; background: var(--paper, #fffaf3); color: var(--ink, #3b1f14); border-radius: 18px 18px 0 0; padding: 18px 20px calc(16px + env(safe-area-inset-bottom)); }
.adwhy h4 { font-size: 17px; font-weight: 800; margin: 0 0 8px; }
.adwhy ul { margin: 0; padding-inline-start: 18px; display: grid; gap: 6px; font-size: 14px; line-height: 1.55; color: #5b4636; }
.adwhy .ok { margin-top: 14px; width: 100%; height: 44px; border: 0; border-radius: 22px; background: var(--red, #9a2a1c); color: #fff; font-size: 15px; font-weight: 700; cursor: pointer; }
@media (min-width: 768px) { .adwhy { align-items: center; } .adwhy .sheet { border-radius: 16px; padding-bottom: 18px; } }
</style>
