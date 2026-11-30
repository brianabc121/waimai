<script setup lang="ts">
// A quoted message (docs/IM_UX_DESIGN.md §6.7): over the words of the message
// that quotes it, where a tap goes to it; or over the box while writing
// (bar), with × to stop quoting.
import { t } from '../../i18n'
import '../../im/msgs'

defineProps<{ name: string; text: string; bar?: boolean; mine?: boolean }>()
const emit = defineEmits<{ go: []; close: [] }>()
</script>

<template>
  <div v-if="bar" class="ix-qbar" data-testid="quote-bar">
    <div class="ix-q"><b>{{ t('ix.reply_to', { name }) }}</b><span>{{ text }}</span></div>
    <button type="button" class="x" :aria-label="t('close')" data-testid="quote-x" @click="emit('close')">×</button>
  </div>
  <button v-else type="button" class="ix-q in" :class="{ me: mine }" data-testid="msg-quote" @click.stop="emit('go')"><b>{{ name }}</b><span>{{ text }}</span></button>
</template>
