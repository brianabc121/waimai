<script setup lang="ts">
// Coupons customers claim on the store's page (docs/COUPON_DESIGN.md §3.5):
// the store makes a batch, sets how many and how many per person, and can
// pause or end it. Coupons already claimed stay usable until they expire.
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { get, post, put } from '../api'
import { couponTitle } from '../coupons'
import { money, t, toMajor, toMinor } from '../i18n'
import LangsButton from './LangsButton.vue'
import { can, sellsGoods, sellsParcel, sellsServices, session } from '../session'
import { kindsOf, kindsValue } from '../orderKind'
import type { CardRef } from '../cards'
import SendTo from './chat/SendTo.vue'
import type { CouponBatch, CouponKind } from '../types'
import type { HQStoreCoupon } from '../hqCoupons'
import '../hqCoupons'
import '../hqPromos'

const props = defineProps<{ currency: string; brand?: number }>()
const bid = session.branchId!
const list = ref<CouponBatch[]>([])
// the head office's coupons for this store, read only (docs/CHAIN_DESIGN.md §10.2)
const hq = ref<HQStoreCoupon[]>([])
const error = ref(''), busy = ref(false), editing = ref(false)
const blank = () => ({ id: 0, name: '', kind: 'store_threshold' as CouponKind, value: 15 as number | string, threshold: 100 as number | string,
  valid_days: 7 as number | string, total_quota: 100 as number | string, per_customer: 1 as number | string, kinds: kindChoices.value[0] })
// the orders a batch can be for, by what the store sells; a parcel store's
// coupons are for its parcel orders (docs/PARCEL_DESIGN.md JY10)
const kindChoices = computed(() => {
  const goods = sellsGoods() || (!sellsServices() && !sellsParcel()), svc = sellsServices()
  return [...(goods ? ['goods'] : []), ...(svc ? ['service'] : []), ...(goods && svc ? ['both'] : []), ...(sellsParcel() ? ['parcel'] : [])]
})
// a coupon off the delivery fee: goods orders, or a parcel order's fee for bringing the boxes
const kindsShown = computed(() => f.kind === 'store_delivery' ? kindChoices.value.filter(k => k === 'goods' || k === 'parcel') : kindChoices.value)
const f = reactive(blank())
// "发给顾客" (docs/CARD_MESSAGE_DESIGN.md §7.1): a coupon still to be claimed goes out as a card.
const sendRefs = ref<CardRef[] | null>(null)

async function load() {
  try {
    const r = await get<{ batches: CouponBatch[]; hq?: HQStoreCoupon[] }>(`/merchant/branches/${bid}/coupons/batches`)
    // one brand's batches (docs/MULTI_BRAND_DESIGN.md §10)
    list.value = props.brand ? r.batches.filter(b => !b.brand_id || b.brand_id === props.brand) : r.batches
    hq.value = r.hq ?? []
  } catch (e) { error.value = (e as Error).message }
}
watch(() => props.brand, load)
onMounted(load)
function edit(b: CouponBatch | null) {
  Object.assign(f, b ? { id: b.id, name: b.name, kind: b.kind, value: toMajor(b.value), threshold: toMajor(b.threshold), valid_days: b.valid_days,
    total_quota: b.total_quota ?? '', per_customer: b.per_customer ?? 1, kinds: kindsValue(b.order_kinds) } : blank())
  editing.value = true
}
async function run(fn: () => Promise<unknown>) {
  error.value = ''; busy.value = true
  try { await fn(); await load(); return true } catch (e) { error.value = (e as Error).message; return false } finally { busy.value = false }
}
async function save() {
  const body = { name: f.name, kind: f.kind, value: toMinor(f.value), threshold: f.kind === 'store_free' ? 0 : toMinor(f.threshold),
    valid_days: Number(f.valid_days), total_quota: f.total_quota === '' ? null : Number(f.total_quota), per_customer: Number(f.per_customer) || 1,
    brand_id: props.brand ?? 0, order_kinds: kindsOf(kindsShown.value.includes(f.kinds) ? f.kinds : kindsShown.value[0] ?? 'goods') }
  const url = `/merchant/branches/${bid}/coupons/batches`
  if (await run(() => f.id ? put(`${url}/${f.id}`, body) : post(url, body))) editing.value = false
}
function status(b: CouponBatch, to: string) {
  if (to === 'ended' && !confirm(t('cb.end_confirm'))) return
  void run(() => post(`/merchant/branches/${bid}/coupons/batches/${b.id}/status`, { status: to }))
}
const sample = computed(() => ({ kind: f.kind, value: toMinor(f.value), threshold: f.kind === 'store_free' ? 0 : toMinor(f.threshold) }))
</script>

<template>
  <div class="card stack" data-testid="claim-batches">
    <div class="row between" style="align-items:flex-start">
      <div><h2 style="margin:0">{{ t('cb.title') }}</h2><div class="muted small">{{ t('cb.hint') }}</div></div>
      <button class="btn primary" data-testid="claim-new" @click="edit(null)">{{ t('cb.new') }}</button>
    </div>
    <div v-if="error" class="banner bad">{{ error }}</div>
    <form v-if="editing" class="cb-form" data-testid="claim-form" @submit.prevent="save">
      <label class="field"><span>{{ t('cb.name') }}</span><input v-model="f.name" maxlength="60" :placeholder="couponTitle(sample, props.currency)" data-testid="claim-name" /></label>
      <label class="field"><span>{{ t('cr.kind') }}</span>
        <select v-model="f.kind" data-testid="claim-kind"><option v-for="k in (['store_threshold', 'store_free', 'store_delivery'] as const)" :key="k" :value="k">{{ t('cr.k.' + k) }}</option></select></label>
      <label v-if="f.kind !== 'store_free'" class="field"><span>{{ t('cr.threshold') }}</span><input v-model="f.threshold" type="number" min="0" step="0.01" data-testid="claim-threshold" /></label>
      <label class="field"><span>{{ t('cr.value') }}</span><input v-model="f.value" type="number" min="0" step="0.01" data-testid="claim-value" /></label>
      <label class="field"><span>{{ t('cb.days') }}</span><input v-model="f.valid_days" type="number" min="1" max="365" data-testid="claim-days" /></label>
      <label class="field"><span>{{ t('cb.quota') }}</span><input v-model="f.total_quota" type="number" min="1" placeholder="—" data-testid="claim-quota" /></label>
      <label class="field"><span>{{ t('cb.per') }}</span><input v-model="f.per_customer" type="number" min="1" /></label>
      <!-- which orders it is for (docs/ORDER_KIND_DESIGN.md K3): only a store that sells services asks -->
      <label v-if="kindsShown.length > 1" class="field"><span>{{ t('ok.kinds') }}</span>
        <select v-model="f.kinds" data-testid="claim-kinds"><option v-for="k in kindsShown" :key="k" :value="k">{{ t('ok.k.' + k) }}</option></select></label>
      <div class="small muted full">{{ t('cr.preview') }}：{{ couponTitle(sample, props.currency) }}</div>
      <div class="row full" style="gap:8px"><button class="btn primary" :disabled="busy" data-testid="claim-save">{{ t('save') }}</button>
        <LangsButton v-if="f.name" :base="`/merchant/branches/${bid}`" :scope="f.id ? `coupon_batch/${f.id}` : null" :name="f.name" />
        <button type="button" class="btn" @click="editing = false">{{ t('cancel') }}</button></div>
    </form>
    <div v-if="!list.length && !editing" class="muted small">{{ t('cb.none') }}</div>
    <div v-for="b in list" :key="b.id" class="cb-row" :class="b.status" data-testid="claim-row">
      <div class="grow"><b>{{ b.name || couponTitle(b, b.currency) }}</b><span v-if="b.source === 'group'" class="tag cb-group" data-testid="claim-group-tag">{{ t('cb.group') }}</span><span v-else-if="b.source === 'follow'" class="tag cb-group" data-testid="claim-follow-tag">{{ t('cb.fg.name') }}</span>
        <div class="small muted">{{ couponTitle(b, b.currency) }} · {{ t('cb.days_n', { n: b.valid_days }) }} ·
          <template v-if="kindChoices.length > 1">{{ t('ok.k.' + kindsValue(b.order_kinds)) }} ·</template>
          {{ b.total_quota ? t('cb.left', { n: b.total_quota - b.issued_count, of: b.total_quota }) : t('cb.no_quota') }}</div>
        <div class="small">{{ t('cb.stats', { issued: b.stats.issued, used: b.stats.used, spent: money(b.stats.spent, b.currency) }) }}</div></div>
      <span class="tag" :class="{ ok: b.status === 'active' }">{{ t('cb.st.' + b.status) }}</span>
      <div v-if="b.status !== 'ended'" class="acts">
        <!-- a group coupon is set and sent in the groups (docs/CUSTOMER_GROUP_DESIGN.md §10.2), the gift to new followers with the
          followers (docs/FOLLOW_DESIGN.md GS77): here they are only paused or ended -->
        <button v-if="b.source === 'claim'" class="btn small" @click="edit(b)">{{ t('edit') }}</button>
        <button v-if="b.source === 'claim' && b.status === 'active' && can('chat.reply') && (!b.total_quota || b.issued_count < b.total_quota)" class="btn small" data-testid="claim-send" @click="sendRefs = [{ k: 'coupon', id: b.id }]">{{ t('sd.send_to') }}</button>
        <button v-if="b.status === 'active'" class="btn small" data-testid="claim-pause" @click="status(b, 'paused')">{{ t('cb.pause') }}</button>
        <button v-else class="btn small" @click="status(b, 'active')">{{ t('cb.resume') }}</button>
        <button class="btn small danger" @click="status(b, 'ended')">{{ t('cb.end') }}</button>
      </div>
    </div>
    <template v-if="hq.length">
      <div class="cb-hq-h" data-testid="claim-hq"><b>{{ t('ls.hc.store_title') }}</b> <span class="muted small">{{ t('ls.hc.store_hint') }}</span></div>
      <div v-for="b in hq" :key="'hq' + b.id" class="cb-row" :class="b.status" data-testid="claim-hq-row">
        <div class="grow"><b>{{ b.name || couponTitle(b, b.currency) }}</b><span class="tag cb-hq" data-testid="claim-hq-tag">{{ t('ls.hp.store_tag') }}</span>
          <span class="tag" :class="b.hq_funded ? 'cb-hqpay' : 'cb-storepay'">{{ b.hq_funded ? t('ls.hp.f.hq') : t('ls.hp.f.store') }}</span>
          <div class="small muted">{{ couponTitle(b, b.currency) }} · {{ t('cb.days_n', { n: b.valid_days }) }} ·
            {{ b.total_quota ? t('cb.left', { n: b.total_quota - b.issued_count, of: b.total_quota }) : t('cb.no_quota') }}</div>
          <div class="small">{{ t('ls.hc.here', { claimed: b.here.claimed, used: b.here.used, spent: money(b.here.spent, b.currency) }) }}</div></div>
        <span class="tag" :class="{ ok: b.status === 'active' }">{{ t('cb.st.' + b.status) }}</span>
      </div>
    </template>
    <SendTo v-if="sendRefs" :bid="bid" :refs="sendRefs" @close="sendRefs = null" />
  </div>
</template>

<style scoped>
.cb-form { display: grid; grid-template-columns: repeat(auto-fit, minmax(180px, 1fr)); gap: 0 12px; border-top: 1px solid var(--line); padding-top: 12px; }
.cb-form .full { grid-column: 1 / -1; margin-bottom: 8px; }
.cb-row { display: flex; align-items: center; gap: 10px; flex-wrap: wrap; border-top: 1px solid var(--line); padding-top: 10px; }
.cb-row.ended { opacity: .6; } .cb-group { margin-inline-start: 6px; background: #fbe7b3; color: #8a3b12; } .cb-row .grow { flex: 1 1 220px; min-width: 0; }
.acts { display: flex; gap: 6px; }
.cb-hq-h { border-top: 1px solid var(--line); padding-top: 12px; margin-top: 4px; }
.cb-hq { margin-inline-start: 6px; background: #fbe7b3; color: #8a3b12; }
.cb-hqpay { margin-inline-start: 4px; background: #fbf0d6; color: #8a5a00; } .cb-storepay { margin-inline-start: 4px; background: #e8f0fb; color: #2556a8; }
</style>
