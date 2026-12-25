<script setup lang="ts">
// A place on the page lit up, with a line beside it (docs/HELPER_DESIGN.md
// §8): the helper's 带我去 and the opening guide's tips
// (docs/MERCHANT_SIGNUP_DESIGN.md §7.6) both show their places with this.
// On a computer the line sits below the place (above it near the bottom,
// beside it for the side menu); on a phone it is a card at the bottom, or at
// the top when the place is down there. dim: the rest of the page is darker
// (the guide, which the owner asked for); the helper only rings the place.
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'

export interface Box { left: number; top: number; width: number; height: number }

// z: how high it sits; the guide's sits under the page's own dialogs (a
// reason to cancel asked over it), the helper's over them
const props = withDefaults(defineProps<{ box: Box | null; count?: string; text: string; dim?: boolean; label?: string; testid: string; z?: number }>(), { z: 92 })

const narrow = ref(window.innerWidth < 720)
const fit = () => { narrow.value = window.innerWidth < 720 }
onMounted(() => window.addEventListener('resize', fit))
onBeforeUnmount(() => window.removeEventListener('resize', fit))

const pad = 6
const ring = computed(() => props.box && {
  left: props.box.left - pad + 'px', top: props.box.top - pad + 'px', width: props.box.width + pad * 2 + 'px', height: props.box.height + pad * 2 + 'px' })
const at = computed(() => {
  const b = props.box
  if (!b || narrow.value) return {}
  const w = 320, below = b.top + b.height + pad + 12
  // beside the side menu, not over its other items
  if (b.left + b.width < window.innerWidth * 0.3) return { left: b.left + b.width + pad + 14 + 'px', top: Math.max(12, Math.min(b.top - 8, window.innerHeight - 170)) + 'px' }
  const left = Math.min(Math.max(12, b.left), window.innerWidth - w - 12)
  return below + 170 < window.innerHeight ? { left: left + 'px', top: below + 'px' } : { left: left + 'px', bottom: window.innerHeight - b.top + pad + 12 + 'px' }
})
const top = computed(() => !!props.box && narrow.value && props.box.top + props.box.height > window.innerHeight - 220)
</script>

<template>
  <div v-if="ring" class="hs-ring" :class="{ dim }" :style="{ ...ring, zIndex: z }" aria-hidden="true"></div>
  <div v-else-if="dim" class="hs-dim" :style="{ zIndex: z }" aria-hidden="true"></div>
  <div class="hs-tip" :class="{ sheet: narrow || !box, top }" :style="{ ...at, zIndex: z + 1 }" role="dialog" aria-live="polite" :aria-label="label" :data-testid="testid">
    <div v-if="count" class="hs-n">{{ count }}</div>
    <p>{{ text }}</p>
    <div class="hs-acts"><slot /></div>
  </div>
</template>

<style scoped>
.hs-ring { position: fixed; border: 2.5px solid #f59f00; border-radius: 10px; box-shadow: 0 0 0 4px rgba(245, 159, 0, .25); pointer-events: none; transition: all .15s; }
.hs-ring.dim { box-shadow: 0 0 0 9999px rgba(20, 12, 8, .45); }
.hs-dim { position: fixed; inset: 0; background: rgba(20, 12, 8, .35); pointer-events: none; }
.hs-tip { position: fixed; width: 320px; background: #fff; border-radius: 12px; box-shadow: 0 10px 30px rgba(0, 0, 0, .25); padding: 12px 14px 8px; }
.hs-tip.sheet { left: 12px !important; right: 12px; bottom: calc(12px + env(safe-area-inset-bottom)) !important; top: auto !important; width: auto; }
.hs-tip.sheet.top { top: calc(12px + env(safe-area-inset-top)) !important; bottom: auto !important; }
.hs-tip p { margin: 4px 0 8px; line-height: 1.6; font-size: 14.5px; color: #2f1810; }
.hs-n { font-size: 12px; color: #b45309; font-weight: 600; }
.hs-acts { display: flex; justify-content: space-between; align-items: center; gap: 8px; }
@media (prefers-reduced-motion: reduce) { .hs-ring { transition: none; } }
</style>
