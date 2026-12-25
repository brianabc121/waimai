<script setup lang="ts">
// A small line of the last month (HL5): no axes, the colour of the change.
import { computed } from 'vue'

const props = withDefaults(defineProps<{ values?: number[]; w?: number; h?: number; dot?: boolean }>(), { values: () => [], w: 64, h: 24, dot: true })
const pts = computed(() => {
  const v = props.values.filter(x => isFinite(x) && x > 0)
  if (v.length < 2) return []
  const lo = Math.min(...v), hi = Math.max(...v), span = hi - lo || hi * 0.001 || 1
  return v.map((x, i) => [2 + (i / (v.length - 1)) * (props.w - 4), 2 + (1 - (x - lo) / span) * (props.h - 4)] as const)
})
const d = computed(() => pts.value.map(([x, y], i) => `${i ? 'L' : 'M'}${x.toFixed(1)} ${y.toFixed(1)}`).join(''))
const last = computed(() => pts.value[pts.value.length - 1])
</script>

<template>
  <svg v-if="pts.length" class="xr-spark" :viewBox="`0 0 ${w} ${h}`" :width="w" :height="h" preserveAspectRatio="none" aria-hidden="true">
    <path :d="d" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linejoin="round" stroke-linecap="round" vector-effect="non-scaling-stroke" />
    <circle v-if="dot && last" :cx="last[0]" :cy="last[1]" r="2" fill="currentColor" />
  </svg>
</template>
