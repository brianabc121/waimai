<script setup lang="ts">
// The card a picture opens (docs/PROFILE_MOMENTS_DESIGN.md §5): from the
// bottom on a phone, in the middle on a wide screen; the mask, × and Esc
// close it. It sits over the conversation, which stays as it was. inline: a
// page of its own, beside the contacts on a computer (im/ContactPage.vue):
// nothing under it, and nothing to close.
import { onBeforeUnmount, onMounted } from 'vue'
import { t } from '../../i18n'
import './profile.css'

const props = defineProps<{ testid?: string; label?: string; inline?: boolean }>()
const emit = defineEmits<{ close: [] }>()
// this Esc is the card's: the chat window under it stays (review d70f746 F10a-6)
function key(e: KeyboardEvent) { if (e.key === 'Escape' && !props.inline) { e.preventDefault(); emit('close') } }
onMounted(() => window.addEventListener('keydown', key))
onBeforeUnmount(() => window.removeEventListener('keydown', key))
</script>

<template>
  <Teleport to="body" :disabled="inline">
    <div :class="inline ? 'pf-page' : 'pf-mask'" @click.self="!inline && emit('close')">
      <div class="pf-sheet warm" :role="inline ? 'region' : 'dialog'" :aria-modal="inline ? undefined : true" :aria-label="label" :data-testid="testid">
        <span class="pf-grip" aria-hidden="true"></span>
        <button v-if="!inline" type="button" class="pf-x" :aria-label="t('close')" :title="t('close')" data-testid="pf-close" @click="emit('close')">
          <svg viewBox="0 0 24 24" width="20" height="20" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"><path d="M6 6l12 12M18 6 6 18" /></svg></button>
        <slot />
      </div>
    </div>
  </Teleport>
</template>
