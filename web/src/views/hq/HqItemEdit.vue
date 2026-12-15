<script setup lang="ts">
// A head office good (docs/CHAIN_DESIGN.md §7.1–§7.4, Q7, Q8, mockup 05):
// what it is, which stores it is for, its price at each store (the head
// office's price → the price plan of the store's group → the store's own
// price) and what a store may change. The prices are worked out here while it
// is written (hqPrice.ts, as the server does); the stores get them when it is
// handed down.
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { del, get, post, put } from '../../api'
import { money, t, toMajor, toMinor } from '../../i18n'
import { currentHQ, hqCan, session } from '../../session'
import { hqErr } from '../../hqMenu'
import { pctText, planRule, stockBody, stockForm, type HQGroupIn, type HQItem, type HQItemsView, type HQPlan } from '../../hqItems'
import { localPriceOK, planPrice, priceRange } from '../../hqPrice'
import { lineOf } from '../../optionTemplates'
import type { OptionOverride, OptionTemplate } from '../../types'
import ImageUpload from '../ImageUpload.vue'
import HqItemStock from './HqItemStock.vue'
import HqPublishDrawer from './HqPublishDrawer.vue'

const hq = computed(() => currentHQ()!)
const route = useRoute(), router = useRouter()
const base = computed(() => `/hq/${hq.value.merchant_id}`)
const may = computed(() => hqCan('hq.items') && !session.user?.is_platform_admin)
const view = ref<HQItemsView | null>(null)
const id = ref(route.params.id === 'new' ? 0 : Number(route.params.id))
const item = computed<HQItem | null>(() => view.value?.items.find(x => x.id === id.value) ?? null)
const cur = computed(() => view.value?.currency ?? 'PHP')
const error = ref(''), notice = ref(''), busy = ref(false)

interface OptF { name: string; name_en: string; extra: number }
interface GroupF { name: string; name_en: string; min_select: number; max_select: number; options: OptF[] }
const f = reactive({
  category_id: Number(route.query.cat) || 0, code: '', name: '', name_en: '', description: '', image_url: '', photos: [] as string[], details: '',
  needs_prep: true, dine_in_available: true, delivery_available: true, pickup_available: true, groups: [] as GroupF[],
  price: 0, no_plan: false, price_rule: 'range' as 'locked' | 'range' | 'free', range_pct: 10, must_sell: false,
  all: true, scope_groups: [] as number[], scope_stores: [] as number[], fixed: {} as Record<number, number | ''>, sort: 0,
  template_ids: [] as number[],
  // what it takes from stock (§7.7)
  stock: stockForm(),
})
const picking = ref(false)

function fill(it: HQItem) {
  Object.assign(f, {
    category_id: it.category_id, code: it.code, name: it.name, name_en: it.name_en, description: it.description, image_url: it.image_url,
    photos: [...(it.photos ?? [])], details: it.details, needs_prep: it.needs_prep, dine_in_available: it.dine_in_available,
    delivery_available: it.delivery_available, pickup_available: it.pickup_available,
    groups: (it.groups ?? []).map((g: HQGroupIn) => ({ name: g.name, name_en: g.name_en, min_select: g.min_select, max_select: g.max_select,
      options: g.options.map(o => ({ name: o.name, name_en: o.name_en, extra: toMajor(o.price_delta) })) })),
    price: toMajor(it.price), no_plan: it.no_plan, price_rule: it.price_rule, range_pct: it.range_bp / 100, must_sell: it.must_sell,
    all: it.scope.all, scope_groups: [...(it.scope.groups ?? [])], scope_stores: [...(it.scope.stores ?? [])], sort: it.sort,
    fixed: Object.fromEntries(Object.entries(it.plan_prices ?? {}).map(([k, v]) => [Number(k), toMajor(v)])),
    template_ids: [...(it.template_ids ?? [])],
    stock: stockForm(it.stock),
  })
  for (const k of Object.keys(ov)) delete ov[Number(k)]
  for (const v of it.template_overrides ?? []) ov[v.template_item_id] = { price: v.price == null ? '' : toMajor(v.price), hidden: v.hidden }
  picking.value = !it.scope.all && (it.scope.stores ?? []).length > 0
}
async function load() {
  error.value = ''
  try {
    templates.value = (await get<{ templates: OptionTemplate[] }>(`${base.value}/option-templates`)).templates
    view.value = await get<HQItemsView>(`${base.value}/items`)
    if (id.value && item.value) fill(item.value)
    else if (!f.category_id) f.category_id = view.value.categories[0]?.id ?? 0
  } catch (e) { error.value = hqErr(e) }
}
onMounted(load)

// the head office's option templates on it (§7.6), up to ten, in the order
// customers see them, and what it changes of their priced choices (单品改价):
// its own price ('' follows the template) or left off. A plan does not
// change a choice's price; a store may change it as it may the good's.
const MAX_TEMPLATES = 10
const templates = ref<OptionTemplate[]>([])
const tplOf = (id: number) => templates.value.find(x => x.id === id)
const unused = computed(() => templates.value.filter(x => !f.template_ids.includes(x.id)))
interface OvForm { price: number | ''; hidden: boolean }
const ov = reactive<Record<number, OvForm>>({})
const ovOf = (id: number): OvForm => ov[id] ?? { price: '', hidden: false }
const onTemplates = computed(() => f.template_ids.map(tplOf).filter((x): x is OptionTemplate => !!x))
const pricedOn = computed(() => onTemplates.value.filter(x => x.priced))
// every choice shown has its row, so the inputs bind to something
watch(pricedOn, l => { for (const x of l) for (const i of x.items) ov[i.id] ??= { price: '', hidden: false } }, { immediate: true })
const adding = ref(false)
function addTemplate(id: number) { if (f.template_ids.length < MAX_TEMPLATES && !f.template_ids.includes(id)) f.template_ids.push(id); adding.value = false }
function moveTemplate(i: number, d: number) {
  const j = i + d
  if (j < 0 || j >= f.template_ids.length) return
  const ids = f.template_ids; [ids[i], ids[j]] = [ids[j], ids[i]]
}
function overrides(): OptionOverride[] {
  const on = new Set(pricedOn.value.flatMap(x => x.items.map(i => i.id)))
  return Object.entries(ov).filter(([id, v]) => on.has(Number(id)) && (v.price !== '' || v.hidden))
    .map(([id, v]) => ({ template_item_id: Number(id), price: v.price === '' ? null : toMinor(Number(v.price)), hidden: v.hidden }))
}

// which stores, and what each sells it for
const plans = computed<HQPlan[]>(() => view.value?.plans ?? [])
const rangeBP = computed(() => Math.round(Number(f.range_pct || 0) * 100))
const hqPrice = computed(() => toMinor(f.price))
const fixedOf = (p: HQPlan) => { const v = f.fixed[p.id]; return v === '' || v == null || !Number.isFinite(Number(v)) ? null : toMinor(Number(v)) }
const rows = computed(() => (view.value?.stores ?? []).map(s => {
  const inScope = f.all || s.groups.some(g => f.scope_groups.includes(g)) || f.scope_stores.includes(s.id)
  const copy = item.value?.stores.find(x => x.branch_id === s.id)?.now
  const local = copy && !copy.archived ? copy.local_price : null
  const p = f.no_plan ? null : plans.value.find(x => s.groups.includes(x.group_id)) ?? null
  const fixed = p ? fixedOf(p) : null
  const pp = p ? planPrice(hqPrice.value, p.pct_bp, p.round_to, fixed) : hqPrice.value
  const keep = local != null && f.price_rule !== 'locked' && localPriceOK(f.price_rule, pp, rangeBP.value, local)
  const [low, high] = priceRange(pp, rangeBP.value)
  return { s, in: inScope && s.currency === cur.value, other: inScope && s.currency !== cur.value, plan: p, fixed, planPrice: pp, local, keep, sell: keep ? local! : pp, low, high }
}))
const rangeNote = computed(() => rows.value.filter(r => r.in && r.local != null && f.price_rule === 'range').map(r => t(r.keep ? 'ls.ie.range_note' : 'ls.ie.range_out',
  { store: r.s.name, local: money(r.local!, cur.value), low: money(r.low, cur.value), high: money(r.high, cur.value) })))
function toggleGroup(g: number) { f.all = false; const i = f.scope_groups.indexOf(g); i < 0 ? f.scope_groups.push(g) : f.scope_groups.splice(i, 1) }
function setAll() { f.all = true; f.scope_groups = []; f.scope_stores = []; picking.value = false }
// 选几家店 closed again takes its stores out of the scope too (review
// 5b80f72 F06-7)
function pickStores() {
  if (picking.value) { picking.value = false; f.scope_stores = [] } else { picking.value = true; f.all = false }
}
// only the stores and groups the form shows: a store closed since (its
// box gone) is not sent back, or the item could not be saved (F06-2)
const scopeStores = () => f.scope_stores.filter(id => (view.value?.stores ?? []).some(s => s.id === id))
const scopeGroups = () => f.scope_groups.filter(id => (view.value?.groups ?? []).some(g => g.id === id))

function body() {
  const plan_prices: Record<number, number> = {}
  for (const p of plans.value) { const v = fixedOf(p); if (v != null) plan_prices[p.id] = v }
  return {
    category_id: f.category_id, code: f.code.trim().toUpperCase(), name: f.name.trim(), name_en: f.name_en, description: f.description, image_url: f.image_url,
    photos: f.photos, details: f.details, needs_prep: f.needs_prep, dine_in_available: f.dine_in_available, delivery_available: f.delivery_available,
    pickup_available: f.pickup_available, sort: f.sort,
    groups: f.groups.map(g => ({ name: g.name, name_en: g.name_en, min_select: Number(g.min_select), max_select: Number(g.max_select),
      options: g.options.map(o => ({ name: o.name, name_en: o.name_en, price_delta: toMinor(o.extra) })) })),
    price: hqPrice.value, no_plan: f.no_plan, price_rule: f.price_rule, range_bp: rangeBP.value, must_sell: f.must_sell,
    scope: { all: f.all, groups: f.all ? [] : scopeGroups(), stores: f.all ? [] : scopeStores() }, plan_prices,
    template_ids: f.template_ids, template_overrides: overrides(),
    stock: stockBody(f.stock, new Set(onTemplates.value.filter(x => x.purpose === 'spec').flatMap(x => x.items.map(i => i.id))),
      new Set(onTemplates.value.flatMap(x => x.items.map(i => i.id)))),
  }
}
const publishing = ref<number[] | null>(null)
async function save(andPublish: boolean) {
  error.value = ''; notice.value = ''
  if (!f.name.trim()) { error.value = t('ls.ie.e.name'); return }
  if (!f.category_id) { error.value = t('ls.ie.e.cat'); return }
  if (!f.all && !scopeGroups().length && !scopeStores().length) { error.value = t('ls.ie.e.scope'); return }
  // the box left empty is not a price of 0, and a price of 0 is asked about:
  // every store would sell it for nothing (review 5b80f72 F06-8; the buttons
  // do not go through the form, so "required" on the box never held)
  const typed = f.price as number | string | null
  if (typed === '' || typed == null || !isFinite(Number(typed)) || Number(typed) < 0) { error.value = t('ls.ie.e.price'); return }
  if (hqPrice.value === 0 && !window.confirm(t('ls.ie.price_zero_q', { name: f.name.trim() }))) return
  busy.value = true
  try {
    if (id.value) await put(`${base.value}/items/${id.value}`, body())
    else { id.value = (await post<{ id: number }>(`${base.value}/items`, body())).id; void router.replace(`/hq/items/${id.value}`) }
    await load()
    if (andPublish) publishing.value = [id.value]
    else notice.value = t('ls.ie.saved')
  } catch (e) { error.value = hqErr(e) }
  busy.value = false
}
async function archive() {
  if (!id.value || !window.confirm(t('ls.ie.archive_q', { name: f.name }))) return
  try { await del(`${base.value}/items/${id.value}`); void router.push('/hq/items') } catch (e) { error.value = hqErr(e) }
}
function published(msg: string) { publishing.value = null; notice.value = msg; void load() }
</script>

<template>
  <div class="ox warm">
  <div class="page ox-page hq-ie" data-testid="hq-item-edit">
    <div class="ox-head">
      <div><h1>{{ id ? t('ls.ie.edit') : t('ls.ie.new') }}</h1><p class="ox-sub">{{ f.name || '—' }} · {{ t('ls.ie.sub') }}</p></div>
      <div class="ox-acts">
        <router-link class="btn" to="/hq/items">{{ t('back') }}</router-link>
        <template v-if="may">
          <button v-if="id" class="btn link bad" data-testid="hq-item-archive" @click="archive">{{ t('ls.ie.archive') }}</button>
          <button class="btn" :disabled="busy" data-testid="hq-item-draft" @click="save(false)">{{ t('ls.ie.draft') }}</button>
          <button class="btn primary" :disabled="busy" data-testid="hq-item-save-pub" @click="save(true)">{{ t('ls.ie.save_pub') }}</button>
        </template>
      </div>
    </div>
    <div v-if="error" class="banner bad" data-testid="hq-item-error">{{ error }}</div>
    <div v-if="notice" class="banner ok" data-testid="hq-item-notice">{{ notice }}</div>

    <fieldset v-if="view" class="hq-ie-cols" :disabled="!may">
      <!-- the good -->
      <section class="ox-panel stack">
        <h2 class="hq-ie-h">{{ t('ls.ie.basic') }}</h2>
        <label class="field"><span>{{ t('ls.ie.name') }}</span><input v-model="f.name" maxlength="80" required data-testid="hq-item-name" /></label>
        <div class="hq-ie-2">
          <label class="field"><span>{{ t('ls.ie.code') }}</span><input v-model="f.code" maxlength="12" data-testid="hq-item-code" /></label>
          <label class="field"><span>{{ t('ls.ie.cat') }}</span><select v-model.number="f.category_id" data-testid="hq-item-cat">
            <option v-for="c in view.categories" :key="c.id" :value="c.id">{{ c.name }}</option></select></label>
        </div>
        <small class="muted">{{ t('ls.ie.code_hint') }}</small>
        <ImageUpload v-model="f.image_url" :base="base" :ratio="1" :width="800" :label="t('ls.ie.pic')" testid="hq-item-image" />
        <label class="field"><span>{{ t('ls.ie.desc') }}</span><input v-model="f.description" maxlength="200" /></label>
        <label class="field"><span>{{ t('ls.ie.details') }}</span><textarea v-model="f.details" rows="3" maxlength="2000"></textarea></label>
        <div class="field"><span>{{ t('ls.ie.supply') }}</span>
          <div class="row wrap" style="gap:4px 16px">
            <label class="check"><input v-model="f.dine_in_available" type="checkbox" />{{ t('dine_in') }}</label>
            <label class="check"><input v-model="f.delivery_available" type="checkbox" />{{ t('it.delivery') }}</label>
            <label class="check"><input v-model="f.pickup_available" type="checkbox" />{{ t('it.pickup') }}</label>
            <label class="check"><input v-model="f.needs_prep" type="checkbox" />{{ t('ls.ie.prep') }}</label>
          </div></div>
        <div class="field"><span>{{ t('ls.ie.groups') }}</span><small class="muted">{{ t('ls.ie.groups_hint') }}</small></div>
        <div v-for="(g, gi) in f.groups" :key="gi" class="hq-ie-grp" :data-group="gi">
          <div class="row" style="gap:6px"><input v-model="g.name" :placeholder="t('ls.ie.group_name')" required class="grow" data-testid="hq-group-name" />
            <button type="button" class="btn small danger" :aria-label="t('delete')" @click="f.groups.splice(gi, 1)">×</button></div>
          <div class="row" style="gap:8px">
            <label class="row small" style="gap:4px">{{ t('ls.ie.min') }}<input v-model.number="g.min_select" type="number" min="0" class="num" /></label>
            <label class="row small" style="gap:4px">{{ t('ls.ie.max') }}<input v-model.number="g.max_select" type="number" min="1" class="num" /></label>
          </div>
          <div v-for="(o, oi) in g.options" :key="oi" class="row" style="gap:6px">
            <input v-model="o.name" :placeholder="t('ls.ie.opt_name')" required class="grow" data-testid="hq-opt-name" />
            <input v-model.number="o.extra" type="number" min="0" step="0.01" :placeholder="t('ls.ie.extra')" class="num" :aria-label="t('ls.ie.extra')" />
            <button type="button" class="btn small danger" :aria-label="t('delete')" @click="g.options.splice(oi, 1)">×</button>
          </div>
          <button type="button" class="btn small" data-testid="hq-opt-add" @click="g.options.push({ name: '', name_en: '', extra: 0 })">{{ t('ls.ie.add_opt') }}</button>
        </div>
        <button type="button" class="btn small" data-testid="hq-group-add"
          @click="f.groups.push({ name: '', name_en: '', min_select: 1, max_select: 1, options: [{ name: '', name_en: '', extra: 0 }] })">{{ t('ls.ie.add_group') }}</button>

        <div class="field" data-testid="hq-item-templates"><span>{{ t('ls.ie.tpls') }}</span><small class="muted">{{ t('ls.ie.tpls_hint') }}</small></div>
        <div v-for="(id, i) in f.template_ids" :key="id" class="hq-ie-tpl" :data-testid="'hq-item-tpl-' + (tplOf(id)?.name ?? id)">
          <div class="grow"><b>{{ tplOf(id)?.icon }} {{ tplOf(id)?.name ?? '—' }}</b><small v-if="tplOf(id)" class="muted"> {{ tplOf(id)!.title }} · {{ lineOf(tplOf(id)!) }}</small></div>
          <button type="button" class="btn small" :disabled="i === 0" :aria-label="t('mx.move_up')" @click="moveTemplate(i, -1)">↑</button>
          <button type="button" class="btn small" :disabled="i === f.template_ids.length - 1" :aria-label="t('mx.move_down')" @click="moveTemplate(i, 1)">↓</button>
          <button type="button" class="btn small danger" :aria-label="t('delete')" @click="f.template_ids.splice(i, 1)">×</button>
        </div>
        <div class="row" style="gap:12px;flex-wrap:wrap">
          <select v-if="adding" class="grow" data-testid="hq-item-tpl-pick" @change="addTemplate(Number(($event.target as HTMLSelectElement).value))">
            <option value="" selected disabled>{{ t('ot.add_tpl') }}</option>
            <option v-for="x in unused" :key="x.id" :value="x.id">{{ x.icon }} {{ x.name }} · {{ x.title }}</option>
          </select>
          <button v-else-if="unused.length && f.template_ids.length < MAX_TEMPLATES" type="button" class="btn small" data-testid="hq-item-tpl-add" @click="adding = true">{{ t('ot.add_tpl') }}</button>
          <router-link to="/hq/templates" class="small">{{ t('ot.manage') }} ›</router-link>
        </div>
        <div v-for="x in pricedOn" :key="x.id" class="hq-ie-grp" :data-testid="'hq-item-ov-' + x.name">
          <b class="small">{{ t('ot.ov') }} · {{ x.name }}</b>
          <small class="muted">{{ t('ls.ie.ov_hint') }}</small>
          <div v-for="o in x.items.filter(i => i.active)" :key="o.id" class="row" style="gap:6px" :data-testid="'hq-item-ov-row-' + o.name">
            <span class="grow" :class="{ muted: ovOf(o.id).hidden }">{{ o.name }} <small class="muted">+{{ money(o.price, cur) }}</small></span>
            <input v-model="ovOf(o.id).price" type="number" min="0" step="0.01" class="num" :placeholder="toMajor(o.price).toFixed(2)" :disabled="ovOf(o.id).hidden"
              :aria-label="t('tp.col_price')" data-testid="hq-item-ov-price" />
            <label class="check small"><input v-model="ovOf(o.id).hidden" type="checkbox" data-testid="hq-item-ov-hide" />{{ t('ot.ov_hidden') }}</label>
          </div>
        </div>

        <HqItemStock v-model="f.stock" :base="base" :templates="onTemplates" />

        <h3>{{ t('ls.ie.scope') }}</h3>
        <div class="ox-chips" data-testid="hq-item-scope">
          <button type="button" :class="{ on: f.all }" data-scope="all" @click="setAll">{{ t('ls.ie.scope_all') }}</button>
          <button v-for="g in view.groups" :key="g.id" type="button" :class="{ on: !f.all && f.scope_groups.includes(g.id) }" :data-scope-group="g.id" @click="toggleGroup(g.id)">{{ g.name }}</button>
          <button type="button" :class="{ on: !f.all && picking }" data-scope="pick" @click="pickStores">{{ t('ls.ie.scope_pick') }}</button>
        </div>
        <div v-if="picking && !f.all" class="hq-ie-stores">
          <label v-for="s in view.stores" :key="s.id" class="check"><input v-model="f.scope_stores" type="checkbox" :value="s.id" :data-store="s.id" />{{ s.name }}</label>
        </div>
        <small class="muted">{{ t('ls.ie.scope_hint') }}</small>
      </section>

      <!-- the price at each store -->
      <section class="ox-panel stack">
        <div class="row between"><h2 class="hq-ie-h">{{ t('ls.ie.price') }}</h2><small class="muted">{{ t('ls.ie.price_hint') }}</small></div>
        <div class="hq-steps">
          <div class="hq-step"><small>① {{ t('ls.ie.p1') }}</small>
            <label class="hq-price"><span>{{ cur }}</span><input v-model.number="f.price" type="number" min="0" step="0.01" required data-testid="hq-item-price" /></label>
            <small class="muted">{{ t('ls.ie.p1_d') }}</small></div>
          <div class="hq-step"><small>② {{ t('ls.ie.p2') }}</small><b>{{ f.no_plan || !plans.length ? t('ls.ie.p2_none') : t('ls.ie.p2_v') }}</b>
            <small class="muted">{{ f.no_plan ? t('ls.ie.r.no_plan_d') : plans.map(p => p.group_name + ' ' + pctText(p.pct_bp)).join('、') || t('ls.ie.plans_none') }}</small></div>
          <div class="hq-step"><small>③ {{ t('ls.ie.p3') }}</small>
            <b>{{ f.price_rule === 'range' ? '±' + f.range_pct + '%' : f.price_rule === 'locked' ? t('ls.ie.r.locked') : t('ls.ie.r.free') }}</b>
            <small class="muted">{{ f.price_rule === 'range' ? t('ls.ie.p3_range', { n: f.range_pct }) : t('ls.ie.p3_' + f.price_rule) }}</small></div>
        </div>
        <div class="ox-scroll">
          <table class="data hq-ie-t" data-testid="hq-item-prices">
            <thead><tr><th>{{ t('ls.ie.c.store') }}</th><th>{{ t('ls.ie.c.plan') }}</th><th>{{ t('ls.ie.c.rule') }}</th>
              <th class="right">{{ t('ls.ie.c.plan_price') }}</th><th class="right">{{ t('ls.ie.c.local') }}</th><th class="right">{{ t('ls.ie.c.sell') }}</th></tr></thead>
            <tbody>
              <tr v-for="r in rows" :key="r.s.id" :data-store="r.s.id" :class="{ keep: r.keep, off: !r.in }">
                <td><b>{{ r.s.name }}</b></td>
                <template v-if="r.in">
                  <td><span v-if="r.plan" class="ox-tag">{{ r.plan.group_name }}</span><small v-else class="muted">{{ t('ls.ie.no_plan') }}</small></td>
                  <td class="small">{{ r.plan ? (r.fixed != null ? t('ls.ie.fixed', { p: money(r.fixed, cur) }) : planRule(r.plan.pct_bp, r.plan.round_to, cur)) : '—' }}</td>
                  <td class="right ox-money" data-col="plan">{{ money(r.planPrice, cur) }}</td>
                  <td class="right"><template v-if="r.local != null"><span :class="r.keep ? '' : 'strike'">{{ money(r.local, cur) }}</span>
                    <span class="ox-tag" :class="r.keep ? 'gold' : 'brand'">{{ r.keep ? t('ls.ie.local_kept') : t('ls.pb.next.' + (f.price_rule === 'locked' ? 'locked' : 'range')) }}</span></template>
                    <span v-else class="muted">—</span></td>
                  <td class="right ox-money" data-col="sell">{{ money(r.sell, cur) }}</td>
                </template>
                <td v-else colspan="5" class="muted small">{{ r.other ? t('ls.ie.cur') + ' (' + r.s.currency + ')' : t('ls.ie.out') }}</td>
              </tr>
            </tbody>
          </table>
        </div>
        <p v-for="n in rangeNote" :key="n" class="small muted" style="margin:0">{{ n }}</p>
      </section>

      <!-- what the stores may change -->
      <section class="ox-panel stack hq-may">
        <h2 class="hq-ie-h">{{ t('ls.ie.may') }}</h2>
        <div class="hq-krow"><span>🔒 {{ t('ls.ie.lock1') }}</span><small class="muted">{{ t('ls.ie.locked') }}</small></div>
        <div class="hq-krow"><span>🔒 {{ t('ls.ie.lock2') }}</span><small class="muted">{{ t('ls.ie.locked') }}</small></div>
        <div class="hq-krow"><span>🔒 {{ t('ls.ie.lock3') }}</span><small class="muted">{{ t('ls.ie.locked') }}</small></div>
        <div><b class="small">{{ t('ls.ie.r.price') }}</b>
          <div class="hq-seg" role="radiogroup" data-testid="hq-item-rule">
            <button type="button" :class="{ on: f.price_rule === 'locked' }" data-rule="locked" @click="f.price_rule = 'locked'">{{ t('ls.ie.r.locked') }}</button>
            <button type="button" :class="{ on: f.price_rule === 'range' }" data-rule="range" @click="f.price_rule = 'range'">{{ t('ls.ie.r.range', { n: f.range_pct }) }}</button>
            <button type="button" :class="{ on: f.price_rule === 'free' }" data-rule="free" @click="f.price_rule = 'free'">{{ t('ls.ie.r.free') }}</button>
          </div>
          <label v-if="f.price_rule === 'range'" class="row small" style="gap:6px">{{ t('ls.ie.r.range_n') }}
            <input v-model.number="f.range_pct" type="number" min="1" max="100" step="1" class="num" data-testid="hq-item-range" /></label></div>
        <div><b class="small">{{ t('ls.ie.r.sell') }}</b>
          <div class="hq-seg" role="radiogroup" data-testid="hq-item-must">
            <button type="button" :class="{ on: !f.must_sell }" data-must="no" @click="f.must_sell = false">{{ t('ls.ie.r.may_off') }}</button>
            <button type="button" :class="{ on: f.must_sell }" data-must="yes" @click="f.must_sell = true">{{ t('ls.ie.r.must') }}</button>
          </div></div>
        <div class="hq-krow"><span>{{ t('ls.ie.r.soldout') }}</span><small class="good">{{ t('ls.ie.r.always') }}</small></div>
        <div class="hq-krow"><span>{{ t('ls.ie.r.sort') }}</span><small class="good">{{ t('ls.ie.r.sort_v') }}</small></div>
        <label class="hq-krow"><span>{{ t('ls.ie.r.no_plan') }}<br /><small class="muted">{{ t('ls.ie.r.no_plan_d') }}</small></span>
          <input v-model="f.no_plan" type="checkbox" data-testid="hq-item-noplan" /></label>
        <h3>{{ t('ls.ie.plans') }}</h3>
        <p v-if="!plans.length" class="small muted">{{ t('ls.ie.plans_none') }} <router-link to="/hq/plans">{{ t('ls.pl.new') }} ›</router-link></p>
        <div v-for="(p, i) in plans" :key="p.id" class="hq-krow" :data-plan="p.id">
          <span>{{ i + 1 }}. {{ p.group_name }} <small class="muted">{{ planRule(p.pct_bp, p.round_to, cur) }}</small></span>
          <input v-model="f.fixed[p.id]" type="number" min="0" step="0.01" class="num" :placeholder="t('ls.ie.fixed_ph')" :disabled="f.no_plan"
            :aria-label="p.group_name" data-testid="hq-item-fixed" /></div>
        <small v-if="plans.length" class="muted">{{ t('ls.ie.plans_hint') }}</small>
      </section>
    </fieldset>

    <HqPublishDrawer v-if="publishing" :mid="hq.merchant_id" :item-ids="publishing" :view="view" @close="publishing = null" @done="published" />
  </div>
  </div>
</template>

<style>
.hq-ie-cols { display: grid; grid-template-columns: minmax(0, 1fr) minmax(0, 1.55fr) minmax(0, 1fr); gap: 14px; align-items: start; border: 0; padding: 0; margin: 0; min-width: 0; }
@media (max-width: 1280px) { .hq-ie-cols { grid-template-columns: minmax(0, 1fr) minmax(0, 1fr); } .hq-ie-cols > section:nth-child(2) { grid-column: 1 / -1; order: -1; } }
@media (max-width: 760px) { .hq-ie-cols { grid-template-columns: minmax(0, 1fr); } }
.hq-ie-h { font-size: 18px; color: #2f1810; margin: 0; }
.hq-ie .stack { gap: 10px; }
.hq-ie-2 { display: grid; grid-template-columns: 1fr 1fr; gap: 0 10px; }
.hq-ie input.num { width: 84px; }
.hq-ie-grp { border: 1px solid var(--line); border-radius: 10px; padding: 10px; display: grid; gap: 6px; background: #fffaf2; }
.hq-ie-stores { display: flex; flex-wrap: wrap; gap: 4px 14px; }
.hq-ie-tpl { display: flex; align-items: center; gap: 6px; border: 1px solid var(--line); border-radius: 10px; padding: 6px 10px; background: #fff; }
.hq-ie-tpl .grow { min-width: 0; overflow-wrap: anywhere; }
.hq-steps { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 10px; }
@media (max-width: 640px) { .hq-steps { grid-template-columns: 1fr; } }
.hq-step { border: 1px solid #ecd9bd; background: #fffaf2; border-radius: 12px; padding: 10px 12px; display: grid; gap: 4px; min-width: 0; }
.hq-step b { font-size: 20px; color: #2f1810; overflow-wrap: anywhere; }
.hq-price { display: flex; align-items: center; gap: 6px; font-weight: 800; }
.hq-price input { font-size: 18px; font-weight: 800; width: 100%; }
.hq-ie-t tr.keep { background: #fff7e6; }
.hq-ie-t tr.off td { color: var(--muted); }
.hq-ie-t .strike { text-decoration: line-through; color: var(--muted); }
.hq-may .hq-seg { margin: 6px 0; }
.hq-may small.good { color: #0f766e; font-weight: 600; }
.hq-may label.hq-krow { cursor: pointer; }
.hq-may .hq-krow input.num { width: 110px; flex: none; }
</style>
