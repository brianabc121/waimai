<script setup lang="ts">
import { t } from '../../i18n'

defineProps<{ id: string; name: string }>()
</script>

<template>
  <span class="discount-tip">
    <button type="button" class="discount-info" :aria-label="t('vo.discount_info')" :aria-describedby="id" data-testid="mo-discount-info">
      <svg viewBox="0 0 16 16" width="14" height="14" fill="none" stroke="currentColor" stroke-width="1.35" aria-hidden="true">
        <circle cx="8" cy="8" r="6" /><path d="M8 7.2v3.6M8 5.25h.01" stroke-linecap="round" />
      </svg>
    </button>
    <span :id="id" class="discount-tooltip" role="tooltip">{{ name }}</span>
  </span>
</template>

<style scoped>
.discount-tip { position: relative; display: inline-flex; }
.discount-info { display: grid; place-items: center; padding: var(--discount-info-padding, 3px); border: 0; border-radius: 4px; background: transparent; color: var(--muted); }
.discount-info:focus-visible { outline: 2px solid var(--brand); }
.discount-tooltip { position: absolute; z-index: 5; inset-inline-end: 0; inset-block-end: 100%; width: max-content; max-inline-size: min(220px, 60vw);
  padding: 5px 8px; border-radius: 5px; background: var(--ink); color: #fff; font-size: 12px; font-weight: 400; visibility: hidden; }
.discount-tip:hover .discount-tooltip, .discount-tip:focus-within .discount-tooltip { visibility: visible; }
</style>
