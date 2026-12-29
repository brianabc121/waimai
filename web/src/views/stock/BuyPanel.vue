<script setup lang="ts">
// 进货 (docs/INVENTORY_DESIGN.md §9, third batch), for who may buy
// (inventory.purchase): what to order, grouped by the main supplier, made
// into one order per supplier; the orders; what went back to suppliers; the
// suppliers; and what the store owes each of them, by when, with its book
// to pay from (second part). What has no supplier of its own (the market)
// someone can be sent to buy (让员工去买). On top of the returns, what the
// staff asked to send back (docs/INVENTORY_FORM_DESIGN.md §11): who decides
// those but does not buy (确认店员的退货申请, managers by default) sees that
// only.
import { computed, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { del, get, newKey, post } from '../../api'
import { money, t, toMinor, whenText } from '../../i18n'
import { shopPhone } from '../../phoneText'
import { qtyNum, qtyText, stockError, type StockDoc, type StockOverview, unitLabel } from '../../stock'
import { afterOrder, nextTicks, type Tick } from '../../suggestTicks'
import { dayText, daysText, docSupplier, orderPill, supplierName, termsText, type BuyPerson, type SuggestGroup, type Supplier } from '../../stockBuy'
import OrderSheet from './OrderSheet.vue'
import SupplierBook from './SupplierBook.vue'
import SupplierForm from './SupplierForm.vue'
import ReturnForm from './ReturnForm.vue'
import ReturnAsks from './ReturnAsks.vue'
import type { ReturnAskList } from '../../stockReturnAsk'
import { can } from '../../session'
import type { OrderDue } from '../../stockTemplates'

const props = defineProps<{ base: string; cur: string; overview: StockOverview }>()
const emit = defineEmits<{ receive: [StockDoc]; changed: [] }>()
const route = useRoute()
const router = useRouter()
const VIEWS = ['suggest', 'orders', 'returns', 'suppliers', 'dues'] as const
type View = (typeof VIEWS)[number]
const buys = computed(() => can('inventory.purchase'))
const views = computed<View[]>(() => buys.value ? [...VIEWS] : ['returns'])
const view = computed<View>(() => views.value.find(x => x === route.query.v) ?? views.value[0])
const go = (v: View) => { unopened.value = ''; return router.replace({ query: v === views.value[0] ? {} : { v } }) }
const costs = computed(() => props.overview.can_cost)
// unopened: why the order a link names did not open; the list read beside it
// does not take it off (review bea0966 F05a+F05b-12)
const error = ref(''), unopened = ref('')
const notice = ref('')

const suppliers = ref<Supplier[]>([])
const groups = ref<SuggestGroup[]>([])
const orders = ref<StockDoc[]>([])
const returns = ref<StockDoc[]>([])
async function loadSuppliers() { suppliers.value = (await get<{ suppliers: Supplier[] }>(`${props.base}/stock/suppliers`)).suppliers }
async function load() {
  try {
    const v = view.value
    await Promise.all([loadSuppliers(),
      v === 'suggest' ? get<{ groups: SuggestGroup[] }>(`${props.base}/stock/suggest`).then(r => { groups.value = r.groups; pickAll() }) : null,
      v === 'orders' ? get<{ docs: StockDoc[] }>(`${props.base}/stock/orders`).then(r => { orders.value = r.docs }) : null,
      v === 'returns' && buys.value ? get<{ docs: StockDoc[] }>(`${props.base}/stock/returns`).then(r => { returns.value = r.docs }) : null])
    error.value = ''
  } catch (e) { error.value = stockError(e) }
}
// 到订货日提醒 (docs/INVENTORY_FORM_DESIGN.md §13.6): drafts written from
// templates, not sent yet, for the next delivery day; a push opens one (?order=)
const dues = ref<OrderDue[]>([])
async function loadDues() { if (!buys.value) return; try { dues.value = (await get<{ dues: OrderDue[] }>(`${props.base}/stock/order-dues`)).dues } catch { dues.value = [] } }
// One opened while another is on the page takes its place: the sheet copies
// its order when it is made, so it is made anew (sheetNo), and what is
// written in the one before is asked about first (review bea0966 F05a+F05b-7)
const sheet = ref<InstanceType<typeof OrderSheet> | null>(null)
const sheetNo = ref(0)
async function openOrder(id: number) {
  unopened.value = ''
  try {
    const d = await get<StockDoc>(`${props.base}/stock/orders/${id}`)
    if (sheet.value?.dirty() && !confirm(t('kc.b.o.leave_unsaved'))) return
    editing.value = d; creating.value = false; sheetNo.value++
    notice.value = ''
  } catch (e) { unopened.value = stockError(e) }
}
// the staff's asks waiting (the tab's number)
const askN = ref(0)
async function loadAskN() { try { askN.value = (await get<ReturnAskList>(`${props.base}/stock/return-requests`)).pending } catch { askN.value = 0 } }
onMounted(async () => {
  void loadDues()
  if (view.value !== 'returns') void loadAskN()
  await load()
  await openAsked()
})
// the order a link or a reminder names (?order=), also one pressed while this page is open (review d70f746 X1-1)
async function openAsked() {
  const asked = Number(route.query.order) || 0
  if (asked) { void router.replace({ query: view.value === 'suggest' ? {} : { v: view.value } }); await openOrder(asked) }
}
watch(() => route.query.order, id => { if (id) void openAsked() })
watch(view, () => { notice.value = ''; void load(); void loadDues() })
defineExpose({ load })
const dueTotal = computed(() => suppliers.value.reduce((s, x) => s + (x.due ?? 0), 0))
const owed = computed(() => suppliers.value.filter(x => x.due))

// ---- suggestions: ticked lines and their quantities, per group ----
const ticks = ref<Record<string, Tick>>({})
const tk = (g: SuggestGroup, id: number) => `${g.supplier?.id ?? 0}:${id}`
// a line keeps its tick across reloads (one group made into an order, an
// order changed, a supplier saved), and its quantity when the person changed
// it; see suggestTicks.ts
function pickAll() {
  ticks.value = nextTicks(ticks.value, groups.value.flatMap(g => g.lines.map(l => ({ key: tk(g, l.stock_item_id), qty: qtyNum(l.unit_qty), unit: l.unit_id }))))
}
const groupAmount = (g: SuggestGroup) => g.lines.reduce((s, l) => {
  const x = ticks.value[tk(g, l.stock_item_id)]
  return s + (x?.on && l.amount != null && l.unit_qty ? Math.round(l.amount * Number(x.qty || 0) * 1000 / l.unit_qty) : 0)
}, 0)
const lineCount = computed(() => groups.value.reduce((s, g) => s + g.lines.length, 0))
const editing = ref<StockDoc | null>(null)
const creating = ref(false)
// making: one order at a time; a second press while one is made makes no
// second draft (review 5b80f72 F05a-12)
const making = ref(false)
async function make(g: SuggestGroup) {
  if (!g.supplier || making.value) return
  const lines = g.lines.filter(l => ticks.value[tk(g, l.stock_item_id)]?.on && Number(ticks.value[tk(g, l.stock_item_id)].qty) > 0)
    .map(l => ({ stock_item_id: l.stock_item_id, unit_id: l.unit_id, unit_qty: Math.round(Number(ticks.value[tk(g, l.stock_item_id)].qty) * 1000), price: null }))
  if (!lines.length) return
  making.value = true
  try {
    const d = await post<StockDoc>(`${props.base}/stock/orders`, { supplier_id: g.supplier.id, deliver_on: g.next_delivery ?? '', note: '', lines })
    notice.value = t('kc.b.sg.made', { no: d.no })
    editing.value = d
    // the lines ordered go from the ticks; one left out on purpose stays unticked
    ticks.value = afterOrder(ticks.value, lines.map(l => tk(g, l.stock_item_id)))
    await load()
  } catch (e) { error.value = stockError(e) } finally { making.value = false }
}
async function orderChanged(d: StockDoc | null, msg?: string) {
  if (msg) notice.value = msg
  void loadDues()
  if (d && !editing.value) editing.value = d
  await load()
}
// the order page closes behind the receipt, a new one too (review 5b80f72 F05a-11)
function receive(d: StockDoc) { editing.value = null; creating.value = false; emit('receive', d) }

// ---- suppliers ----
const supEdit = ref<Supplier | null>(null)
const supNew = ref(false)
async function supSaved() { supEdit.value = null; supNew.value = false; notice.value = t('kc.b.s.saved'); await load() }
async function archive(s: Supplier) {
  if (!confirm(t('kc.b.s.archive_confirm', { name: supplierName(s) }))) return
  try { await del(`${props.base}/stock/suppliers/${s.id}`); await load() } catch (e) { error.value = stockError(e) }
}
const book = ref(0)
const openBook = (s: Supplier) => { book.value = s.id }
// owed by when: late first, then due soon
const dueLine = (s: Supplier) => [s.due_late ? t('kc.b.p.late_amt', { amount: money(s.due_late, props.cur) }) : '',
  s.due_soon ? t('kc.b.p.soon_amt', { amount: money(s.due_soon, props.cur) }) : '',
  s.due_on && !s.due_late ? t('kc.b.p.due_on', { day: s.due_on }) : ''].filter(Boolean).join(' · ')
const owedSorted = computed(() => [...owed.value].sort((a, b) => (b.due_late ?? 0) - (a.due_late ?? 0) || (b.due_soon ?? 0) - (a.due_soon ?? 0)))

// ---- 让员工去买: the market's lines, to someone of the staff ----
const ask = ref<{ people: BuyPerson[]; who: number; title: string; amount: string; vendor: string; busy: boolean } | null>(null)
let askKey = ''
async function askBuy(g: SuggestGroup) {
  const lines = g.lines.filter(l => ticks.value[tk(g, l.stock_item_id)]?.on && Number(ticks.value[tk(g, l.stock_item_id)].qty) > 0)
  const title = lines.map(l => `${l.name} ${ticks.value[tk(g, l.stock_item_id)].qty} ${unitLabel(l.unit_name)}`).join('、').slice(0, 60)
  try {
    const r = await get<{ people: BuyPerson[] }>(`${props.base}/stock/buy-ask`)
    const amount = groupAmount(g)
    ask.value = { people: r.people, who: r.people[0]?.user_id ?? 0, title, amount: amount ? String(amount / 100) : '', vendor: supplierName(g.supplier), busy: false }
    askKey = newKey()
  } catch (e) { error.value = stockError(e) }
}
async function sendAsk() {
  const a = ask.value
  if (!a || !a.who || !a.title.trim()) return
  a.busy = true
  try {
    await post(`${props.base}/stock/buy-ask`, { user_id: a.who, title: a.title.trim(), amount: toMinor(a.amount), vendor: a.vendor }, { 'Idempotency-Key': askKey })
    notice.value = t('kc.b.ask.sent', { name: a.people.find(p => p.user_id === a.who)?.name ?? '' })
    ask.value = null
  } catch (e) { error.value = stockError(e); a.busy = false }
}

// ---- returns ----
const returning = ref(false)
const shown = ref(0)
async function returned(d: StockDoc) { returning.value = false; notice.value = t('kc.b.t.posted', { no: d.no }); await load(); emit('changed') }
async function askDone() { await load(); emit('changed') }
const reasonText = (r?: string) => r ? t('kc.b.t.r.' + r) : ''
</script>

<template>
  <div class="buy" data-testid="buy-panel" :data-view="view">
    <nav class="ox-tabs sub">
      <button v-for="v in views" :key="v" :class="{ on: view === v }" :data-view="v" @click="go(v)">{{ t('kc.b.v.' + v) }}
        <span v-if="v === 'returns' && askN" class="n warnline" data-testid="buy-ask-n">{{ askN }}</span>
        <span v-if="v === 'suggest' && lineCount" class="n">{{ lineCount }}</span>
        <span v-if="v === 'suppliers'" class="n muted">{{ suppliers.length }}</span>
        <span v-if="v === 'dues' && dueTotal" class="n muted" data-testid="buy-due-total">{{ money(dueTotal, cur) }}</span></button>
    </nav>
    <div v-if="error || unopened" class="banner bad" data-testid="buy-error">{{ error || unopened }}</div>
    <div v-if="notice" class="banner ok" data-testid="buy-notice">{{ notice }}</div>
    <div v-for="d in dues" :key="d.doc_id" class="banner warn row between due" data-testid="buy-order-due" :data-doc="d.no">
      <span>⏰ {{ t('kc.tp.due_line', { name: d.template, supplier: d.supplier, day: d.deliver_on.slice(5), time: d.before }) }}</span>
      <button class="btn small primary" data-act="open-due" @click="openOrder(d.doc_id)">{{ t('kc.tp.due_open', { no: d.no }) }}</button>
    </div>

    <!-- what to order -->
    <template v-if="view === 'suggest'">
      <p class="banner warnish small">{{ t('kc.b.sg.hint') }}</p>
      <section v-for="g in groups" :key="g.supplier?.id ?? 0" class="ox-panel grp" data-testid="suggest-group" :data-supplier="g.supplier ? supplierName(g.supplier) : ''">
        <div class="ox-panel-h row between">
          <div><h2>{{ supplierName(g.supplier) }}</h2>
            <div v-if="g.supplier" class="small muted">{{ termsText(g.supplier) }} · {{ daysText(g.supplier.deliver_days) }}
              <span v-if="g.next_delivery"> · {{ t('kc.b.next', { day: dayText(g.next_delivery) }) }}</span>
              <span v-if="g.supplier.order_before"> · {{ t('kc.b.before', { time: g.supplier.order_before }) }}</span></div></div>
          <span class="ox-pill warn">{{ t('kc.b.sg.n', { n: g.lines.length }) }}</span>
        </div>
        <div class="ox-scroll">
          <table class="data">
            <thead><tr><th></th><th>{{ t('kc.col.name') }}</th><th class="right">{{ t('kc.b.sg.col.book') }}</th><th class="right">{{ t('kc.b.sg.col.target') }}</th>
              <th>{{ t('kc.b.sg.col.qty') }}</th><th v-if="costs" class="right">{{ t('kc.b.sg.col.amount') }}</th></tr></thead>
            <tbody>
              <tr v-for="l in g.lines" :key="l.stock_item_id" data-testid="suggest-line" :data-stock="l.name">
                <td><input v-if="ticks[tk(g, l.stock_item_id)]" v-model="ticks[tk(g, l.stock_item_id)].on" type="checkbox" :disabled="!g.supplier" data-testid="suggest-tick" /></td>
                <td><b>{{ l.name }}</b></td>
                <td class="right" :data-label="t('kc.b.sg.col.book')">{{ qtyText(l.book, l.unit) }}<span v-if="l.transit" class="muted"> + {{ qtyText(l.transit, l.unit) }}</span></td>
                <td class="right" :data-label="t('kc.b.sg.col.target')">{{ qtyText(l.target, l.unit) }}</td>
                <td :data-label="t('kc.b.sg.col.qty')"><span v-if="ticks[tk(g, l.stock_item_id)]" class="row qty">
                  <input v-model="ticks[tk(g, l.stock_item_id)].qty" type="number" min="0" step="any" :disabled="!g.supplier" data-testid="suggest-qty" />
                  <span>{{ unitLabel(l.unit_name) }}</span></span></td>
                <td v-if="costs" class="right ox-money" :data-label="t('kc.b.sg.col.amount')">{{ l.amount != null ? money(l.amount, cur) : '—' }}</td>
              </tr>
            </tbody>
          </table>
        </div>
        <div class="row between foot">
          <span class="small muted"><template v-if="costs">{{ t('kc.rc.total', { amount: money(groupAmount(g), cur) }) }}</template>
            <span v-if="g.supplier?.min_amount"> · {{ t('kc.b.min', { amount: money(g.supplier.min_amount, cur) }) }}</span>
            <span v-if="g.short" class="warnline"> · {{ t('kc.b.short') }}</span></span>
          <span v-if="g.supplier" class="row acts">
            <button v-if="g.supplier.market" class="btn small" data-testid="suggest-ask" @click="askBuy(g)">{{ t('kc.b.ask.go') }}</button>
            <button class="btn primary small" :disabled="making" data-testid="suggest-make" @click="make(g)">{{ t('kc.b.sg.make') }}</button></span>
          <span v-else class="small muted">{{ t('kc.b.sg.no_sup') }}</span>
        </div>
      </section>
      <div v-if="!groups.length" class="ox-empty" data-testid="suggest-none">{{ t('kc.b.sg.none') }}</div>
    </template>

    <!-- orders -->
    <template v-else-if="view === 'orders'">
      <div class="row acts"><button class="btn primary small" data-testid="order-new" @click="creating = true">＋ {{ t('kc.b.o.new') }}</button></div>
      <div class="ox-scroll">
        <table class="data" data-testid="order-list">
          <thead><tr><th>{{ t('kc.col.ref') }}</th><th>{{ t('kc.rc.supplier') }}</th><th>{{ t('kc.ct.col.status') }}</th><th>{{ t('kc.b.o.deliver') }}</th>
            <th v-if="costs" class="right">{{ t('kc.rc.amount') }}</th><th>{{ t('kc.col.by') }}</th></tr></thead>
          <tbody>
            <tr v-for="d in orders" :key="d.id" class="click" :data-doc="d.no" :data-status="d.status" @click="unopened = ''; editing = d">
              <td><span class="ox-code">{{ d.no }}</span> <span class="small muted">{{ t('kc.b.o.line_n', { n: d.lines.length }) }}</span></td>
              <td :data-label="t('kc.rc.supplier')">{{ docSupplier(d) }}</td>
              <td :data-label="t('kc.ct.col.status')"><span class="ox-pill" :class="orderPill(d.status)">{{ t('kc.b.o.st.' + d.status) }}</span></td>
              <td :data-label="t('kc.b.o.deliver')">{{ dayText(d.deliver_on) }}</td>
              <td v-if="costs" class="right ox-money" :data-label="t('kc.rc.amount')">{{ d.total != null ? money(d.total, cur) : '—' }}</td>
              <td :data-label="t('kc.col.by')">{{ d.by }}</td>
            </tr>
            <tr v-if="!orders.length"><td colspan="6" class="ox-empty">{{ t('kc.b.o.none') }}</td></tr>
          </tbody>
        </table>
      </div>
    </template>

    <!-- returns -->
    <template v-else-if="view === 'returns'">
      <ReturnAsks :base="base" :cur="cur" :overview="overview" :suppliers="suppliers"
        @count="n => askN = n" @notice="m => notice = m" @changed="askDone" />
      <p v-if="!buys" class="small muted" data-testid="return-no-buy">{{ t('kc.ra.no_buy') }}</p>
      <div v-if="buys" class="row acts"><button class="btn primary small" data-testid="return-new" @click="returning = true">＋ {{ t('kc.b.t.new') }}</button></div>
      <div v-if="buys" class="ox-scroll">
        <table class="data" data-testid="return-list">
          <thead><tr><th>{{ t('kc.col.ref') }}</th><th>{{ t('kc.col.time') }}</th><th>{{ t('kc.rc.supplier') }}</th><th v-if="costs" class="right">{{ t('kc.b.t.bill') }}</th><th>{{ t('kc.col.by') }}</th></tr></thead>
          <tbody>
            <template v-for="d in returns" :key="d.id">
              <tr class="click" :data-doc="d.no" @click="shown = shown === d.id ? 0 : d.id">
                <td><span class="ox-code">{{ d.no }}</span> <span class="small muted">{{ t('kc.rc.lines', { n: d.lines.length }) }}</span></td>
                <td :data-label="t('kc.col.time')">{{ whenText(d.created_at) }}</td>
                <td :data-label="t('kc.rc.supplier')">{{ docSupplier(d) }}</td>
                <td v-if="costs" class="right ox-money" :data-label="t('kc.b.t.bill')">{{ money(d.lines.reduce((s, l) => s + (l.bill ?? 0), 0), cur) }}</td>
                <td :data-label="t('kc.col.by')">{{ d.by }}</td>
              </tr>
              <tr v-if="shown === d.id" class="lines"><td colspan="5">
                <div v-for="(l, i) in d.lines" :key="i" class="row between small">
                  <span>{{ l.name }} · {{ reasonText(l.reason) }}</span><span>{{ qtyText(l.unit_qty, l.unit_name) }}</span>
                  <span v-if="costs" class="ox-money">{{ l.amount != null ? money(l.amount, cur) : '' }} / {{ money(l.bill ?? 0, cur) }}</span></div>
                <div v-if="d.note" class="small muted">{{ d.note }}</div>
              </td></tr>
            </template>
            <tr v-if="!returns.length"><td colspan="5" class="ox-empty">{{ t('kc.b.t.none') }}</td></tr>
          </tbody>
        </table>
      </div>
    </template>

    <!-- suppliers -->
    <template v-else-if="view === 'suppliers'">
      <div class="row acts"><button class="btn primary small" data-testid="supplier-new" @click="supNew = true">＋ {{ t('kc.b.s.new') }}</button></div>
      <section class="ox-panel">
        <div v-for="s in suppliers" :key="s.id" class="row between srow" data-testid="supplier-row" :data-supplier="supplierName(s)">
          <div class="grow"><b>{{ supplierName(s) }}</b>
            <div class="small muted">{{ termsText(s) }} · {{ daysText(s.deliver_days) }}<span v-if="s.next_delivery"> · {{ t('kc.b.next', { day: dayText(s.next_delivery) }) }}</span>
              · {{ t('kc.b.s.items_n', { n: s.items.length }) }}<span v-if="s.phone"> · {{ shopPhone(s.phone) }}<template v-if="s.phone_ext"> {{ t('ph.ext', { ext: s.phone_ext }) }}</template></span><span v-if="s.chat"> · {{ t('kc.b.s.chat.' + s.chat) }}</span></div></div>
          <span class="row acts">
            <span v-if="s.due_late" class="ox-pill bad">{{ t('kc.b.p.late') }}</span><span v-else-if="s.due_soon" class="ox-pill warn">{{ t('kc.b.p.soon') }}</span>
            <span v-if="s.due" class="ox-money" data-testid="supplier-due">{{ t('kc.b.d.due', { amount: money(s.due, cur) }) }}</span>
            <button class="btn small link" data-act="book" @click="openBook(s)">{{ t('kc.b.d.book') }}</button>
            <button class="btn small" data-act="edit" @click="supEdit = s">{{ t('edit') }}</button>
            <button v-if="!s.market" class="btn small link danger" data-act="archive" @click="archive(s)">{{ t('kc.b.s.archive') }}</button>
          </span>
        </div>
        <div v-if="!suppliers.length" class="ox-empty">{{ t('kc.b.s.none') }}</div>
      </section>
    </template>

    <!-- what the store owes -->
    <template v-else-if="view === 'dues'">
      <div class="ox-stats"><div class="ox-stat"><span class="l">{{ t('kc.b.v.dues') }}</span><b class="v" data-testid="dues-total">{{ money(dueTotal, cur) }}</b></div></div>
      <section class="ox-panel">
        <div v-for="s in owedSorted" :key="s.id" class="row between srow" data-testid="due-row" :data-supplier="supplierName(s)"
          :data-late="s.due_late ? 1 : 0" :data-soon="s.due_soon ? 1 : 0">
          <div class="grow"><b>{{ supplierName(s) }}</b><div class="small muted">{{ termsText(s) }}<span v-if="dueLine(s)" :class="{ warnline: s.due_late || s.due_soon }"> · {{ dueLine(s) }}</span></div></div>
          <span class="row acts">
            <span v-if="s.due_late" class="ox-pill bad">{{ t('kc.b.p.late') }}</span><span v-else-if="s.due_soon" class="ox-pill warn">{{ t('kc.b.p.soon') }}</span>
            <b class="ox-money" data-testid="due-amount">{{ (s.due ?? 0) < 0 ? t('kc.b.p.owes_us', { amount: money(-(s.due ?? 0), cur) }) : money(s.due ?? 0, cur) }}</b>
            <button class="btn small" data-act="book" @click="openBook(s)">{{ t('kc.b.d.book') }}</button></span>
        </div>
        <div v-if="!owed.length" class="ox-empty">{{ t('kc.b.d.none') }}</div>
      </section>
    </template>

    <OrderSheet v-if="editing || creating" ref="sheet" :key="sheetNo" :base="base" :cur="cur" :overview="overview" :order="editing" :suppliers="suppliers" :can-new="can('inventory.manage')"
      @close="editing = null; creating = false" @changed="orderChanged" @receive="receive" @reload="emit('changed')" />
    <SupplierForm v-if="supEdit || supNew" :supplier="supEdit" :overview="overview" :base="base" :cur="cur" @close="supEdit = null; supNew = false" @saved="supSaved" />
    <ReturnForm v-if="returning" :base="base" :cur="cur" :overview="overview" :suppliers="suppliers" :can-new="can('inventory.manage')"
      @close="returning = false" @done="returned" @reload="emit('changed')" />
    <SupplierBook v-if="book" :key="book" :base="base" :cur="cur" :supplier-id="book" :tz="overview.timezone" @close="book = 0" @changed="load" />
    <div v-if="ask" class="sheet-mask" @click.self="ask = null">
      <form class="sheet center" data-testid="ask-form" @submit.prevent="sendAsk">
        <div class="sheet-head"><h2>{{ t('kc.b.ask.title') }}</h2></div>
        <div class="sheet-body stack">
          <p class="small muted">{{ t('kc.b.ask.hint') }}</p>
          <div v-if="!ask.people.length" class="banner warnish">{{ t('kc.b.ask.nobody') }}</div>
          <label class="field"><span>{{ t('kc.b.ask.who') }}</span>
            <select v-model="ask.who" data-testid="ask-who"><option v-for="p in ask.people" :key="p.user_id" :value="p.user_id">{{ p.name }}</option></select></label>
          <label class="field"><span>{{ t('kc.b.ask.what') }}</span><input v-model="ask.title" maxlength="60" required data-testid="ask-title" /></label>
          <label class="field"><span>{{ t('kc.b.ask.amount') }}</span><input v-model="ask.amount" type="number" min="0" step="0.01" data-testid="ask-amount" /></label>
          <label class="field"><span>{{ t('kc.b.ask.vendor') }}</span><input v-model="ask.vendor" maxlength="60" data-testid="ask-vendor" /></label>
        </div>
        <div class="sheet-foot row">
          <button type="button" class="btn grow" @click="ask = null">{{ t('cancel') }}</button>
          <button class="btn primary grow" :disabled="ask.busy || !ask.who" data-testid="ask-send">{{ t('kc.b.ask.send') }}</button>
        </div>
      </form>
    </div>
  </div>
</template>

<style scoped>
.due { gap: 8px; align-items: center; }
.buy { display: grid; gap: 12px; }
.ox-tabs.sub { margin-bottom: 0; }
.ox-tabs.sub .n { margin-inline-start: 4px; font-size: 12px; }
.warnish { background: #fff8e6; color: #7a5b00; margin: 0; }
.grp { display: grid; gap: 8px; }
.grp .ox-panel-h { gap: 10px; }
.qty { gap: 6px; align-items: center; }
.qty input { width: 80px; }
.foot { gap: 10px; flex-wrap: wrap; }
.warnline { color: var(--warn); }
.acts { gap: 8px; align-items: center; justify-content: flex-end; }
.srow { gap: 10px; border-top: 1px solid var(--line); padding: 8px 0; flex-wrap: wrap; }
.srow:first-child { border-top: 0; }
tr.click { cursor: pointer; }
tr.lines td { background: #fdf8f1; display: grid; gap: 4px; }
.stack { display: grid; gap: 10px; }
</style>
