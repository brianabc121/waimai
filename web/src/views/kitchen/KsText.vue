<script setup lang="ts">
// A note as the kitchen reads it: a sentence about an allergy white on red
// with ⚠ (docs/KITCHEN_SCREEN_DESIGN.md KS8, Q7), the rest as it is.
import { computed } from 'vue'
import { allergyParts } from '../../kitchenScreen'

const props = defineProps<{ text: string }>()
const parts = computed(() => allergyParts(props.text))
</script>

<template>
  <template v-if="parts"><span v-for="(p, i) in parts" :key="i" :class="{ 'ks-alg': p.allergy }" :data-testid="p.allergy ? 'ks-allergy' : undefined">{{ p.allergy ? '⚠ ' : '' }}{{ p.text }}</span></template>
  <template v-else>{{ text }}</template>
</template>

<style scoped>
.ks-alg { display: inline; background: #d92d20; color: #fff; border-radius: 4px; padding: .05em .35em; font-weight: 800; box-decoration-break: clone; -webkit-box-decoration-break: clone; }
</style>
