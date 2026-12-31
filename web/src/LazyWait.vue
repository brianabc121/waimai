<script setup lang="ts">
// What stands in the place of a part of the page still on its way (lazyPart.ts).
// A dialog's is a small box in the middle that takes no presses: the page
// under it goes on working, whatever the connection does.
import { extend, t } from './i18n'

defineProps<{ as: 'sheet' | 'tab' | 'card'; failed: number }>()
extend({
  'lz.again': ['网络不好，正在重试…', 'Bad connection, trying again…'],
  'lz.reload': ['一直没下载下来，请刷新页面', 'It does not come through: please reload the page'],
})
</script>

<template>
  <div class="lz" :class="as" role="status" aria-busy="true" data-testid="lazy-wait">
    <i style="width:38%"></i><i></i><i></i><i style="width:64%"></i>
    <p v-if="failed" class="small muted">{{ t(failed > 5 ? 'lz.reload' : 'lz.again') }}</p>
  </div>
</template>

<style scoped>
.lz { display: grid; gap: 12px; padding: 18px 16px; }
.lz i { height: 16px; border-radius: 6px; background: #efe7dc; }
.lz i:first-child { height: 22px; }
.lz p { margin: 0; }
.lz.tab { min-height: 220px; align-content: start; }
.lz.card { width: 240px; max-width: 100%; padding: 12px; background: #fff; border-radius: 12px; }
.lz.card i { height: 13px; }
.lz.sheet { position: fixed; z-index: 60; inset-inline: 0; top: 30%; margin: 0 auto; width: min(340px, calc(100vw - 48px)); background: #fff;
  border-radius: 14px; box-shadow: 0 12px 40px rgba(0, 0, 0, .22); pointer-events: none; }
@media (prefers-reduced-motion: no-preference) {
  .lz i { animation: lz 1.2s ease-in-out infinite alternate; }
  @keyframes lz { to { opacity: .45; } }
}
</style>
