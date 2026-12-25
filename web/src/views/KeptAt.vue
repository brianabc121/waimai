<script setup lang="ts">
// "更新于 10:32 · 刷新": on a page whose figures the server keeps for a few
// minutes (docs/RECOMPUTE_DESIGN.md §6.1, internal/httpapi/kept.go), when
// they were worked out, and the button that works them out anew. The button
// alone where the page's own words say the time (untimed).
import { computed } from 'vue'
import { extend, intlTag, t } from '../i18n'

extend({
  'kp.at': ['更新于 {time}', 'Updated {time}'],
  'kp.refresh': ['刷新', 'Refresh'],
})

const props = defineProps<{ at: string; busy?: boolean; untimed?: boolean }>()
defineEmits<{ refresh: [] }>()
const time = computed(() => props.at ? new Date(props.at).toLocaleTimeString(intlTag(), { hour: '2-digit', minute: '2-digit' }) : '')
</script>

<template>
  <span v-if="at || untimed" class="kept-at" data-testid="kept-at" :data-at="at">
    <span v-if="!untimed" class="muted small">{{ t('kp.at', { time }) }}</span>
    <button type="button" class="btn small" :disabled="busy" data-testid="kept-refresh" @click="$emit('refresh')">{{ t('kp.refresh') }}</button>
  </span>
</template>

<style scoped>
.kept-at { display: inline-flex; align-items: center; gap: 8px; white-space: nowrap; }
</style>
