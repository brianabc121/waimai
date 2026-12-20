<script setup lang="ts">
// "Skip to the goods" (必用): the first thing a keyboard reaches, seen only then.
// to: the id of the element the goods start at.
import { t } from '../../../i18n'
defineProps<{ to: string }>()
</script>

<template>
  <a class="hm-skip" :href="'#' + to">{{ t('hm.skip') }}</a>
</template>

<style scoped>
.hm-skip { position: absolute; inset-inline-start: 8px; top: -60px; z-index: 100; padding: 8px 14px; border-radius: 8px; background: var(--hm-surface, #fff); color: var(--hm-ink, #222); box-shadow: 0 2px 10px rgba(0, 0, 0, .2); }
.hm-skip:focus { top: 8px; }
</style>
