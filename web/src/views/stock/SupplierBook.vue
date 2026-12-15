<script setup lang="ts">
// A supplier's account at the store (docs/INVENTORY_DESIGN.md §9.5, third
// batch, second part): what is owed and since which receipts, by when; the
// payments, money given back and discounts (each undone within 7 days); the
// account line by line; and a statement for a stretch of days to check
// against the supplier's own, copied or printed. Every button that moves
// money sends one key per form, so a slow network never pays twice.
import { computed, onMounted, reactive, ref } from 'vue'
import { get, newKey, post } from '../../api'
import { money, t, toMinor, whenText } from '../../i18n'
import { stockError } from '../../stock'
import {
  entryKind, PAY_WAYS, supplierName, termsText,
  type MoveKind, type PayWay, type SupplierBook, type SupplierMove, type SupplierStatement,
} from '../../stockBuy'
import StockPhotos from './StockPhotos.vue'
import { entryOffText } from '../../stockReceipts'
import { storeDay } from '../../storeDay'

const props = defineProps<{ base: string; cur: string; supplierId: number; tz?: string }>()
const emit = defineEmits<{ close: []; changed: [] }>()
const book = ref<SupplierBook | null>(null)
const error = ref('')
const notice = ref('')
async function load() {
  try { book.value = await get<SupplierBook>(`${props.base}/stock/suppliers/${props.supplierId}/book`); error.value = '' } catch (e) { error.value = stockError(e) }
}
onMounted(load)
const name = computed(() => book.value ? supplierName(book.value.supplier) : '')
const m = (n: number) => money(n, props.cur)
// the store's day, not the server's (review 5b80f72 F05b-5)
const day = (iso: string) => iso ? storeDay(iso, props.tz).slice(5) : ''

// ---- pay, money back, a discount ----
const form = reactive({ open: false, kind: 'pay' as MoveKind, amount: '', way: 'cash' as PayWay, ref: '', note: '', docs: [] as number[], photos: [] as number[] })
let key = ''
const busy = ref(false)
const shooting = ref(false)
function start(kind: MoveKind) {
  const b = book.value
  if (!b) return
  Object.assign(form, { open: true, kind, ref: '', note: '', photos: [], docs: [], way: kind === 'refund' ? 'bank' : 'cash', amount: '' })
  if (kind === 'pay') {
    form.docs = b.bills.map(x => x.doc_id)
    form.amount = b.due > 0 ? String(b.due / 100) : ''
  } else if (kind === 'refund' && b.due < 0) form.amount = String(-b.due / 100)
  key = newKey(); notice.value = ''; error.value = ''
}
function tick() {
  const b = book.value
  if (!b) return
  form.amount = String(b.bills.filter(x => form.docs.includes(x.doc_id)).reduce((s, x) => s + x.open, 0) / 100)
}
const most = computed(() => {
  const b = book.value
  if (!b) return 0
  return form.kind === 'refund' ? Math.max(0, -b.due) : form.kind === 'discount' ? Math.max(0, b.due) : 0
})
const ways = computed<PayWay[]>(() => form.kind === 'refund' ? PAY_WAYS.filter(w => w !== 'owner') : PAY_WAYS)
async function save() {
  const amount = toMinor(form.amount)
  if (amount <= 0) { error.value = t('kc.b.p.amount'); return }
  busy.value = true; error.value = ''
  try {
    const mv = await post<SupplierMove>(`${props.base}/stock/suppliers/${props.supplierId}/money`, {
      kind: form.kind, amount, way: form.kind === 'discount' ? '' : form.way, ref: form.ref, note: form.note,
      docs: form.kind === 'pay' ? form.docs : [], photo_ids: form.photos,
    }, { 'Idempotency-Key': key })
    form.open = false
    notice.value = t('kc.b.p.done.' + mv.kind, { amount: m(mv.amount) })
    await load(); emit('changed')
  } catch (e) { error.value = stockError(e) } finally { busy.value = false }
}
async function undo(mv: SupplierMove) {
  if (!confirm(t('kc.b.p.undo_confirm', { amount: m(mv.amount) }))) return
  try {
    await post(`${props.base}/stock/supplier-moves/${mv.id}/undo`, {}, { 'Idempotency-Key': newKey() })
    notice.value = t('kc.b.p.undone')
    await load(); emit('changed')
  } catch (e) { error.value = stockError(e) }
}
const moveText = (mv: SupplierMove) => mv.way ? `${t('kc.b.d.k.' + mv.kind)} · ${t('kc.b.p.w.' + mv.way)}` : t('kc.b.d.k.' + mv.kind)

// ---- the statement ----
const st = ref<SupplierStatement | null>(null)
const span = reactive({ from: '', to: '' })
async function statement() {
  try {
    const q = span.from && span.to ? `?from=${span.from}&to=${span.to}` : ''
    st.value = await get<SupplierStatement>(`${props.base}/stock/suppliers/${props.supplierId}/statement${q}`)
    span.from = st.value.from; span.to = st.value.to
    error.value = ''
  } catch (e) { error.value = stockError(e) }
}
// the text to send the supplier: one line a receipt, a return, a payment
const stText = computed(() => {
  const s = st.value
  if (!s) return ''
  const rows = s.entries.map(e => `${day(e.at)} ${entryKind(e)}${e.doc_no ? ' ' + e.doc_no : ''}${e.ref ? ' ' + e.ref : ''}  ${m(e.amount)}  → ${m(e.balance)}` +
    (e.off ?? []).map(o => '\n    ' + entryOffText(o)).join(''))
  return [t('kc.b.st.title', { name: supplierName(s.supplier) }), `${s.from} ~ ${s.to}`,
    `${t('kc.b.st.opening')} ${m(s.opening)}`, ...rows, `${t('kc.b.st.closing')} ${m(s.closing)}`].join('\n')
})
const copied = ref(false)
async function copy() {
  try { await navigator.clipboard.writeText(stText.value); copied.value = true; setTimeout(() => { copied.value = false }, 2000) } catch { /* shown below */ }
}
const print = () => window.print()
</script>

<template>
  <div class="sheet-mask" @click.self="emit('close')">
    <div class="sheet center wide" data-testid="supplier-book">
      <div class="sheet-head row between"><h2>{{ t('kc.b.d.book_title', { name }) }}</h2>
        <b v-if="book" class="ox-money" data-testid="book-due">{{ book.due < 0 ? t('kc.b.p.owes_us', { amount: m(-book.due) }) : t('kc.b.d.due', { amount: m(book.due) }) }}</b></div>
      <div v-if="book" class="sheet-body stack">
        <div v-if="error" class="banner bad" data-testid="book-error">{{ error }}</div>
        <div v-if="notice" class="banner ok" data-testid="book-notice">{{ notice }}</div>
        <div class="row acts">
          <span class="small muted grow">{{ termsText(book.supplier) }}</span>
          <button class="btn primary small" data-testid="book-pay" @click="start('pay')">{{ t('kc.b.p.pay') }}</button>
          <button class="btn small" data-testid="book-discount" :disabled="book.due <= 0" @click="start('discount')">{{ t('kc.b.p.discount') }}</button>
          <button class="btn small" data-testid="book-refund" :disabled="book.due >= 0" @click="start('refund')">{{ t('kc.b.p.refund') }}</button>
          <button class="btn small" data-testid="book-statement" @click="statement">{{ t('kc.b.p.statement') }}</button>
        </div>

        <!-- pay, money back, a discount -->
        <form v-if="form.open" class="ox-panel pay" data-testid="money-form" :data-kind="form.kind" @submit.prevent="save">
          <h3>{{ t('kc.b.p.title.' + form.kind, { name }) }}</h3>
          <p class="small muted">{{ form.kind === 'discount' ? t('kc.b.p.discount_hint') : form.kind === 'refund' ? t('kc.b.p.refund_hint') : t('kc.b.p.undo_hint') }}</p>
          <div v-if="form.kind === 'pay' && book.bills.length" class="bills">
            <span class="small"><b>{{ t('kc.b.p.bills') }}</b> · <span class="muted">{{ t('kc.b.p.bills_hint') }}</span></span>
            <label v-for="b in book.bills" :key="b.doc_id" class="check" data-testid="money-bill" :data-doc="b.no">
              <input v-model="form.docs" type="checkbox" :value="b.doc_id" @change="tick" />
              <span class="ox-code">{{ b.no }}</span> <span class="muted">{{ day(b.at) }}</span> {{ t('kc.b.p.open_amt', { amount: m(b.open) }) }}
              <span v-if="b.late" class="ox-pill bad">{{ t('kc.b.p.late') }}</span><span v-else-if="b.soon" class="ox-pill warn">{{ t('kc.b.p.soon') }}</span></label>
          </div>
          <div class="grid2">
            <label class="field"><span>{{ t('kc.b.p.amount') }}</span>
              <input v-model="form.amount" type="number" min="0.01" step="0.01" required data-testid="money-amount" />
              <small v-if="most" class="muted">{{ t('kc.b.p.most', { amount: m(most) }) }}</small></label>
            <label v-if="form.kind !== 'discount'" class="field"><span>{{ form.kind === 'refund' ? t('kc.b.p.way_back') : t('kc.b.p.way') }}</span>
              <select v-model="form.way" data-testid="money-way">
                <option v-for="w in ways" :key="w" :value="w">{{ t('kc.b.p.w.' + w) }}</option></select>
              <small class="muted">{{ t('kc.b.p.w_hint.' + form.way) }}</small></label>
            <label v-if="form.kind !== 'discount' && form.way === 'bank'" class="field"><span>{{ t('kc.b.p.ref') }}</span>
              <input v-model="form.ref" maxlength="60" data-testid="money-ref" /></label>
            <label class="field"><span>{{ t('kc.b.p.note') }}</span><input v-model="form.note" maxlength="200" data-testid="money-note" /></label>
          </div>
          <StockPhotos v-if="form.kind !== 'discount'" v-model="form.photos" :base="base"
            :label="t(form.kind === 'pay' ? 'kc.b.p.shot' : form.kind === 'refund' ? 'kc.b.p.shot_back' : 'kc.b.r.photos')" @error="e => error = e" @busy="b => shooting = b" />
          <div class="row acts">
            <button type="button" class="btn" @click="form.open = false">{{ t('cancel') }}</button>
            <button class="btn primary" :disabled="busy || shooting" data-testid="money-save">{{ t('kc.b.p.save') }}</button>
          </div>
        </form>

        <!-- the statement -->
        <section v-if="st" class="ox-panel statement" data-testid="statement">
          <div class="row between"><h3>{{ t('kc.b.st.title', { name: supplierName(st.supplier) }) }}</h3>
            <span class="row acts">
              <label class="inl">{{ t('kc.b.st.from') }} <input v-model="span.from" type="date" data-testid="st-from" /></label>
              <label class="inl">{{ t('kc.b.st.to') }} <input v-model="span.to" type="date" data-testid="st-to" /></label>
              <button class="btn small" @click="statement">{{ t('kc.b.st.show') }}</button></span></div>
          <div class="ox-stats">
            <div class="ox-stat"><span class="l">{{ t('kc.b.st.opening') }}</span><b class="v" data-testid="st-opening">{{ m(st.opening) }}</b></div>
            <div class="ox-stat"><span class="l">{{ t('kc.b.st.bought') }}</span><b class="v" data-testid="st-bought">{{ m(st.bought) }}</b></div>
            <div class="ox-stat"><span class="l">{{ t('kc.b.st.back') }}</span><b class="v">{{ m(st.back) }}</b></div>
            <div class="ox-stat"><span class="l">{{ t('kc.b.st.off') }}</span><b class="v" data-testid="st-off">{{ m(st.off) }}</b></div>
            <div class="ox-stat"><span class="l">{{ t('kc.b.st.paid') }}</span><b class="v" data-testid="st-paid">{{ m(st.paid) }}</b></div>
            <div class="ox-stat"><span class="l">{{ t('kc.b.st.closing') }}</span><b class="v" data-testid="st-closing">{{ m(st.closing) }}</b></div>
          </div>
          <table class="data">
            <tbody>
              <tr v-for="(e, i) in st.entries" :key="i" data-testid="st-entry" :data-kind="e.kind">
                <td class="nowrap">{{ day(e.at) }}</td><td>{{ entryKind(e) }}</td><td><span v-if="e.doc_no" class="ox-code">{{ e.doc_no }}</span> {{ e.ref }}
                  <div v-for="(o, k) in e.off ?? []" :key="k" class="small offl" data-testid="st-off">{{ entryOffText(o) }}</div></td>
                <td class="right ox-money">{{ m(e.amount) }}</td><td class="right ox-money">{{ m(e.balance) }}</td></tr>
              <tr v-if="!st.entries.length"><td colspan="5" class="ox-empty">{{ t('kc.b.st.none') }}</td></tr>
            </tbody>
          </table>
          <div class="row acts noprint">
            <button class="btn small" data-testid="st-copy" @click="copy">{{ copied ? t('kc.b.o.copied') : t('kc.b.st.copy') }}</button>
            <button class="btn small" @click="print">{{ t('kc.b.st.print') }}</button>
            <button class="btn small link" @click="st = null">{{ t('close') }}</button>
          </div>
        </section>

        <!-- receipts not paid off -->
        <section class="ox-panel">
          <h3>{{ t('kc.b.p.open') }}</h3>
          <div v-for="b in book.bills" :key="b.doc_id" class="row between brow" data-testid="book-bill" :data-doc="b.no">
            <span><span class="ox-code">{{ b.no }}</span> <span class="small muted">{{ whenText(b.at) }} · {{ m(b.amount) }}</span></span>
            <span class="row acts"><span v-if="b.due_on" class="small muted">{{ t('kc.b.p.due_on', { day: b.due_on }) }}</span>
              <span v-if="b.late" class="ox-pill bad">{{ t('kc.b.p.late') }}</span><span v-else-if="b.soon" class="ox-pill warn">{{ t('kc.b.p.soon') }}</span>
              <b class="ox-money">{{ t('kc.b.p.open_amt', { amount: m(b.open) }) }}</b></span>
          </div>
          <div v-if="!book.bills.length" class="small muted">{{ t('kc.b.p.open_none') }}</div>
        </section>

        <!-- payments -->
        <section v-if="book.moves.length" class="ox-panel">
          <h3>{{ t('kc.b.p.moves') }}</h3>
          <div v-for="mv in book.moves" :key="mv.id" class="row between brow" :class="{ undone: mv.undone_at }" data-testid="book-move" :data-kind="mv.kind" :data-way="mv.way">
            <span>{{ moveText(mv) }} <b class="ox-money">{{ m(mv.amount) }}</b>
              <span class="small muted"> · {{ whenText(mv.at) }} · {{ mv.by }}<template v-if="mv.ref"> · {{ mv.ref }}</template>
                <template v-if="mv.doc_nos.length"> · {{ mv.doc_nos.join('、') }}</template><template v-if="mv.note"> · {{ mv.note }}</template></span></span>
            <span v-if="mv.undone_at" class="ox-pill">{{ t('kc.b.p.undone') }}</span>
            <button v-else-if="mv.may_undo" class="btn small link danger" data-act="undo" @click="undo(mv)">{{ t('kc.b.p.undo') }}</button>
          </div>
        </section>

        <!-- the account line by line -->
        <table class="data">
          <thead><tr><th>{{ t('kc.col.time') }}</th><th>{{ t('kc.col.kind') }}</th><th>{{ t('kc.col.ref') }}</th><th class="right">{{ t('kc.b.d.col.amount') }}</th>
            <th class="right">{{ t('kc.b.d.col.balance') }}</th><th>{{ t('kc.col.by') }}</th></tr></thead>
          <tbody>
            <tr v-for="(e, i) in book.entries" :key="i" data-testid="book-entry" :data-kind="e.kind">
              <td class="nowrap">{{ whenText(e.at) }}</td><td>{{ entryKind(e) }}</td>
              <td><span v-if="e.doc_no" class="ox-code">{{ e.doc_no }}</span> <span v-if="e.ref" class="small muted">{{ e.ref }}</span>
                <div v-for="(o, k) in e.off ?? []" :key="k" class="small offl" data-testid="book-off">{{ entryOffText(o) }}</div></td>
              <td class="right ox-money">{{ m(e.amount) }}</td><td class="right ox-money">{{ m(e.balance) }}</td><td>{{ e.by }}</td>
            </tr>
            <tr v-if="!book.entries.length"><td colspan="6" class="ox-empty">{{ t('kc.b.d.none') }}</td></tr>
          </tbody>
        </table>
      </div>
      <div v-else-if="error" class="sheet-body"><div class="banner bad">{{ error }}</div></div>
      <div class="sheet-foot row"><button class="btn grow" @click="emit('close')">{{ t('close') }}</button></div>
    </div>
  </div>
</template>

<style scoped>
.offl { color: #a15c07; }
.stack { display: grid; gap: 12px; }
.acts { gap: 8px; align-items: center; justify-content: flex-end; flex-wrap: wrap; }
.grow { flex: 1; }
.pay, .statement { display: grid; gap: 8px; }
.pay h3, .statement h3, .ox-panel h3 { margin: 0 0 4px; font-size: 15px; }
.pay p { margin: 0; }
.bills { display: grid; gap: 4px; }
.bills .check { display: flex; gap: 6px; align-items: center; flex-wrap: wrap; }
.grid2 { display: grid; grid-template-columns: 1fr 1fr; gap: 0 12px; }
.brow { gap: 10px; border-top: 1px solid var(--line); padding: 6px 0; flex-wrap: wrap; }
.brow:first-of-type { border-top: 0; }
.brow.undone { opacity: .55; text-decoration: line-through; }
.inl { display: inline-flex; gap: 4px; align-items: center; font-size: 13px; }
.inl input { width: auto; }
.sheet.wide { max-width: 760px; }
@media (max-width: 640px) { .grid2 { grid-template-columns: 1fr; } }
@media print {
  .noprint, .sheet-foot, .sheet-head, .acts, .pay { display: none !important; }
}
</style>
