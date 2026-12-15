<script setup lang="ts">
// The head office's takings and bills (docs/CHAIN_DESIGN.md §12.3, mockup
// 13 bottom): one store, or several stores together. Each store's line is
// its own takings and bills pages' figures for the same days; together is
// those added up, each currency on its own (rule LS6). The cash drawer and
// the shift counts stay in the stores: a row opens that store.
import { computed, onMounted, ref, watch } from 'vue'
import { latest } from '../../retry'
import { get } from '../../api'
import { locale, t } from '../../i18n'
import { money } from '../../moneyFmt'
import { currentHQ, enterStore, session } from '../../session'
import { hqError, hqSpan, mark, markColor, type HQGroup, type HQPeriod } from '../../hq'
import { type HQFinance, type HQFinRecon } from '../../hqStaff'
import '../../hqPromos'

const hq = computed(() => currentHQ()!)
const data = ref<HQFinance | null>(null)
const groups = ref<HQGroup[]>([])
const stores = ref<{ id: number; name: string }[]>([])
const error = ref('')
const busy = ref(false)

// the days: today, yesterday, this week (from Monday), this month, or picked,
// on the first store's clock once the stores are read (hqSpan)
const tz = ref('')
const period = ref<HQPeriod>('month')
const from = ref(hqSpan('month', '')[0])
const to = ref(hqSpan('month', '')[1])
watch(period, p => { if (p !== 'custom') [from.value, to.value] = hqSpan(p, tz.value) })

const group = ref(0)
const picked = ref<number[]>([])
function togglePick(id: number) { picked.value = picked.value.includes(id) ? picked.value.filter(x => x !== id) : [...picked.value, id] }
const query = computed(() => `from=${from.value}&to=${to.value}${group.value ? `&group=${group.value}` : ''}${picked.value.length ? `&stores=${picked.value.join(',')}` : ''}`)
const exportHref = computed(() => `/api/v1/hq/${hq.value.merchant_id}/finance?${query.value}&format=xlsx&lang=${locale.value}`)

// (review 5b80f72 F06-5: an older answer that comes last is dropped)
const loadTurn = latest()
async function load() {
  const mine = loadTurn.next()
  busy.value = true; error.value = ''
  try {
    const r = await get<HQFinance>(`/hq/${hq.value.merchant_id}/finance?${query.value}`)
    if (mine()) data.value = r
  } catch (e) { if (mine()) error.value = hqError(e) }
  if (mine()) busy.value = false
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

// a row opens the store's own page, where the person has a role there
const myRole = (id: number) => session.user?.roles.find(r => r.branch_id === id && r.role !== 'staff')
function open(id: number, page: string) { const r = myRole(id); if (r) enterStore(r, page) }
</script>

<template>
  <div class="ox warm">
  <div class="page ox-page" data-testid="hq-finance">
    <div class="ox-head">
      <div><h1>{{ t('ls.fn.title') }}</h1><p class="ox-sub">{{ t('ls.fn.sub') }}</p></div>
      <div class="ox-acts">
        <div class="ox-chips">
          <button v-for="p in (['today', 'yesterday', 'week', 'month', 'custom'] as const)" :key="p" :class="{ on: period === p }" :data-period="p" @click="period = p">{{ p === 'custom' ? t('ls.fn.custom') : t('ls.p.' + p) }}</button>
        </div>
        <a class="btn" data-testid="hq-finance-export" :href="exportHref" download>{{ t('ls.fn.export') }}</a>
      </div>
    </div>
    <div v-if="error" class="banner bad">{{ error }}</div>
    <div class="ox-tools">
      <template v-if="period === 'custom'">
        <input v-model="from" type="date" data-testid="hq-finance-from" :aria-label="t('ls.fn.custom')" /> – <input v-model="to" type="date" data-testid="hq-finance-to" :aria-label="t('ls.fn.custom')" />
      </template>
      <select v-if="groups.length" v-model.number="group" data-testid="hq-finance-group" :aria-label="t('ls.h.all_stores')">
        <option :value="0">{{ t('ls.h.all_stores') }}</option>
        <option v-for="g in groups" :key="g.id" :value="g.id">{{ g.name }}</option>
      </select>
      <span class="grow"></span>
      <div v-if="currencies.length > 1" class="hq-seg cur" data-testid="hq-finance-cur">
        <button v-for="s in data?.sums ?? []" :key="s.currency" :class="{ on: cur === s.currency }" @click="cur = s.currency">{{ t('ls.fn.cur_n', { cur: s.currency, n: s.stores }) }}</button>
      </div>
    </div>
    <div class="ox-chips hq-fin-pick" data-testid="hq-finance-stores">
      <span class="small muted">{{ t('ls.fn.stores') }}</span>
      <button :class="{ on: !picked.length }" @click="picked = []">{{ t('ls.fn.all') }}</button>
      <button v-for="s in stores" :key="s.id" :class="{ on: picked.includes(s.id) }" :data-store="s.id" @click="togglePick(s.id)">{{ s.name }}</button>
    </div>

    <section class="ox-panel flush" data-testid="hq-finance-recon">
      <div class="ox-panel-h pad"><h2>{{ t('ls.fn.recon') }}</h2><span class="small muted">{{ t('ls.fn.recon_hint') }}</span></div>
      <div class="ox-scroll">
        <table class="data hq-fin">
          <thead><tr><th>{{ t('ls.fn.col.store') }}</th><th class="num">{{ t('ls.fn.col.total') }}</th><th class="num">{{ t('ls.fn.col.count') }}</th>
            <th class="num">{{ t('ls.fn.col.avg') }}</th><th class="num">{{ t('ls.fn.col.disc_hq') }}</th><th class="num">{{ t('ls.fn.col.disc_store') }}</th><th class="num">{{ t('ls.fn.col.refunds') }}</th>
            <th class="num">{{ t('ls.fn.col.net') }}</th><th class="num">{{ t('ls.fn.col.commission') }}</th><th class="num">{{ t('ls.fn.col.stored_in') }}</th>
            <th class="num">{{ t('ls.fn.col.stored_spent') }}</th></tr></thead>
          <tbody>
            <tr v-if="data && !rows.length"><td colspan="11" class="ox-empty">{{ t('ls.fn.empty') }}</td></tr>
            <tr v-for="s in rows" :key="s.branch_id" :data-store="s.branch_id" :class="{ link: !!myRole(s.branch_id) }" :title="myRole(s.branch_id) ? t('ls.fn.open') : ''" @click="open(s.branch_id, '/merchant/reconcile')">
              <td><div class="hq-store"><span class="mk" :style="{ background: markColor(s.branch_id) }">{{ mark(s.name) }}</span><span><b>{{ s.name }}</b>
                <small v-if="s.recon.problems" class="warn">{{ t('ls.fn.problems', { n: s.recon.problems }) }}</small></span></div></td>
              <td class="num" data-f="total">{{ m(s.recon.total) }}</td><td class="num" data-f="count">{{ s.recon.count }}</td><td class="num">{{ avg(s.recon) }}</td>
              <td class="num" data-f="disc_hq">{{ m(s.recon.hq_discounts) }}</td><td class="num" data-f="disc_store">{{ m(s.recon.discounts - s.recon.hq_discounts) }}</td><td class="num">{{ m(s.recon.refunds) }}</td><td class="num">{{ m(s.recon.net) }}</td>
              <td class="num">{{ m(s.recon.commission) }}</td><td class="num">{{ m(s.recon.stored_in) }}</td><td class="num">{{ m(s.recon.stored_spent) }}</td>
            </tr>
          </tbody>
          <tfoot v-if="sum">
            <tr class="sum" data-testid="hq-finance-sum"><td><b>{{ t('ls.fn.sum', { n: sum.stores }) }}</b></td>
              <td class="num" data-f="total">{{ m(sum.recon.total) }}</td><td class="num" data-f="count">{{ sum.recon.count }}</td><td class="num">{{ avg(sum.recon) }}</td>
              <td class="num" data-f="disc_hq">{{ m(sum.recon.hq_discounts) }}</td><td class="num" data-f="disc_store">{{ m(sum.recon.discounts - sum.recon.hq_discounts) }}</td><td class="num">{{ m(sum.recon.refunds) }}</td><td class="num">{{ m(sum.recon.net) }}</td>
              <td class="num">{{ m(sum.recon.commission) }}</td><td class="num">{{ m(sum.recon.stored_in) }}</td><td class="num">{{ m(sum.recon.stored_spent) }}</td></tr>
          </tfoot>
        </table>
      </div>
      <p class="small muted pad hq-disc-note" data-testid="hq-disc-note">{{ t('ls.fn.disc_note') }}</p>
    </section>

    <div class="hq-fin-two">
      <section class="ox-panel flush" data-testid="hq-finance-bill">
        <div class="ox-panel-h pad"><h2>{{ t('ls.fn.bill') }}</h2><span class="small muted">{{ t('ls.fn.bill_hint') }}</span></div>
        <div class="ox-scroll">
          <table class="data hq-fin">
            <thead><tr><th>{{ t('ls.fn.col.store') }}</th><th class="num">{{ t('ls.fn.col.done') }}</th><th class="num">{{ t('ls.fn.col.food') }}</th>
              <th class="num">{{ t('ls.fn.col.store_disc') }}</th><th class="num">{{ t('ls.fn.col.platform_disc') }}</th><th class="num">{{ t('ls.fn.col.paid') }}</th>
              <th class="num">{{ t('ls.fn.col.takings') }}</th></tr></thead>
            <tbody>
              <tr v-for="s in rows" :key="s.branch_id" :data-store="s.branch_id" :class="{ link: !!myRole(s.branch_id) }" @click="open(s.branch_id, '/merchant/bills')">
                <td>{{ s.name }}</td><td class="num">{{ s.bill.orders }}</td><td class="num">{{ m(s.bill.food) }}</td><td class="num">{{ m(s.bill.merchant_discount) }}</td>
                <td class="num">{{ m(s.bill.platform_discount) }}</td><td class="num">{{ m(s.bill.paid) }}</td><td class="num">{{ m(s.bill.takings) }}</td></tr>
            </tbody>
            <tfoot v-if="sum">
              <tr class="sum"><td><b>{{ t('ls.fn.sum', { n: sum.stores }) }}</b></td><td class="num">{{ sum.bill.orders }}</td><td class="num">{{ m(sum.bill.food) }}</td>
                <td class="num">{{ m(sum.bill.merchant_discount) }}</td><td class="num">{{ m(sum.bill.platform_discount) }}</td><td class="num">{{ m(sum.bill.paid) }}</td>
                <td class="num">{{ m(sum.bill.takings) }}</td></tr>
            </tfoot>
          </table>
        </div>
      </section>
      <section class="ox-panel" data-testid="hq-finance-methods">
        <div class="ox-panel-h"><h2>{{ t('ls.fn.methods') }}</h2></div>
        <div v-for="x in sum?.methods ?? []" :key="x.pay_type + x.name" class="row between hq-fin-m" :data-pay="x.pay_type">
          <span>{{ t('ls.fn.pt.' + x.pay_type) }}<small v-if="x.name" class="muted"> · {{ x.name }}</small></span>
          <span><small class="muted">{{ x.count }} · </small><b>{{ m(x.amount) }}</b></span>
        </div>
        <div v-if="sum" class="row between hq-fin-m total"><span>{{ t('ls.fn.sum', { n: sum.stores }) }}</span><b>{{ m(sum.recon.total) }}</b></div>
      </section>
    </div>
    <p class="small muted">{{ t('ls.fn.note') }}</p>
  </div>
  </div>
</template>

<style>
.hq-disc-note { margin: 0; padding: 8px 14px 12px; }
.hq-fin th, .hq-fin td { white-space: nowrap; }
.hq-fin .num { text-align: end; }
.hq-fin tr.link { cursor: pointer; }
.hq-fin tr.link:hover td { background: #fbf5ec; }
.hq-fin tfoot tr.sum td { background: #fbf3e6; font-weight: 700; border-top: 2px solid var(--line); }
.hq-fin .hq-store { display: flex; align-items: center; gap: 10px; }
.hq-fin .hq-store > span:last-child { display: grid; }
.hq-fin small.warn { color: #b45309; }
.ox-panel-h.pad { padding: 14px 14px 0; }
.hq-fin-pick { margin: -4px 0 12px; }
.hq-fin-two { display: grid; grid-template-columns: minmax(0, 1.6fr) minmax(260px, 1fr); gap: 14px; align-items: start; margin: 14px 0; }
.hq-fin-two .ox-panel { margin: 0; }
@media (max-width: 1000px) { .hq-fin-two { grid-template-columns: 1fr; } }
.hq-fin-m { padding: 7px 0; border-top: 1px solid var(--line); }
.hq-fin-m.total { font-weight: 700; border-top: 2px solid var(--line); }
.hq-seg.cur { width: auto; margin: 0; }
.hq-seg.cur button { flex: none; padding: 6px 12px; }
</style>
