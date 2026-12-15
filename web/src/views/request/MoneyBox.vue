<script setup lang="ts" generic="T extends number | null">
// A box of money: an amount in hundredths outside, what is being typed
// inside. The box is written to only when the amount is set from elsewhere:
// with :value="String(amount / 100)" every key wrote the amount back, "10.0"
// became "10" and the next key made 107 of 10.07 (review 5b80f72 F09b-17).
// With open, an empty box is null (a limit nobody set) and not 0.
import { ref, watch } from 'vue'
import { amountMinor, boxText } from '../../amountText'

const props = defineProps<{ modelValue: T; open?: boolean }>()
const emit = defineEmits<{ 'update:modelValue': [v: T] }>()
const text = ref(boxText('', props.modelValue, props.open))
watch(() => props.modelValue, v => { text.value = boxText(text.value, v, props.open) })
function typed(e: Event) {
  text.value = (e.target as HTMLInputElement).value
  const v = amountMinor(text.value)
  emit('update:modelValue', (props.open ? v : v ?? 0) as T)
}
</script>

<template>
  <input :value="text" type="number" min="0" step="0.01" inputmode="decimal" @input="typed" />
</template>
