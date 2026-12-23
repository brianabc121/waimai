<script setup lang="ts">
// The store's 平台服务费 page (docs/PLATFORM_FEE_DESIGN.md §4.6): what its
// merchant owes the platform, this month's fees by where the orders were
// placed, the rates that count now, and the lines booked at this store.
// Every amount is the server's (FW10).
import { computed, onMounted, ref, watch } from 'vue'
import { get } from '../api'
import { latest } from '../retry'
import { type FeeLine, type FeeLineList, type FeeRateNow, type FeeSummary, feeSourceName, rateText } from '../fees'
import { money, t } from '../i18n'
import { session } from '../session'
import '../officeStrings'
import { clock, dayOf } from './staff/time'

const bid = session.branchId!
const sum = ref<FeeSummary | null>(null)
const lines = ref<FeeLine[]>([])
const more = ref(false), busy = ref(false)
const kind = ref<'' | 'fee_charge' | 'fee_return'>('')
const error = ref('')
const tz = computed(() => sum.value?.timezone || 'UTC')
// the store's own currency first: the book the lines below belong to
const book = computed(() => sum.value?.books.find(b => b.currency === sum.value!.currency) ?? null)
const others = computed(() => sum.value?.books.filter(b => b.currency !== sum.value!.currency) ?? [])

// The rates, said the way the store reads them: one line a kind of order,
// only the kinds whose rates are not those of goods orders, and only the
// places an order is charged at all.
interface RateRow { kind: string; rates: FeeRateNow[] }
const rateRows = computed<RateRow[]>(() => {
  const by = new Map<string, FeeRateNow[]>()
  for (const r of sum.value?.rates ?? []) {
    if (!by.has(r.kind)) by.set(r.kind, [])
    if (r.rate_bp > 0 || r.next_bp != null) by.get(r.kind)!.push(r)
  }
  const sig = (rs: FeeRateNow[]) => rs.map(r => [r.source, r.rate_bp, r.cap, r.next_bp ?? '', r.next_from ?? '', r.ends_at ?? ''].join(':')).join('|')
  const goods = by.get('goods') ?? []
  const out: RateRow[] = []
  for (const [k, rs] of by) if (k === 'goods' || sig(rs) !== sig(goods)) out.push({ kind: k, rates: rs })
  return out
})
const sameForAll = computed(() => rateRows.value.length === 1)

const reads = latest()
async function load() {
  const fresh = reads.next()
  error.value = ''
  try {
    const s = await get<FeeSummary>(`/merchant/branches/${bid}/fees`)
    const l = await get<FeeLineList>(`/merchant/branches/${bid}/fees/lines` + (kind.value ? `?kind=${kind.value}` : ''))
    if (!fresh()) return
    sum.value = s; lines.value = l.lines; more.value = l.more
  } catch (e) { if (fresh()) error.value = (e as Error).message }
}
async function loadMore() {
  if (busy.value || !lines.value.length) return
  busy.value = true
  const fresh = reads.next()
  try {
    const last = lines.value[lines.value.length - 1].id
    const l = await get<FeeLineList>(`/merchant/branches/${bid}/fees/lines?before=${last}` + (kind.value ? `&kind=${kind.value}` : ''))
    if (!fresh()) return
    lines.value = [...lines.value, ...l.lines]; more.value = l.more
  } catch (e) { if (fresh()) error.value = (e as Error).message } finally { busy.value = false }
}
onMounted(load)
watch(kind, load)
</script>

<template>
  <div class="ox warm">
  <div class="page ox-page fees" data-testid="fees-page">
    <div class="ox-head">
      <div><h1>{{ t('fw.nav') }}</h1><p class="ox-sub">{{ t('fw.hint') }}</p></div>
      <div class="ox-acts"><router-link class="btn" to="/merchant/support" data-testid="fees-ask">{{ t('fw.ask') }}</router-link></div>
    </div>
    <div v-if="error" class="banner bad">{{ error }}</div>

    <template v-if="sum && book">
      <div class="ox-stats" data-testid="fees-cards">
        <div class="ox-stat" data-testid="fees-due">
          <span class="l">{{ book.due < 0 ? t('fw.prepaid') : t('fw.due') }}</span>
          <b class="v" :class="{ owe: book.due > 0, ok: book.due < 0 }">{{ money(Math.abs(book.due), book.currency) }}</b>
          <small class="s">{{ sum.stores > 1 ? t('fw.chain', { n: sum.stores }) : t('fw.due_sub') }}</small>
          <small v-for="o in others" :key="o.currency" class="s" data-testid="fees-due-other">{{ o.due < 0 ? t('fw.prepaid') : t('fw.due') }} {{ money(Math.abs(o.due), o.currency) }}</small>
        </div>
        <div class="ox-stat" data-testid="fees-month">
          <span class="l">{{ t('fw.month') }}</span>
          <b class="v">{{ money(book.month_fee, book.currency) }}</b>
          <small v-for="m in book.month" :key="m.source" class="s" :data-source="m.source">{{ t('fw.month_src', { s: feeSourceName(m.source), n: m.orders, v: money(m.fee, book.currency) }) }}</small>
        </div>
        <div class="ox-stat rates" data-testid="fees-rates">
          <span class="l">{{ t('fw.rates') }}</span>
          <div v-if="!rateRows.some(r => r.rates.length)" class="s">{{ t('fw.rate_none') }}</div>
          <div v-for="row in rateRows" :key="row.kind" class="rate-row" :data-kind="row.kind">
            <span v-if="!sameForAll" class="rk">{{ t('fw.kind.' + row.kind) }}</span>
            <span v-for="r in row.rates" :key="r.source" class="rate" :data-source="r.source">
              <b>{{ t('fw.rate_line', { s: feeSourceName(r.source), r: rateText(r.rate_bp) }) }}</b>
              <small v-if="r.cap" class="s">{{ t('fw.rate_cap', { v: money(r.cap, sum.currency) }) }}</small>
              <small v-if="r.scope === 'merchant'" class="s">{{ t('fw.rate_own') }}<template v-if="r.ends_at"> · {{ t('fw.rate_until', { d: dayOf(r.ends_at, tz) }) }}</template></small>
              <small v-if="r.next_bp != null && r.next_from" class="s next" data-testid="fees-rate-next">{{ t('fw.rate_next', { d: dayOf(r.next_from, tz), s: feeSourceName(r.source), r: rateText(r.next_bp) }) }}</small>
            </span>
          </div>
        </div>
      </div>

      <div class="ox-panel">
        <div class="ox-panel-h">
          <h2>{{ t('fw.lines') }}</h2><span class="grow"></span>
          <select v-model="kind" data-testid="fees-kind" class="filter">
            <option value="">{{ t('fw.f.all') }}</option><option value="fee_charge">{{ t('fw.f.fee_charge') }}</option><option value="fee_return">{{ t('fw.f.fee_return') }}</option>
          </select>
        </div>
        <div class="ox-scroll">
          <table class="data fee-lines" data-testid="fees-lines">
            <thead><tr><th>{{ t('fw.c.time') }}</th><th>{{ t('fw.c.order') }}</th><th>{{ t('fw.c.source') }}</th><th class="r">{{ t('fw.c.base') }}</th>
              <th class="r">{{ t('fw.c.rate') }}</th><th class="r">{{ t('fw.c.fee') }}</th><th class="r">{{ t('fw.c.after') }}</th></tr></thead>
            <tbody>
              <tr v-for="l in lines" :key="l.id" :data-kind="l.kind" data-testid="fees-line">
                <td>{{ dayOf(l.at, tz) }} <span class="muted">{{ clock(l.at, tz) }}</span></td>
                <td><router-link class="ox-code" :to="`/merchant/orders?order=${l.order_id}`">{{ l.public_no || l.order_no }}</router-link>
                  <div v-if="l.kind === 'fee_return'" class="small muted">{{ t('fw.k.fee_return') }}</div></td>
                <td>{{ feeSourceName(l.source) }}</td>
                <td class="r">{{ l.kind === 'fee_return' ? t('fw.base_left', { v: money(l.base, l.currency) }) : money(l.base, l.currency) }}</td>
                <td class="r">{{ rateText(l.rate_bp) }}</td>
                <td class="r" :class="{ neg: l.amount < 0 }"><b>{{ l.amount < 0 ? '−' + money(-l.amount, l.currency) : money(l.amount, l.currency) }}</b></td>
                <td class="r">{{ l.due_after < 0 ? '−' + money(-l.due_after, l.currency) : money(l.due_after, l.currency) }}</td>
              </tr>
              <tr v-if="!lines.length"><td colspan="7" class="ox-empty">{{ t('fw.none') }}</td></tr>
            </tbody>
          </table>
        </div>
        <div v-if="more" class="row" style="justify-content:center;margin-top:10px">
          <button class="btn" :disabled="busy" data-testid="fees-more" @click="loadMore">{{ t('fw.more') }}</button>
        </div>
      </div>
    </template>
  </div>
  </div>
</template>

<style scoped>
.ox-stat .v.owe { color: #b8392a; } .ox-stat .v.ok { color: var(--ok, #2f7a2a); }
.ox-stat .s { color: var(--muted); font-size: 12.5px; }
.rates .rate-row { display: flex; flex-wrap: wrap; gap: 4px 14px; align-items: baseline; }
.rates .rk { color: #6f5a4b; font-size: 13px; }
.rates .rate { display: grid; gap: 1px; }
.rates .rate b { font-size: 16px; color: #2f1810; }
.rates .next { color: #a15c07; }
.filter { width: auto; }
.r { text-align: end; white-space: nowrap; font-variant-numeric: tabular-nums; }
.fee-lines td, .fee-lines th { white-space: nowrap; }
.neg { color: #2f7a2a; }
</style>
