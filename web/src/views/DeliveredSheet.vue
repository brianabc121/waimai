<script setup lang="ts">
// 今天已送达 (docs/DISPATCH_DESIGN.md §5; docs/RIDER_SWAP_DESIGN.md §4.8, Q12):
// a day's deliveries done, who delivered each, how long it took and whether
// it got there in time. An order that changed rider on the way counts as
// any other (the customer waited what they waited); it is marked, and the
// list shows only those, or only the late ones, to see whether changing
// rider made them late. Worked out by the server; nothing here counts.
import { computed, ref, watch } from 'vue'
import { get } from '../api'
import { latest } from '../retry'
import { t } from '../i18n'
import { seqText } from '../seq'
import { hm } from '../dispatch'
import type { DeliveredList } from '../riderSwap'

const props = defineProps<{ branchId: number; timezone?: string }>()
const emit = defineEmits<{ close: [] }>()

const day = ref('')
const only = ref<'' | 'late' | 'swapped'>('')
const list = ref<DeliveredList | null>(null)
const error = ref('')
const busy = ref(false)

// the list is the answer to the day and the filter chosen last: an earlier one coming back late is dropped, and
// only the last one ends "busy" (review R11 F17-4)
const turn = latest()
async function load() {
  const mine = turn.next()
  busy.value = true; error.value = ''
  try {
    const q = new URLSearchParams()
    if (day.value) q.set('day', day.value)
    if (only.value) q.set('only', only.value)
    const l = await get<DeliveredList>(`/merchant/branches/${props.branchId}/dispatch/delivered?${q}`)
    if (!mine()) return
    list.value = l
    if (!day.value) day.value = l.day
  } catch (e) {
    if (!mine()) return
    error.value = (e as Error).message
  }
  busy.value = false
}
void load()
watch(only, () => void load())

function shift(n: number) {
  // no day known yet (the first read failed): read today's again (review R11 F17-8)
  const from = day.value || list.value?.day
  if (!from) { void load(); return }
  const d = new Date(`${from}T00:00:00Z`)
  if (Number.isNaN(d.getTime())) { day.value = ''; void load(); return }
  d.setUTCDate(d.getUTCDate() + n)
  day.value = d.toISOString().slice(0, 10)
  void load()
}
const rate = computed(() => {
  const l = list.value
  return l && l.total ? Math.round((l.total - l.late) * 100 / l.total) : null
})
const tz = computed(() => list.value?.timezone || props.timezone)
// how it changed rider, in words: taken over from …, brought back, made again
const swapText = (modes: string[], from?: string) => modes.map(m => t('jj.dl.mode.' + m, { name: from ?? '' })).join(' → ')
</script>

<template>
  <div class="d-mask" @click.self="emit('close')">
    <div class="d-dlg dl" data-testid="delivered-sheet">
      <div class="row between"><h3>{{ t('jj.dl.title') }}</h3>
        <button type="button" class="btn small" @click="emit('close')">{{ t('dsp.close') }}</button></div>
      <div class="row dl-day">
        <button type="button" class="btn small" :disabled="busy" data-testid="dl-prev" @click="shift(-1)">‹</button>
        <input v-model="day" type="date" class="input" data-testid="dl-day" @change="load">
        <button type="button" class="btn small" :disabled="busy" data-testid="dl-next" @click="shift(1)">›</button>
      </div>
      <div v-if="error" class="banner bad small">{{ error }}</div>
      <template v-if="list">
        <div class="dl-sum" data-testid="dl-sum">
          <span>{{ t('jj.dl.sum', { n: list.total, ok: list.total - list.late, late: list.late }) }}<b v-if="rate !== null"> · {{ t('jj.dl.rate', { p: rate }) }}</b></span>
          <span :class="{ warn: list.swapped_late > 0 }" data-testid="dl-sum-swapped">{{ t('jj.dl.sum_swapped', { n: list.swapped, late: list.swapped_late }) }}</span>
        </div>
        <div class="chips" role="tablist">
          <button type="button" :class="{ on: only === '' }" data-only="" @click="only = ''">{{ t('jj.dl.all') }}</button>
          <button type="button" :class="{ on: only === 'late' }" data-only="late" @click="only = 'late'">{{ t('jj.dl.late_only') }}</button>
          <button type="button" :class="{ on: only === 'swapped' }" data-only="swapped" data-testid="dl-swapped" @click="only = 'swapped'">{{ t('jj.dl.swapped_only') }}</button>
        </div>
        <table v-if="list.orders.length" class="dl-t">
          <thead><tr><th>{{ t('jj.dl.c.no') }}</th><th>{{ t('jj.dl.c.rider') }}</th><th>{{ t('jj.dl.c.left') }}</th><th>{{ t('jj.dl.c.done') }}</th>
            <th>{{ t('jj.dl.c.took') }}</th><th>{{ t('jj.dl.c.ontime') }}</th></tr></thead>
          <tbody>
            <tr v-for="o in list.orders" :key="o.order_id" :data-order="o.public_no" data-testid="dl-row" :data-late="o.late" :data-swapped="o.swaps.length > 0">
              <td><router-link :to="{ path: '/merchant/orders', query: { order: o.order_id } }"><b v-if="o.day_seq" class="dl-seq">{{ seqText(o) }}</b> {{ o.public_no }}</router-link>
                <span v-if="o.swaps.length" class="d-tg bad dl-sw" data-testid="dl-swap" :title="swapText(o.swaps, o.swap_from)">{{ t('jj.dl.swapped') }}</span>
                <small v-if="o.swaps.length" class="muted dl-line">{{ swapText(o.swaps, o.swap_from) }}</small></td>
              <td>{{ o.courier || o.rider || '—' }}</td>
              <td>{{ hm(o.left_at, tz) || '—' }}</td>
              <td>{{ hm(o.done_at, tz) }}</td>
              <td>{{ t('dsp.min', { n: o.minutes }) }}</td>
              <td><span v-if="o.late" class="dl-late">{{ t('jj.dl.late', { n: o.late }) }}</span><span v-else class="dl-ok">{{ t('jj.dl.ontime') }}</span>
                <small class="muted dl-line">{{ t('jj.dl.promise', { time: hm(o.promise, tz) }) }}</small></td>
            </tr>
          </tbody>
        </table>
        <div v-else class="small muted" data-testid="dl-none">{{ t('jj.dl.none') }}</div>
      </template>
      <div v-else-if="!error" class="small muted">…</div>
    </div>
  </div>
</template>

<style scoped>
.d-mask { position: fixed; inset: 0; background: rgba(30, 20, 14, .45); z-index: 50; display: grid; place-items: center; padding: 16px; }
.d-dlg { background: var(--card); border-radius: 14px; padding: 16px; width: min(760px, 100%); max-height: 92vh; overflow: auto; display: grid; gap: 10px; align-content: start; }
.d-dlg h3 { margin: 0; font-size: 17px; }
.row { display: flex; gap: 8px; align-items: center; }
.between { justify-content: space-between; }
.dl-day .input { width: auto; }
.dl-sum { display: grid; gap: 2px; font-size: 13.5px; }
.dl-sum .warn { color: #a35c00; font-weight: 700; }
.chips { display: flex; flex-wrap: wrap; gap: 6px; }
.chips button { font: inherit; font-size: 13px; border: 1px solid var(--line); border-radius: 999px; padding: 4px 12px; background: #fff; cursor: pointer; }
.chips button.on { border-color: var(--brand); color: var(--brand); background: #fff6f1; font-weight: 700; }
.dl-t { width: 100%; border-collapse: collapse; font-size: 13px; }
.dl-t th { text-align: start; font-weight: 600; color: var(--muted); border-bottom: 1px solid var(--line); padding: 5px 6px; white-space: nowrap; }
.dl-t td { border-bottom: 1px solid var(--line); padding: 6px; vertical-align: top; }
.dl-seq { margin-inline-end: 2px; }
.dl-line { display: block; }
.dl-sw { margin-inline-start: 4px; }
.dl-late { color: #b3261e; font-weight: 700; }
.dl-ok { color: #1f7a35; }
.d-tg { display: inline-block; font-size: 10.5px; font-weight: 700; border-radius: 4px; padding: 0 5px; line-height: 16px; }
.d-tg.bad { background: #fde3e0; color: #b3261e; }
@media (max-width: 640px) {
  .dl-t thead { display: none; }
  .dl-t tr { display: grid; grid-template-columns: 1fr 1fr; gap: 2px 8px; padding: 6px 0; border-bottom: 1px solid var(--line); }
  .dl-t td { border: 0; padding: 0; }
}
</style>
