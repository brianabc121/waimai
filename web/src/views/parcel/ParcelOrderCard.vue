<script setup lang="ts">
// A parcel order as its customer sees it (docs/PARCEL_DESIGN.md §4.6–§4.9):
// where it is (待打包 → 待付款 → 待出库 → 运输中 → 已到 → 已签收), the quote
// to pay with coupons, the store balance and a transfer or 到付, moving it
// to another line, a new quote when it expired, withdrawing it before it is
// paid, the boxes, the track, and the pickup code at the pickup point.
import { computed, ref, watch } from 'vue'
import { ApiError, get, newKey, post } from '../../api'
import { money, t } from '../../i18n'
import { stamp } from '../../orders'
import { couponTitle } from '../../coupons'
import type { CouponChoice, Order } from '../../types'
import { days, extraName, kg, lineName, nodeText, perText, sides, trackOf, type ParcelCheckout, type ParcelLine, type ParcelStoreInfo } from '../../parcel'

const props = defineProps<{ order: Order; token: string; chat: boolean }>()
const emit = defineEmits<{ changed: [o: Order] }>()
const o = computed(() => props.order)
const p = computed(() => o.value.parcel!)
const st = computed(() => o.value.display_status)
const tz = computed(() => o.value.timezone)
const cur = computed(() => o.value.currency)
const closed = computed(() => st.value === 'cancelled' || st.value === 'rejected')
const done = computed(() => st.value === 'parcel_done')
const error = ref(''), busy = ref(false)

// the steps of a shipment; a pickup ends at the point, a delivery at the door
const STEPS = ['requested', 'quoted', 'ready', 'departed', 'arrived', 'done'] as const
const stepAt = computed(() => {
  const s = st.value
  if (s === 'parcel_requested') return 0
  if (s === 'parcel_quoted' || s === 'parcel_expired' || s === 'parcel_checking') return 1
  if (s === 'parcel_ready') return 2
  if (s === 'parcel_transit') return 3
  if (s === 'parcel_done') return 5
  return 4
})
const hint = computed(() => {
  const s = st.value
  if (closed.value) return t('jy.c.o.h.cancelled') + (o.value.close_reason && o.value.close_reason !== 'customer_cancelled' ? ` · ${o.value.close_reason}` : '')
  if (s === 'parcel_quoted') return t('jy.c.o.h.quoted', { until: p.value.quote_until ? stamp(p.value.quote_until, tz.value) : '' })
  if (s === 'parcel_ready' && o.value.payment_status !== 'paid') return t('jy.c.o.h.cod')
  const k = { parcel_requested: 'requested', parcel_expired: 'expired', parcel_checking: 'checking', parcel_ready: 'ready', parcel_transit: 'departed',
    parcel_at_point: 'at_point', parcel_arrived: 'arrived', parcel_delivering: 'delivering', parcel_done: 'done' }[s]
  return k ? t('jy.c.o.h.' + k) : ''
})
const track = computed(() => trackOf(p.value).reverse())
const boxesWeight = computed(() => p.value.boxes.reduce((n, b) => n + b.charge_g, 0))

async function act(path: string, body: object = {}) {
  busy.value = true; error.value = ''
  try { emit('changed', await post<Order>(`/customer/orders/${props.token}/parcel/${path}`, body)); return true }
  catch (e) { error.value = errText(e); return false }
  finally { busy.value = false }
}
function errText(e: unknown) {
  if (e instanceof ApiError && e.code === 'QUOTE_EXPIRED') return t('jy.c.o.h.expired')
  if (e instanceof ApiError && e.code === 'QUOTE_CHANGED') return t('amount_changed')
  return (e as Error).message
}
async function withdraw() { if (confirm(t('jy.c.o.cancel_ask'))) await act('cancel', { reason: '' }) }
const requote = () => act('requote')

// ---- another line: those of the same warehouse that take these goods ----
const lines = ref<ParcelLine[] | null>(null), moving = ref(false)
const canMove = computed(() => st.value === 'parcel_quoted' && !p.value.pay_claim)
async function openMove() {
  moving.value = !moving.value
  if (!moving.value || lines.value || !o.value.store) return
  try { lines.value = (await get<ParcelStoreInfo>(`/stores/${o.value.store.slug}/parcel`)).lines.filter(l => l.id !== p.value.line_id) }
  catch (e) { error.value = errText(e) }
}
async function moveTo(l: ParcelLine) {
  if (!confirm(t('jy.c.o.line_ask'))) return
  if (await act('line', { line_id: l.id })) { moving.value = false; await preview() }
}

// ---- paying the quote (§4.7) ----
const canPay = computed(() => st.value === 'parcel_quoted' && !p.value.pay_claim)
const co = ref<ParcelCheckout | null>(null)
const picked = ref<number[]>([])
const pay = ref({ balance: true, way: '' as '' | 'transfer' | 'cod', channel: 0, ref: '' })
let payKey = newKey()
async function preview() {
  if (!canPay.value) { co.value = null; return }
  try {
    co.value = await post<ParcelCheckout>(`/customer/orders/${props.token}/parcel/pay-preview`, { coupon_ids: picked.value })
    picked.value = co.value.applied.map(a => a.id)
    if (!pay.value.channel && co.value.channels.length) pay.value.channel = co.value.channels[0].id
  } catch (e) { error.value = errText(e) }
}
watch(canPay, on => { if (on) void preview() }, { immediate: true })
// one coupon of each kind, as at checkout
function toggleCoupon(c: CouponChoice) {
  const others = picked.value.filter(x => x !== c.id && co.value?.coupons.find(y => y.id === x)?.kind !== c.kind)
  picked.value = picked.value.includes(c.id) ? others : [...others, c.id]
  void preview()
}
function why(c: CouponChoice) {
  return c.reason === 'below_threshold' ? t('cp.short_by', { amt: money(c.short, cur.value) }) : c.reason === 'delivery_only' ? t('cp.delivery_only') : t('cp.no_saving')
}
const fromBalance = computed(() => co.value && pay.value.balance ? Math.min(co.value.balance.total, co.value.totals.total) : 0)
const due = computed(() => co.value ? co.value.totals.total - fromBalance.value : 0)
async function payNow() {
  if (!co.value) return
  const way = due.value <= 0 ? '' : pay.value.way
  if (due.value > 0 && !way) { error.value = t('jy.c.o.way'); return }
  busy.value = true; error.value = ''
  try {
    const r = await post<Order>(`/customer/orders/${props.token}/parcel/pay`, {
      coupon_ids: picked.value, use_balance: pay.value.balance && co.value.balance.total > 0, way,
      channel_id: way === 'transfer' ? pay.value.channel : 0, ref: way === 'transfer' ? pay.value.ref : '', expected_total: co.value.totals.total,
    }, { 'Idempotency-Key': payKey })
    payKey = newKey()
    emit('changed', r)
  } catch (e) {
    error.value = errText(e)
    if (e instanceof ApiError && e.code === 'QUOTE_CHANGED') { payKey = newKey(); await preview() }
  } finally { busy.value = false }
}
const channelName = (id: number) => co.value?.channels.find(c => c.id === id)?.name ?? ''
</script>

<template>
  <div class="pc" data-testid="parcel-order" :data-status="st">
    <section class="od-card pc-now" :class="{ closed, done }" data-testid="parcel-state">
      <div class="top">
        <div class="tl">
          <h1 data-testid="parcel-status">{{ t('s.' + st) }}</h1>
          <span v-if="!closed" class="paid" :class="o.payment_status === 'paid' ? 'ok' : 'warn'">{{ t(o.payment_status) }}</span>
        </div>
        <p class="muted" data-testid="parcel-hint">{{ hint }}</p>
      </div>
      <ol v-if="!closed && !done" class="steps">
        <li v-for="(s, i) in STEPS" :key="s" :class="{ done: i < stepAt, cur: i === stepAt }"><span class="dot"></span><span class="lbl">{{ t('jy.ss.' + s) }}</span></li>
      </ol>
      <div v-if="st === 'parcel_at_point' && p.pickup_code" class="code" data-testid="parcel-code">
        <small>{{ t('jy.pickup_code') }}</small><b>{{ p.pickup_code }}</b><span>{{ t('jy.c.o.code_tip') }}</span>
      </div>
      <div class="where">
        <div class="row between"><span class="mark">{{ p.mark }}</span><span v-if="p.line" class="small">{{ lineName(p.line) }} · {{ days(p.line) }}</span></div>
        <template v-if="o.service_type === 'pickup' && p.point">
          <span><b>{{ t('jy.how.pickup') }}</b> · {{ p.point.name }}</span>
          <span class="small muted">{{ p.point.address }}<template v-if="p.point.hours"> · {{ p.point.hours }}</template></span>
          <span v-if="st === 'parcel_at_point' && p.point.keep_days" class="small muted">{{ t('jy.c.o.keep', { n: p.point.keep_days }) }}</span>
        </template>
        <template v-else>
          <span><b>{{ t('jy.c.o.to') }}</b> · {{ o.address_line }}<template v-if="o.address_unit"> · {{ o.address_unit }}</template></span>
        </template>
        <span v-if="p.last_mile" class="small">{{ p.last_mile }}<a v-if="p.last_mile_url" :href="p.last_mile_url" target="_blank" rel="noopener" data-testid="parcel-follow"> {{ t('jy.c.o.follow') }} ›</a></span>
      </div>
      <div v-if="error" class="banner bad">{{ error }}</div>
      <div class="acts" data-testid="parcel-actions">
        <button v-if="st === 'parcel_expired'" class="btn act primary" :disabled="busy" data-testid="parcel-requote" @click="requote">{{ t('jy.o.requote') }}</button>
        <button v-if="canMove" class="btn act" :disabled="busy" data-testid="parcel-move" @click="openMove">{{ t('jy.o.change_line') }}</button>
        <button v-if="(st === 'parcel_requested' || st === 'parcel_quoted' || st === 'parcel_expired') && !p.pay_claim" class="btn act" :disabled="busy" data-testid="parcel-withdraw" @click="withdraw">{{ t('jy.c.o.withdraw') }}</button>
        <router-link v-if="chat && o.store" class="btn act" :to="`/chat/${o.store.slug}`">{{ t('ch.contact_store') }}</router-link>
        <router-link v-if="o.store" class="btn act" :to="`/me/parcels/${o.store.slug}`" data-testid="parcel-store-link">{{ t('jy.c.mine') }}</router-link>
      </div>
      <div v-if="moving" class="move" data-testid="parcel-lines">
        <div v-if="lines && !lines.length" class="muted small">{{ t('jy.c.no_lines') }}</div>
        <button v-for="l in lines ?? []" :key="l.id" class="ln" :disabled="busy" :data-line="l.id" @click="moveTo(l)">
          <b>{{ lineName(l) }}</b><span class="small muted">{{ t('jy.m.' + l.mode) }} · {{ days(l) }}</span></button>
      </div>
    </section>

    <!-- the quote to pay -->
    <section v-if="canPay && co" class="od-card pc-pay" data-testid="parcel-pay">
      <h2>{{ t('jy.c.o.pay') }}</h2>
      <div v-if="co.coupons.length" class="cps">
        <small class="muted">{{ t('jy.c.o.coupons') }}</small>
        <label v-for="c in co.coupons" :key="c.id" class="check" :class="{ off: !c.usable }" data-testid="parcel-coupon">
          <input type="checkbox" :checked="picked.includes(c.id)" :disabled="!c.usable || busy" @change="toggleCoupon(c)" />
          {{ couponTitle(c, c.currency || cur) }}<small v-if="!c.usable" class="muted"> · {{ why(c) }}</small>
        </label>
      </div>
      <label v-if="co.balance.total > 0" class="check" data-testid="parcel-use-balance"><input v-model="pay.balance" type="checkbox" />{{ t('jy.c.o.balance', { amount: money(co.balance.total, cur) }) }}</label>
      <div class="sum row between"><span>{{ t('jy.c.o.due') }}</span><b data-testid="parcel-due">{{ money(Math.max(0, due), cur) }}</b></div>
      <template v-if="due > 0">
        <small class="muted">{{ t('jy.c.o.way') }}</small>
        <div class="ways">
          <label v-if="co.channels.length" class="check"><input v-model="pay.way" type="radio" value="transfer" data-testid="parcel-way-transfer" />{{ t('jy.c.o.transfer') }}</label>
          <label v-if="co.cod" class="check"><input v-model="pay.way" type="radio" value="cod" data-testid="parcel-way-cod" />{{ t('jy.c.o.cod') }}</label>
        </div>
        <template v-if="pay.way === 'transfer'">
          <select v-model.number="pay.channel" data-testid="parcel-channel"><option v-for="c in co.channels" :key="c.id" :value="c.id">{{ c.name }}</option></select>
          <input v-model="pay.ref" maxlength="60" :placeholder="t('jy.c.o.ref')" data-testid="parcel-ref" />
        </template>
      </template>
      <button class="btn primary block" :disabled="busy || (due > 0 && !pay.way)" data-testid="parcel-pay-go" @click="payNow">
        {{ due <= 0 ? t('jy.c.o.pay_go', { amount: money(co.totals.total, cur) }) : pay.way === 'cod' ? t('jy.c.o.cod_go') : pay.way === 'transfer' ? t('jy.c.o.sent', { amount: money(due, cur) }) : t('jy.c.o.pay_go', { amount: money(due, cur) }) }}</button>
    </section>
    <div v-if="p.pay_claim && st === 'parcel_checking'" class="banner info" data-testid="parcel-claimed">
      {{ t('jy.c.o.sent', { amount: money(p.pay_claim.amount, cur) }) }} · {{ p.pay_claim.method || channelName(p.pay_claim.channel_id) }}<template v-if="p.pay_claim.ref"> · {{ p.pay_claim.ref }}</template></div>

    <!-- the boxes and the parcels in them -->
    <section v-if="p.boxes.length || p.parcels.length" class="od-card" data-testid="parcel-boxes">
      <div class="row between"><h2>{{ p.boxes.length ? t('jy.c.o.boxes_title', { n: p.boxes.length }) : t('jy.parcels_n', { n: p.parcels.length }) }}</h2>
        <span v-if="p.boxes.length" class="small muted">{{ t('jy.charge_g') }} {{ kg(boxesWeight) }}</span></div>
      <div v-for="b in p.boxes" :key="b.id" class="box" data-testid="parcel-box">
        <b>#{{ b.no }}</b><span class="grow small">{{ kg(b.weight_g) }} · {{ sides(b) }}<template v-if="b.volume_g > b.weight_g"> · {{ t('jy.volume_g') }} {{ kg(b.volume_g) }}</template></span>
        <span v-if="b.over" class="tag warn">{{ t('jy.over') }}</span>
      </div>
      <div class="pl">
        <div v-for="x in p.parcels" :key="x.id" class="small"><span class="muted">{{ x.courier }}</span> {{ x.tracking }}<template v-if="x.goods"> · {{ x.goods }}</template><template v-if="x.weight_g"> · {{ kg(x.weight_g) }}</template></div>
      </div>
      <div v-if="p.extras.length" class="small"><span class="muted">{{ t('jy.c.p.extras') }}：</span>
        <span v-for="x in p.extras" :key="x.id" class="ex">{{ extraName(x) }}（{{ perText(x.per) }}）</span></div>
      <div v-if="p.insure" class="small"><span class="muted">{{ t('jy.insure') }}：</span>{{ t('jy.declared') }} ¥{{ p.declared_cny / 100 }}</div>
    </section>

    <!-- the track -->
    <section class="od-card" data-testid="parcel-track">
      <h2>{{ t('jy.c.o.follow') }}</h2>
      <ol class="track">
        <li v-for="(e, i) in track" :key="i" :class="{ first: i === 0 }"><b>{{ nodeText(e.node) }}</b><template v-if="e.note"> · {{ e.note }}</template>
          <small class="muted">{{ stamp(e.at, tz) }}</small></li>
      </ol>
    </section>
  </div>
</template>

<style scoped>
.pc { display: grid; gap: 12px; min-width: 0; }
.pc-now h1 { margin: 0; font-size: 20px; }
.tl { display: flex; align-items: center; justify-content: space-between; gap: 8px; }
.top p { margin: 4px 0 0; }
.closed h1 { color: var(--muted); }
.paid { flex: none; font-size: 12px; font-weight: 500; padding: 0 8px; border-radius: 6px; line-height: 22px; white-space: nowrap; }
.paid.warn { background: var(--gold-soft); color: #7a4a10; } .paid.ok { background: #e3f1e5; color: #2f7a3f; }
.steps { display: flex; list-style: none; padding: 0; margin: 0; }
.steps li { flex: 1; display: grid; justify-items: center; gap: 4px; font-size: 11px; color: var(--muted); position: relative; text-align: center; min-width: 0; }
.steps li::before { content: ''; position: absolute; top: 5px; inset-inline-start: -50%; width: 100%; height: 2px; background: #eadfcd; z-index: 0; }
.steps li:first-child::before { display: none; }
.steps .dot { width: 12px; height: 12px; border-radius: 50%; background: #eadfcd; z-index: 1; }
.steps li.done .dot, .steps li.cur .dot, .steps li.done::before, .steps li.cur::before { background: var(--red, var(--brand)); }
.steps li.cur { color: var(--red, var(--brand)); font-weight: 700; }
.code { display: grid; justify-items: center; gap: 2px; padding: 10px; border-radius: 12px; background: var(--red, var(--brand)); color: #fff6e3; text-align: center; }
.code b { font-size: 30px; letter-spacing: 4px; font-variant-numeric: tabular-nums; }
.code small, .code span { font-size: 12px; opacity: .9; }
.where { display: grid; gap: 3px; background: #fbf5ea; border-radius: 10px; padding: 8px 10px; font-size: 13px; }
.mark { font-family: ui-monospace, Menlo, monospace; font-weight: 700; color: var(--red, var(--brand)); letter-spacing: .5px; }
.acts { display: flex; flex-wrap: wrap; gap: 8px; }
.act { border: 1px solid var(--red, var(--brand)); color: var(--red, var(--brand)); background: #fff; border-radius: 999px; padding: 6px 14px; font-size: 13px; text-decoration: none; }
.act.primary { background: var(--red, var(--brand)); color: #fff; }
.move { display: grid; gap: 6px; border-top: 1px dashed #efe3d1; padding-top: 10px; }
.ln { display: grid; gap: 2px; text-align: start; border: 1px solid #e3d3bb; background: #fff; border-radius: 10px; padding: 8px 10px; font: inherit; cursor: pointer; color: var(--ink); }
.pc-pay { gap: 8px; }
.cps { display: grid; gap: 4px; }
.check.off { opacity: .55; }
.sum { border-top: 1px solid var(--line); padding-top: 8px; font-size: 15px; }
.sum b { color: var(--red, var(--brand)); font-size: 18px; }
.ways { display: flex; gap: 14px; flex-wrap: wrap; }
.box { display: flex; align-items: center; gap: 8px; padding: 4px 0; border-bottom: 1px dashed #efe3d1; }
.pl { display: grid; gap: 2px; }
.ex + .ex::before { content: '、'; }
.tag.warn { font-size: 11px; background: var(--gold-soft); color: #7a4a10; border-radius: 6px; padding: 0 6px; }
.track { list-style: none; margin: 0; padding: 0 0 0 14px; display: grid; gap: 8px; border-inline-start: 2px solid #eadfcd; }
.track li { display: grid; gap: 1px; font-size: 13px; position: relative; }
.track li::before { content: ''; position: absolute; inset-inline-start: -20px; top: 4px; width: 10px; height: 10px; border-radius: 50%; background: #eadfcd; }
.track li.first::before { background: var(--red, var(--brand)); }
.track li.first b { color: var(--red, var(--brand)); }
</style>
