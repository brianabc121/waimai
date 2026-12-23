<script setup lang="ts">
// Five stars: so many of them lit (value), or five to pick one of (pick).
import './review.css'

defineProps<{ value: number; size?: number; gap?: number; pick?: boolean; label?: string }>()
const emit = defineEmits<{ pick: [n: number] }>()
const STAR = 'M12 3.4l2.7 5.4 6 .9-4.3 4.2 1 6-5.4-2.8-5.4 2.8 1-6-4.3-4.2 6-.9z'
</script>

<template>
  <span v-if="pick" class="rv-stars starpick" role="radiogroup" :aria-label="label" :style="{ '--z': (size ?? 26) + 'px', '--g': (gap ?? 8) + 'px' }">
    <button v-for="n in 5" :key="n" type="button" role="radio" :aria-checked="n === value" :aria-label="`${n}`" :class="{ on: n <= value }" @click="emit('pick', n)">
      <svg viewBox="0 0 24 24" aria-hidden="true"><path :d="STAR" /></svg></button>
  </span>
  <span v-else class="rv-stars" role="img" :aria-label="label ?? `${value} / 5`" :data-stars="value" :style="{ '--z': (size ?? 14) + 'px', '--g': (gap ?? 2) + 'px' }">
    <svg v-for="n in 5" :key="n" viewBox="0 0 24 24" aria-hidden="true" :class="{ on: n <= Math.round(value) }"><path :d="STAR" /></svg>
  </span>
</template>
