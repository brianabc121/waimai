<script setup lang="ts">
// 申请退货 on the workbench (docs/INVENTORY_FORM_DESIGN.md §11, Q13), for who
// was ticked 申请退货: pick the goods-in (from a supplier, the last 7 days),
// the item, how many (at most what came less what was asked), why, photos
// (a must) and a note, and it goes to the owner; no stock or money moves
// till someone decides it. The person's own asks of the last 30 days below,
// what became of each (sent back, written off, or no and why).
import { computed, onMounted, ref } from 'vue'
import { newKey, get, post } from '../../api'
import { t, whenText } from '../../i18n'
import { qtyNum, qtyText, stockError, toMilli, unitLabel } from '../../stock'
import { ASK_REASONS, type AskReceipt, type ReturnAsk, type ReturnAskList } from '../../stockReturnAsk'
import StockPhotos from '../stock/StockPhotos.vue'

const props = defineProps<{ base: string }>()
const emit = defineEmits<{ notice: [string] }>()
const list = ref<ReturnAskList | null>(null)
const error = ref('')
// the list on its way: 申请退货 tapped before it is here waits for it, so the
// one goods-in and its one line are picked as they are after it came
let loading: Promise<void> = Promise.resolve()
async function fetchList() {
  try { list.value = await get<ReturnAskList>(`${props.base}/stock/return-requests`); error.value = '' } catch (e) { error.value = stockError(e) }
}
function load() { loading = fetchList(); return loading }
onMounted(load)
const receipts = computed<AskReceipt[]>(() => list.value?.receipts ?? [])
const mine = computed<ReturnAsk[]>(() => (list.value?.asks ?? []).slice(0, 8))

const open = ref(false)
const f = ref({ receipt: 0, line: 0, qty: '', reason: 'broken', note: '', photos: [] as number[] })
const busy = ref(false)
const shooting = ref(false)
const formError = ref('')
let key = newKey()
const receipt = computed(() => receipts.value.find(r => r.id === f.value.receipt) ?? null)
const line = computed(() => receipt.value?.lines.find(l => l.id === f.value.line) ?? null)
async function start() {
  await loading
  f.value = { receipt: receipts.value.length === 1 ? receipts.value[0].id : 0, line: 0, qty: '', reason: 'broken', note: '', photos: [] }
  if (receipt.value?.lines.filter(l => l.left > 0).length === 1) pickLine(receipt.value.lines.find(l => l.left > 0)!.id)
  formError.value = ''; key = newKey(); open.value = true
}
function pickReceipt(id: number) {
  f.value.receipt = id; f.value.line = 0; f.value.qty = ''
  const left = receipt.value?.lines.filter(l => l.left > 0) ?? []
  if (left.length === 1) pickLine(left[0].id)
}
function pickLine(id: number) { f.value.line = id; f.value.qty = '' }
async function send() {
  const l = line.value
  const q = toMilli(f.value.qty)
  if (!l || !(q > 0) || q > l.left) { formError.value = t('kc.ra.need_qty'); return }
  if (!f.value.photos.length) { formError.value = t('kc.ra.need_photo'); return }
  busy.value = true; formError.value = ''
  try {
    await post<ReturnAsk>(`${props.base}/stock/return-requests`, { line_id: l.id, unit_qty: q, reason: f.value.reason, note: f.value.note,
      photo_ids: f.value.photos }, { 'Idempotency-Key': key })
    open.value = false
    emit('notice', t('kc.ra.sent'))
    await load()
  } catch (e) { formError.value = stockError(e) } finally { busy.value = false }
}
const pill = (s: string) => s === 'returned' ? 'ok' : s === 'rejected' ? 'out' : s === 'wasted' ? 'w-voided' : 'low'
</script>

<template>
  <div class="wra" data-testid="work-return">
    <button class="btn block ask" data-testid="work-return-ask" @click="start">
      <span>↩️ <b>{{ t('kc.ra.ask') }}</b></span><small class="muted">{{ t('kc.ra.ask_sub') }}</small></button>
    <div v-if="error" class="banner bad small">{{ error }}</div>
    <template v-if="mine.length">
      <b class="small recent">{{ t('kc.ra.mine') }}</b>
      <div v-for="a in mine" :key="a.id" class="rline small" data-testid="work-return-mine" :data-ask="a.id" :data-status="a.status">
        <div class="rtop">
          <span>{{ a.name }} {{ qtyText(a.unit_qty, a.unit_name || a.unit) }} · {{ t('kc.b.t.r.' + a.reason) }}</span>
          <span class="pill" :class="pill(a.status)">{{ t('kc.ra.st.' + a.status) }}</span>
        </div>
        <div class="muted">{{ whenText(a.at) }}<span v-if="a.doc_no" class="code"> · {{ a.doc_no }}</span></div>
        <div v-if="a.status === 'rejected'" class="bad" data-testid="work-return-no">{{ t('kc.ra.no_by', { name: a.decided_by ?? '', note: a.reject_note ?? '' }) }}</div>
      </div>
    </template>

    <div v-if="open" class="sheet-mask" @click.self="open = false">
      <form class="sheet center" data-testid="return-ask-form" @submit.prevent="send">
        <div class="sheet-head"><h2>{{ t('kc.ra.title') }}</h2></div>
        <div class="sheet-body stack">
          <div v-if="formError" class="banner bad small" data-testid="return-ask-form-error">{{ formError }}</div>
          <b class="small">{{ t('kc.ra.pick_receipt') }}</b>
          <div v-if="!receipts.length" class="muted small" data-testid="return-ask-nothing">{{ t('kc.ra.no_receipts') }}</div>
          <div class="rchips">
            <button v-for="r in receipts" :key="r.id" type="button" class="rchip" :class="{ on: f.receipt === r.id }" data-testid="return-ask-receipt"
              :data-doc="r.no" @click="pickReceipt(r.id)"><b>{{ r.supplier }}</b><small>{{ r.no }} · {{ whenText(r.at) }}</small></button>
          </div>
          <template v-if="receipt">
            <b class="small">{{ t('kc.ra.pick_line') }}</b>
            <div class="rchips">
              <button v-for="l in receipt.lines" :key="l.id" type="button" class="rchip" :class="{ on: f.line === l.id }" :disabled="l.left <= 0"
                data-testid="return-ask-line" :data-stock="l.name" @click="pickLine(l.id)"><b>{{ l.name }}</b>
                <small>{{ t('kc.ra.came', { qty: qtyText(l.unit_qty, l.unit_name) }) }} · {{ l.left > 0 ? t('kc.ra.left', { qty: qtyText(l.left, l.unit_name) }) : t('kc.ra.none_left') }}</small></button>
            </div>
          </template>
          <template v-if="line">
            <label class="field"><span>{{ t('kc.ra.qty') }}（{{ unitLabel(line.unit_name) }}）</span>
              <input v-model="f.qty" type="number" min="0" step="any" inputmode="decimal" :placeholder="qtyNum(line.left)" data-testid="return-ask-qty" /></label>
            <b class="small">{{ t('kc.ra.reason') }}</b>
            <div class="rchips">
              <button v-for="r in ASK_REASONS" :key="r" type="button" class="rchip one" :class="{ on: f.reason === r }" :data-reason="r" @click="f.reason = r">{{ t('kc.b.t.r.' + r) }}</button>
            </div>
            <StockPhotos v-model="f.photos" :base="base" :label="t('kc.ra.photo')" @error="e => formError = e" @busy="b => shooting = b" />
            <label class="field"><span>{{ t('kc.ra.note') }}</span><input v-model="f.note" maxlength="300" data-testid="return-ask-note" /></label>
          </template>
        </div>
        <div class="sheet-foot row">
          <button type="button" class="btn grow" @click="open = false">{{ t('cancel') }}</button>
          <button class="btn primary grow" :disabled="busy || shooting || !line" data-testid="return-ask-send">{{ t('kc.ra.send') }}</button>
        </div>
      </form>
    </div>
  </div>
</template>

<style scoped>
.wra { display: grid; gap: 8px; }
.ask { display: flex; justify-content: space-between; align-items: center; gap: 8px; text-align: start; flex-wrap: wrap; }
.recent { margin-top: 4px; }
.rline { border-top: 1px solid var(--line); padding-top: 6px; display: block; }
.rtop { display: flex; justify-content: space-between; align-items: center; gap: 8px; }
.pill { font-size: 12.5px; padding: 1px 8px; border-radius: 999px; background: #e8f5ec; color: #1e7b3c; white-space: nowrap; }
.pill.low { background: #fff4e0; color: #9a5b00; }
.pill.out { background: #fdecea; color: #b3261e; }
.pill.w-voided { background: #eee; color: #555; }
.code { font-family: ui-monospace, monospace; font-size: 12px; }
.bad { color: #b3261e; }
.stack { display: grid; gap: 10px; }
.rchips { display: flex; flex-wrap: wrap; gap: 8px; }
.rchip { display: flex; flex-direction: column; align-items: flex-start; gap: 2px; padding: 8px 12px; border: 1px solid var(--line); border-radius: 12px;
  background: #fff; color: inherit; font: inherit; cursor: pointer; text-align: start; }
.rchip small { color: var(--muted); font-size: 12px; }
.rchip.on { border-color: #e8692e; background: #fff1e8; }
.rchip:disabled { opacity: .5; cursor: default; }
.rchip.one { flex-direction: row; }
</style>
