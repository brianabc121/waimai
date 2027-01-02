<script setup lang="ts">
// "⋯" of a job: share (where it has no button of its own), to a group, report.
import { ref } from 'vue'
import '../../sendGroupStrings'
import { t } from '../../i18n'
import { usePop } from '../plaza/pop'

defineProps<{ share?: boolean; group?: boolean }>()
const emit = defineEmits<{ share: []; group: []; report: [] }>()
const root = ref<HTMLElement | null>(null), open = usePop(root)
</script>

<template>
  <div ref="root" class="more">
    <button type="button" class="dots" :aria-label="t('jb.more_act')" :aria-expanded="open" aria-haspopup="menu" data-testid="job-more" @click="open = !open"><svg viewBox="0 0 24 24" width="20" height="20" fill="currentColor" aria-hidden="true"><circle cx="5" cy="12" r="1.9" /><circle cx="12" cy="12" r="1.9" /><circle cx="19" cy="12" r="1.9" /></svg></button>
    <div v-if="open" class="menu" role="menu">
      <button v-if="share" type="button" role="menuitem" data-testid="job-share" @click="open = false; emit('share')">{{ t('jb.share') }}</button>
      <button v-if="group" type="button" role="menuitem" data-testid="job-send-group" @click="open = false; emit('group')">{{ t('ug.send.short') }}</button>
      <button type="button" role="menuitem" data-testid="job-report" @click="open = false; emit('report')">{{ t('jb.report') }}</button>
    </div>
  </div>
</template>

<style scoped>
.more { position: relative; flex: none; }
.dots { display: grid; place-items: center; width: 36px; height: 30px; min-height: 0; margin-inline-end: -6px; padding: 0; border: 0; background: none; color: #6f5a4b; cursor: pointer; }
.menu { position: absolute; top: calc(100% + 6px); inset-inline-end: 0; z-index: 20; display: grid; min-width: 132px; padding: 6px; border-radius: 12px; background: #fff; box-shadow: 0 12px 36px rgba(60, 30, 10, .22), 0 0 0 1px rgba(90, 40, 15, .06); }
.menu button { min-height: 38px; padding: 7px 12px; border: 0; border-radius: 8px; background: none; color: var(--ink); font: inherit; font-size: 14.5px; text-align: start; white-space: nowrap; cursor: pointer; }
.menu button:hover { background: rgba(251, 231, 179, .45); }
@media (min-width: 768px) { .dots { width: 44px; height: 44px; margin: 0; border: 1.5px solid #e3cfb3; border-radius: 50%; background: var(--paper); } }
</style>
