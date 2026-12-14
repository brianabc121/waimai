<script setup lang="ts">
// 店员申请 · 等你确认 (docs/INVENTORY_FORM_DESIGN.md §11, Q13): on top of
// 进货 → 退回供应商, for who may decide the staff's asks (确认店员的退货申请,
// managers by default; or who buys). Each ask: what, how many, why, from
// which goods-in, who asked when, the note and the photos. 确认退回 opens the
// return form filled from it (what the supplier takes off by default so many
// at the goods-in's price, to who sees costs); 不退，记报损 writes it off
// (变质 unless another reason); 驳回 says why, the staff see it.
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { blob, get, newKey, post } from '../../api'
import { money, t, whenText } from '../../i18n'
import { qtyNum, qtyText, reasonName, stockError, toMilli, type StockOverview, type WasteReason, unitLabel } from '../../stock'
import type { Supplier } from '../../stockBuy'
import type { ReturnAsk, ReturnAskList } from '../../stockReturnAsk'
import '../../stockReturnAsk'
import ReturnForm from './ReturnForm.vue'

const props = defineProps<{ base: string; cur: string; overview: StockOverview; suppliers: Supplier[] }>()
const emit = defineEmits<{ changed: []; notice: [string]; count: [number] }>()
const asks = ref<ReturnAsk[]>([])
const error = ref('')
const pending = computed(() => asks.value.filter(a => a.status === 'pending'))
const recent = computed(() => asks.value.filter(a => a.status !== 'pending').slice(0, 5))
async function load() {
  try {
    const r = await get<ReturnAskList>(`${props.base}/stock/return-requests`)
    asks.value = r.asks; error.value = ''
    emit('count', r.pending)
    for (const a of r.asks) if (a.status === 'pending') for (const id of a.photos) void pic(id)
  } catch (e) { error.value = stockError(e) }
}
onMounted(load)
defineExpose({ load })

// the photos need the session
const pics = ref<Record<number, string>>({})
async function pic(id: number) {
  if (pics.value[id]) return
  try { pics.value[id] = await blob(`${props.base}/stock/photos/${id}`) } catch { /* gone */ }
}
onBeforeUnmount(() => { for (const u of Object.values(pics.value)) URL.revokeObjectURL(u) })
const big = ref('')

const reasonText = (r: string) => t('kc.b.t.r.' + r)
const qtyOf = (a: ReturnAsk) => qtyText(a.unit_qty, a.unit_name || a.unit)
async function done(msg: string) { emit('notice', msg); emit('changed'); await load() }

// 确认退回
const backing = ref<ReturnAsk | null>(null)
async function settled(a: ReturnAsk) { backing.value = null; await done(t('kc.ra.done_back', { no: a.doc_no ?? '' })) }

// 不退，记报损
const reasons = ref<WasteReason[]>([])
const wasting = ref<{ ask: ReturnAsk; reason: number; qty: string; note: string; busy: boolean; key: string; error: string } | null>(null)
async function startWaste(a: ReturnAsk) {
  try {
    if (!reasons.value.length) reasons.value = (await get<{ reasons: WasteReason[] }>(`${props.base}/stock/waste-reasons`)).reasons
    const spoiled = reasons.value.find(r => r.code === 'spoiled')
    wasting.value = { ask: a, reason: spoiled?.id ?? 0, qty: qtyNum(a.unit_qty), note: a.note, busy: false, key: newKey(), error: '' }
  } catch (e) { error.value = stockError(e) }
}
async function sendWaste() {
  const w = wasting.value
  if (!w) return
  const q = toMilli(w.qty)
  if (!(q > 0) || q > w.ask.unit_qty) { w.error = t('kc.ra.more', { qty: qtyOf(w.ask) }); return }
  w.busy = true
  try {
    const r = await post<ReturnAsk>(`${props.base}/stock/return-requests/${w.ask.id}/waste`, { reason_id: w.reason, unit_qty: q, note: w.note },
      { 'Idempotency-Key': w.key })
    wasting.value = null
    await done(t('kc.ra.done_waste', { no: r.doc_no ?? '' }))
  } catch (e) { w.error = stockError(e); w.busy = false }
}

// 驳回
const saying = ref<{ ask: ReturnAsk; note: string; busy: boolean; error: string } | null>(null)
async function sendNo() {
  const s = saying.value
  if (!s || !s.note.trim()) return
  s.busy = true
  try {
    await post(`${props.base}/stock/return-requests/${s.ask.id}/reject`, { note: s.note.trim() })
    saying.value = null
    await done(t('kc.ra.done_no'))
  } catch (e) { s.error = stockError(e); s.busy = false }
}
const stPill = (s: string) => s === 'returned' ? 'ok' : s === 'rejected' ? 'bad' : s === 'wasted' ? 'warn' : ''
</script>

<template>
  <section class="ox-panel asks" data-testid="return-asks" :data-n="pending.length">
    <div class="ox-panel-h row between"><h2>{{ t('kc.ra.box') }}</h2><span v-if="pending.length" class="ox-pill warn">{{ pending.length }}</span></div>
    <div v-if="error" class="banner bad small">{{ error }}</div>
    <div v-for="a in pending" :key="a.id" class="ask" data-testid="return-ask" :data-ask="a.id" :data-stock="a.name">
      <div class="row between top">
        <div class="grow"><b>{{ a.name }} · {{ qtyOf(a) }}</b> <span class="ox-pill warn">{{ reasonText(a.reason) }}</span>
          <div class="small muted">{{ t('kc.ra.from', { no: a.receipt_no, supplier: a.supplier, when: whenText(a.receipt_at) }) }}
            · {{ t('kc.ra.came', { qty: qtyText(a.got, a.unit_name || a.unit) }) }}</div>
          <div class="small muted">{{ t('kc.ra.by', { name: a.by, when: whenText(a.at) }) }}<span v-if="a.bill != null"> · {{ t('kc.b.t.bill') }} ≈ {{ money(a.bill, cur) }}</span></div>
          <div v-if="a.note" class="small note">“{{ a.note }}”</div>
        </div>
        <div class="row pics">
          <img v-for="id in a.photos" :key="id" :src="pics[id]" alt="" class="ph" data-testid="return-ask-photo" @click="big = pics[id] ?? ''" />
        </div>
      </div>
      <div class="row acts">
        <button class="btn small primary" data-act="back" @click="backing = a">{{ t('kc.ra.back') }}</button>
        <button class="btn small" data-act="waste" @click="startWaste(a)">{{ t('kc.ra.waste') }}</button>
        <button class="btn small link danger" data-act="reject" @click="saying = { ask: a, note: '', busy: false, error: '' }">{{ t('kc.ra.reject') }}</button>
      </div>
    </div>
    <div v-if="!pending.length" class="ox-empty small" data-testid="return-asks-none">{{ t('kc.ra.none') }}</div>
    <template v-if="recent.length">
      <b class="small muted">{{ t('kc.ra.recent') }}</b>
      <div v-for="a in recent" :key="a.id" class="row between small done" data-testid="return-ask-done" :data-ask="a.id" :data-status="a.status">
        <span>{{ a.name }} · {{ qtyOf(a) }} · {{ a.by }}</span>
        <span><span class="ox-pill" :class="stPill(a.status)">{{ t('kc.ra.st.' + a.status) }}</span>
          <span v-if="a.doc_no" class="ox-code"> {{ a.doc_no }}</span><span v-if="a.reject_note" class="muted"> {{ a.reject_note }}</span>
          <span class="muted"> · {{ a.decided_by }}</span></span>
      </div>
    </template>

    <ReturnForm v-if="backing" :base="base" :cur="cur" :overview="overview" :suppliers="suppliers" :ask="backing"
      @close="backing = null" @settled="settled" @done="() => {}" @reload="emit('changed')" />
    <div v-if="wasting" class="sheet-mask" @click.self="wasting = null">
      <form class="sheet center" data-testid="return-ask-waste" @submit.prevent="sendWaste">
        <div class="sheet-head"><h2>{{ t('kc.ra.waste') }}</h2></div>
        <div class="sheet-body stack">
          <div v-if="wasting.error" class="banner bad small" data-testid="return-ask-error">{{ wasting.error }}</div>
          <b>{{ wasting.ask.name }}</b>
          <label class="field"><span>{{ t('kc.ra.qty') }} ({{ unitLabel(wasting.ask.unit_name || wasting.ask.unit) }})</span>
            <input v-model="wasting.qty" type="number" min="0" step="any" data-testid="return-ask-qty" /></label>
          <small class="muted">{{ t('kc.ra.more', { qty: qtyOf(wasting.ask) }) }}</small>
          <label class="field"><span>{{ t('kc.ra.reason') }}</span>
            <select v-model="wasting.reason" data-testid="return-ask-reason">
              <option v-for="r in reasons" :key="r.id" :value="r.id">{{ reasonName(r) }}</option></select></label>
          <label class="field"><span>{{ t('kc.ra.note') }}</span><input v-model="wasting.note" maxlength="200" /></label>
          <small class="muted">{{ t('kc.ra.waste_hint') }}</small>
        </div>
        <div class="sheet-foot row">
          <button type="button" class="btn grow" @click="wasting = null">{{ t('cancel') }}</button>
          <button class="btn primary grow" :disabled="wasting.busy || !wasting.reason" data-testid="return-ask-waste-go">{{ t('kc.ra.waste') }}</button>
        </div>
      </form>
    </div>
    <div v-if="saying" class="sheet-mask" @click.self="saying = null">
      <form class="sheet center" data-testid="return-ask-reject" @submit.prevent="sendNo">
        <div class="sheet-head"><h2>{{ t('kc.ra.reject') }} · {{ saying.ask.name }}</h2></div>
        <div class="sheet-body stack">
          <div v-if="saying.error" class="banner bad small">{{ saying.error }}</div>
          <textarea v-model="saying.note" rows="3" maxlength="200" :placeholder="t('kc.ra.reject_ph')" data-testid="return-ask-no" />
        </div>
        <div class="sheet-foot row">
          <button type="button" class="btn grow" @click="saying = null">{{ t('cancel') }}</button>
          <button class="btn primary grow" :disabled="saying.busy || !saying.note.trim()" data-testid="return-ask-no-go">{{ t('kc.ra.reject') }}</button>
        </div>
      </form>
    </div>
    <div v-if="big" class="sheet-mask" @click="big = ''"><img :src="big" alt="" class="bigph" /></div>
  </section>
</template>

<style scoped>
.asks { display: grid; gap: 10px; }
.ask { border-top: 1px solid var(--line); padding-top: 10px; display: grid; gap: 8px; }
.ask:first-of-type { border-top: 0; }
.top { gap: 10px; align-items: flex-start; }
.note { color: #5b4a2e; }
.pics { gap: 6px; }
.ph { width: 56px; height: 56px; object-fit: cover; border-radius: 8px; border: 1px solid var(--line); cursor: zoom-in; background: #f3efe8; }
.acts { gap: 8px; justify-content: flex-end; }
.done { gap: 8px; border-top: 1px dashed var(--line); padding-top: 6px; flex-wrap: wrap; }
.stack { display: grid; gap: 10px; }
.bigph { max-width: 92vw; max-height: 86vh; margin: auto; display: block; border-radius: 10px; }
</style>
