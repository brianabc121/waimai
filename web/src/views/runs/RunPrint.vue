<script setup lang="ts">
// A 商家拼单's paper, printed from the browser like the order's ticket
// (docs/MERCHANT_GROUP_ORDER_DESIGN.md SJ25, SJ26): ?what=prep is the
// kitchen's list of what to make for the whole run; ?what=labels is one
// label for each order's bag, its number big, the first letter of the name,
// where to find them, what is in it and what to take at the door. A label
// of a run brought by the store's rider also has the order number's last 3
// digits in a box, as the ticket does, for the rider to type before leaving
// (docs/HANDOFF_CHECK_DESIGN.md §4.1).
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { useRoute } from 'vue-router'
import { post } from '../../api'
import { money, t, whenText } from '../../i18n'
import { bagName, getRun, liveOrder, runNoText, runOrders, runPrep, runTitle, type GroupRun, type RunOrder } from '../../groupRuns'
import { ticketCheckNo } from '../../handoffCheck'
import { bagPay } from '../../runCore'
import '../../handoffWords'
import '../../orderNoWords'

const props = defineProps<{ id: string }>()
const q = useRoute().query
const bid = Number(q.b) || 0
const what = q.what === 'labels' ? 'labels' : 'prep'
const run = ref<GroupRun | null>(null)
const orders = ref<RunOrder[]>([])
const error = ref('')
onMounted(async () => {
  try {
    const id = Number(props.id)
    const [r, os] = await Promise.all([getRun(bid, id), runOrders(bid, id)])
    run.value = r
    orders.value = os
  } catch (e) { error.value = (e as Error).message }
})
const live = computed(() => orders.value.filter(liveOrder))
const prep = computed(() => runPrep(orders.value))
const cur = computed(() => run.value?.currency ?? '')
const head = computed(() => run.value ? runTitle(run.value) : '')
// the store's rider brings it to one place or to each one's address: the
// label carries the digits to type, as the ticket does
const checkOf = (o: RunOrder) => run.value && run.value.mode !== 'pickup'
  ? ticketCheckNo({ order_no: o.order_no, service_type: 'delivery', kind: 'goods' }) : null
// a run paid first takes nothing at the door, whether the transfer was seen yet or not
function payLine(o: RunOrder): string {
  const p = bagPay(run.value!.pay, o)
  return p === 'take' ? t('gr.pr.take', { s: money(o.due, cur.value) }) : t('gr.pr.' + p)
}
const goodsLine = (g: RunOrder['goods'][number]) => `${g.qty} × ${g.name}${g.opts ? ' ' + g.opts : ''}`

// printing the labels is printing each order's ticket (Q12 of the handoff
// check): the desk and the rider stop being told it was not printed
let printedAt = 0
function printed() {
  if (what !== 'labels' || Date.now() - printedAt < 5000) return
  printedAt = Date.now()
  for (const o of live.value) post(`/merchant/orders/${o.order_id}/printed`, {}).catch(() => { printedAt = 0 })
}
window.addEventListener('beforeprint', printed)
onBeforeUnmount(() => window.removeEventListener('beforeprint', printed))
const print = () => { printed(); window.print() }
</script>

<template>
  <div class="rpr">
    <p v-if="error" class="error no-print">{{ error }}</p>
    <template v-else-if="run">
      <button class="btn primary no-print" data-testid="rpr-print" @click="print">{{ t('gr.pr.go') }}</button>
      <div v-if="what === 'prep'" class="rpr-sheet" data-testid="rpr-prep">
        <h1 class="rpr-h">{{ t('gr.pr.prep_h') }}</h1>
        <p><b>{{ head }}</b></p>
        <p>{{ run.brand_name }} · {{ t('gr.pr.orders', { n: live.length }) }} · {{ t('gr.pr.closes', { at: whenText(run.closes_at, run.timezone) }) }}</p>
        <hr />
        <div v-for="p in prep" :key="p.name + p.opts" class="rpr-row" data-testid="rpr-prep-row">
          <div><b>{{ p.name }}</b> <span>{{ p.opts }}</span><small v-if="p.notes">{{ p.notes }}</small></div>
          <b class="rpr-q">×{{ p.qty }}</b>
        </div>
        <p v-if="!prep.length">{{ t('gr.prep_none') }}</p>
        <hr />
        <p class="rpr-foot">{{ t('gr.pr.nos', { list: live.map(o => runNoText(o.run_no)).join(' ') || '—' }) }}</p>
      </div>
      <template v-else>
        <p v-if="!live.length" class="no-print">{{ t('gr.prep_none') }}</p>
        <div v-for="o in live" :key="o.order_id" class="rpr-lbl" data-testid="rpr-label" :data-no="o.run_no">
          <div class="rpr-top"><span>{{ t('gr.pr.tag') }}</span><span>{{ run.brand_name }}</span></div>
          <div class="rpr-no" data-testid="rpr-no">{{ runNoText(o.run_no) }}</div>
          <p class="rpr-who"><b data-testid="rpr-name">{{ bagName(o.name) || '—' }}</b><template v-if="o.unit"> · {{ o.unit }}</template></p>
          <p class="rpr-when">{{ head }}</p>
          <hr />
          <p v-for="(g, i) in o.goods" :key="i" class="rpr-g">{{ goodsLine(g) }}<small v-if="g.note">{{ g.note }}</small></p>
          <hr />
          <p class="rpr-pay" data-testid="rpr-pay"><b>{{ payLine(o) }}</b></p>
          <div v-if="checkOf(o)" class="rpr-hc" data-testid="rpr-check">
            <div class="rpr-hc-k">{{ t('on.id') }}</div>
            <div class="rpr-hc-n"><span>{{ checkOf(o)!.head }}</span><b data-testid="rpr-check-tail">{{ checkOf(o)!.tail }}</b></div>
            <div class="rpr-hc-k">{{ t('hc.tk.type') }}</div>
          </div>
        </div>
      </template>
    </template>
  </div>
</template>

<style scoped>
.rpr { width: 80mm; max-width: 100%; margin: 0 auto; padding: 8px; background: #fff; color: #000; font-size: 13px; }
.rpr p { margin: 4px 0; }
.rpr hr { border: 0; border-top: 1px dashed #000; margin: 8px 0; }
.rpr-h { font-size: 24px; text-align: center; border: 2px solid #000; padding: 4px; margin: 6px 0; }
.rpr-row { display: flex; justify-content: space-between; align-items: flex-start; gap: 8px; padding: 4px 0; font-size: 15px; }
.rpr-row small { display: block; font-size: 12px; font-weight: 700; }
.rpr-q { font-size: 22px; white-space: nowrap; }
.rpr-foot { font-size: 12px; word-break: break-all; }
.rpr-lbl { padding: 4px 0 10px; break-after: page; page-break-after: always; }
.rpr-lbl + .rpr-lbl { border-top: 2px dashed #000; margin-top: 10px; padding-top: 10px; }
.rpr-top { display: flex; justify-content: space-between; font-size: 12px; }
.rpr-no { font-size: 64px; font-weight: 900; line-height: 1; text-align: center; border: 4px solid #000; border-radius: 6px; margin: 6px 0; font-variant-numeric: tabular-nums; }
.rpr-who { font-size: 18px; }
.rpr-when { font-size: 12px; }
.rpr-g { font-size: 15px; font-weight: 700; }
.rpr-g small { display: block; font-size: 12px; padding-inline-start: 12px; }
.rpr-pay { font-size: 18px; text-align: center; }
.rpr-hc { border: 2px solid #000; border-radius: 4px; padding: 4px 6px; margin: 6px 0 0; }
.rpr-hc-k { font-size: 11px; }
.rpr-hc-n { display: flex; align-items: center; justify-content: space-between; gap: 6px; font-variant-numeric: tabular-nums; }
.rpr-hc-n b { font-size: 32px; font-weight: 900; line-height: 1.1; border: 3px solid #000; padding: 0 6px; letter-spacing: .06em; }
@media print { .rpr-lbl + .rpr-lbl { border-top: 0; margin-top: 0; padding-top: 4px; } }
</style>
