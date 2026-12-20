<script setup lang="ts">
// 点单 → 会员充值 → 买次卡 (docs/BOOKING_DESIGN.md §11): the counter sells a
// session card. The guest's phone and the card first, the code texted to
// the guest next, and the card opens only once the staff say the money is
// here (journal pack_buy). A large card needs a manager or the owner.
import { computed, onMounted, reactive, ref } from 'vue'
import { ApiError, get, newKey } from '../../api'
import { money, pick, t, whenText } from '../../i18n'
import { shopPhone } from '../../phoneText'
import { session, storeCountry } from '../../session'
import { isPhoneCheck } from '../../phoneMsg'
import PhoneInput from '../PhoneInput.vue'
import type { PayChoice, PayOptions } from '../../types'
import '../../officeStrings'
import '../../checkout'
import PayPicker from '../checkout/PayPicker.vue'
import ApproveDialog from '../ApproveDialog.vue'
import { dayOf } from '../staff/time'
import { branchPacks, confirmPackSale, packErr, packPlans, pct, startPackSale, type CustomerPack, type PackPlan, type PacksInfo } from '../../packs'

const bid = session.branchId!
const plans = ref<PackPlan[]>([]), info = ref<PacksInfo | null>(null)
const payOpts = ref<PayOptions | null>(null)
const today = ref<CustomerPack[]>([])
const error = ref(''), done = ref('')
const cur = computed(() => info.value?.currency ?? 'PHP')
const m = (v: number) => money(v, cur.value)
const onSale = computed(() => plans.value.filter(p => p.status === 'on'))

const f = reactive({ phone: '', plan: 0, otp: '', sentTo: '' })
const sel = ref<CustomerPack | null>(null), verifyID = ref(0)
const pay = ref<PayChoice>({ type: 'cash', channel_id: 0 })
const busy = ref(false), approving = ref(false)

async function loadToday() {
  const tz = info.value?.timezone || Intl.DateTimeFormat().resolvedOptions().timeZone
  const d = dayOf(Date.now(), tz)
  today.value = (await branchPacks(bid).catch(() => [])).filter(x => x.paid_at && dayOf(x.paid_at, tz) === d)
}
onMounted(async () => {
  try {
    const r = await packPlans(bid)
    plans.value = r.items; info.value = r.info
    payOpts.value = await get<PayOptions>(`/merchant/branches/${bid}/pay-options`)
  } catch (e) { error.value = packErr(e) }
  await loadToday()
})

// one key per card being confirmed: a retry after a lost answer is not a second card
let idem = ''
function reset() { idem = ''; sel.value = null; verifyID.value = 0; Object.assign(f, { phone: '', plan: 0, otp: '', sentTo: '' }) }
// the customer's number, checked as the server does (PhoneInput)
const phoneBox = ref<InstanceType<typeof PhoneInput> | null>(null)
async function send() {
  error.value = ''; done.value = ''
  if (phoneBox.value && !phoneBox.value.check()) return
  busy.value = true
  try {
    const r = await startPackSale(bid, { phone: f.phone, plan_id: f.plan })
    sel.value = r.pack; verifyID.value = r.verify.id; f.sentTo = r.verify.phone; idem = newKey()
    if (r.verify.dev_code) f.otp = r.verify.dev_code
  } catch (e) {
    if (e instanceof ApiError && isPhoneCheck(e.code) && phoneBox.value) phoneBox.value.showError(e.code, e.details)
    else error.value = packErr(e)
  } finally { busy.value = false }
}
async function confirm(headers?: Record<string, string>) {
  if (!sel.value) return
  error.value = ''; busy.value = true
  try {
    const x = await confirmPackSale(bid, sel.value.id, { pay_type: pay.value.type, pay_channel_id: pay.value.channel_id, verify: { id: verifyID.value, code: f.otp } },
      { ...headers, 'Idempotency-Key': (idem ||= newKey()) })
    done.value = t('pk.d.done', { p: x.phone, name: pick(x.name, x.name_en) })
    reset(); await loadToday()
  } catch (e) {
    if (e instanceof ApiError && e.code === 'STORED_NEEDS_APPROVAL') approving.value = true
    else error.value = packErr(e)
  } finally { busy.value = false }
}
const ready = computed(() => !!sel.value && f.otp.length === 6 && (pay.value.type !== 'online' || !!pay.value.channel_id))
const perUse = (p: PackPlan) => Math.round(p.price / Math.max(1, p.uses))
</script>

<template>
  <div data-testid="pack-desk">
    <div v-if="error" class="banner bad" data-testid="pd-error">{{ error }}</div>
    <div v-if="done" class="banner ok" data-testid="pd-done" @click="done = ''">{{ done }}</div>
    <div v-if="info && !info.enabled" class="banner warn">{{ t('pk.off') }}</div>
    <div class="ox-split">
      <section class="ox-panel stack">
        <h2>{{ t('pk.d.pick') }}</h2>
        <p class="small muted" style="margin:0">{{ t('pk.d.hint') }}</p>
        <div class="pfield" style="margin:0"><span>{{ t('sv.d.phone') }}</span>
          <PhoneInput ref="phoneBox" v-model="f.phone" use="sms" required :country="storeCountry()" :label="t('sv.d.phone')" :disabled="!!sel" testid="pd-phone" /></div>
        <div v-if="!onSale.length" class="ox-empty">{{ t('pk.d.none') }}</div>
        <div class="tiers">
          <button v-for="p in onSale" :key="p.id" type="button" class="tb" :class="{ on: f.plan === p.id }" :disabled="!!sel" data-testid="pd-plan" @click="f.plan = p.id">
            <b>{{ pick(p.name, p.name_en) }}</b><span>{{ t('pk.price_uses', { n: p.uses }) }} {{ m(p.price) }}</span>
            <small>{{ t('pk.per_use', { amt: m(perUse(p)) }) }}<template v-if="p.unit_value > perUse(p)"> · {{ t('pk.save_pct', { pct: pct(Math.round((p.unit_value - perUse(p)) * 10000 / p.unit_value)) }) }}</template></small>
          </button>
        </div>
        <div class="row">
          <button class="btn" :disabled="busy || !f.phone || !f.plan || !!sel" data-testid="pd-send" @click="send">{{ t('sc.r.send') }}</button>
          <span v-if="f.sentTo" class="small muted">{{ t('sc.r.sent', { p: f.sentTo }) }}</span>
        </div>
      </section>

      <section class="ox-panel stack" data-testid="pd-confirm">
        <h2>{{ t('sv.d.confirm') }}</h2>
        <div v-if="!sel" class="ox-empty">—</div>
        <template v-else>
          <div class="who"><span class="muted">{{ t('sv.c.customer') }}</span> <b>{{ shopPhone(sel.phone) }}</b></div>
          <div class="big" data-testid="pd-get">{{ t('pk.d.sell', { name: pick(sel.name, sel.name_en), amt: m(sel.price) }) }}</div>
          <label class="field" style="margin:0"><span>{{ t('sc.r.code') }}</span>
            <input v-model="f.otp" class="codein" inputmode="numeric" maxlength="6" data-testid="pd-otp" /></label>
          <div class="small muted">{{ t('sv.c.way') }}</div>
          <PayPicker v-model="pay" :options="payOpts" />
          <button class="btn primary big-btn" :disabled="busy || !ready" data-testid="pd-ok" @click="confirm()">{{ t('pk.d.ok', { amt: m(sel.price) }) }}</button>
          <button class="btn link" @click="reset">{{ t('sv.e.cancel') }}</button>
        </template>
      </section>
    </div>

    <section class="ox-panel">
      <div class="ox-panel-h"><h2>{{ t('sv.d.today') }}</h2></div>
      <div v-if="!today.length" class="ox-empty">—</div>
      <table v-else class="data">
        <tbody>
          <tr v-for="x in today" :key="x.id" data-testid="pd-row">
            <td class="small">{{ whenText(x.paid_at ?? x.created_at, info?.timezone) }}</td><td>{{ shopPhone(x.phone) }}</td><td>{{ pick(x.name, x.name_en) }}</td>
            <td class="num"><span class="ox-money">{{ m(x.price) }}</span></td>
            <td>{{ x.pay_type === 'online' ? x.pay_method : t('ck.pt.' + x.pay_type) }}</td><td>{{ x.sold_by }}</td>
          </tr>
        </tbody>
      </table>
    </section>
    <ApproveDialog v-if="approving" :branch-id="bid" perm="stored.cashout" :what="t('pk.d.approve')"
      @approved="tok => { approving = false; confirm({ 'X-Approval': tok }) }" @close="approving = false" />
  </div>
</template>

<style scoped>
.stack { display: grid; gap: 10px; align-content: start; }
.stack h2 { margin: 0; font-size: 16px; }
.row { display: flex; gap: 8px; align-items: center; flex-wrap: wrap; }
.codein { font-size: 22px; letter-spacing: 6px; font-variant-numeric: tabular-nums; text-align: center; }
.tiers { display: grid; grid-template-columns: repeat(auto-fill, minmax(160px, 1fr)); gap: 8px; }
.tb { display: grid; gap: 2px; padding: 8px 10px; border: 1px solid var(--line); border-radius: 10px; background: #fff; text-align: start; cursor: pointer; font: inherit; color: inherit; }
.tb b { font-size: 15px; } .tb span { font-size: 13px; color: var(--brand, #a02c20); font-weight: 600; } .tb small { font-size: 12px; color: var(--muted); }
.tb.on { border: 2px solid var(--brand, #a02c20); background: #fdf6f4; }
.big { font-size: 20px; font-weight: 700; color: #2f1810; }
.big-btn { min-height: 48px; font-size: 16px; }
</style>
