<script setup lang="ts">
import '../cash'
// Reconciliation (docs/CHECKOUT_DISCOUNT_DESIGN.md §8): what came in by payment
// method, the owner's check of each online payment against the wallet or bank
// app, the cash counted in the drawer, and who gave which discounts.
import { computed, onMounted, reactive, ref, watch } from 'vue'
import '../officeStrings'
import { useRoute, useRouter } from 'vue-router'
import { api, get } from '../api'
import { latest } from '../retry'
import '../bills'
import './parcel/parcelAftersale'
import '../dispatch'
import '../deliveryFail'
import { channelName, pctText } from '../checkout'
import { locale, money, pick, t, toMinor } from '../i18n'
import { can, session } from '../session'
import ReconFees from './ReconFees.vue'
import type { PayChannel } from '../types'
import '../orderKind'
import { addDays, addMonths, clock, dayOf, monthEnd, monthStart } from './staff/time'
import ReconPlatforms, { type ReconPlatform, type ReconType } from './ReconPlatforms.vue'
import { platformName } from '../platforms'
import { brandsHere, multiBrand, useBrandPick } from '../brands'
import BrandSeg from './brands/BrandSeg.vue'
import '../stored'
import { suppliersBack, suppliersPaid, type ReconSuppliers } from '../stockPay'
import '../packs'
import './service/classStrings'
import '../workShifts'
import '../overpaid'
import '../hqPromos'
import './request/moneyStrings'
import '../riderFloat'
import '../change'

interface Row { pay_type: string; channel_id: number; platform_id: number; name: string; names: Record<string, string>; count: number; amount: number
  dine: number; takeaway: number; ok: number; problem: number; unchecked: number }
interface CashCount { day: string; expected: number; counted: number; note: string; counted_by: string; at: string }
interface Summary { timezone: string; from: string; to: string; currency: string; count: number; total: number; rows: Row[]; problems: number
  // of total, what failed deliveries closed on the customer's side kept (SB4)
  fail_kept?: number
  cash: { counter: number; rider_collected: number; rider_returned: number; rider_earlier?: number; rider_pending: number; refunded: number; expected: number; top_up?: number; late_cash?: number; waived?: number; rider_short?: number
    stored_in?: number; stored_out?: number; overpaid?: number; courier_over?: number; courier_fee?: number; packs_in?: number; packs_out?: number; tips?: number; claims_out?: number
    staff_out?: number; staff_in?: number; supplier_out?: number; supplier_in?: number
    // the riders' change float (LQ8): out of the drawer, back into it; what is out now and short, of any day
    float_out?: number; float_in?: number; float_owed?: number
    // change customers had put into their balances at the door (LQ16): what riders took of it in the period, what
    // of that is not handed in yet, what they handed in. The customers' money, no takings.
    change_taken?: number; change_count?: number; change_pending?: number; change_in?: number }
  floats?: { rider_id: number; name: string; out: number; gap: number }[]
  // money between the store and its staff (docs/PRICING_CHECK.md P7), the whole store only: the drawer's cash counts
  staff?: { count: number; cash_out: number; cash_back: number; cash_in: number; bank_out: number; bank_in: number; owner_out: number; owner_in: number
    supplier_count: number; supplier_cash: number; supplier_back: number; supplier_bank: number; supplier_owner: number }
  // paid for the goods taken in (库存进货付款, KC15), the whole store only
  suppliers?: ReconSuppliers
  // paid in advance beyond what the orders came to, and what of it went back (docs/PRICING_CHECK.md P6): no takings
  // courier_*: what outside couriers handed over beyond what their orders came to, and what went back to them (PS12)
  overpaid?: { in: number; cash_in: number; out: number; cash_out: number; owed: number; owed_orders: number
    courier_in?: number; courier_out?: number; courier_owed?: number; courier_owed_orders?: number }
  refunds: { count: number; total: number; cash: number; to_credit?: number; to_stored?: number }; net: number
  stored?: { count: number; paid: number; bonus: number; cash: number; card: number; online: number; revoked: number; revoked_cash: number; revoked_bonus: number
    spent_principal: number; spent_bonus: number; cashouts: number; paid_out: number; cash_out?: number; cashout_cash: number; clawback: number
    // change of deliveries paid at the door that customers kept as stored value (no top-up, no bonus on it)
    change_in?: number; change_count?: number }
  // session cards (BK6) and tips (G8) of service orders, apart from the takings
  packs?: { sold: number; sold_paid: number; cash: number; card: number; online: number; orders: number; paid: number; principal: number; discount: number
    refunds: number; paid_out: number; paid_cash: number; kept: number; returned: number
    // uses late cancels and missed classes took (课包违约, not takings), and those given back
    forfeits?: number; forfeit_amount?: number; unforfeits?: number; unforfeit_amount?: number }
  tips?: { count: number; total: number; cash: number; card: number; online: number; refunded: number; refunded_cash: number
    by_staff: { staff_id: number | null; name: string; count: number; amount: number; refunded?: number }[] }
  // parcel claims paid (JY12): into balances (not cash), outside the app, and balance payments turned into cash
  claims?: { count: number; to_balance: number; offline: number; offline_cash: number; revoked: number; revoked_cash: number; total: number }
  // outside couriers' fees, for reference only: in no total (docs/DISPATCH_DESIGN.md PS5)
  couriers?: { count: number; fee: number }
  discounts: { promotion: number; coupon: number; staff: number; round_off: number; cash_round?: number; platform_merchant: number; platform_subsidy: number; total: number; hq?: number }
  cash_count: CashCount | null; shift_counts?: { shifts: number; expected: number; counted: number }; platforms: ReconPlatform[]; types: ReconType[]
  whole: boolean; brands: { brand_id: number; name: string; code: string; count: number; amount: number; refunds: number; platform: number; commission: number }[] }
interface Payment { order_id: number; public_no: string; paid_at: string; service_type: string; table_name: string; channel_id: number
  method: string; names: Record<string, string>; amount: number; overpaid?: number; staff: string; status: '' | 'ok' | 'problem'; note: string; checked_by: string; checked_at: string | null }
interface Entry { order_id: number; public_no: string; at: string; service_type: string; table_name: string; percent_bp: number; mode: string
  staff: number; round_off: number; total: number; reason: string; by: string; approved_by: string }
interface DiscLog { entries: Entry[]; by_staff: { staff_id: number | null; name: string; count: number; amount: number }[]
  by_promo: { id: number; name: string; name_en: string; scope: string; count: number; amount: number }[] }

const route = useRoute(), router = useRouter()
const bid = session.branchId!
const tz = ref('Asia/Manila')
const today = computed(() => dayOf(Date.now(), tz.value))
type Preset = 'today' | 'yesterday' | 'week' | 'month' | 'last_month' | 'custom'
const preset = ref<Preset>('today')
const from = ref(''), to = ref('')
type Tab = 'sum' | 'online' | 'disc'
const tab = computed<Tab>(() => route.query.tab === 'online' || route.query.tab === 'disc' ? route.query.tab : 'sum')
const setTab = (k: Tab) => router.replace({ query: k === 'sum' ? {} : { tab: k } })
const error = ref('')
const sum = ref<Summary | null>(null)
const pays = ref<Payment[] | null>(null)
const disc = ref<DiscLog | null>(null)
const filt = reactive({ channel: 0, status: '' })

function choose(p: Preset) {
  const d = today.value
  preset.value = p
  if (p === 'today') { from.value = to.value = d }
  else if (p === 'yesterday') { from.value = to.value = addDays(d, -1) }
  else if (p === 'week') { from.value = addDays(d, -6); to.value = d }
  else if (p === 'month') { from.value = monthStart(d); to.value = d }
  else if (p === 'last_month') { from.value = addMonths(d, -1); to.value = monthEnd(addMonths(d, -1)) }
}
// one brand, or every brand together (docs/MULTI_BRAND_DESIGN.md §12)
const { pick: brandPick } = useBrandPick('reconcile', brandsHere, true)
const q = () => `from=${from.value}&to=${to.value}` + (brandPick.value ? `&brand=${brandPick.value}` : '')
// Only the last read counts: an answer for the day picked before must not
// land on the day picked now, and the cash count is saved for the day the
// form shows (CODEX_REVIEW_979ad91 M1).
const reads = latest()
async function load() {
  if (!from.value || !to.value || from.value > to.value) return
  const fresh = reads.next()
  error.value = ''
  try {
    const s = await get<Summary>(`/merchant/branches/${bid}/reconcile?${q()}`)
    if (!fresh()) return
    if (s.timezone !== tz.value) {
      tz.value = s.timezone
      // the store's days: read again only when they are other days; the same
      // days, this answer stands (review 58fcf7d M15: else the page stayed empty)
      const asked = q()
      if (preset.value !== 'custom') { choose(preset.value); if (q() !== asked) return }
    }
    sum.value = s
    // the count box takes the saved count of the day shown, unless a count
    // for this same day is being typed and is not saved yet: reading the page
    // again (after ticking a payment, say) leaves it (review 5b80f72 F03-23)
    const day = s.from === s.to ? s.from : ''
    const typing = day === countDay.value && (count.text !== filled.text || count.note !== filled.note)
    countDay.value = day
    if (!typing) {
      filled = { text: s.cash_count ? String(s.cash_count.counted / 100) : '', note: s.cash_count?.note ?? '' }
      Object.assign(count, filled)
    }
    if (tab.value === 'online') await loadOnline()
    if (tab.value === 'disc') {
      const d = await get<DiscLog>(`/merchant/branches/${bid}/reconcile/discounts?${q()}`)
      if (fresh()) disc.value = d
    }
  } catch (e) { if (fresh()) error.value = (e as Error).message }
}
const onlineReads = latest()
async function loadOnline() {
  const fresh = onlineReads.next()
  const l = (await get<{ payments: Payment[] }>(`/merchant/branches/${bid}/reconcile/online?${q()}&channel=${filt.channel}&status=${filt.status}`)).payments
  if (fresh()) pays.value = l
}
onMounted(() => { choose('today') }) // the days set, the watch below reads them
watch([from, to, tab, brandPick], () => { void load() })
watch(filt, () => { void loadOnline().catch(e => (error.value = (e as Error).message)) })

const cur = computed(() => sum.value?.currency ?? 'PHP')
const m = (v: number) => money(v, cur.value)
const exportHref = computed(() => `/api/v1/merchant/branches/${bid}/reconcile?${q()}&format=xlsx&lang=${locale.value}`)
const asChannel = (x: { name: string; names: Record<string, string> }) => channelName({ name: x.name, names: x.names } as PayChannel)
const rowName = (r: Row) => r.pay_type === 'online' ? `${t('ck.pt.online')} · ${asChannel(r)}`
  : r.pay_type === 'platform' ? `${t('ck.pt.platform')} · ${platformName(r)}` : t('ck.pt.' + r.pay_type)
const onlineRows = computed(() => (sum.value?.rows ?? []).filter(r => r.pay_type === 'online'))
const when = (iso: string) => `${dayOf(iso, tz.value).slice(5)} ${clock(iso, tz.value)}`
const where = (x: { service_type: string; table_name: string }) => x.service_type === 'dine_in' ? t('rc.table', { t: x.table_name }) : t('bl.' + x.service_type)

// ---- online payments: checked one by one ----
const writing = ref<number | null>(null)
const badNote = ref('')
async function mark(ids: number[], status: '' | 'ok' | 'problem', note = '') {
  error.value = ''
  try {
    await api('PUT', `/merchant/branches/${bid}/reconcile/checks`, { order_ids: ids, status, note })
    writing.value = null; badNote.value = ''
    await load()
  } catch (e) { error.value = (e as Error).message }
}
const unchecked = computed(() => (pays.value ?? []).filter(p => !p.status).map(p => p.order_id))

// ---- the cash count (one day) ----
const count = reactive({ text: '', note: '', busy: false })
// the day the form was filled in for
const countDay = ref('')
// what the box was last filled with from the server, to tell a count being typed
let filled = { text: '', note: '' }
// the count typed, or null while it is nothing or not an amount: no difference is shown then, and nothing saved
const counted = computed(() => count.text.trim() === '' || !isFinite(Number(count.text)) || Number(count.text) < 0 ? null : toMinor(count.text))
async function saveCount() {
  if (counted.value == null || !countDay.value || countDay.value !== from.value || from.value !== to.value) return
  count.busy = true; error.value = ''
  try {
    await api('PUT', `/merchant/branches/${bid}/reconcile/cash-count`, { day: countDay.value, counted: counted.value, note: count.note })
    filled = { text: count.text, note: count.note }
    await load()
  } catch (e) { error.value = (e as Error).message }
  count.busy = false
}
const diffText = (d: number) => (d > 0 ? '+' : d < 0 ? '−' : '') + money(Math.abs(d), cur.value)

const kindText = (e: Entry) => [e.percent_bp ? pctText(e.percent_bp) : '', e.mode === 'round' ? t('ck.round_off') : '',
  e.mode === 'set_total' ? (e.total === 0 ? t('ck.free') : t('ck.adj_set')) : ''].filter(Boolean).join(' + ')
</script>

<template>
  <div class="ox warm">
  <div class="page ox-page rc" data-testid="reconcile">
    <div class="ox-head">
      <div><h1>{{ t('rc.nav') }}</h1><p class="ox-sub">{{ t('ox.rc.sub') }}</p></div>
      <div class="ox-acts"><router-link class="btn" to="/merchant/cash">{{ t('cash') }}</router-link><a data-help="rc-export" class="btn" data-testid="rc-export" :href="exportHref" download>{{ t('rc.export') }}</a></div>
    </div>
    <div class="ox-tabs" role="tablist">
      <button type="button" role="tab" :class="{ on: tab === 'sum' }" data-testid="rc-tab-sum" @click="setTab('sum')">{{ t('rc.tab_sum') }}</button>
      <button data-help="rc-online" type="button" role="tab" :class="{ on: tab === 'online' }" data-testid="rc-tab-online" @click="setTab('online')">{{ t('rc.tab_online') }}
        <span v-if="sum?.problems" class="badge bad">{{ sum.problems }}</span></button>
      <button type="button" role="tab" :class="{ on: tab === 'disc' }" data-testid="rc-tab-disc" @click="setTab('disc')">{{ t('rc.tab_disc') }}</button>
    </div>
    <div class="ox-tools ox-chips" style="margin:0">
      <button v-for="p in (['today', 'yesterday', 'week', 'month', 'last_month', 'custom'] as Preset[])" :key="p" :class="{ on: preset === p }"
        :data-preset="p" @click="p === 'custom' ? preset = 'custom' : choose(p)">{{ t('bl.p.' + p) }}</button>
      <span v-if="preset === 'custom'" class="custom"><input v-model="from" type="date" :max="to"> ~ <input v-model="to" type="date" :min="from" :max="today"></span>
    </div>
    <div v-if="multiBrand()" class="ox-tools" style="margin:0"><BrandSeg v-model="brandPick" :brands="brandsHere()" all data-testid="rc-brand" /></div>
    <div v-if="error" class="banner bad">{{ error }}</div>
    <div v-if="sum?.problems" class="banner bad" data-testid="rc-problems">{{ t('rc.c.problems', { n: sum.problems }) }}
      <a href="#" @click.prevent="setTab('online'); filt.status = 'problem'">›</a></div>

    <!-- takings -->
    <template v-if="tab === 'sum' && sum">
      <p class="muted small" style="margin:0">{{ t('rc.hint') }}</p>
      <div class="ox-stats" data-testid="rc-cards">
        <div class="ox-stat"><span class="l">{{ t('rc.c.total') }}</span><b class="v red" data-testid="rc-total">{{ m(sum.total) }}</b><small class="s">{{ t('rc.c.count', { n: sum.count }) }}</small>
          <small v-if="sum.fail_kept" class="s" data-testid="rc-fail-kept">{{ t('sb.rc.kept', { v: m(sum.fail_kept) }) }}</small></div>
        <div v-for="r in sum.rows" :key="r.pay_type + r.channel_id + '-' + r.platform_id" class="ox-stat"><span class="l">{{ rowName(r) }}</span><b class="v">{{ m(r.amount) }}</b>
          <small class="s">{{ t('rc.c.count', { n: r.count }) }}</small></div>
        <div class="ox-stat"><span class="l">{{ t('rc.c.discount') }}</span><b class="v neg">{{ m(sum.discounts.total) }}</b>
          <small class="s">{{ t('rc.d.promo') }} {{ m(sum.discounts.promotion) }} · {{ t('rc.d.staff') }} {{ m(sum.discounts.staff) }} · {{ t('rc.d.round') }} {{ m(sum.discounts.round_off) }}<template v-if="sum.discounts.cash_round">
            · <span data-testid="rc-cash-round">{{ t('cc.rc') }} {{ m(sum.discounts.cash_round) }}</span></template><template v-if="sum.discounts.platform_merchant">
            · {{ t('po.merchant') }} {{ m(sum.discounts.platform_merchant) }}</template></small>
          <small v-if="sum.discounts.hq" class="s" data-testid="rc-hq-part">{{ t('ls.rc.hq_part', { m: m(sum.discounts.hq) }) }}</small></div>
        <div v-if="sum.refunds.count" class="ox-stat" data-testid="rc-refunds"><span class="l">{{ t('rc.c.refunds') }}</span><b class="v neg">-{{ m(sum.refunds.total) }}</b>
          <small class="s">{{ t('rc.c.count', { n: sum.refunds.count }) }} · {{ t('rc.c.net', { v: m(sum.net) }) }}</small>
          <small v-if="sum.refunds.to_credit" class="s" data-testid="rc-to-credit">{{ t('rc.c.to_credit', { v: m(sum.refunds.to_credit) }) }}</small>
          <small v-if="sum.refunds.to_stored" class="s" data-testid="rc-to-stored">{{ t('sv.rc.to_stored', { v: m(sum.refunds.to_stored) }) }}</small></div>
        <div v-if="sum.stored && (sum.stored.count || sum.stored.cashouts || sum.stored.change_count || sum.stored.spent_principal + sum.stored.spent_bonus)" class="ox-stat" data-testid="rc-stored">
          <span class="l">{{ t('sv.rc.title') }} · {{ t('sv.rc.topups', { n: sum.stored.count }) }}</span><b class="v">{{ m(sum.stored.paid - sum.stored.revoked) }}</b>
          <small class="s">{{ t('ck.pt.cash') }} {{ m(sum.stored.cash) }} · {{ t('ck.pt.card') }} {{ m(sum.stored.card) }} · {{ t('ck.pt.online') }} {{ m(sum.stored.online) }}<template v-if="sum.stored.revoked">
            · {{ t('sv.rc.revoked') }} -{{ m(sum.stored.revoked) }}</template></small>
          <small class="s">{{ t('sv.rc.given') }} {{ m(sum.stored.bonus - sum.stored.revoked_bonus) }} · {{ t('sv.rc.spent') }} {{ t('sv.rc.spent_s', { p: m(sum.stored.spent_principal), b: m(sum.stored.spent_bonus) }) }}</small>
          <small v-if="sum.stored.change_count" class="s" data-testid="rc-stored-change">{{ t('zl.rc.stored') }} {{ m(sum.stored.change_in ?? 0) }} · {{ sum.stored.change_count }}</small>
          <small v-if="sum.stored.cashouts" class="s">{{ t('sv.rc.cashouts', { n: sum.stored.cashouts }) }} -{{ m(sum.stored.paid_out) }}<template v-if="sum.stored.clawback"> · {{ t('sv.rc.clawback', { v: m(sum.stored.clawback) }) }}</template></small>
          <small class="s muted">{{ t('sv.rc.hint') }}</small></div>
        <div v-if="sum.packs && (sum.packs.sold || sum.packs.orders || sum.packs.refunds || sum.packs.forfeits || sum.packs.unforfeits)" class="ox-stat" data-testid="rc-packs">
          <span class="l">{{ t('pk.title') }} · {{ t('pk.rc.sold', { n: sum.packs.sold }) }}</span><b class="v">{{ m(sum.packs.sold_paid - sum.packs.paid_out) }}</b>
          <small class="s">{{ t('ck.pt.cash') }} {{ m(sum.packs.cash) }} · {{ t('ck.pt.card') }} {{ m(sum.packs.card) }} · {{ t('ck.pt.online') }} {{ m(sum.packs.online) }}</small>
          <small class="s" data-testid="rc-packs-used">{{ t('pk.rc.used', { n: sum.packs.orders, v: m(sum.packs.paid), p: m(sum.packs.principal), d: m(sum.packs.discount) }) }}</small>
          <small v-if="sum.packs.refunds" class="s">{{ t('pk.rc.back', { n: sum.packs.refunds, v: m(sum.packs.paid_out), k: m(sum.packs.kept) }) }}</small>
          <small v-if="sum.packs.returned" class="s">{{ t('pk.rc.returned', { v: m(sum.packs.returned) }) }}</small>
          <small v-if="sum.packs.forfeits || sum.packs.unforfeits" class="s" data-testid="rc-packs-forfeits">{{ t('cl.rc.forfeits', { n: sum.packs.forfeits ?? 0, v: m(sum.packs.forfeit_amount ?? 0) }) }}<template v-if="sum.packs.unforfeits"> · {{ t('cl.rc.unforfeits', { n: sum.packs.unforfeits, v: m(sum.packs.unforfeit_amount ?? 0) }) }}</template></small>
          <small class="s muted">{{ t('pk.rc.hint') }}</small></div>
        <div v-if="sum.tips && (sum.tips.count || sum.tips.refunded)" class="ox-stat" data-testid="rc-tips">
          <span class="l">{{ t('pk.rc.tips', { n: sum.tips.count }) }}</span><b class="v">{{ m(sum.tips.total - sum.tips.refunded) }}</b>
          <small class="s">{{ t('ck.pt.cash') }} {{ m(sum.tips.cash) }} · {{ t('ck.pt.card') }} {{ m(sum.tips.card) }} · {{ t('ck.pt.online') }} {{ m(sum.tips.online) }}<template v-if="sum.tips.refunded">
            · {{ t('tip.refunded') }} -{{ m(sum.tips.refunded) }}</template></small>
          <small class="s" data-testid="rc-tips-staff">{{ sum.tips.by_staff.map(x => `${x.name} ${m(x.amount)}` + (x.refunded ? `（${t('tip.refunded')} -${m(x.refunded)}）` : '')).join(' · ') }}</small>
          <small class="s muted">{{ t('pk.rc.tips_hint') }}</small></div>
        <div v-if="sum.suppliers?.count" class="ox-stat" data-testid="rc-stock-pay">
          <span class="l">{{ t('kc.pr.title') }}</span><b class="v">{{ m(suppliersPaid(sum.suppliers)) }}</b>
          <small class="s">{{ t('kc.pr.n', { n: sum.suppliers.count }) }} · {{ t('kc.pr.cash') }} <span data-testid="rc-stock-pay-cash">{{ m(sum.suppliers.pay_cash - sum.suppliers.pay_back) }}</span>
            · {{ t('kc.pr.bank') }} {{ m(sum.suppliers.pay_bank) }} · {{ t('kc.pr.owner') }} {{ m(sum.suppliers.pay_owner) }}</small>
          <small v-if="suppliersBack(sum.suppliers) || sum.suppliers.discount" class="s">{{ t('kc.pr.back') }} {{ m(suppliersBack(sum.suppliers)) }}
            · {{ t('kc.pr.off') }} {{ m(sum.suppliers.discount) }}</small>
          <router-link class="small" to="/merchant/stock/buy?v=dues">{{ t('kc.pr.see') }} ›</router-link>
        </div>
        <div v-if="sum.staff && (sum.staff.count || sum.staff.supplier_count)" class="ox-stat" data-testid="rc-staff">
          <span class="l">{{ t('jc.r.staff') }}</span><b class="v">{{ m(sum.staff.cash_out + sum.staff.bank_out + sum.staff.owner_out - sum.staff.cash_back) }}</b>
          <small class="s">{{ t('jc.r.cash_out') }} {{ m(sum.staff.cash_out) }}<template v-if="sum.staff.cash_back"> · {{ t('jc.r.cash_back') }} {{ m(sum.staff.cash_back) }}</template>
            <template v-if="sum.staff.cash_in"> · {{ t('jc.r.cash_in') }} {{ m(sum.staff.cash_in) }}</template></small>
          <small v-if="sum.staff.bank_out || sum.staff.bank_in || sum.staff.owner_out || sum.staff.owner_in" class="s">{{ t('jc.r.bank_out') }} {{ m(sum.staff.bank_out) }}
            · {{ t('jc.r.bank_in') }} {{ m(sum.staff.bank_in) }} · {{ t('jc.r.owner_out') }} {{ m(sum.staff.owner_out) }} · {{ t('jc.r.owner_in') }} {{ m(sum.staff.owner_in) }}</small>
          <small v-if="sum.staff.supplier_count" class="s" data-testid="rc-supplier">{{ t('jc.r.supplier', { n: sum.staff.supplier_count }) }} {{ m(sum.staff.supplier_cash - sum.staff.supplier_back + sum.staff.supplier_bank + sum.staff.supplier_owner) }}
            · {{ t('jc.way.cash') }} {{ m(sum.staff.supplier_cash - sum.staff.supplier_back) }} · {{ t('jc.way.bank') }} {{ m(sum.staff.supplier_bank) }} · {{ t('jc.way.owner') }} {{ m(sum.staff.supplier_owner) }}</small>
          <small class="s muted">{{ t('jc.r.staff_hint') }}</small></div>
        <div v-if="sum.claims && (sum.claims.count || sum.claims.revoked)" class="ox-stat" data-testid="rc-claims">
          <span class="l">{{ t('jy.r.claims') }} · {{ t('jy.r.claims_n', { n: sum.claims.count }) }}</span><b class="v">{{ m(sum.claims.total) }}</b>
          <small class="s">{{ t('jy.r.claims_balance') }} {{ m(sum.claims.to_balance) }} · {{ t('jy.r.claims_offline') }} {{ m(sum.claims.offline) }}</small>
          <small v-if="sum.claims.revoked" class="s">{{ t('jy.r.claims_revoked') }} {{ m(sum.claims.revoked) }}</small></div>
        <div v-if="sum.couriers && sum.couriers.count" class="ox-stat" data-testid="rc-couriers">
          <span class="l">{{ t('dsp.recon.courier') }} · {{ t('dsp.recon.courier_n', { n: sum.couriers.count }) }}</span><b class="v">{{ m(sum.couriers.fee) }}</b>
          <small class="s">{{ t('dsp.recon.courier_hint') }}</small></div>
        <div v-if="sum.overpaid && (sum.overpaid.in || sum.overpaid.out || sum.overpaid.owed)" class="ox-stat" data-testid="rc-overpaid">
          <span class="l">{{ t('op.rc.title') }}</span><b class="v">{{ m(sum.overpaid.in - sum.overpaid.out) }}</b>
          <small class="s">{{ t('op.rc.in') }} {{ m(sum.overpaid.in) }} · {{ t('op.rc.out') }} -{{ m(sum.overpaid.out) }}</small>
          <small v-if="sum.overpaid.owed" class="s neg">{{ t('op.rc.owed', { s: m(sum.overpaid.owed), n: sum.overpaid.owed_orders }) }}</small></div>
        <div v-if="sum.overpaid && (sum.overpaid.courier_in || sum.overpaid.courier_out || sum.overpaid.courier_owed)" class="ox-stat" data-testid="rc-courier-over">
          <span class="l">{{ t('op.c.rc.title') }}</span><b class="v">{{ m((sum.overpaid.courier_in ?? 0) - (sum.overpaid.courier_out ?? 0)) }}</b>
          <small class="s">{{ t('op.c.rc.in') }} {{ m(sum.overpaid.courier_in ?? 0) }} · {{ t('op.c.rc.out') }} -{{ m(sum.overpaid.courier_out ?? 0) }}</small>
          <small v-if="sum.overpaid.courier_owed" class="s neg">{{ t('op.c.rc.owed', { s: m(sum.overpaid.courier_owed), n: sum.overpaid.courier_owed_orders ?? 0 }) }}</small></div>
      </div>
      <div class="cols">
        <div class="ox-panel ox-scroll">
          <table class="data" data-testid="rc-rows">
            <thead><tr><th>{{ t('rc.col.method') }}</th><th class="r">{{ t('rc.col.count') }}</th><th class="r">{{ t('rc.col.amount') }}</th>
              <th class="r">{{ t('rc.col.dine') }}</th><th class="r">{{ t('rc.col.takeaway') }}</th><th>{{ t('rc.col.check') }}</th></tr></thead>
            <tbody>
              <tr v-for="r in sum.rows" :key="r.pay_type + r.channel_id + '-' + r.platform_id" :data-method="r.pay_type === 'online' || r.pay_type === 'platform' ? r.name : r.pay_type">
                <td><b>{{ rowName(r) }}</b></td><td class="r">{{ r.count }}</td><td class="r"><b>{{ m(r.amount) }}</b></td>
                <td class="r">{{ m(r.dine) }}</td><td class="r">{{ m(r.takeaway) }}</td>
                <td class="small"><a v-if="r.pay_type === 'online'" href="#" :class="{ neg: r.problem }" @click.prevent="filt.channel = r.channel_id; filt.status = ''; setTab('online')">
                  {{ t('rc.check_n', { ok: r.ok, bad: r.problem, un: r.unchecked }) }}</a></td>
              </tr>
              <tr v-if="!sum.rows.length"><td colspan="6" class="muted">{{ t('rc.none') }}</td></tr>
            </tbody>
          </table>
        </div>
        <div v-if="!sum.whole" class="ox-panel stack" data-testid="rc-cash-store">
          <h2>{{ t('rc.cash') }}</h2>
          <p class="muted small" style="margin:0">{{ t('br.cash_store') }}</p>
          <button v-if="multiBrand() && brandPick" class="btn" @click="brandPick = 0">{{ t('br.all') }}</button>
        </div>
        <div v-else class="ox-panel stack">
          <h2>{{ t('rc.cash') }}</h2>
          <div class="kv"><span>{{ t('rc.cash_counter') }}</span><b>{{ m(sum.cash.counter) }}</b></div>
          <div class="kv"><span>{{ t('rc.cash_rider') }}</span><b>{{ m(sum.cash.rider_collected) }}</b></div>
          <div class="kv sub"><span>{{ t('rc.cash_pending') }}</span><span :class="{ neg: sum.cash.rider_pending }">{{ m(sum.cash.rider_pending) }}</span></div>
          <div v-if="sum.cash.rider_short" class="kv sub"><span>{{ t('rc.cash_short') }}</span><span class="neg" data-testid="rc-cash-short">{{ m(sum.cash.rider_short) }}</span></div>
          <div v-if="sum.cash.top_up" class="kv sub"><span>{{ t('rc.cash_top_up') }}</span><span data-testid="rc-cash-topup">{{ m(sum.cash.top_up) }}</span></div>
          <div v-if="sum.cash.late_cash" class="kv sub"><span>{{ t('rc.cash_late') }}</span><span>{{ m(sum.cash.late_cash) }}</span></div>
          <div v-if="sum.cash.waived" class="kv sub"><span>{{ t('rc.cash_waived') }}</span><span class="neg">{{ m(sum.cash.waived) }}</span></div>
          <div v-if="sum.cash.change_pending" class="kv sub"><span>{{ t('zl.rc.pending') }}</span><span class="neg" data-testid="rc-change-pending">{{ m(sum.cash.change_pending) }}</span></div>
          <!-- handed in on the day the store checked it, whenever it was taken in (rule P3, review 2e50bcc M02) -->
          <div class="kv"><span>{{ t('rc.cash_returned') }}</span><b data-testid="rc-cash-returned">{{ m(sum.cash.rider_returned + (sum.cash.change_in ?? 0)) }}</b></div>
          <template v-if="sum.cash.change_in">
            <div class="kv sub"><span>{{ t('zl.rc.orders') }}</span><span data-testid="rc-cash-orders">{{ m(sum.cash.rider_returned) }}</span></div>
            <div class="kv sub"><span>{{ t('zl.rc.change_in') }}</span><span data-testid="rc-change-in">{{ m(sum.cash.change_in) }}</span></div>
          </template>
          <div v-if="sum.cash.rider_earlier" class="kv sub"><span>{{ t('rc.cash_earlier') }}</span><span data-testid="rc-cash-earlier">{{ m(sum.cash.rider_earlier) }}</span></div>
          <div v-if="sum.cash.refunded" class="kv"><span>{{ t('rc.cash_refunded') }}</span><b class="neg" data-testid="rc-cash-refunded">-{{ m(sum.cash.refunded) }}</b></div>
          <div v-if="sum.cash.stored_in" class="kv"><span>{{ t('sv.rc.cash_in') }}</span><b data-testid="rc-stored-in">{{ m(sum.cash.stored_in) }}</b></div>
          <div v-if="sum.cash.stored_out" class="kv"><span>{{ t('sv.rc.cash_out') }}</span><b class="neg" data-testid="rc-stored-out">-{{ m(sum.cash.stored_out) }}</b></div>
          <div v-if="sum.cash.packs_in || sum.cash.packs_out" class="kv"><span>{{ t('pk.rc.cash') }}</span><b :class="{ neg: (sum.cash.packs_in ?? 0) < (sum.cash.packs_out ?? 0) }" data-testid="rc-cash-packs">{{ m((sum.cash.packs_in ?? 0) - (sum.cash.packs_out ?? 0)) }}</b></div>
          <div v-if="sum.cash.tips" class="kv"><span>{{ t('pk.rc.cash_tips') }}</span><b data-testid="rc-cash-tips">{{ m(sum.cash.tips) }}</b></div>
          <div v-if="sum.cash.claims_out" class="kv"><span>{{ t('jy.r.claims_cash') }}</span><b class="neg" data-testid="rc-cash-claims">-{{ m(sum.cash.claims_out) }}</b></div>
          <div v-if="sum.cash.staff_out" class="kv"><span>{{ t('jc.r.staff_out') }}</span><b class="neg" data-testid="rc-cash-staff-out">-{{ m(sum.cash.staff_out) }}</b></div>
          <div v-if="sum.cash.staff_in" class="kv"><span>{{ t('jc.r.staff_in') }}</span><b data-testid="rc-cash-staff-in">{{ m(sum.cash.staff_in) }}</b></div>
          <div v-if="sum.cash.supplier_out" class="kv"><span>{{ t('jc.r.supplier_out') }}</span><b class="neg" data-testid="rc-cash-supplier">-{{ m(sum.cash.supplier_out) }}</b></div>
          <div v-if="sum.cash.supplier_in" class="kv"><span>{{ t('kc.pr.supplier_in') }}</span><b data-testid="rc-cash-supplier-in">{{ m(sum.cash.supplier_in) }}</b></div>
          <div v-if="sum.cash.float_out" class="kv"><span>{{ t('rf.r.out') }}</span><b class="neg" data-testid="rc-cash-float-out">-{{ m(sum.cash.float_out) }}</b></div>
          <div v-if="sum.cash.float_in" class="kv"><span>{{ t('rf.r.in') }}</span><b data-testid="rc-cash-float-in">{{ m(sum.cash.float_in) }}</b></div>
          <div v-if="sum.floats?.length" class="kv sub" data-testid="rc-float-owed"><span>{{ t('rf.r.owed') }}</span>
            <span><template v-for="(f, i) in sum.floats" :key="f.rider_id">{{ i ? '，' : '' }}{{ f.name }}<template v-if="f.out"> {{ m(f.out) }}</template><template v-if="f.gap"> {{ t('rf.r.gap', { s: m(f.gap) }) }}</template></template></span></div>
          <div v-if="sum.cash.overpaid" class="kv"><span>{{ t('op.rc.cash') }}</span><b :class="{ neg: sum.cash.overpaid < 0 }" data-testid="rc-cash-overpaid">{{ m(sum.cash.overpaid) }}</b></div>
          <div v-if="sum.cash.courier_over" class="kv"><span>{{ t('op.c.rc.cash') }}</span><b :class="{ neg: sum.cash.courier_over < 0 }" data-testid="rc-cash-courier-over">{{ m(sum.cash.courier_over) }}</b></div>
          <!-- what the store paid outside couriers in cash at the counter, less what came back (PS13) -->
          <div v-if="sum.cash.courier_fee" class="kv"><span>{{ t('op.c.rc.fee_cash') }}</span><b :class="{ neg: sum.cash.courier_fee > 0 }" data-testid="rc-cash-courier-fee">{{ m(-sum.cash.courier_fee) }}</b></div>
          <router-link class="small" to="/merchant/cash">{{ t('rc.to_cash') }} ›</router-link>
          <h2 style="margin-top:8px">{{ t('rc.count') }}</h2>
          <template v-if="from === to">
            <p class="muted small" style="margin:0">{{ t('rc.count_hint') }}</p>
            <div class="kv"><span>{{ t('rc.expected') }}</span><b data-testid="rc-expected">{{ m(sum.cash.expected) }}</b></div>
            <label class="field" style="margin:4px 0 0"><span>{{ t('rc.counted') }}</span>
              <input v-model="count.text" inputmode="decimal" data-testid="rc-counted" /></label>
            <div v-if="counted != null" class="kv"><span>{{ t('rc.diff') }}</span>
              <b data-testid="rc-diff" :class="{ neg: counted !== sum.cash.expected }">{{ diffText(counted - sum.cash.expected) }}</b></div>
            <input v-model="count.note" maxlength="200" :placeholder="t('rc.count_note')" />
            <button class="btn primary" :disabled="counted == null || count.busy || countDay !== from" data-testid="rc-count-save" @click="saveCount">{{ t('rc.count_save') }}</button>
            <div v-if="sum.cash_count" class="muted small" data-testid="rc-counted-by">{{ t('rc.counted_by', { name: sum.cash_count.counted_by || t('rc.someone'), at: when(sum.cash_count.at) }) }}
              · {{ t('rc.counted') }} {{ m(sum.cash_count.counted) }} · {{ t('rc.diff') }} {{ diffText(sum.cash_count.counted - sum.cash_count.expected) }}</div>
            <div v-if="sum.shift_counts" class="muted small" data-testid="rc-shift-counts">{{ t('wc.sum', { n: sum.shift_counts.shifts, v: m(sum.shift_counts.counted),
              d: sum.shift_counts.counted === sum.shift_counts.expected ? t('wc.even') : sum.shift_counts.counted < sum.shift_counts.expected
                ? t('wc.short', { v: m(sum.shift_counts.expected - sum.shift_counts.counted) }) : t('wc.over', { v: m(sum.shift_counts.counted - sum.shift_counts.expected) }) }) }}
              <router-link to="/merchant/shifts">{{ t('wr.nav') }} ›</router-link></div>
          </template>
          <p v-else class="muted small" style="margin:0">{{ t('rc.count_day_only') }}</p>
        </div>
      </div>
      <div v-if="sum.brands.length > 1" class="ox-panel ox-scroll" data-testid="rc-brands">
        <div class="ox-panel-h"><h2>{{ t('br.by_brand') }}</h2><span class="muted small">{{ t('br.by_brand_hint') }}</span></div>
        <table class="data">
          <thead><tr><th>{{ t('br.title') }}</th><th class="r">{{ t('rc.col.count') }}</th><th class="r">{{ t('rc.col.amount') }}</th>
            <th class="r">{{ t('rc.c.refunds') }}</th><th class="r">{{ t('br.platform_owe') }}</th><th class="r">{{ t('po.commission') }}</th></tr></thead>
          <tbody>
            <tr v-for="x in sum.brands" :key="x.brand_id" :data-brand="x.code">
              <td><b>{{ x.name }}</b> <span class="muted small">{{ x.code }}</span></td><td class="r">{{ x.count }}</td><td class="r"><b>{{ m(x.amount) }}</b></td>
              <td class="r">{{ x.refunds ? '−' + m(x.refunds) : '—' }}</td><td class="r">{{ x.platform ? m(x.platform) : '—' }}</td>
              <td class="r">{{ x.commission ? '−' + m(x.commission) : '—' }}</td>
            </tr>
            <tr class="sum"><td>{{ t('rc.c.total') }}</td><td class="r">{{ sum.count }}</td><td class="r"><b>{{ m(sum.total) }}</b></td>
              <td class="r">{{ sum.refunds.total ? '−' + m(sum.refunds.total) : '—' }}</td><td></td><td></td></tr>
          </tbody>
        </table>
      </div>
      <ReconPlatforms :several="multiBrand()" :bid="bid" :from="from" :to="to" :tz="tz" :currency="cur" :total="sum.total" :platforms="sum.platforms ?? []" :types="sum.types ?? []" @changed="load" />
      <ReconFees v-if="can('bills')" :bid="bid" :from="from" :to="to" />
    </template>

    <!-- online payments -->
    <template v-if="tab === 'online' && pays">
      <div class="ox-panel">
      <div class="ox-tools">
        <select v-model.number="filt.channel" data-testid="rc-f-channel">
          <option :value="0">{{ t('rc.f.all_methods') }}</option>
          <option v-for="r in onlineRows" :key="r.channel_id" :value="r.channel_id">{{ asChannel(r) }}</option></select>
        <span class="ox-chips"><button v-for="s in ['', 'unchecked', 'ok', 'problem']" :key="s" :class="{ on: filt.status === s }" :data-status="s" @click="filt.status = s">{{ t('rc.f.' + (s || 'all')) }}</button></span>
        <span class="grow"></span>
        <button v-if="unchecked.length" class="btn" data-testid="rc-mark-all" @click="mark(unchecked, 'ok')">{{ t('rc.mark_all', { n: unchecked.length }) }}</button>
      </div>
      <div class="ox-scroll">
        <table class="data" data-testid="rc-online">
          <thead><tr><th>{{ t('rc.col.time') }}</th><th>{{ t('rc.col.order') }}</th><th>{{ t('rc.col.method') }}</th><th class="r">{{ t('rc.col.amount') }}</th>
            <th>{{ t('rc.col.staff') }}</th><th>{{ t('rc.col.check') }}</th><th></th></tr></thead>
          <tbody>
            <template v-for="p in pays" :key="p.order_id">
              <tr :data-order="p.public_no" :class="'st-' + (p.status || 'none')">
                <td class="nowrap">{{ when(p.paid_at) }}</td>
                <td><router-link :to="`/merchant/orders?order=${p.order_id}`">{{ p.public_no }}</router-link><div class="small muted">{{ where(p) }}</div></td>
                <td>{{ asChannel({ name: p.method, names: p.names }) }}</td>
                <td class="r"><b>{{ m(p.amount) }}</b><div v-if="p.overpaid" class="small neg" data-testid="rc-pay-overpaid">{{ t('op.rc.in') }} {{ m(p.overpaid) }}</div></td>
                <td>{{ p.staff }}</td>
                <td><span class="tag ox-pill" :class="p.status === 'ok' ? 'ok' : p.status === 'problem' ? 'bad' : ''" data-testid="rc-status">{{ t('rc.st.' + (p.status || 'none')) }}</span>
                  <div v-if="p.note" class="small neg">{{ p.note }}</div>
                  <div v-if="p.checked_by" class="small muted">{{ t('rc.checked_by', { name: p.checked_by, at: when(p.checked_at!) }) }}</div></td>
                <td class="nowrap r">
                  <template v-if="!p.status">
                    <button data-help="rc-ok" class="btn small primary" data-testid="rc-ok" @click="mark([p.order_id], 'ok')">{{ t('rc.mark_ok') }}</button>
                    <button class="btn small" data-testid="rc-bad" @click="writing = p.order_id; badNote = ''">{{ t('rc.mark_bad') }}</button>
                  </template>
                  <button v-else class="btn small" data-testid="rc-undo" @click="mark([p.order_id], '')">{{ t('rc.mark_undo') }}</button>
                </td>
              </tr>
              <tr v-if="writing === p.order_id"><td colspan="7">
                <form class="row" style="gap:8px" @submit.prevent="mark([p.order_id], 'problem', badNote)">
                  <input v-model="badNote" class="grow" maxlength="200" :placeholder="t('rc.bad_note')" data-testid="rc-bad-note" />
                  <button class="btn danger" :disabled="!badNote.trim()" data-testid="rc-bad-save">{{ t('rc.mark_bad') }}</button>
                  <button type="button" class="btn" @click="writing = null">{{ t('ck.cancel') }}</button>
                </form></td></tr>
            </template>
            <tr v-if="!pays.length"><td colspan="7" class="ox-empty">{{ t('rc.no_online') }}</td></tr>
          </tbody>
        </table>
      </div>
      </div>
    </template>

    <!-- discounts -->
    <template v-if="tab === 'disc' && disc">
      <div class="cols">
        <div class="ox-panel ox-scroll">
          <table class="data" data-testid="rc-disc">
            <thead><tr><th>{{ t('rc.col.time') }}</th><th>{{ t('rc.col.order') }}</th><th>{{ t('rc.col.kind') }}</th><th class="r">{{ t('rc.col.off') }}</th>
              <th class="r">{{ t('rc.col.paid') }}</th><th>{{ t('rc.col.reason') }}</th><th>{{ t('rc.col.by') }}</th><th>{{ t('rc.col.approved') }}</th></tr></thead>
            <tbody>
              <tr v-for="e in disc.entries" :key="e.order_id" :data-order="e.public_no">
                <td class="nowrap">{{ when(e.at) }}</td>
                <td><router-link :to="`/merchant/orders?order=${e.order_id}`">{{ e.public_no }}</router-link><div class="small muted">{{ where(e) }}</div></td>
                <td>{{ kindText(e) }}</td><td class="r neg">−{{ m(e.staff + e.round_off) }}</td><td class="r">{{ m(e.total) }}</td>
                <td>{{ e.reason }}</td><td>{{ e.by || t('rc.someone') }}</td><td>{{ e.approved_by }}</td>
              </tr>
              <tr v-if="!disc.entries.length"><td colspan="8" class="muted">{{ t('rc.no_disc') }}</td></tr>
            </tbody>
          </table>
        </div>
        <div class="stack">
          <div class="ox-panel stack" data-testid="rc-by-staff">
            <h2>{{ t('rc.by_staff') }}</h2>
            <div v-for="s in disc.by_staff" :key="s.staff_id ?? 0" class="kv"><span>{{ s.name || t('rc.someone') }}</span><b>{{ t('rc.staff_line', { n: s.count, amt: m(s.amount) }) }}</b></div>
            <div v-if="!disc.by_staff.length" class="muted small">—</div>
          </div>
          <div class="ox-panel stack" data-testid="rc-by-promo">
            <h2>{{ t('rc.by_promo') }}</h2>
            <div v-for="p in disc.by_promo" :key="p.id" class="kv"><span><span class="tag">{{ t(p.scope === 'dine_in' ? 'ck.tab_dine' : p.scope === 'service' ? 'ok.tab_service' : 'ck.tab_delivery') }}</span> {{ pick(p.name, p.name_en) }}</span>
              <b>{{ t('rc.staff_line', { n: p.count, amt: m(p.amount) }) }}</b></div>
            <div v-if="!disc.by_promo.length" class="muted small">—</div>
          </div>
        </div>
      </div>
    </template>
  </div>
  </div>
</template>

<style scoped>
.rc .cols h2 { color: #2f1810; }
.ox-stat .v.neg { color: #b8392a; }
.custom input { width: auto; }
.r { text-align: end; white-space: nowrap; font-variant-numeric: tabular-nums; }
.nowrap { white-space: nowrap; }
.neg { color: #b8392a; }
.cards { display: grid; grid-template-columns: repeat(auto-fit, minmax(170px, 1fr)); gap: 10px; }
.cards .card { display: flex; flex-direction: column; gap: 2px; padding: 12px 14px; }
.cards span { font-size: 12.5px; color: var(--muted); } .cards b { font-size: 21px; font-variant-numeric: tabular-nums; } .cards small { font-size: 12px; color: var(--muted); }
.cols { display: grid; gap: 14px; } @media (min-width: 900px) { .cols { grid-template-columns: minmax(0, 3fr) minmax(0, 2fr); align-items: start; } }
.cols h2 { margin: 0; font-size: 16px; }
.kv { display: flex; justify-content: space-between; gap: 10px; }
.kv.sub { padding-inline-start: 14px; color: var(--muted); font-size: 13px; }
.badge.bad { display: inline-block; min-width: 18px; padding: 0 5px; border-radius: 9px; background: #b8392a; color: #fff; font-size: 11px; line-height: 18px; margin-inline-start: 4px; }
tr.st-problem td { background: #fff3f1; }
tr.sum td { font-weight: 700; border-top: 2px solid var(--line); }
@media (max-width: 600px) { .cards { grid-template-columns: 1fr 1fr; } }
</style>
