<script setup lang="ts">
// 我的 → 我的业绩 on the workbench (docs/BOOKING_DESIGN.md §12): what this
// person served and the commission it earns so far, at each store they serve
// at, line by line. Only their own; the store pays it, nothing moves here.
import { computed, onMounted, ref } from 'vue'
import { money, t } from '../../i18n'
import '../../bills'
import { myCommission, packErr, pct, type MyCommission } from '../../packs'
import { addMonths, monthEnd, monthStart } from '../staff/time'

const stores = ref<MyCommission[] | null>(null), error = ref('')
const span = ref<'month' | 'last'>('month')
const open = ref(false)
async function load() {
  error.value = ''
  try {
    if (span.value === 'month') stores.value = await myCommission()
    else {
      // last month in the first store's days (the server's "this month" is its own)
      const first = stores.value?.[0]?.report
      const day = first?.from ?? new Date().toISOString().slice(0, 10)
      const from = addMonths(monthStart(day), -1)
      stores.value = await myCommission(from, monthEnd(from))
    }
  } catch (e) { error.value = packErr(e) }
}
onMounted(load)
function pickSpan(s: 'month' | 'last') { if (span.value !== s) { span.value = s; void load() } }
const rows = computed(() => (stores.value ?? []).map(s => ({ s, me: s.report.rows[0] ?? null })))
</script>

<template>
  <div v-if="stores?.length" class="card stack" data-testid="my-commission">
    <div class="row between"><b>{{ t('pc.my') }}</b>
      <span class="quick"><button :class="{ on: span === 'month' }" @click="pickSpan('month')">{{ t('pc.my_month') }}</button>
        <button :class="{ on: span === 'last' }" @click="pickSpan('last')">{{ t('bl.p.last_month') }}</button></span></div>
    <div class="small muted">{{ t('pc.my_sub') }}</div>
    <div v-if="error" class="banner bad small">{{ error }}</div>
    <div v-for="x in rows" :key="x.s.branch_id" class="stack" style="gap:4px">
      <div v-if="rows.length > 1" class="small muted">{{ x.s.branch_name }}</div>
      <div class="row between"><span class="muted small">{{ x.s.report.from }} ~ {{ x.s.report.to }}</span>
        <span class="amt" data-testid="my-commission-amount">{{ money(x.me?.commission ?? 0, x.s.report.currency) }}</span></div>
      <div v-if="x.me" class="small">{{ t('pc.c.guests') }} {{ x.me.guests }} · {{ t('pc.c.service') }} {{ money(x.me.service, x.s.report.currency) }}
        <template v-if="x.me.sales"> · {{ t('pc.c.sales') }} {{ money(x.me.sales, x.s.report.currency) }}</template>
        <template v-if="x.me.tips"> · {{ t('pc.my_tips', { amt: money(x.me.tips, x.s.report.currency) }) }}</template></div>
      <div v-else class="small muted">{{ t('pc.none') }}</div>
      <button v-if="x.me?.lines.length" class="btn small link" style="justify-self:start" @click="open = !open">{{ t('pk.log') }} ›</button>
      <template v-if="open && x.me">
        <div v-for="(l, i) in x.me.lines" :key="i" class="small line">
          <span class="grow">{{ t('pc.k.' + l.kind) }} · {{ l.name }} · {{ l.public_no }}<span class="muted"> · {{ money(l.base, x.s.report.currency) }} × {{ pct(l.rate_bp) }}</span></span>
          <b>{{ money(l.amount, x.s.report.currency) }}</b></div>
      </template>
    </div>
  </div>
  <div v-else-if="stores && !stores.length" class="card small muted">{{ t('pc.my_none') }}</div>
</template>

<style scoped>
.line .grow { flex: 1; min-width: 0; }
</style>
