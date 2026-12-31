<script setup lang="ts">
// Pictures sent one after another, shown as one block (docs/IM_UX_DESIGN.md
// §6.10): two side by side, three as one big and two small, four and more
// as a square of four with "+N" on the last.
import { computed } from 'vue'
import { t } from '../../i18n'

export interface GridPic { key: string; src: string; state?: string }
const props = defineProps<{ pics: GridPic[]; testid?: string }>()
const emit = defineEmits<{ open: [i: number]; retry: [i: number]; gone: [i: number] }>()
const shown = computed(() => props.pics.slice(0, 4))
const more = computed(() => props.pics.length - 4)
</script>

<template>
  <div class="ix-grid" :class="'n' + Math.min(pics.length, 4)" data-testid="image-grid" :data-count="pics.length">
    <button v-for="(p, i) in shown" :key="p.key" type="button" class="ix-cell" :class="{ failed: p.state === 'failed' }" :data-testid="testid || 'grid-image'"
      :aria-label="t('ch.kind_image')" @click="p.state === 'failed' ? emit('retry', i) : emit('open', i)">
      <img v-small.asis :src="p.src" :alt="t('ch.kind_image')" loading="lazy" @error="emit('gone', i)" />
      <span v-if="p.state === 'sending'" class="ix-spin" aria-hidden="true"></span>
      <span v-else-if="p.state === 'failed'" class="ix-bang" aria-hidden="true">!</span>
      <b v-if="i === 3 && more > 0" class="ix-moren">+{{ more }}</b>
    </button>
  </div>
</template>
