<script setup lang="ts">
import AddrText from './AddrText.vue'
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { get, post } from '../api'
import { both, money, t, whenText } from '../i18n'
import type { Order } from '../types'
import { contactApps, contactName, contactPhone } from '../addresses'
import { shopPhone } from '../phoneText'
import TotalsTable from './TotalsTable.vue'
import './dine/strings'
import { useRoute } from 'vue-router'
import { addonNo } from '../addon'
import './manualStrings'
import './openapi/platformStrings'
import '../voids'
import '../orders'
import { whoLetter } from '../groupOrderStrings'
import QRCode from 'qrcode'
import { couponTitle } from '../coupons'
import { orderNoteText } from '../notes'
import ItemRows from './ItemRows.vue'
import { savedRows } from '../itemRows'
import { kitchenWords } from '../itemWords'
import { extend } from '../i18n'
import { seqText } from '../seq'
import '../seqWords'
import { orderNoText } from '../orderNo'
import '../orderNoWords'
import { ticketCheckNo } from '../handoffCheck'
import { storeStartURL } from '../site'
import '../handoffWords'
import { runTag } from '../runTag'
import '../payAsk'

// A browser-printable ticket (80mm-friendly). There is no printer integration
// in the first version; staff print from the browser when they need paper.
const props = defineProps<{ id: string }>()
const o = ref<Order | null>(null)
onMounted(async () => {
  o.value = await get<Order>(`/merchant/orders/${props.id}`)
  void groupCode()
  void runCodeQr()
})
extend({
  'tk.group_join': ['扫码加入粉丝群', 'Scan to join our customer group'],
  'tk.group_gift': ['进群送 {what}', 'Join and get {what}'],
  'tk.run_code': ['扫码一起点', 'Scan to order together'],
  'tk.run_code_h': ['叫上朋友：一个人发起，大家往一张单里加', 'One starts, everyone adds to one order'],
})
// the brand's group code under the receipt, when the store turned it on (docs/CUSTOMER_GROUP_DESIGN.md §16)
const group = ref<{ qr: string; code: string; gift: string } | null>(null)
async function groupCode() {
  const bid = o.value?.branch_id
  if (!o.value || !bid || batch || voidId) return
  const r = await get<{ code?: string; gift?: { kind: string; value: number; threshold: number; currency: string } }>(`/merchant/branches/${bid}/group-receipt?brand=${o.value.brand_id ?? 0}`).catch(() => null)
  if (!r?.code) return
  const qr = await QRCode.toDataURL(`${location.origin}/g/${r.code}`, { width: 240, margin: 1 }).catch(() => '')
  if (qr) group.value = { qr, code: r.code, gift: r.gift ? couponTitle(r.gift, r.gift.currency) : '' }
}
// the brand's 拼单码 under the receipt, when the store turned it on (docs/MERCHANT_GROUP_ORDER_DESIGN.md SJ31)
const runCode = ref('')
async function runCodeQr() {
  const bid = o.value?.branch_id
  if (!o.value || !bid || batch || voidId) return
  const r = await get<{ code?: string; slug?: string; store_no?: number }>(`/merchant/branches/${bid}/run-code-receipt?brand=${o.value.brand_id ?? 0}`).catch(() => null)
  if (!r?.code || !r.slug) return
  runCode.value = await QRCode.toDataURL(storeStartURL({ store_no: r.store_no, slug: r.slug }, r.code), { width: 240, margin: 1 }).catch(() => '')
}
// A ticket printed is recorded (docs/HANDOFF_CHECK_DESIGN.md Q12): the
// rider checks the order number on it before leaving. The button, or the
// browser's own print (beforeprint), at most once in a few seconds; a void
// slip is the kitchen's and is not the order's ticket.
let printedAt = 0
function printed() {
  if (!o.value || voidId || Date.now() - printedAt < 5000) return
  printedAt = Date.now()
  post(`/merchant/orders/${o.value.id}/printed`, {}).catch(() => { printedAt = 0 })
}
window.addEventListener('beforeprint', printed)
onBeforeUnmount(() => window.removeEventListener('beforeprint', printed))
const print = () => { printed(); window.print() }
// a delivery the store's riders take: the number with its last 3 digits big, under #23 (§4.1)
const checkNo = computed(() => o.value ? ticketCheckNo(o.value) : null)
// An order split into baskets is printed basket by basket.
// ?batch=N prints that batch only: an add-on, or a dine-in round (docs/ADD_ON_ORDER_DESIGN.md §7.1).
const batch = Number(useRoute().query.batch) || 0
const mine = computed(() => (o.value?.items ?? []).filter(i => !batch || i.batch_seq === batch))
const batchInfo = computed(() => o.value?.batches?.find(b => b.seq === batch) ?? null)
const batchSum = computed(() => mine.value.filter(i => i.prep_status !== 'cancelled').reduce((s, i) => s + i.line_total, 0))
const multi = computed(() => mine.value.some(i => i.basket > 1))
// ?void=ID prints a void slip for the kitchen (docs/VOID_ITEM_DESIGN.md §8.3).
const voidId = Number(useRoute().query.void) || 0
const slip = computed(() => voidId ? o.value?.voids?.find(v => v.id === voidId) ?? null : null)
const sorted = computed(() => [...mine.value].sort((a, b) => a.basket - b.basket || a.id - b.id))
</script>

<template>
  <div class="ticket" v-if="o && slip" data-testid="ticket-void">
    <button class="btn primary no-print" @click="print">{{ t('print') }}</button>
    <h1 class="bhead vhead">{{ t('vd.t.head') }}</h1>
    <p v-if="o.day_seq" class="tseq">{{ seqText(o) }}</p>
    <p><b>{{ o.service_type === 'dine_in' ? t('table') + ' ' + o.table_name + ' · ' + o.public_no : t('vd.t.no', { no: o.public_no }) }}</b></p>
    <hr />
    <p class="vline"><b>{{ slip.qty }} × {{ slip.name }}</b></p>
    <p><b>{{ t('vd.t.reason', { r: slip.reason }) }}</b></p>
    <p>{{ t('vd.stage.' + slip.was_status) }} · {{ whenText(slip.at, o.timezone) }}</p>
    <p v-if="slip.by">{{ t('vd.t.by', { by: slip.by }) }}<template v-if="slip.approved_by"> · {{ t('vd.t.approved', { by: slip.approved_by }) }}</template></p>
  </div>
  <div class="ticket" v-else-if="o">
    <button class="btn primary no-print" @click="print">{{ t('print') }}</button>
    <template v-if="batch">
      <h1 class="bhead" data-testid="ticket-batch">{{ o.service_type === 'dine_in' ? t('dd.round_head', { n: batch }) : t('ao.t.head', { n: addonNo(batch) }) }}</h1>
      <p v-if="o.day_seq" class="tseq">{{ seqText(o) }}<template v-if="o.service_type === 'dine_in'"> · {{ t('table') }} {{ o.table_name }}</template></p>
      <p><b>{{ o.service_type === 'dine_in' ? o.public_no : t('ao.t.with', { no: o.public_no }) }}</b></p>
      <p v-if="batchInfo?.round_tags?.length"><b>※ {{ batchInfo.round_tags.join(' · ') }}</b></p>
      <!-- an add-on's bag goes with the same order: the same number to check (docs/HANDOFF_CHECK_DESIGN.md §4.1) -->
      <div v-if="checkNo" class="tk-hc" data-testid="ticket-check">
        <div class="tk-hc-k">{{ t('on.id') }}</div>
        <div class="tk-hc-n"><span>{{ checkNo.head }}</span><b class="tk-hc-t" data-testid="ticket-check-tail">{{ checkNo.tail }}</b></div>
        <div class="tk-hc-k">{{ t('hc.tk.type') }}</div>
      </div>
    </template>
    <!-- the store's number of the day, biggest on the slip (docs/ORDER_SEQ_DESIGN.md §5.1) -->
    <template v-else-if="o.day_seq">
      <h1 class="tseq" data-testid="ticket-seq">{{ seqText(o) }}<template v-if="o.service_type === 'dine_in'"> · {{ t('table') }} {{ o.table_name }}</template></h1>
      <p><b>{{ o.public_no }}</b></p>
    </template>
    <h1 v-else>{{ o.public_no }}</h1>
    <!-- the rider types the last 3 before leaving: big, in a box, near the top that shows when the ticket
         is folded on the bag (docs/HANDOFF_CHECK_DESIGN.md §4.1, mockup 01) -->
    <div v-if="!batch && checkNo" class="tk-hc" data-testid="ticket-check">
      <div class="tk-hc-k">{{ t('on.id') }}</div>
      <div class="tk-hc-n"><span>{{ checkNo.head }}</span><b class="tk-hc-t" data-testid="ticket-check-tail">{{ checkNo.tail }}</b></div>
      <div class="tk-hc-k">{{ t('hc.tk.type') }}</div>
    </div>
    <p v-if="o.scheduled_for"><b>{{ t('scheduled') }} {{ whenText(o.scheduled_for, o.timezone) }}</b></p>
    <p v-if="o.group_cart_id" data-testid="ticket-gorder"><b>{{ t('ug.go.m_tag', { n: o.group_people ?? 1 }) }}</b></p>
    <p v-if="runTag(o)" class="trun" data-testid="ticket-run"><b>{{ runTag(o) }}</b></p>
    <p><b>{{ t(o.service_type) }}</b> · {{ new Date(o.created_at).toLocaleString(undefined, { timeZone: o.timezone || undefined }) }}</p>
    <p v-if="o.service_type === 'dine_in'" data-testid="ticket-table"><b>{{ t('table') }} {{ o.table_name }}</b><template v-if="o.table_tags?.length"> · {{ o.table_tags.join(' · ') }}</template></p>
    <p v-else>{{ contactName(o) }} · {{ shopPhone(contactPhone(o) || o.customer_phone_raw) }}<template v-if="o.contact_pin"> · {{ t('oa.p.o.pin', { pin: o.contact_pin }) }}</template>
      <template v-for="c in contactApps(o)" :key="c.field"><br />{{ c.label }} {{ c.value }}</template></p>
    <p v-if="o.service_type === 'delivery'"><AddrText :o="o" :lead="o.zone_name ? o.zone_name + ' · ' : ''" /><br v-if="o.address_note" />{{ o.address_note }}</p>
    <p v-if="orderNoteText(o)"><b>{{ t('order_note') }}: {{ orderNoteText(o) }}</b></p>
    <hr />
    <div v-for="(it, i) in sorted" :key="it.id" class="line">
      <p v-if="multi && (i === 0 || sorted[i - 1].basket !== it.basket)" class="bk"><b>—— {{ t('basket_n', { n: it.basket }) }} ——</b></p>
      <div :class="{ strike: it.prep_status === 'cancelled' }"><b>{{ it.qty }} × <template v-if="o.group_cart_id && it.who">[{{ whoLetter(it.who) }}] </template><template v-if="it.gift">【{{ t('gf.tag') }}】</template>{{ both(it.name, it.name_en) }}</b><span>{{ money(it.line_total, o.currency) }}</span></div>
      <ItemRows :rows="savedRows(it, kitchenWords(o.currency))" ink />
      <small v-if="it.prep_status === 'cancelled'" class="nt">✕ {{ t('dd.voided', { r: it.void_reason || '—' }) }}</small>
    </div>
    <hr />
    <p v-if="batch" class="line"><span>{{ t('vo.total') }}</span> <b>{{ money(batchSum, o.currency) }}</b>
      <template v-if="batchInfo?.total_after != null"> · {{ t('ao.changed', { a: money(batchInfo.total_before ?? 0, o.currency), b: money(batchInfo.total_after, o.currency) }) }}</template></p>
    <TotalsTable v-else :totals="o.totals" :currency="o.currency" :delivery="o.service_type === 'delivery'" :discounts="o.discounts" :credit-paid="o.credit_paid" />
    <p v-if="o.service_type === 'dine_in' && o.amount_received != null" data-testid="ticket-paid">
      {{ o.pay_method || t('dd.paid') }} {{ money(o.amount_received, o.currency) }} · {{ t('dd.change') }} {{ money(o.amount_received - o.totals.total, o.currency) }}</p>
    <!-- who paid it for the customer is not on paper (docs/PAY_FOR_ME_DESIGN.md §7) -->
    <p v-else-if="o.pay_ask?.status === 'paid'" data-testid="ticket-friend">{{ t('df.ticket') }}</p>
    <p v-else>{{ t(o.payment_method) }} · {{ t(o.payment_status) }}</p>
    <div v-if="group" class="gqr" data-testid="ticket-group">
      <hr />
      <img :src="group.qr" alt="" />
      <p><b>{{ t('tk.group_join') }}</b></p>
      <p v-if="group.gift">{{ t('tk.group_gift', { what: group.gift }) }}</p>
    </div>
    <div v-if="runCode" class="gqr" data-testid="ticket-run-code">
      <hr />
      <img :src="runCode" alt="" />
      <p><b>{{ t('tk.run_code') }}</b></p>
      <p>{{ t('tk.run_code_h') }}</p>
    </div>
    <!-- the customer's receipt ends with the order number in small print (docs/ORDER_NO_DESIGN.md Q8):
         what to read out to the store or the platform's support; a batch or a void slip is for the kitchen -->
    <p v-if="!batch && o.order_no && !checkNo" class="tk-no" data-testid="ticket-order-no">{{ t('on.id') }} {{ orderNoText(o.order_no) }}</p>
  </div>
</template>

<style scoped>
.ticket { width: 80mm; max-width: 100%; margin: 0 auto; padding: 8px; background: #fff; font-size: 13px; }
.ticket p { margin: 4px 0; }
.ticket .bk { text-align: center; margin: 6px 0 2px; }
.line { margin: 6px 0; } .line > div:not(.item-rows) { display: flex; justify-content: space-between; gap: 8px; }
.line small { display: block; }
.line small.nt { font-weight: 700; padding-inline-start: 10px; }
.line .item-rows { margin-block-start: 2px; }
.bhead { font-size: 26px; text-align: center; border: 2px solid #000; padding: 4px; }
.vhead { font-size: 32px; letter-spacing: 6px; }
.vline { font-size: 20px; }
.tseq { font-size: 36px; font-weight: 800; text-align: center; margin: 6px 0; }
.trun { font-size: 22px; text-align: center; border: 2px solid #000; padding: 2px; }
hr { border: 0; border-top: 1px dashed #000; margin: 8px 0; }
.gqr { text-align: center; }
.gqr img { width: 32mm; height: 32mm; image-rendering: pixelated; }
.tk-hc { border: 2px solid #000; border-radius: 4px; padding: 4px 6px; margin: 6px 0; }
.tk-hc-k { font-size: 11px; }
.tk-hc-n { display: flex; align-items: center; justify-content: space-between; gap: 6px; font-variant-numeric: tabular-nums; letter-spacing: .02em; }
.tk-hc-t { font-size: 36px; font-weight: 900; line-height: 1.1; border: 3px solid #000; padding: 0 6px; letter-spacing: .06em; }
.tk-no { text-align: center; font-size: 11px; margin-top: 8px; letter-spacing: .02em; }
</style>
