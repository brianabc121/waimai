<script setup lang="ts">
// The back office's frame for a page of 房源 (docs/HOMES_DESIGN.md §11): the
// title, a way back and the page, where the plaza's has its channels.
import { t } from '../../../i18n'

defineProps<{ title: string; back?: string; narrow?: boolean }>()
</script>

<template>
  <div class="ox warm">
    <div class="page ox-page hm-frame" :class="{ narrow }">
      <div class="ox-head">
        <div><router-link v-if="back" :to="back" class="hm-back">‹ {{ t('fy.sm.title') }}</router-link><h1>{{ title }}</h1></div>
        <div class="ox-acts"><slot name="right" /></div>
      </div>
      <slot />
    </div>
  </div>
</template>

<style scoped>
.hm-frame { max-width: 1180px; }
.hm-frame.narrow { max-width: 760px; }
.hm-back { color: var(--muted); font-size: 13.5px; text-decoration: none; }
.ox-head h1 { margin: 2px 0 0; }
</style>
