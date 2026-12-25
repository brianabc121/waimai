<script setup lang="ts">
// "TA 的动态" on a card (docs/PROFILE_MOMENTS_DESIGN.md §5.1): the last
// posts as squares, a picture, a video's still with ▶, or the start of the
// words on grey; the whole row opens the page.
import { t } from '../../i18n'
import type { MomentThumb } from '../../profile'

defineProps<{ label: string; count: number; thumbs: MomentThumb[]; testid?: string }>()
const emit = defineEmits<{ open: [] }>()
</script>

<template>
  <button type="button" class="pf-strip" :data-testid="testid ?? 'pf-strip'" @click="emit('open')">
    <span class="lb"><b>{{ label }}</b><small>{{ t('pf.n', { n: count }) }}</small></span>
    <span class="pf-thumbs">
      <span v-for="th in thumbs" :key="th.id" class="pf-th" data-testid="pf-thumb" :data-t="th.t">
        <img v-small="100" v-if="th.url" :src="th.url" alt="" loading="lazy" />
        <span v-else class="tx">{{ th.text }}</span>
        <span v-if="th.t === 'video'" class="play" aria-hidden="true"><i>▶</i></span>
      </span>
      <span v-if="!thumbs.length" class="pf-none">{{ t('pf.none_yet') }}</span>
    </span>
    <span class="go rtl-flip" aria-hidden="true">›</span>
  </button>
</template>
