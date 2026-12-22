<script setup lang="ts">
// ✓ or ✓✓ before the last line of a list's row, when the last message is
// one's own (docs/READ_RECEIPT_DESIGN.md §5.1): the store's and the
// platform's lists, as the customer's inbox already had.
import { t } from '../../i18n'
import '../../im/receipt'
import './im.css'
defineProps<{ tick: 'read' | 'sent' | '' }>()
</script>

<template>
  <span v-if="tick" class="ix-rt" :class="tick" :title="t(tick === 'read' ? 'rcp.read' : 'rcp.unread')" data-testid="row-tick" :data-tick="tick">
    <svg v-if="tick === 'read'" viewBox="0 0 24 24" width="15" height="15" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round"><path d="M1.5 12.5l5 5L17 7M10 16l1.5 1.5L22 7" /></svg>
    <svg v-else viewBox="0 0 24 24" width="14" height="14" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round"><path d="M5 12.5l5 5L20 7" /></svg>
  </span>
</template>
