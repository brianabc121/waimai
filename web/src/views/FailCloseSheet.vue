<script setup lang="ts">
// Closing a failed delivery (docs/DELIVERY_FAIL_DESIGN.md §4.4, mockup 04,
// rules SB3–SB5): why, whose side it was, and on the customer's side what the
// store keeps of what was paid. The same dialog on the dispatch page and the
// order details. What was paid comes from the server (GET …/close-failed);
// the close says what it showed (expect_paid), and when that changed
// meanwhile nothing is done and the dialog shows it again. What came back
// (docs/FAIL_WASTE_STATS_DESIGN.md §3.1, mockup 01) is wasted by default,
// line by line; what can still be sold is put back into stock.
// Every amount shown is the server's: the same GET takes what the staff
// picked (whose side, kept, what goes back) and answers the plan of that
// close; this page works out no money of its own (PRICING_CHECK §5 point 6;
// review 21f1e0c F17-16), and closes only on a plan of what is picked now.
import { computed, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { ApiError, get, post } from '../api'
import { has, money, t, toMinor } from '../i18n'
import { methodText } from '../overpaid'
import { can } from '../session'
import StockPhotos from './stock/StockPhotos.vue'
import '../checkout'
import '../deliveryFail'
import type { Order } from '../types'

interface Goods { order_item_id: number; name: string; qty: number; stock: boolean; cost?: number }
type Fault = '' | 'customer' | 'store'
// the plan of a close (app.FailClosePlan): kept_ok false, the close would
// refuse what is kept; cost and cost_back only for who may see costs
interface Plan {
  fault: Fault; kept: number; kept_ok: boolean; give_back: number; credit_back: number; back: number
  lines: { order_item_id: number; wasted: number; back: number; cost?: number }[]
  wasted: number; put_back: number; bag_back: boolean; wastes: boolean; cost?: number; cost_back?: number
}
interface Quote {
  paid: number; prepaid: number; credit: number; pay_type: string; method: string; fee: number; keep_fee: number
  code: string; fault: Fault; stock: boolean; waste?: number; lines: Goods[]; extras: boolean; extra?: number; plan: Plan
}

const props = defineProps<{ order: Order }>()
const emit = defineEmits<{ close: []; done: [] }>()

// the server's CloseCodes, in the order offered; the first four are the
// customer's side, vehicle and late the store's, other either
const CODES = ['unreachable', 'refused', 'address', 'gone', 'vehicle', 'late', 'other']
const faultOf = (c: string): Fault => ['unreachable', 'refused', 'address', 'gone'].includes(c) ? 'customer'
  : c === 'vehicle' || c === 'late' ? 'store' : ''

const version = ref(props.order.version)
const cur = computed(() => props.order.currency)
const m = (v: number) => money(v, cur.value)
const q = ref<Quote | null>(null)
const error = ref('')
// why the plan could not be read: gone with the next one that is
const planError = ref('')
const busy = ref(false)
const code = ref('')
const words = ref('')
const fault = ref<Fault>('')
const keptText = ref('0')

const text = (v: number) => (v / 100).toFixed(2)
// what came back (§3.1): each line wasted unless some of it is put back
const back = reactive<Record<number, number>>({})
const putOf = (l: Goods) => back[l.order_item_id] ?? 0
function step(l: Goods, d: number) { back[l.order_item_id] = Math.min(l.qty, Math.max(0, putOf(l) + d)) }

// what is typed to keep: a well-formed amount or nothing the server is asked
// about; on the store's side nothing is kept (SB3)
const keptTyped = computed(() => /^\d*(\.\d{0,2})?$/.test(keptText.value.trim()) && keptText.value.trim() !== '.')
const kept = computed(() => fault.value === 'customer' && keptTyped.value ? toMinor(keptText.value.trim() || '0') : 0)
// what is picked now, as the server is asked for its plan
const pick = computed(() => {
  const b = Object.entries(back).filter(([, n]) => n > 0).map(([id, n]) => `${id}:${n}`).sort().join(',')
  return `fault=${fault.value}&kept=${kept.value}` + (b ? `&back=${b}` : '')
})
// the pick the plan shown answers: the numbers are of what is picked now
// only when the two are the same
const planned = ref('')
const fresh = computed(() => !!q.value && planned.value === pick.value)
let asked = 0
// read again: the order's version, then the plan. The plan alone let the next tap go with the old version, refused
// once more (review 1184f67 F17-16)
async function again() {
  planError.value = ''
  try { version.value = (await get<Order>(`/merchant/orders/${props.order.id}`)).version } catch (x) { planError.value = (x as Error).message; return }
  await load(!q.value)
}
async function load(first: boolean) {
  const n = ++asked, p = first ? '' : pick.value
  planError.value = ''
  try {
    const x = await get<Quote>(`/merchant/orders/${props.order.id}/close-failed` + (p ? '?' + p : ''))
    if (n !== asked) return
    q.value = x
    if (first) {
      // the rider's reason, and whose side it makes it (§4.4: 默认带骑手报的原因)
      code.value = CODES.includes(x.code) ? x.code : ''
      fault.value = x.fault || faultOf(code.value)
    }
    // the plan that came is of what was asked: on opening, of nothing kept
    // and nothing back on the side the rider's reason makes it
    planned.value = first ? `fault=${x.plan.fault}&kept=0` : p
    // picked on meanwhile: asked again, so the plan is never left behind
    if (planned.value !== pick.value) void load(false)
  } catch (e) { if (n === asked) planError.value = (e as Error).message }
}
onMounted(() => void load(true))
// a change of what is picked: the plan is asked again, a moment after the
// last key
let timer: ReturnType<typeof setTimeout> | undefined
watch(pick, () => {
  clearTimeout(timer)
  if (!q.value || planned.value === pick.value) return
  timer = setTimeout(() => void load(false), 200)
})
onBeforeUnmount(() => clearTimeout(timer))

function pickCode(c: string) {
  code.value = c
  pickFault(faultOf(c) || (c === 'other' ? '' : fault.value))
}
function pickFault(f: Fault) {
  fault.value = f
  if (f === 'store') keptText.value = '0'
}

const paid = computed(() => q.value?.paid ?? 0)
const plan = computed(() => q.value?.plan)
// more than was paid cannot be kept: the server says so (kept_ok), and what
// is not an amount is not asked at all
// (only on the customer's side: elsewhere the box is not shown and nothing is kept, review R11 F17-6)
const keptOk = computed(() => fault.value !== 'customer' || (keptTyped.value && (!fresh.value || !!plan.value?.kept_ok)))
const how = computed(() => q.value ? methodText(q.value.pay_type, q.value.method) : '')
const presets = computed(() => [
  { k: 'all_back', v: 0 },
  ...(q.value?.keep_fee ? [{ k: 'keep_fee', v: q.value.keep_fee }] : []),
  { k: 'keep_all', v: paid.value },
])

const photos = ref<number[]>([])
const shooting = ref(false)
const goods = computed(() => q.value?.lines ?? [])
const stockLines = computed(() => goods.value.filter(l => l.stock))
const costs = computed(() => q.value?.extra != null)
// what the waste of a line takes, as the server's plan has it
const wasteCost = (l: Goods) => plan.value?.lines.find(x => x.order_item_id === l.order_item_id)?.cost ?? 0
const wastes = computed(() => !!plan.value?.wastes)
// the photos go away with the waste: an upload still going there never says it ended (review R11 F17-7)
watch(wastes, on => { if (!on) shooting.value = false })
const photoBase = computed(() => `/merchant/branches/${props.order.branch_id}`)
const canPhoto = can('inventory.daily', 'inventory.manage')

const ready = computed(() => !!q.value && fresh.value && !!code.value && (code.value !== 'other' || !!words.value.trim()) && !!fault.value
  && keptOk.value && !shooting.value)

async function go() {
  if (!ready.value || busy.value || !q.value) return
  busy.value = true
  error.value = ''
  try {
    await post(`/merchant/orders/${props.order.id}/close-failed`, {
      expected_version: version.value, code: code.value, reason: code.value === 'other' ? words.value.trim() : '',
      fault: fault.value, kept: q.value.plan.kept, expect_paid: q.value.paid,
      back: stockLines.value.filter(l => putOf(l) > 0).map(l => ({ order_item_id: l.order_item_id, put_back: putOf(l) })),
      photo_ids: wastes.value ? photos.value : [],
    })
    emit('done')
  } catch (e) {
    if (e instanceof ApiError && e.code === 'AMOUNT_CHANGED') {
      error.value = t('sb.cl.changed')
      planned.value = ''
      await load(false)
    } else if (e instanceof ApiError && e.code === 'VERSION_CONFLICT') {
      // the message says it was read again: it is, or every try after this
      // one was refused as well. The plan is no plan until it has been read
      // again too: with the new version and what was given back worked out
      // before it, the next tap closed the order by figures nobody had
      // looked at (review bea0966 F17+F01-7)
      error.value = t('conflict')
      planned.value = ''
      await again()
    }
    else if (e instanceof ApiError && has('sb.cl.err.' + e.code)) error.value = t('sb.cl.err.' + e.code)
    else error.value = (e as Error).message
  }
  busy.value = false
}
</script>

<template>
  <Teleport to="body">
  <div class="fc-mask" @click.self="emit('close')" @keydown.esc.stop="emit('close')">
    <form class="fc" role="dialog" aria-modal="true" aria-labelledby="fc-title" data-testid="fail-close" @submit.prevent="go">
      <header class="fc-head">
        <div>
          <h3 id="fc-title">{{ t('sb.cl.title', { no: order.public_no }) }}</h3>
          <p class="fc-sub">{{ t('sb.cl.sub', { total: m(order.totals.total) }) }}</p>
        </div>
        <button type="button" class="fc-x" :aria-label="t('sb.cl.back')" @click="emit('close')">×</button>
      </header>

      <section class="fc-sec">
        <div class="fc-label">{{ t('sb.cl.why') }}</div>
        <div class="fc-chips" role="group" :aria-label="t('sb.cl.why')">
          <button v-for="c in CODES" :key="c" type="button" class="fc-chip" :class="{ on: code === c }" :aria-pressed="code === c"
            data-testid="fc-code" :data-code="c" @click="pickCode(c)">{{ t('sb.cl.code.' + c) }}</button>
        </div>
        <input v-if="code === 'other'" v-model="words" class="fc-words" maxlength="200" :placeholder="t('sb.cl.other_ph')" data-testid="fc-words" />
      </section>

      <section class="fc-sec">
        <div class="fc-label">{{ t('sb.cl.fault') }}</div>
        <div class="fc-row">
          <div class="fc-seg" role="group" :aria-label="t('sb.cl.fault')">
            <button v-for="f in (['customer', 'store'] as const)" :key="f" type="button" :class="{ on: fault === f }" :aria-pressed="fault === f"
              data-testid="fc-fault" :data-fault="f" @click="pickFault(f)">{{ t('sb.cl.f.' + f) }}</button>
          </div>
          <span class="fc-muted">{{ t(code === 'other' && !fault ? 'sb.cl.fault_pick' : 'sb.cl.fault_hint') }}</span>
        </div>
      </section>

      <section class="fc-sec" data-testid="fc-money">
        <div class="fc-label">{{ t('sb.cl.money') }}</div>
        <p v-if="!q && !planError" class="fc-muted">{{ t('loading') }}</p>
        <p v-else-if="q && !paid" class="fc-muted" data-testid="fc-unpaid">{{ t('sb.cl.unpaid') }}</p>
        <template v-else-if="q">
          <div class="fc-row fc-paid">
            <span>{{ t('sb.cl.paid', { s: m(paid) }) }}</span>
            <span v-if="q.prepaid" class="fc-tag">{{ t('sb.cl.ahead', { how }) }}<template v-if="q.credit"> {{ m(q.prepaid) }}</template></span>
            <span v-if="q.credit" class="fc-tag">{{ t('ck.pt.credit') }}<template v-if="q.prepaid"> {{ m(q.credit) }}</template></span>
            <span v-if="fault === 'customer'" class="fc-presets">
              <button v-for="p in presets" :key="p.k" type="button" class="fc-preset" :class="{ on: kept === p.v }" :data-preset="p.k"
                @click="keptText = text(p.v)">{{ t('sb.cl.' + p.k, { s: m(p.v) }) }}</button>
            </span>
          </div>
          <template v-if="fault === 'customer'">
            <label class="fc-row fc-kept">
              <span>{{ t('sb.cl.kept') }}</span>
              <input v-model="keptText" inputmode="decimal" class="fc-amount" :class="{ bad: !keptOk }" data-testid="fc-kept" />
              <span class="fc-muted" :class="{ bad: !keptOk }">{{ t(keptOk ? 'sb.cl.kept_hint' : 'sb.cl.kept_bad', { s: m(paid) }) }}</span>
            </label>
            <div v-if="plan?.kept_ok" class="fc-boxes" :class="{ stale: !fresh }" :aria-busy="!fresh">
              <div class="fc-box"><span>{{ t('sb.cl.takings') }}</span><b data-testid="fc-takings">{{ m(plan.kept) }}</b></div>
              <div class="fc-box back"><span>{{ t('sb.cl.give_back') }}</span>
                <b data-testid="fc-give-back">{{ m(plan.back) }}</b>
                <small v-if="plan.give_back"><template v-if="plan.credit_back">{{ m(plan.give_back) }} · </template>{{ t('sb.cl.give_how', { how }) }}</small>
                <small v-if="plan.credit_back" data-testid="fc-credit-back">{{ t('sb.cl.credit_back', { s: m(plan.credit_back) }) }}</small>
                <small v-if="!plan.back">{{ t('sb.cl.nothing_back') }}</small>
              </div>
            </div>
          </template>
          <p v-else-if="fault === 'store'" class="fc-store">{{ t('sb.cl.store_all') }}</p>
        </template>
      </section>

      <section v-if="q?.stock" class="fc-sec fc-goods" data-testid="fc-goods">
        <div class="fc-label"><b>{{ t('sb.cl.goods') }}</b> <span class="fc-muted">{{ t('sb.cl.goods_hint') }}</span></div>
        <div class="fc-gl fc-gh" :class="{ nocost: !costs }"><span>{{ t('sb.cl.col.item') }}</span><span class="r">{{ t('sb.cl.col.waste') }}</span>
          <span class="r">{{ t('sb.cl.col.back') }}</span><span v-if="costs" class="r">{{ t('sb.cl.col.cost') }}</span></div>
        <div v-for="l in goods" :key="l.order_item_id" class="fc-gl" :class="{ nocost: !costs, gone: !l.stock, back: l.stock && putOf(l) === l.qty }"
          data-testid="fc-good" :data-item="l.name">
          <span><b>{{ l.name }}</b> ×{{ l.qty }}</span>
          <template v-if="l.stock">
            <span class="r"><b data-testid="fc-good-waste">{{ l.qty - putOf(l) }}</b></span>
            <span class="r"><span class="fc-step">
              <button type="button" :disabled="!putOf(l)" :aria-label="t('sb.cl.less', { name: l.name })" data-testid="fc-less" @click="step(l, -1)">−</button>
              <b data-testid="fc-good-back">{{ putOf(l) }}</b>
              <button type="button" :disabled="putOf(l) >= l.qty" :aria-label="t('sb.cl.more', { name: l.name })" data-testid="fc-more" @click="step(l, 1)">＋</button>
            </span></span>
            <span v-if="costs" class="r fc-num" :class="{ stale: !fresh }">{{ m(wasteCost(l)) }}</span>
          </template>
          <span v-else class="fc-muted fc-nostock">{{ t('sb.cl.no_stock') }}</span>
        </div>
        <p v-if="q.extras && !q.plan.bag_back" class="fc-muted fc-extra">{{ t(costs ? 'sb.cl.extra' : 'sb.cl.extra_any', { s: m(q.extra ?? 0) }) }}</p>
        <div class="fc-row fc-gsum" :class="{ stale: !fresh }" :aria-busy="!fresh" data-testid="fc-goods-sum">
          <span v-if="wastes">{{ t('sb.cl.sum', { n: q.plan.wasted }) }}<template v-if="costs"> · {{ t('sb.cl.sum_cost') }} <b class="fc-num">{{ m(q.plan.cost ?? 0) }}</b></template></span>
          <span v-else>{{ t('sb.cl.all_put') }}</span>
          <span v-if="q.plan.put_back" class="fc-muted">· {{ t('sb.cl.sum_back', { n: q.plan.put_back }) }}<template v-if="costs"> {{ m(q.plan.cost_back ?? 0) }}</template></span>
        </div>
        <StockPhotos v-if="canPhoto && wastes" v-model="photos" :base="photoBase" :max="3" :label="t('sb.cl.photos')"
          @busy="shooting = $event" @error="error = $event" />
        <p v-if="wastes" class="fc-note" data-testid="fc-doc-note">{{ t('sb.cl.doc_note', { no: order.public_no }) }}</p>
      </section>
      <p class="fc-sec fc-muted fc-after">{{ t('sb.cl.after') }}</p>
      <!-- a courier written down for it: taken off with the order (CloseFailed), the staff call it off in its app -->
      <p v-if="order.courier?.status === 'booked'" class="fc-note" data-testid="fc-courier">{{ t('sb.cl.courier', { s: order.courier.service }) }}</p>

      <p v-if="error" class="fc-error" role="alert" data-testid="fc-error">{{ error }}</p>
      <p v-if="planError" class="fc-error" role="alert" data-testid="fc-plan-error">{{ planError }}
        <button type="button" class="btn small" data-testid="fc-plan-retry" @click="again">{{ t('retry') }}</button></p>
      <footer class="fc-foot">
        <span class="fc-muted">{{ t('sb.cl.final') }}</span>
        <span class="fc-btns">
          <button type="button" class="btn" @click="emit('close')">{{ t('sb.cl.back') }}</button>
          <button type="submit" class="btn fc-go" :disabled="!ready || busy" data-testid="fc-go">{{ t('sb.cl.go') }}</button>
        </span>
      </footer>
    </form>
  </div>
  </Teleport>
</template>

<style scoped>
/* mockup 04: paper, deep red, quiet greys, as the reason dialog (ReasonSheet) */
.fc-mask { position: fixed; inset: 0; z-index: 70; display: grid; place-items: center; padding: 16px; background: rgba(30, 20, 14, .45); }
.fc { width: min(640px, 100%); max-height: calc(100vh - 32px); overflow: auto; box-sizing: border-box; background: #fffdf9;
  border: 1px solid #ebe2d7; border-radius: 16px; box-shadow: 0 24px 60px rgba(40, 20, 10, .28); color: #3a2a20; }
.fc-head { display: flex; justify-content: space-between; align-items: flex-start; gap: 12px; padding: 18px 20px 14px; border-bottom: 1px solid #ebe2d7; }
.fc-head h3 { margin: 0; font-size: 18px; }
.fc-sub { margin: 4px 0 0; color: #7a6c62; font-size: 13px; }
.fc-x { border: 1px solid #ebe2d7; background: #fff; border-radius: 10px; width: 34px; height: 34px; font-size: 18px; cursor: pointer; color: #3a2a20; }
.fc-sec { padding: 12px 20px; border-bottom: 1px solid #f1e9df; margin: 0; }
.fc-label { color: #7a6c62; font-size: 13px; margin-bottom: 8px; }
.fc-chips { display: flex; flex-wrap: wrap; gap: 8px; }
.fc-chip { border: 1px solid #e3d8cc; background: #fff; border-radius: 999px; padding: 6px 14px; font: inherit; font-size: 14px; cursor: pointer; color: inherit; }
.fc-chip.on { border-color: #b42318; background: #fbeae6; color: #8f1c13; font-weight: 600; }
.fc-words { margin-top: 8px; width: 100%; box-sizing: border-box; border: 1px solid #e3d8cc; border-radius: 10px; padding: 8px 10px; font: inherit; }
.fc-row { display: flex; flex-wrap: wrap; align-items: center; gap: 8px 12px; }
.fc-seg { display: inline-flex; border: 1px solid #e3d8cc; border-radius: 10px; overflow: hidden; }
.fc-seg button { border: 0; background: #fff; padding: 7px 16px; font: inherit; font-size: 14px; cursor: pointer; color: inherit; }
.fc-seg button.on { background: #a2291d; color: #fff; font-weight: 600; }
.fc-muted { color: #7a6c62; font-size: 13px; }
.fc-muted.bad, .fc-amount.bad { color: #b42318; border-color: #b42318; }
.fc-paid { font-size: 15px; }
.fc-tag { background: #e6f0fb; color: #2b5c8a; border-radius: 6px; padding: 2px 8px; font-size: 12px; }
.fc-presets { margin-inline-start: auto; display: inline-flex; gap: 6px; flex-wrap: wrap; }
.fc-preset { border: 1px solid #e3d8cc; background: #fff; border-radius: 8px; padding: 4px 10px; font: inherit; font-size: 13px; cursor: pointer; color: inherit; }
.fc-preset.on { border-color: #b42318; color: #8f1c13; }
.fc-kept { margin-top: 10px; }
.fc-amount { width: 120px; border: 1px solid #e3d8cc; border-radius: 10px; padding: 7px 10px; font: inherit; font-size: 15px; }
.fc-boxes { display: grid; grid-template-columns: 1fr 1fr; gap: 10px; margin-top: 12px; }
.fc-box { background: #fbf3ea; border-radius: 10px; padding: 10px 12px; display: grid; gap: 4px; }
.fc-box span { color: #7a6c62; font-size: 13px; }
.fc-box b { font-size: 20px; }
.fc-box.back { background: #fcefee; color: #8f1c13; }
.fc-box.back span { color: #a2291d; }
.fc-box small { font-size: 12px; }
.fc-store, .fc-line { margin: 0; font-size: 14px; }
.fc-after { font-size: 12px; }
.fc-error { margin: 0; padding: 8px 20px; color: #b42318; font-size: 13px; }
.fc-foot { display: flex; justify-content: space-between; align-items: center; gap: 10px; padding: 12px 20px 16px; flex-wrap: wrap; }
.fc-btns { display: inline-flex; gap: 8px; }
.fc-go { background: #a2291d; border-color: #a2291d; color: #fff; font-weight: 600; }
.fc-go:disabled { opacity: .45; }
.fc-box { align-content: start; }
/* what came back (mockup 01): a light paper block, a row a line */
.fc-goods { background: #fffaf2; }
.fc-gl { display: grid; grid-template-columns: minmax(0, 1fr) 56px 104px 92px; gap: 8px; align-items: center; padding: 6px 0;
  border-top: 1px solid #f1e9df; font-size: 14px; }
.fc-gl.nocost { grid-template-columns: minmax(0, 1fr) 56px 104px; }
.fc-gh { border-top: 0; padding-top: 0; color: #7a6c62; font-size: 12px; }
.fc-gl .r { text-align: end; }
.fc-gl.gone { color: #9a8d83; }
.fc-gl.back .fc-num { color: #9a8d83; }
.fc-nostock { grid-column: 2 / -1; text-align: end; }
.fc-step { display: inline-flex; align-items: center; border: 1px solid #e3d8cc; border-radius: 8px; overflow: hidden; background: #fff; }
.fc-step button { border: 0; background: #fff; width: 28px; height: 28px; font: inherit; cursor: pointer; color: inherit; }
.fc-step button:disabled { opacity: .35; cursor: default; }
.fc-step b { min-width: 26px; text-align: center; }
.fc-num { font-variant-numeric: tabular-nums; }
/* the server is being asked again: what is shown is of what was picked before */
.stale { opacity: .45; }
.fc-extra { margin: 6px 0 0; }
.fc-gsum { margin: 10px 0 8px; justify-content: flex-end; font-size: 14px; }
.fc-goods :deep(.field) { display: grid; gap: 6px; }
.fc-goods :deep(.field) > span { color: #7a6c62; font-size: 13px; }
.fc-note { margin: 8px 0 0; background: #e6f0fb; color: #2b5c8a; border-radius: 8px; padding: 8px 10px; font-size: 12px; }
@media (max-width: 560px) {
  .fc-boxes { grid-template-columns: 1fr; } .fc-presets { margin-inline-start: 0; }
  .fc-gl { grid-template-columns: minmax(0, 1fr) 36px 96px 76px; font-size: 13px; }
  .fc-gl.nocost { grid-template-columns: minmax(0, 1fr) 36px 96px; }
}
</style>
