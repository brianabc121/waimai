<script setup lang="ts">
// The 3 boxes of 出发前核对订单号 (docs/HANDOFF_CHECK_DESIGN.md §5.2): the last
// 3 digits of the order number, printed big on the bag's ticket. One field
// under three boxes, the phone's number pad; digits of any script are read
// as 0–9. A full box is handed on at once (done) and emptied by the page.
import { ref } from 'vue'
import { typedDigits } from '../handoffCheck'

defineProps<{ state?: '' | 'ok' | 'bad'; disabled?: boolean; label?: string }>()
// typed: what the boxes hold after each key, for a page that keeps them
const emit = defineEmits<{ done: [digits: string]; typed: [digits: string] }>()
const v = ref('')
const el = ref<HTMLInputElement | null>(null)
function input(e: Event) {
  const box = e.target as HTMLInputElement
  const d = typedDigits(box.value)
  v.value = d
  box.value = d
  emit('typed', d)
  if (d.length === 3) emit('done', d)
}
function clear() { v.value = ''; if (el.value) el.value.value = '' }
// wrong digits stay to be seen; the next key starts over
function again() { if (el.value) el.value.value = '' }
defineExpose({ clear, again, focus: () => el.value?.focus() })
</script>

<template>
  <label class="hcd" :class="[state, { off: disabled }]">
    <input ref="el" class="hcd-in" type="text" inputmode="numeric" autocomplete="off" enterkeyhint="done" :aria-label="label"
      :disabled="disabled" data-testid="hc-input" @input="input" />
    <span v-for="i in 3" :key="i" class="hcd-b" :class="{ cur: !disabled && v.length === i - 1 }" aria-hidden="true">{{ v[i - 1] ?? '' }}</span>
  </label>
</template>

<style scoped>
.hcd { position: relative; display: inline-flex; gap: 8px; cursor: text; }
.hcd-in { position: absolute; inset: 0; width: 100%; height: 100%; opacity: 0; font-size: 16px; border: 0; padding: 0; caret-color: transparent; }
.hcd-b { width: 52px; height: 60px; border: 2px solid #d6c8b4; border-radius: 10px; background: #fff; display: grid; place-items: center;
  font-size: 30px; font-weight: 800; font-variant-numeric: tabular-nums; color: #2b2118; }
.hcd-b.cur { border-color: var(--brand, #a02c20); box-shadow: 0 0 0 3px rgba(160, 44, 32, .12); }
.hcd.ok .hcd-b { border-color: var(--ok, #15803d); background: #f0fdf4; color: var(--ok, #15803d); }
.hcd.bad .hcd-b { border-color: var(--bad, #c0392b); background: #fef2f2; }
.hcd.off { opacity: .55; cursor: default; }
</style>
