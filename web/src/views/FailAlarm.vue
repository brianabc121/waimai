<script setup lang="ts">
// The red bar of failed deliveries nobody has dealt with (docs/DELIVERY_FAIL_DESIGN.md
// §4.3, Q6, mockup 03): past the store's minutes it shows on the dispatch desk
// and the orders page and chimes, then again every 30 minutes while any is
// left; a customer asking for it again chimes too. Nothing closes by itself.
import { computed, onScopeDispose, watch } from 'vue'
import { t } from '../i18n'
import { tones } from '../tones'
import { failNow, minutesSince, overdue } from '../deliveryFail'
import { newlyLate } from '../failAlarm'
import type { Order } from '../types'

const props = defineProps<{ orders: Order[]; now: number; sound: boolean }>()
const emit = defineEmits<{ go: [o: Order] }>()

const late = computed(() => overdue(props.orders, props.now))
const oldest = computed(() => Math.max(0, ...late.value.map(o => minutesSince(failNow(o)?.failed_at, props.now))))

const AGAIN = 30 * 60000
const chime = () => { if (props.sound) tones([[880, 0, 0.3, 0.25], [660, 0.3, 0.3, 0.25], [880, 0.6, 0.45, 0.25]]) }
// the orders already chimed for, and when the bar last chimed
const rung = new Set<number>()
let last = 0
watch(late, list => {
  const fresh = newlyLate(rung, list.map(o => o.id))
  if (!list.length) { last = 0; return }
  if (fresh.length || Date.now() - last >= AGAIN) { last = Date.now(); chime() }
}, { immediate: true })
const timer = setInterval(() => { if (late.value.length && Date.now() - last >= AGAIN) { last = Date.now(); chime() } }, 60000)
onScopeDispose(() => clearInterval(timer))

// a customer who says they are in now (§4.2): the store hears it at once
const asked = new Map<number, string>()
watch(() => props.orders.map(o => [o.id, o.fulfillment_status === 'delivery_failed' ? o.redeliver_asked_at ?? '' : ''] as const), list => {
  let ring = false
  for (const [id, at] of list) {
    if (at && asked.has(id) && asked.get(id) !== at) ring = true
    asked.set(id, at)
  }
  if (ring) chime()
}, { immediate: true })
</script>

<template>
  <div v-if="late.length" class="fa banner bad row between" role="alert" data-testid="fail-alarm">
    <span>{{ t('sb.d.alarm', { n: late.length, m: oldest, nos: late.slice(0, 3).map(o => o.public_no).join('、') + (late.length > 3 ? '…' : '') }) }}</span>
    <button type="button" class="btn small" data-testid="fail-alarm-go" @click="emit('go', late[0])">{{ t('sb.d.go') }}</button>
  </div>
</template>

<style scoped>
.fa { gap: 10px; align-items: center; font-weight: 600; }
.fa .btn { flex: none; }
</style>
