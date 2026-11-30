<script setup lang="ts">
// The round buttons in the corner of a conversation (docs/IM_UX_DESIGN.md
// §6.4): "↓" back to the latest, with how many came meanwhile; "@" to the
// next message that names me.
import { t } from '../../i18n'

defineProps<{ show: boolean; count?: number; at?: number }>()
const emit = defineEmits<{ down: []; at: [] }>()
</script>

<template>
  <div class="ix-jump">
    <button v-if="at" type="button" class="ix-jbtn at" :aria-label="t('ix.to_at')" :title="t('ix.to_at')" data-testid="jump-at" @click="emit('at')">@<i>{{ at > 99 ? '99+' : at }}</i></button>
    <button v-if="show" type="button" class="ix-jbtn" :aria-label="t('ix.to_bottom')" :title="t('ix.to_bottom')" data-testid="jump-down" @click="emit('down')">
      <svg viewBox="0 0 24 24" width="22" height="22" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="m6 9.5 6 6 6-6" /></svg>
      <i v-if="count" data-testid="jump-count">{{ count > 99 ? '99+' : count }}</i>
    </button>
  </div>
</template>
