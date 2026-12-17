<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { money, moneyShape } from '../../moneyFmt'

const props = defineProps<{ value: number; currency: string }>()
const increasing = ref(false)
watch(() => props.value, (value, previous) => { increasing.value = value > previous })
const amount = computed(() => {
  const currency = props.currency || 'PHP'
  const prefixLength = moneyShape(currency).symbol.length + (props.value < 0 ? 1 : 0)
  const formatted = money(props.value, currency)
  return { prefix: formatted.slice(0, prefixLength), digits: formatted.slice(prefixLength) }
})
</script>

<template>
  <span>{{ amount.prefix }}<Transition name="option-text" :appear="value > 0" appear-active-class="option-text-enter-active option-text-grow">
    <span :key="amount.digits" class="amount-number" :class="{ 'option-text-grow': increasing }">{{ amount.digits }}</span>
  </Transition></span>
</template>
