<script setup lang="ts">
// The head office's coupons (连锁券, docs/CHAIN_DESIGN.md §10.2, Q19, mockup
// 11): coupons to claim, for some stores and brands. A customer claims one
// on the page of any store it is for and uses it at any of them; the coupon
// keeps the stores it was for when claimed. "Who pays" only splits the
// reports (LS4). Each row says, store by store, how many were claimed and used.
import { computed, onMounted, reactive, ref } from 'vue'
import { get, post, put } from '../../api'
import { money, t, toMajor, toMinor } from '../../i18n'
import { currentHQ, hqCan, session } from '../../session'
import { hqErr } from '../../hqMenu'
import { mark, markColor } from '../../hq'
import { couponTitle } from '../../coupons'
import { kindsOf, kindsValue } from '../../orderKind'
import type { HQCoupon, HQCoupons } from '../../hqCoupons'
import '../../hqCoupons'
import '../../hqPromos'
import type { CouponKind } from '../../types'

const hq = computed(() => currentHQ()!)
const base = computed(() => `/hq/${hq.value.merchant_id}`)
const may = computed(() => hqCan('hq.promos') && !session.user?.is_platform_admin)
const data = ref<HQCoupons | null>(null)
const error = ref('')
async function load() {
  error.value = ''
  try { data.value = await get<HQCoupons>(`${base.value}/coupons`) } catch (e) { error.value = hqErr(e) }
}
onMounted(load)

const storeName = (id: number) => data.value?.stores.find(s => s.id === id)?.name ?? ''
const groupName = (id: number) => data.value?.groups.find(g => g.id === id)?.name ?? ''
const brandOf = (id: number) => data.value?.brands.find(b => b.id === id)
function storesText(c: HQCoupon) {
  if (c.stores.all) return t('ls.hp.f_all')
  return [...c.stores.groups.map(groupName), ...c.stores.stores.map(storeName)].filter(Boolean).join('、')
}
const brandNames = (c: HQCoupon) => [...(c.main_brand ? [t('ls.hp.main_brand')] : []), ...(c.chain_brand_ids ?? []).map(id => brandOf(id)?.name ?? '')].filter(Boolean)
const statusTag = (s: string) => s === 'active' ? 'ok' : s === 'paused' ? 'warn' : 'bad'

async function setStatus(c: HQCoupon, status: string) {
  if (status === 'ended' && !confirm(t('ls.hc.end_confirm'))) return
  error.value = ''
  try { await post(`${base.value}/coupons/${c.id}/status`, { status }); await load() } catch (e) { error.value = hqErr(e) }
}

// the form: amounts in major units
interface Form { id: number; currency: string; name: string; kind: CouponKind; threshold: number | string; value: number | string
  days: number | string; quota: number | string; per: number | string; kinds: string
  all: boolean; groups: number[]; stores: number[]; main_brand: boolean; brands: number[]; hq_funded: boolean }
const blank = (): Form => ({ id: 0, currency: data.value?.currency ?? 'PHP', name: '', kind: 'store_threshold', threshold: 100, value: 15, days: 7,
  quota: 100, per: 1, kinds: 'goods', all: true, groups: [], stores: [], main_brand: true, brands: [], hq_funded: true })
const form = reactive<{ open: boolean; f: Form }>({ open: false, f: blank() })
const formErr = ref(''), busy = ref(false)
const currencies = computed(() => [...new Set((data.value?.stores ?? []).map(s => s.currency))])
const fcur = computed(() => form.f.currency || data.value?.currency || 'PHP')
function edit(c: HQCoupon | null) {
  formErr.value = ''
  form.f = c ? { id: c.id, currency: c.currency, name: c.name, kind: c.kind, threshold: toMajor(c.threshold), value: toMajor(c.value),
    days: c.valid_days, quota: c.total_quota ?? '', per: c.per_customer ?? 1, kinds: kindsValue(c.order_kinds), all: c.stores.all,
    groups: [...c.stores.groups], stores: [...c.stores.stores], main_brand: !!c.main_brand, brands: [...(c.chain_brand_ids ?? [])],
    hq_funded: !!c.hq_funded } : blank()
  form.open = true
}
function toggle(list: number[], id: number) { const i = list.indexOf(id); if (i >= 0) list.splice(i, 1); else list.push(id) }
const sample = computed(() => ({ kind: form.f.kind, value: toMinor(form.f.value), threshold: form.f.kind === 'store_free' ? 0 : toMinor(form.f.threshold) }))
async function save() {
  const f = form.f
  busy.value = true; formErr.value = ''
  const body = { currency: f.currency, name: f.name, kind: f.kind, value: toMinor(f.value), threshold: f.kind === 'store_free' ? 0 : toMinor(f.threshold),
    valid_days: Number(f.days), total_quota: f.quota === '' ? null : Number(f.quota), per_customer: Number(f.per) || 1,
    order_kinds: kindsOf(f.kind === 'store_delivery' ? 'goods' : f.kinds),
    // only the boxes shown: a store closed since or of another currency is
    // not sent back unseen (review 5b80f72 F06-2)
    stores: { all: f.all, groups: f.all ? [] : f.groups.filter(id => data.value?.groups.some(g => g.id === id)),
      stores: f.all ? [] : f.stores.filter(id => data.value?.stores.some(x => x.id === id && x.currency === fcur.value)) },
    main_brand: f.main_brand, chain_brand_ids: f.brands, hq_funded: f.hq_funded }
  try {
    if (f.id) await put(`${base.value}/coupons/${f.id}`, body)
    else await post(`${base.value}/coupons`, body)
    form.open = false
    await load()
  } catch (e) { formErr.value = hqErr(e, fcur.value) }
  busy.value = false
}
</script>

<template>
  <div class="ox warm">
  <div class="page ox-page" data-testid="hq-coupons">
    <div class="ox-head">
      <div><h1>{{ t('ls.hc.title') }}</h1><p class="ox-sub">{{ t('ls.hc.sub') }}</p></div>
    </div>
    <div v-if="error" class="banner bad">{{ error }}</div>

    <section class="ox-panel flush">
      <div class="ox-panel-h hc-h"><h2>{{ t('ls.hc.list') }} <small class="muted">{{ t('ls.hc.list_hint') }}</small></h2>
        <button v-if="may" class="btn primary small" data-testid="hq-coupon-new" :disabled="!data" @click="edit(null)">+ {{ t('ls.hc.new') }}</button></div>
      <div class="ox-scroll">
        <table class="data" data-testid="hq-coupon-list">
          <thead><tr><th>{{ t('ls.hc.c.coupon') }}</th><th>{{ t('ls.hp.c.stores') }}</th><th>{{ t('ls.hp.c.brands') }}</th><th>{{ t('ls.hp.c.funder') }}</th>
            <th>{{ t('ls.hc.c.days') }}</th><th class="num">{{ t('ls.hc.c.claimed') }}</th><th class="num">{{ t('ls.hc.c.used') }}</th><th>{{ t('ls.hp.c.status') }}</th><th></th></tr></thead>
          <tbody>
            <tr v-if="data && !data.coupons.length"><td colspan="9" class="ox-empty">{{ t('ls.hc.none') }}</td></tr>
            <tr v-for="c in data?.coupons ?? []" :key="c.id" :data-coupon="c.id">
              <td><b class="ox-strong">{{ couponTitle(c, c.currency) }}</b><div class="muted small">{{ c.name }}</div></td>
              <td class="small" data-testid="hq-coupon-stores">{{ storesText(c) }}
                <div v-if="c.by_store.length" class="hc-by">
                  <span v-for="x in c.by_store" :key="x.branch_id" class="hc-st" data-testid="hq-coupon-by-store" :title="t('ls.hc.spent', { m: money(x.spent, c.currency) })">
                    <span class="mk tiny" :style="{ background: markColor(x.branch_id) }">{{ mark(x.name) }}</span>
                    {{ t('ls.hc.by_store', { name: x.name, claimed: x.claimed, used: x.used }) }}</span></div></td>
              <td><span v-for="n in brandNames(c)" :key="n" class="ox-tag hc-brand">{{ n }}</span></td>
              <td><span class="ox-tag" :class="c.hq_funded ? 'hp-hq' : 'hp-store'" data-testid="hq-coupon-funder">{{ c.hq_funded ? t('ls.hp.f.hq') : t('ls.hp.f.store') }}</span></td>
              <td class="small nowrap">{{ t('cb.days_n', { n: c.valid_days }) }}</td>
              <td class="num" data-testid="hq-coupon-claimed">{{ c.stats.issued }}<span v-if="c.total_quota" class="muted"> / {{ c.total_quota }}</span></td>
              <td class="num">{{ c.stats.used }}<div v-if="c.stats.spent" class="muted small">{{ t('ls.hc.spent', { m: money(c.stats.spent, c.currency) }) }}</div></td>
              <td><span class="tag ox-pill" :class="statusTag(c.status)" data-testid="hq-coupon-status">{{ t('cb.st.' + c.status) }}</span></td>
              <td class="right nowrap"><span v-if="may && c.status !== 'ended'" class="ox-ops">
                <button v-if="c.status === 'active'" class="op" data-testid="hq-coupon-pause" @click="setStatus(c, 'paused')">{{ t('pause') }}</button>
                <button v-if="c.status === 'paused'" class="op red" data-testid="hq-coupon-resume" @click="setStatus(c, 'active')">{{ t('resume') }}</button>
                <button class="op red" data-testid="hq-coupon-edit" @click="edit(c)">{{ t('edit') }}</button>
                <button class="op bad" @click="setStatus(c, 'ended')">{{ t('end') }}</button></span></td>
            </tr>
          </tbody>
        </table>
      </div>
    </section>
    <p class="banner info small">ⓘ {{ t('ls.hp.funder_note') }}</p>

    <div v-if="form.open" class="ckdesk-mask" data-testid="hq-coupon-form" @click.self="form.open = false">
      <aside class="ckdesk hq-drawer hc-drawer">
        <div class="row between ckdesk-h"><b>{{ form.f.id ? t('edit') : t('ls.hc.new') }}</b><button class="btn link" :aria-label="t('close')" @click="form.open = false">×</button></div>
        <form class="stack hq-form" @submit.prevent="save">
          <label class="stack">{{ t('cb.name') }}<input v-model="form.f.name" maxlength="60" :placeholder="couponTitle(sample, fcur)" data-testid="hq-coupon-name" /></label>
          <div class="hc-two">
            <label class="stack">{{ t('ls.hc.f_kind') }}<select v-model="form.f.kind" data-testid="hq-coupon-kind">
              <option v-for="k in (['store_threshold', 'store_free', 'store_delivery'] as const)" :key="k" :value="k">{{ t('cr.k.' + k) }}</option></select></label>
            <label v-if="currencies.length > 1" class="stack">{{ t('ls.hp.f_currency') }}<select v-model="form.f.currency" :disabled="!!form.f.id" :title="t('ls.hp.f_cur_hint')">
              <option v-for="c in currencies" :key="c" :value="c">{{ c }}</option></select></label>
            <label v-if="form.f.kind !== 'store_free'" class="stack">{{ t('cr.threshold') }} ({{ fcur }})<input v-model="form.f.threshold" type="number" min="0" step="0.01" data-testid="hq-coupon-threshold" /></label>
            <label class="stack">{{ t('cr.value') }} ({{ fcur }})<input v-model="form.f.value" type="number" min="0" step="0.01" data-testid="hq-coupon-value" /></label>
            <label class="stack">{{ t('cb.days') }}<input v-model="form.f.days" type="number" min="1" max="365" data-testid="hq-coupon-days" /></label>
            <label class="stack">{{ t('ls.hc.f_quota') }}<input v-model="form.f.quota" type="number" min="1" placeholder="—" data-testid="hq-coupon-quota" /></label>
            <label class="stack">{{ t('ls.hc.f_per') }}<input v-model="form.f.per" type="number" min="1" /></label>
            <label v-if="form.f.kind !== 'store_delivery'" class="stack">{{ t('ok.kinds') }}<select v-model="form.f.kinds" data-testid="hq-coupon-kinds">
              <option v-for="k in ['goods', 'service', 'both']" :key="k" :value="k">{{ t('ok.k.' + k) }}</option></select></label>
          </div>
          <p class="muted small" style="margin:0">{{ t('ls.hc.f_quota_hint') }}</p>
          <div class="small muted">{{ t('cr.preview') }}：{{ couponTitle(sample, fcur) }}</div>

          <div class="stack hc-box" data-testid="hq-coupon-f-stores">
            <b class="small">{{ t('ls.hp.f_stores') }}</b>
            <label class="check"><input type="checkbox" v-model="form.f.all" data-testid="hq-coupon-all" />{{ t('ls.hp.f_all') }}</label>
            <template v-if="!form.f.all">
              <div v-if="data?.groups.length" class="row wrap" style="gap:4px 12px"><span class="muted small">{{ t('ls.hp.f_groups') }}</span>
                <label v-for="g in data.groups" :key="g.id" class="check"><input type="checkbox" :checked="form.f.groups.includes(g.id)" :data-group="g.id" @change="toggle(form.f.groups, g.id)" />{{ g.name }}</label></div>
              <div class="row wrap" style="gap:4px 12px"><span class="muted small">{{ t('ls.hp.f_some') }}</span>
                <label v-for="s in data?.stores.filter(x => x.currency === fcur) ?? []" :key="s.id" class="check"><input type="checkbox" :checked="form.f.stores.includes(s.id)" :data-store="s.id" @change="toggle(form.f.stores, s.id)" />{{ s.name }}</label></div>
            </template>
            <span class="muted small">{{ t('ls.hc.f_stores_hint') }}</span>
          </div>
          <div class="stack hc-box" data-testid="hq-coupon-f-brands">
            <b class="small">{{ t('ls.hp.f_brands') }}</b>
            <div class="row wrap" style="gap:4px 12px">
              <label class="check"><input type="checkbox" v-model="form.f.main_brand" data-testid="hq-coupon-main" />{{ t('ls.hp.main_brand') }}</label>
              <label v-for="b in data?.brands ?? []" :key="b.id" class="check"><input type="checkbox" :checked="form.f.brands.includes(b.id)" :data-brand="b.id" @change="toggle(form.f.brands, b.id)" />{{ b.name }}</label>
            </div>
            <span v-if="data?.brands.length" class="muted small">{{ t('ls.hp.f_brands_hint') }}</span>
          </div>
          <div class="stack hc-box">
            <b class="small">{{ t('ls.hp.f_funder') }}</b>
            <div class="row" style="gap:16px">
              <label class="check"><input type="radio" :value="true" v-model="form.f.hq_funded" data-testid="hq-coupon-funder-hq" />{{ t('ls.hp.f.hq') }}</label>
              <label class="check"><input type="radio" :value="false" v-model="form.f.hq_funded" data-testid="hq-coupon-funder-store" />{{ t('ls.hp.f.store') }}</label>
            </div>
            <span v-if="form.f.id" class="muted small">{{ t('ls.hc.f_funder_hint') }}</span>
          </div>
          <div v-if="formErr" class="banner bad">{{ formErr }}</div>
          <div class="row between"><button type="button" class="btn" @click="form.open = false">{{ t('cancel') }}</button>
            <button class="btn primary" :disabled="busy" data-testid="hq-coupon-save">{{ t('save') }}</button></div>
        </form>
      </aside>
    </div>
  </div>
  </div>
</template>

<style scoped>
.hc-h { display: flex; align-items: center; justify-content: space-between; gap: 10px; padding: 14px 16px 6px; margin: 0; flex-wrap: wrap; }
.hc-h h2 small { font-weight: 400; font-size: 12.5px; margin-inline-start: 6px; }
@media (max-width: 640px) { .hc-h h2 { display: block; } .hc-h h2 small { display: block; margin: 2px 0 0; } }
.hc-by { display: grid; gap: 2px; margin-top: 4px; }
.hc-st { display: flex; align-items: center; gap: 4px; color: var(--muted, #7b6657); font-size: 12px; white-space: nowrap; }
.mk.tiny { display: inline-grid; place-items: center; width: 18px; height: 18px; font-size: 10px; border-radius: 5px; color: #fff; font-weight: 800; flex: none; }
.hc-brand { margin: 0 4px 2px 0; }
.hp-hq { background: #fbf0d6; color: #8a5a00; border-color: #ecd49a; }
.hp-store { background: #e8f0fb; color: #2556a8; border-color: #c7d8f1; }
.hc-drawer { width: min(560px, 100vw); }
.hc-two { display: grid; grid-template-columns: 1fr 1fr; gap: 8px 12px; }
.hc-box { gap: 6px; padding: 10px 12px; border: 1px solid var(--line, #eadfce); border-radius: 10px; }
.hc-box .check { display: flex; gap: 6px; align-items: center; }
</style>
