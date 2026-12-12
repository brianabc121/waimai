<script setup lang="ts">
// 报表 → 店间往来 (docs/CHAIN_DESIGN.md §9.3, §24.19, mockup 10; rule W50):
// for a currency whose stores share one wallet, what each store took in,
// used, paid out and is given of the clawback, its net with the other
// stores, and the check that the nets with what customers came to hold add
// up to 0. A report only; the boss may mark a month settled.
import { computed, onMounted, ref, watch } from 'vue'
import { get, post } from '../../api'
import { locale, t } from '../../i18n'
import { money } from '../../moneyFmt'
import { currentHQ } from '../../session'
import { hqError, hqSpan, mark, markAt, type HQPeriod } from '../../hq'
import type { HQInterStore, HQInterStoreRow } from '../../hqInterstore'
import '../../hqInterstore'
import '../../hqStored'
import '../../hqStaff'

const hq = computed(() => currentHQ()!)
const base = computed(() => `/hq/${hq.value.merchant_id}`)
const data = ref<HQInterStore | null>(null)
const error = ref('')
const busy = ref(false)

// the days on the shared wallet's clock (its time zone, once read)
const tz = ref('')
const period = ref<HQPeriod>('month')
const from = ref(hqSpan('month', '')[0])
const to = ref(hqSpan('month', '')[1])
watch(period, p => { if (p !== 'custom') [from.value, to.value] = hqSpan(p, tz.value) })
const cur = ref('')
const query = computed(() => `from=${from.value}&to=${to.value}${cur.value ? `&currency=${cur.value}` : ''}`)
const exportHref = computed(() => `/api/v1${base.value}/interstore?${query.value}&format=xlsx&lang=${locale.value}`)

let asked = 0
async function load() {
  error.value = ''
  const n = ++asked
  try {
    const d = await get<HQInterStore>(`${base.value}/interstore?${query.value}`)
    if (n !== asked) return
    data.value = d
    if (d.currency && !cur.value) cur.value = d.currency
    if (d.timezone && d.timezone !== tz.value) {
      tz.value = d.timezone
      if (period.value !== 'custom') {
        const [f, l] = hqSpan(period.value, tz.value)
        // on the wallet's clock it is another day: the query changes and loads
        if (f !== from.value || l !== to.value) { from.value = f; to.value = l }
      }
    }
  } catch (e) { if (n === asked) error.value = hqError(e) }
}
onMounted(load)
watch(query, load)

const m = (v: number) => money(v, data.value?.currency || 'PHP')
const signed = (v: number) => (v > 0 ? '+' : v < 0 ? '−' : '') + m(Math.abs(v))
const rows = computed(() => data.value?.stores ?? [])
const color = (r: HQInterStoreRow) => markAt(Math.max(0, rows.value.indexOf(r)))
const mode = computed(() => data.value?.currencies.find(c => c.currency === data.value?.currency)?.mode)
const more = computed(() => (data.value ? data.value.held_to - data.value.held_from : 0))
const check = computed(() => (data.value ? data.value.sum.net + more.value : 0))
const dateTime = (iso: string) => new Date(iso).toLocaleString(undefined, { year: 'numeric', month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit' })

async function settle(on: boolean) {
  const d = data.value
  if (!d || busy.value) return
  busy.value = true
  error.value = ''
  try {
    await post(`${base.value}/interstore/settled`, { currency: d.currency, month: d.month, settled: on })
    await load()
  } catch (e) { error.value = hqError(e) } finally { busy.value = false }
}
</script>

<template>
  <div class="ox warm">
  <div class="page ox-page" data-testid="hq-interstore">
    <div class="ox-head">
      <div><h1>{{ t('ls.is.title') }}</h1><p class="ox-sub">{{ t('ls.is.sub') }}</p></div>
      <div class="ox-acts">
        <div class="ox-chips">
          <button v-for="p in (['today', 'yesterday', 'week', 'month', 'custom'] as const)" :key="p" :class="{ on: period === p }" :data-period="p" @click="period = p">{{ p === 'custom' ? t('ls.fn.custom') : t('ls.p.' + p) }}</button>
        </div>
        <a v-if="data?.currency" class="btn" data-testid="hq-is-export" :href="exportHref" download>{{ t('ls.fn.export') }}</a>
        <button v-if="data?.can_settle" class="btn" data-testid="hq-is-settle" :disabled="busy" :title="t('ls.is.settle_hint')" @click="settle(true)">{{ t('ls.is.settle', { month: data.month }) }}</button>
      </div>
    </div>
    <div v-if="error" class="banner bad" data-testid="hq-is-error">{{ error }}</div>
    <div v-if="period === 'custom'" class="ox-tools">
      <input v-model="from" type="date" data-testid="hq-is-from" :aria-label="t('ls.fn.custom')" /> – <input v-model="to" type="date" data-testid="hq-is-to" :aria-label="t('ls.fn.custom')" />
    </div>

    <div v-if="data && !data.currencies.length" class="ox-panel" data-testid="hq-is-none">
      <p class="ox-empty">{{ t('ls.is.none') }}</p>
      <router-link to="/hq/wallet" class="btn">{{ t('ls.hs.to_wallet') }}</router-link>
    </div>

    <template v-else-if="data">
      <div v-if="data.settled" class="banner" :class="data.settled.changed ? 'warn' : 'ok'" data-testid="hq-is-settled">
        {{ t('ls.is.settled', { month: data.settled.month, by: data.settled.by || '—', at: dateTime(data.settled.at) }) }}
        <span v-if="data.settled.changed" data-testid="hq-is-changed"> · {{ t('ls.is.changed') }}</span>
        <button v-if="data.can_settle" class="link" data-testid="hq-is-unsettle" :disabled="busy" @click="settle(false)">{{ t('ls.is.unsettle') }}</button>
      </div>
      <p v-else-if="!data.month && period === 'custom'" class="small muted" data-testid="hq-is-month-only">{{ t('ls.is.month_only') }}</p>
      <div v-if="mode === 'store'" class="banner" data-testid="hq-is-store-mode">{{ t('ls.is.mode_store') }}</div>

      <section class="ox-panel flush" data-testid="hq-is-panel">
        <div class="ox-panel-h pad is-h">
          <h2>{{ t('ls.is.title') }} <small class="muted">{{ t('ls.is.panel', { from: data.from, to: data.to, cur: data.currency, n: rows.length }) }}</small></h2>
          <div v-if="data.currencies.length > 1" class="hq-seg cur" data-testid="hq-is-cur">
            <button v-for="c in data.currencies" :key="c.currency" :class="{ on: data.currency === c.currency }" :data-cur="c.currency" @click="cur = c.currency">{{ c.currency }}</button>
          </div>
        </div>
        <div class="ox-scroll">
          <table class="data hq-fin is-t">
            <thead><tr><th>{{ t('ls.is.c.store') }}</th><th class="num">{{ t('ls.is.c.in') }}</th><th class="num">{{ t('ls.is.c.used') }}</th>
              <th class="num">{{ t('ls.is.c.out') }}</th><th class="num">{{ t('ls.is.c.claw') }}</th><th class="num">{{ t('ls.is.c.net') }}</th></tr></thead>
            <tbody>
              <tr v-if="!rows.length"><td colspan="6" class="ox-empty">{{ t('ls.fn.empty') }}</td></tr>
              <tr v-for="r in rows" :key="r.branch_id" :data-store="r.branch_id">
                <td><div class="hq-store"><span class="mk" :style="{ background: color(r) }">{{ mark(r.name) }}</span><b>{{ r.name }}</b>
                  <span v-if="r.closed" class="tag ox-pill">{{ t('ls.is.closed') }}</span></div></td>
                <td class="num" data-f="in">{{ m(r.in) }}</td><td class="num" data-f="used">{{ m(r.used) }}</td>
                <td class="num" data-f="out">{{ m(r.out) }}</td><td class="num" data-f="clawback">{{ m(r.clawback) }}</td>
                <td class="num is-net" :class="{ pos: r.net > 0, neg: r.net < 0 }" data-f="net">
                  <b>{{ signed(r.net) }}</b><small v-if="r.net">{{ r.net > 0 ? t('ls.is.owed') : t('ls.is.holds') }}</small>
                </td>
              </tr>
            </tbody>
            <tfoot v-if="!data.partial">
              <!-- labelled here: the phone's cards label only the body's rows (tables.ts) -->
              <tr class="sum" data-testid="hq-is-sum"><td>{{ t('ls.is.sum') }}</td><td class="num" data-f="in" :data-label="t('ls.is.c.in')">{{ m(data.sum.in) }}</td>
                <td class="num" data-f="used" :data-label="t('ls.is.c.used')">{{ m(data.sum.used) }}</td><td class="num" data-f="out" :data-label="t('ls.is.c.out')">{{ m(data.sum.out) }}</td>
                <td class="num" data-f="clawback" :data-label="t('ls.is.c.claw')">{{ m(data.sum.clawback) }}</td><td class="num" data-f="net" :data-label="t('ls.is.c.net')">{{ signed(data.sum.net) }}</td></tr>
              <tr class="is-held" data-testid="hq-is-held"><td>{{ t('ls.is.held') }}</td>
                <td colspan="4" class="small muted">{{ t('ls.is.held_span', { from: m(data.held_from), to: m(data.held_to) }) }}</td>
                <td class="num" data-f="more">{{ signed(more) }}</td></tr>
              <tr class="is-check" :class="check ? 'bad' : 'ok'" data-testid="hq-is-check"><td>{{ t('ls.is.check') }}</td>
                <td colspan="4" class="small muted">{{ signed(data.sum.net) }} + {{ signed(more) }}</td>
                <td class="num" data-f="check"><b>{{ signed(check) }}</b> <span v-if="!check">✓</span><small v-else>{{ t('ls.is.check_bad') }}</small></td></tr>
            </tfoot>
          </table>
        </div>
        <p v-if="data.partial" class="small muted pad is-note" data-testid="hq-is-partial">{{ t('ls.is.partial') }}</p>
      </section>

      <div class="is-cards">
        <div class="ox-panel"><h3>{{ t('ls.is.how_t') }}</h3><p class="small muted">{{ t('ls.is.how') }}</p></div>
        <div class="ox-panel"><h3>{{ t('ls.is.claw_t') }}</h3><p class="small muted">{{ t('ls.is.claw') }}</p></div>
        <div class="ox-panel"><h3>{{ t('ls.is.eg_t') }}</h3><p class="small muted">{{ t('ls.is.eg') }}</p></div>
      </div>
    </template>
  </div>
  </div>
</template>

<style>
.is-h { display: flex; align-items: center; gap: 12px; flex-wrap: wrap; padding-bottom: 10px; }
.is-h h2 small { font-weight: 400; font-size: 13px; margin-inline-start: 6px; }
.is-h .hq-seg { margin-inline-start: auto; }
.is-t .is-net b { display: block; }
.is-t .is-net small { display: block; color: #8b7563; font-size: 11px; }
.is-t .is-net.pos b { color: #15803d; }
.is-t .is-net.neg b { color: #b42318; }
.is-t tfoot tr.is-held td, .is-t tfoot tr.is-check td { background: #fffaf2; border-top: 1px solid var(--line); }
.is-t tfoot tr.is-check.ok td:last-child { color: #15803d; }
.is-t tfoot tr.is-check.bad td { color: #b42318; }
.is-note { margin: 0; padding: 8px 14px 12px; }
.is-cards { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 12px; margin-top: 14px; }
.is-cards h3 { margin: 0 0 6px; font-size: 15px; }
.is-cards p { margin: 0; line-height: 1.6; }
.banner .link { background: none; border: 0; color: var(--brand); cursor: pointer; margin-inline-start: 8px; font: inherit; text-decoration: underline; }
@media (max-width: 760px) { .is-cards { grid-template-columns: 1fr; } }
@media (max-width: 767px) {
  .is-t tfoot { display: block; }
  .is-t tfoot tr { display: block; padding: 10px 12px; border-top: 1px solid var(--line); }
  .is-t tfoot tr td { background: none !important; border: 0 !important; }
  .is-t tfoot tr.is-held td.num, .is-t tfoot tr.is-check td.num { text-align: end; font-size: 15px; }
}
/* the same as the sales report's (HqSales.vue), for when this page is opened first */
.hq-fin th, .hq-fin td { white-space: nowrap; }
.hq-fin .num { text-align: end; }
.hq-fin tfoot tr.sum td { background: #fbf3e6; font-weight: 700; border-top: 2px solid var(--line); }
.hq-fin .hq-store { display: flex; align-items: center; gap: 10px; }
.ox-panel-h.pad { padding: 14px 14px 0; }
.hq-seg.cur { width: auto; margin: 0; }
.hq-seg.cur button { flex: none; padding: 6px 12px; }
</style>
