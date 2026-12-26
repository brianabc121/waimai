<script setup lang="ts">
// The head office's promotions (docs/CHAIN_DESIGN.md §10.1, Q18, mockup 11):
// written once, for some stores and brands; each store it is for gets a copy
// that is chosen from with the store's own promotions, one on the whole
// order (LS2). "Who pays" only splits the reports (LS4). On the right, whether
// the stores may run their own; below, the stores' own, read only.
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { get, post, put } from '../../api'
import { money, promoLabel, t, toMajor, toMinor } from '../../i18n'
import { currentHQ, hqCan, session } from '../../session'
import { hqErr } from '../../hqMenu'
import { mark, markColor } from '../../hq'
import type { HQPromos, HQPromotion } from '../../hqPromos'
import '../../hqPromos'
import '../../checkout'
import '../../orderKind'
import '../../gifts'
import '../langsStrings'
import type { Promotion } from '../../types'

const hq = computed(() => currentHQ()!)
const base = computed(() => `/hq/${hq.value.merchant_id}`)
const may = computed(() => hqCan('hq.promos') && !session.user?.is_platform_admin)
const data = ref<HQPromos | null>(null)
const error = ref(''), notice = ref('')
async function load() {
  error.value = ''
  try { data.value = await get<HQPromos>(`${base.value}/promotions`) } catch (e) { error.value = hqErr(e) }
}
onMounted(load)

const isDish = (k: string) => k === 'dish_percent' || k === 'dish_second'
const isLimit = (k: string) => k === 'dish_limit_order' || k === 'dish_limit_day'
const isGift = (k: string) => k === 'dish_gift'
const isCount = (k: string) => isLimit(k) || isGift(k)
const isItemKind = (k: string) => isDish(k) || isLimit(k) || isGift(k)
const pctKind = (k: string) => k === 'percent_off' || isDish(k)
const goodName = (id?: number | null) => data.value?.goods.find(g => g.id === id)?.name ?? '—'
const rule = (p: Promotion | HQPromotion, cur: string) => isGift(p.kind) ? t('gf.rule', { name: goodName(p.gift_item_id), n: p.value }) : promoLabel(p, cur)
const goodsText = (p: HQPromotion) => (p.item_ids ?? []).map(goodName).join('、')
const storeName = (id: number) => data.value?.stores.find(s => s.id === id)?.name ?? ''
const groupName = (id: number) => data.value?.groups.find(g => g.id === id)?.name ?? ''
const brandOf = (id: number) => data.value?.brands.find(b => b.id === id)
// the stores it is for, as the head office wrote it, and how many have it now
function storesText(p: HQPromotion) {
  const live = p.copies.filter(c => c.status !== 'ended').length
  if (p.stores.all) return t('ls.hp.stores_all', { n: live })
  const names = [...p.stores.groups.map(groupName), ...p.stores.stores.map(storeName)].filter(Boolean)
  return t('ls.hp.stores_n', { names: names.join('、'), n: live })
}
const brandNames = (p: HQPromotion) => [...(p.main_brand ? [t('ls.hp.main_brand')] : []), ...p.chain_brand_ids.map(id => brandOf(id)?.name ?? '')].filter(Boolean)
const pad = (n: number) => String(n).padStart(2, '0')
const day = (iso: string) => { const d = new Date(iso); return `${pad(d.getMonth() + 1)}-${pad(d.getDate())}` }
function when(p: Promotion | HQPromotion) {
  const parts: string[] = []
  if (p.starts_at || p.ends_at) parts.push(`${p.starts_at ? day(p.starts_at) : '…'} – ${p.ends_at ? day(p.ends_at) : '…'}`)
  if (p.daily_start !== p.daily_end) parts.push(`${p.daily_start}–${p.daily_end}`)
  return parts.join(' · ') || t('always')
}
const statusTag = (p: { status: string; live_now: boolean }) => p.status === 'active' ? (p.live_now ? 'ok' : 'warn') : p.status === 'paused' ? 'warn' : p.status === 'ended' ? 'bad' : ''
const statusText = (p: { status: string; live_now: boolean }) => p.status === 'active' && !p.live_now ? t('promo.not_live') : t('promo.' + p.status)
const scopeText = (s?: string) => s === 'dine_in' ? t('ck.tab_dine') : s === 'service' ? t('ok.tab_service') : t('ck.tab_delivery')
const ownCount = computed(() => data.value?.own.length ?? 0)

async function setStatus(p: HQPromotion, status: string) {
  if (status === 'ended' && !confirm(t('promo_end_confirm'))) return
  error.value = ''
  try { await post(`${base.value}/promotions/${p.id}/status`, { status }); await load() } catch (e) { error.value = hqErr(e) }
}
async function setLocal(box: HTMLInputElement) {
  const on = box.checked
  error.value = notice.value = ''
  try {
    const r = await put<{ paused: number }>(`${base.value}/promotion-settings`, { local_promos: on })
    notice.value = on ? t('ls.hp.local_on_ok') : t('ls.hp.local_off_ok', { n: r.paused })
    await load()
  } catch (e) {
    // not saved: the switch goes back to what it is (review 5b80f72 F06-9)
    box.checked = !on
    error.value = hqErr(e)
  }
}

// the form: amounts in major units, percentages as "10" for 10% off
interface Form { id: number; scope: 'delivery' | 'dine_in' | 'service'; currency: string; name: string; name_en: string; kind: Promotion['kind']
  threshold: number; value: number; cap: number | ''; applies_delivery: boolean; applies_pickup: boolean; starts: string; ends: string
  daily_start: string; daily_end: string; quota: number | ''; per_phone: number | ''; items: number[]; gift: number | ''
  all: boolean; groups: number[]; stores: number[]; main_brand: boolean; brands: number[]; hq_funded: boolean }
const blank = (): Form => ({ id: 0, scope: 'delivery', currency: data.value?.currency ?? 'PHP', name: '', name_en: '', kind: 'amount_off', threshold: 0,
  value: 0, cap: '', applies_delivery: true, applies_pickup: true, starts: '', ends: '', daily_start: '00:00', daily_end: '00:00', quota: '', per_phone: '',
  items: [], gift: '', all: true, groups: [], stores: [], main_brand: !(data.value?.brands.length), brands: (data.value?.brands ?? []).map(b => b.id), hq_funded: true })
const form = reactive<{ open: boolean; f: Form }>({ open: false, f: blank() })
const formErr = ref(''), busy = ref(false)
const currencies = computed(() => [...new Set((data.value?.stores ?? []).map(s => s.currency))])
const fcur = computed(() => form.f.currency || data.value?.currency || 'PHP')
const toLocal = (iso: string | null) => {
  if (!iso) return ''
  const d = new Date(iso)
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T${pad(d.getHours())}:${pad(d.getMinutes())}`
}
const toISO = (v: string) => (v ? new Date(v).toISOString() : null)
const num = (v: number | '') => (v === '' || v === null ? null : Number(v))
function edit(p: HQPromotion | null) {
  formErr.value = ''
  form.f = p ? { id: p.id, scope: (p.scope ?? 'delivery') as Form['scope'], currency: p.currency, name: p.name, name_en: p.name_en, kind: p.kind,
    threshold: toMajor(p.threshold), value: pctKind(p.kind) ? p.value / 100 : isCount(p.kind) ? p.value : toMajor(p.value),
    cap: p.max_discount === null ? '' : toMajor(p.max_discount), applies_delivery: p.applies_delivery, applies_pickup: p.applies_pickup,
    starts: toLocal(p.starts_at), ends: toLocal(p.ends_at), daily_start: p.daily_start, daily_end: p.daily_end, quota: p.total_quota ?? '',
    per_phone: p.per_phone_limit ?? '', items: [...(p.item_ids ?? [])], gift: p.gift_item_id ?? '', all: p.stores.all, groups: [...p.stores.groups],
    stores: [...p.stores.stores], main_brand: p.main_brand, brands: [...p.chain_brand_ids], hq_funded: p.hq_funded } : blank()
  form.open = true
}
// a dine-in promotion has no free delivery: the kind goes back to the
// first one rather than staying unseen (review 5b80f72 F06-10)
watch(() => form.f.scope, sc => { if (sc === 'dine_in' && form.f.kind === 'free_delivery') { form.f.kind = 'amount_off'; onKind() } })
function toggle(list: number[], id: number) { const i = list.indexOf(id); if (i >= 0) list.splice(i, 1); else list.push(id) }
function onKind() {
  const k = form.f.kind
  form.f.value = isGift(k) ? 1 : isLimit(k) ? 2 : k === 'dish_second' ? 50 : k === 'percent_off' || k === 'dish_percent' ? 10 : 0
}
const goodsByCat = computed(() => {
  const out = new Map<string, NonNullable<HQPromos['goods']>>()
  for (const g of data.value?.goods ?? []) { if (!out.has(g.category)) out.set(g.category, []); out.get(g.category)!.push(g) }
  return [...out.entries()]
})
async function save() {
  const f = form.f, other = f.scope !== 'delivery'
  busy.value = true; formErr.value = ''
  const body = { scope: f.scope, currency: f.currency, name: f.name, name_en: f.name_en, kind: f.kind, threshold: isCount(f.kind) ? 0 : toMinor(f.threshold),
    value: pctKind(f.kind) ? Math.round(Number(f.value) * 100) : isCount(f.kind) ? Math.round(Number(f.value)) : f.kind === 'amount_off' ? toMinor(f.value) : 0,
    max_discount: f.kind === 'percent_off' && num(f.cap) ? toMinor(f.cap as number) : null,
    applies_delivery: !other && f.applies_delivery, applies_pickup: !other && f.kind !== 'free_delivery' && f.applies_pickup,
    starts_at: toISO(f.starts), ends_at: toISO(f.ends), daily_start: f.daily_start || '00:00', daily_end: f.daily_end || '00:00',
    total_quota: isItemKind(f.kind) ? null : num(f.quota), per_phone_limit: f.scope === 'dine_in' || isItemKind(f.kind) ? null : num(f.per_phone),
    item_ids: isItemKind(f.kind) ? f.items : [], gift_item_id: isGift(f.kind) && f.gift !== '' ? Number(f.gift) : null,
    // only the boxes shown: a store closed since or of another currency is
    // not sent back unseen (review 5b80f72 F06-2)
    stores: { all: f.all, groups: f.all ? [] : f.groups.filter(id => data.value?.groups.some(g => g.id === id)),
      stores: f.all ? [] : f.stores.filter(id => data.value?.stores.some(x => x.id === id && x.currency === fcur.value)) },
    main_brand: f.main_brand, chain_brand_ids: f.brands, hq_funded: f.hq_funded }
  try {
    if (f.id) await put(`${base.value}/promotions/${f.id}`, body)
    else await post(`${base.value}/promotions`, body)
    form.open = false
    await load()
  } catch (e) { formErr.value = hqErr(e, fcur.value) }
  busy.value = false
}
</script>

<template>
  <div class="ox warm">
  <div class="page ox-page" data-testid="hq-promos">
    <div class="ox-head">
      <div><h1>{{ t('ls.hp.title') }}</h1><p class="ox-sub">{{ t('ls.hp.sub', { n: data?.promotions.length ?? 0, m: ownCount }) }}</p></div>
    </div>
    <div v-if="error" class="banner bad">{{ error }}</div>
    <div v-if="notice" class="banner ok" data-testid="hq-promo-notice">{{ notice }}</div>

    <div class="hp-grid">
      <div class="stack" style="gap:16px;min-width:0">
        <section class="ox-panel flush">
          <div class="ox-panel-h hp-h"><h2>{{ t('ls.hp.hq') }} <small class="muted">{{ t('ls.hp.hq_hint') }}</small></h2>
            <button data-help="hq-promo-new" v-if="may" class="btn primary small" data-testid="hq-promo-new" :disabled="!data" @click="edit(null)">+ {{ t('ls.hp.new') }}</button></div>
          <div class="ox-scroll">
            <table class="data" data-testid="hq-promo-list">
              <thead><tr><th>{{ t('ls.hp.c.promo') }}</th><th>{{ t('ls.hp.c.stores') }}</th><th>{{ t('ls.hp.c.brands') }}</th><th>{{ t('ls.hp.c.funder') }}</th>
                <th>{{ t('ls.hp.c.when') }}</th><th class="num">{{ t('ls.hp.c.used') }}</th><th>{{ t('ls.hp.c.status') }}</th><th></th></tr></thead>
              <tbody>
                <tr v-if="data && !data.promotions.length"><td colspan="8" class="ox-empty">{{ t('ls.hp.none') }}</td></tr>
                <tr v-for="p in data?.promotions ?? []" :key="p.id" :data-promo="p.id">
                  <td><b class="ox-strong">{{ rule(p, p.currency) }}</b><div class="muted small">{{ p.name }} · {{ scopeText(p.scope) }}</div>
                    <div v-if="isItemKind(p.kind)" class="muted small" data-testid="hq-promo-goods">{{ goodsText(p) }}</div></td>
                  <td class="small" data-testid="hq-promo-stores">{{ storesText(p) }}
                    <div class="hp-copies"><span v-for="c in p.copies.filter(x => x.status !== 'ended')" :key="c.branch_id" class="mk tiny" :title="c.name"
                      :style="{ background: markColor(c.branch_id) }">{{ mark(c.name) }}</span></div></td>
                  <td><span v-for="n in brandNames(p)" :key="n" class="ox-tag hp-brand">{{ n }}</span></td>
                  <td><span class="ox-tag" :class="p.hq_funded ? 'hp-hq' : 'hp-store'" data-testid="hq-promo-funder">{{ p.hq_funded ? t('ls.hp.f.hq') : t('ls.hp.f.store') }}</span></td>
                  <td class="small nowrap">{{ when(p) }}</td>
                  <td class="num">{{ isCount(p.kind) ? '—' : p.used_count }}<span v-if="p.total_quota" class="muted"> / {{ p.total_quota }}</span></td>
                  <td><span class="tag ox-pill" :class="statusTag(p)" data-testid="hq-promo-status">{{ statusText(p) }}</span></td>
                  <td class="right nowrap"><span v-if="may && p.status !== 'ended'" class="ox-ops">
                    <button v-if="p.status === 'draft'" class="op red" data-testid="hq-promo-publish" @click="setStatus(p, 'active')">{{ t('publish') }}</button>
                    <button v-if="p.status === 'active'" class="op" data-testid="hq-promo-pause" @click="setStatus(p, 'paused')">{{ t('pause') }}</button>
                    <button v-if="p.status === 'paused'" class="op red" @click="setStatus(p, 'active')">{{ t('resume') }}</button>
                    <button class="op red" data-testid="hq-promo-edit" @click="edit(p)">{{ t('edit') }}</button>
                    <button class="op bad" @click="setStatus(p, 'ended')">{{ t('end') }}</button></span></td>
                </tr>
              </tbody>
            </table>
          </div>
        </section>

        <section class="ox-panel flush">
          <div class="ox-panel-h hp-h"><h2>{{ t('ls.hp.own') }} <small class="muted">{{ t('ls.hp.own_hint') }}</small></h2></div>
          <div class="ox-scroll">
            <table class="data" data-testid="hq-promo-own">
              <thead><tr><th>{{ t('ls.hp.c.store') }}</th><th>{{ t('ls.hp.c.promo') }}</th><th>{{ t('ls.hp.c.funder') }}</th><th>{{ t('ls.hp.c.when') }}</th><th>{{ t('ls.hp.c.status') }}</th></tr></thead>
              <tbody>
                <tr v-if="data && !data.own.length"><td colspan="5" class="ox-empty">{{ t('ls.hp.own_none') }}</td></tr>
                <tr v-for="p in data?.own ?? []" :key="p.id" :data-own="p.id">
                  <td class="nowrap"><span class="mk tiny" :style="{ background: markColor(p.branch_id) }">{{ mark(storeName(p.branch_id)) }}</span> {{ storeName(p.branch_id) }}</td>
                  <td><b>{{ rule(p, data?.stores.find(s => s.id === p.branch_id)?.currency ?? 'PHP') }}</b><div class="muted small">{{ p.name }}</div></td>
                  <td><span class="ox-tag hp-store">{{ t('ls.hp.f.store') }}</span></td>
                  <td class="small nowrap">{{ when(p) }}</td>
                  <td><span class="tag ox-pill" :class="statusTag(p)">{{ statusText(p) }}</span></td>
                </tr>
              </tbody>
            </table>
          </div>
        </section>
      </div>

      <aside class="stack" style="gap:16px">
        <section v-if="data" class="ox-panel" data-testid="hq-promo-local">
          <div class="ox-panel-h" style="margin:0 0 8px"><h2>{{ t('ls.hp.local') }}</h2></div>
          <label class="hp-switch"><span class="grow"><b>{{ t('ls.hp.local_promos') }}</b><small class="muted">{{ t('ls.hp.local_hint') }}</small></span>
            <input type="checkbox" role="switch" :checked="data.local_promos" :disabled="!may" data-testid="hq-promo-local-switch"
              @change="setLocal($event.target as HTMLInputElement)" /></label>
          <p class="banner info small" style="margin:12px 0 0">ⓘ {{ t('ls.hp.funder_note') }}</p>
        </section>
      </aside>
    </div>

    <div v-if="form.open" class="ckdesk-mask" data-testid="hq-promo-form" @click.self="form.open = false">
      <aside class="ckdesk hq-drawer hp-drawer">
        <div class="row between ckdesk-h"><b>{{ form.f.id ? t('edit') : t('ls.hp.new') }}</b><button class="btn link" :aria-label="t('close')" @click="form.open = false">×</button></div>
        <form class="stack hq-form" @submit.prevent="save">
          <div class="hp-two">
            <label class="stack">{{ t('ls.hp.f_scope') }}<select v-model="form.f.scope" :disabled="!!form.f.id" data-testid="hq-promo-scope">
              <option value="delivery">{{ t('ck.tab_delivery') }}</option><option value="dine_in">{{ t('ck.tab_dine') }}</option>
              <option value="service">{{ t('ok.tab_service') }}</option></select></label>
            <label v-if="currencies.length > 1" class="stack">{{ t('ls.hp.f_currency') }}<select v-model="form.f.currency" :disabled="!!form.f.id" :title="t('ls.hp.f_cur_hint')">
              <option v-for="c in currencies" :key="c" :value="c">{{ c }}</option></select></label>
          </div>
          <label class="stack">{{ t('lg.name') }}<input v-model="form.f.name" required maxlength="80" :placeholder="t('promo_name_ph')" data-testid="hq-promo-name" /></label>
          <div class="hp-two">
            <label class="stack">{{ t('promo_kind') }}<select v-model="form.f.kind" data-testid="hq-promo-kind" @change="onKind">
              <optgroup :label="t('ls.hp.hq')">
                <option value="amount_off">{{ t('kind.amount_off') }}</option><option value="percent_off">{{ t('kind.percent_off') }}</option>
                <option v-if="form.f.scope !== 'dine_in'" value="free_delivery">{{ t('kind.free_delivery') }}</option></optgroup>
              <optgroup :label="t('ls.hp.item_kinds')">
                <option value="dish_second">{{ t('kind.dish_second') }}</option><option value="dish_percent">{{ t('kind.dish_percent') }}</option>
                <option value="dish_gift">{{ t('kind.dish_gift') }}</option><option value="dish_limit_order">{{ t('kind.dish_limit_order') }}</option>
                <option value="dish_limit_day">{{ t('kind.dish_limit_day') }}</option></optgroup></select></label>
            <!-- shown for the item discounts too, as the store's own page does: the stores' copies keep to it, so it is not sent unseen (review 5b80f72 F06-1) -->
            <label v-if="!isCount(form.f.kind)" class="stack">{{ t('promo_threshold') }} ({{ fcur }})<input v-model.number="form.f.threshold" type="number" min="0" step="0.01" data-testid="hq-promo-threshold" /></label>
            <label v-if="form.f.kind === 'amount_off'" class="stack">{{ t('promo_amount') }} ({{ fcur }})<input v-model.number="form.f.value" type="number" min="0.01" step="0.01" required data-testid="hq-promo-value" /></label>
            <label v-if="pctKind(form.f.kind)" class="stack">{{ form.f.kind === 'dish_second' ? t('promo.second_pct') : t('promo_percent') }}<input v-model.number="form.f.value" type="number" min="1" max="100" step="0.5" required data-testid="hq-promo-pct" /></label>
            <label v-if="form.f.kind === 'percent_off'" class="stack">{{ t('promo_cap') }} ({{ fcur }})<input v-model="form.f.cap" type="number" min="0" step="0.01" :placeholder="t('unlimited')" /></label>
            <label v-if="isLimit(form.f.kind)" class="stack">{{ t('promo.limit_n') }}<input v-model.number="form.f.value" type="number" min="1" max="99" step="1" required /></label>
            <label v-if="isGift(form.f.kind)" class="stack">{{ t('gf.per') }}<input v-model.number="form.f.value" type="number" min="1" max="9" step="1" required /></label>
          </div>
          <label v-if="isGift(form.f.kind)" class="stack">{{ t('gf.item') }}<select v-model="form.f.gift" required data-testid="hq-promo-gift">
            <option value="" disabled>{{ t('gf.choose') }}</option>
            <optgroup v-for="[cat, gs] in goodsByCat" :key="cat" :label="cat">
              <option v-for="g in gs" :key="g.id" :value="g.id" :disabled="g.choose">{{ g.code ? g.code + ' ' : '' }}{{ g.name }} · {{ money(g.price, fcur) }}</option></optgroup></select></label>
          <div v-if="isItemKind(form.f.kind)" class="stack hp-box" data-testid="hq-promo-goods-pick">
            <b class="small">{{ t('ls.hp.f_goods') }} <span class="muted">{{ t('promo.dishes_n', { n: form.f.items.length }) }}</span></b>
            <div class="hp-list">
              <template v-for="[cat, gs] in goodsByCat" :key="cat">
                <div class="muted small">{{ cat }}</div>
                <label v-for="g in gs" :key="g.id" class="check"><input type="checkbox" :checked="form.f.items.includes(g.id)" :data-good="g.id" @change="toggle(form.f.items, g.id)" />
                  <span v-if="g.code" class="muted">{{ g.code }}</span> {{ g.name }} <span class="muted small">{{ money(g.price, fcur) }}</span></label>
              </template>
            </div>
            <span class="muted small">{{ t('ls.hp.f_goods_hint') }}</span>
          </div>

          <div class="stack hp-box" data-testid="hq-promo-f-stores">
            <b class="small">{{ t('ls.hp.f_stores') }}</b>
            <label class="check"><input type="checkbox" v-model="form.f.all" data-testid="hq-promo-all" />{{ t('ls.hp.f_all') }}</label>
            <template v-if="!form.f.all">
              <div v-if="data?.groups.length" class="row wrap" style="gap:4px 12px"><span class="muted small">{{ t('ls.hp.f_groups') }}</span>
                <label v-for="g in data.groups" :key="g.id" class="check"><input type="checkbox" :checked="form.f.groups.includes(g.id)" :data-group="g.id" @change="toggle(form.f.groups, g.id)" />{{ g.name }}</label></div>
              <div class="row wrap" style="gap:4px 12px"><span class="muted small">{{ t('ls.hp.f_some') }}</span>
                <label v-for="s in data?.stores.filter(x => x.currency === fcur) ?? []" :key="s.id" class="check"><input type="checkbox" :checked="form.f.stores.includes(s.id)" :data-store="s.id" @change="toggle(form.f.stores, s.id)" />{{ s.name }}</label></div>
            </template>
          </div>
          <div class="stack hp-box" data-testid="hq-promo-f-brands">
            <b class="small">{{ t('ls.hp.f_brands') }}</b>
            <div class="row wrap" style="gap:4px 12px">
              <label class="check"><input type="checkbox" v-model="form.f.main_brand" data-testid="hq-promo-main" />{{ t('ls.hp.main_brand') }}</label>
              <label v-for="b in data?.brands ?? []" :key="b.id" class="check"><input type="checkbox" :checked="form.f.brands.includes(b.id)" :data-brand="b.id" @change="toggle(form.f.brands, b.id)" />{{ b.name }}</label>
            </div>
            <span v-if="data?.brands.length" class="muted small">{{ t('ls.hp.f_brands_hint') }}</span>
          </div>
          <div class="stack hp-box">
            <b class="small">{{ t('ls.hp.f_funder') }}</b>
            <div class="row" style="gap:16px">
              <label class="check"><input type="radio" :value="true" v-model="form.f.hq_funded" data-testid="hq-promo-funder-hq" />{{ t('ls.hp.f.hq') }}</label>
              <label class="check"><input type="radio" :value="false" v-model="form.f.hq_funded" data-testid="hq-promo-funder-store" />{{ t('ls.hp.f.store') }}</label>
            </div>
          </div>
          <div v-if="form.f.scope === 'delivery' && !isCount(form.f.kind)" class="row" style="gap:16px">
            <label class="check"><input type="checkbox" v-model="form.f.applies_delivery" />{{ t('delivery') }}</label>
            <label v-if="form.f.kind !== 'free_delivery'" class="check"><input type="checkbox" v-model="form.f.applies_pickup" />{{ t('pickup') }}</label>
          </div>
          <div class="hp-two">
            <label class="stack">{{ t('promo_starts') }}<input type="datetime-local" v-model="form.f.starts" /></label>
            <label class="stack">{{ t('promo_ends') }}<input type="datetime-local" v-model="form.f.ends" /></label>
            <label class="stack">{{ t('promo_daily_start') }}<input type="time" v-model="form.f.daily_start" /></label>
            <label class="stack">{{ t('promo_daily_end') }}<input type="time" v-model="form.f.daily_end" /></label>
            <label v-if="!isItemKind(form.f.kind)" class="stack">{{ t('promo_quota') }}<input type="number" min="1" step="1" v-model="form.f.quota" :placeholder="t('unlimited')" /></label>
            <label v-if="form.f.scope !== 'dine_in' && !isItemKind(form.f.kind)" class="stack">{{ t('promo_per_phone') }}<input type="number" min="1" step="1" v-model="form.f.per_phone" :placeholder="t('unlimited')" /></label>
          </div>
          <p v-if="!isItemKind(form.f.kind)" class="muted small" style="margin:0">{{ t('ls.hp.f_quota_hint') }}</p>
          <p class="muted small" style="margin:0">{{ t('ls.hp.copies_hint') }}</p>
          <div v-if="formErr" class="banner bad">{{ formErr }}</div>
          <div class="row between"><button type="button" class="btn" @click="form.open = false">{{ t('cancel') }}</button>
            <button class="btn primary" :disabled="busy" data-testid="hq-promo-save">{{ t('save') }}</button></div>
        </form>
      </aside>
    </div>
  </div>
  </div>
</template>

<style scoped>
.hp-grid { display: grid; grid-template-columns: minmax(0, 1fr) 320px; gap: 16px; align-items: start; }
@media (max-width: 1100px) { .hp-grid { grid-template-columns: 1fr; } }
.hp-h { display: flex; align-items: center; justify-content: space-between; gap: 10px; padding: 14px 16px 6px; margin: 0; flex-wrap: wrap; }
.hp-h h2 small { font-weight: 400; font-size: 12.5px; margin-inline-start: 6px; }
@media (max-width: 640px) { .hp-h h2 { display: block; } .hp-h h2 small { display: block; margin: 2px 0 0; } }
.hp-copies { display: flex; flex-wrap: wrap; gap: 3px; margin-top: 4px; }
.mk.tiny { display: inline-grid; place-items: center; width: 18px; height: 18px; font-size: 10px; border-radius: 5px; color: #fff; font-weight: 800; vertical-align: middle; }
.hp-brand { margin: 0 4px 2px 0; }
.hp-hq { background: #fbf0d6; color: #8a5a00; border-color: #ecd49a; }
.hp-store { background: #e8f0fb; color: #2556a8; border-color: #c7d8f1; }
.hp-switch { display: flex; align-items: center; gap: 12px; }
.hp-switch .grow { display: grid; gap: 2px; }
.hp-switch input { width: 22px; height: 22px; flex: none; }
.hp-drawer { width: min(560px, 100vw); }
.hp-two { display: grid; grid-template-columns: 1fr 1fr; gap: 8px 12px; }
.hp-box { gap: 6px; padding: 10px 12px; border: 1px solid var(--line, #eadfce); border-radius: 10px; }
.hp-list { max-height: 220px; overflow: auto; display: grid; gap: 2px; }
.hp-list .check, .hp-box .check { display: flex; gap: 6px; align-items: center; }
</style>
