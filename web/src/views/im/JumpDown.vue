<script setup lang="ts">
// The round buttons in the corner of a conversation (docs/IM_UX_DESIGN.md
// §6.4): "↓" back to the latest, with how many came meanwhile; "@" to the
// next message that names me; "❤" to the next of my messages with a
// reaction I have not seen (docs/READ_RECEIPT_DESIGN.md §9), counted in grey:
// not unread.
import { t } from '../../i18n'
import '../../im/receipt' // rcp.to_reacts

defineProps<{ show: boolean; count?: number; at?: number; reacts?: number }>()
const emit = defineEmits<{ down: []; at: []; react: [] }>()
</script>

<template>
  <div class="ix-jump">
    <button v-if="reacts" type="button" class="ix-jbtn rx" :aria-label="t('rcp.to_reacts')" :title="t('rcp.to_reacts')" data-testid="jump-reacts" :data-n="reacts" @click="emit('react')">❤<i>{{ reacts > 99 ? '99+' : reacts }}</i></button>
    <button v-if="at" type="button" class="ix-jbtn at" :aria-label="t('ix.to_at')" :title="t('ix.to_at')" data-testid="jump-at" @click="emit('at')">@<i>{{ at > 99 ? '99+' : at }}</i></button>
    <button v-if="show" type="button" class="ix-jbtn" :aria-label="t('ix.to_bottom')" :title="t('ix.to_bottom')" data-testid="jump-down" @click="emit('down')">
      <svg viewBox="0 0 24 24" width="22" height="22" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="m6 9.5 6 6 6-6" /></svg>
      <i v-if="count" data-testid="jump-count">{{ count > 99 ? '99+' : count }}</i>
    </button>
  </div>
</template>
