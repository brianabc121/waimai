<script setup lang="ts">
// 集运设置 (docs/PARCEL_DESIGN.md §5.1–§5.2, §6.1–§6.2): the lines and their
// prices (each opens its form and trial; the usual lines can be added as
// examples), the warehouses in China and the pickup points here, the extra
// services, storage and payment, what may not be sent (the platform's table
// for the country, read only, and what the store also refuses) and the
// platform's check (the licence form, the rules for 快递集运).
import { computed, defineAsyncComponent, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ApiError, del, get, post, put } from '../../api'
import { money, t } from '../../i18n'
import { shopPhone } from '../../phoneText'
import { can, currentRole, isOwner, session, storeCountry } from '../../session'
import { isPhoneCheck } from '../../phoneMsg'
import PhoneInput from '../PhoneInput.vue'
import { days, departText, extraName, goodsText, kg, lineName, parcelBase, parcelErr, perText, ruleName, ruleNote, tierText,
  type ParcelExtra, type ParcelLine, type ParcelPoint, type ParcelRuleSet, type ParcelSettings, type ParcelWarehouse, type StoreParcelRule } from '../../parcel'
import ParcelLineForm from './ParcelLineForm.vue'
import { LABEL_SIZES, forgetLabelSettings, printLabels, sampleLabel } from './labels'
import LicenceForm from '../service/LicenceForm.vue'
// today's reference rate under 人民币汇率, only to look at (docs/EXCHANGE_RATE_DESIGN.md HL44, Q11)
const RateHint = defineAsyncComponent(() => import('../rates/RateHint.vue'))

const route = useRoute(), router = useRouter()
const TABS = ['lines', 'places', 'extras', 'settings', 'rules', 'check'] as const
const tab = ref<string>(TABS.includes(route.query.tab as never) ? String(route.query.tab) : 'lines')
watch(tab, v => { void router.replace({ query: { ...route.query, tab: v } }) })
const cur = computed(() => currentRole()?.currency ?? 'PHP')
const m = (v: number) => money(v, cur.value)
const mayEdit = computed(() => can('parcel.lines'))
// the warehouses are the merchant's, for all its stores: its owners change them (review R19)
const mayEditWarehouses = computed(() => mayEdit.value && isOwner())
const lines = ref<ParcelLine[]>([]), warehouses = ref<ParcelWarehouse[]>([]), points = ref<ParcelPoint[]>([]), extras = ref<ParcelExtra[]>([])
const settings = ref<ParcelSettings | null>(null)
const error = ref(''), notice = ref(''), busy = ref(false)
async function load() {
  const b = parcelBase()
  try {
    const [l, w, p, x, s] = await Promise.all([get<{ lines: ParcelLine[] }>(`${b}/lines`), get<{ warehouses: ParcelWarehouse[] }>(`${b}/warehouses`),
      get<{ points: ParcelPoint[] }>(`${b}/points`), get<{ extras: ParcelExtra[] }>(`${b}/extras`), get<ParcelSettings>(`${b}/settings`)])
    lines.value = l.lines; warehouses.value = w.warehouses; points.value = p.points; extras.value = x.extras
    settings.value = s
    sf.value = { free_days: s.free_days, per_day: String(s.per_day / 100), max_days: s.max_days, quote_days: s.quote_days, cny_rate: s.cny_rate ? String(s.cny_rate / 1000) : '',
      cod: s.cod, min_parcels: s.min_parcels, min_kg: s.min_weight_g ? String(s.min_weight_g / 1000) : '',
      problem_default: s.problem_default || 'dispose', return_fee: s.return_fee ? String(s.return_fee / 100) : '', claim_days: s.claim_days || 7,
      label_size: s.label_size || '100x100', label_name: !!s.label_name,
      levels: (s.levels ?? []).map(l => ({ no: l.no, name: l.name, pct: String(l.rate_bp / 100) })) }
  } catch (e) { error.value = parcelErr(e) }
}
onMounted(load)
// box: the form's number box, which shows a number the server refused under itself
async function run(fn: () => Promise<unknown>, box?: InstanceType<typeof PhoneInput> | null) {
  busy.value = true; error.value = ''; notice.value = ''
  try { await fn(); notice.value = t('jy.s.saved'); await load(); return true } catch (e) {
    if (e instanceof ApiError && isPhoneCheck(e.code) && box) box.showError(e.code, e.details)
    else error.value = parcelErr(e)
    return false
  } finally { busy.value = false }
}

// ---- the usual lines, off and without prices (§5.1) ----
async function examples() {
  busy.value = true; error.value = ''; notice.value = ''
  try {
    const r = await post<{ added: number }>(`${parcelBase()}/examples`)
    notice.value = r.added ? t('jy.s.examples_done', { n: r.added }) : t('jy.s.examples_none')
    await load()
  } catch (e) { error.value = parcelErr(e) }
  busy.value = false
}

// ---- what may not be sent (§6.2): the platform's, and the store's own ----
const own = ref<StoreParcelRule[]>([]), platform = ref<ParcelRuleSet | null>(null)
const rForm = ref<StoreParcelRule | null>(null)
async function loadRules() {
  try {
    const r = await get<{ own: StoreParcelRule[]; platform: ParcelRuleSet }>(`${parcelBase()}/rules`)
    own.value = r.own; platform.value = r.platform
  } catch (e) { error.value = parcelErr(e) }
}
watch(tab, v => { if (v === 'rules') void loadRules() }, { immediate: true })
async function saveRule() {
  const r = rForm.value!
  const body = { name: r.name.trim(), note: r.note.trim(), sort: r.sort }
  if (await run(() => r.id ? put(`${parcelBase()}/rules/${r.id}`, body) : post(`${parcelBase()}/rules`, body))) { rForm.value = null; await loadRules() }
}
async function dropRule(r: StoreParcelRule) {
  if (confirm(t('jy.a.del_ask')) && await run(() => del(`${parcelBase()}/rules/${r.id}`))) await loadRules()
}
const branchBase = computed(() => `/merchant/branches/${session.branchId}`)
const mayCheck = computed(() => can('settings'))

// ---- lines ----
const editing = ref<ParcelLine | null | 'new'>(null)
function lineSaved() { editing.value = null; notice.value = t('jy.s.saved'); void load() }

// ---- warehouses ----
const wForm = ref<ParcelWarehouse | null>(null)
const newWarehouse = (): ParcelWarehouse => ({ id: 0, name: '', contact: '{store} {mark}', phone: '', region: '', address: '', postcode: '', timezone: 'Asia/Shanghai', active: true, sort: 0 })
// the numbers, checked as the server does (PhoneInput): a warehouse's is Chinese unless written with its code
const whPhone = ref<InstanceType<typeof PhoneInput> | null>(null), ptPhone = ref<InstanceType<typeof PhoneInput> | null>(null)
async function saveWarehouse() {
  const w = wForm.value!
  if (whPhone.value && !whPhone.value.check()) return
  if (await run(() => w.id ? put(`${parcelBase()}/warehouses/${w.id}`, w) : post(`${parcelBase()}/warehouses`, w), whPhone.value)) wForm.value = null
}
// ---- pickup points ----
const pForm = ref<ParcelPoint | null>(null)
const newPoint = (): ParcelPoint => ({ id: 0, name: '', address: '', lat: null, lng: null, hours: '', phone: '', keep_days: 7, active: true, sort: 0 })
async function savePoint() {
  const p = pForm.value!
  if (ptPhone.value && !ptPhone.value.check()) return
  if (await run(() => p.id ? put(`${parcelBase()}/points/${p.id}`, p) : post(`${parcelBase()}/points`, p), ptPhone.value)) pForm.value = null
}
// ---- extras ----
const xForm = ref<(ParcelExtra & { priceIn: string }) | null>(null)
const editExtra = (x: ParcelExtra | null) => { xForm.value = x ? { ...x, line_ids: [...x.line_ids], priceIn: String(x.price / 100) } : { id: 0, name: '', name_en: '', price: 0, per: 'order', line_ids: [], active: true, sort: 0, priceIn: '' } }
async function saveExtra() {
  const x = xForm.value!
  const body = { name: x.name.trim(), name_en: x.name_en.trim(), price: Math.round(Number(x.priceIn || 0) * 100), per: x.per, line_ids: x.line_ids, active: x.active, sort: x.sort }
  if (await run(() => x.id ? put(`${parcelBase()}/extras/${x.id}`, body) : post(`${parcelBase()}/extras`, body))) xForm.value = null
}
const toggleLine = (ids: number[], id: number) => { const i = ids.indexOf(id); i < 0 ? ids.push(id) : ids.splice(i, 1) }
// ---- settings ----
const sf = ref({ free_days: 30, per_day: '', max_days: 90, quote_days: 7, cny_rate: '', cod: false, min_parcels: 0, min_kg: '',
  problem_default: 'dispose' as 'dispose' | 'ship', return_fee: '', claim_days: 7, label_size: '100x100', label_name: false,
  levels: [] as { no: number; name: string; pct: string }[] })
const saveSettings = () => run(() => put(`${parcelBase()}/settings`, {
  free_days: Number(sf.value.free_days), per_day: Math.round(Number(sf.value.per_day || 0) * 100), max_days: Number(sf.value.max_days), quote_days: Number(sf.value.quote_days),
  cny_rate: Math.round(Number(sf.value.cny_rate || 0) * 1000), cod: sf.value.cod, min_parcels: Number(sf.value.min_parcels) || 0, min_weight_g: Math.round(Number(sf.value.min_kg || 0) * 1000),
  problem_default: sf.value.problem_default, return_fee: Math.round(Number(sf.value.return_fee || 0) * 100), claim_days: Number(sf.value.claim_days) || 7,
  label_size: sf.value.label_size, label_name: sf.value.label_name,
  levels: sf.value.levels.map(l => ({ no: l.no, name: l.name.trim(), rate_bp: Math.round(Number(l.pct || 0) * 100) })),
}).then(() => forgetLabelSettings()))
// a test label on the paper chosen (saved or not)
const tryLabel = () => printLabels([sampleLabel()], sf.value.label_size)
const planText = (l: ParcelLine) => l.plan.calc === 'first_extra' ? `${kg(l.plan.first_g)} ${m(l.plan.first_price)} + ${kg(l.plan.extra_g)} ${m(l.plan.extra_price)}`
  : l.plan.calc === 'tiers' ? tierText(l.plan.tiers, m)
  : `${m(l.plan.cbm_price)}/m³`
</script>

<template>
  <div class="page ox-page" data-testid="parcel-setup">
    <div class="ox-head"><div><h1>{{ t('jy.s.title') }}</h1></div></div>
    <nav class="ox-tabs"><button v-for="x in TABS" :key="x" :class="{ on: tab === x }" :data-tab="x" @click="tab = x">{{ t('jy.s.' + x) }}</button></nav>
    <div v-if="error" class="banner bad" data-testid="setup-error">{{ error }}</div>
    <div v-if="notice" class="banner ok" data-testid="setup-notice">{{ notice }}</div>

    <!-- lines -->
    <section v-if="tab === 'lines'" class="ox-stack">
      <div class="row"><span class="grow"></span>
        <button v-if="mayEdit" class="btn" :disabled="!warehouses.length || busy" data-testid="line-examples" @click="examples">{{ t('jy.s.examples') }}</button>
        <button v-if="mayEdit" class="btn primary" :disabled="!warehouses.length" data-testid="line-new" @click="editing = 'new'">{{ t('jy.s.l_new') }}</button></div>
      <div v-if="!warehouses.length" class="banner warn">{{ t('jy.d.need_warehouse') }}</div>
      <div v-else-if="!lines.length" class="ox-empty">{{ t('jy.s.l_none') }}</div>
      <div class="ox-grid">
        <article v-for="l in lines" :key="l.id" class="ox-card card" :class="{ off: !l.active }" data-testid="line-card" :data-name="l.name">
          <div class="row between"><b>{{ lineName(l) }}</b><span class="tag">{{ t('jy.m.' + l.mode) }}</span></div>
          <div class="small muted">{{ l.warehouse_name }} · {{ days(l) }} · {{ departText(l.depart_days) }}</div>
          <div class="small">{{ planText(l) }}</div>
          <div class="small muted">{{ l.goods.map(goodsText).join('、') }} · {{ t(l.tax_included ? 'jy.tax_in' : 'jy.tax_out') }}</div>
          <div v-if="l.dips.length" class="small warn-t">{{ t('jy.s.dips', { kg: kg(l.dips[0]) }) }}</div>
          <div class="row"><span v-if="!l.active" class="tag">{{ t('jy.s.off') }}</span><span class="grow"></span>
            <button v-if="mayEdit" class="btn small" data-testid="line-edit" @click="editing = l">{{ t('jy.s.edit') }}</button></div>
        </article>
      </div>
    </section>

    <!-- warehouses and pickup points -->
    <section v-else-if="tab === 'places'" class="ox-split">
      <div class="ox-panel">
        <div class="ox-panel-h"><h2>{{ t('jy.s.wh') }}</h2><span class="grow"></span><button v-if="mayEditWarehouses" class="btn small primary" data-testid="wh-new" @click="wForm = newWarehouse()">{{ t('jy.s.add') }}</button></div>
        <div v-for="w in warehouses" :key="w.id" class="item" data-testid="wh-row">
          <div class="row between"><b>{{ w.name }}</b><button v-if="mayEditWarehouses" class="btn small" @click="wForm = { ...w }">{{ t('jy.s.edit') }}</button></div>
          <div class="small">{{ w.contact }} · {{ shopPhone(w.phone) }}<template v-if="w.phone_ext"> {{ t('ph.ext', { ext: w.phone_ext }) }}</template></div><div class="small muted">{{ w.region }} {{ w.address }} {{ w.postcode }}</div>
          <span v-if="!w.active" class="tag">{{ t('jy.s.off') }}</span>
        </div>
      </div>
      <div class="ox-panel">
        <div class="ox-panel-h"><h2>{{ t('jy.s.pt') }}</h2><span class="grow"></span><button v-if="mayEdit" class="btn small primary" data-testid="pt-new" @click="pForm = newPoint()">{{ t('jy.s.add') }}</button></div>
        <p v-if="!points.length" class="muted small">{{ t('jy.s.pt_none') }}</p>
        <div v-for="p in points" :key="p.id" class="item" data-testid="pt-row">
          <div class="row between"><b>{{ p.name }}</b><button v-if="mayEdit" class="btn small" @click="pForm = { ...p }">{{ t('jy.s.edit') }}</button></div>
          <div class="small">{{ p.address }}</div><div class="small muted">{{ p.hours }} · {{ shopPhone(p.phone) }}<template v-if="p.phone_ext"> {{ t('ph.ext', { ext: p.phone_ext }) }}</template> · {{ t('jy.c.o.keep', { n: p.keep_days }) }}</div>
          <span v-if="!p.active" class="tag">{{ t('jy.s.off') }}</span>
        </div>
      </div>
    </section>

    <!-- extras -->
    <section v-else-if="tab === 'extras'" class="ox-panel">
      <div class="ox-panel-h"><p class="muted small grow">{{ t('jy.s.x_hint') }}</p><button v-if="mayEdit" class="btn small primary" data-testid="x-new" @click="editExtra(null)">{{ t('jy.s.add') }}</button></div>
      <table class="data">
        <tbody>
          <tr v-for="x in extras" :key="x.id" data-testid="x-row">
            <td><b>{{ extraName(x) }}</b><span v-if="!x.active" class="tag">{{ t('jy.s.off') }}</span></td>
            <td>{{ m(x.price) }} {{ perText(x.per) }}</td>
            <td class="small muted">{{ x.line_ids.length ? lines.filter(l => x.line_ids.includes(l.id)).map(lineName).join('、') : '' }}</td>
            <td class="right"><button v-if="mayEdit" class="btn small" @click="editExtra(x)">{{ t('jy.s.edit') }}</button></td>
          </tr>
        </tbody>
      </table>
    </section>

    <!-- what may not be sent -->
    <section v-else-if="tab === 'rules'" class="ox-split" data-testid="parcel-rules">
      <div class="ox-panel">
        <div class="ox-panel-h"><h2>{{ t('jy.s.r_own') }}</h2><span class="grow"></span>
          <button v-if="mayEdit" class="btn small primary" data-testid="rule-new" @click="rForm = { id: 0, name: '', note: '', sort: own.length }">{{ t('jy.s.add') }}</button></div>
        <p class="muted small">{{ t('jy.s.r_hint') }}</p>
        <p v-if="!own.length" class="muted small">{{ t('jy.s.r_none') }}</p>
        <div v-for="r in own" :key="r.id" class="item" data-testid="rule-row" :data-name="r.name">
          <div class="row between"><b>{{ r.name }}</b><span>
            <button v-if="mayEdit" class="btn small" @click="rForm = { ...r }">{{ t('jy.s.edit') }}</button>
            <button v-if="mayEdit" class="btn small" data-testid="rule-del" @click="dropRule(r)">{{ t('jy.s.delete') }}</button></span></div>
          <div v-if="r.note" class="small muted">{{ r.note }}</div>
        </div>
      </div>
      <div class="ox-panel">
        <div class="ox-panel-h"><h2>{{ t('jy.s.r_platform') }}</h2></div>
        <template v-if="platform">
          <b class="small">{{ t('jy.r.ban') }}</b>
          <div v-for="r in platform.ban" :key="'b' + r.name" class="item small"><span class="ox-pill bad">{{ ruleName(r) }}</span> <span class="muted">{{ ruleNote(r) }}</span></div>
          <b class="small">{{ t('jy.r.limit') }}</b>
          <div v-for="r in platform.limit" :key="'l' + r.name" class="item small"><span class="ox-pill warn">{{ ruleName(r) }}</span> <span class="muted">{{ ruleNote(r) }}</span></div>
        </template>
      </div>
    </section>

    <!-- the platform's check (§6.1) -->
    <section v-else-if="tab === 'check'" class="ox-stack" data-testid="parcel-check">
      <p class="banner info small">{{ t('jy.s.check_hint') }}</p>
      <LicenceForm :base="branchBase" :may="mayCheck" />
    </section>

    <!-- storage and payment -->
    <!-- not before the settings are read: saved then, the form's own starting
         values took the place of the store's -->
    <p v-else-if="!settings" class="muted">{{ error ? '' : t('loading') }}</p>
    <section v-else class="ox-panel narrow">
      <div class="g2">
        <label class="field"><span>{{ t('jy.s.free_days') }}</span><input v-model.number="sf.free_days" type="number" min="0" max="365" data-testid="st-free" /></label>
        <label class="field"><span>{{ t('jy.s.per_day') }}</span><input v-model="sf.per_day" type="number" min="0" step="0.01" data-testid="st-per-day" /></label>
        <label class="field"><span>{{ t('jy.s.max_days') }}</span><input v-model.number="sf.max_days" type="number" min="1" max="730" /></label>
        <label class="field"><span>{{ t('jy.s.quote_days') }}</span><input v-model.number="sf.quote_days" type="number" min="1" max="30" /></label>
        <label class="field"><span>{{ t('jy.s.min_parcels') }}</span><input v-model.number="sf.min_parcels" type="number" min="0" /></label>
        <label class="field"><span>{{ t('jy.s.min_kg') }}</span><input v-model="sf.min_kg" type="number" min="0" step="0.1" /></label>
      </div>
      <label class="field"><span>{{ t('jy.s.cny_rate') }}</span><input v-model="sf.cny_rate" type="number" min="0" step="0.001" data-testid="st-rate" />
        <RateHint :quote="cur" /></label>
      <label class="check"><input v-model="sf.cod" type="checkbox" data-testid="st-cod" />{{ t('jy.s.cod') }}</label>
      <h3>{{ t('jy.s.after') }}</h3>
      <div class="g2">
        <label class="field"><span>{{ t('jy.s.problem_default') }}</span><select v-model="sf.problem_default" data-testid="st-problem-default">
          <option value="dispose">{{ t('jy.s.pd.dispose') }}</option><option value="ship">{{ t('jy.s.pd.ship') }}</option></select></label>
        <label class="field"><span>{{ t('jy.s.return_fee') }}</span><input v-model="sf.return_fee" type="number" min="0" step="0.01" data-testid="st-return-fee" /></label>
        <label class="field"><span>{{ t('jy.s.claim_days') }}</span><input v-model.number="sf.claim_days" type="number" min="1" max="90" data-testid="st-claim-days" /></label>
      </div>
      <h3>{{ t('jy.lb.title') }}</h3>
      <div class="g2">
        <label class="field"><span>{{ t('jy.lb.size') }}</span><select v-model="sf.label_size" data-testid="st-label-size">
          <option v-for="z in LABEL_SIZES" :key="z" :value="z">{{ z.replace('x', ' × ') }} mm</option></select></label>
        <div class="field"><span class="lbl">&nbsp;</span><button type="button" class="btn small" data-testid="st-label-try" @click="tryLabel">{{ t('jy.lb.try') }}</button></div>
      </div>
      <label class="check"><input v-model="sf.label_name" type="checkbox" data-testid="st-label-name" />{{ t('jy.lb.name') }}</label>
      <p class="muted small">{{ t('jy.lb.name_hint') }}</p>
      <h3>{{ t('jy.lv.title') }}</h3>
      <p class="muted small">{{ t('jy.lv.hint') }}</p>
      <div v-for="(l, i) in sf.levels" :key="i" class="row lvrow" data-testid="st-level">
        <input v-model="l.name" maxlength="12" :placeholder="t('jy.lv.name')" class="grow" data-testid="st-level-name" />
        <input v-model="l.pct" type="number" min="50" max="99.99" step="0.01" :placeholder="t('jy.lv.rate')" data-testid="st-level-rate" />
        <button type="button" class="btn small" @click="sf.levels.splice(i, 1)">{{ t('jy.lv.remove') }}</button>
      </div>
      <button v-if="sf.levels.length < 3" type="button" class="btn small" data-testid="st-level-add" @click="sf.levels.push({ no: 0, name: '', pct: '' })">{{ t('jy.lv.add') }}</button>
      <button v-if="mayEdit" class="btn primary" :disabled="busy" data-testid="st-save" @click="saveSettings">{{ t('jy.s.save') }}</button>
    </section>

    <ParcelLineForm v-if="editing" :line="editing === 'new' ? null : editing" :warehouses="warehouses.filter(w => w.active || (editing !== 'new' && editing?.warehouse_id === w.id))"
      @saved="lineSaved" @close="editing = null" />

    <div v-if="wForm" class="sheet-mask" @click.self="wForm = null">
      <div class="sheet center" data-testid="wh-form">
        <div class="sheet-head"><b>{{ t('jy.s.wh') }}</b></div>
        <div class="sheet-body">
          <label class="field"><span>{{ t('jy.s.wh_name') }}</span><input v-model="wForm.name" maxlength="30" data-testid="wh-name" /></label>
          <label class="field"><span>{{ t('jy.s.wh_contact') }}</span><input v-model="wForm.contact" maxlength="60" /></label>
          <div class="pfield"><span>{{ t('jy.s.wh_phone') }}</span><PhoneInput ref="whPhone" v-model="wForm.phone" v-model:ext="wForm.phone_ext" use="business" required country="CN" :label="t('jy.s.wh_phone')" testid="wh-phone" /></div>
          <label class="field"><span>{{ t('jy.s.wh_region') }}</span><input v-model="wForm.region" maxlength="60" data-testid="wh-region" /></label>
          <label class="field"><span>{{ t('jy.s.wh_address') }}</span><input v-model="wForm.address" maxlength="200" data-testid="wh-address" /></label>
          <div class="g2"><label class="field"><span>{{ t('jy.s.wh_postcode') }}</span><input v-model="wForm.postcode" maxlength="12" /></label>
            <label class="field"><span>{{ t('jy.s.wh_tz') }}</span><input v-model="wForm.timezone" maxlength="40" /></label></div>
          <label class="check"><input v-model="wForm.active" type="checkbox" />{{ t('jy.s.active') }}</label>
        </div>
        <div class="sheet-foot row"><button class="btn" @click="wForm = null">{{ t('jy.s.cancel') }}</button><span class="grow"></span>
          <button class="btn primary" :disabled="busy" data-testid="wh-save" @click="saveWarehouse">{{ t('jy.s.save') }}</button></div>
      </div>
    </div>

    <div v-if="pForm" class="sheet-mask" @click.self="pForm = null">
      <div class="sheet center" data-testid="pt-form">
        <div class="sheet-head"><b>{{ t('jy.s.pt') }}</b></div>
        <div class="sheet-body">
          <label class="field"><span>{{ t('jy.s.pt_name') }}</span><input v-model="pForm.name" maxlength="30" data-testid="pt-name" /></label>
          <label class="field"><span>{{ t('jy.s.pt_address') }}</span><input v-model="pForm.address" maxlength="200" data-testid="pt-address" /></label>
          <div class="g2"><label class="field"><span>{{ t('jy.s.pt_hours') }}</span><input v-model="pForm.hours" maxlength="60" /></label>
            <div class="pfield"><span>{{ t('jy.s.pt_phone') }}</span><PhoneInput ref="ptPhone" v-model="pForm.phone" v-model:ext="pForm.phone_ext" use="business" :country="storeCountry()" :label="t('jy.s.pt_phone')" testid="pt-phone" /></div>
            <label class="field"><span>{{ t('jy.s.pt_keep') }}</span><input v-model.number="pForm.keep_days" type="number" min="1" max="60" /></label></div>
          <label class="check"><input v-model="pForm.active" type="checkbox" />{{ t('jy.s.active') }}</label>
        </div>
        <div class="sheet-foot row"><button class="btn" @click="pForm = null">{{ t('jy.s.cancel') }}</button><span class="grow"></span>
          <button class="btn primary" :disabled="busy" data-testid="pt-save" @click="savePoint">{{ t('jy.s.save') }}</button></div>
      </div>
    </div>

    <div v-if="rForm" class="sheet-mask" @click.self="rForm = null">
      <div class="sheet center" data-testid="rule-form">
        <div class="sheet-head"><b>{{ t('jy.s.r_own') }}</b></div>
        <div class="sheet-body">
          <label class="field"><span>{{ t('jy.s.r_name') }}</span><input v-model="rForm.name" maxlength="40" data-testid="rule-name" /></label>
          <label class="field"><span>{{ t('jy.s.r_note') }}</span><input v-model="rForm.note" maxlength="200" data-testid="rule-note" /></label>
          <div v-if="error" class="banner bad">{{ error }}</div>
        </div>
        <div class="sheet-foot row"><button class="btn" @click="rForm = null">{{ t('jy.s.cancel') }}</button><span class="grow"></span>
          <button class="btn primary" :disabled="busy || !rForm.name.trim()" data-testid="rule-save" @click="saveRule">{{ t('jy.s.save') }}</button></div>
      </div>
    </div>

    <div v-if="xForm" class="sheet-mask" @click.self="xForm = null">
      <div class="sheet center" data-testid="x-form">
        <div class="sheet-head"><b>{{ t('jy.s.extras') }}</b></div>
        <div class="sheet-body">
          <div class="g2"><label class="field"><span>{{ t('jy.s.x_name') }}</span><input v-model="xForm.name" maxlength="30" data-testid="x-name" /></label>
            <label class="field"><span>{{ t('jy.s.x_name_en') }}</span><input v-model="xForm.name_en" maxlength="60" /></label>
            <label class="field"><span>{{ t('jy.s.x_price') }}</span><input v-model="xForm.priceIn" type="number" min="0" step="0.01" data-testid="x-price" /></label>
            <label class="field"><span>{{ t('jy.s.x_per') }}</span><select v-model="xForm.per"><option v-for="p in ['order', 'box', 'parcel']" :key="p" :value="p">{{ perText(p) }}</option></select></label></div>
          <div v-if="lines.length" class="muted small">{{ t('jy.s.x_lines') }}</div>
          <label v-for="l in lines" :key="l.id" class="check"><input type="checkbox" :checked="xForm.line_ids.includes(l.id)" @change="toggleLine(xForm.line_ids, l.id)" />{{ lineName(l) }}</label>
          <label class="check"><input v-model="xForm.active" type="checkbox" />{{ t('jy.s.active') }}</label>
        </div>
        <div class="sheet-foot row"><button class="btn" @click="xForm = null">{{ t('jy.s.cancel') }}</button><span class="grow"></span>
          <button class="btn primary" :disabled="busy" data-testid="x-save" @click="saveExtra">{{ t('jy.s.save') }}</button></div>
      </div>
    </div>
  </div>
</template>

<style scoped>
.card { display: grid; gap: 4px; padding: 12px; }
.card.off { opacity: .6; }
.item { border-bottom: 1px dashed var(--line); padding: 8px 0; display: grid; gap: 2px; }
.narrow { max-width: 640px; }
.g2 { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 0 12px; }
.warn-t { color: #a15c07; }
.lvrow { gap: 8px; margin-bottom: 8px; align-items: center; }
.lvrow input[type=number] { width: 120px; }
@media (max-width: 860px) { .g2 { grid-template-columns: 1fr; } }
</style>
