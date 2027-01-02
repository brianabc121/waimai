<script setup lang="ts">
// How a line goes, as a picture: by air, by sea, over land, by courier; a
// box for a line that prices by volume. In a store's own lines and in the
// comparison; bare: the picture alone, for a tab.
import { computed } from 'vue'

const props = defineProps<{ mode: string; calc?: string; bare?: boolean }>()
const ICON: Record<string, string> = {
  air: 'M10.2 20.5 12 19l1.8 1.5v-1.6L12.6 17v-4.3l7.4 2.4v-1.8l-7.4-4.6V4.6c0-.9-.3-1.6-.6-1.6s-.6.7-.6 1.6v4.1L4 13.3v1.8l7.4-2.4V17l-1.2 1.9z',
  sea: 'M3 17.5c1.6 1.3 3.2 1.3 4.5 0 1.3 1.3 2.9 1.3 4.5 0 1.3 1.3 2.9 1.3 4.5 0 1.3 1.3 2.9 1.3 4.5 0M5 15l-1-4h16l-1 4M7 11V7h10v4M10 7V4.5h4V7',
  land: 'M2.5 6.5h11v9h-11zM13.5 9.5h4l3 3v3h-7M6.5 19.3a1.8 1.8 0 1 0 0-3.6 1.8 1.8 0 0 0 0 3.6zM17 19.3a1.8 1.8 0 1 0 0-3.6 1.8 1.8 0 0 0 0 3.6z',
  express: 'M3.5 7.5 12 3l8.5 4.5v9L12 21l-8.5-4.5zM3.5 7.5 12 12l8.5-4.5M12 12v9',
}
const volume = computed(() => props.calc === 'volume')
const path = computed(() => volume.value ? ICON.express : ICON[props.mode] ?? ICON.express)
const tone = computed(() => !volume.value && (props.mode === 'sea' || props.mode === 'air') ? props.mode : 'big')
</script>

<template>
  <span class="mi" :class="bare ? 'bare' : tone" aria-hidden="true">
    <svg viewBox="0 0 24 24" :width="bare ? 16 : 20" :height="bare ? 16 : 20" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round"><path :d="path" /></svg></span>
</template>

<style scoped>
.mi { width: 36px; height: 36px; border-radius: 11px; display: grid; place-items: center; flex: none; }
.mi.bare { width: 16px; height: 16px; }
.mi.air { background: #fdecea; color: var(--red); }
.mi.sea { background: #e7eef5; color: #2f5d86; }
.mi.big { background: #efe6d6; color: #7a5a2e; }
</style>
