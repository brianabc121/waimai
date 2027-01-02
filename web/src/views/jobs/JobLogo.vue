<script setup lang="ts">
// Who hires, as a small picture: a store's own, else the first letter on its
// colour; a person a circle with the first letter of what they go by.
import { computed } from 'vue'
import { brandName, type JobStore } from '../../jobs'

const props = defineProps<{ store: JobStore; size: number }>()
const letter = computed(() => [...brandName(props.store.brand)][0] ?? '')
const box = computed(() => ({ width: props.size + 'px', height: props.size + 'px', fontSize: Math.round(props.size * .5) + 'px',
  background: props.store.person ? '#5f7fb8' : props.store.hire_only ? '#b98a1e' : props.store.brand.color || '#9b1c1c' }))
</script>

<template>
  <img v-if="!store.person && store.brand.logo" v-small="size * 2" class="jlogo" :src="store.brand.logo" alt="" loading="lazy" :style="{ width: size + 'px', height: size + 'px' }" />
  <span v-else class="jlogo" :class="{ round: store.person }" :style="box" aria-hidden="true">{{ letter }}</span>
</template>

<style scoped>
.jlogo { flex: none; display: grid; place-items: center; border-radius: 26%; object-fit: cover; color: #fff; font-weight: 700; line-height: 1; }
.jlogo.round { border-radius: 50%; }
</style>
