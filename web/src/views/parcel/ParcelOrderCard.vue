<script setup lang="ts">
// A parcel order as its customer sees it (docs/PARCEL_DESIGN.md §4.6–§4.9):
// where it is (待打包 → 待付款 → 待出库 → 运输中 → 已到 → 已签收), the quote
// to pay with coupons, the store balance and a transfer or 到付, moving it
// to another line, a new quote when it expired, withdrawing it before it is
// paid, the boxes, the track, and the pickup code at the pickup point; a
// parcel going back to its seller (§4.9); asking for a claim and how it was
// decided (§5.7).
import { computed, ref, watch } from 'vue'
import { ApiError, get, newKey, post, upload } from '../../api'
import { money, t, whenText } from '../../i18n'
import { stamp } from '../../orders'
import { oldAddrText } from '../../orderEdit'
import { couponTitle } from '../../coupons'
import { shrink } from '../../photo'
import type { CouponChoice, Order } from '../../types'
import { days, extraName, kg, lineName, myPhoto, nodeText, perText, sides, trackOf, trackStatusText, type ParcelCheckout, type ParcelLine, type ParcelStoreInfo } from '../../parcel'

const props = defineProps<{ order: Order; token: string; chat: boolean }>()
const emit = defineEmits<{ changed: [o: Order] }>()
const o = computed(() => props.order)
const p = computed(() => o.value.parcel!)
const st = computed(() => o.value.display_status)
const tz = computed(() => o.value.timezone)
const cur = computed(() => o.value.currency)
const closed = computed(() => st.value === 'cancelled' || st.value === 'rejected')
const done = computed(() => st.value === 'parcel_done' || st.value === 'parcel_returned' || st.value === 'parcel_lost')
const isReturn = computed(() => p.value.kind === 'return')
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
  if (s === 'parcel_lost') return t('jy.cl.lost_refund')
  if (closed.value) return t('jy.c.o.h.cancelled') + (o.value.close_reason && !['customer_cancelled', 'cancelled'].includes(o.value.close_reason) ? ` · ${o.value.close_reason}` : '')
  if (isReturn.value) {
    if (s === 'parcel_returned') return t('jy.as.o.sent', { courier: p.value.return_courier, tracking: p.value.return_tracking })
    if (s === 'parcel_ready') return t('jy.as.o.waiting')
    if (s === 'parcel_quoted') return t('jy.as.o.pay_first') + ' ' + t('jy.c.o.h.quoted', { until: p.value.quote_until ? stamp(p.value.quote_until, tz.value) : '' })
  }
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
// the store's lines, read once; the one it is on now left out as it is now,
// so after a move the line it came from is offered back (review 5b80f72 F08-11)
const allLines = ref<ParcelLine[] | null>(null), moving = ref(false)
const lines = computed(() => allLines.value?.filter(l => l.id !== p.value.line_id) ?? null)
const canMove = computed(() => st.value === 'parcel_quoted' && !p.value.pay_claim && !isReturn.value)
async function openMove() {
  moving.value = !moving.value
  if (!moving.value || allLines.value || !o.value.store) return
  try { allLines.value = (await get<ParcelStoreInfo>(`/stores/${o.value.store.slug}/parcel`)).lines }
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
// the preview asked for last: coupons tapped one after another, an answer for
// the choice before does not put that choice back (review 5b80f72 F08-9)
let previews = 0
async function preview() {
  const n = ++previews
  if (!canPay.value) { co.value = null; return }
  try {
    const c = await post<ParcelCheckout>(`/customer/orders/${props.token}/parcel/pay-preview`, { coupon_ids: picked.value })
    if (n !== previews) return
    co.value = c
    picked.value = c.applied.map(a => a.id)
    if (!pay.value.channel && c.channels.length) pay.value.channel = c.channels[0].id
  } catch (e) { if (n === previews) error.value = errText(e) }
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

// ---- a claim (§5.7): lost on the way; broken or short after it came ----
const claim = computed(() => p.value.claim)
const asking = ref(false)
const claimKinds = computed(() => st.value === 'parcel_done' ? ['damaged', 'missing'] : ['lost'])
const cf = ref({ kind: '', parcel_ids: [] as number[], note: '', asked: '', photos: [] as File[] })
function startClaim() {
  asking.value = !asking.value
  cf.value = { kind: claimKinds.value[0], parcel_ids: [], note: '', asked: '', photos: [] }
}
function toggleParcel(id: number) { const l = cf.value.parcel_ids, i = l.indexOf(id); i < 0 ? l.push(id) : l.splice(i, 1) }
// the claim in, the form closes and the order shows it, whatever becomes of
// the photos: one that did not go up is said apart, and can be added on
// the claim (review 5b80f72 F08-6)
async function sendClaim() {
  const x = cf.value
  busy.value = true; error.value = ''
  let r: Order
  try {
    r = await post<Order>(`/customer/orders/${props.token}/parcel/claims`, {
      kind: x.kind, parcel_ids: x.kind === 'lost' ? [] : x.parcel_ids, note: x.note.trim(), asked: Math.round(Number(x.asked || 0) * 100),
    })
  } catch (e) { error.value = errText(e); busy.value = false; return }
  asking.value = false
  emit('changed', r)
  const id = r.parcel?.claim?.id
  if (id && x.photos.length) {
    let failed = 0
    for (const f of x.photos) {
      try { await upload(`/customer/orders/${props.token}/parcel/claims/${id}/photos`, await shrink(f)) } catch { failed++ }
    }
    try { emit('changed', await get<Order>(`/customer/orders/${props.token}`)) } catch { /* the claim stands */ }
    if (failed) error.value = t('jy.cl.photos_failed', { n: failed })
  }
  busy.value = false
}
// a photo added to an open claim afterwards
async function addClaimPhoto(e: Event) {
  const f = (e.target as HTMLInputElement).files?.[0]
  ;(e.target as HTMLInputElement).value = ''
  const c = claim.value
  if (!f || !c) return
  busy.value = true; error.value = ''
  try {
    await upload(`/customer/orders/${props.token}/parcel/claims/${c.id}/photos`, await shrink(f))
    emit('changed', await get<Order>(`/customer/orders/${props.token}`))
  } catch (x) { error.value = errText(x) } finally { busy.value = false }
}
async function withdrawClaim() {
  if (claim.value && confirm(t('jy.cl.withdraw_ask'))) await act(`claims/${claim.value.id}/withdraw`)
}
function calcText(): string {
  const c = claim.value
  if (!c) return ''
  const k = c.suggest_calc, m = (v: number) => money(v, cur.value)
  if (k.insured) return t('jy.cl.calc_insured', { cny: k.declared_cny / 100, declared: m(k.declared) })
  return t(k.declared > 0 ? 'jy.cl.calc_times' : 'jy.cl.calc_times_nocap', { freight: m(k.freight), times: k.times, declared: m(k.declared) })
}
const parcelNo = (id: number) => p.value.parcels.find(x => x.id === id)?.tracking ?? String(id)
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
      <ol v-if="!closed && !done && !isReturn" class="steps">
        <li v-for="(s, i) in STEPS" :key="s" :class="{ done: i < stepAt, cur: i === stepAt }"><span class="dot"></span><span class="lbl">{{ t('jy.ss.' + s) }}</span></li>
      </ol>
      <div v-if="st === 'parcel_at_point' && p.pickup_code" class="code" data-testid="parcel-code">
        <small>{{ t('jy.pickup_code') }}</small><b>{{ p.pickup_code }}</b><span>{{ t('jy.c.o.code_tip') }}</span>
      </div>
      <div v-if="isReturn" class="where" data-testid="parcel-return-to">
        <div class="row between"><span class="mark">{{ p.mark }}</span><span class="small">{{ t('jy.as.o.title') }}</span></div>
        <template v-if="p.return_to"><span><b>{{ t('jy.as.o.to') }}</b> · {{ p.return_to.name }} · {{ p.return_to.phone }}</span>
          <span class="small muted">{{ p.return_to.address }}</span></template>
      </div>
      <div v-else class="where">
        <div class="row between"><span class="mark">{{ p.mark }}</span><span v-if="p.line" class="small">{{ lineName(p.line) }} · {{ days(p.line) }}</span></div>
        <template v-if="o.service_type === 'pickup' && p.point">
          <span><b>{{ t('jy.how.pickup') }}</b> · {{ p.point.name }}</span>
          <span class="small muted">{{ p.point.address }}<template v-if="p.point.hours"> · {{ p.point.hours }}</template></span>
          <span v-if="st === 'parcel_at_point' && p.point.keep_days" class="small muted">{{ t('jy.c.o.keep', { n: p.point.keep_days }) }}</span>
        </template>
        <template v-else>
          <span><b>{{ t('jy.c.o.to') }}</b> · {{ o.address_line }}<template v-if="o.address_unit"> · {{ o.address_unit }}</template></span>
          <span v-if="o.old_address" class="small muted" data-testid="parcel-old-address">{{ t('od.old_address', { s: oldAddrText(o) }) }}</span>
        </template>
        <span v-if="p.last_mile" class="small">{{ p.last_mile }}<a v-if="p.last_mile_url" :href="p.last_mile_url" target="_blank" rel="noopener" data-testid="parcel-follow"> {{ t('jy.c.o.follow') }} ›</a>
          <template v-if="p.track_status && p.track_status !== 'rejected'"> · <b>{{ trackStatusText(p.track_status) }}</b></template></span>
        <ul v-if="p.track_events?.length" class="csteps" data-testid="parcel-courier-steps">
          <li v-for="(e, i) in p.track_events.slice(0, 6)" :key="i"><span class="muted">{{ whenText(e.at) }}</span> {{ e.text }}<template v-if="e.place"> · {{ e.place }}</template></li>
        </ul>
      </div>
      <div v-if="error" class="banner bad">{{ error }}</div>
      <div class="acts" data-testid="parcel-actions">
        <button v-if="st === 'parcel_expired'" class="btn act primary" :disabled="busy" data-testid="parcel-requote" @click="requote">{{ t('jy.o.requote') }}</button>
        <button v-if="canMove" class="btn act" :disabled="busy" data-testid="parcel-move" @click="openMove">{{ t('jy.o.change_line') }}</button>
        <button v-if="(st === 'parcel_requested' || st === 'parcel_quoted' || st === 'parcel_expired') && !p.pay_claim" class="btn act" :disabled="busy" data-testid="parcel-withdraw" @click="withdraw">{{ t('jy.c.o.withdraw') }}</button>
        <button v-if="p.claim_open" class="btn act" :disabled="busy" data-testid="parcel-claim" @click="startClaim">{{ t('jy.cl.ask') }}</button>
        <router-link v-if="chat && o.store" class="btn act" :to="`/chat/${o.store.slug}`">{{ t('ch.contact_store') }}</router-link>
        <router-link v-if="o.store" class="btn act" :to="`/me/parcels/${o.store.slug}`" data-testid="parcel-store-link">{{ t('jy.c.mine') }}</router-link>
      </div>
      <div v-if="moving" class="move" data-testid="parcel-lines">
        <div v-if="lines && !lines.length" class="muted small">{{ t('jy.c.no_lines') }}</div>
        <button v-for="l in lines ?? []" :key="l.id" class="ln" :disabled="busy" :data-line="l.id" @click="moveTo(l)">
          <b>{{ lineName(l) }}</b><span class="small muted">{{ t('jy.m.' + l.mode) }} · {{ days(l) }}</span></button>
      </div>
    </section>

    <!-- asking for a claim -->
    <section v-if="asking" class="od-card cl" data-testid="parcel-claim-form">
      <h2>{{ t('jy.cl.ask') }}</h2>
      <p class="small muted">{{ t(claimKinds[0] === 'lost' ? 'jy.cl.ask_lost' : 'jy.cl.ask_done') }}</p>
      <div class="ways"><label v-for="k in claimKinds" :key="k" class="check"><input v-model="cf.kind" type="radio" :value="k" :data-kind="k" />{{ t('jy.cl.k.' + k) }}</label></div>
      <template v-if="cf.kind !== 'lost' && p.parcels.length > 1">
        <small class="muted">{{ t('jy.cl.parcels') }}</small>
        <label v-for="x in p.parcels" :key="x.id" class="check small"><input type="checkbox" :checked="cf.parcel_ids.includes(x.id)" @change="toggleParcel(x.id)" />{{ x.tracking }}<template v-if="x.goods"> · {{ x.goods }}</template></label>
      </template>
      <label class="field"><span>{{ t('jy.cl.note') }}</span><textarea v-model="cf.note" maxlength="500" rows="3" data-testid="claim-note"></textarea></label>
      <label class="field"><span>{{ t('jy.cl.asked') }}</span><input v-model="cf.asked" type="number" min="0" step="0.01" data-testid="claim-asked" /></label>
      <label v-if="cf.kind !== 'lost'" class="field"><span>{{ t('jy.cl.photos') }}</span>
        <input type="file" accept="image/*" multiple @change="cf.photos = Array.from(($event.target as HTMLInputElement).files ?? []).slice(0, 6)" /></label>
      <button class="btn primary block" :disabled="busy || !cf.kind" data-testid="claim-submit" @click="sendClaim">{{ t('jy.cl.submit') }}</button>
    </section>

    <!-- the claim -->
    <section v-if="claim" class="od-card cl" data-testid="parcel-claim-card" :data-status="claim.status">
      <div class="row between"><h2>{{ t('jy.cl.title') }} · {{ t('jy.cl.k.' + claim.kind) }}</h2><span class="paid" :class="claim.status === 'paid' ? 'ok' : 'warn'">{{ t('jy.cl.s.' + claim.status) }}</span></div>
      <div v-if="claim.parcel_ids.length" class="small muted">{{ claim.parcel_ids.map(parcelNo).join('、') }}</div>
      <div v-if="claim.note" class="small">{{ claim.note }}</div>
      <div v-if="claim.asked" class="small muted">{{ t('jy.cl.asked_was', { amount: money(claim.asked, cur) }) }}</div>
      <template v-if="claim.status === 'open'">
        <div class="small"><b>{{ t('jy.cl.suggested', { amount: money(claim.suggested, cur) }) }}</b></div>
        <div class="small muted">{{ calcText() }}</div>
      </template>
      <div v-if="claim.status === 'paid'" class="small" data-testid="parcel-claim-paid">
        {{ claim.method === 'balance' ? t('jy.cl.paid_balance', { amount: money(claim.amount, cur) }) : t('jy.cl.paid_offline', { amount: money(claim.amount, cur), way: t('jy.cl.way.' + (claim.offline_way || 'other')) }) }}
        <template v-if="claim.revoked"> · {{ t('jy.cl.revoked', { amount: money(claim.revoked, cur) }) }}</template></div>
      <div v-if="claim.reason && claim.status !== 'open'" class="small muted">{{ t('jy.cl.reason', { text: claim.reason }) }}</div>
      <div v-if="claim.photos.length" class="phs"><a v-for="ph in claim.photos" :key="ph.id" :href="myPhoto(ph.id, true)" target="_blank" rel="noopener"><img :src="myPhoto(ph.id)" alt="" loading="lazy" /></a></div>
      <label v-if="claim.status === 'open' && claim.kind !== 'lost' && claim.photos.length < 6" class="btn act" data-testid="parcel-claim-photo">{{ t('jy.cl.add_photo') }}
        <input type="file" accept="image/*" hidden :disabled="busy" @change="addClaimPhoto" /></label>
      <button v-if="claim.status === 'open'" class="btn act" :disabled="busy" data-testid="parcel-claim-withdraw" @click="withdrawClaim">{{ t('jy.cl.withdraw') }}</button>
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
.csteps { margin: 2px 0 0; padding-inline-start: 16px; display: grid; gap: 2px; font-size: 12px; }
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
.cl { display: grid; gap: 8px; }
.cl h2 { margin: 0; }
.cl .act { justify-self: start; }
.phs { display: flex; gap: 6px; flex-wrap: wrap; }
.phs img { width: 64px; height: 64px; object-fit: cover; border-radius: 8px; }
</style>
