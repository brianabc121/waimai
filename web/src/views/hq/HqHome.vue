<script setup lang="ts">
// The head office's home (docs/CHAIN_DESIGN.md §12.1, mockup 02): today (or
// yesterday, this week, this month) of every store in reach. Each store's
// figures are its own reconciliation; a currency's total is its stores added
// up, and currencies are not added or converted. A row opens the store.
import { computed, onMounted, ref, watch } from 'vue'
import { latest } from '../../retry'
import { getKept } from '../../api'
import KeptAt from '../KeptAt.vue'
import { t } from '../../i18n'
import { money } from '../../moneyFmt'
import { currentHQ, enterStore, session } from '../../session'
import { duration, hqError, mark, markColor, pct, type HQOverview, type HQStoreDay, type HQTodo } from '../../hq'

const hq = computed(() => currentHQ()!)
const period = ref<'today' | 'yesterday' | 'week' | 'month'>('today')
const group = ref(0)
const data = ref<HQOverview | null>(null)
const error = ref('')
const loading = ref(false)
// (review 5b80f72 F06-5: an older answer that comes last is dropped)
const loadTurn = latest()
async function load(fresh = false) {
  const mine = loadTurn.next()
  loading.value = true; error.value = ''
  try {
    const r = await getKept<HQOverview>(`/hq/${hq.value.merchant_id}/overview?period=${period.value}&group=${group.value}`, fresh)
    if (mine()) data.value = r.data
  } catch (e) { if (mine()) error.value = hqError(e) }
  if (mine()) loading.value = false
}
onMounted(() => load())
watch([period, group], () => load())

const main = computed(() => data.value?.totals[0] ?? null)
const others = computed(() => data.value?.totals.slice(1) ?? [])
// the stores by takings, each currency's stores together, as the totals come
const ranked = computed(() => {
  const d = data.value
  if (!d) return []
  const order = d.totals.map(x => x.currency)
  return [...d.stores].sort((a, b) => order.indexOf(a.currency) - order.indexOf(b.currency) || b.sales - a.sales)
})
const vsKey = computed(() => period.value === 'month' ? 'ls.k.vs_month' : 'ls.k.vs')
const dayLabel = computed(() => {
  const s = data.value?.stores[0]
  if (!s) return ''
  return s.from === s.to ? s.from : `${s.from} – ${s.to}`
})
const asOf = computed(() => data.value ? new Date(data.value.at).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' }) : '')
const statusText = (s: HQStoreDay) => s.status === 'paused' && s.paused_at
  ? t('ls.st.paused', { time: duration(Math.max(0, Math.round((Date.now() - new Date(s.paused_at).getTime()) / 60000))) })
  : s.status === 'paused' ? t('ls.st.paused0') : t('ls.st.' + s.status)
const groupNames = (ids: number[]) => (data.value?.groups ?? []).filter(g => ids.includes(g.id)).map(g => g.name).join('、')
const myRole = (bid: number) => session.user?.roles.find(r => r.branch_id === bid && r.role !== 'staff') ?? null
// a transfer whose loss waits for the head office opens on the store's transfers (G1)
const todoPath: Partial<Record<HQTodo['kind'], string>> = { transfer_loss: '/merchant/stock/transfer' }
function open(bid: number, kind?: HQTodo['kind']) { const r = myRole(bid); if (r) enterStore(r, kind ? todoPath[kind] : undefined) }

function todoText(x: HQTodo) {
  switch (x.kind) {
    case 'paused': return t('ls.todo.paused', { store: x.store, time: duration(x.minutes ?? 0) })
    case 'stock': return t('ls.todo.stock', { store: x.store, n: x.n, names: (x.names ?? []).join('、') })
    default: return t('ls.todo.' + x.kind, { store: x.store, n: x.n })
  }
}

// orders by the hour, the stores of the first currency stacked (one-day periods)
const hourStores = computed(() => ranked.value.filter(s => s.hours && s.currency === main.value?.currency))
const hours = computed(() => {
  const list = hourStores.value
  if (!list.length) return []
  const sum = (h: number) => list.reduce((n, s) => n + (s.hours?.[h] ?? 0), 0)
  let first = 24, last = -1
  for (let h = 0; h < 24; h++) if (sum(h)) { first = Math.min(first, h); last = h }
  if (last < 0) return []
  const top = Math.max(...Array.from({ length: 24 }, (_, h) => sum(h)))
  return Array.from({ length: last - first + 1 }, (_, i) => {
    const h = first + i
    return { h, total: sum(h), parts: list.map(s => ({ id: s.branch_id, n: s.hours?.[h] ?? 0, pct: top ? (s.hours?.[h] ?? 0) * 100 / top : 0 })) }
  })
})
</script>

<template>
  <div class="ox warm">
  <div class="page ox-page hq-home" data-testid="hq-home">
    <div class="ox-head">
      <div><h1>{{ t('ls.h.title') }}</h1>
        <p class="ox-sub">{{ t('ls.h.sub', { day: dayLabel, time: asOf, n: data?.stores.length ?? 0 }) }}<template v-if="(data?.totals.length ?? 0) > 1"> · {{ t('ls.h.cur_note') }}</template></p></div>
      <div class="ox-acts">
        <select class="hq-gsel" v-if="(data?.groups.length ?? 0) > 0" v-model.number="group" data-testid="hq-group" :aria-label="t('ls.g.title')">
          <option :value="0">{{ t('ls.h.all_stores') }}</option>
          <option v-for="g in data?.groups ?? []" :key="g.id" :value="g.id">{{ g.name }}</option>
        </select>
        <div class="ox-views" role="tablist">
          <button v-for="p in (['today', 'yesterday', 'week', 'month'] as const)" :key="p" :class="{ on: period === p }" :data-period="p" @click="period = p">{{ t('ls.p.' + p) }}</button>
        </div>
        <KeptAt untimed :at="data?.at ?? ''" :busy="loading" @refresh="load(true)" />
      </div>
    </div>
    <div v-if="error" class="banner bad">{{ error }}</div>

    <div v-if="main" class="ox-stats" data-testid="hq-kpis">
      <div class="ox-stat"><span class="l">{{ t('ls.k.sales', { n: main.stores }) }}</span><b class="v" data-testid="hq-sales">{{ money(main.sales, main.currency) }}</b>
        <span class="s">{{ main.change_bp === null ? t('ls.k.vs_none') : t(vsKey, { pct: pct(main.change_bp) }) }}</span></div>
      <div class="ox-stat"><span class="l">{{ t('ls.k.orders') }}</span><b class="v" data-testid="hq-orders">{{ main.orders }}</b></div>
      <div class="ox-stat"><span class="l">{{ t('ls.k.avg') }}</span><b class="v">{{ money(main.avg, main.currency) }}</b></div>
      <div class="ox-stat"><span class="l">{{ t('ls.k.refunds') }}</span><b class="v">{{ money(main.refunds, main.currency) }}</b>
        <span class="s">{{ t('ls.k.refund_n', { n: main.refund_count }) }}</span></div>
      <div v-if="period === 'today'" class="ox-stat"><span class="l">{{ t('ls.k.doing') }}</span><b class="v">{{ main.in_progress }}</b>
        <span class="s">{{ t('ls.k.timeouts', { n: main.timeouts }) }}</span></div>
      <div v-for="o in others" :key="o.currency" class="ox-stat" :data-currency="o.currency">
        <span class="l">{{ t('ls.k.sales', { n: o.stores }) }}</span><b class="v">{{ money(o.sales, o.currency) }}</b>
        <span class="s">{{ t('ls.k.avg_of', { n: o.orders, avg: money(o.avg, o.currency) }) }}</span></div>
    </div>

    <div class="hq-cols">
      <div class="ox-stack">
        <section class="ox-panel flush">
          <div class="ox-panel-h"><h2>{{ t('ls.rank.title') }}</h2><span class="small muted">{{ t('ls.rank.hint') }}</span></div>
          <!-- phones: one line a store, the table's other columns are a tap away in the store -->
          <div class="hq-rank-m">
            <button v-for="(s, i) in ranked" :key="s.branch_id" class="hq-mrow" :class="{ drop: s.change_bp !== null && s.change_bp <= -3000 }" :data-store="s.branch_id"
              :disabled="!myRole(s.branch_id)" @click="open(s.branch_id)">
              <span class="muted num">{{ i + 1 }}</span><span class="mk" :style="{ background: markColor(s.branch_id) }">{{ mark(s.name) }}</span>
              <span class="grow"><b>{{ s.name }}</b><small class="muted">{{ t('ls.k.avg_of', { n: s.orders, avg: money(s.avg, s.currency) }) }}<template v-if="s.status !== 'open'"> · {{ statusText(s) }}</template></small></span>
              <span class="end"><b class="ox-money">{{ money(s.sales, s.currency) }}</b><small :class="{ up: (s.change_bp ?? 0) > 0, down: (s.change_bp ?? 0) < 0 }">{{ pct(s.change_bp) }}</small></span>
            </button>
            <div v-for="tot in data?.totals ?? []" :key="'m' + tot.currency" class="hq-mrow tot">
              <span class="grow"><b>{{ t('ls.c.total', { cur: tot.currency, n: tot.stores }) }}</b></span>
              <span class="end"><b class="ox-money">{{ money(tot.sales, tot.currency) }}</b><small>{{ pct(tot.change_bp) }}</small></span>
            </div>
          </div>
          <div class="ox-scroll hq-rank-t">
            <table class="data hq-rank" data-testid="hq-rank">
              <thead><tr><th></th><th>{{ t('ls.c.store') }}</th><th class="num">{{ t('ls.c.sales') }}</th>
                <th class="num">{{ t(period === 'month' ? 'ls.c.change_month' : 'ls.c.change') }}</th><th class="num">{{ t('ls.c.orders') }}</th>
                <th class="num">{{ t('ls.c.avg') }}</th><th v-if="period === 'today'" class="num">{{ t('ls.c.doing') }}</th><th class="num">{{ t('ls.c.timeout') }}</th>
                <th class="num">{{ t('ls.c.bad') }}</th><th>{{ t('ls.c.status') }}</th></tr></thead>
              <tbody>
                <tr v-if="!loading && !ranked.length"><td colspan="10" class="ox-empty">{{ t('ls.s.empty') }}</td></tr>
                <tr v-for="(s, i) in ranked" :key="s.branch_id" :data-store="s.branch_id" :class="{ drop: s.change_bp !== null && s.change_bp <= -3000, go: !!myRole(s.branch_id) }"
                  @click="open(s.branch_id)">
                  <td class="muted num">{{ i + 1 }}</td>
                  <td><div class="hq-store"><span class="mk" :style="{ background: markColor(s.branch_id) }">{{ mark(s.name) }}</span>
                    <span><b>{{ s.name }}</b><small class="muted">{{ [s.city, groupNames(s.groups)].filter(Boolean).join(' · ') }}</small></span></div></td>
                  <td class="num"><b class="ox-money">{{ money(s.sales, s.currency) }}</b></td>
                  <td class="num" :class="{ up: (s.change_bp ?? 0) > 0, down: (s.change_bp ?? 0) < 0 }">{{ pct(s.change_bp) }}</td>
                  <td class="num">{{ s.orders }}</td>
                  <td class="num">{{ money(s.avg, s.currency) }}</td>
                  <td v-if="period === 'today'" class="num">{{ s.in_progress }}</td>
                  <td class="num" :class="{ bad: s.timeouts }">{{ s.timeouts }}</td>
                  <td class="num" :class="{ bad: s.bad_reviews }">{{ s.bad_reviews }}</td>
                  <td><span class="st" :class="s.status">{{ statusText(s) }}</span></td>
                </tr>
                <tr v-for="tot in data?.totals ?? []" :key="'t' + tot.currency" class="tot" :data-total="tot.currency">
                  <td></td><td><b>{{ t('ls.c.total', { cur: tot.currency, n: tot.stores }) }}</b></td>
                  <td class="num"><b class="ox-money">{{ money(tot.sales, tot.currency) }}</b></td>
                  <td class="num">{{ pct(tot.change_bp) }}</td><td class="num"><b>{{ tot.orders }}</b></td>
                  <td class="num">{{ money(tot.avg, tot.currency) }}</td><td v-if="period === 'today'" class="num">{{ tot.in_progress }}</td>
                  <td class="num">{{ tot.timeouts }}</td><td class="num">{{ tot.bad_reviews }}</td><td></td>
                </tr>
              </tbody>
            </table>
          </div>
        </section>
        <section v-if="hours.length" class="ox-panel" data-testid="hq-hours">
          <div class="ox-panel-h"><h2>{{ t('ls.hours.title') }}</h2><span class="small muted">{{ t('ls.hours.hint') }}</span>
            <span class="grow"></span>
            <span v-for="s in hourStores" :key="s.branch_id" class="small hq-legend"><i :style="{ background: markColor(s.branch_id) }"></i>{{ s.name }}</span></div>
          <div class="hq-bars">
            <div v-for="b in hours" :key="b.h" class="hq-bar" :title="`${b.h}:00 · ${b.total}`">
              <div class="stack"><i v-for="p in b.parts" :key="p.id" :style="{ height: p.pct + '%', background: markColor(p.id) }"></i></div>
              <small>{{ b.h }}:00</small>
            </div>
          </div>
        </section>
      </div>
      <section class="ox-panel hq-todos" data-testid="hq-todos">
        <div class="ox-panel-h"><h2>{{ t('ls.todo.title') }} <span v-if="data?.todos.length" class="hq-n">{{ data.todos.length }}</span></h2>
          <span class="grow"></span><span v-if="hq.role === 'area'" class="small muted">{{ t('ls.todo.mine') }}</span></div>
        <p v-if="data && !data.todos.length" class="muted small">{{ t('ls.todo.none') }}</p>
        <div v-for="(x, i) in data?.todos ?? []" :key="i" class="hq-todo" :class="{ warn: x.warn }" :data-kind="x.kind" :data-store="x.branch_id">
          <b>{{ x.warn ? '⚠' : 'ⓘ' }} {{ todoText(x) }}</b>
          <button v-if="myRole(x.branch_id)" class="btn small" @click="open(x.branch_id, x.kind)">{{ t('ls.todo.go') }}</button>
        </div>
      </section>
    </div>
  </div>
  </div>
</template>

<style>
.hq-gsel { width: auto; min-width: 140px; padding: 7px 10px; border: 1px solid var(--line); border-radius: 9px; background: #fff; font: inherit; }
.hq-home .ox-views button { white-space: nowrap; }
.hq-cols { display: grid; grid-template-columns: minmax(0, 1fr) 340px; gap: 14px; align-items: start; }
@media (max-width: 1100px) { .hq-cols { grid-template-columns: minmax(0, 1fr); } }
.hq-store { display: flex; align-items: center; gap: 10px; }
.hq-store > span:last-child { display: grid; }
.hq-store small { font-size: 12px; }
.hq-rank tr.go { cursor: pointer; }
.hq-rank tr.drop td { background: #fdf0ee; }
.hq-rank tr.tot td { background: #faf3e8; border-top: 1px solid #f0e6d8; }
.hq-rank td.up { color: #1a7f37; font-weight: 700; } .hq-rank td.down { color: #b42318; font-weight: 700; }
.hq-rank td.bad { color: #b42318; font-weight: 700; }
.hq-home .ox-panel.flush > .ox-panel-h { padding: 14px 16px 0; }
.hq-rank-m { display: none; }
@media (max-width: 767px) {
  .hq-rank-t { display: none; }
  .hq-rank-m { display: grid; }
}
.hq-mrow { display: flex; align-items: center; gap: 10px; width: 100%; border: 0; border-top: 1px solid #f0e6d8; background: none; padding: 10px 14px; font: inherit; color: inherit; text-align: start; }
.hq-mrow:disabled { opacity: 1; cursor: default; }
.hq-mrow .grow, .hq-mrow .end { display: grid; gap: 2px; min-width: 0; }
.hq-mrow .end { text-align: end; }
.hq-mrow small { font-size: 12px; }
.hq-mrow small.up { color: #1a7f37; font-weight: 700; } .hq-mrow small.down { color: #b42318; font-weight: 700; }
.hq-mrow.drop { background: #fdf0ee; }
.hq-mrow.tot { background: #faf3e8; }
.hq-n { background: #fde2e1; color: #b42318; border-radius: 999px; font-size: 12.5px; padding: 0 8px; }
.hq-todo { display: grid; gap: 6px; padding: 10px 0; border-top: 1px solid #f0e6d8; justify-items: start; }
.hq-todo b { font-weight: 600; color: #3b2418; }
.hq-todo.warn b { color: #2f1810; font-weight: 700; }
.hq-bars { display: flex; align-items: flex-end; gap: 6px; height: 170px; padding-top: 6px; }
.hq-bar { flex: 1; display: grid; grid-template-rows: 1fr auto; height: 100%; min-width: 0; text-align: center; }
.hq-bar .stack { display: flex; flex-direction: column-reverse; justify-content: flex-start; height: 100%; }
.hq-bar .stack i { display: block; width: 100%; }
.hq-bar small { color: var(--muted); font-size: 11px; padding-top: 4px; }
.hq-legend { display: inline-flex; align-items: center; gap: 4px; }
.hq-legend i { width: 8px; height: 8px; border-radius: 50%; display: inline-block; }
</style>
