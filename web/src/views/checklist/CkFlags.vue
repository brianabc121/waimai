<script setup lang="ts">
// What looks wrong about an item done (docs/CHECKLIST_DESIGN.md §10), for
// managers: never stopped, only shown. "Sent later" is not suspicious and
// wears grey.
import { computed } from 'vue'
import { t } from '../../i18n'
import type { CkFlag } from '../../checklist'

const props = defineProps<{ flags?: CkFlag[] | null; offline?: boolean }>()
const shown = computed(() => {
  const fs = [...(props.flags ?? [])]
  if (props.offline && !fs.includes('offline')) fs.push('offline')
  return fs
})
</script>

<template>
  <span v-if="shown.length" class="ckflags" data-testid="ck-flags">
    <span v-for="f in shown" :key="f" class="ckflag" :class="{ info: f === 'offline' }" :data-flag="f">{{ t('dk.flag.' + f) }}</span>
  </span>
</template>

<style scoped>
.ckflags { display: inline-flex; flex-wrap: wrap; gap: 4px; vertical-align: middle; }
.ckflag { display: inline-flex; align-items: center; gap: 3px; font-size: 11.5px; font-weight: 700; padding: 1px 7px; border-radius: 999px;
  background: #fdf0d5; color: #a15c07; white-space: nowrap; }
.ckflag::before { content: '⚑'; font-size: 10px; }
.ckflag.info { background: #efe9e1; color: #6f5a4b; }
.ckflag.info::before { content: '⇡'; }
</style>
