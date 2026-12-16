<script setup lang="ts">
// 到货和取件 (docs/PARCEL_DESIGN.md §5.6, §4.8): at the store's end each box
// is scanned in by its label and shelved; once all the boxes of a shipment
// are in, its customer is told (a pickup code, or a rider comes). At pickup
// the customer's code finds the shipment; what is still owed is taken at
// the counter, the boxes are counted, and it is handed over.
import { computed, onMounted, ref } from 'vue'
import { get, post } from '../../api'
import { money, t } from '../../i18n'
import type { Order, PayOptions } from '../../types'
import { session } from '../../session'
import { allowedPay } from '../../payDefault'
import { cashOffLine } from '../../cash'
import { kg, parcelBase, type ParcelBox } from '../../parcel'
import { labelSettings, printLabels, shelfLabel } from './labels'

const error = ref(''), notice = ref(''), busy = ref(false)
const waiting = ref<Order[]>([])
async function loadWaiting() {
  waiting.value = (await get<{ orders: Order[] }>(`${parcelBase()}/shipments?view=arrived`).catch(() => ({ orders: [] }))).orders
}
const payOpts = ref<PayOptions | null>(null)
onMounted(async () => {
  void loadWaiting()
  payOpts.value = await get<PayOptions>(`/merchant/branches/${session.branchId}/pay-options`).catch(() => null)
  pay.value = allowedPay(payOpts.value, pay.value)
  codeIn.value?.focus()
})
async function run<T>(fn: () => Promise<T>): Promise<T | undefined> {
  busy.value = true; error.value = ''; notice.value = ''; lastIn.value = null
  try { return await fn() } catch (e) { error.value = (e as Error).message } finally { busy.value = false }
}

// ---- boxes in ----
const code = ref(''), shelf = ref(''), codeIn = ref<HTMLInputElement>()
async function arrive() {
  const c = code.value.trim()
  if (!c) return
  const o = await run(() => post<Order>(`${parcelBase()}/arrive`, { code: c, shelf: shelf.value.trim() }))
  if (o?.parcel) {
    const box = o.parcel.boxes.find(b => b.code.toUpperCase() === c.toUpperCase())
    lastIn.value = box ? { o, box } : null
    const all = o.parcel.boxes.every(b => b.arrived_at)
    notice.value = all ? t('jy.a.all_in', { no: o.public_no }) : t('jy.a.in', { no: o.public_no, n: box?.no ?? '' })
    code.value = ''
    void loadWaiting()
  }
  codeIn.value?.focus()
}

// 上架标签: the box just scanned in, with its shelf
const lastIn = ref<{ o: Order; box: ParcelBox } | null>(null)
async function printShelf() {
  const x = lastIn.value
  if (!x?.o.parcel) return
  const paper = await labelSettings()
  await printLabels([shelfLabel(x.o, x.o.parcel, x.box, paper.label_name)], paper.label_size)
}

// ---- pickup ----
const pickCode = ref(''), found = ref<Order | null>(null)
const pay = ref({ type: 'cash', channel_id: 0 })
async function find() {
  const c = pickCode.value.trim()
  if (c.length !== 6) return
  const r = await run(() => get<Order>(`${parcelBase()}/pickup?code=${c}`))
  found.value = r ?? null
}
const due = computed(() => found.value && found.value.payment_status !== 'paid' ? found.value.totals.total - (found.value.credit_paid ?? 0) : 0)
async function hand() {
  const o = found.value
  if (!o) return
  const r = await run(() => post<Order>(`${parcelBase()}/shipments/${o.id}/hand-over`, {
    code: pickCode.value.trim(), pay_type: due.value ? pay.value.type : '', pay_channel_id: pay.value.type === 'online' ? pay.value.channel_id : 0,
    expected_total: o.totals.total,
  }))
  if (r) { notice.value = t('jy.a.handed', { no: r.public_no }); found.value = null; pickCode.value = ''; void loadWaiting() }
}
</script>

<template>
  <div class="page ox-page" data-testid="parcel-arrivals">
    <div class="ox-head"><div><h1>{{ t('jy.a.title') }}</h1><p class="ox-sub">{{ t('jy.a.sub') }}</p></div></div>
    <div v-if="error" class="banner bad" data-testid="arr-error">{{ error }}</div>
    <div v-if="notice" class="banner ok row between" data-testid="arr-notice"><span>{{ notice }}</span>
      <button v-if="lastIn" class="btn small" data-testid="arr-print" @click="printShelf">{{ t('jy.lb.print_shelf') }}</button></div>
    <div class="ox-split">
      <section class="ox-panel">
        <h2 class="h">{{ t('jy.a.arrive') }}</h2>
        <input ref="codeIn" v-model="code" class="big-in" maxlength="40" :placeholder="t('jy.a.scan')" autocomplete="off" data-testid="arr-scan" @keydown.enter.prevent="arrive" />
        <label class="field top"><span>{{ t('jy.shelf') }}</span><input v-model="shelf" maxlength="20" data-testid="arr-shelf" /></label>
        <button class="btn primary block" :disabled="busy || !code.trim()" data-testid="arr-go" @click="arrive">{{ t('jy.a.arrive') }}</button>
      </section>
      <section class="ox-panel" data-testid="pickup">
        <h2 class="h">{{ t('jy.a.pickup') }}</h2>
        <div class="row"><input v-model="pickCode" class="big-in grow" inputmode="numeric" maxlength="6" :placeholder="t('jy.a.code')" data-testid="pick-code" @keydown.enter.prevent="find" />
          <button class="btn" :disabled="busy || pickCode.trim().length !== 6" data-testid="pick-find" @click="find">{{ t('jy.a.find') }}</button></div>
        <div v-if="found" class="found" data-testid="pick-found">
          <div class="row between"><b>{{ found.public_no }}</b><span>{{ found.parcel?.mark }} {{ found.customer_name }}</span></div>
          <div class="small">{{ t('jy.boxes_n', { n: found.parcel?.boxes.length ?? 0 }) }} ·
            <span v-for="b in found.parcel?.boxes ?? []" :key="b.id" class="tag">{{ b.code }}<template v-if="b.shelf"> @{{ b.shelf }}</template> · {{ kg(b.weight_g) }}</span></div>
          <div v-if="due" class="due">
            <b>{{ t('jy.a.due', { amount: money(due, found.currency) }) }}</b>
            <!-- in cash taken to the smallest unit of the country's money (docs/CASH_CHANGE_DESIGN.md §5.2, LQ4) -->
            <div v-if="pay.type === 'cash' && found.cash_off && found.cash_due != null" class="small" style="color:#8a5a12" data-testid="pick-cash-due">
              {{ t('cc.take', { s: money(found.cash_due, found.currency) }) }} · {{ cashOffLine(found.cash_off, found.currency) }}</div>
            <div class="row wrap">
              <span class="muted small">{{ t('jy.a.pay_by') }}</span>
              <select v-model="pay.type" data-testid="pick-pay" @change="pay = allowedPay(payOpts, pay)">
                <option v-if="payOpts?.cash !== false" value="cash">{{ t('jy.a.cash') }}</option>
                <option v-if="payOpts?.card" value="card">{{ t('jy.a.card') }}</option>
                <option v-if="payOpts?.channels.length" value="online">{{ t('jy.a.online') }}</option>
              </select>
              <select v-if="pay.type === 'online'" v-model.number="pay.channel_id"><option v-for="c in payOpts?.channels ?? []" :key="c.id" :value="c.id">{{ c.name }}</option></select>
            </div>
          </div>
          <div v-else class="small ok-t">{{ t('jy.a.paid') }}</div>
          <button class="btn primary block" :disabled="busy || (pay.type === 'online' && due > 0 && !pay.channel_id)" data-testid="pick-hand" @click="hand">{{ t('jy.a.hand') }}</button>
        </div>
      </section>
    </div>

    <section class="ox-panel flush ox-scroll">
      <div class="pad"><b>{{ t('jy.a.waiting') }}</b></div>
      <table class="data">
        <tbody>
          <tr v-for="o in waiting" :key="o.id" data-testid="arr-row" :data-no="o.public_no">
            <td><b>{{ o.public_no }}</b><div class="muted small">{{ o.parcel?.mark }} {{ o.customer_name }}</div></td>
            <td>{{ t(o.service_type === 'pickup' ? 'jy.how.pickup' : 'jy.how.delivery') }}<div class="muted small">{{ o.service_type === 'pickup' ? o.parcel?.point?.name : o.address_line }}</div></td>
            <td>{{ o.parcel?.boxes.filter(b => b.arrived_at).length }}/{{ o.parcel?.boxes.length }}</td>
            <td>{{ t('s.' + o.display_status) }}</td>
            <td class="right">{{ o.payment_status === 'paid' ? t('jy.a.paid') : money(o.totals.total - (o.credit_paid ?? 0), o.currency) }}</td>
          </tr>
          <tr v-if="!waiting.length"><td colspan="5" class="ox-empty">{{ t('jy.o.none') }}</td></tr>
        </tbody>
      </table>
    </section>
  </div>
</template>

<style scoped>
.h { font-size: 17px; margin: 0 0 10px; }
.big-in { font-size: 20px; letter-spacing: 1px; }
.top { margin-top: 10px; }
.found { display: grid; gap: 8px; margin-top: 12px; border: 1px solid var(--line); border-radius: 10px; padding: 10px 12px; }
.due { display: grid; gap: 6px; }
.tag { margin: 2px; }
.ok-t { color: #2f7a2a; }
.pad { padding: 12px; }
</style>
