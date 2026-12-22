<script setup lang="ts">
// "换骑手" (docs/RIDER_SWAP_DESIGN.md §4.3, mockup 03): one sheet for all the
// orders a rider who broke down still carries. Each order is handed over on
// the road (the default), brought back to the store, or made again at the
// store (§4.9: the default when the food was spoiled; the portion the rider
// carries is brought back or thrown away, wasted either way); who comes is one of
// the riders waiting at the store or one close by on the road, with how long
// they take and when each order would now arrive, all worked out by the
// server. The change of an order goes with its bag unless unticked (JJ3).
// The rider's orders not collected yet go to someone else in the same step.
import { computed, reactive, ref } from 'vue'
import { ApiError, get, post } from '../api'
import { money, t } from '../i18n'
import { stableKey } from '../retry'
import { hm } from '../dispatch'
import { foodText, kindText, km, mapsAt, minsSince, type SwapOptions, type SwapRider } from '../riderSwap'
import { firstChoice, keptChoice, waitRiders, type SwapPlan, type SwapRow } from '../swapPlan'

const props = defineProps<{ branchId: number; riderId: number; currency: string; timezone?: string; now: number }>()
const emit = defineEmits<{ close: []; done: [msg: string] }>()

const opts = ref<SwapOptions | null>(null)
const error = ref('')
const busy = ref(false)
const plan = reactive<SwapPlan>({ rider: 0, split: false, note: '', tell: true, waitTo: 0 })
// by order: how, who (split), the change with the bag
const rows = reactive<Record<number, SwapRow>>({})

// keep: read again after the server refused (review R11 F17-1): the refusal stays on the sheet and so does what
// staff had set, for every order and rider still there
async function load(keep = false) {
  if (!keep) error.value = ''
  try {
    const o = await get<SwapOptions>(`/merchant/branches/${props.branchId}/riders/${props.riderId}/swap-options`)
    const c = keep && opts.value ? keptChoice(o, { plan: { ...plan }, rows: { ...rows } }) : firstChoice(o)
    opts.value = o
    Object.assign(plan, c.plan)
    for (const id of Object.keys(rows)) if (!(id in c.rows)) delete rows[Number(id)]
    Object.assign(rows, c.rows)
  } catch (e) { if (!keep) error.value = (e as Error).message }
}
void load()

const tr = computed(() => opts.value?.trouble)
const riders = computed(() => opts.value?.riders ?? [])
const waitAt = computed(() => waitRiders(opts.value))
const orders = computed(() => (opts.value?.orders ?? []).filter(o => !o.going))
const going = computed(() => (opts.value?.orders ?? []).filter(o => !!o.going))
const byId = (id: number) => riders.value.find(r => r.rider_id === id)
const whoFor = (id: number) => plan.split ? rows[id]?.rider ?? 0 : plan.rider
const where = (r: SwapRider) => r.where === 'in' ? t('jj.s.in', { n: r.meet_minutes ?? '?' })
  : t('jj.s.road', { c: r.carrying, d: km(r.distance_m), n: r.meet_minutes ?? '?' })
const drop = (orderID: number) => byId(whoFor(orderID))?.drops?.[String(orderID)]
const pos = computed(() => {
  const x = tr.value
  if (!x) return null
  return x.now_lat != null && x.now_lng != null ? { lat: x.now_lat, lng: x.now_lng, at: x.now_at } : x.lat != null && x.lng != null ? { lat: x.lat, lng: x.lng, at: x.located_at } : null
})
function floatLine(orderID: number, change: number) {
  const r = byId(whoFor(orderID)), s = money(change, props.currency)
  if (rows[orderID]?.float) return t('jj.s.float_with', { s, name: r?.name ?? '' })
  return r?.where === 'in' ? t('jj.s.float_store', { name: r.name, s }) : t('jj.s.float_none', { name: r?.name ?? '' })
}
// what the customers are told, with the first order's new time
const tellLine = computed(() => {
  const first = orders.value.find(o => rows[o.order_id]?.mode === 'meet')
  if (!first || !tr.value) return ''
  const r = byId(whoFor(first.order_id)), d = drop(first.order_id)
  return t('jj.s.tell_line', { why: t('jj.c.kind.' + tr.value.kind), name: r?.name ?? '', time: d?.at ? hm(d.at, props.timezone) : '—' })
})
// where and who only matter when some order is handed over on the road
const anyMeet = computed(() => orders.value.some(o => rows[o.order_id]?.mode === 'meet'))
const ready = computed(() => orders.value.length > 0 && orders.value.every(o => rows[o.order_id]?.mode !== 'meet' || !!whoFor(o.order_id)))
// what the customers of the orders made again are told
const remakeLine = computed(() => tr.value && orders.value.some(o => rows[o.order_id]?.mode === 'remake') ? t('jj.s.tell_remake', { why: t('jj.c.kind.' + tr.value.kind) }) : '')
const key = stableKey()
async function go() {
  const x = tr.value
  if (!x || !ready.value || busy.value) return
  const p = pos.value
  const body = {
    trouble_id: x.id, meet_note: plan.note.trim(), tell: plan.tell,
    ...(opts.value?.meet ? { meet_lat: opts.value.meet[0], meet_lng: opts.value.meet[1] } : p ? { meet_lat: p.lat, meet_lng: p.lng } : {}),
    orders: orders.value.map(o => {
      const r = rows[o.order_id]
      if (r.mode === 'back') return { order_id: o.order_id, mode: 'back' }
      if (r.mode === 'remake') return { order_id: o.order_id, mode: 'remake', old: r.old }
      return { order_id: o.order_id, mode: 'meet', rider_id: whoFor(o.order_id), float_with: o.change > 0 && r.float }
    }),
    // only to a rider the select lists (review R11 F17-2)
    waiting: waitAt.value.some(r => r.rider_id === plan.waitTo) ? (opts.value?.waiting ?? []).map(w => ({ order_id: w.order_id, rider_id: plan.waitTo })) : [],
  }
  busy.value = true; error.value = ''
  try {
    await post(`/merchant/branches/${props.branchId}/riders/${props.riderId}/swap`, body, { 'Idempotency-Key': key.for(body) })
    key.done()
    const meet = body.orders.find(o => o.mode === 'meet') as { rider_id: number } | undefined
    emit('done', meet ? t('jj.s.done', { name: byId(meet.rider_id)?.name ?? '' }) : body.orders.some(o => o.mode === 'remake') ? t('jj.s.done_remake') : t('jj.s.done_back'))
  } catch (e) {
    const code = e instanceof ApiError ? e.code : ''
    error.value = t('jj.s.err.' + code) !== 'jj.s.err.' + code ? t('jj.s.err.' + code) : (e as Error).message
    if (code === 'RIDER_FAR' || code === 'RIDER_OFF' || code === 'RIDER_TROUBLE' || code === 'SWAP_OPEN') void load(true)
  }
  busy.value = false
}
</script>

<template>
  <div class="d-mask" @click.self="emit('close')">
    <div class="d-dlg sw" data-testid="swap-sheet">
      <h3>{{ t('jj.s.title', { name: tr?.rider_name ?? '', n: (opts?.orders ?? []).length }) }}</h3>
      <div v-if="error" class="banner bad small" data-testid="swap-error">{{ error }}</div>
      <template v-if="tr">
        <div class="small sw-tr">{{ t('jj.d.head', { kind: kindText(tr.kind), time: hm(tr.reported_at, timezone), food: foodText(tr.food) }) }}<template v-if="tr.note"> · {{ tr.note }}</template></div>
        <!-- where to meet: the rider's last position, and a line about the place (§4.3 1) -->
        <section v-if="anyMeet" class="sw-sec">
          <b>{{ t('jj.s.meet') }}</b>
          <div class="small muted">
            <template v-if="pos">{{ t('jj.s.meet_at', { name: tr.rider_name, n: minsSince(pos.at, now) }) }} · <a :href="mapsAt(pos.lat, pos.lng)" target="_blank" rel="noopener">{{ t('jj.d.see') }} ↗</a></template>
            <template v-else>{{ t('jj.s.meet_none') }}</template></div>
          <input v-model="plan.note" class="input" maxlength="200" :placeholder="t('jj.s.meet_note')" data-testid="swap-meet-note">
        </section>
        <!-- who comes (§4.3 3); with no one to send, why meeting is greyed -->
        <section v-if="anyMeet || !riders.length" class="sw-sec">
          <div class="row between"><b>{{ t('jj.s.who') }}</b>
            <button v-if="riders.length > 1 && orders.length > 1" type="button" class="btn link small" data-testid="swap-split" @click="plan.split = !plan.split">{{ plan.split ? t('jj.s.together') : t('jj.s.split') }}</button></div>
          <div v-if="!riders.length" class="banner warn small" data-testid="swap-none">{{ t('jj.s.none') }}</div>
          <label v-for="r in riders" v-show="!plan.split" :key="r.rider_id" class="sw-r" :class="{ on: plan.rider === r.rider_id }" :data-rider="r.name">
            <input v-model.number="plan.rider" type="radio" name="swap-rider" :value="r.rider_id">
            <span><b>{{ r.name }}</b> <span v-if="r.next" class="d-tg ok">{{ t('jj.s.next') }}</span>
              <span class="small muted sw-line">{{ where(r) }}</span>
              <span v-if="r.own?.length" class="small muted sw-line">{{ r.own.map(x => x.public_no + (x.eta_drop ? ' ' + hm(x.eta_drop, timezone) : '')).join('、') }}</span>
              <span v-if="r.own_late && plan.rider === r.rider_id" class="small sw-warn sw-line" data-testid="swap-own-late">{{ t('jj.s.own_late', { n: r.own_late }) }}</span></span>
          </label>
        </section>
        <!-- each order: how, who when split, when it now arrives, its change (§4.3 2, 4, 5) -->
        <section class="sw-sec">
          <div v-for="o in orders" :key="o.order_id" class="sw-o" data-testid="swap-order" :data-order="o.public_no">
            <div class="row between"><b>{{ o.public_no }}</b><span class="small">{{ o.due ? t('jj.s.due', { s: money(o.due, currency) }) : t('jj.s.paid') }}</span></div>
            <div class="small muted">{{ o.address }}</div>
            <div class="sw-seg">
              <button type="button" :class="{ on: rows[o.order_id]?.mode === 'meet' }" :disabled="!riders.length" data-mode="meet" @click="rows[o.order_id].mode = 'meet'">{{ t('jj.s.mode.meet') }}</button>
              <button type="button" :class="{ on: rows[o.order_id]?.mode === 'back' }" data-mode="back" @click="rows[o.order_id].mode = 'back'">{{ t('jj.s.mode.back') }}</button>
              <button v-if="o.remake" type="button" :class="{ on: rows[o.order_id]?.mode === 'remake' }" data-mode="remake" @click="rows[o.order_id].mode = 'remake'">{{ t('jj.s.mode.remake') }}</button>
            </div>
            <template v-if="rows[o.order_id]?.mode === 'meet'">
              <select v-if="plan.split" v-model.number="rows[o.order_id].rider" class="d-sel" data-testid="swap-order-rider">
                <option :value="0" disabled>{{ t('jj.s.pick') }}</option>
                <option v-for="r in riders" :key="r.rider_id" :value="r.rider_id">{{ r.name }}</option></select>
              <div v-if="drop(o.order_id)?.at" class="small" :class="{ 'sw-warn': (drop(o.order_id)?.late ?? 0) > 0 }" data-testid="swap-drop">
                {{ t('jj.s.drop', { p: hm(o.promise, timezone), e: hm(drop(o.order_id)!.at, timezone) }) }}<template v-if="(drop(o.order_id)?.late ?? 0) > 0"> · {{ t('jj.s.late', { n: drop(o.order_id)!.late }) }}</template></div>
              <label v-if="o.change > 0" class="small sw-float"><input v-model="rows[o.order_id].float" type="checkbox" data-testid="swap-float">{{ floatLine(o.order_id, o.change) }}</label>
            </template>
            <template v-else-if="rows[o.order_id]?.mode === 'remake'">
              <div class="small muted">{{ t('jj.s.remake_note') }}</div>
              <div class="sw-old small" data-testid="swap-old"><span>{{ t('jj.s.old', { name: tr.rider_name }) }}</span>
                <label><input v-model="rows[o.order_id].old" type="radio" :name="'old-' + o.order_id" value="bring" data-old="bring">{{ t('jj.s.old.bring') }}</label>
                <label><input v-model="rows[o.order_id].old" type="radio" :name="'old-' + o.order_id" value="toss" data-old="toss">{{ t('jj.s.old.toss') }}</label></div>
            </template>
            <div v-else class="small muted">{{ t('jj.s.back_note') }}</div>
          </div>
          <div v-for="o in going" :key="'g' + o.order_id" class="sw-o muted small">{{ o.public_no }} · {{ t('jj.s.going', { name: o.going!.to_name }) }}</div>
        </section>
        <!-- not collected yet: to another rider in the same step (§4.3 6) -->
        <section v-if="opts?.waiting?.length" class="sw-sec" data-testid="swap-waiting">
          <b class="small">{{ t('jj.s.waiting', { name: tr.rider_name }) }}</b>
          <div class="small muted">{{ opts.waiting.map(w => w.public_no).join('、') }}</div>
          <select v-model.number="plan.waitTo" class="d-sel" data-testid="swap-wait-to">
            <option :value="0">{{ t('jj.s.keep') }}</option>
            <option v-for="r in waitAt" :key="r.rider_id" :value="r.rider_id">{{ r.name }}</option></select>
        </section>
        <!-- the customers (§4.6) -->
        <label v-if="tellLine || remakeLine" class="sw-tell"><input v-model="plan.tell" type="checkbox" data-testid="swap-tell"><span><b>{{ t('jj.s.tell') }}</b>
          <span v-if="tellLine" class="small muted sw-line">{{ tellLine }}</span>
          <span v-if="remakeLine" class="small muted sw-line" data-testid="swap-tell-remake">{{ remakeLine }}</span></span></label>
      </template>
      <div v-else-if="!error" class="small muted">…</div>
      <div class="row"><span class="sp"></span><button type="button" class="btn" @click="emit('close')">{{ t('dsp.cancel') }}</button>
        <button type="button" class="btn primary" :disabled="!ready || busy" data-testid="swap-go" @click="go">{{ t('jj.s.go') }}</button></div>
    </div>
  </div>
</template>

<style scoped>
.d-mask { position: fixed; inset: 0; background: rgba(30, 20, 14, .45); z-index: 50; display: grid; place-items: center; padding: 16px; }
.d-dlg { background: var(--card); border-radius: 14px; padding: 16px; width: min(560px, 100%); max-height: 92vh; overflow: auto; display: grid; gap: 10px; }
.d-dlg h3 { margin: 0; font-size: 17px; }
.row { display: flex; gap: 8px; align-items: center; }
.between { justify-content: space-between; }
.sp { flex: 1; }
.sw-tr { color: #8a2a1f; font-weight: 700; }
.sw-sec { display: grid; gap: 6px; padding-top: 8px; border-top: 1px solid var(--line); }
.sw-r { display: flex; gap: 8px; align-items: flex-start; padding: 7px 9px; border: 1px solid var(--line); border-radius: 9px; cursor: pointer; }
.sw-r.on { border-color: var(--brand); background: #fff6f1; }
.sw-line { display: block; }
.sw-warn { color: #a35c00; }
.sw-o { display: grid; gap: 4px; padding: 8px 9px; border: 1px solid var(--line); border-radius: 9px; }
.sw-seg { display: inline-flex; border: 1px solid var(--line); border-radius: 8px; overflow: hidden; width: max-content; }
.sw-seg button { font: inherit; font-size: 12.5px; border: 0; background: none; padding: 4px 10px; cursor: pointer; }
.sw-seg button + button { border-inline-start: 1px solid var(--line); }
.sw-seg button.on { background: #2f1810; color: #fff; font-weight: 700; }
.sw-seg button:disabled { opacity: .5; cursor: default; }
.sw-float, .sw-tell { display: flex; gap: 6px; align-items: flex-start; }
.sw-old { display: flex; flex-wrap: wrap; gap: 4px 12px; align-items: center; }
.sw-old label { display: inline-flex; gap: 4px; align-items: center; }
.d-sel { border: 1px solid #decab3; border-radius: 7px; background: var(--card); padding: 5px 8px; font-size: 13px; }
.d-tg { display: inline-block; font-size: 10.5px; font-weight: 700; border-radius: 4px; padding: 0 5px; line-height: 16px; }
.d-tg.ok { background: #e3f4e6; color: #1f7a35; }
</style>
