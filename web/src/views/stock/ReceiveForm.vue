<script setup lang="ts">
// 收货入库 (docs/INVENTORY_DESIGN.md §9.3): goods that came in without an
// order (直接入库), or against a purchase order line by line (what came,
// what was refused at the door, what came in place of what), with the fees
// and a photo of the delivery note; or a receipt corrected (更正) as it
// really was. The key of one form goes with every try, so a slow network
// never takes the goods in twice. On the workbench no amount shows: a
// price left empty against an order is the order's. Taking goods in without
// an order, a photo of the delivery note can be read into the lines (§9.3,
// when the platform turned it on): a draft to check, each line keeping its
// name on the note, remembered against the stock item once taken in. A
// supplier paid on the spot (现结) is paid here too, from the drawer, by
// transfer or by the owner (§9.5); what a staff purchase bought is taken in
// with it (一并入库, §9.7): no supplier, nothing owed, the money stays with
// the staff accounts.
import { computed, onMounted, reactive, ref } from 'vue'
import { get, newKey, post } from '../../api'
import { money, t, toMinor } from '../../i18n'
import { finePrice, qtyNum, scanned, stockError, toMilli, type StockDoc, type StockOverview } from '../../stock'
import { leftOf, PAY_WAYS, supplierName, type PayWay, type StaffPurchase, type Supplier } from '../../stockBuy'
import StockPhotos from './StockPhotos.vue'
import '../../stockExpiry'
import { type InvoiceResult } from '../../stockTools'

const props = defineProps<{ overview: StockOverview; base: string; cur: string; work?: boolean; order?: StockDoc | null; fix?: StockDoc | null }>()
const emit = defineEmits<{ close: []; done: [StockDoc] }>()

interface Line {
  stock_item_id: number; unit_id: number; qty: string; price: string; amount: string; byAmount: boolean
  // against an order: its line, what was ordered, what is refused, whether it came as something else
  order_line?: number; ordered?: string; orig?: number; origUnit?: number; rejected: string; sub: boolean
  // kept by its expiry (§13): the date on the goods, or the day they were made
  expires: string; byMade: boolean
  // read off the delivery note: its name there, how its stock item was found,
  // the unit written there and whether the unit chosen is surely it
  invoice?: string; match?: string; unitText?: string; unitSure?: boolean
}
const blank = (): Line => ({ stock_item_id: 0, unit_id: 0, qty: '', price: '', amount: '', byAmount: false, rejected: '', sub: false,
  expires: '', byMade: false })
// supplier_id −1: a staff purchase (request_id)
const f = reactive({ supplier: '', supplier_id: 0, request_id: 0, note: '', fee: '', photos: [] as number[], lines: [] as Line[] })
const pay = reactive({ on: false, way: 'cash' as PayWay, amount: '', ref: '' })
const key = newKey()
const error = ref('')
const busy = ref(false)
const shooting = ref(false)
const items = computed(() => props.overview.items)
const itemOf = (id: number) => items.value.find(x => x.id === id)
const suppliers = ref<Supplier[]>([])
const against = computed(() => props.order ?? null)
const priceText = (p: number | undefined | null) => p == null ? '' : String(p / 100)

function fill() {
  const o = props.order
  const x = props.fix
  if (o) {
    f.supplier_id = o.supplier_id ?? 0
    f.lines = o.lines.filter(l => leftOf(l) > 0).map(l => ({
      ...blank(), stock_item_id: l.stock_item_id, unit_id: l.unit_id ?? 0, qty: qtyNum(leftOf(l)), order_line: l.id, orig: l.stock_item_id, origUnit: l.unit_id ?? 0,
      ordered: `${qtyNum(l.unit_qty)} ${l.unit_name}`, price: priceText(l.price),
    }))
  } else if (x) {
    f.supplier_id = x.supplier_id ?? 0
    f.supplier = x.supplier_id ? '' : x.supplier_name
    f.note = x.note
    f.fee = x.fee ? String(x.fee / 100) : ''
    f.lines = x.lines.map(l => ({
      ...blank(), stock_item_id: l.stock_item_id, unit_id: l.unit_id ?? 0, qty: qtyNum(l.unit_qty), order_line: l.order_line,
      orig: l.sub_for ?? l.stock_item_id, origUnit: l.unit_id ?? 0, sub: !!l.sub_for, rejected: l.rejected ? qtyNum(Math.round(l.rejected * l.unit_qty / (l.qty || 1))) : '',
      price: l.price != null ? priceText(l.price) : '', amount: l.price == null && l.amount != null ? String(l.amount / 100) : '',
      byAmount: l.price == null && l.amount != null, expires: l.expires_on ?? '', invoice: l.invoice_name || undefined,
    }))
  }
  if (!f.lines.length) f.lines.push(blank())
}
fill()
const purchases = ref<StaffPurchase[]>([])
onMounted(async () => {
  try { suppliers.value = (await get<{ suppliers: Supplier[] }>(`${props.base}/stock/suppliers`)).suppliers } catch { /* free text only */ }
  if (!props.order && !props.fix) {
    try { purchases.value = (await get<{ purchases: StaffPurchase[] }>(`${props.base}/stock/staff-purchases`)).purchases } catch { /* none */ }
  }
  if (props.order) pay.on = picked.value?.terms === 'cash'
})
// paid on the spot: who may pay, a supplier picked, not a correction; on for
// a supplier paid on the spot (现结)
const canPay = computed(() => !!props.overview.can_pay && !props.work && !props.fix && (f.supplier_id > 0 || !!props.order?.supplier_id))
const picked = computed(() => suppliers.value.find(s => s.id === (f.supplier_id > 0 ? f.supplier_id : props.order?.supplier_id)))
function supplierPicked() {
  pay.on = picked.value?.terms === 'cash'
  if (f.supplier_id === -1 && purchases.value.length === 1) f.request_id = purchases.value[0].id
}
const supName = computed(() => supplierName(suppliers.value.find(s => s.id === f.supplier_id) ?? (props.order ? { name: props.order.supplier_name, market: props.order.market } : null)))

function pick(l: Line) {
  const it = itemOf(l.stock_item_id)
  l.unit_id = (it?.units.find(u => u.buy_default) ?? it?.units[0])?.id ?? 0
}
// the last price in the unit bought, for a hint
function last(l: Line): string {
  const it = itemOf(l.stock_item_id)
  const p = it?.level?.last_price
  if (p == null || !it) return ''
  const u = it.units.find(x => x.id === l.unit_id)
  return finePrice(u ? Math.round(p * u.factor / 1000) : p, props.cur)
}
function lineAmount(l: Line): number {
  if (l.byAmount) return toMinor(l.amount)
  return Math.round(Number(l.qty || 0) * toMinor(l.price))
}
const total = computed(() => f.lines.reduce((s, l) => s + (l.stock_item_id ? lineAmount(l) : 0), 0) + toMinor(f.fee))
// against an order on the workbench the prices are the order's, unseen
const showTotal = computed(() => !(props.work && against.value))
const short = (l: Line) => {
  if (!l.order_line || l.sub) return ''
  const left = props.order?.lines.find(x => x.id === l.order_line)
  const n = left ? leftOf(left) / 1000 - Number(l.qty || 0) : 0
  return n > 0 ? t('kc.b.r.short', { n: qtyNum(Math.round(n * 1000)) }) : ''
}
// back to what was ordered, in its unit
function unsub(l: Line) {
  if (l.sub || !l.orig) return
  l.stock_item_id = l.orig; l.unit_id = l.origUnit ?? 0
}
const subName = (l: Line) => l.sub && l.orig && l.orig !== l.stock_item_id ? itemOf(l.orig)?.name ?? '' : ''

// 拍送货单识别 (§9.3): goods in without an order; the last photo taken is read
const canRead = computed(() => !!props.overview.invoice_read && !props.order && !props.fix)
const reading = ref(false)
const readMsg = ref('')
const readBad = ref(false)
const noteTotal = ref<number | null>(null)
async function readNote() {
  const photo = f.photos[f.photos.length - 1]
  if (!photo || reading.value) return
  reading.value = true; readMsg.value = ''; readBad.value = false; error.value = ''
  try {
    const r = await post<InvoiceResult>(`${props.base}/stock/invoice-read`, { photo_id: photo, supplier_id: f.supplier_id || null })
    if (r.failed) { readBad.value = true; readMsg.value = t('kc.iv.f.' + r.failed); return }
    if (!r.read || r.read.kind !== 'invoice') { readBad.value = true; readMsg.value = t('kc.iv.k.' + (r.read?.kind ?? 'unreadable')); return }
    const kept = f.lines.filter(l => l.stock_item_id && (Number(l.qty) > 0 || l.price))
    f.lines = [...kept, ...r.lines.map(x => ({
      ...blank(), stock_item_id: x.stock_item_id, unit_id: x.unit_id ?? 0, qty: x.unit_qty ? qtyNum(x.unit_qty) : '', price: priceText(x.price),
      invoice: x.name, match: x.match, unitText: x.unit_text, unitSure: x.unit_sure,
    }))]
    if (!f.lines.length) f.lines.push(blank())
    if (!f.supplier_id && r.supplier_id) f.supplier_id = r.supplier_id
    else if (!f.supplier_id && !f.supplier && r.read.supplier) f.supplier = r.read.supplier.slice(0, 60)
    noteTotal.value = r.total
    readMsg.value = t('kc.iv.done', { n: r.lines.length }) + ' · ' + t('kc.iv.left', { n: r.left })
  } catch (e) { readBad.value = true; readMsg.value = stockError(e) } finally { reading.value = false }
}
// the note's total against the lines (and the fees)
const totalCheck = computed(() => {
  if (noteTotal.value == null || !showTotal.value) return ''
  return noteTotal.value === total.value ? t('kc.iv.total_ok', { amount: money(noteTotal.value, props.cur) })
    : t('kc.iv.total_off', { amount: money(noteTotal.value, props.cur), sum: money(total.value, props.cur) })
})
const unitWarn = (l: Line) => !!(l.invoice && l.stock_item_id && l.unitText && !l.unitSure)

// 扫条码 (§5.5): a code jumps to its line, one more of its unit; a new
// line when there is none
const code = ref('')
const scanNote = ref('')
async function scan() {
  const c = code.value.trim()
  code.value = ''
  if (!c) return
  let hit = scanned(items.value, c)
  if (!hit) {
    try {
      const h = await get<{ stock_item_id: number; unit_id: number | null }>(`${props.base}/stock/barcodes/${encodeURIComponent(c)}`)
      const it = itemOf(h.stock_item_id)
      if (it) hit = { item: it, unit: h.unit_id ?? 0 }
    } catch { /* not found */ }
  }
  if (!hit) { scanNote.value = t('kc.rc.scan_none', { code: c }); return }
  const { item, unit } = hit
  let l = f.lines.find(x => x.stock_item_id === item.id && x.unit_id === unit)
  if (!l) {
    l = f.lines.find(x => !x.stock_item_id)
    if (!l) { l = blank(); f.lines.push(l) }
    l.stock_item_id = item.id; l.unit_id = unit; l.qty = '0'
  }
  l.qty = String(Number(l.qty || 0) + 1)
  scanNote.value = t('kc.rc.scan_hit', { name: item.name, unit: item.units.find(u => u.id === unit)?.name ?? item.unit })
}

async function save() {
  const lines = f.lines.filter(l => l.stock_item_id && (Number(l.qty) > 0 || (l.order_line && Number(l.rejected) > 0)))
  if (!lines.length) { error.value = t('kc.rc.need_line'); return }
  if (f.supplier_id === -1 && !f.request_id) { error.value = t('kc.b.r.from_buy'); return }
  error.value = ''; busy.value = true
  const paid = canPay.value && pay.on ? { way: pay.way, amount: pay.amount === '' ? total.value : toMinor(pay.amount), ref: pay.way === 'bank' ? pay.ref : '' } : null
  const body = {
    supplier_name: f.supplier_id ? '' : f.supplier, supplier_id: f.supplier_id > 0 ? f.supplier_id : null, order_id: props.order?.id ?? null,
    staff_request_id: f.supplier_id === -1 ? f.request_id : null, pay: paid,
    note: f.note, fee: toMinor(f.fee), photo_ids: f.photos,
    lines: lines.map(l => ({ stock_item_id: l.stock_item_id, unit_id: l.unit_id || null, unit_qty: toMilli(l.qty), price: toMinor(l.price),
      amount: l.byAmount ? toMinor(l.amount) : null, order_line: l.order_line ?? null, rejected: toMilli(l.rejected),
      expires_on: itemOf(l.stock_item_id)?.expiry && !l.byMade ? l.expires : '', made_on: itemOf(l.stock_item_id)?.expiry && l.byMade ? l.expires : '',
      invoice_name: l.invoice ?? '' })),
  }
  try {
    const url = props.fix ? `${props.base}/stock/receipts/${props.fix.id}/correct` : `${props.base}/stock/receipts`
    emit('done', await post<StockDoc>(url, body, { 'Idempotency-Key': key }))
  } catch (e) { error.value = stockError(e) } finally { busy.value = false }
}
</script>

<template>
  <div class="sheet-mask" @click.self="emit('close')">
    <form class="sheet center wide" data-testid="receive-form" :data-order="order?.no" @submit.prevent="save">
      <div class="sheet-head"><h2>{{ fix ? t('kc.b.r.fix_title', { no: fix.no }) : order ? t('kc.b.r.title', { name: supName }) : t('kc.rc.new') }}</h2>
        <span v-if="order" class="ox-code">{{ order.no }}</span></div>
      <div class="sheet-body stack">
        <div v-if="error" class="banner bad" data-testid="receive-error">{{ error }}</div>
        <p v-if="fix" class="small muted">{{ t('kc.b.r.fix_hint') }}</p>
        <section v-if="canRead" class="ivbox" data-testid="invoice-box">
          <b>📄 {{ t('kc.iv.title') }}</b>
          <p class="small muted">{{ t('kc.iv.hint') }}</p>
          <StockPhotos v-model="f.photos" :base="base" :label="t('kc.b.r.photos')" @error="e => error = e" @busy="b => shooting = b" />
          <div class="row ivgo">
            <button type="button" class="btn primary small" :disabled="!f.photos.length || reading || shooting" data-testid="invoice-read" @click="readNote">
              {{ reading ? t('kc.iv.reading') : f.photos.length > 1 ? t('kc.iv.read_last') : t('kc.iv.read') }}</button>
            <span v-if="readMsg" class="small" :class="readBad ? 'bad-text' : 'muted'" data-testid="invoice-msg">{{ readMsg }}</span>
          </div>
        </section>
        <div class="grid2">
          <label v-if="!order" class="field"><span>{{ t('kc.rc.supplier') }}</span>
            <select v-model="f.supplier_id" data-testid="receive-supplier-pick" :disabled="!!fix?.staff_request_id" @change="supplierPicked">
              <option :value="0">{{ t('kc.b.r.other') }}</option>
              <option v-for="s in suppliers" :key="s.id" :value="s.id">{{ supplierName(s) }}</option>
              <option v-if="purchases.length" :value="-1">{{ t('kc.b.r.from_buy') }}</option></select>
            <select v-if="f.supplier_id === -1" v-model="f.request_id" data-testid="receive-purchase">
              <option :value="0" disabled>{{ t('kc.b.r.from_buy') }}</option>
              <option v-for="p in purchases" :key="p.id" :value="p.id">{{ p.no }} {{ p.title }} · {{ p.name }}</option></select>
            <small v-if="f.supplier_id === -1" class="muted">{{ t('kc.b.r.buy_hint') }}</small>
            <input v-if="!f.supplier_id" v-model="f.supplier" maxlength="60" :placeholder="t('kc.rc.supplier_ph')" data-testid="receive-supplier" /></label>
          <div v-else class="field"><span>{{ t('kc.rc.supplier') }}</span><b>{{ supName }}</b></div>
          <label class="field"><span>{{ t('kc.rc.note') }}</span><input v-model="f.note" maxlength="300" data-testid="receive-note" /></label>
        </div>
        <label class="field scan"><span>{{ t('kc.rc.scan') }}</span>
          <input v-model="code" inputmode="numeric" autocomplete="off" maxlength="32" :placeholder="t('kc.rc.scan_ph')" data-testid="receive-scan"
            @keydown.enter.prevent="scan" />
          <small v-if="scanNote" class="muted" data-testid="receive-scan-note">{{ scanNote }}</small></label>
        <div v-for="(l, i) in f.lines" :key="i" class="rline" :class="{ ord: l.order_line }" data-testid="receive-line" :data-order-line="l.order_line">
          <div v-if="l.invoice" class="ivline small" data-testid="receive-invoice">
            <span v-if="!l.stock_item_id" class="ox-pill warn">{{ t('kc.iv.pick', { name: l.invoice }) }}</span>
            <template v-else><span class="muted">{{ t('kc.iv.on_note', { name: l.invoice }) }}</span>
              <span v-if="l.match" class="ox-pill info">{{ t('kc.iv.m.' + l.match) }}</span></template>
            <span v-if="unitWarn(l)" class="ox-pill warn" data-testid="receive-unit-check">{{ t('kc.iv.unit_check', { unit: l.unitText ?? '' }) }}</span>
          </div>
          <div v-if="l.order_line" class="ohead small">
            <span v-if="l.ordered" class="muted">{{ t('kc.b.o.col.ordered') }} {{ l.ordered }}</span>
            <span v-if="short(l)" class="ox-pill warn" data-testid="receive-short">{{ short(l) }}</span>
            <span v-if="subName(l)" class="ox-pill info">{{ t('kc.b.r.sub_for', { name: subName(l) }) }}</span>
            <label class="check sub"><input v-model="l.sub" type="checkbox" data-testid="receive-sub" @change="unsub(l)" />{{ t('kc.b.r.sub') }}</label>
          </div>
          <select v-model="l.stock_item_id" class="it" data-testid="receive-item" :disabled="!!l.order_line && !l.sub" @change="pick(l)">
            <option :value="0" disabled>{{ t('kc.it.pick') }}</option>
            <option v-for="x in items" :key="x.id" :value="x.id">{{ x.name }}</option></select>
          <input v-model="l.qty" type="number" min="0" step="any" :placeholder="l.order_line ? t('kc.b.r.got') : t('kc.rc.qty')" :aria-label="t('kc.rc.qty')" data-testid="receive-qty" />
          <select v-model="l.unit_id" :aria-label="t('kc.rc.unit')" data-testid="receive-unit">
            <option :value="0">{{ itemOf(l.stock_item_id)?.unit ?? '' }}</option>
            <option v-for="u in itemOf(l.stock_item_id)?.units ?? []" :key="u.id" :value="u.id">{{ u.name }}</option></select>
          <input v-model="l.price" type="number" min="0" step="any" :placeholder="l.order_line && !l.sub ? t('kc.b.r.price_order') : t('kc.rc.price')"
            :aria-label="t('kc.rc.price')" data-testid="receive-price" @input="l.byAmount = false" />
          <input v-if="showTotal" :value="l.byAmount ? l.amount : (lineAmount(l) / 100).toFixed(2)" type="number" min="0" step="0.01" :aria-label="t('kc.rc.amount')"
            data-testid="receive-amount" @input="l.amount = ($event.target as HTMLInputElement).value; l.byAmount = true" />
          <span v-else></span>
          <button v-if="!l.order_line" type="button" class="btn small danger" :aria-label="t('delete')" @click="f.lines.splice(i, 1)">×</button>
          <span v-else></span>
          <label v-if="l.order_line" class="field rej"><span class="small muted">{{ t('kc.b.r.rejected') }}</span>
            <input v-model="l.rejected" type="number" min="0" step="any" data-testid="receive-rejected" /></label>
          <div v-if="itemOf(l.stock_item_id)?.expiry" class="exp small" data-testid="receive-expiry">
            <select v-if="itemOf(l.stock_item_id)?.shelf_days != null" v-model="l.byMade" :aria-label="t('kc.ex.expires')">
              <option :value="false">{{ t('kc.ex.by_expiry') }}</option><option :value="true">{{ t('kc.ex.by_made') }}</option></select>
            <span v-else>{{ t('kc.ex.expires') }}</span>
            <input v-model="l.expires" type="date" :aria-label="l.byMade ? t('kc.ex.made') : t('kc.ex.expires')" data-testid="receive-expires" />
            <span v-if="itemOf(l.stock_item_id)?.shelf_days != null && !l.expires" class="muted">{{ t('kc.ex.auto', { n: itemOf(l.stock_item_id)!.shelf_days! }) }}</span>
          </div>
          <small v-if="last(l)" class="muted hint">{{ t('kc.rc.last', { price: last(l) }) }}</small>
        </div>
        <div class="row between">
          <button v-if="f.lines.length < 100" type="button" class="btn small" data-testid="receive-add" @click="f.lines.push(blank())">＋ {{ t('kc.rc.add_line') }}</button>
        </div>
        <label class="field fee"><span>{{ t('kc.b.r.fee') }}</span>
          <input v-model="f.fee" type="number" min="0" step="0.01" data-testid="receive-fee" /></label>
        <StockPhotos v-if="!canRead" v-model="f.photos" :base="base" :label="t('kc.b.r.photos')" @error="e => error = e" @busy="b => shooting = b" />
        <b v-if="showTotal" class="total" data-testid="receive-total">{{ t('kc.rc.total', { amount: money(total, cur) }) }}</b>
        <section v-if="canPay" class="paybox" data-testid="receive-pay">
          <label class="check"><input v-model="pay.on" type="checkbox" data-testid="receive-pay-on" /><b>{{ t('kc.b.p.on_spot') }}</b>
            <span class="small muted">{{ t('kc.b.p.on_spot_hint') }}</span></label>
          <div v-if="pay.on" class="grid3">
            <select v-model="pay.way" :aria-label="t('kc.b.p.way')" data-testid="receive-pay-way">
              <option v-for="w in PAY_WAYS" :key="w" :value="w">{{ t('kc.b.p.w.' + w) }}</option></select>
            <input v-model="pay.amount" type="number" min="0" step="0.01" :placeholder="(total / 100).toFixed(2)" :aria-label="t('kc.b.p.amount')" data-testid="receive-pay-amount" />
            <input v-if="pay.way === 'bank'" v-model="pay.ref" maxlength="60" :placeholder="t('kc.b.p.ref')" data-testid="receive-pay-ref" />
            <small class="muted full">{{ t('kc.b.p.w_hint.' + pay.way) }}</small>
          </div>
        </section>
        <span v-if="totalCheck" class="small total" :class="noteTotal === total ? 'muted' : 'bad-text'" data-testid="invoice-total">{{ totalCheck }}</span>
        <p v-if="f.lines.some(l => l.invoice)" class="small muted">{{ t('kc.iv.remember') }}</p>
      </div>
      <div class="sheet-foot row">
        <button type="button" class="btn grow" @click="emit('close')">{{ t('cancel') }}</button>
        <button class="btn primary grow" :disabled="busy || shooting" data-testid="receive-post">{{ fix ? t('kc.b.r.fix') : t('kc.rc.post') }}</button>
      </div>
    </form>
  </div>
</template>

<style scoped>
.stack { display: grid; gap: 10px; }
.grid2 { display: grid; grid-template-columns: 1fr 1fr; gap: 0 12px; }
.grid2 .field select + input { margin-top: 6px; }
.rline { display: grid; grid-template-columns: minmax(0, 2fr) 80px 80px 90px 100px auto; gap: 6px; align-items: center; }
.rline.ord { border: 1px solid var(--line); border-radius: 10px; padding: 8px; }
.rline .hint, .rline .ohead, .rline .exp, .rline .ivline { grid-column: 1 / -1; }
.ivline { display: flex; gap: 6px; align-items: center; flex-wrap: wrap; }
.ivbox { border: 1px dashed var(--line); border-radius: 12px; padding: 10px 12px; display: grid; gap: 6px; }
.ivbox p { margin: 0; }
.ivgo { gap: 10px; align-items: center; flex-wrap: wrap; }
.bad-text { color: var(--brand); }
.rline .exp { display: flex; gap: 8px; align-items: center; flex-wrap: wrap; }
.rline .exp select, .rline .exp input { width: auto; }
.rline .hint { margin-top: -2px; }
.ohead { display: flex; gap: 8px; align-items: center; flex-wrap: wrap; }
.ohead .sub { margin-inline-start: auto; }
.rline .rej { grid-column: 1 / -1; display: flex; gap: 8px; align-items: center; margin: 0; }
.rline .rej input { width: 90px; }
.fee input { max-width: 160px; }
.total { justify-self: end; }
.paybox { border: 1px solid var(--line); border-radius: 12px; padding: 10px 12px; display: grid; gap: 8px; }
.paybox .check { display: flex; gap: 8px; align-items: center; flex-wrap: wrap; }
.grid3 { display: grid; grid-template-columns: 1fr 1fr 1fr; gap: 6px; }
.grid3 .full { grid-column: 1 / -1; }
.sheet.wide { max-width: 760px; }
@media (max-width: 640px) {
  .grid2 { grid-template-columns: 1fr; }
  .rline { grid-template-columns: 1fr 1fr 1fr; border-bottom: 1px dashed var(--line); padding-bottom: 8px; }
  .rline .it { grid-column: 1 / -1; }
}
</style>
