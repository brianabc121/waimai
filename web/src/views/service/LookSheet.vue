<script setup lang="ts">
// The sheet a service or a person opens in on a service store's page: from
// the foot of a phone, a window in the middle of a computer. The page behind
// stays still; Escape, the mask and ✕ close it, and the focus goes back.
import { onBeforeUnmount, onMounted, ref } from 'vue'
import { holdPage } from '../../holdPage'
import { t } from '../../i18n'

defineProps<{ name: string; over?: boolean }>()
const emit = defineEmits<{ close: [] }>()
const box = ref<HTMLElement | null>(null)
let letGo: (() => void) | null = null, was: Element | null = null
const key = (e: KeyboardEvent) => { if (e.key === 'Escape') emit('close') }
onMounted(() => {
  was = document.activeElement
  letGo = holdPage()
  addEventListener('keydown', key)
  box.value?.focus({ preventScroll: true })
})
onBeforeUnmount(() => {
  removeEventListener('keydown', key)
  letGo?.()
  ;(was as HTMLElement | null)?.focus?.({ preventScroll: true })
})
</script>

<template>
  <div class="sheet-mask" @click.self="emit('close')">
    <div ref="box" class="sheet lk" role="dialog" aria-modal="true" :aria-label="name" tabindex="-1">
      <button type="button" class="x" :class="{ over }" :aria-label="t('close')" data-testid="look-close" @click="emit('close')">
        <svg viewBox="0 0 24 24" width="17" height="17" fill="none" stroke="currentColor" stroke-width="2.4" stroke-linecap="round" aria-hidden="true"><path d="M6 6l12 12M18 6 6 18" /></svg></button>
      <div class="scroll"><slot /></div>
      <div class="foot"><slot name="foot" /></div>
    </div>
  </div>
</template>

<style scoped>
.lk { position: relative; background: var(--paper, #fff); color: var(--ink); outline: none; overflow: hidden; max-height: 86vh; max-height: 86dvh; }
.scroll { overflow-y: auto; flex: 1; min-height: 0; overscroll-behavior: contain; }
.x { position: absolute; top: 12px; inset-inline-end: 12px; z-index: 2; width: 32px; height: 32px; border: 0; border-radius: 50%; background: #efe2cd; color: var(--ink); display: grid; place-items: center; cursor: pointer; }
.x.over { background: rgba(40, 30, 24, .55); color: #fff; }
.foot { padding: 10px 16px calc(10px + env(safe-area-inset-bottom)); border-top: 1px solid #efe3d1; display: flex; align-items: center; gap: 10px; }
@media (min-width: 768px) { .foot { padding-bottom: 10px; } }
</style>
