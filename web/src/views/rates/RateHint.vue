<script setup lang="ts">
// One line under the forwarder's own "人民币汇率" box (HL44, Q11): today's
// reference rate, for reference only. It never fills or changes the box:
// declared values and insurance keep the store's own number.
import { ref, watch } from 'vue'
import { t } from '../../i18n'
import '../../ratesTexts'
import { ccyName, loadHistory, shortDay, sig } from '../../rates'

const props = defineProps<{ quote: string }>()
const line = ref('')
watch(() => props.quote, async q => {
  line.value = ''
  if (!/^[A-Z]{3}$/.test(q) || q === 'CNY') return
  try {
    const h = await loadHistory('CNY', q, '1w')
    if (h.row && !h.no_data && props.quote === q) line.value = t('xr.hint', { v: sig(h.row.v, 4), name: ccyName(q), day: shortDay(h.row.day) })
  } catch { /* no line */ }
}, { immediate: true })
</script>

<template>
  <small v-if="line" class="muted" data-testid="rate-hint">{{ line }} · <a href="/rates" target="_blank" rel="noopener">{{ t('xr.title') }} ›</a></small>
</template>
