<script setup lang="ts">
// A page of a supplier's note (docs/INVOICE_SCAN_DESIGN.md §6.1): a
// thumbnail, the page whole, or one line of it cut out (top and bottom are
// fractions of the page's height, as the reading put them) so the line on
// the receipt is looked at beside what the note says.
import { computed, onMounted, ref, watch } from 'vue'
import { notePic } from '../../stockNotes'

const props = defineProps<{ base: string; id: number; top?: number; bottom?: number; full?: boolean }>()
const url = ref('')
const w = ref(0)
const h = ref(0)
// the page of the id asked last (review 5b80f72 F05a-13)
let turn = 0
async function load() {
  const mine = ++turn
  url.value = ''
  try {
    const u = await notePic(props.base, props.id)
    if (mine === turn) url.value = u
  } catch { /* gone */ }
}
onMounted(load)
watch(() => props.id, load)
function sized(e: Event) {
  const i = e.target as HTMLImageElement
  w.value = i.naturalWidth; h.value = i.naturalHeight
}
const clamp = (x: number) => Math.min(1, Math.max(0, x))
const crop = computed(() => props.top != null && props.bottom != null && props.bottom > props.top)
// the line's band, a little above and below it, at most a third of the page
const band = computed(() => {
  const t = clamp((props.top ?? 0) - 0.015)
  const b = clamp(Math.min((props.bottom ?? 0) + 0.015, t + 0.33))
  return { t, b: Math.max(b, Math.min(1, t + 0.03)) }
})
const boxStyle = computed(() => w.value && h.value ? { paddingTop: `${(band.value.b - band.value.t) * h.value / w.value * 100}%` } : { height: '56px' })
</script>

<template>
  <div v-if="crop" class="crop" :style="boxStyle" data-testid="note-crop">
    <img v-if="url" :src="url" alt="" :style="{ transform: `translateY(-${band.t * 100}%)` }" @load="sized" />
  </div>
  <img v-else-if="full" :src="url || undefined" alt="" class="full" data-testid="note-full" />
  <img v-else :src="url || undefined" alt="" class="thumb" data-testid="note-page" />
</template>

<style scoped>
.crop { position: relative; overflow: hidden; border: 1px solid #f0b27a; border-radius: 8px; background: #f6f6f6; }
.crop img { position: absolute; inset-inline-start: 0; top: 0; width: 100%; }
.thumb { width: 56px; height: 72px; object-fit: cover; border-radius: 8px; border: 1px solid var(--line); display: block; background: #f6f6f6; }
.full { width: 100%; display: block; }
</style>
