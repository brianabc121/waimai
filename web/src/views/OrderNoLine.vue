<script setup lang="ts">
// "订单编号 20261215 123541 482912 [复制]" on an order's details for the store,
// its staff and riders (docs/ORDER_NO_DESIGN.md §6.2): what a customer reads
// out on the phone and what the store gives the platform's support. Copy
// gives the 20 digits without spaces. icon: the copy button is a small icon
// (the store's order details, where the number sits on the line under the title).
import { ref } from 'vue'
import MxIcon from './MxIcon.vue'
import { t } from '../i18n'
import { orderNoText } from '../orderNo'
import '../orderNoWords'

const props = defineProps<{ no?: string; icon?: boolean }>()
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
    <button v-if="icon" type="button" class="btn link small onl-copy onl-icon" :title="t('on.copy')" :aria-label="t('on.copy')" data-testid="order-id-copy" @click.stop="copy">
      <span v-if="copied">{{ t('on.copied') }}</span><MxIcon v-else name="copy" :size="14" /></button>
    <button v-else type="button" class="btn link small onl-copy" data-testid="order-id-copy" @click.stop="copy">{{ t(copied ? 'on.copied' : 'on.copy') }}</button>
  </div>
</template>

<style scoped>
.onl { display: flex; flex-wrap: wrap; align-items: center; gap: 4px 8px; }
.onl-no { font-variant-numeric: tabular-nums; letter-spacing: .02em; user-select: all; }
.onl-copy { padding: 0 4px; min-height: 0; }
.onl-icon { color: inherit; opacity: .75; }
.onl-icon:hover { opacity: 1; }
</style>
