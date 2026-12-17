<script setup lang="ts">
// "订单编号 20261215 123541 482912 [复制]" on an order's details for the store,
// its staff and riders (docs/ORDER_NO_DESIGN.md §6.2): what a customer reads
// out on the phone and what the store gives the platform's support. Copy
// gives the 20 digits without spaces.
import { ref } from 'vue'
import { t } from '../i18n'
import { orderNoText } from '../orderNo'
import '../orderNoWords'

const props = defineProps<{ no?: string }>()
const copied = ref(false)
async function copy() {
  try {
    await navigator.clipboard.writeText(props.no ?? '')
    copied.value = true
    setTimeout(() => (copied.value = false), 1500)
  } catch { /* no clipboard: the number is on screen to read */ }
}
</script>

<template>
  <div v-if="no" class="onl small" data-testid="order-id-line">
    <span class="muted">{{ t('on.id') }}</span>
    <b class="onl-no" data-testid="order-id">{{ orderNoText(no) }}</b>
    <button type="button" class="btn link small onl-copy" data-testid="order-id-copy" @click.stop="copy">{{ t(copied ? 'on.copied' : 'on.copy') }}</button>
  </div>
</template>

<style scoped>
.onl { display: flex; flex-wrap: wrap; align-items: center; gap: 4px 8px; }
.onl-no { font-variant-numeric: tabular-nums; letter-spacing: .02em; user-select: all; }
.onl-copy { padding: 0 4px; min-height: 0; }
</style>
