<script setup lang="ts">
// The workbench's 库存 under 我的 (docs/INVENTORY_DESIGN.md §15): what the
// store has, quantities only, and taking goods in as the delivery note says
// (the same form as the back office's, at the workbench's own address), and
// counting the count sheets that are the person's (§10, blind as set), and
// writing off (报损, §11: the person's own latest, with why one was sent
// back). It shows to whoever may do the store's 库存日常 there, once stock is on.
// The purchase orders waiting for goods come first (§9.3): 收货 takes one
// in line by line at the order's prices, which the workbench never sees.
import { computed, nextTick, onMounted, ref, watch } from 'vue'
import { get, post } from '../../api'
import { t, whenText } from '../../i18n'
import { currentRole, session } from '../../session'
import { bookText, qtyText, reasonName, stockError, wasteWhat, type CountSheet, type StockCount, type StockDoc, type StockOverview, type Waste } from '../../stock'
import ReceiveForm from '../stock/ReceiveForm.vue'
import { docSupplier, leftOf } from '../../stockBuy'
import CountRun from '../stock/CountRun.vue'
import WasteForm from '../stock/WasteForm.vue'
import MakeForm from '../stock/MakeForm.vue'
import { yieldText, type MakeDoc, type MakeList } from '../../stockMake'
import { batchFree, daysText, writeOff, type WastePrefill } from '../../stockExpiry'
import type { StockBatch } from '../../stock'
import TransferReceive from '../stock/TransferReceive.vue'
import type { TransferDoc } from '../../stockTransfer'
import { stockCan, type StockAct } from '../../stockActs'
import StockScan from '../stock/StockScan.vue'
import WorkReturnAsks from './WorkReturnAsks.vue'
import '../../stockTodo'

// from a checklist item (§27.7): "count:<sheet id>" counts that sheet,
// "count" shows the sheets, "receive" takes goods in; "tpl:<kind>:<template
// id>:<item id>" a goods in or write-off filled from that template
// (docs/INVENTORY_FORM_DESIGN.md §13.6); from 库存待办 on the task page or
// an order's code scanned with the phone's camera (§12): "order:<id>" takes
// that order in, "transfer:<id>" that transfer, "make:<item id>" a batch of it.
// 申请退货 (§11) for who was ticked it: WorkReturnAsks
const props = defineProps<{ open?: string | null }>()
const emit = defineEmits<{ opened: [] }>()
const bid = session.branchId!
const base = `/work/branches/${bid}`
const cur = currentRole()?.currency ?? 'PHP'
const ov = ref<StockOverview | null>(null)
const docs = ref<StockDoc[]>([])
const error = ref('')
const notice = ref('')
const receiving = ref(false)
const q = ref('')
const SHOW = 30
// what this person is ticked to do with the stock (docs/INVENTORY_FORM_DESIGN.md §12, Q15)
const may = (a: StockAct) => stockCan(currentRole(), a)

const sheets = ref<CountSheet[]>([])
const running = ref(0)
const wastes = ref<Waste[]>([])
const wasting = ref(false)
const orders = ref<StockDoc[]>([])
const order = ref<StockDoc | null>(null)
// 做了一批 (§6.3): the semi-finished items kept in stock, the person's latest batches
const makes = ref<MakeList | null>(null)
const making = ref(false)
// transfers from another store on the way here (§12)
const coming = ref<TransferDoc[]>([])
const taking = ref<TransferDoc | null>(null)
// 我的 → 库存 (docs/INVENTORY_FORM_DESIGN.md §12, Q14): four big buttons and
// 扫一扫; 收货 with orders or transfers waiting, and 盘点 with more than one
// sheet, ask which first
const choosing = ref<'receive' | 'count' | null>(null)
const scanning = ref(false)
// a stock item scanned: the form starts with it
const startRc = ref<{ id: number; unit: number | null } | null>(null)
const startWs = ref<number | null>(null)
const makePick = ref<number | undefined>(undefined)
function bigReceive() {
  notice.value = ''; asked.value = null; startRc.value = null
  if (orders.value.length || coming.value.length) choosing.value = 'receive'
  else receiving.value = true
}
function bigWaste() { notice.value = ''; asked.value = null; startWs.value = null; wasting.value = true }
async function bigCount() {
  notice.value = ''
  if (sheets.value.length === 1) await startCount(sheets.value[0])
  else choosing.value = 'count'
}
function bigMake() { notice.value = ''; makePick.value = undefined; making.value = true }
const counting = computed(() => sheets.value.find(s => s.open?.status === 'counting'))
function scannedOrder(d: StockDoc) { scanning.value = false; order.value = d; notice.value = '' }
function scannedReceive(x: { id: number; unit: number | null }) { scanning.value = false; startRc.value = x; asked.value = null; receiving.value = true }
function scannedWaste(id: number) { scanning.value = false; startWs.value = id; asked.value = null; wprefill.value = null; wasting.value = true }
async function load() {
  try {
    // only what the person may do (Q15)
    const none = <T,>(v: T) => Promise.resolve(v)
    const [o, r, s, w, po, mk, tf] = await Promise.all([get<StockOverview>(`${base}/stock`),
      may('receive') ? get<{ docs: StockDoc[] }>(`${base}/stock/receipts`) : none({ docs: [] as StockDoc[] }),
      may('count') ? get<{ sheets: CountSheet[] }>(`${base}/stock/count-sheets`) : none({ sheets: [] as CountSheet[] }),
      may('waste') ? get<{ wastes: Waste[] }>(`${base}/stock/wastes`) : none({ wastes: [] as Waste[] }),
      may('receive') ? get<{ docs: StockDoc[] }>(`${base}/stock/orders`) : none({ docs: [] as StockDoc[] }),
      may('make') ? get<MakeList>(`${base}/stock/makes`) : none(null),
      may('receive') ? get<{ docs: TransferDoc[] }>(`${base}/stock/transfers`) : none({ docs: [] as TransferDoc[] })])
    ov.value = o; docs.value = r.docs.slice(0, 5); sheets.value = s.sheets; wastes.value = w.wastes.slice(0, 5); orders.value = po.docs
    makes.value = mk; coming.value = tf.docs; error.value = ''
  } catch (e) { error.value = stockError(e) }
}
async function taken(d: TransferDoc) { taking.value = null; notice.value = t('kc.tf.taken_ok', { no: d.no }); await load() }
async function made(d: MakeDoc) {
  making.value = false
  notice.value = t('kc.mk.done', { no: d.no, name: d.name, qty: qtyText(d.qty, d.unit) })
  await load()
}
// 临期和过期 (§13): write a batch off in one tap
const wprefill = ref<WastePrefill | null>(null)
function writeOffBatch(b: StockBatch) { wprefill.value = writeOff([b]); wasting.value = true; notice.value = '' }
async function wasted(w: Waste) {
  wasting.value = false; wprefill.value = null
  notice.value = t(w.status === 'waiting' ? 'kc.ws.waiting_sent' : w.status === 'voided' ? 'kc.ws.undone' : 'kc.ws.posted', { no: w.no })
  await load()
}
async function drop(w: Waste) {
  try { await post(`${base}/stock/wastes/${w.id}/drop`, {}); notice.value = t('kc.ws.dropped', { no: w.no }); await load() } catch (e) { error.value = stockError(e) }
}
// who wrote it undoes it for 10 minutes (docs/INVENTORY_FORM_DESIGN.md §8, Q8)
const undoable = (w: Waste) => w.status === 'posted' && !!w.undo_until && new Date(w.undo_until).getTime() > Date.now()
async function undo(w: Waste) {
  if (!confirm(t('kc.ws.undo_confirm', { no: w.no }))) return
  try { await post(`${base}/stock/wastes/${w.id}/undo`, {}); notice.value = t('kc.ws.undone', { no: w.no }); await load() } catch (e) { error.value = stockError(e) }
}
async function startCount(s: CountSheet) {
  notice.value = ''; error.value = ''
  // handed in and waiting to be checked: not opened again from the big
  // button or a checklist item either, as its row and the list of sheets
  // do not (review 5b80f72 F03-30)
  if (s.open?.status === 'submitted') { notice.value = t('kc.wk.count_handed', { name: s.name }); return }
  if (s.open) { running.value = s.open.id; return }
  try { running.value = (await post<StockCount>(`${base}/stock/counts`, { sheet_id: s.id })).id } catch (e) { error.value = stockError(e) }
}
async function counted(v: StockCount) {
  running.value = 0
  notice.value = v.status === 'posted' ? t('kc.ct.r.taken', { no: v.no }) : v.status === 'voided' ? t('kc.ct.r.dropped', { no: v.no })
    : t('kc.ct.r.handed', { no: v.no })
  await load()
}
const card = ref<HTMLElement | null>(null)
// the template a checklist item asked for, and the item (今天没有 ticks it)
const asked = ref<{ tpl: number | null; mark: number | null } | null>(null)
function noneToday() { wasting.value = false; asked.value = null; notice.value = t('kc.tp.none_done') }
async function openAsked() {
  const what = props.open
  if (!what || !ov.value) return
  emit('opened')
  await nextTick()
  card.value?.scrollIntoView({ block: 'start' })
  if (what === 'receive') { receiving.value = true; return }
  const tp = /^tpl:(receive|waste):(\d+):(\d+)$/.exec(what)
  if (tp) {
    asked.value = { tpl: Number(tp[2]) || null, mark: Number(tp[3]) || null }
    notice.value = ''
    if (tp[1] === 'receive') receiving.value = true
    else wasting.value = true
    return
  }
  const by = /^(order|transfer|make):(\d+)$/.exec(what)
  if (by) {
    const id = Number(by[2])
    notice.value = ''
    if (by[1] !== 'make' && !orders.value.some(x => x.id === id) && !coming.value.some(x => x.id === id)) await load()
    if (by[1] === 'order') {
      const d = orders.value.find(x => x.id === id)
      if (d) order.value = d
      else notice.value = t('kc.sc.order_done', { no: '#' + id })
    } else if (by[1] === 'transfer') {
      const d = coming.value.find(x => x.id === id)
      if (d) taking.value = d
    } else if (makes.value?.semis.some(x => x.id === id)) { makePick.value = id; making.value = true }
    return
  }
  const s = sheets.value.find(x => what === 'count:' + x.id)
  if (s) await startCount(s)
}
onMounted(async () => { await load(); await openAsked() })
watch(() => props.open, () => openAsked())
// the low and the out first, then by name
const rank = (s?: string) => s === 'negative' || s === 'out' ? 0 : s === 'low' ? 1 : 2
const found = computed(() => {
  const w = q.value.trim().toLowerCase()
  return (ov.value?.items ?? []).filter(x => x.level?.status !== 'made' && (!w || x.name.toLowerCase().includes(w)))
    .sort((a, b) => rank(a.level?.status) - rank(b.level?.status) || a.name.localeCompare(b.name))
})
const shown = computed(() => found.value.slice(0, SHOW))
async function received(d: StockDoc) { receiving.value = false; order.value = null; notice.value = t('kc.rc.posted', { no: d.no }); await load() }
const leftN = (d: StockDoc) => d.lines.filter(l => leftOf(l) > 0).length
</script>

<template>
  <div v-if="ov?.settings.enabled || error" ref="card" class="card stack wstock" data-testid="work-stock">
    <div class="row between">
      <b>📦 {{ t('kc.wk.title') }}</b>
      <button v-if="ov && (may('receive') || may('waste') || may('view'))" class="btn small" data-testid="work-stock-scan" @click="scanning = true; notice = ''">⌗ {{ t('kc.sc.scan') }}</button>
    </div>
    <!-- four big buttons (docs/INVENTORY_FORM_DESIGN.md §12, Q14) -->
    <div v-if="ov" class="bigs">
      <button v-if="may('receive')" class="bb" :class="{ hot: orders.length || coming.length }" data-testid="work-stock-receive" @click="bigReceive">
        <span class="bi">🚚</span><b>{{ t('kc.wk.receive') }}</b>
        <small>{{ orders.length ? t('kc.bb.receive_sub', { n: orders.length }) : t('kc.bb.receive_sub0') }}</small></button>
      <button v-if="may('waste')" class="bb" data-testid="work-stock-waste" @click="bigWaste">
        <span class="bi">🗑️</span><b>{{ t('kc.wk.waste') }}</b><small>{{ t('kc.bb.waste_sub') }}</small></button>
      <button v-if="may('count')" class="bb" :disabled="!sheets.length" data-testid="work-stock-count" @click="bigCount">
        <span class="bi">🔢</span><b>{{ t('kc.wk.count') }}</b>
        <small>{{ counting ? t('kc.bb.count_on', { name: counting.name }) : sheets.length ? t('kc.bb.count_sub', { n: sheets.length }) : t('kc.bb.count_none') }}</small></button>
      <button v-if="makes?.semis.length" class="bb" data-testid="work-stock-make" @click="bigMake">
        <span class="bi">🍳</span><b>{{ t('kc.wk.make') }}</b><small>{{ t('kc.bb.make_sub', { n: makes.semis.length }) }}</small></button>
    </div>
    <div v-if="may('view') && may('receive')" class="small muted">{{ t('kc.wk.hint') }}</div>
    <div v-if="error" class="banner bad small">{{ error }}</div>
    <div v-if="notice" class="banner ok small" data-testid="work-stock-notice">{{ notice }}</div>
    <!-- 申请退货 (docs/INVENTORY_FORM_DESIGN.md §11, Q13) -->
    <WorkReturnAsks v-if="ov && may('return')" :base="base" @notice="m => notice = m" />
    <template v-if="ov">
      <template v-if="orders.length">
        <b class="small recent">{{ t('kc.b.o.waiting') }}</b>
        <div v-for="d in orders" :key="d.id" class="row between line" :data-doc="d.no" data-testid="work-order">
          <span><span class="code">{{ d.no }}</span> {{ docSupplier(d) }}
            <span class="muted small">{{ t('kc.b.o.line_n', { n: leftN(d) }) }}<span v-if="d.deliver_on"> · {{ d.deliver_on.slice(5) }}</span></span></span>
          <button class="btn small primary" data-act="receive" @click="order = d; notice = ''">{{ t('kc.b.o.receive') }}</button>
        </div>
      </template>
      <template v-if="coming.length">
        <b class="small recent">{{ t('kc.tf.wk.title') }}</b>
        <div v-for="d in coming" :key="d.id" class="row between line" :data-doc="d.no" data-testid="work-transfer">
          <span><span class="code">{{ d.no }}</span> {{ t('kc.tf.wk.from', { store: d.from_name }) }}
            <span class="muted small">{{ d.lines.map(l => `${l.name} ${qtyText(l.qty, l.unit)}`).join('、') }}</span></span>
          <button class="btn small primary" data-act="receive" @click="taking = d; notice = ''">{{ t('kc.tf.receive') }}</button>
        </div>
      </template>
      <template v-if="may('waste') && ov.expiring?.length">
        <b class="small recent">{{ t('kc.ex.title') }}</b>
        <div v-for="b in ov.expiring" :key="b.id" class="row between line" :data-stock="b.name" :data-batch="b.id" data-testid="work-expiring">
          <span>{{ b.name }} {{ qtyText(b.left, b.unit) }} <span class="pill" :class="b.days < 0 ? 'out' : 'low'">{{ daysText(b) }}</span>
            <span v-if="b.waiting" class="pill" data-testid="work-batch-waiting">{{ batchFree(b) > 0 ? t('kc.ex.waiting', { qty: qtyText(b.waiting, b.unit) }) : t('kc.ex.waiting_all') }}</span></span>
          <button v-if="batchFree(b) > 0" class="btn small" :class="{ primary: b.days < 0 }" data-act="write-off" @click="writeOffBatch(b)">{{ t('kc.ex.write_off') }}</button>
        </div>
      </template>
      <b v-if="may('count')" class="small recent">{{ t('kc.wk.count') }}</b>
      <div v-for="s in sheets" :key="s.id" class="row between line" :data-sheet="s.name">
        <span>{{ s.name }} <span class="muted small">{{ t('kc.ct.items_n', { n: s.rotate_days ? s.per_day ?? s.items : s.items }) }}</span></span>
        <span v-if="s.open?.status === 'submitted'" class="muted small">{{ t('kc.ct.status.submitted') }}</span>
        <button v-else class="btn small" :class="{ primary: !s.open }" data-act="count" @click="startCount(s)">
          {{ s.open ? t('kc.ct.continue') : t('kc.ct.start') }}</button>
      </div>
      <div v-if="may('count') && !sheets.length" class="muted small">{{ t('kc.wk.count_none') }}</div>
      <template v-if="wastes.length">
        <b class="small recent">{{ t('kc.wk.waste_mine') }}</b>
        <div v-for="w in wastes" :key="w.id" class="line small" :data-doc="w.no" :data-status="w.status">
          <div class="row between">
            <span><span class="code">{{ w.no }}</span> {{ wasteWhat(w) }} · {{ reasonName(w.reason) }}</span>
            <span class="row btns"><span class="pill" :class="'w-' + w.status">{{ t('kc.ws.st.' + w.status) }}</span>
              <button v-if="w.status === 'waiting'" class="btn small link" data-act="drop" @click="drop(w)">{{ t('kc.ws.drop') }}</button>
              <button v-else-if="undoable(w)" class="btn small link" data-act="undo" @click="undo(w)">{{ t('kc.ws.undo') }}</button></span>
          </div>
          <div v-if="w.status === 'rejected'" class="bad" data-testid="work-waste-back">{{ t('kc.ws.back_by', { name: w.voided_by, note: w.reject_note }) }}</div>
        </div>
      </template>
      <template v-if="makes?.docs.length">
        <b class="small recent">{{ t('kc.wk.make_mine') }}</b>
        <div v-for="d in makes.docs.slice(0, 5)" :key="d.id" class="row between line small" :data-doc="d.no" :data-status="d.status" data-testid="work-make">
          <span><span class="code">{{ d.no }}</span> {{ d.name }} +{{ qtyText(d.qty, d.unit) }}</span>
          <span class="muted">{{ d.status === 'voided' ? t('kc.mk.st.voided') : t('kc.mk.col.yield') + ' ' + yieldText(d.yield_bp) }}</span>
        </div>
      </template>
      <template v-if="ov.see_qty !== false">
        <input v-model="q" class="look" type="search" :placeholder="t('kc.wk.search')" data-testid="work-stock-search" />
        <div v-for="x in shown" :key="x.id" class="row between line" :data-stock="x.name" :data-status="x.counting ? 'counting' : x.level?.status">
          <span>{{ x.name }}</span>
          <!-- on a blind count now: no number until it is handed in (27.17) -->
          <span v-if="x.counting" class="pill counting" data-testid="work-stock-qty">🙈 {{ t('kc.ct.status.counting') }}</span>
          <span v-else class="pill" :class="x.level?.status ?? 'out'" data-testid="work-stock-qty">{{ bookText(x, x.level?.qty ?? 0) }}</span>
        </div>
        <div v-if="!found.length" class="muted small">{{ ov.items.length ? t('kc.none_match') : t('kc.empty') }}</div>
        <div v-else-if="found.length > SHOW" class="muted small">{{ t('kc.wk.more', { n: found.length - SHOW }) }}</div>
      </template>
      <template v-if="docs.length">
        <b class="small recent">{{ t('kc.wk.recent') }}</b>
        <div v-for="d in docs" :key="d.id" class="row between small" :data-doc="d.no">
          <span><span class="code">{{ d.no }}</span> {{ d.supplier_name }}</span>
          <span class="muted">{{ whenText(d.created_at) }} · {{ t('kc.rc.lines', { n: d.lines.length }) }}</span>
        </div>
      </template>
    </template>
    <ReceiveForm v-if="(receiving || order) && ov" :overview="ov" :base="base" :cur="cur" work :order="order" :tpl="order ? null : asked?.tpl"
      :start="order ? null : startRc"
      @close="receiving = false; order = null; asked = null; startRc = null" @done="d => { asked = null; startRc = null; received(d) }" />
    <TransferReceive v-if="taking" :base="base" :doc="taking" work @close="taking = null" @done="taken" />
    <CountRun v-if="running" :base="base" :id="running" work @close="running = 0; load()" @done="counted" />
    <MakeForm v-if="making && ov && makes" :base="base" :semis="makes.semis" :items="ov.items" :pick="makePick" work @close="making = false" @done="made" />
    <WasteForm v-if="wasting && ov" :base="base" :cur="cur" :items="ov.items" work :prefill="wprefill" :tpl="asked?.tpl" :mark="asked?.mark" :expiring="ov.expiring"
      :start="startWs"
      @close="wasting = false; wprefill = null; asked = null; startWs = null" @done="w => { asked = null; startWs = null; wasted(w) }" @none="noneToday" />
    <StockScan v-if="scanning && ov" :base="base" :orders="orders" :items="ov.items" :can="{ receive: may('receive'), waste: may('waste'), view: ov.see_qty !== false }"
      @close="scanning = false" @order="scannedOrder" @receive="scannedReceive" @waste="scannedWaste" />
    <!-- 收货 with orders or transfers waiting, 盘点 with more than one sheet: which one -->
    <div v-if="choosing" class="sheet-mask" @click.self="choosing = null">
      <div class="sheet center" data-testid="work-stock-choose" :data-what="choosing">
        <div class="sheet-head"><h2>{{ t(choosing === 'receive' ? 'kc.bb.pick_order' : 'kc.bb.pick_sheet') }}</h2></div>
        <div class="sheet-body stack">
          <template v-if="choosing === 'receive'">
            <button v-for="d in orders" :key="'o' + d.id" class="btn block choice" :data-doc="d.no" @click="choosing = null; order = d">
              <b>{{ d.no }} {{ docSupplier(d) }}</b> <span class="muted small">{{ t('kc.b.o.line_n', { n: leftN(d) }) }}<span v-if="d.deliver_on"> · {{ d.deliver_on.slice(5) }}</span></span></button>
            <button v-for="d in coming" :key="'t' + d.id" class="btn block choice" :data-doc="d.no" @click="choosing = null; taking = d">
              <b>{{ d.no }} {{ t('kc.tf.wk.from', { store: d.from_name }) }}</b></button>
            <button class="btn block" data-act="direct" @click="choosing = null; receiving = true">{{ t('kc.bb.no_order') }}</button>
          </template>
          <template v-else>
            <button v-for="x in sheets" :key="x.id" class="btn block choice" :data-sheet="x.name" :disabled="x.open?.status === 'submitted'"
              @click="choosing = null; startCount(x)"><b>{{ x.name }}</b>
              <span class="muted small">{{ x.open?.status === 'submitted' ? t('kc.ct.status.submitted') : x.open ? t('kc.ct.continue') : t('kc.ct.items_n', { n: x.rotate_days ? x.per_day ?? x.items : x.items }) }}</span></button>
          </template>
        </div>
        <div class="sheet-foot row"><button type="button" class="btn" @click="choosing = null">{{ t('close') }}</button></div>
      </div>
    </div>
  </div>
</template>

<style scoped>
.wstock { gap: 8px; }
.wstock input[type=search] { width: 100%; }
.line { border-top: 1px solid var(--line); padding-top: 6px; gap: 8px; }
.pill { font-size: 12.5px; padding: 1px 8px; border-radius: 999px; background: #e8f5ec; color: #1e7b3c; white-space: nowrap; }
.pill.low { background: #fff4e0; color: #9a5b00; }
.pill.out, .pill.negative { background: #fdecea; color: #b3261e; }
.pill.counting { background: #eef0f6; color: #4a5470; }
.recent { margin-top: 8px; }
.look { margin-top: 8px; }
.code { font-family: ui-monospace, monospace; font-size: 12px; }
.btns { gap: 6px; align-items: center; }
.pill.w-waiting { background: #fff4e0; color: #9a5b00; }
.pill.w-rejected { background: #fdecea; color: #b3261e; }
.pill.w-voided { background: #eee; color: #666; }
.bad { color: #b3261e; }
.bigs { display: grid; grid-template-columns: 1fr 1fr; gap: 10px; }
.bb { display: flex; flex-direction: column; align-items: flex-start; gap: 2px; text-align: start; padding: 14px 12px; border: 1px solid var(--line);
  border-radius: 14px; background: #fff; cursor: pointer; color: inherit; font: inherit; min-height: 96px; }
.bb b { font-size: 16px; }
.bb small { color: var(--muted); font-size: 12px; }
.bb .bi { font-size: 24px; line-height: 1; margin-bottom: 4px; }
.bb.hot { border-color: #e8692e; background: #fff1e8; }
.bb.hot b { color: #c2410c; }
.bb:disabled { opacity: .55; cursor: default; }
.choice { display: flex; flex-direction: column; align-items: flex-start; gap: 2px; text-align: start; }
</style>
