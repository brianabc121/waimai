<script setup lang="ts" generic="T extends number | null">
// A box of money: an amount in hundredths outside, what is being typed
// inside. The box is written to only when the amount is set from elsewhere:
// with :value="String(amount / 100)" every key wrote the amount back, "10.0"
// became "10" and the next key made 107 of 10.07 (review 5b80f72 F09b-17).
// With open, an empty box is null (a limit nobody set) and not 0.
import { ref, watch } from 'vue'
import { amountMinor, boxKeeps, boxText } from '../../amountText'

const props = defineProps<{ modelValue: T; open?: boolean }>()
const emit = defineEmits<{ 'update:modelValue': [v: T]; bad: [on: boolean] }>()
const text = ref(boxText('', props.modelValue, props.open))
// what the browser's number box cannot read at all ("1e", "-"): it shows it
// and says nothing, so the box is marked until it reads as an amount, also
// once it is left: "5000e" went out as "no limit" with nothing red any more
// (review d70f746 F06…F09b-21). Where empty means something (open), the page
// hears of it and saves nothing.
const bad = ref(false)
watch(bad, v => emit('bad', v))
watch(() => props.modelValue, v => { text.value = boxText(text.value, v, props.open); if (text.value !== '') bad.value = false })
function typed(e: Event) {
  const el = e.target as HTMLInputElement
  // a number that is no amount ("1e3", "-5") is not kept: the box shows what it holds (F01-15)
  if (!boxKeeps(el.value)) { el.value = text.value; bad.value = false; return }
  bad.value = !!el.validity?.badInput
  text.value = el.value
  const v = amountMinor(text.value)
  emit('update:modelValue', (props.open ? v : v ?? 0) as T)
}
</script>

<template>
  <input :value="text" type="number" min="0" step="0.01" inputmode="decimal" :class="{ 'mb-bad': bad }" :aria-invalid="bad || undefined"
    @input="typed" />
</template>

<style scoped>
.mb-bad { border-color: #c0392b; outline: 1px solid #c0392b; }
</style>
