<script setup lang="ts">
// The head office's sales report (docs/CHAIN_DESIGN.md §12.2, mockup 13):
// the stores side by side, the goods across the stores, the channels and
// the hours of the day. Every figure is a store's own; together is the
// stores added up, each currency on its own (rule LS6). The channel picked
// narrows the goods and the hours only.
import { computed, onMounted, ref, watch } from 'vue'
import { get } from '../../api'
import { locale, t } from '../../i18n'
import { money } from '../../moneyFmt'
import { currentHQ, enterStore, session } from '../../session'
import { hqError, hqSpan, mark, markAt, type HQGroup, type HQPeriod } from '../../hq'
import { type HQFinRecon } from '../../hqStaff'
import '../../hqPromos'
import { HQ_CHANNELS, type HQSales, type HQSalesCell, type HQSalesItem } from '../../hqSales'

const hq = computed(() => currentHQ()!)
const data = ref<HQSales | null>(null)
const groups = ref<HQGroup[]>([])
const stores = ref<{ id: number; name: string }[]>([])
const error = ref('')

// the days: today, yesterday, this week (from Monday), this month, or picked,
// on the first store's clock once the stores are read (hqSpan)
const tz = ref('')
const period = ref<HQPeriod>('month')
const from = ref(hqSpan('month', '')[0])
const to = ref(hqSpan('month', '')[1])
watch(period, p => { if (p !== 'custom') [from.value, to.value] = hqSpan(p, tz.value) })

type Tab = 'stores' | 'items' | 'channels' | 'hours'
const tab = ref<Tab>('stores')
const group = ref(0)
const channel = ref('')
const brand = ref(0)
const picked = ref<number[]>([])
function togglePick(id: number) { picked.value = picked.value.includes(id) ? picked.value.filter(x => x !== id) : [...picked.value, id] }
const query = computed(() => `from=${from.value}&to=${to.value}${group.value ? `&group=${group.value}` : ''}` +
  `${picked.value.length ? `&stores=${picked.value.join(',')}` : ''}${channel.value ? `&channel=${channel.value}` : ''}` +
  `${brand.value ? `&brand=${brand.value}` : ''}`)
const exportHref = computed(() => `/api/v1/hq/${hq.value.merchant_id}/sales?${query.value}&format=xlsx&lang=${locale.value}`)

// only the last asked is shown: an earlier answer coming late does not write over it
let asked = 0
async function load() {
  error.value = ''
  const n = ++asked
  try {
    const d = await get<HQSales>(`/hq/${hq.value.merchant_id}/sales?${query.value}`)
    if (n === asked) data.value = d
  } catch (e) { if (n === asked) error.value = hqError(e) }
}
onMounted(async () => {
  try {
    const s = await get<{ stores: { id: number; name: string; timezone: string }[]; groups: HQGroup[] }>(`/hq/${hq.value.merchant_id}/stores`)
    stores.value = s.stores; groups.value = s.groups
    tz.value = s.stores[0]?.timezone ?? ''
  } catch (e) { error.value = hqError(e) }
  if (period.value !== 'custom') {
    const [f, l] = hqSpan(period.value, tz.value)
    // on the stores' clock it is another day: the query changes and loads
    if (f !== from.value || l !== to.value) { from.value = f; to.value = l; return }
  }
  await load()
})
watch(query, load)

// one currency at a time when the stores take several
const cur = ref('')
const currencies = computed(() => data.value?.sums.map(s => s.currency) ?? [])
watch(currencies, cs => { if (!cs.includes(cur.value)) cur.value = cs[0] ?? '' })
const sum = computed(() => data.value?.sums.find(s => s.currency === cur.value))
const rows = computed(() => (data.value?.stores ?? []).filter(s => s.currency === cur.value))
const m = (v: number) => money(v, cur.value || 'PHP')
const avg = (r: HQFinRecon) => r.count ? m(Math.round(r.total / r.count)) : '—'
// each store of the currency its colour, in the order listed
const color = (id: number) => markAt(Math.max(0, rows.value.findIndex(s => s.branch_id === id)))
const storeName = (id: number) => rows.value.find(s => s.branch_id === id)?.name ?? ''

// a row opens the store's own page, where the person has a role there
const myRole = (id: number) => session.user?.roles.find(r => r.branch_id === id && r.role !== 'staff')
function open(id: number, page: string) { const r = myRole(id); if (r) enterStore(r, page) }

// the goods: the most portions first; a row opens its stores
const items = computed(() => (data.value?.items ?? []).filter(i => i.currency === cur.value))
const maxQty = computed(() => Math.max(1, ...items.value.map(i => i.qty)))
const key = (i: HQSalesItem) => i.hq_item_id ? `h${i.hq_item_id}` : `b${i.branch_id}:${i.item_id}:${i.name}`
const opened = ref<string[]>([])
function toggle(i: HQSalesItem) { const k = key(i); opened.value = opened.value.includes(k) ? opened.value.filter(x => x !== k) : [...opened.value, k] }
const pct = (v: number, of: number) => `${Math.max(0, Math.min(100, (v / of) * 100))}%`

// the channels: each order in one, adding up to the total
const channels = computed(() => (data.value?.channels ?? []).filter(c => c.currency === cur.value))
const maxCh = computed(() => Math.max(1, ...channels.value.map(c => c.amount)))
const cell = (list: HQSalesCell[], id: number) => list.find(c => c.branch_id === id)

// the hours of the day, 0–23, the stores stacked
const hours = computed(() => Array.from({ length: 24 }, (_, h) =>
  (data.value?.hours ?? []).find(x => x.currency === cur.value && x.hour === h) ?? { currency: cur.value, hour: h, count: 0, amount: 0, stores: [] }))
const maxHour = computed(() => Math.max(1, ...hours.value.map(h => h.count)))
const hh = (h: number) => `${String(h).padStart(2, '0')}:00`
const peak = computed(() => {
  const top = hours.value.reduce((a, b) => (b.count > a.count ? b : a), hours.value[0])
  return top && top.count ? hh(top.hour) : ''
})
const hourRows = computed(() => hours.value.filter(h => h.count))
</script>

<template>
  <div class="ox warm">
  <div class="page ox-page" data-testid="hq-sales">
    <div class="ox-head">
      <div><h1>{{ t('ls.sa.title') }}</h1><p class="ox-sub">{{ t('ls.sa.sub') }}</p></div>
      <div class="ox-acts">
        <div class="ox-chips">
          <button v-for="p in (['today', 'yesterday', 'week', 'month', 'custom'] as const)" :key="p" :class="{ on: period === p }" :data-period="p" @click="period = p">{{ p === 'custom' ? t('ls.fn.custom') : t('ls.p.' + p) }}</button>
        </div>
        <a class="btn" data-testid="hq-sales-export" :href="exportHref" download>{{ t('ls.fn.export') }}</a>
      </div>
    </div>
    <div v-if="error" class="banner bad">{{ error }}</div>
    <div class="ox-tools">
      <template v-if="period === 'custom'">
        <input v-model="from" type="date" data-testid="hq-sales-from" :aria-label="t('ls.fn.custom')" /> – <input v-model="to" type="date" data-testid="hq-sales-to" :aria-label="t('ls.fn.custom')" />
      </template>
      <select v-if="groups.length" v-model.number="group" data-testid="hq-sales-group" :aria-label="t('ls.h.all_stores')">
        <option :value="0">{{ t('ls.h.all_stores') }}</option>
        <option v-for="g in groups" :key="g.id" :value="g.id">{{ g.name }}</option>
      </select>
      <select v-model="channel" data-testid="hq-sales-channel" :aria-label="t('ls.sa.ch_all')" :title="t('ls.sa.ch_note')">
        <option value="">{{ t('ls.sa.ch_all') }}</option>
        <option v-for="c in HQ_CHANNELS" :key="c" :value="c">{{ t('ls.sa.ch.' + c) }}</option>
      </select>
      <select v-if="data?.brands?.length" v-model.number="brand" data-testid="hq-sales-brand" :aria-label="t('ls.sa.brand_all')" :title="t('ls.sa.brand_note')">
        <option :value="0">{{ t('ls.sa.brand_all') }}</option>
        <option v-for="b in data.brands" :key="b.id" :value="b.id">{{ b.name }}</option>
      </select>
      <span class="grow"></span>
      <div v-if="currencies.length > 1" class="hq-seg cur" data-testid="hq-sales-cur">
        <button v-for="s in data?.sums ?? []" :key="s.currency" :class="{ on: cur === s.currency }" @click="cur = s.currency">{{ t('ls.fn.cur_n', { cur: s.currency, n: s.stores }) }}</button>
      </div>
    </div>
    <div class="ox-chips hq-fin-pick" data-testid="hq-sales-stores">
      <span class="small muted">{{ t('ls.fn.stores') }}</span>
      <button :class="{ on: !picked.length }" @click="picked = []">{{ t('ls.fn.all') }}</button>
      <button v-for="s in stores" :key="s.id" :class="{ on: picked.includes(s.id) }" :data-store="s.id" @click="togglePick(s.id)">{{ s.name }}</button>
    </div>
    <div class="ox-tabs hq-sa-tabs" data-testid="hq-sales-tabs">
      <button v-for="x in (['stores', 'items', 'channels', 'hours'] as const)" :key="x" :class="{ on: tab === x }" :data-tab="x" @click="tab = x">{{ t('ls.sa.tab.' + x) }}</button>
      <span v-if="channel && (tab === 'stores' || tab === 'channels')" class="end small muted">{{ t('ls.sa.ch_note') }}</span>
    </div>

    <!-- by store: each store's takings page, added up -->
    <section v-if="tab === 'stores'" class="ox-panel flush" data-testid="hq-sales-by-store">
      <div class="ox-panel-h pad"><h2>{{ t('ls.sa.stores') }}</h2><span class="small muted">{{ t('ls.sa.stores_hint') }}</span></div>
      <div class="ox-scroll">
        <table class="data hq-fin">
          <thead><tr><th>{{ t('ls.fn.col.store') }}</th><th class="num">{{ t('ls.sa.col.total') }}</th><th class="num">{{ t('ls.fn.col.count') }}</th>
            <th class="num">{{ t('ls.fn.col.avg') }}</th><th class="num">{{ t('ls.fn.col.disc_hq') }}</th><th class="num">{{ t('ls.fn.col.disc_store') }}</th><th class="num">{{ t('ls.fn.col.refunds') }}</th>
            <th class="num">{{ t('ls.fn.col.commission') }}</th><th class="num">{{ t('ls.fn.col.stored_in') }}</th><th class="num">{{ t('ls.fn.col.stored_spent') }}</th></tr></thead>
          <tbody>
            <tr v-if="data && !rows.length"><td colspan="10" class="ox-empty">{{ t('ls.fn.empty') }}</td></tr>
            <tr v-for="s in rows" :key="s.branch_id" :data-store="s.branch_id" :class="{ link: !!myRole(s.branch_id) }" :title="myRole(s.branch_id) ? t('ls.fn.open') : ''" @click="open(s.branch_id, '/merchant/reconcile')">
              <td><div class="hq-store"><span class="mk" :style="{ background: color(s.branch_id) }">{{ mark(s.name) }}</span><b>{{ s.name }}</b></div></td>
              <td class="num" data-f="total">{{ m(s.recon.total) }}</td><td class="num" data-f="count">{{ s.recon.count }}</td><td class="num">{{ avg(s.recon) }}</td>
              <td class="num" data-f="disc_hq">{{ m(s.recon.hq_discounts) }}</td><td class="num" data-f="disc_store">{{ m(s.recon.discounts - s.recon.hq_discounts) }}</td><td class="num">{{ m(s.recon.refunds) }}</td><td class="num">{{ m(s.recon.commission) }}</td>
              <td class="num">{{ m(s.recon.stored_in) }}</td><td class="num">{{ m(s.recon.stored_spent) }}</td>
            </tr>
          </tbody>
          <tfoot v-if="sum">
            <tr class="sum" data-testid="hq-sales-sum"><td><b>{{ t('ls.fn.sum', { n: sum.stores }) }}</b></td>
              <td class="num" data-f="total">{{ m(sum.recon.total) }}</td><td class="num" data-f="count">{{ sum.recon.count }}</td><td class="num">{{ avg(sum.recon) }}</td>
              <td class="num" data-f="disc_hq">{{ m(sum.recon.hq_discounts) }}</td><td class="num" data-f="disc_store">{{ m(sum.recon.discounts - sum.recon.hq_discounts) }}</td><td class="num">{{ m(sum.recon.refunds) }}</td><td class="num">{{ m(sum.recon.commission) }}</td>
              <td class="num">{{ m(sum.recon.stored_in) }}</td><td class="num">{{ m(sum.recon.stored_spent) }}</td></tr>
          </tfoot>
        </table>
      </div>
      <p class="small muted pad hq-disc-note" data-testid="hq-disc-note">{{ t('ls.fn.disc_note') }}</p>
    </section>

    <div v-if="tab !== 'stores' && rows.length > 1" class="hq-sa-legend" data-testid="hq-sales-legend">
      <span v-for="s in rows" :key="s.branch_id"><i :style="{ background: color(s.branch_id) }"></i>{{ s.name }}</span>
    </div>

    <!-- by good: a head office good with every store together -->
    <section v-if="tab === 'items'" class="ox-panel" data-testid="hq-sales-items">
      <div class="ox-panel-h"><h2>{{ t('ls.sa.items') }}</h2><span class="small muted">{{ t('ls.sa.items_hint') }}</span></div>
      <p v-if="data && !items.length" class="ox-empty">{{ t('ls.sa.no_items') }}</p>
      <div v-else class="hq-sa-items">
        <div class="hq-sa-ih small muted"><span>{{ t('ls.sa.col.good') }}</span><span></span><span class="num">{{ t('ls.sa.col.qty') }}</span><span class="num">{{ t('ls.sa.col.sales') }}</span></div>
        <template v-for="i in items" :key="key(i)">
          <button class="hq-sa-item" :data-item="i.name" :data-hq="i.hq_item_id || undefined" @click="toggle(i)">
            <span class="nm">{{ i.name }} <em :class="i.hq_item_id ? 'hq' : 'own'">{{ i.hq_item_id ? t('ls.sa.hq') : t('ls.sa.own', { store: storeName(i.branch_id) }) }}</em></span>
            <span class="bar"><i v-for="x in i.stores" :key="x.branch_id" :style="{ width: pct(x.qty, maxQty), background: color(x.branch_id) }"></i></span>
            <b class="num" data-f="qty">{{ i.qty }}</b>
            <span class="num" data-f="amount">{{ m(i.amount) }}</span>
          </button>
          <div v-if="opened.includes(key(i))" class="hq-sa-sub" :data-stores-of="i.name">
            <div v-for="x in i.stores" :key="x.branch_id" class="hq-sa-subrow" :data-store="x.branch_id">
              <span><i :style="{ background: color(x.branch_id) }"></i>{{ storeName(x.branch_id) }}</span><span></span>
              <span class="num" data-f="qty">{{ x.qty }}</span><span class="num" data-f="amount">{{ m(x.amount) }}</span>
            </div>
          </div>
        </template>
        <p class="small muted">{{ t('ls.sa.expand') }}</p>
      </div>
    </section>

    <!-- by channel: each order in one channel -->
    <section v-if="tab === 'channels'" class="ox-panel flush" data-testid="hq-sales-channels">
      <div class="ox-panel-h pad"><h2>{{ t('ls.sa.channels') }}</h2><span class="small muted">{{ t('ls.sa.channels_hint') }}</span></div>
      <div class="ox-scroll">
        <table class="data hq-fin">
          <thead><tr><th>{{ t('ls.sa.col.channel') }}</th><th class="hq-sa-barcol"></th><th class="num">{{ t('ls.fn.col.count') }}</th><th class="num">{{ t('ls.sa.col.total') }}</th>
            <th v-for="s in rows" :key="s.branch_id" class="num">{{ s.name }}</th></tr></thead>
          <tbody>
            <tr v-if="data && !channels.length"><td :colspan="4 + rows.length" class="ox-empty">{{ t('ls.fn.empty') }}</td></tr>
            <tr v-for="c in channels" :key="c.channel" :data-channel="c.channel">
              <td>{{ t('ls.sa.ch.' + c.channel) }}</td>
              <td class="hq-sa-barcol"><span class="bar"><i v-for="x in c.stores" :key="x.branch_id" :style="{ width: pct(x.amount, maxCh), background: color(x.branch_id) }"></i></span></td>
              <td class="num" data-f="count">{{ c.count }}</td><td class="num" data-f="amount">{{ m(c.amount) }}</td>
              <td v-for="s in rows" :key="s.branch_id" class="num" :data-store="s.branch_id">{{ cell(c.stores, s.branch_id) ? m(cell(c.stores, s.branch_id)!.amount) : '—' }}</td>
            </tr>
          </tbody>
          <tfoot v-if="sum">
            <tr class="sum"><td><b>{{ t('ls.sa.total_row') }}</b></td><td></td><td class="num" data-f="count">{{ sum.recon.count }}</td>
              <td class="num" data-f="amount">{{ m(sum.recon.total) }}</td>
              <td v-for="s in rows" :key="s.branch_id" class="num">{{ m(s.recon.total) }}</td></tr>
          </tfoot>
        </table>
      </div>
    </section>

    <!-- by hour: the stores stacked, to see the peaks -->
    <section v-if="tab === 'hours'" class="ox-panel" data-testid="hq-sales-hours">
      <div class="ox-panel-h"><h2>{{ t('ls.sa.hours') }}</h2><span class="small muted">{{ t('ls.sa.hours_hint') }}</span>
        <b v-if="peak" class="hq-sa-peak" data-testid="hq-sales-peak">{{ t('ls.sa.peak', { hour: peak }) }}</b></div>
      <div class="hq-sa-chart" role="img" :aria-label="t('ls.sa.hours')">
        <div v-for="h in hours" :key="h.hour" class="col" :data-hour="h.hour" :title="`${hh(h.hour)} · ${h.count} · ${m(h.amount)}`">
          <span class="stack"><i v-for="x in h.stores" :key="x.branch_id" :style="{ height: pct(x.count, maxHour), background: color(x.branch_id) }"></i></span>
          <small>{{ h.hour }}</small>
        </div>
      </div>
      <div class="ox-scroll">
        <table class="data hq-fin">
          <thead><tr><th>{{ t('ls.sa.col.hour') }}</th><th class="num">{{ t('ls.fn.col.count') }}</th><th class="num">{{ t('ls.sa.col.total') }}</th>
            <th v-for="s in rows" :key="s.branch_id" class="num">{{ s.name }}</th></tr></thead>
          <tbody>
            <tr v-if="data && !hourRows.length"><td :colspan="3 + rows.length" class="ox-empty">{{ t('ls.fn.empty') }}</td></tr>
            <tr v-for="h in hourRows" :key="h.hour" :data-hour="h.hour">
              <td>{{ hh(h.hour) }}</td><td class="num" data-f="count">{{ h.count }}</td><td class="num" data-f="amount">{{ m(h.amount) }}</td>
              <td v-for="s in rows" :key="s.branch_id" class="num" :data-store="s.branch_id">{{ cell(h.stores, s.branch_id)?.count ?? '—' }}</td>
            </tr>
          </tbody>
        </table>
      </div>
    </section>
    <p class="small muted">{{ t('ls.sa.note') }}</p>
  </div>
  </div>
</template>

<style>
.hq-disc-note { margin: 0; padding: 8px 14px 12px; }
/* the same as the takings page's (HqFinance.vue), for when this page is opened first */
.hq-fin th, .hq-fin td { white-space: nowrap; }
.hq-fin .num { text-align: end; }
.hq-fin tr.link { cursor: pointer; }
.hq-fin tr.link:hover td { background: #fbf5ec; }
.hq-fin tfoot tr.sum td { background: #fbf3e6; font-weight: 700; border-top: 2px solid var(--line); }
.hq-fin .hq-store { display: flex; align-items: center; gap: 10px; }
.ox-panel-h.pad { padding: 14px 14px 0; }
.hq-fin-pick { margin: -4px 0 12px; }
.hq-seg.cur { width: auto; margin: 0; }
.hq-seg.cur button { flex: none; padding: 6px 12px; }
.hq-sa-tabs { margin-bottom: 14px; }
.hq-sa-legend { display: flex; flex-wrap: wrap; gap: 6px 14px; margin: 0 0 10px; font-size: 13px; color: #5b4636; }
.hq-sa-legend i, .hq-sa-subrow i { display: inline-block; width: 9px; height: 9px; border-radius: 50%; margin-inline-end: 5px; }
.hq-sa-items { display: grid; }
.hq-sa-ih, .hq-sa-item, .hq-sa-subrow { display: grid; grid-template-columns: minmax(140px, 1.2fr) minmax(120px, 3fr) 70px 120px; gap: 12px; align-items: center; }
.hq-sa-ih { padding: 0 0 6px; }
.hq-sa-item { border: 0; border-top: 1px solid var(--line); background: none; padding: 9px 0; font: inherit; text-align: start; cursor: pointer; color: inherit; }
.hq-sa-item:hover { background: #fbf5ec; }
.hq-sa-item .nm em { font-style: normal; font-size: 11px; padding: 1px 6px; border-radius: 5px; margin-inline-start: 4px; white-space: nowrap; }
.hq-sa-item .nm em.hq { background: #f6e7c8; color: #8a5a00; }
.hq-sa-item .nm em.own { background: #e3eefb; color: #1d4ed8; }
.hq-sa-items .num, .hq-sa-ih .num { text-align: end; font-variant-numeric: tabular-nums; }
.hq-sa-sub { padding: 0 0 6px; }
.hq-sa-subrow { padding: 4px 0 4px 14px; font-size: 13px; color: #5b4636; }
.bar { display: flex; height: 12px; border-radius: 6px; background: #f2e8da; overflow: hidden; }
.bar i { display: block; height: 100%; }
.hq-sa-barcol { width: 34%; min-width: 120px; }
.hq-sa-peak { margin-inline-start: auto; color: var(--brand); }
.hq-sa-chart { display: grid; grid-template-columns: repeat(24, minmax(0, 1fr)); gap: 4px; height: 170px; align-items: end; margin: 6px 0 14px; }
.hq-sa-chart .col { display: grid; grid-template-rows: 1fr auto; height: 100%; text-align: center; }
.hq-sa-chart .stack { display: flex; flex-direction: column-reverse; background: #f7f0e5; border-radius: 4px 4px 0 0; overflow: hidden; }
.hq-sa-chart .stack i { display: block; width: 100%; }
.hq-sa-chart small { color: #8b7563; font-size: 11px; }
@media (max-width: 700px) {
  /* no room for the bars on a phone: the name, the portions, the sales */
  .hq-sa-ih, .hq-sa-item, .hq-sa-subrow { grid-template-columns: minmax(0, 1fr) 40px 88px; gap: 8px; }
  .hq-sa-ih > :nth-child(2), .hq-sa-item > :nth-child(2), .hq-sa-subrow > :nth-child(2) { display: none; }
}
</style>
