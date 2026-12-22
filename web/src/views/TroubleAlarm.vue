<script setup lang="ts">
// The red bar of riders whose vehicle broke down and nobody arranged anyone
// yet (docs/RIDER_SWAP_DESIGN.md §4.2, mockup 02): on the dispatch desk and
// the orders page. It chimes when one is told, then again every few minutes
// (the store's, 3–30, default 5) while it is not arranged.
import { onScopeDispose, watch } from 'vue'
import { t } from '../i18n'
import { tones } from '../tones'
import { kindText, minsSince, type TroubleItem } from '../riderSwap'

const props = defineProps<{ items: TroubleItem[]; now: number; sound: boolean; remind?: number }>()
const emit = defineEmits<{ go: [x: TroubleItem] }>()

const chime = () => { if (props.sound) tones([[740, 0, 0.25, 0.25], [554, 0.25, 0.25, 0.25], [740, 0.5, 0.25, 0.25], [554, 0.75, 0.4, 0.25]]) }
// when each breakdown last chimed
const rung = new Map<number, number>()
function check() {
  const every = (props.remind || 5) * 60000, n = Date.now()
  let ring = false
  for (const x of props.items) {
    const last = rung.get(x.id)
    if (last == null || n - last >= every) { rung.set(x.id, n); ring = true }
  }
  if (ring) chime()
}
watch(() => props.items.map(x => x.id).join(','), check, { immediate: true })
const timer = setInterval(check, 30000)
onScopeDispose(() => clearInterval(timer))
</script>

<template>
  <div v-for="x in items" :key="x.id" class="ta banner bad row between" role="alert" data-testid="trouble-alarm" :data-rider="x.name">
    <span>🛵 {{ t('jj.d.alarm', { name: x.name, kind: kindText(x.kind), m: minsSince(x.at, now), n: x.n }) }}<template v-if="x.place"> · {{ x.place }}</template></span>
    <button type="button" class="btn small" data-testid="trouble-alarm-go" @click="emit('go', x)">{{ t('jj.d.go') }}</button>
  </div>
</template>

<style scoped>
.ta { gap: 10px; align-items: center; font-weight: 600; }
.ta .btn { flex: none; }
</style>
