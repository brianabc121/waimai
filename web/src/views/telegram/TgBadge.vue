<script setup lang="ts">
// The picture of someone on Telegram, or of a bot: the first letter of the
// name on a colour of its own, with the blue paper plane in the corner (HT8).
import { computed } from 'vue'

const props = withDefaults(defineProps<{ name: string; size?: number }>(), { size: 44 })
const TONES = ['#3e8f73', '#4b74b5', '#b56a3f', '#7d5ba6', '#a8763e', '#5f8a3d']
const tone = computed(() => TONES[[...props.name].reduce((n, c) => (n * 31 + c.codePointAt(0)!) >>> 0, 7) % TONES.length])
</script>

<template>
  <span class="tgav" :style="{ width: size + 'px', height: size + 'px', background: tone, fontSize: size * .42 + 'px' }" aria-hidden="true">{{ [...name.trim()][0] || '?' }}
    <i><svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.4" stroke-linecap="round" stroke-linejoin="round"><path d="M20.5 4 3.5 10.7l5 1.900M20.5 4l-2.800 15-9.200-6.400M20.5 4 8.5 12.600v6l3-3.700" /></svg></i></span>
</template>

<style>
.tgav { position: relative; flex: none; display: grid; place-items: center; border-radius: 50%; color: #fff; font-weight: 600; line-height: 1; }
.tgav i { position: absolute; inset-inline-end: -2px; bottom: -2px; width: 38%; height: 38%; min-width: 16px; min-height: 16px; border-radius: 50%; background: #2a9bd6; border: 2px solid #fff; display: grid; place-items: center; box-sizing: content-box; }
.tgav i svg { width: 64%; height: 64%; }
</style>
