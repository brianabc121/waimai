<script setup lang="ts">
// 收货入库 in the back office (docs/INVENTORY_DESIGN.md §9.3, made easier by
// docs/INVENTORY_FORM_DESIGN.md §7): the orders still waiting for goods; the
// receipts, by what is off (short, refused with its photo, dearer, given)
// and how each was paid (due on the month's day, paid from the drawer by
// whom, the owner); on the right what is to look at once (知道了), the text
// with the photos' links to send the supplier, closing an order that will
// not come; how each supplier delivered this month; the opening stocks.
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { blob, get, post } from '../../api'
import { money, t, whenText } from '../../i18n'
import { can } from '../../session'
import { qtyText, stockError, type StockDoc, type StockOverview } from '../../stock'
import { docSupplier, pctUp } from '../../stockBuy'
import { reasonText } from '../../stockReceive'
import {
  docGift, docOff, docPills, inTab, inUnit, lookLines, payText, RECEIPT_TABS, supplierText, toLook,
  type ReceiptTab, type SupplierDelivery,
} from '../../stockReceipts'

const props = defineProps<{ base: string; cur: string; overview: StockOverview; manage: boolean }>()
const emit = defineEmits<{ receive: [StockDoc]; fix: [StockDoc]; changed: [] }>()
const error = ref('')
const notice = ref('')
const costs = computed(() => !!props.overview.can_cost)
const buyer = computed(() => can('inventory.purchase'))

const docs = ref<StockDoc[]>([])
const openings = ref<StockDoc[]>([])
const waiting = ref<StockDoc[]>([])
async function load() {
  try {
    const [r, o, w] = await Promise.all([get<{ docs: StockDoc[] }>(`${props.base}/stock/receipts`), get<{ docs: StockDoc[] }>(`${props.base}/stock/openings`),
      get<{ docs: StockDoc[] }>(`${props.base}/stock/orders?open=1`).catch(() => ({ docs: [] as StockDoc[] }))])
    docs.value = r.docs; openings.value = o.docs; waiting.value = w.docs
    error.value = ''
    for (const d of looks.value) void pictures(d)
    if (props.manage) await loadDeliveries()
  } catch (e) { error.value = stockError(e) }
}
onMounted(load)
defineExpose({ load })

// ---- the list ----
const tab = ref<ReceiptTab>('all')
const shown = computed(() => docs.value.filter(d => inTab(d, tab.value)))
const tabN = (x: ReceiptTab) => x === 'all' ? docs.value.length : docs.value.filter(d => inTab(d, x)).length
// the receipt shown open, by its id: what it shows is the one in the list
// now, so a reload after a correction shows the corrected receipt and no
// 更正 left on it (review 5b80f72 F05a-19)
const openId = ref(0)
const open = computed(() => openId.value ? docs.value.find(d => d.id === openId.value) ?? null : null)
// each photo fetched once (one in flight is waited on, not fetched again)
// and its object URL let go when the panel goes (F05a-17)
const pics = ref<Record<number, string>>({})
const fetching = new Map<number, Promise<void>>()
let gone = false
function picture(id: number): Promise<void> {
  if (pics.value[id]) return Promise.resolve()
  let p = fetching.get(id)
  if (!p) {
    p = blob(`${props.base}/stock/photos/${id}`)
      .then(u => { if (gone) URL.revokeObjectURL(u); else pics.value[id] = u })
      .catch(() => { /* gone */ })
      .finally(() => fetching.delete(id))
    fetching.set(id, p)
  }
  return p
}
async function pictures(d: StockDoc) {
  for (const id of [...(d.photos ?? []), ...d.lines.flatMap(l => l.photos ?? []), ...(d.pay_photos ?? [])]) await picture(id)
}
onBeforeUnmount(() => {
  gone = true
  for (const u of Object.values(pics.value)) URL.revokeObjectURL(u)
  pics.value = {}
})
function show(d: StockDoc) {
  openId.value = openId.value === d.id ? 0 : d.id
  if (open.value) void pictures(open.value)
}
const canFix = (d: StockDoc) => props.manage && d.status === 'posted' && !!d.fix_until && new Date(d.fix_until).getTime() > Date.now()
const canUndo = (d: StockDoc) => props.manage && d.status === 'posted' && !!d.undo_until && new Date(d.undo_until).getTime() > Date.now()
async function undo(d: StockDoc) {
  if (!confirm(t('kc.op.undo_confirm', { no: d.no }))) return
  try {
    await post(`${props.base}/stock/openings/${d.id}/undo`, {})
    notice.value = t('kc.op.undone') + ' ' + d.no
    await load()
    emit('changed')
  } catch (e) { error.value = stockError(e) }
}

// ---- 收货要你看的 ----
const looks = computed(() => props.manage ? docs.value.filter(toLook) : [])
async function seen(d: StockDoc) {
  try {
    await post(`${props.base}/stock/receipts/${d.id}/seen`, {})
    d.seen_at = new Date().toISOString()
    notice.value = ''
  } catch (e) { error.value = stockError(e) }
}
const texts = ref<Record<number, string>>({})
async function send(d: StockDoc) {
  try {
    const r = await get<{ links: Record<string, string> }>(`${props.base}/stock/receipts/${d.id}/links`)
    const want = new Set(d.lines.flatMap(l => (l.rejected ?? 0) > 0 ? l.photos ?? [] : []).concat(d.photos ?? []))
    const links = Object.entries(r.links).filter(([id]) => want.has(Number(id))).map(([, p]) => location.origin + p)
    texts.value[d.id] = supplierText(d, links, !d.order_open, props.overview.timezone)
  } catch (e) { error.value = stockError(e) }
}
const copied = ref(0)
async function copy(d: StockDoc) {
  try { await navigator.clipboard.writeText(texts.value[d.id] ?? ''); copied.value = d.id } catch { copied.value = 0 }
}
async function closeOrder(d: StockDoc) {
  if (!d.order_id || !confirm(t('kc.rp.close_confirm', { no: d.order_no ?? '' }))) return
  try {
    await post(`${props.base}/stock/orders/${d.order_id}/close`, {})
    notice.value = t('kc.rp.closed', { no: d.order_no ?? '' })
    await load()
    emit('changed')
  } catch (e) { error.value = stockError(e) }
}

// ---- how each supplier delivered ----
const deliveries = ref<SupplierDelivery[]>([])
const month = ref('')
async function loadDeliveries() {
  try {
    const r = await get<{ month: string; suppliers: SupplierDelivery[] }>(`${props.base}/stock/deliveries${month.value ? `?month=${month.value}` : ''}`)
    deliveries.value = r.suppliers; month.value = r.month
  } catch (e) { error.value = stockError(e) }
}
</script>

<template>
  <div class="rpanel" data-testid="receipts-panel">
    <div v-if="error" class="banner bad" data-testid="receipts-error">{{ error }}</div>
    <div v-if="notice" class="banner ok" data-testid="receipts-notice">{{ notice }}</div>
    <div class="cols" :class="{ two: looks.length }">
      <div class="main">
        <section v-if="waiting.length" class="ox-panel waiting" data-testid="stock-waiting">
          <div class="ox-panel-h"><h2>{{ t('kc.b.o.waiting') }} <span class="n">{{ waiting.length }}</span></h2></div>
          <div v-for="d in waiting" :key="d.id" class="row between oprow" :data-doc="d.no">
            <span><span class="ox-code">{{ d.no }}</span> <b>{{ docSupplier(d) }}</b>
              <span class="small muted"> · {{ t('kc.b.o.line_n', { n: d.lines.length }) }}<span v-if="d.deliver_on"> · {{ t('kc.b.o.deliver') }} {{ d.deliver_on.slice(5) }}</span></span>
              <span class="ox-pill" :class="d.status === 'partial' ? 'warn' : 'info'"> {{ t('kc.b.o.st.' + d.status) }}</span></span>
            <button class="btn small primary" data-act="receive" @click="emit('receive', d); notice = ''">{{ t('kc.b.o.receive') }}</button>
          </div>
        </section>
        <nav class="ox-tabs sub" data-testid="receipts-tabs">
          <button v-for="x in RECEIPT_TABS" :key="x" :class="{ on: tab === x }" :data-tab="x" @click="tab = x">{{ t('kc.rp.t.' + x) }}
            <span class="n muted">{{ tabN(x) }}</span></button>
        </nav>
        <div class="ox-scroll">
          <table class="data" data-testid="stock-receipts">
            <thead><tr><th>{{ t('kc.col.ref') }}</th><th>{{ t('kc.col.time') }}</th><th>{{ t('kc.rc.supplier') }}</th><th class="right">{{ t('kc.rc.amount') }}</th>
              <th>{{ t('kc.rp.col.off') }}</th><th>{{ t('kc.rp.col.pay') }}</th><th>{{ t('kc.col.by') }}</th></tr></thead>
            <tbody>
              <template v-for="d in shown" :key="d.id">
                <tr class="click" :data-doc="d.no" :data-status="d.status" @click="show(d)">
                  <td><span class="ox-code">{{ d.no }}</span> <span class="small muted">{{ t('kc.rc.lines', { n: d.lines.length }) }}</span>
                    <span v-if="d.corrected_no" class="ox-pill bad" data-testid="receipt-corrected">{{ t('kc.b.r.corrected', { no: d.corrected_no }) }}</span>
                    <span v-if="d.corrects_no" class="ox-pill info">{{ t('kc.b.r.corrects', { no: d.corrects_no }) }}</span></td>
                  <td :data-label="t('kc.col.time')">{{ whenText(d.created_at) }}</td>
                  <td :data-label="t('kc.rc.supplier')">{{ docSupplier(d) }}
                    <div v-if="d.order_no" class="small muted">{{ t('kc.b.r.from_order', { no: d.order_no }) }}</div></td>
                  <td class="right ox-money" :data-label="t('kc.rc.amount')">{{ d.total != null ? money(d.total, cur) : '—' }}</td>
                  <td :data-label="t('kc.rp.col.off')"><span class="pills">
                    <span v-for="p in docPills(d)" :key="p.id" class="ox-pill" :class="p.kind" :data-testid="'receipt-' + p.id">{{ p.text }}</span></span></td>
                  <td :data-label="t('kc.rp.col.pay')" class="small" data-testid="receipt-pay">{{ payText(d, cur) }}</td>
                  <td :data-label="t('kc.col.by')">{{ d.by }}</td>
                </tr>
                <tr v-if="open?.id === d.id" class="lines"><td colspan="7">
                  <div v-for="(l, i) in open.lines" :key="i" class="row between small" data-testid="receipt-line" :data-stock="l.name">
                    <span>{{ l.name }}
                      <span v-if="l.sub_for_name" class="ox-pill info">{{ t('kc.b.r.sub_for', { name: l.sub_for_name }) }}</span>
                      <span v-if="l.short" class="ox-pill warn">{{ t('kc.rv.short', { n: inUnit(l.short, l) }) }}</span>
                      <span v-if="l.rejected" class="ox-pill bad">{{ t('kc.rv.rejected', { n: inUnit(l.rejected, l) }) }}<template v-if="l.reject_reason">{{ t('kc.rp.l.why', { why: reasonText(l.reject_reason) }) }}</template></span>
                      <span v-if="l.gift" class="ox-pill info">{{ t('kc.rv.gift_pill') }}</span>
                      <span v-if="l.price_up" class="ox-pill warn">{{ t('kc.b.r.up', { pct: pctUp(l.price_up) }) }}</span></span>
                    <span>{{ qtyText(l.unit_qty, l.unit_name) }}<span v-if="l.unit_name !== l.unit" class="muted"> = {{ qtyText(l.qty, l.unit) }}</span>
                      <span v-if="l.price != null && costs" class="muted"> × {{ money(l.price, cur) }}</span></span>
                    <span class="ox-money">{{ l.amount != null ? money(l.amount, cur) : '' }}</span>
                    <span v-if="l.photos?.length" class="pics wide"><img v-for="id in l.photos" :key="id" :src="pics[id]" alt="" /></span></div>
                  <div v-if="open.fee" class="row between small"><span>{{ t('kc.b.r.fee_name') }}</span><span class="ox-money">{{ money(open.fee, cur) }}</span></div>
                  <div v-if="open.note" class="small muted">{{ open.note }}</div>
                  <div v-if="open.photos?.length" class="pics"><img v-for="id in open.photos" :key="id" :src="pics[id]" alt="" /></div>
                  <div v-if="open.pay_photos?.length" class="pics"><span class="small muted">{{ t('kc.rp.receipt_photo') }}</span>
                    <img v-for="id in open.pay_photos" :key="id" :src="pics[id]" alt="" /></div>
                  <div v-if="canFix(open)" class="row between small">
                    <span class="muted">{{ t('kc.b.r.fix_until', { when: whenText(open.fix_until!) }) }}</span>
                    <button class="btn small" data-act="fix" @click.stop="emit('fix', open!); notice = ''">{{ t('kc.b.r.fix') }}</button></div>
                </td></tr>
              </template>
              <tr v-if="!shown.length"><td colspan="7" class="ox-empty">{{ t('kc.rc.none') }}</td></tr>
            </tbody>
          </table>
        </div>

        <section v-if="manage" class="ox-panel deliveries" data-testid="receipts-suppliers">
          <div class="ox-panel-h row between"><div><h2>{{ t('kc.rp.d.title') }}</h2><p class="small muted">{{ t('kc.rp.d.hint') }}</p></div>
            <label class="field inl"><span class="small muted">{{ t('kc.rp.d.month') }}</span>
              <input v-model="month" type="month" data-testid="receipts-month" @change="loadDeliveries" /></label></div>
          <div class="ox-scroll">
            <table class="data">
              <thead><tr><th>{{ t('kc.rp.d.sup') }}</th><th class="right">{{ t('kc.rp.d.n') }}</th><th class="right">{{ t('kc.rp.d.exact') }}</th>
                <th class="right">{{ t('kc.gd.col.short') }}</th><th class="right">{{ t('kc.gd.col.rejected') }}</th><th class="right">{{ t('kc.rp.t.up') }}</th>
                <th v-if="costs" class="right">{{ t('kc.rp.d.off') }}</th></tr></thead>
              <tbody>
                <tr v-for="s in deliveries" :key="s.supplier_id" data-testid="delivery-row" :data-supplier="s.name">
                  <td>{{ s.name }}</td><td class="right">{{ s.receipts }}</td>
                  <td class="right" data-testid="delivery-exact">{{ s.ordered ? t('kc.rp.d.exact_of', { n: s.exact, of: s.ordered }) : '—' }}</td>
                  <td class="right" :class="{ warnc: s.short }">{{ s.short }}</td><td class="right" :class="{ badc: s.rejected }">{{ s.rejected }}</td>
                  <td class="right" :class="{ warnc: s.up }">{{ s.up }}</td>
                  <td v-if="costs" class="right ox-money" data-testid="delivery-off">{{ s.off != null ? money(s.off, cur) : '' }}</td>
                </tr>
                <tr v-if="!deliveries.length"><td :colspan="costs ? 7 : 6" class="ox-empty">{{ t('kc.rp.d.none') }}</td></tr>
              </tbody>
            </table>
          </div>
        </section>

        <section v-if="openings.length" class="ox-panel openings" data-testid="stock-openings">
          <div class="ox-panel-h"><h2>{{ t('kc.op.list') }}</h2></div>
          <div v-for="d in openings" :key="d.id" class="row between oprow" :data-doc="d.no" :data-status="d.status">
            <span><span class="ox-code">{{ d.no }}</span> <span class="small muted">{{ whenText(d.created_at) }} · {{ t('kc.rc.lines', { n: d.lines.length }) }} · {{ d.by }}</span></span>
            <span class="row acts">
              <span v-if="d.total != null" class="ox-money">{{ money(d.total, cur) }}</span>
              <span v-if="d.status === 'voided'" class="ox-pill bad">{{ t('kc.op.undone') }}</span>
              <template v-else-if="canUndo(d)">
                <span class="small muted">{{ t('kc.op.undo_until', { when: whenText(d.undo_until!) }) }}</span>
                <button class="btn small danger" data-act="undo" @click="undo(d)">{{ t('kc.op.undo') }}</button></template>
            </span>
          </div>
        </section>
      </div>

      <!-- 收货要你看的 (效果图 06 右) -->
      <aside v-if="looks.length" class="ox-panel look" data-testid="receipts-look">
        <div class="ox-panel-h"><h2>{{ t('kc.rp.look') }} <span class="n">{{ looks.length }}</span></h2>
          <p class="small muted">{{ t('kc.rp.look_hint') }}</p></div>
        <div v-for="d in looks" :key="d.id" class="lcard" data-testid="look-card" :data-doc="d.no">
          <div class="row between"><span><span class="ox-code">{{ d.no }}</span> <b>{{ docSupplier(d) }}</b></span>
            <span class="small muted">{{ whenText(d.created_at) }} · {{ d.by }}</span></div>
          <div v-for="(x, k) in lookLines(d, cur)" :key="k" class="small lline" :class="x.kind">{{ x.text }}</div>
          <div class="pics">
            <img v-for="id in d.lines.flatMap(l => l.photos ?? [])" :key="id" :src="pics[id]" :alt="t('kc.rp.photo')" />
            <img v-for="id in d.pay_photos ?? []" :key="'p' + id" :src="pics[id]" :alt="t('kc.rp.receipt_photo')" /></div>
          <div class="row acts">
            <button class="btn small primary" data-act="seen" @click="seen(d)">{{ docGift(d) && !docOff(d) ? t('kc.rp.ok') : t('kc.rp.seen') }}</button>
            <button v-if="docOff(d)" class="btn small" data-act="send" @click="send(d)">{{ t('kc.rp.send') }}</button>
            <button v-if="docOff(d) && d.order_open && buyer" class="btn small danger" data-act="close" @click="closeOrder(d)">{{ t('kc.rp.close') }}</button>
            <button v-if="docGift(d) && canFix(d)" class="btn small" data-act="fix" @click="emit('fix', d)">{{ t('kc.b.r.fix') }}</button>
          </div>
          <div v-if="texts[d.id]" class="sendbox">
            <textarea readonly rows="6" :value="texts[d.id]" data-testid="look-text" />
            <div class="row between small"><span v-if="copied === d.id" class="okt" data-testid="look-copied">{{ t('kc.rp.copied') }}</span><span v-else></span>
              <button class="btn small" data-act="copy" @click="copy(d)">{{ t('kc.rp.copy') }}</button></div>
          </div>
        </div>
      </aside>
    </div>
  </div>
</template>

<style scoped>
.cols { display: grid; gap: 14px; }
.cols.two { grid-template-columns: minmax(0, 1fr) 340px; align-items: start; }
.main { display: grid; gap: 14px; min-width: 0; }
.waiting { display: grid; gap: 8px; }
.oprow { gap: 8px; flex-wrap: wrap; border-top: 1px solid var(--line); padding-top: 8px; }
.oprow .acts { gap: 8px; align-items: center; }
.openings, .deliveries { display: grid; gap: 8px; }
tr.click { cursor: pointer; }
tr.lines td { background: #fdf8f1; display: grid; gap: 4px; }
.pills { display: flex; gap: 4px; flex-wrap: wrap; }
.pics { display: flex; gap: 6px; flex-wrap: wrap; align-items: center; }
.pics img { width: 96px; height: 96px; object-fit: cover; border-radius: 8px; }
.pics.wide { flex-basis: 100%; }
.look { display: grid; gap: 10px; position: sticky; top: 8px; }
.look .ox-panel-h p { margin: 2px 0 0; }
.lcard { border: 1px solid var(--line); border-radius: 10px; padding: 8px 10px; display: grid; gap: 4px; background: #fff; }
.lcard .pics img { width: 64px; height: 64px; }
.lline.bad { color: var(--brand); }
.lline.warn { color: #a15c07; }
.acts { gap: 6px; flex-wrap: wrap; }
.sendbox { display: grid; gap: 4px; }
.sendbox textarea { width: 100%; font-size: 12px; }
.okt { color: var(--ok); }
.warnc { color: #a15c07; font-weight: 600; }
.badc { color: var(--brand); font-weight: 600; }
.inl { margin: 0; display: flex; align-items: center; gap: 6px; }
.inl input { width: auto; }
@media (max-width: 1100px) { .cols.two { grid-template-columns: 1fr; } .look { position: static; order: -1; } }
</style>
