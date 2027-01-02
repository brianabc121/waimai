<script setup lang="ts">
// "‹ 上一条" and "下一条 ›" over the page of a post or a listing opened from a
// list (docs/POST_PAGE_DESIGN.md §3). At an end of the list the one way is
// greyed rather than gone, so that the other stays under the pointer. back:
// on a computer, where the page has no bar with the way back, "返回" before them;
// by itself on a page with no list to go along (PlazaPage.vue, backed).
import { t } from '../../i18n'

defineProps<{ near: { prev: boolean; next: boolean }; tid: 'post' | 'listing' | 'page'; back?: boolean }>()
const emit = defineEmits<{ step: [by: -1 | 1]; back: [] }>()
</script>

<template>
  <div class="pn" :class="{ row: back }">
    <button v-if="back" type="button" class="pn-b back" :data-testid="`${tid}-back`" @click="emit('back')">
      <svg viewBox="0 0 24 24" width="17" height="17" aria-hidden="true"><path d="m15 5-7 7 7 7" /></svg>{{ t('back') }}</button>
    <span v-if="near.prev || near.next" class="ps">
      <button type="button" class="pn-b" :disabled="!near.prev" :data-testid="`${tid}-prev`" @click="emit('step', -1)">
        <svg viewBox="0 0 24 24" width="17" height="17" aria-hidden="true"><path d="m15 5-7 7 7 7" /></svg>{{ t('pz.ov_prev') }}</button>
      <button type="button" class="pn-b next" :disabled="!near.next" :data-testid="`${tid}-next`" @click="emit('step', 1)">
        {{ t('pz.ov_next') }}<svg viewBox="0 0 24 24" width="17" height="17" aria-hidden="true"><path d="m9 5 7 7-7 7" /></svg></button>
    </span>
  </div>
</template>

<style scoped>
.pn.row { display: flex; align-items: center; justify-content: space-between; min-height: 36px; }
.ps { display: inline-flex; gap: 10px; }
.pn-b { display: inline-flex; align-items: center; gap: 5px; height: 36px; padding-block: 0; padding-inline: 12px 16px; border: 1px solid #ecdcc4; border-radius: 999px; background: var(--paper); color: #6b5444; font: inherit; font-size: 14px; white-space: nowrap; cursor: pointer; }
.pn-b.next { padding-inline: 16px 12px; }
.pn-b.back { color: var(--red); font-weight: 600; }
.pn-b:hover:not(:disabled) { border-color: var(--red); color: var(--red); }
.pn-b:disabled { opacity: .45; cursor: default; }
.pn-b svg { fill: none; stroke: currentColor; stroke-width: 2; stroke-linecap: round; stroke-linejoin: round; }
[dir=rtl] .pn-b svg { transform: scaleX(-1); }
</style>
