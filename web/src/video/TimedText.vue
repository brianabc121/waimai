<script setup lang="ts">
// A text with the times of the post's video in it to press ("08:20"): the
// player goes there (docs/PLAZA_VIDEO_DESIGN.md §9).
import { computed } from 'vue'
import { t } from '../i18n'
import { timesIn } from './watch'
import './strings'

// secs: how long the video is; 0 where there is none to go to
const props = defineProps<{ text: string; secs: number }>()
const emit = defineEmits<{ jump: [at: number] }>()
const parts = computed(() => timesIn(props.text, props.secs))
</script>

<template><template v-for="(x, i) in parts" :key="i"><template v-if="typeof x === 'string'">{{ x }}</template><button v-else type="button" class="tt" :aria-label="t('vdo.jump', { at: x.s })" data-testid="time-jump" :data-at="x.at" @click.stop="emit('jump', x.at)">{{ x.s }}</button></template></template>

<style scoped>
.tt { border: 0; background: none; padding: 0; font: inherit; font-weight: 700; color: var(--red, #9b1c1c); cursor: pointer; font-variant-numeric: tabular-nums; }
.tt:hover { text-decoration: underline; }
</style>
